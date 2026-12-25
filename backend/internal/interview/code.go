package interview

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"strings"

	"pypr/backend/internal/codeprob"
	"pypr/backend/internal/machine"
)

// Code rounds (DSA and machine coding). A problem is picked from the checked banks, never made up by a model live, because nobody has run its
// tests (PRD section 4.2). The problem reference is "dsa:<id>" or "mc:<id>".

const (
	refDSA     = "dsa:"
	refMachine = "mc:"
)

// CodeKind says what a problem reference points at: "dsa", "machine" or "".
func CodeKind(ref string) string {
	switch {
	case strings.HasPrefix(ref, refDSA):
		return "dsa"
	case strings.HasPrefix(ref, refMachine):
		return "machine"
	}
	return ""
}

func refID(ref string) string {
	if i := strings.IndexByte(ref, ':'); i >= 0 {
		return ref[i+1:]
	}
	return ref
}

// difficultyFor is the difficulty a round asks for at a level and length (PRD sections 4.1 and 4.3). A shorter interview is one step easier, a
// longer one one step harder.
func difficultyFor(round, level string, minutes int) []string {
	steps := []string{"easy", "medium", "hard"}
	base := map[string]int{Junior: 0, Mid: 1, Senior: 1, Staff: 1}[level]
	if round == "machine_coding" {
		base = map[string]int{Junior: 0, Mid: 1, Senior: 1, Staff: 2}[level]
	}
	switch {
	case minutes <= 30 && round == "dsa":
		base--
	case minutes >= 60 && round == "dsa":
		base++
	}
	base = max(0, min(2, base))
	// Prefer the wanted difficulty, then the nearest others, so a thin bank still gives a problem.
	order := []int{base}
	for d := 1; d <= 2; d++ {
		if base-d >= 0 {
			order = append(order, base-d)
		}
		if base+d <= 2 {
			order = append(order, base+d)
		}
	}
	out := make([]string, 0, 3)
	for _, i := range order {
		out = append(out, steps[i])
	}
	return out
}

// PickCodeProblem chooses a problem for a code round: the wanted difficulty if the bank has one the person hasn't had, then the next nearest.
// It returns "" when the bank has nothing, so the caller can say the round isn't ready.
func (s *Store) PickCodeProblem(ctx context.Context, userID, round, level string, minutes int, seed string) (string, error) {
	seen, err := s.SeenQuestions(ctx, userID, round)
	if err != nil {
		return "", err
	}
	for _, d := range difficultyFor(round, level, minutes) {
		var ids []string
		var prefix string
		if round == "dsa" {
			ids, err = codeprob.DSAIDs(ctx, s.DB, []string{d})
			prefix = refDSA
		} else {
			ids, err = machine.ProblemIDs(ctx, s.DB, []string{d})
			prefix = refMachine
		}
		if err != nil {
			return "", err
		}
		var fresh []string
		for _, id := range ids {
			if !seen[prefix+id] {
				fresh = append(fresh, id)
			}
		}
		if len(fresh) == 0 && d == difficultyFor(round, level, minutes)[2] {
			fresh = ids // everything seen across all difficulties: start over rather than refuse
		}
		if len(fresh) > 0 {
			h := fnv.New32a()
			h.Write([]byte(seed))
			return prefix + fresh[int(h.Sum32())%len(fresh)], nil
		}
	}
	return "", nil
}

// CodeProblem is a problem as the interview sees it. Only the Public part goes to a browser.
type CodeProblem struct {
	Kind string
	DSA  codeprob.DSAProblem
	MC   machine.Problem
}

func (s *Store) LoadCode(ctx context.Context, ref string) (CodeProblem, error) {
	switch CodeKind(ref) {
	case "dsa":
		p, err := codeprob.LoadDSA(ctx, s.DB, refID(ref))
		return CodeProblem{Kind: "dsa", DSA: p}, err
	case "machine":
		p, err := machine.LoadProblem(ctx, s.DB, refID(ref))
		return CodeProblem{Kind: "machine", MC: p}, err
	}
	return CodeProblem{}, fmt.Errorf("not a code problem: %q", ref)
}

// QuestionFor makes the interviewer's view of a code problem: the statement and what to do with it. Hidden tests' inputs and outputs and any
// reference solution are never in it.
func (c CodeProblem) QuestionFor(ref string) Question {
	switch c.Kind {
	case "dsa":
		p := c.DSA
		_, hidden := p.PublicTests()
		return Question{Ref: ref, Title: p.Title, Statement: p.Statement,
			Hidden: fmt.Sprintf("A %s problem. The candidate writes a complete program that reads standard input and prints the answer; %d hidden tests check it as well as the visible ones. "+
				"Do not state or hint at the hidden tests. Expect: restating the problem, an approach before code, its time and space cost, then correct code, then edge cases and testing. "+
				"Help only when asked or when they are stuck, starting with the smallest hint, and end a reply that gives a hint with [[hint]].", p.Difficulty, hidden)}
	case "machine":
		p := c.MC
		var b strings.Builder
		fmt.Fprintf(&b, "A staged problem (%s). Stages, in order. Introduce a stage aloud only when you are told the candidate cleared the one before it. Stage 1 is open now:\n", p.Difficulty)
		for _, st := range p.Stages {
			fmt.Fprintf(&b, "- Stage %d, %s: %s\n", st.N, st.Title, st.Requirements)
		}
		if len(p.Followups) > 0 {
			b.WriteString("Senior follow-ups you may ask once the code works: " + strings.Join(p.Followups, "; ") + "\n")
		}
		b.WriteString("Judge readability, tests, and how they handle a changed requirement. End a reply that gives a hint with [[hint]].")
		return Question{Ref: ref, Title: p.Title, Statement: p.Statement, Hidden: b.String()}
	}
	return Question{}
}

// Run is one run or submit of code in an interview.
type Run struct {
	ID        int64  `json:"id"`
	AtMS      int    `json:"atMs"`
	Language  string `json:"language"`
	Stage     int    `json:"stage"`
	Passed    int    `json:"passed"`
	Total     int    `json:"total"`
	Submitted bool   `json:"submitted"`
	Summary   string `json:"summary"`
}

// AddRun stores a run for an interview the user owns. It is only ever written by the API, from the judge's own result.
func (s *Store) AddRun(ctx context.Context, userID, id string, r Run, source string) error {
	_, err := s.DB.Exec(ctx, `insert into interview_code_runs (session_id, at_ms, language, source, stage, passed, total, submitted, summary)
		select $1, $3, $4, $5, $6, $7, $8, $9, $10 where exists (select 1 from interview_sessions where id = $1 and user_id = $2)`,
		id, userID, r.AtMS, r.Language, truncate(source, 64<<10), r.Stage, r.Passed, r.Total, r.Submitted, r.Summary)
	return err
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// Runs lists an interview's runs, oldest first, without the source.
func (s *Store) Runs(ctx context.Context, userID, id string) ([]Run, error) {
	rows, err := s.DB.Query(ctx, `select r.id, r.at_ms, r.language, r.stage, r.passed, r.total, r.submitted, r.summary
		from interview_code_runs r join interview_sessions s on s.id = r.session_id where r.session_id = $1 and s.user_id = $2 order by r.id`, id, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Run{}
	for rows.Next() {
		var r Run
		if err := rows.Scan(&r.ID, &r.AtMS, &r.Language, &r.Stage, &r.Passed, &r.Total, &r.Submitted, &r.Summary); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ClearedStage is the highest stage whose tests all passed on a submit.
func ClearedStage(runs []Run) int {
	n := 0
	for _, r := range runs {
		if r.Submitted && r.Total > 0 && r.Passed == r.Total && r.Stage > n {
			n = r.Stage
		}
	}
	return n
}

// CodeSummary is what the report says about code, counted by the server from the runs.
type CodeSummary struct {
	Runs       int  `json:"runs"`
	Submits    int  `json:"submits"`
	BestPassed int  `json:"bestPassed"`
	Total      int  `json:"total"`
	Solved     bool `json:"solved"`
	Stages     int  `json:"stages,omitempty"`
	Cleared    int  `json:"stagesCleared,omitempty"`
	Hints      int  `json:"hints"`
}

// Summarize counts runs and hints. For machine coding the stage totals come from the problem.
func Summarize(runs []Run, hints, stages int) *CodeSummary {
	c := &CodeSummary{Hints: hints, Stages: stages, Cleared: ClearedStage(runs)}
	best := -1.0
	for _, r := range runs {
		c.Runs++
		if !r.Submitted || r.Total == 0 {
			continue
		}
		c.Submits++
		if ratio := float64(r.Passed) / float64(r.Total); ratio > best {
			best, c.BestPassed, c.Total = ratio, r.Passed, r.Total
		}
		if r.Passed == r.Total && (stages == 0 || r.Stage == stages) {
			c.Solved = true
		}
	}
	return c
}

// Hints counts how many times the interviewer gave a hint, from the events the call recorded.
func (s *Store) Hints(ctx context.Context, userID, id string) (int, error) {
	var n int
	err := s.DB.QueryRow(ctx, `select count(*) from interview_events e join interview_sessions s on s.id = e.session_id
		where e.session_id = $1 and s.user_id = $2 and e.kind = 'hint'`, id, userID).Scan(&n)
	return n, err
}

// Starter code, one file for each language. The person writes solve; the rest reads standard input and prints (PRD section 5.5), so they
// only write the function, as on LeetCode.
var Starters = map[string]string{
	"python":     "import sys\n\n\ndef solve(data: str) -> str:\n    # data is everything on standard input. Return what to print.\n    return \"\"\n\n\nif __name__ == \"__main__\":\n    print(solve(sys.stdin.read()))\n",
	"nodejs":     "// data is everything on standard input. Return what to print.\nfunction solve(data) {\n  return \"\"\n}\n\nconsole.log(solve(require(\"fs\").readFileSync(0, \"utf8\")))\n",
	"typescript": "// data is everything on standard input. Return what to print.\nfunction solve(data: string): string {\n  return \"\"\n}\n\nconsole.log(solve(require(\"fs\").readFileSync(0, \"utf8\")))\n",
	"cpp":        "#include <bits/stdc++.h>\nusing namespace std;\n\n// data is everything on standard input. Return what to print.\nstring solve(const string& data) {\n    return \"\";\n}\n\nint main() {\n    string data((istreambuf_iterator<char>(cin)), istreambuf_iterator<char>());\n    cout << solve(data) << endl;\n}\n",
	"go":         "package main\n\nimport (\n\t\"fmt\"\n\t\"io\"\n\t\"os\"\n)\n\n// data is everything on standard input. Return what to print.\nfunc solve(data string) string {\n\treturn \"\"\n}\n\nfunc main() {\n\tb, _ := io.ReadAll(os.Stdin)\n\tfmt.Println(solve(string(b)))\n}\n",
	"java":       "import java.io.*;\n\npublic class Main {\n    // data is everything on standard input. Return what to print.\n    static String solve(String data) {\n        return \"\";\n    }\n\n    public static void main(String[] args) throws IOException {\n        System.out.println(solve(new String(System.in.readAllBytes())));\n    }\n}\n",
}

var _ = json.Marshal
