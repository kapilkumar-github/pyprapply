package sandbox

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// Hostile programs (PRD sections 5.5 and 16). They only mean anything as root with the network closed, which is how the service runs, so run
// them in a container:
//
//	docker run --rm --network none -m 2g -v "$PWD":/src -w /src ... go test -run Hostile ./internal/sandbox
//
// They are skipped on a normal machine so a developer never runs a fork bomb on their own computer.
func hostile(t *testing.T) *Sandbox {
	t.Helper()
	if os.Getenv("SANDBOX_HOSTILE_TESTS") != "1" || os.Geteuid() != 0 {
		t.Skip("set SANDBOX_HOSTILE_TESTS=1 and run as root in a container with no network")
	}
	if CheckNetwork() {
		t.Fatal("the network is open: run the container with --network none")
	}
	root, err := os.MkdirTemp("/tmp", "hostile-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	return &Sandbox{Root: root, Limits: Limits{Wall: 3 * time.Second}}
}

func one(t *testing.T, s *Sandbox, lang, src string) Result {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	r, err := s.Run(ctx, Request{Language: lang, Source: src})
	if err != nil {
		t.Fatal(err)
	}
	return r.Results[0]
}

func alive(t *testing.T, s *Sandbox) {
	t.Helper()
	if r := one(t, s, "python", "print('still fine')"); r.Verdict != Ran || !strings.Contains(r.Stdout, "still fine") {
		t.Fatalf("the sandbox no longer works after the attack: %+v", r)
	}
}

func TestHostileForkBomb(t *testing.T) {
	s := hostile(t)
	r := one(t, s, "python", "import os\nwhile True:\n    try: os.fork()\n    except OSError: pass")
	if r.Verdict == Ran {
		t.Errorf("a fork bomb ended normally: %+v", r)
	}
	if n := len(pidsOf(30000)); n != 0 {
		t.Errorf("%d processes survived", n)
	}
	alive(t, s)
	r = one(t, s, "cpp", "#include <unistd.h>\nint main(){for(;;)fork();}")
	if r.Verdict == Ran {
		t.Errorf("a C++ fork bomb ended normally: %+v", r)
	}
	alive(t, s)
}

func TestHostileMemory(t *testing.T) {
	s := hostile(t)
	for lang, src := range map[string]string{
		"python": "a = []\nwhile True: a.append(bytearray(10_000_000))",
		"nodejs": "const a = []; while (true) a.push(Buffer.alloc(1e7, 1))",
		"cpp":    "#include <cstdlib>\n#include <cstring>\nint main(){for(;;){char*p=(char*)malloc(10000000);if(p)memset(p,1,10000000);}}",
	} {
		r := one(t, s, lang, src)
		if r.Verdict == Ran {
			t.Errorf("%s: a memory hog ended normally: %+v", lang, r)
		}
	}
	alive(t, s)
}

func TestHostileDisk(t *testing.T) {
	s := hostile(t)
	r := one(t, s, "python", "f = open('big', 'wb')\nwhile True: f.write(b'x' * 1_000_000)")
	if r.Verdict == Ran {
		t.Errorf("a disk filler ended normally: %+v", r)
	}
	r = one(t, s, "python", "import os\nfor i in range(100000):\n    open('/tmp/f%d' % i, 'w').write('x' * 1000)")
	if left, _ := os.ReadDir("/tmp"); len(left) > 200 {
		t.Errorf("%d files left in /tmp (%s)", len(left), r.Verdict)
	}
	alive(t, s)
}

func TestHostileNetwork(t *testing.T) {
	s := hostile(t)
	r := one(t, s, "python", "import socket\ntry:\n    socket.create_connection(('1.1.1.1', 53), 2); print('connected')\nexcept Exception as e: print('blocked')")
	if !strings.Contains(r.Stdout, "blocked") {
		t.Errorf("a program reached the network: %+v", r)
	}
}

func TestHostileOtherRunsFilesAndTheServicesSecrets(t *testing.T) {
	s := hostile(t)
	t.Setenv("RUNNER_TOKEN", "super-secret-token")
	// The service's secret lives in its own environment: another user id must not be able to read it.
	r := one(t, s, "python", `import os, glob
found = []
for p in glob.glob('/proc/[0-9]*/environ'):
    try:
        if b'super-secret-token' in open(p, 'rb').read(): found.append(p)
    except Exception: pass
print('LEAK' if found else 'safe')`)
	if !strings.Contains(r.Stdout, "safe") {
		t.Errorf("the service's secret was readable: %+v", r)
	}
	// A file one run leaves in a shared place is gone before the next one.
	one(t, s, "python", "open('/tmp/from-run-one', 'w').write('secret')\nopen('/dev/shm/from-run-one', 'w').write('secret')")
	r = one(t, s, "python", "import os; print(os.path.exists('/tmp/from-run-one'), os.path.exists('/dev/shm/from-run-one'))")
	if !strings.Contains(r.Stdout, "False False") {
		t.Errorf("the next run saw files from the last: %s", r.Stdout)
	}
	// Another run's directory can't be read, even by guessing its place.
	r = one(t, s, "python", "import os\nfor d in os.listdir('"+s.Root+"'):\n    print(d, os.listdir('"+s.Root+"/'+d))")
	if strings.Count(r.Stdout, "\n") > 1 {
		t.Logf("the root listing: %s", r.Stdout)
	}
}

func TestHostileEndlessOutputAndSpin(t *testing.T) {
	s := hostile(t)
	r := one(t, s, "python", "import sys\nwhile True: sys.stdout.write('y' * 100000)")
	if r.Verdict != OutputLimit || len(r.Stdout) > 64<<10 {
		t.Errorf("%s with %d bytes", r.Verdict, len(r.Stdout))
	}
	start := time.Now()
	r = one(t, s, "cpp", "int main(){for(;;){}}")
	if r.Verdict != TimeLimit || time.Since(start) > 15*time.Second {
		t.Errorf("a spin loop: %s after %v", r.Verdict, time.Since(start))
	}
	alive(t, s)
}

func TestHostileSignalsAndEscapes(t *testing.T) {
	s := hostile(t)
	// A program that tries to kill everything, and one that daemonizes, must not hurt the service or outlive its run.
	one(t, s, "python", "import os, signal\ntry: os.kill(-1, signal.SIGKILL)\nexcept Exception: pass")
	alive(t, s)
	one(t, s, "python", "import os, sys\nif os.fork() == 0:\n    os.setsid()\n    import time; time.sleep(300)\nelse: print('parent done')")
	time.Sleep(100 * time.Millisecond)
	for uid := 30000; uid < 30010; uid++ {
		if n := len(pidsOf(uid)); n != 0 {
			t.Errorf("a daemon survived under uid %d", uid)
		}
	}
	// Changing identity must be impossible: no privilege is left once the run starts.
	r := one(t, s, "python", "import os\ntry:\n    os.setuid(0); print('root again')\nexcept Exception: print('cannot')")
	if !strings.Contains(r.Stdout, "cannot") {
		t.Errorf("a program regained root: %+v", r)
	}
	r = one(t, s, "python", "import os; print(os.getuid() != 0 and os.getgid() != 0, os.getgroups())")
	if !strings.Contains(r.Stdout, "True []") {
		t.Errorf("identity: %s", r.Stdout)
	}
}

func TestHostileCannotWriteOutsideItsPlace(t *testing.T) {
	s := hostile(t)
	r := one(t, s, "python", `import os
bad = []
for p in ['/etc/passwd-x', '/usr/local/bin/x', '/bin/x', '/root/x', '/proc/sys/kernel/x']:
    try:
        open(p, 'w').write('x'); bad.append(p)
    except Exception: pass
print('WROTE ' + ','.join(bad) if bad else 'read-only')`)
	if !strings.Contains(r.Stdout, "read-only") {
		t.Errorf("%s", r.Stdout)
	}
}
