// Package sandbox runs untrusted programs for the code runner service (cmd/runner). It is the only place that executes a candidate's code.
//
// Every run gets a fresh directory and its own unprivileged user id, so a program can't read another run's files, the service's own
// files or its environment, and can't signal anything else. Limits: wall time, CPU time, memory (watched, since address-space limits break
// Node, Go and Java), processes (per user), file size, open files, disk used and output. Network isolation is a property of the place the
// service runs, so the service checks it and refuses to run code when the network is open (see CheckNetwork). One program at a time.
package sandbox

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Verdicts. They match internal/runner, plus two that only a compiling or memory-watching sandbox can give.
const (
	Ran          = "ran"
	RuntimeError = "runtime_error"
	TimeLimit    = "time_limit"
	MemoryLimit  = "memory_limit"
	CompileError = "compile_error"
	OutputLimit  = "output_limit"
)

// Limits for one run. Zero values take the defaults.
type Limits struct {
	Wall        time.Duration // one run of the program
	CompileWall time.Duration
	MemoryMB    int
	Procs       int
	FileMB      int
	DiskMB      int
	OutputBytes int
}

func (l Limits) withDefaults() Limits {
	if l.Wall == 0 {
		l.Wall = 4 * time.Second
	}
	if l.CompileWall == 0 {
		l.CompileWall = 20 * time.Second
	}
	if l.MemoryMB == 0 {
		l.MemoryMB = 256
	}
	if l.Procs == 0 {
		l.Procs = 128 // the JVM alone starts about thirty threads
	}
	if l.FileMB == 0 {
		l.FileMB = 4
	}
	if l.DiskMB == 0 {
		l.DiskMB = 16
	}
	if l.OutputBytes == 0 {
		l.OutputBytes = 64 << 10
	}
	return l
}

// Lang says how to build and run one language. {dir} stands for the run's directory.
type Lang struct {
	Name    string
	File    string
	Needs   string   // a program that must exist for this language to be offered
	Compile []string // empty for interpreted languages
	Run     []string
	// Slow gives compiled-or-JIT languages extra time per run (the JVM starts slowly).
	Slow bool
	Env  []string
}

var langs = []Lang{
	{Name: "python", File: "main.py", Needs: "python3", Run: []string{"python3", "-B", "main.py"}},
	{Name: "nodejs", File: "main.js", Needs: "node", Run: []string{"node", "--max-old-space-size=192", "main.js"}},
	{Name: "typescript", File: "main.ts", Needs: "node", Run: []string{"node", "--max-old-space-size=192", "--experimental-strip-types", "--no-warnings", "main.ts"}},
	{Name: "cpp", File: "main.cpp", Needs: "g++", Compile: []string{"g++", "-O2", "-std=c++17", "-pipe", "-o", "main", "main.cpp"}, Run: []string{"./main"}},
	{Name: "go", File: "main.go", Needs: "go", Compile: []string{"go", "build", "-o", "main", "main.go"}, Run: []string{"./main"},
		Env: []string{"GOTOOLCHAIN=local", "GO111MODULE=off", "GOFLAGS=-mod=mod", "CGO_ENABLED=0", "GOCACHE={dir}/.gocache", "GOPATH={dir}/.gopath"}},
	{Name: "java", File: "Main.java", Needs: "javac", Compile: []string{"javac", "-J-Xmx256m", "Main.java"}, Run: []string{"java", "-Xmx192m", "-Xss512k", "-XX:+UseSerialGC", "-XX:TieredStopAtLevel=1", "Main"}, Slow: true,
		Env: []string{"JAVA_TOOL_OPTIONS="}},
}

// Languages lists the languages this machine can run, by their names.
func Languages() []string {
	var out []string
	for _, l := range langs {
		if _, err := exec.LookPath(l.Needs); err == nil {
			out = append(out, l.Name)
		}
	}
	return out
}

func find(name string) (Lang, bool) {
	for _, l := range langs {
		if l.Name == name {
			if _, err := exec.LookPath(l.Needs); err != nil {
				return l, false
			}
			return l, true
		}
	}
	return Lang{}, false
}

// Request is one program and the inputs to run it with. A compiled program is built once.
type Request struct {
	Language string
	Source   string
	Stdins   []string
}

type Result struct {
	Verdict string `json:"verdict"`
	Stdout  string `json:"stdout"`
	Stderr  string `json:"stderr"`
	TimeMs  int    `json:"timeMs"`
}

type Response struct {
	// Compile is set for compiled languages: Error is the compiler's message when the build failed (and then every result is a compile error).
	Compile *CompileInfo `json:"compile,omitempty"`
	Results []Result     `json:"results"`
}

type CompileInfo struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// Sandbox runs requests one at a time.
type Sandbox struct {
	Limits Limits
	// Root is where run directories are made. Default: the system temp directory.
	Root string
	// Insecure allows running without root, so without a separate user id for each run. For development and tests only.
	Insecure bool
	// FirstUID is the first of the user ids runs use. Default 30000.
	FirstUID int

	mu   sync.Mutex
	next int
}

var ErrNotRoot = errors.New("sandbox: runs need root to give each program its own user id (set Insecure only for development)")

// Check says whether the sandbox can run code safely here.
func (s *Sandbox) Check() error {
	if os.Geteuid() != 0 && !s.Insecure {
		return ErrNotRoot
	}
	return nil
}

// root is where run directories are made. When runs have their own user ids it must be searchable by them (mode 0711, with searchable
// parents) but not listable, so one program can't see the names of other runs. By default it is a private folder in the temp directory.
func (s *Sandbox) root() string {
	dir := s.Root
	if dir == "" {
		dir = filepath.Join(os.TempDir(), "pypr-runs")
	}
	if os.Geteuid() == 0 {
		_ = os.MkdirAll(dir, 0o711)
		_ = os.Chmod(dir, 0o711)
	} else {
		_ = os.MkdirAll(dir, 0o700)
	}
	return dir
}

// Run builds and runs a request. Concurrent calls wait their turn.
func (s *Sandbox) Run(ctx context.Context, req Request) (Response, error) {
	if err := s.Check(); err != nil {
		return Response{}, err
	}
	lang, ok := find(req.Language)
	if !ok {
		return Response{}, fmt.Errorf("unsupported language %q", req.Language)
	}
	if len(req.Stdins) == 0 {
		req.Stdins = []string{""}
	}
	if err := s.lock(ctx); err != nil {
		return Response{}, err
	}
	defer s.mu.Unlock()
	lim := s.Limits.withDefaults()

	uid := -1
	if os.Geteuid() == 0 {
		first := s.FirstUID
		if first == 0 {
			first = 30000
		}
		uid = first + s.next%500
		s.next++
	}
	dir, err := os.MkdirTemp(s.root(), "run-")
	if err != nil {
		return Response{}, err
	}
	defer s.cleanup(dir, uid)
	if uid >= 0 {
		if err := os.Chown(dir, uid, uid); err != nil {
			return Response{}, err
		}
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return Response{}, err
	}
	if err := writeOwned(filepath.Join(dir, lang.File), []byte(req.Source), uid); err != nil {
		return Response{}, err
	}
	var resp Response
	if len(lang.Compile) > 0 {
		wall := lim.CompileWall
		r := s.exec(ctx, dir, uid, lim, lang, lang.Compile, "", wall, true)
		if r.Verdict != Ran {
			msg := strings.TrimSpace(r.Stderr + "\n" + r.Stdout)
			if r.Verdict == TimeLimit {
				msg = "The compiler took too long."
			}
			resp.Compile = &CompileInfo{OK: false, Error: clip(msg, 4000)}
			for range req.Stdins {
				resp.Results = append(resp.Results, Result{Verdict: CompileError, Stderr: clip(msg, 4000)})
			}
			return resp, nil
		}
		resp.Compile = &CompileInfo{OK: true}
	}
	wall := lim.Wall
	if lang.Slow {
		wall += 2 * time.Second
	}
	for _, in := range req.Stdins {
		if ctx.Err() != nil {
			return resp, ctx.Err()
		}
		resp.Results = append(resp.Results, s.exec(ctx, dir, uid, lim, lang, lang.Run, in, wall, false))
	}
	return resp, nil
}

func (s *Sandbox) lock(ctx context.Context) error {
	got := make(chan struct{})
	go func() { s.mu.Lock(); close(got) }()
	select {
	case <-got:
		return nil
	case <-ctx.Done():
		go func() { <-got; s.mu.Unlock() }() // hand the lock back once it is ours
		return ctx.Err()
	}
}

func writeOwned(path string, data []byte, uid int) error {
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return err
	}
	if uid >= 0 {
		return os.Chown(path, uid, uid)
	}
	return nil
}

func clip(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// capped keeps at most n bytes and notes that more arrived.
type capped struct {
	mu   sync.Mutex
	buf  bytes.Buffer
	n    int
	over bool
	stop func()
}

func (c *capped) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if room := c.n - c.buf.Len(); room > 0 {
		c.buf.Write(p[:min(len(p), room)])
	}
	if c.buf.Len() >= c.n && !c.over {
		c.over = true
		if c.stop != nil {
			go c.stop() // endless output: stop the program instead of reading it forever
		}
	}
	return len(p), nil
}

// onFull sets what to do when the output limit is reached. It is set before the program starts, but the output goroutines read it under the lock.
func (c *capped) onFull(f func()) {
	c.mu.Lock()
	c.stop = f
	c.mu.Unlock()
}

func (c *capped) String() string { c.mu.Lock(); defer c.mu.Unlock(); return c.buf.String() }
func (c *capped) Over() bool     { c.mu.Lock(); defer c.mu.Unlock(); return c.over }

// exec runs one command in dir as uid, with the limits, and reports how it ended.
func (s *Sandbox) exec(ctx context.Context, dir string, uid int, lim Limits, lang Lang, argv []string, stdin string, wall time.Duration, compiling bool) Result {
	home := dir
	env := []string{"PATH=/usr/local/go/bin:/usr/local/bin:/usr/bin:/bin", "HOME=" + home, "TMPDIR=" + home, "LANG=C.UTF-8", "PYTHONDONTWRITEBYTECODE=1", "PYTHONIOENCODING=utf-8"}
	for _, e := range lang.Env {
		env = append(env, strings.ReplaceAll(e, "{dir}", dir))
	}
	// ulimit runs in bash (dash has no -u) before the program starts: one process per user id (a fork bomb stops at the limit), file size, open files, no core dumps.
	cpu := int(wall.Seconds()) + 2
	// One ulimit for each limit (the common shells take only one per call), and if any can't be set the program does not run: a limit that
	// silently isn't there is worse than none.
	procs := fmt.Sprintf("ulimit -u %d", lim.Procs)
	if uid < 0 {
		procs = "true" // development without root: the process limit is per user, and the developer's own processes already count against it
	}
	script := fmt.Sprintf(`ulimit -c 0 && ulimit -f %d && ulimit -n 128 && ulimit -t %d && %s || exit 125; exec "$@"`, lim.FileMB*1024*2, cpu, procs)
	if compiling {
		script = fmt.Sprintf(`ulimit -c 0 && ulimit -f %d && ulimit -n 512 || exit 125; exec "$@"`, 512*1024*2)
	}
	args := append([]string{"-c", script, "sandbox"}, argv...)
	cmd := exec.Command("bash", args...)
	cmd.Dir = dir
	cmd.Env = env
	cmd.Stdin = strings.NewReader(stdin)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
	if uid >= 0 {
		cmd.SysProcAttr.Credential = &syscall.Credential{Uid: uint32(uid), Gid: uint32(uid), Groups: []uint32{}}
	}
	var stdout, stderr capped
	stdout.n, stderr.n = lim.OutputBytes, lim.OutputBytes
	cmd.Stdout, cmd.Stderr = &stdout, &stderr

	start := time.Now()
	if err := cmd.Start(); err != nil {
		return Result{Verdict: RuntimeError, Stderr: "could not start: " + err.Error()}
	}
	// Several things can stop a program at once (the timer, the output cap, the watchdog): the first reason wins, and it is read under the lock.
	var reasonMu sync.Mutex
	reason := ""
	kill := func(why string) {
		reasonMu.Lock()
		first := reason == ""
		if first {
			reason = why
		}
		reasonMu.Unlock()
		if first {
			killAll(cmd.Process.Pid, uid)
		}
	}
	stdout.onFull(func() { kill(OutputLimit) })
	stderr.onFull(func() { kill(OutputLimit) })
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	memLimit, diskLimit := int64(lim.MemoryMB)<<20, int64(lim.DiskMB)<<20
	if compiling {
		memLimit, diskLimit = 1<<30, 512<<20 // compilers use more memory and make caches (a cold Go build writes tens of MB)
	}
	tick := time.NewTicker(25 * time.Millisecond)
	defer tick.Stop()
	timeout := time.NewTimer(wall)
	defer timeout.Stop()
	var waitErr error
loop:
	for {
		select {
		case waitErr = <-done:
			break loop
		case <-ctx.Done():
			kill("cancelled")
		case <-timeout.C:
			kill(TimeLimit)
		case <-tick.C:
			if uid >= 0 {
				rss, procs := usage(uid)
				switch {
				case rss > memLimit:
					kill(MemoryLimit)
				case procs > lim.Procs+8:
					kill(RuntimeError + ":too many processes")
				}
			}
			if dirSize(dir) > diskLimit {
				kill(RuntimeError + ":too much disk used")
			}
		}
	}
	killAll(cmd.Process.Pid, uid) // anything the program left behind
	reasonMu.Lock()
	why := reason
	reasonMu.Unlock()
	res := Result{Stdout: stdout.String(), Stderr: cleanStderr(stderr.String()), TimeMs: int(time.Since(start).Milliseconds())}
	switch {
	case strings.HasPrefix(why, RuntimeError):
		res.Verdict, res.Stderr = RuntimeError, strings.TrimPrefix(why, RuntimeError+":")
	case why == TimeLimit:
		res.Verdict = TimeLimit
	case why == MemoryLimit:
		res.Verdict, res.Stderr = MemoryLimit, "The program used too much memory."
	case why == OutputLimit:
		res.Verdict, res.Stderr = OutputLimit, "The program printed too much."
	case why == "cancelled":
		res.Verdict = RuntimeError
	case waitErr == nil:
		res.Verdict = Ran
	default:
		res.Verdict = RuntimeError
		var ee *exec.ExitError
		if errors.As(waitErr, &ee) && ee.ExitCode() == 125 && res.Stderr == "" {
			res.Stderr = "The sandbox could not set its limits, so the program was not run."
		} else if errors.As(waitErr, &ee) && res.Stderr == "" {
			if st, ok := ee.Sys().(syscall.WaitStatus); ok && st.Signaled() {
				res.Stderr = "The program was stopped by signal " + st.Signal().String() + "."
			}
		}
	}
	return res
}

// killAll ends the process group and, when each run has its own user id, every process that user owns, wherever it hid.
func killAll(pgid, uid int) {
	group, sweep := targets(pgid, uid)
	if group {
		_ = syscall.Kill(-pgid, syscall.SIGKILL)
	}
	if !sweep {
		return
	}
	// A fork storm can spawn while we kill: sweep until none are left, for up to two seconds.
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); {
		left := 0
		for _, pid := range pidsOf(uid) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			left++
		}
		if left == 0 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// targets says what killAll may touch. A process group is only killed for a real group id (never 0, 1 or negative, which the kernel reads as
// "this group", "init" or "every process"), and a sweep by user id only for the ids runs are given (never a system user).
func targets(pgid, uid int) (group, sweep bool) { return pgid > 1, uid >= 1000 }

// pidsOf lists processes owned by uid, from /proc.
func pidsOf(uid int) []int {
	ents, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	var out []int
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		info, err := os.Stat("/proc/" + e.Name())
		if err != nil {
			continue
		}
		if st, ok := info.Sys().(*syscall.Stat_t); ok && int(st.Uid) == uid && !zombie(pid) {
			out = append(out, pid)
		}
	}
	return out
}

// zombie says whether a process has already died and is only waiting for its parent to collect it. It holds no memory and can't be killed again.
// Collecting them is the job of the container's init process (run the service under tini, or `docker run --init`).
func zombie(pid int) bool {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return true // gone
	}
	if i := bytes.LastIndexByte(b, ')'); i >= 0 && i+2 < len(b) {
		return b[i+2] == 'Z' || b[i+2] == 'X'
	}
	return false
}

// usage sums the resident memory and counts the processes of uid.
func usage(uid int) (rss int64, procs int) {
	page := int64(os.Getpagesize())
	for _, pid := range pidsOf(uid) {
		b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/statm")
		if err != nil {
			continue
		}
		f := strings.Fields(string(b))
		if len(f) > 1 {
			if n, err := strconv.ParseInt(f[1], 10, 64); err == nil {
				rss += n * page
			}
		}
		procs++
	}
	return rss, procs
}

func dirSize(dir string) int64 {
	var n int64
	_ = filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if info, e := d.Info(); e == nil {
				n += info.Size()
			}
		}
		return nil
	})
	return n
}

// cleanup removes the run's directory and everything the user id left in shared places.
func (s *Sandbox) cleanup(dir string, uid int) {
	if uid >= 0 {
		killAll(0, uid)
		for _, shared := range []string{"/tmp", "/var/tmp", "/dev/shm"} {
			removeOwned(shared, uid)
		}
	}
	_ = os.RemoveAll(dir)
}

func removeOwned(dir string, uid int) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range ents {
		p := filepath.Join(dir, e.Name())
		if info, err := os.Lstat(p); err == nil {
			if st, ok := info.Sys().(*syscall.Stat_t); ok && int(st.Uid) == uid {
				_ = os.RemoveAll(p)
			}
		}
	}
}

// cleanStderr drops the noise runtimes print that a person can't use.
func cleanStderr(s string) string {
	var keep []string
	for _, l := range strings.Split(s, "\n") {
		if strings.HasPrefix(l, "Picked up JAVA_TOOL_OPTIONS") || strings.HasPrefix(l, "Picked up _JAVA_OPTIONS") {
			continue
		}
		keep = append(keep, l)
	}
	return strings.TrimSpace(strings.Join(keep, "\n"))
}
