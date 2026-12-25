package interview

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"pypr/backend/internal/auth"
	"pypr/backend/internal/codeprob"
	"pypr/backend/internal/httpx"
	"pypr/backend/internal/machine"
	"pypr/backend/internal/runner"
)

type languager interface {
	Languages(ctx context.Context) ([]string, error)
}

// languages are those the code runner can run, in the order a person expects. When the runner can't say, there are none and runs are offline.
func (h *Handler) languages(ctx context.Context) []string {
	if l, ok := h.runner.(languager); ok {
		got, err := l.Languages(ctx)
		if err != nil {
			return nil
		}
		var out []string
		for _, want := range runner.AllLanguages {
			if slices.Contains(got, want) {
				out = append(out, want)
			}
		}
		return out
	}
	if h.runner != nil {
		return runner.Languages
	}
	return nil
}

type codeExample struct {
	Input    string `json:"input"`
	Expected string `json:"expected"`
}

type stageView struct {
	N            int    `json:"n"`
	Title        string `json:"title"`
	Requirements string `json:"requirements"`
}

type codeInfo struct {
	Kind       string            `json:"kind"`
	Title      string            `json:"title"`
	Statement  string            `json:"statement"`
	Difficulty string            `json:"difficulty"`
	Online     bool              `json:"online"`
	Languages  []string          `json:"languages"`
	Starters   map[string]string `json:"starters"`
	// DSA
	Examples    []codeExample `json:"examples,omitempty"`
	HiddenCount int           `json:"hiddenCount,omitempty"`
	// Machine coding: the stages open so far (the next opens when the last is cleared), how many there are, and the starting files.
	Stages  []stageView       `json:"stages,omitempty"`
	Total   int               `json:"totalStages,omitempty"`
	Cleared int               `json:"cleared,omitempty"`
	Files   map[string]string `json:"files,omitempty"`
	Runs    []Run             `json:"runs"`
}

// codeView is what the code tool shows: the problem, examples from the visible tests, starter code and past runs. Hidden tests, their inputs and
// outputs, and any reference solution are never in it.
func (h *Handler) codeView(w http.ResponseWriter, r *http.Request) {
	uid, id := auth.UserFrom(r.Context()).ID, r.PathValue("id")
	sess, err := h.store.Get(r.Context(), uid, id)
	if err != nil {
		h.fail(w, err)
		return
	}
	if CodeKind(sess.ProblemRef) == "" {
		notFound(w)
		return
	}
	cp, err := h.store.LoadCode(r.Context(), sess.ProblemRef)
	if err != nil {
		h.fail(w, err)
		return
	}
	runs, err := h.store.Runs(r.Context(), uid, id)
	if err != nil {
		h.fail(w, err)
		return
	}
	langs := h.languages(r.Context())
	out := codeInfo{Kind: cp.Kind, Online: len(langs) > 0, Languages: nonNil(langs), Runs: runs, Starters: map[string]string{}}
	switch cp.Kind {
	case "dsa":
		p := cp.DSA
		out.Title, out.Statement, out.Difficulty = p.Title, p.Statement, p.Difficulty
		vis, hidden := p.PublicTests()
		out.HiddenCount = hidden
		for _, t := range vis {
			out.Examples = append(out.Examples, codeExample{Input: t.Input, Expected: t.Expected})
		}
		for _, l := range langs {
			out.Starters[l] = Starters[l]
		}
	case "machine":
		p := cp.MC
		out.Title, out.Statement, out.Difficulty = p.Title, p.Statement, p.Difficulty
		out.Total, out.Cleared = len(p.Stages), ClearedStage(runs)
		for _, st := range p.Stages {
			if st.N <= out.Cleared+1 {
				out.Stages = append(out.Stages, stageView{N: st.N, Title: st.Title, Requirements: st.Requirements})
			}
		}
		out.Files = p.Starter
		out.Languages = []string{"nodejs"}
		out.Online = h.runner != nil
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

type runInput struct {
	Language string `json:"language"`
	Source   string `json:"source"`
	Submit   bool   `json:"submit"`
	Stage    int    `json:"stage"`
}

type testView struct {
	Name    string `json:"name"`
	Hidden  bool   `json:"hidden"`
	Verdict string `json:"verdict"`
	TimeMs  int    `json:"timeMs"`
	// Input, Expected, Output and Error are for visible tests only.
	Input    string `json:"input,omitempty"`
	Expected string `json:"expected,omitempty"`
	Output   string `json:"output,omitempty"`
	Error    string `json:"error,omitempty"`
	Stage    int    `json:"stage,omitempty"`
}

type runOutput struct {
	Tests   []testView `json:"tests"`
	Passed  int        `json:"passed"`
	Total   int        `json:"total"`
	Fatal   string     `json:"fatal,omitempty"`
	Cleared bool       `json:"cleared,omitempty"`
	Stage   int        `json:"stage,omitempty"`
	Run     Run        `json:"run"`
}

const maxSource = 64 << 10

// codeRun runs the person's code against the interview's problem and stores the result. The result comes from the judge, here on the server;
// the voice service reads it from the database, so what the interviewer is told can't be faked from the browser.
func (h *Handler) codeRun(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFrom(r.Context())
	var in runInput
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	sess, err := h.store.Get(r.Context(), user.ID, r.PathValue("id"))
	if err != nil {
		h.fail(w, err)
		return
	}
	if CodeKind(sess.ProblemRef) == "" {
		notFound(w)
		return
	}
	if sess.Status != "live" {
		httpx.WriteError(w, http.StatusConflict, "not_live", "Code can be run while the interview is in progress.")
		return
	}
	if strings.TrimSpace(in.Source) == "" || len(in.Source) > maxSource {
		httpx.WriteValidation(w, map[string]string{"source": "Write some code first, and keep it under 64 KB."})
		return
	}
	langs := h.languages(r.Context())
	if h.runner == nil || len(langs) == 0 {
		httpx.WriteError(w, http.StatusServiceUnavailable, "code_runs_offline", "Running code is offline right now. You can carry on as a discussion.")
		return
	}
	if !h.runs.Allow(user.ID) {
		httpx.WriteError(w, http.StatusTooManyRequests, "rate_limited", "You are running code very often. Wait a moment.")
		return
	}
	cp, err := h.store.LoadCode(r.Context(), sess.ProblemRef)
	if err != nil {
		h.fail(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 100*time.Second)
	defer cancel()
	elapsed := 0
	if sess.StartedAt != nil {
		elapsed = int(time.Since(*sess.StartedAt).Milliseconds())
	}
	run := Run{AtMS: elapsed, Language: in.Language, Submitted: in.Submit}
	var out runOutput
	switch cp.Kind {
	case "dsa":
		if !slices.Contains(langs, in.Language) {
			httpx.WriteValidation(w, map[string]string{"language": "Choose one of the languages offered."})
			return
		}
		res, err := codeprob.Judge(ctx, h.runner, cp.DSA.Stored(), in.Language, in.Source, in.Submit)
		if h.runFailed(w, err) {
			return
		}
		res = res.Redact()
		out = runOutput{Passed: res.Passed, Total: res.Total, Fatal: res.Fatal}
		for _, t := range res.Tests {
			out.Tests = append(out.Tests, testView{Name: hiddenName(t.Name, t.Hidden, len(out.Tests)), Hidden: t.Hidden, Verdict: t.Verdict, TimeMs: t.TimeMs, Input: t.Input, Expected: t.Expected, Output: t.Stdout, Error: t.Error})
		}
	case "machine":
		if in.Language != "" && in.Language != "nodejs" {
			httpx.WriteValidation(w, map[string]string{"language": "This problem is written in JavaScript."})
			return
		}
		run.Language = "nodejs"
		runs, err := h.store.Runs(r.Context(), user.ID, sess.ID)
		if err != nil {
			h.fail(w, err)
			return
		}
		cleared := ClearedStage(runs)
		stage := in.Stage
		if stage == 0 {
			stage = cleared + 1
		}
		if stage < 1 || stage > min(cleared+1, len(cp.MC.Stages)) {
			httpx.WriteValidation(w, map[string]string{"stage": "That stage isn't open yet."})
			return
		}
		res, err := machine.JudgeStage(ctx, h.runner, cp.MC, stage, in.Source, in.Submit)
		if h.runFailed(w, err) {
			return
		}
		out = runOutput{Passed: res.Passed, Total: res.Total, Fatal: res.Fatal, Cleared: res.Cleared, Stage: stage}
		for _, t := range res.Tests {
			out.Tests = append(out.Tests, testView{Name: hiddenName(t.Name, t.Hidden, len(out.Tests)), Hidden: t.Hidden, Verdict: t.Verdict, TimeMs: t.TimeMs, Error: t.Error, Stage: t.Stage})
		}
		run.Stage = stage
	}
	run.Passed, run.Total = out.Passed, out.Total
	run.Summary = summaryFor(out, in.Submit)
	if err := h.store.AddRun(r.Context(), user.ID, sess.ID, run, in.Source); err != nil {
		h.fail(w, err)
		return
	}
	if out.Tests == nil {
		out.Tests = []testView{}
	}
	out.Run = run
	httpx.WriteJSON(w, http.StatusOK, out)
}

func hiddenName(name string, hidden bool, n int) string {
	if hidden {
		return "Hidden test"
	}
	return name
}

func (h *Handler) runFailed(w http.ResponseWriter, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, runner.ErrUnavailable), errors.Is(err, context.DeadlineExceeded):
		httpx.WriteError(w, http.StatusServiceUnavailable, "code_runs_offline", "Running code is offline right now. You can carry on as a discussion.")
	case strings.Contains(err.Error(), "unsupported language"):
		httpx.WriteValidation(w, map[string]string{"language": "That language isn't available."})
	default:
		h.fail(w, err)
	}
	return true
}

// summaryFor is what the interviewer is told about a run: counts, the names of failing visible tests, a compile error, and how hidden tests
// went as a count only. Never a hidden test's input or output.
func summaryFor(o runOutput, submit bool) string {
	kind := "ran the visible tests"
	if submit {
		kind = "submitted, which checks every test including the hidden ones"
	}
	var b strings.Builder
	b.WriteString("The candidate " + kind + ": ")
	if o.Fatal != "" && o.Total == 0 {
		b.WriteString("it did not produce results. " + clipText(o.Fatal, 400))
		return b.String()
	}
	b.WriteString(itoa(o.Passed) + " of " + itoa(o.Total) + " passed.")
	hiddenFail, visibleFail := 0, []string{}
	compile := ""
	for _, t := range o.Tests {
		if t.Verdict == "compile_error" && compile == "" {
			compile = t.Error
		}
		if t.Verdict == "accepted" {
			continue
		}
		if t.Hidden {
			hiddenFail++
		} else {
			visibleFail = append(visibleFail, t.Name+" ("+strings.ReplaceAll(t.Verdict, "_", " ")+")")
		}
	}
	if compile != "" {
		b.WriteString(" It did not compile: " + clipText(compile, 300))
	}
	if len(visibleFail) > 0 {
		b.WriteString(" Failing visible tests: " + strings.Join(visibleFail[:min(5, len(visibleFail))], ", ") + ".")
	}
	if hiddenFail > 0 {
		b.WriteString(" " + itoa(hiddenFail) + " hidden test(s) fail (do not say what they check).")
	}
	if o.Cleared {
		b.WriteString(" Stage " + itoa(o.Stage) + " is cleared.")
	}
	return b.String()
}

func clipText(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		return s[:n] + "..."
	}
	return s
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var d []byte
	for n > 0 {
		d = append([]byte{byte('0' + n%10)}, d...)
		n /= 10
	}
	if neg {
		d = append([]byte{'-'}, d...)
	}
	return string(d)
}
