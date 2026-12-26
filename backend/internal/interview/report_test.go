package interview

import (
	"context"
	"errors"
	"strings"
	"testing"
)

var talk = strings.Repeat("We moved the payments core to services and I owned the rollout plan end to end. ", 40) // about 4 minutes of speech

func turns() []Turn {
	return []Turn{
		{Seq: 1, Role: "interviewer", Text: "Tell me about a project."},
		{Seq: 2, Role: "candidate", Text: "I led the migration and cut p99 latency from 800 ms to 120 ms. Um, we used Kafka. " + talk, EndedMS: 90000},
		{Seq: 3, Role: "interviewer", Text: "What was your part?"},
		{Seq: 4, Role: "candidate", Text: "I owned the rollout plan and the rollback plan.", EndedMS: 150000},
	}
}

func TestQuoteIn(t *testing.T) {
	text := "I led the migration, and cut p99 latency from 800 ms to 120 ms!"
	for _, q := range []string{"cut p99 latency from 800 ms to 120 ms", "I LED the migration and cut", "led  the  migration"} {
		if !QuoteIn(q, text) {
			t.Errorf("%q should match", q)
		}
	}
	for _, q := range []string{"cut latency from 800 ms to 120 ms", "I led the rewrite", "led the", "", "the migration and cut p99 latency to 90 ms"} {
		if QuoteIn(q, text) {
			t.Errorf("%q must not match", q)
		}
	}
	if QuoteIn("migration", "migration migration migration") {
		t.Error("a quote under three words is not evidence")
	}
}

func TestHabitsAreCounted(t *testing.T) {
	h := ComputeHabits(turns())
	if h.AnswerCount != 2 || h.LongestAnswer < 400 || h.TalkShare < 0.9 || h.FillerTop != "um" || h.FillersPer100 <= 0 || h.WithNumbersShare != 0.5 {
		t.Fatalf("%+v", h)
	}
	if h.LongestAnswerSecs != int(float64(h.LongestAnswer)/2.5) {
		t.Error("seconds are estimated from words")
	}
	if z := ComputeHabits(nil); z.AnswerCount != 0 || z.TalkShare != 0 {
		t.Errorf("%+v", z)
	}
}

func TestCoverage(t *testing.T) {
	hm, _ := Lookup("hiring_manager")
	c := CoverageOf(hm.Parts[30], 15*60) // 2 + 10 minutes done, 3 minutes into the conflict part
	reached := 0
	for _, x := range c {
		if x.Reached {
			reached++
		}
	}
	if reached != 3 || c[3].Reached {
		t.Fatalf("%+v", c)
	}
}

func ip(n int) *int { return &n }

func TestVerifyDropsWhatTheTranscriptDoesNotSupport(t *testing.T) {
	hm, _ := Lookup("hiring_manager")
	a := Assessment{
		Summary: "Strong on ownership. Contact me at x@y.com.",
		Scores: []Score{
			{Area: "Impact and evidence", Score: ip(4), Evidence: "cut p99 latency from 800 ms to 120 ms"},
			{Area: "Ownership", Score: ip(5), Evidence: "I single-handedly saved the company"}, // not said
			{Area: "Made up area", Score: ip(3), Evidence: "I led the migration and cut"},
			{Area: "Judgement", Score: ip(9), Evidence: "I owned the rollout plan and the rollback plan"}, // out of range
			{Area: "Impact and evidence", Score: ip(1), Evidence: "I led the migration and cut"},          // repeated area
		},
		Worked:   []Point{{Text: "Numbers", Quote: "cut p99 latency from 800 ms to 120 ms"}, {Text: "Invented", Quote: "we handled ten million users"}},
		Improve:  []Point{{Text: "Say what you decided", Quote: "I owned the rollout plan and the rollback plan"}},
		Tighter:  &Tighter{Original: "I owned the rollout plan and the rollback plan", Better: "I owned the rollout and rollback plans for the payments migration."},
		Practise: []string{"Give a number", "Name a trade-off", "Say what you'd change", "a fourth one"},
	}
	r, dropped := Verify(a, hm, turns())
	byArea := map[string]Score{}
	for _, s := range r.Scores {
		byArea[s.Area] = s
	}
	if len(r.Scores) != 5 {
		t.Fatalf("every area must appear once, got %d", len(r.Scores))
	}
	if s := byArea["Impact and evidence"]; s.Score == nil || *s.Score != 4 {
		t.Errorf("a supported score must stay: %+v", s)
	}
	if s := byArea["Ownership"]; s.Score != nil {
		t.Errorf("a score whose evidence wasn't said must become not covered: %+v", s)
	}
	if s := byArea["Judgement"]; s.Score != nil {
		t.Errorf("an out of range score must be dropped: %+v", s)
	}
	if len(r.Worked) != 1 || r.Worked[0].AtMS != 90000 || len(r.Improve) != 1 || r.Improve[0].AtMS != 150000 {
		t.Errorf("worked %+v improve %+v", r.Worked, r.Improve)
	}
	if r.Tighter == nil || len(r.Practise) != 3 || strings.Contains(r.Summary, "@") {
		t.Errorf("tighter %v practise %v summary %q", r.Tighter, r.Practise, r.Summary)
	}
	if dropped < 4 {
		t.Errorf("dropped %d", dropped)
	}
	// A quote taken from the interviewer isn't the candidate's.
	r2, _ := Verify(Assessment{Worked: []Point{{Text: "x", Quote: "Tell me about a project"}}}, hm, turns())
	if len(r2.Worked) != 0 {
		t.Error("an interviewer's words were accepted as the candidate's")
	}
}

type fakeAssessor struct {
	a   Assessment
	err error
}

func (f fakeAssessor) Assess(context.Context, AssessInput) (Assessment, error) { return f.a, f.err }

func TestBuildReport(t *testing.T) {
	hm, _ := Lookup("hiring_manager")
	plan, _ := BuiltinPlan(hm, 30)
	sess := Session{Round: "hiring_manager", Level: "senior", ChosenMinutes: 30, UsedSeconds: 15 * 60}

	short, err := BuildReport(context.Background(), sess, plan, turns()[:2], fakeAssessor{}, Extra{})
	_ = short
	if err != nil {
		t.Fatal(err)
	}
	r, _ := BuildReport(context.Background(), sess, plan, []Turn{{Role: "candidate", Text: "Hello there."}}, fakeAssessor{err: errors.New("must not be called")}, Extra{})
	if !r.Short || r.Assessed || len(r.Scores) != 0 || !strings.Contains(r.Summary, "too short") {
		t.Errorf("a talk under three minutes gets a short note, not scores: %+v", r)
	}

	r, err = BuildReport(context.Background(), sess, plan, turns(), fakeAssessor{a: Assessment{Summary: "Solid.", Worked: []Point{{Text: "n", Quote: "cut p99 latency from 800 ms to 120 ms"}}}}, Extra{})
	if err != nil || !r.Assessed || r.Short || len(r.Scores) != 5 || !strings.Contains(r.Summary, "ended before 3 of its 6 parts") || r.Notice == "" {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err = BuildReport(context.Background(), sess, plan, turns(), fakeAssessor{err: errors.New("model down")}, Extra{}); err == nil {
		t.Error("a model failure must be an error so the worker can retry")
	}
	r, _ = BuildReport(context.Background(), sess, plan, turns(), nil, Extra{})
	if r.Assessed || r.Habits.AnswerCount != 2 || !strings.Contains(r.Summary, "only what could be counted") {
		t.Errorf("no assessor: %+v", r)
	}
}

func TestDesignReportMarksTheBoardAndDropsNotesAboutThingsNotOnIt(t *testing.T) {
	hm, _ := Lookup("hld")
	plan, _ := BuiltinPlan(hm, 30)
	sess := Session{Round: "hld", Level: "senior", ChosenMinutes: 30, UsedSeconds: 30 * 60}
	q, _ := QuestionByRef("hld", "url-shortener")
	s := (&scene{}).box("c", 0, 0, "Client").box("g", 150, 0, "Order Service").box("d", 300, 0, "Postgres").arrow("1", "c", "g", "", "arrow").arrow("2", "g", "d", "", "arrow")
	a := Assessment{Summary: "Reasonable.", Design: []DesignNote{
		{Kind: "works", Component: "Postgres", Text: "A relational store fits the links and their owners."},
		{Kind: "risky", Component: "Kafka", Text: "Kafka will lag."},                         // not on the board
		{Kind: "missing", Text: "Nothing handles key collisions, which they said mattered."}, // missing needs no component
		{Kind: "nonsense", Component: "Client", Text: "x"},
	}}
	turnsWithTalk := turns()
	arts := []Artifact{{Tool: "board", Content: s.raw()}}
	r, err := BuildReport(context.Background(), sess, plan, turnsWithTalk, fakeAssessor{a: a}, Extra{Question: q, Artifacts: arts})
	if err != nil || r.Board == nil {
		t.Fatalf("%v %+v", err, r.Board)
	}
	if len(r.Board.Notes) != 2 || r.Board.Notes[0].Component != "Postgres" || len(r.Board.Notes[0].ElementID) != 1 || r.Board.Notes[1].Kind != "missing" {
		t.Fatalf("notes: %+v", r.Board.Notes)
	}
	// Markers count findings first, then notes, with no repeats.
	seen := map[int]bool{}
	for _, f := range r.Board.Findings {
		seen[f.Number] = true
	}
	for _, n := range r.Board.Notes {
		if seen[n.Number] || n.Number == 0 {
			t.Errorf("marker %d repeats or is zero", n.Number)
		}
		seen[n.Number] = true
	}
	if len(r.Board.Findings) == 0 {
		t.Error("the rules found nothing on a design with no cache or key generation")
	}
	if r.Dropped < 2 {
		t.Errorf("dropped %d", r.Dropped)
	}
	// A short talk still gets the drawing checked.
	short, _ := BuildReport(context.Background(), sess, plan, []Turn{{Role: "candidate", Text: "Hi"}}, nil, Extra{Question: q, Artifacts: arts})
	if !short.Short || short.Board == nil {
		t.Error("the checks of a board don't need a long talk")
	}
}

func TestMarshalReportNeverHasNullLists(t *testing.T) {
	raw := string(MarshalReport(Report{Summary: "x"}))
	for _, k := range []string{"scores", "worked", "improve", "practise", "coverage"} {
		if !strings.Contains(raw, `"`+k+`":[]`) {
			t.Errorf("%s must be an empty list, not null: %s", k, raw)
		}
	}
}
