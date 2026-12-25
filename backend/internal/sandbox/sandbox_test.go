package sandbox

import (
	"context"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// These run real programs, as the current user (Insecure). The hostile-program tests, which need root and a closed network, are in
// hostile_test.go and are run inside a container (see its header).
func dev(t *testing.T) *Sandbox {
	t.Helper()
	// Not t.TempDir(): its parents are private to the current user, and when the tests run as root a run's own user id couldn't reach it.
	root, err := os.MkdirTemp("/tmp", "sbx-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	return &Sandbox{Insecure: true, Root: root}
}

func run(t *testing.T, s *Sandbox, lang, src string, stdins ...string) Response {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	r, err := s.Run(ctx, Request{Language: lang, Source: src, Stdins: stdins})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func has(lang string) bool {
	for _, l := range Languages() {
		if l == lang {
			return true
		}
	}
	return false
}

func TestEveryLanguageThisMachineHasReadsInputAndPrints(t *testing.T) {
	progs := map[string]string{
		"python":     "import sys\nprint(sum(int(x) for x in sys.stdin.read().split()))",
		"nodejs":     "console.log(require('fs').readFileSync(0,'utf8').trim().split(/\\s+/).map(Number).reduce((a,b)=>a+b,0))",
		"typescript": "const n: number[] = require('fs').readFileSync(0,'utf8').trim().split(/\\s+/).map(Number); console.log(n.reduce((a: number,b: number)=>a+b,0))",
		"cpp":        "#include <iostream>\nint main(){long long s=0,x;while(std::cin>>x)s+=x;std::cout<<s<<std::endl;}",
		"go":         "package main\nimport (\"fmt\";\"bufio\";\"os\")\nfunc main(){r:=bufio.NewReader(os.Stdin);s:=0;for{var x int;if _,e:=fmt.Fscan(r,&x);e!=nil{break};s+=x};fmt.Println(s)}",
		"java":       "import java.util.*;\npublic class Main{public static void main(String[] a){Scanner s=new Scanner(System.in);long t=0;while(s.hasNextLong())t+=s.nextLong();System.out.println(t);}}",
	}
	if len(Languages()) < 4 {
		t.Fatalf("expected at least python, node, typescript and c++, have %v", Languages())
	}
	for lang, src := range progs {
		if !has(lang) {
			t.Logf("skipping %s: not installed here", lang)
			continue
		}
		r := run(t, dev(t), lang, src, "1 2 3\n", "10 20\n")
		if len(r.Results) != 2 || r.Results[0].Verdict != Ran || strings.TrimSpace(r.Results[0].Stdout) != "6" || strings.TrimSpace(r.Results[1].Stdout) != "30" {
			t.Errorf("%s: %+v", lang, r)
		}
	}
}

func TestCompileErrorIsReportedOnceForEveryInput(t *testing.T) {
	if !has("cpp") {
		t.Skip("no g++")
	}
	r := run(t, dev(t), "cpp", "int main( {", "", "", "")
	if r.Compile == nil || r.Compile.OK || r.Compile.Error == "" || len(r.Results) != 3 {
		t.Fatalf("%+v", r)
	}
	for _, x := range r.Results {
		if x.Verdict != CompileError {
			t.Errorf("%+v", x)
		}
	}
}

func TestRuntimeErrorsTimeoutsAndExitCodes(t *testing.T) {
	s := dev(t)
	s.Limits.Wall = 700 * time.Millisecond
	if r := run(t, s, "python", "raise ValueError('boom')"); r.Results[0].Verdict != RuntimeError || !strings.Contains(r.Results[0].Stderr, "boom") {
		t.Errorf("%+v", r)
	}
	if r := run(t, s, "python", "import sys; sys.exit(3)"); r.Results[0].Verdict != RuntimeError {
		t.Errorf("%+v", r)
	}
	start := time.Now()
	if r := run(t, s, "python", "while True: pass"); r.Results[0].Verdict != TimeLimit || time.Since(start) > 5*time.Second {
		t.Errorf("%+v after %v", r, time.Since(start))
	}
}

func TestEndlessOutputStopsTheProgram(t *testing.T) {
	s := dev(t)
	s.Limits.Wall = 5 * time.Second
	start := time.Now()
	r := run(t, s, "python", "import sys\nwhile True: sys.stdout.write('x' * 65536)")
	if r.Results[0].Verdict != OutputLimit || len(r.Results[0].Stdout) > 64<<10 || time.Since(start) > 4*time.Second {
		t.Errorf("verdict %s, %d bytes after %v", r.Results[0].Verdict, len(r.Results[0].Stdout), time.Since(start))
	}
}

func TestTheNextRunDoesNotSeeTheLastRunsFiles(t *testing.T) {
	s := dev(t)
	run(t, s, "python", "open('left-behind.txt','w').write('secret')")
	r := run(t, s, "python", "import os; print(os.listdir('.'))")
	if strings.Contains(r.Results[0].Stdout, "left-behind") {
		t.Errorf("the next run saw the last run's files: %s", r.Results[0].Stdout)
	}
	if ents, _ := os.ReadDir(s.Root); len(ents) != 0 {
		t.Errorf("run directories left behind: %d", len(ents))
	}
}

func TestEnvironmentHasNoSecrets(t *testing.T) {
	t.Setenv("RUNNER_TOKEN", "super-secret-token")
	r := run(t, dev(t), "python", "import os; print(sorted(os.environ))")
	if strings.Contains(r.Results[0].Stdout, "RUNNER_TOKEN") {
		t.Errorf("the service's environment reached the program: %s", r.Results[0].Stdout)
	}
}

func TestRunsAreOneAtATimeAndAWaitingRunCanGiveUp(t *testing.T) {
	s := dev(t)
	s.Limits.Wall = 2 * time.Second
	first := make(chan Response, 1)
	go func() { first <- run(t, s, "python", "import time; time.sleep(1); print('first')") }()
	time.Sleep(200 * time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	if _, err := s.Run(ctx, Request{Language: "python", Source: "print('second')"}); err == nil {
		t.Error("a run that has to wait longer than its context allows must give up")
	}
	if r := <-first; strings.TrimSpace(r.Results[0].Stdout) != "first" {
		t.Errorf("%+v", r)
	}
	if r := run(t, s, "python", "print('third')"); strings.TrimSpace(r.Results[0].Stdout) != "third" {
		t.Error("the lock was not released")
	}
}

func TestRefusesToRunWithoutRootUnlessToldTo(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("running as root")
	}
	if _, err := (&Sandbox{Root: t.TempDir()}).Run(context.Background(), Request{Language: "python", Source: "print(1)"}); err != ErrNotRoot {
		t.Errorf("got %v", err)
	}
	if _, err := dev(t).Run(context.Background(), Request{Language: "cobol", Source: ""}); err == nil {
		t.Error("an unknown language must be refused")
	}
}

func TestKillTargetsAreSafe(t *testing.T) {
	for _, c := range []struct {
		pgid, uid    int
		group, sweep bool
	}{{-1, -1, false, false}, {0, 0, false, false}, {1, 1, false, false}, {1, 999, false, false}, {4242, 30001, true, true}, {4242, -1, true, false}} {
		if g, s := targets(c.pgid, c.uid); g != c.group || s != c.sweep {
			t.Errorf("targets(%d, %d) = %v, %v", c.pgid, c.uid, g, s)
		}
	}
}

func TestServerAuthAndNetworkFailClosed(t *testing.T) {
	srv := &Server{Sandbox: dev(t), Token: "tok", Reach: func() bool { return false }}
	h := srv.Handler()
	do := func(token, body string) (int, string) {
		req := httptest.NewRequest("POST", "/run", strings.NewReader(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
	if code, _ := do("", `{"language":"python","source":"print(1)"}`); code != 401 {
		t.Errorf("no token: %d", code)
	}
	if code, _ := do("wrong", `{"language":"python","source":"print(1)"}`); code != 401 {
		t.Errorf("wrong token: %d", code)
	}
	code, body := do("tok", `{"language":"python","source":"print(1)"}`)
	if code != 200 || !strings.Contains(body, `"stdout":"1`) {
		t.Errorf("good token: %d %s", code, body)
	}
	if code, _ := do("tok", `{"language":"cobol","source":""}`); code != 400 {
		t.Errorf("unknown language: %d", code)
	}
	if code, _ := do("tok", `not json`); code != 400 {
		t.Errorf("bad body: %d", code)
	}
	if code, _ := do("tok", `{"language":"python","source":"`+strings.Repeat("x", maxSource+1)+`"}`); code != 413 {
		t.Errorf("a huge program: %d", code)
	}
	// With no token configured nothing runs, even with an empty one sent.
	if code, _ := (func() (int, string) {
		req := httptest.NewRequest("POST", "/run", strings.NewReader(`{"language":"python","source":"print(1)"}`))
		rec := httptest.NewRecorder()
		(&Server{Sandbox: dev(t), Reach: func() bool { return false }}).Handler().ServeHTTP(rec, req)
		return rec.Code, ""
	})(); code != 503 {
		t.Errorf("no configured token: %d", code)
	}
	// An open network stops runs and shows in the health check.
	open := &Server{Sandbox: dev(t), Token: "tok", Reach: func() bool { return true }}
	req := httptest.NewRequest("POST", "/run", strings.NewReader(`{"language":"python","source":"print(1)"}`))
	req.Header.Set("Authorization", "Bearer tok")
	rec := httptest.NewRecorder()
	open.Handler().ServeHTTP(rec, req)
	if rec.Code != 503 || !strings.Contains(rec.Body.String(), "network_open") {
		t.Errorf("open network: %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	open.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/healthz", nil))
	if rec.Code != 503 || !strings.Contains(rec.Body.String(), "degraded") {
		t.Errorf("health with an open network: %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/healthz", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"status":"ok"`) || !strings.Contains(rec.Body.String(), "python") {
		t.Errorf("health: %d %s", rec.Code, rec.Body.String())
	}
}
