package interview

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"pypr/backend/internal/runner"
)

// sumRunner pretends to be the code runner for a "read two numbers and print their sum" problem. A source containing CORRECT works,
// WRONG prints a wrong answer, NOCOMPILE fails to build, and SPIN runs out of time.
func sumRunner() runner.Runner {
	return runner.Fake(func(j runner.Job) runner.Result {
		switch {
		case strings.Contains(j.Source, "NOCOMPILE"):
			return runner.Result{Verdict: runner.CompileError, Stderr: "main.cpp:1: error: expected ';'"}
		case strings.Contains(j.Source, "SPIN"):
			return runner.Result{Verdict: runner.TimeLimit}
		case strings.Contains(j.Source, "WRONG"):
			return runner.Result{Verdict: runner.Ran, Stdout: "0\n"}
		}
		f := strings.Fields(j.Stdin)
		a, _ := strconv.Atoi(f[0])
		b, _ := strconv.Atoi(f[1])
		return runner.Result{Verdict: runner.Ran, Stdout: fmt.Sprintf("%d\n", a+b)}
	})
}

type fakeLangs struct{ runner.Runner }

func (fakeLangs) Languages(context.Context) ([]string, error) {
	return []string{"python", "cpp", "java"}, nil
}

func seedDSA(t *testing.T, e *env, difficulty string) string {
	ctx := context.Background()
	key := fmt.Sprintf("t-%d", time.Now().UnixNano())
	if _, err := e.pool.Exec(ctx, `insert into mcq_topics (key, name, area, position) values ($1, 'T', 'dsa', 0) on conflict do nothing`, key); err != nil {
		t.Fatal(err)
	}
	tests, _ := json.Marshal([]map[string]any{
		{"name": "small", "input": "1 2\n", "expected": "3", "hidden": false},
		{"name": "negative", "input": "-5 2\n", "expected": "-3", "hidden": false},
		{"name": "secret one", "input": "1000 2000\n", "expected": "3000", "hidden": true},
		{"name": "secret two", "input": "7 8\n", "expected": "15", "hidden": true},
	})
	var id string
	err := e.pool.QueryRow(ctx, `insert into code_problems (topic_key, kind, language, runner, title, difficulty, statement, starter, tests, solution, hash)
		values ($1, 'dsa', 'stdio', 'server', 'Sum of two numbers', $2, 'Read two integers and print their sum.', '{}', $3, '{"main.py":"print(sum(map(int, input().split())))"}', $4) returning id`,
		key, difficulty, tests, key).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestDSAInterviewEndToEnd(t *testing.T) {
	e := newEnvWith(t, Config{Enabled: true, VoiceURL: "wss://x", Rounds: []string{"dsa"}, CodeRounds: true}, func(s *Store) {})
	e.h.WithRunner(fakeLangs{sumRunner()})
	e.pool.Exec(context.Background(), `delete from code_problems where kind = 'dsa'`)
	seedDSA(t, e, "medium")
	a, b := e.user(), e.user()
	r := a.resume("A")
	var s Session
	a.do("POST", "/api/interviews", map[string]any{"resumeId": r, "round": "dsa", "minutes": 45}, &s, 201)
	e.h.Wait()
	if !strings.HasPrefix(s.ProblemRef, "") || CodeKind(sessionRef(t, e, s.ID)) != "dsa" {
		t.Fatalf("no problem picked")
	}

	// The code tool's view: statement, examples from the visible tests only, starters for the languages the runner has.
	var info struct {
		Kind        string
		Title       string
		Examples    []codeExample
		HiddenCount int
		Languages   []string
		Starters    map[string]string
		Runs        []Run
	}
	var raw json.RawMessage
	a.do("GET", "/api/interviews/"+s.ID+"/code", nil, &raw, 200)
	_ = json.Unmarshal(raw, &info)
	if info.Kind != "dsa" || len(info.Examples) != 2 || info.HiddenCount != 2 || len(info.Languages) != 3 || !strings.Contains(info.Starters["python"], "def solve") {
		t.Fatalf("%s", raw)
	}
	for _, leak := range []string{"secret", "1000", "3000", "solution", "print(sum"} {
		if strings.Contains(string(raw), leak) {
			t.Fatalf("the code view leaks %q: %s", leak, raw)
		}
	}
	b.do("GET", "/api/interviews/"+s.ID+"/code", nil, nil, 404)

	// Runs only while the interview is in progress.
	a.do("POST", "/api/interviews/"+s.ID+"/runs", map[string]any{"language": "python", "source": "CORRECT"}, nil, 409)
	ctx := context.Background()
	if _, err := e.store.LoadCall(ctx, a.id, s.ID); err != nil {
		t.Fatal(err)
	}
	type result struct {
		Tests         []testView
		Passed, Total int
		Run           Run
	}
	var res result
	// Run: visible tests only.
	a.do("POST", "/api/interviews/"+s.ID+"/runs", map[string]any{"language": "python", "source": "CORRECT"}, &res, 200)
	if res.Total != 2 || res.Passed != 2 || res.Run.Submitted {
		t.Fatalf("a run checks the visible tests: %+v", res)
	}
	// Submit: every test, but hidden ones show only pass or fail.
	var rawRes json.RawMessage
	a.do("POST", "/api/interviews/"+s.ID+"/runs", map[string]any{"language": "python", "source": "CORRECT", "submit": true}, &rawRes, 200)
	_ = json.Unmarshal(rawRes, &res)
	if res.Total != 4 || res.Passed != 4 || !res.Run.Submitted {
		t.Fatalf("a submit checks everything: %+v", res)
	}
	for _, leak := range []string{"secret", "1000", "3000", "2000"} {
		if strings.Contains(string(rawRes), leak) {
			t.Fatalf("a hidden test leaked %q: %s", leak, rawRes)
		}
	}
	a.do("POST", "/api/interviews/"+s.ID+"/runs", map[string]any{"language": "python", "source": "WRONG", "submit": true}, &rawRes, 200)
	_ = json.Unmarshal(rawRes, &res)
	if res.Passed != 0 || strings.Contains(string(rawRes), "secret") {
		t.Fatalf("%s", rawRes)
	}
	a.do("POST", "/api/interviews/"+s.ID+"/runs", map[string]any{"language": "cpp", "source": "NOCOMPILE"}, &rawRes, 200)
	if !strings.Contains(string(rawRes), "compile_error") || !strings.Contains(string(rawRes), "expected ';'") {
		t.Fatalf("a compile error must be shown to the person: %s", rawRes)
	}
	a.do("POST", "/api/interviews/"+s.ID+"/runs", map[string]any{"language": "python", "source": "SPIN"}, &rawRes, 200)
	if !strings.Contains(string(rawRes), "time_limit") {
		t.Fatalf("%s", rawRes)
	}
	// Mistakes by the caller.
	a.do("POST", "/api/interviews/"+s.ID+"/runs", map[string]any{"language": "cobol", "source": "x"}, nil, 422)
	a.do("POST", "/api/interviews/"+s.ID+"/runs", map[string]any{"language": "python", "source": "   "}, nil, 422)
	a.do("POST", "/api/interviews/"+s.ID+"/runs", map[string]any{"language": "python", "source": strings.Repeat("x", maxSource+1)}, nil, 422)
	// Someone else's interview.
	b.do("POST", "/api/interviews/"+s.ID+"/runs", map[string]any{"language": "python", "source": "CORRECT"}, nil, 404)

	// What the interviewer is told is the judge's own summary: counts, failing visible tests by name, hidden tests as a count only.
	runs, _ := e.store.Runs(ctx, a.id, s.ID)
	if len(runs) != 5 {
		t.Fatalf("%d runs stored", len(runs))
	}
	wrong := runs[2].Summary
	if !strings.Contains(wrong, "0 of 4") || !strings.Contains(wrong, "2 hidden test(s) fail") || !strings.Contains(wrong, "small") || strings.Contains(wrong, "secret") || strings.Contains(wrong, "1000") {
		t.Errorf("summary: %s", wrong)
	}
	if !strings.Contains(runs[3].Summary, "did not compile") {
		t.Errorf("summary: %s", runs[3].Summary)
	}

	// The report is counted by the server.
	sum := Summarize(runs, 2, 0)
	if sum.Runs != 5 || sum.Submits != 2 || sum.BestPassed != 4 || sum.Total != 4 || !sum.Solved || sum.Hints != 2 {
		t.Errorf("%+v", sum)
	}
	// The interviewer's view of the problem has no hidden test either.
	call, _ := e.store.LoadCall(ctx, a.id, s.ID)
	if call.Question.Title == "" || strings.Contains(call.Question.Hidden, "secret") || strings.Contains(call.Question.Hidden, "1000") || !strings.Contains(call.Question.Hidden, "2 hidden tests") {
		t.Errorf("%+v", call.Question)
	}
}

func sessionRef(t *testing.T, e *env, id string) string {
	var ref string
	if err := e.pool.QueryRow(context.Background(), `select problem_ref from interview_sessions where id = $1`, id).Scan(&ref); err != nil {
		t.Fatal(err)
	}
	return ref
}

func TestCodeRoundsAreShutWithoutARunnerOrProblems(t *testing.T) {
	// No runner configured: the round is "Soon" and can't be started.
	e := newEnv(t, Config{Enabled: true, VoiceURL: "wss://x", Rounds: []string{"dsa"}})
	a := e.user()
	a.do("POST", "/api/interviews", map[string]any{"resumeId": a.resume("A"), "round": "dsa", "minutes": 45}, nil, 422)
	// A runner, but an empty bank: asked nicely, not a crash.
	e2 := newEnvWith(t, Config{Enabled: true, VoiceURL: "wss://x", Rounds: []string{"dsa", "machine_coding"}, CodeRounds: true}, nil)
	e2.h.WithRunner(fakeLangs{sumRunner()})
	e2.pool.Exec(context.Background(), `delete from code_problems where kind = 'dsa'`)
	e2.pool.Exec(context.Background(), `delete from mc_problems`)
	u := e2.user()
	var body struct {
		Error struct{ Fields map[string]string }
	}
	u.do("POST", "/api/interviews", map[string]any{"resumeId": u.resume("A"), "round": "dsa", "minutes": 45}, &body, 422)
	u.do("POST", "/api/interviews", map[string]any{"resumeId": u.resume("A"), "round": "machine_coding", "minutes": 30}, nil, 422)
}

func TestRunnerOffline(t *testing.T) {
	e := newEnvWith(t, Config{Enabled: true, VoiceURL: "wss://x", Rounds: []string{"dsa"}, CodeRounds: true}, nil)
	e.h.WithRunner(deadRunner{})
	e.pool.Exec(context.Background(), `delete from code_problems where kind = 'dsa'`)
	seedDSA(t, e, "easy")
	a := e.user()
	var s Session
	a.do("POST", "/api/interviews", map[string]any{"resumeId": a.resume("A"), "round": "dsa", "minutes": 30}, &s, 201)
	e.h.Wait()
	e.store.LoadCall(context.Background(), a.id, s.ID)
	var body struct{ Error struct{ Code string } }
	a.do("POST", "/api/interviews/"+s.ID+"/runs", map[string]any{"language": "python", "source": "x"}, &body, 503)
	if body.Error.Code != "code_runs_offline" {
		t.Errorf("%+v", body)
	}
	var info struct{ Online bool }
	a.do("GET", "/api/interviews/"+s.ID+"/code", nil, &info, 200)
	if info.Online {
		t.Error("the code tool must know the runner is offline")
	}
}

type deadRunner struct{}

func (deadRunner) Run(context.Context, []runner.Job) ([]runner.Result, error) {
	return nil, fmt.Errorf("%w: down", runner.ErrUnavailable)
}
func (deadRunner) Languages(context.Context) ([]string, error) { return nil, runner.ErrUnavailable }

func TestDifficultyAndFreshProblems(t *testing.T) {
	cases := []struct {
		round, level string
		minutes      int
		first        string
	}{
		{"dsa", Junior, 45, "easy"}, {"dsa", Mid, 45, "medium"}, {"dsa", Mid, 30, "easy"}, {"dsa", Senior, 60, "hard"}, {"dsa", Junior, 30, "easy"},
		{"machine_coding", Junior, 30, "easy"}, {"machine_coding", Staff, 45, "hard"},
	}
	for _, c := range cases {
		if got := difficultyFor(c.round, c.level, c.minutes); got[0] != c.first || len(got) != 3 {
			t.Errorf("%v: %v", c, got)
		}
	}
	e := newEnv(t, Config{Enabled: true, VoiceURL: "wss://x", Rounds: []string{"dsa"}, CodeRounds: true})
	e.pool.Exec(context.Background(), `delete from code_problems where kind = 'dsa'`)
	first, second := seedDSA(t, e, "medium"), seedDSA(t, e, "medium")
	a := e.user()
	ctx := context.Background()
	p1, err := e.store.PickCodeProblem(ctx, a.id, "dsa", Mid, 45, "seed-1")
	if err != nil || p1 == "" {
		t.Fatalf("%q %v", p1, err)
	}
	// After having had one, the other comes next.
	e.pool.Exec(ctx, `insert into interview_sessions (user_id, round, level, level_source, chosen_minutes, problem_ref, status) values ($1, 'dsa', 'mid', 'chosen', 45, $2, 'ended')`, a.id, p1)
	p2, _ := e.store.PickCodeProblem(ctx, a.id, "dsa", Mid, 45, "seed-1")
	if p2 == p1 || (p2 != "dsa:"+first && p2 != "dsa:"+second) {
		t.Errorf("%s then %s", p1, p2)
	}
}

// harnessRunner answers the harness program of a machine coding problem: it finds the marker in the program and reports every test as passed
// when the source says PASS, or the first as failed when it says FAIL.
func harnessRunner() runner.Runner {
	re := regexp.MustCompile(`@@PYPR-[0-9a-f]+@@`)
	return runner.Fake(func(j runner.Job) runner.Result {
		marker := re.FindString(j.Source)
		n := len(regexp.MustCompile(`(?m)^\[".*", async \(\) => \{$`).FindAllString(j.Source, -1))
		var out []map[string]any
		for i := 0; i < n; i++ {
			ok := !(strings.Contains(j.Source, "FAIL") && i == 0)
			o := map[string]any{"ok": ok}
			if !ok {
				o["error"] = "expected 2, got 1"
			}
			out = append(out, o)
		}
		b, _ := json.Marshal(out)
		return runner.Result{Verdict: runner.Ran, Stdout: "\n" + marker + string(b)}
	})
}

func seedMachine(t *testing.T, e *env) string {
	stages, _ := json.Marshal([]map[string]any{
		{"n": 1, "title": "Basics", "requirements": "Add and get.", "hints": []string{"use a Map"}, "tests": []map[string]any{
			{"name": "adds", "code": "assert.ok(true)", "hidden": false}, {"name": "secret basics", "code": "assert.ok(true)", "hidden": true}}},
		{"n": 2, "title": "Expiry", "requirements": "Entries expire after a TTL.", "hints": []string{}, "tests": []map[string]any{
			{"name": "expires", "code": "assert.ok(true)", "hidden": false}}},
	})
	var id string
	err := e.pool.QueryRow(context.Background(), `insert into mc_problems (slug, category, title, difficulty, summary, statement, starter, stages, solutions, hash)
		values ($1, 'utility', 'Cache with expiry', 'medium', 'A cache.', 'Build an in-memory cache.', '{"index.js":"// start here\n"}', $2, '{"1":"SECRET SOLUTION"}', $1) returning id`,
		fmt.Sprintf("t-%d", time.Now().UnixNano()), stages).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestMachineCodingStagesOpenInOrder(t *testing.T) {
	e := newEnvWith(t, Config{Enabled: true, VoiceURL: "wss://x", Rounds: []string{"machine_coding"}, CodeRounds: true}, nil)
	e.h.WithRunner(harnessRunner())
	e.pool.Exec(context.Background(), `delete from mc_problems`)
	seedMachine(t, e)
	a := e.user()
	var s Session
	a.do("POST", "/api/interviews", map[string]any{"resumeId": a.resume("A"), "round": "machine_coding", "minutes": 30}, &s, 201)
	e.h.Wait()
	ctx := context.Background()
	e.store.LoadCall(ctx, a.id, s.ID)

	var raw json.RawMessage
	a.do("GET", "/api/interviews/"+s.ID+"/code", nil, &raw, 200)
	var info codeInfo
	_ = json.Unmarshal(raw, &info)
	if info.Kind != "machine" || len(info.Stages) != 1 || info.Total != 2 || info.Cleared != 0 || info.Files["index.js"] == "" {
		t.Fatalf("only stage 1 is open at first: %s", raw)
	}
	if strings.Contains(string(raw), "Expiry") || strings.Contains(string(raw), "SECRET") || strings.Contains(string(raw), "secret basics") {
		t.Fatalf("a later stage, a solution or a hidden test leaked: %s", raw)
	}
	// Stage 2 can't be run before stage 1 is cleared.
	a.do("POST", "/api/interviews/"+s.ID+"/runs", map[string]any{"source": "PASS", "stage": 2}, nil, 422)
	// A failing submit does not clear it.
	var res struct {
		Cleared       bool
		Passed, Total int
		Stage         int
	}
	a.do("POST", "/api/interviews/"+s.ID+"/runs", map[string]any{"source": "FAIL", "submit": true}, &res, 200)
	if res.Cleared || res.Passed != 1 || res.Total != 2 || res.Stage != 1 {
		t.Fatalf("%+v", res)
	}
	// A passing run (not a submit) does not clear it either: only a submit of every test counts.
	a.do("POST", "/api/interviews/"+s.ID+"/runs", map[string]any{"source": "PASS"}, &res, 200)
	if res.Cleared {
		t.Fatalf("a run of the visible tests must not clear a stage: %+v", res)
	}
	a.do("POST", "/api/interviews/"+s.ID+"/runs", map[string]any{"source": "PASS", "submit": true}, &res, 200)
	if !res.Cleared || res.Passed != 2 {
		t.Fatalf("%+v", res)
	}
	a.do("GET", "/api/interviews/"+s.ID+"/code", nil, &raw, 200)
	_ = json.Unmarshal(raw, &info)
	if len(info.Stages) != 2 || info.Cleared != 1 || info.Stages[1].Title != "Expiry" {
		t.Fatalf("stage 2 opens once stage 1 is cleared: %s", raw)
	}
	a.do("POST", "/api/interviews/"+s.ID+"/runs", map[string]any{"source": "PASS", "stage": 2, "submit": true}, &res, 200)
	if !res.Cleared || res.Stage != 2 {
		t.Fatalf("%+v", res)
	}
	runs, _ := e.store.Runs(ctx, a.id, s.ID)
	sum := Summarize(runs, 0, 2)
	if sum.Cleared != 2 || !sum.Solved || sum.Stages != 2 {
		t.Errorf("%+v", sum)
	}
	call, _ := e.store.LoadCall(ctx, a.id, s.ID)
	if !strings.Contains(call.Question.Hidden, "Stage 2, Expiry") || strings.Contains(call.Question.Hidden, "SECRET") {
		t.Errorf("the interviewer must know every stage: %s", call.Question.Hidden)
	}
}
