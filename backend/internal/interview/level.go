package interview

import (
	"encoding/json"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Levels, from the market-standard table in PRD section 4.3.
const (
	Junior = "junior"
	Mid    = "mid"
	Senior = "senior"
	Staff  = "staff"
)

var Levels = []string{Junior, Mid, Senior, Staff}

var (
	reStaffUp = regexp.MustCompile(`\b(staff|principal|distinguished|director|head of|vp)\b`)
	reSenior  = regexp.MustCompile(`\b(senior|sr|lead)\b`)
	reJunior  = regexp.MustCompile(`\b(junior|jr|intern|trainee|associate)\b`)
)

// LevelFor picks the level from the latest job title and years of experience. The title wins when they disagree
// (PRD section 4.3). Without a title cue it goes by years; with neither it assumes mid.
func LevelFor(title string, years float64, hasYears bool) string {
	t := strings.ToLower(title)
	switch {
	case reStaffUp.MatchString(t):
		return Staff
	case reSenior.MatchString(t):
		return Senior
	case reJunior.MatchString(t):
		return Junior
	case !hasYears:
		return Mid
	case years < 2:
		return Junior
	case years < 5:
		return Mid
	case years < 9:
		return Senior
	default:
		return Staff
	}
}

// ExperienceYears is the total time covered by dated experience entries, overlapping jobs counted once. The same rule as
// experienceYears in the web app. ok is false when no entry has usable dates.
func ExperienceYears(experience []experienceEntry, now time.Time) (years float64, ok bool) {
	month := func(d string) (int, bool) {
		if len(d) != 7 || d[4] != '-' {
			return 0, false
		}
		y, m := atoi(d[:4]), atoi(d[5:])
		if y == 0 || m < 1 || m > 12 {
			return 0, false
		}
		return y*12 + m - 1, true
	}
	type span struct{ s, e int }
	var spans []span
	for _, e := range experience {
		s, okS := month(e.StartDate)
		if !okS {
			continue
		}
		end, okE := month(e.EndDate)
		if e.Current {
			end, okE = now.Year()*12+int(now.Month())-1, true
		}
		if okE && end >= s {
			spans = append(spans, span{s, end})
		}
	}
	if len(spans) == 0 {
		return 0, false
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i].s < spans[j].s })
	total, cur := 0, spans[0]
	for _, sp := range spans[1:] {
		if sp.s <= cur.e {
			cur.e = max(cur.e, sp.e)
		} else {
			total += cur.e - cur.s
			cur = sp
		}
	}
	total += cur.e - cur.s
	return math.Round(float64(total)/12*10) / 10, true
}

func atoi(s string) int {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int(c-'0')
	}
	return n
}

// Detect reads a stored resume and returns its level, years of experience and latest job title.
func Detect(data json.RawMessage, now time.Time) (level string, years float64, title string) {
	r := parseResume(data)
	title = r.latestTitle()
	y, ok := ExperienceYears(r.Experience, now)
	return LevelFor(title, y, ok), y, title
}
