package interview

import (
	"encoding/json"
	"regexp"
	"strings"
)

// The resume is stored as opaque JSON written by the web editor. This reads only what the interviewer needs, and never
// contact details (PRD section 4.8): no email, phone, address or links, and nothing marked hidden.

type richText = json.RawMessage

type experienceEntry struct {
	Hidden      bool     `json:"hidden"`
	Position    string   `json:"position"`
	Company     string   `json:"company"`
	StartDate   string   `json:"startDate"`
	EndDate     string   `json:"endDate"`
	Current     bool     `json:"current"`
	Description richText `json:"description"`
}

type resumeData struct {
	PersonalInfo struct {
		JobTitle string   `json:"jobTitle"`
		Summary  richText `json:"summary"`
	} `json:"personalInfo"`
	Experience []experienceEntry `json:"experience"`
	Education  []struct {
		Hidden      bool   `json:"hidden"`
		Institution string `json:"institution"`
		Degree      string `json:"degree"`
		Field       string `json:"field"`
	} `json:"education"`
	Skills []struct {
		Hidden bool   `json:"hidden"`
		Name   string `json:"name"`
		Skills string `json:"skills"`
	} `json:"skills"`
	Projects []struct {
		Hidden      bool     `json:"hidden"`
		Name        string   `json:"name"`
		Role        string   `json:"role"`
		Description richText `json:"description"`
	} `json:"projects"`
}

func parseResume(data json.RawMessage) resumeData {
	var r resumeData
	_ = json.Unmarshal(data, &r) // a resume that doesn't parse is treated as empty
	return r
}

// latestTitle is the job title of the current (or most recent listed) role, falling back to the headline.
func (r resumeData) latestTitle() string {
	for _, e := range r.Experience {
		if !e.Hidden && e.Current && e.Position != "" {
			return e.Position
		}
	}
	for _, e := range r.Experience {
		if !e.Hidden && e.Position != "" {
			return e.Position
		}
	}
	return r.PersonalInfo.JobTitle
}

var (
	reEmail = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)
	reURL   = regexp.MustCompile(`(?i)\b(?:https?://|www\.)\S+`)
	rePhone = regexp.MustCompile(`\+?\d[\d\s().\-]{8,}\d`)
)

// Redact removes emails, links and phone numbers from free text.
func Redact(s string) string {
	s = reEmail.ReplaceAllString(s, "[email removed]")
	s = reURL.ReplaceAllString(s, "[link removed]")
	return rePhone.ReplaceAllString(s, "[number removed]")
}

// plain turns Tiptap JSON into text: one line per paragraph, "- " for list items.
func plain(v richText) string {
	if len(v) == 0 || string(v) == "null" {
		return ""
	}
	var root map[string]any
	if json.Unmarshal(v, &root) != nil {
		return ""
	}
	var lines []string
	var inline func(n map[string]any) string
	inline = func(n map[string]any) string {
		s, _ := n["text"].(string)
		kids, _ := n["content"].([]any)
		for _, k := range kids {
			if m, ok := k.(map[string]any); ok {
				s += inline(m)
			}
		}
		return s
	}
	var walk func(n map[string]any, bullet bool)
	walk = func(n map[string]any, bullet bool) {
		if n["type"] == "paragraph" {
			if t := strings.TrimSpace(inline(n)); t != "" {
				if bullet {
					t = "- " + t
				}
				lines = append(lines, t)
			}
			return
		}
		kids, _ := n["content"].([]any)
		for _, k := range kids {
			if m, ok := k.(map[string]any); ok {
				walk(m, bullet || n["type"] == "listItem")
			}
		}
	}
	walk(root, false)
	return strings.Join(lines, "\n")
}

const maxResumeChars = 12000

// ResumeContext is the resume as text for the interviewer.
func ResumeContext(data json.RawMessage) string {
	r := parseResume(data)
	var b strings.Builder
	line := func(format string, a ...any) {
		b.WriteString(strings.TrimRight(strings.ReplaceAll(sprintf(format, a...), "  ", " "), " "))
		b.WriteByte('\n')
	}
	if t := strings.TrimSpace(r.PersonalInfo.JobTitle); t != "" {
		line("Headline: %s", t)
	}
	if s := plain(r.PersonalInfo.Summary); s != "" {
		line("Summary:\n%s", s)
	}
	b.WriteString("\nExperience:\n")
	for _, e := range r.Experience {
		if e.Hidden || (e.Position == "" && e.Company == "") {
			continue
		}
		end := e.EndDate
		if e.Current {
			end = "present"
		}
		line("* %s at %s (%s to %s)", e.Position, e.Company, e.StartDate, end)
		if d := plain(e.Description); d != "" {
			b.WriteString(d + "\n")
		}
	}
	if len(r.Projects) > 0 {
		b.WriteString("\nProjects:\n")
		for _, p := range r.Projects {
			if p.Hidden || p.Name == "" {
				continue
			}
			line("* %s %s", p.Name, p.Role)
			if d := plain(p.Description); d != "" {
				b.WriteString(d + "\n")
			}
		}
	}
	if len(r.Skills) > 0 {
		b.WriteString("\nSkills:\n")
		for _, s := range r.Skills {
			if !s.Hidden && s.Skills != "" {
				line("* %s: %s", s.Name, s.Skills)
			}
		}
	}
	if len(r.Education) > 0 {
		b.WriteString("\nEducation:\n")
		for _, e := range r.Education {
			if !e.Hidden && e.Institution != "" {
				line("* %s %s, %s", e.Degree, e.Field, e.Institution)
			}
		}
	}
	out := Redact(b.String())
	if len(out) > maxResumeChars {
		out = out[:maxResumeChars]
	}
	return strings.TrimSpace(out)
}
