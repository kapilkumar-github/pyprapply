package interview

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)

func TestLevelFor(t *testing.T) {
	cases := []struct {
		title string
		years float64
		has   bool
		want  string
	}{
		{"Senior Backend Engineer", 1, true, Senior}, // the title wins over years
		{"Software Engineer", 1.5, true, Junior},
		{"Software Engineer", 3, true, Mid},
		{"Software Engineer", 6, true, Senior},
		{"Software Engineer", 12, true, Staff},
		{"Staff Engineer", 4, true, Staff},
		{"Principal Engineer", 4, true, Staff},
		{"Engineering Director", 3, true, Staff},
		{"Junior Developer", 10, true, Junior},
		{"Engineering Manager", 7, true, Senior}, // a manager goes by years
		{"Developer", 0, false, Mid},
		{"Team Lead", 0, false, Senior},
	}
	for _, c := range cases {
		if got := LevelFor(c.title, c.years, c.has); got != c.want {
			t.Errorf("LevelFor(%q, %v, %v) = %s, want %s", c.title, c.years, c.has, got, c.want)
		}
	}
}

func TestExperienceYearsCountsOverlapOnce(t *testing.T) {
	jobs := []experienceEntry{
		{StartDate: "2018-01", EndDate: "2020-01"}, // 24 months
		{StartDate: "2019-06", EndDate: "2021-01"}, // overlaps: the union runs to 2021-01, 36 months
		{StartDate: "2022-01", Current: true},      // to Dec 2026: 59 months
		{StartDate: "garbage", EndDate: "2020-01"}, // ignored
		{StartDate: "2023-05", EndDate: "2023-01"}, // ends before it starts: ignored
	}
	got, ok := ExperienceYears(jobs, now)
	if !ok || got != 7.9 { // (36 + 59) / 12
		t.Fatalf("got %v %v, want 7.9", got, ok)
	}
	if _, ok := ExperienceYears([]experienceEntry{{StartDate: "x"}}, now); ok {
		t.Error("no usable dates must report not ok")
	}
}

const resumeJSON = `{
 "personalInfo": {"fullName": "Ada Lovelace", "jobTitle": "Backend Engineer", "email": "ada@example.com", "phone": "+91 98765 43210",
   "linkedin": "linkedin.com/in/ada", "summary": {"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Builds payment systems. Reach me at ada@example.com or https://ada.dev"}]}]}},
 "experience": [
  {"position": "Senior Engineer", "company": "Acme", "startDate": "2020-01", "endDate": "", "current": true,
   "description": {"type":"doc","content":[{"type":"bulletList","content":[{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"Cut p99 latency from 800 ms to 120 ms"}]}]}]}]}},
  {"position": "Secret Job", "company": "Hidden Inc", "startDate": "2015-01", "endDate": "2016-01", "hidden": true}
 ],
 "skills": [{"name": "Languages", "skills": "Go, TypeScript"}],
 "references": [{"name": "Grace Hopper", "contact": "grace@navy.mil"}]
}`

func TestResumeContextKeepsWorkAndDropsContacts(t *testing.T) {
	got := ResumeContext(json.RawMessage(resumeJSON))
	for _, want := range []string{"Senior Engineer at Acme", "Cut p99 latency from 800 ms to 120 ms", "Go, TypeScript", "Builds payment systems"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	for _, bad := range []string{"ada@example.com", "98765", "https://ada.dev", "linkedin", "Hidden Inc", "Secret Job", "Grace", "navy.mil", "Ada Lovelace"} {
		if strings.Contains(got, bad) {
			t.Errorf("leaked %q in:\n%s", bad, got)
		}
	}
}

func TestDetectUsesCurrentRoleTitle(t *testing.T) {
	level, years, title := Detect(json.RawMessage(resumeJSON), now)
	if level != Senior || title != "Senior Engineer" || years < 6 {
		t.Errorf("got %s %.1f %q", level, years, title)
	}
	if level, _, _ := Detect(json.RawMessage(`not json`), now); level != Mid {
		t.Errorf("a broken resume must default to mid, got %s", level)
	}
}

func TestRounds(t *testing.T) {
	hm, _ := Lookup("hiring_manager")
	if !hm.Implemented() || !hm.AllowsLength(15) || !hm.AllowsLength(30) || hm.AllowsLength(45) {
		t.Fatalf("hiring manager lengths wrong: %+v", hm.Lengths)
	}
	for _, l := range hm.Lengths {
		sum := 0
		for _, p := range hm.Parts[l] {
			sum += p.Minutes
		}
		if sum != l {
			t.Errorf("parts for %d minutes add up to %d", l, sum)
		}
	}
	hr, _ := Lookup("hr")
	if !hr.Implemented() {
		t.Error("hr is built")
	}
	for _, l := range hr.Lengths {
		sum := 0
		for _, p := range hr.Parts[l] {
			sum += p.Minutes
		}
		if sum != l {
			t.Errorf("hr parts for %d minutes add up to %d", l, sum)
		}
	}
	if !(Config{Rounds: []string{"dsa"}}).roundOn("hr") && (Config{Rounds: []string{"dsa"}, CodeRounds: false}).roundOn("dsa") {
		t.Error("a code round needs the code runner")
	}
	if !(Config{Rounds: []string{"dsa", "machine_coding"}, CodeRounds: true}).roundOn("dsa") || !(Config{Rounds: []string{"machine_coding"}, CodeRounds: true}).roundOn("machine_coding") {
		t.Error("a code round opens when it is built, listed and a runner exists")
	}
	if len(All()) != 7 {
		t.Errorf("want 7 rounds, got %d", len(All()))
	}
}

func TestEveryBuiltRoundHasPartsThatAddUpAndAreasToScore(t *testing.T) {
	built := 0
	for _, r := range All() {
		if !r.Implemented() {
			continue
		}
		built++
		if len(r.Areas) < 5 || r.Style == "" {
			t.Errorf("%s needs areas to score and a style", r.Key)
		}
		for _, l := range r.Lengths {
			sum := 0
			for _, p := range r.Parts[l] {
				sum += p.Minutes
				if p.Goal == "" {
					t.Errorf("%s %d: part %q has no goal", r.Key, l, p.Name)
				}
			}
			if sum != l {
				t.Errorf("%s: parts for %d minutes add up to %d", r.Key, l, sum)
			}
		}
	}
	if built != 7 {
		t.Errorf("%d rounds are built", built)
	}
}

func TestPlanPartAt(t *testing.T) {
	hm, _ := Lookup("hiring_manager")
	p, err := BuiltinPlan(hm, 30)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		at   time.Duration
		part string
		left time.Duration
	}{
		{0, "Introduction", 2 * time.Minute},
		{90 * time.Second, "Introduction", 30 * time.Second},
		{2 * time.Minute, "One project in depth", 10 * time.Minute},
		{29 * time.Minute, "Close", time.Minute},
		{45 * time.Minute, "Close", 0}, // past the end stays in the last part
	}
	for _, c := range cases {
		i, left := p.PartAt(c.at)
		if p.Parts[i].Name != c.part || left != c.left {
			t.Errorf("at %v: got %s with %v left, want %s with %v", c.at, p.Parts[i].Name, left, c.part, c.left)
		}
	}
	if _, err := BuiltinPlan(hm, 45); err == nil {
		t.Error("a length the round doesn't offer must fail")
	}
}

func TestRedact(t *testing.T) {
	got := Redact("mail a.b+c@x.co, call +1 (415) 555-0100, see www.me.dev/page and https://x.io")
	for _, bad := range []string{"@x.co", "555-0100", "me.dev", "x.io"} {
		if strings.Contains(got, bad) {
			t.Errorf("leaked %q: %s", bad, got)
		}
	}
	if Redact("Cut latency by 40 percent in 2023") != "Cut latency by 40 percent in 2023" {
		t.Error("ordinary numbers must survive")
	}
}

func TestConfigGate(t *testing.T) {
	c := Config{Enabled: true, AllowEmails: []string{"me@example.com"}}
	if !c.allows("ME@example.com"[:0]+"me@example.com") || c.allows("other@example.com") {
		t.Error("allow list wrong")
	}
	if (Config{}).allows("me@example.com") {
		t.Error("disabled feature must allow nobody")
	}
	if !c.roundOn("hiring_manager") || c.roundOn("dsa") || c.roundOn("nope") {
		t.Error("only the implemented default round is on")
	}
	if !(Config{Rounds: []string{"hiring_manager", "hr"}}).roundOn("hr") || (Config{Rounds: []string{"hiring_manager", "dsa"}}).roundOn("dsa") || (Config{}).roundOn("hr") {
		t.Error("a round opens only when it is built, listed and, for code, a runner exists")
	}
}
