package machine

import (
	"context"
	"slices"
	"strings"

	"pypr/backend/internal/codeprob"
	"pypr/backend/internal/runner"
)

// StageTest is one test result. Hidden tests carry a verdict only.
type StageTest struct {
	Stage   int    `json:"stage"`
	Name    string `json:"name"`
	Hidden  bool   `json:"hidden"`
	Verdict string `json:"verdict"`
	TimeMs  int    `json:"timeMs"`
	Error   string `json:"error,omitempty"`
}

type JudgeResult struct {
	Tests        []StageTest `json:"tests"`
	Passed       int         `json:"passed"`
	Total        int         `json:"total"`
	Fatal        string      `json:"fatal,omitempty"`
	Console      string      `json:"console,omitempty"`
	Stage        int         `json:"stage"`
	Cleared      bool        `json:"cleared"`
	StageReached int         `json:"stageReached"`
}

// judge runs the learner's code against the tests of stages 1..stage, so a later stage cannot break an earlier one.
// Run (submit false) uses the visible tests only; Submit uses every test.
func judge(ctx context.Context, r runner.Runner, p Problem, stage int, source string, submit bool) (JudgeResult, error) {
	var tests []codeprob.Test
	var owner []int
	for _, st := range p.Stages {
		if st.N > stage {
			break
		}
		for _, t := range st.Tests {
			if submit || !t.Hidden {
				tests = append(tests, t)
				owner = append(owner, st.N)
			}
		}
	}
	program := source
	if p.Prelude != "" {
		program = p.Prelude + "\n" + source
	}
	out, err := codeprob.Judge(ctx, r, codeprob.Stored{Runner: codeprob.RunnerServer, Language: "nodejs", Tests: tests}, "nodejs", program, true)
	if err != nil {
		return JudgeResult{}, err
	}
	out = out.Redact()
	res := JudgeResult{Passed: out.Passed, Total: out.Total, Fatal: out.Fatal, Console: out.Console, Stage: stage, Tests: []StageTest{}}
	for i, t := range out.Tests {
		st := StageTest{Stage: owner[i], Name: t.Name, Hidden: t.Hidden, Verdict: t.Verdict, TimeMs: t.TimeMs, Error: t.Error}
		if t.Hidden {
			st.Name = ""
		}
		res.Tests = append(res.Tests, st)
	}
	// Only a full pass of every test counts as clearing the stage.
	res.Cleared = submit && out.Total > 0 && out.Passed == out.Total && out.Fatal == ""
	return res, nil
}

func stageOf(p Problem, n int) (Stage, bool) {
	i := slices.IndexFunc(p.Stages, func(s Stage) bool { return s.N == n })
	if i < 0 {
		return Stage{}, false
	}
	return p.Stages[i], true
}

func trim(s string) string { return strings.TrimSpace(s) }
