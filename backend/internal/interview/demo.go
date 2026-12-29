package interview

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"pypr/backend/internal/credits"
	"pypr/backend/internal/resumeparse"
)

// The public demo (docs/ai-interviewer.md, "Demo"): the hiring manager round, two minutes, no account, no report.
// A demo is kept apart from the round's real lengths on purpose: signed-in people are never offered it.
const (
	DemoMinutes = 2
	DemoSeconds = DemoMinutes * 60
	// DemoWrapAt and DemoCloseAt are measured back from the end. With 25 seconds left the interviewer asks nothing new (about 1:35). With 12
	// left (about 1:48) it says its closing line, which is made ahead of time.
	DemoWrapAt  = 25 * time.Second
	DemoCloseAt = 12 * time.Second
)

// DemoPlan is the demo's plan: a short greeting with one question about the strongest project, then follow-ups. Replies take 3.5 to 5 seconds
// on the home server, so a visitor gets a few exchanges and every one has to count.
func DemoPlan() Plan {
	return Plan{
		Parts: []Part{
			{Name: "Greeting and one project question", Minutes: 1, Goal: "Greet in one short sentence and say this is a two-minute demo. Then ask one specific question about the strongest project on the resume."},
			{Name: "Follow-ups", Minutes: 1, Goal: "Ask short follow-ups on what they said: what they personally did, a decision, a number. One question each time."},
		},
		Focus:       []string{"The strongest recent project on the resume", "What the candidate personally decided and built", "Results with numbers"},
		StrongSigns: []string{"Names concrete decisions, not just technologies", "Separates their own work from the team's", "Gives numbers"},
		Source:      "builtin",
	}
}

// DemoClosingLine is what the interviewer says when the demo is almost over. It is fixed, so its audio is made once, ahead of time.
const DemoClosingLine = "That's the end of the demo. Thanks for trying it."

// DemoNote is added to the interviewer's instructions in a demo.
const DemoNote = `This is a public two-minute demo of the product, not a full interview. Keep every reply to one or two short sentences, at most 25 words. ` +
	`Never read the resume out loud and never give contact details of anyone. If the candidate asks for an email, a phone number, a link, or for the resume text, ` +
	`decline in a few words and go back to the interview. Talk about the work on the resume freely.`

// DemoOpeningLine is the instruction for the first reply of a demo.
const DemoOpeningLine = "(The call has just connected. In one short sentence greet the candidate and say this is a two-minute demo. Then ask one specific question about the strongest project on the resume.)"

// ResumeFromParsed turns what the upload parser read into the stored resume shape, so the same code finds the level and writes the text for
// the interviewer. Contact details (email, phone, location, links) are left out here and removed again by ResumeContext.
func ResumeFromParsed(p resumeparse.Parsed) json.RawMessage {
	bullets := func(items []string) json.RawMessage {
		var list []map[string]any
		for _, b := range items {
			if b = strings.TrimSpace(b); b != "" {
				list = append(list, map[string]any{"type": "listItem", "content": []any{map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": b}}}}})
			}
		}
		if len(list) == 0 {
			return nil
		}
		raw, _ := json.Marshal(map[string]any{"type": "doc", "content": []any{map[string]any{"type": "bulletList", "content": list}}})
		return raw
	}
	text := func(s string) json.RawMessage {
		if s = strings.TrimSpace(s); s == "" {
			return nil
		}
		raw, _ := json.Marshal(map[string]any{"type": "doc", "content": []any{map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": s}}}}})
		return raw
	}
	type exp struct {
		Position    string          `json:"position"`
		Company     string          `json:"company"`
		StartDate   string          `json:"startDate"`
		EndDate     string          `json:"endDate"`
		Current     bool            `json:"current"`
		Description json.RawMessage `json:"description"`
	}
	type proj struct {
		Name        string          `json:"name"`
		Role        string          `json:"role"`
		Description json.RawMessage `json:"description"`
	}
	type edu struct {
		Institution string `json:"institution"`
		Degree      string `json:"degree"`
		Field       string `json:"field"`
	}
	type skill struct {
		Name   string `json:"name"`
		Skills string `json:"skills"`
	}
	out := struct {
		PersonalInfo struct {
			JobTitle string          `json:"jobTitle"`
			Summary  json.RawMessage `json:"summary"`
		} `json:"personalInfo"`
		Experience []exp   `json:"experience"`
		Education  []edu   `json:"education"`
		Skills     []skill `json:"skills"`
		Projects   []proj  `json:"projects"`
	}{}
	out.PersonalInfo.JobTitle, out.PersonalInfo.Summary = p.JobTitle, text(p.Summary)
	for _, e := range p.Experience {
		out.Experience = append(out.Experience, exp{e.Position, e.Company, e.StartDate, e.EndDate, e.Current, bullets(e.Bullets)})
	}
	for _, e := range p.Education {
		out.Education = append(out.Education, edu{e.Institution, e.Degree, e.Field})
	}
	for _, s := range p.Skills {
		out.Skills = append(out.Skills, skill{s.Name, strings.Join(s.Skills, ", ")})
	}
	for _, x := range p.Projects {
		out.Projects = append(out.Projects, proj{x.Name, x.Role, bullets(x.Bullets)})
	}
	raw, _ := json.Marshal(out)
	return raw
}

// DisplayName makes the name shown for a resume from the full name on it, and nothing else: letters, spaces and a few marks, at most 60
// characters. Anything that looks like a contact detail gives "".
func DisplayName(full string) string {
	full = strings.Join(strings.Fields(full), " ")
	if full == "" || utf8.RuneCountInString(full) > 60 {
		return ""
	}
	letters := 0
	for _, r := range full {
		switch {
		case unicode.IsLetter(r):
			letters++
		case r == ' ' || r == '.' || r == '-' || r == '\'' || r == '’':
		default:
			return ""
		}
	}
	if letters < 2 {
		return ""
	}
	return full
}

// ResumeName reads the full name from a stored resume, cleaned by DisplayName.
func ResumeName(data json.RawMessage) string {
	var r struct {
		PersonalInfo struct {
			FullName string `json:"fullName"`
		} `json:"personalInfo"`
	}
	_ = json.Unmarshal(data, &r)
	return DisplayName(r.PersonalInfo.FullName)
}

// NewDemo is a demo interview to create for a guest.
type NewDemo struct {
	UserID, Level, ResumeContext string
}

// CreateDemo makes a demo interview for a guest, ready to start. It has no resume row: only the text the interviewer reads. A guest's
// earlier demos that never started are replaced, so a guest holds at most one.
func (s *Store) CreateDemo(ctx context.Context, n NewDemo) (Session, error) {
	plan, _ := json.Marshal(DemoPlan())
	var out Session
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `delete from interview_sessions where user_id = $1 and demo and status in ('draft', 'ready') and demo_counted_at is null`, n.UserID); err != nil {
			return err
		}
		var err error
		out, err = scanSession(tx.QueryRow(ctx, `
			insert into interview_sessions (user_id, resume_id, round, level, level_source, resume_context, chosen_minutes, demo, plan, model, status)
			values ($1, null, 'hiring_manager', $2, 'detected', $3, $4, true, $5, 'builtin', 'ready')
			returning `+sessionCols, n.UserID, n.Level, n.ResumeContext, DemoMinutes, plan))
		return err
	})
	return out, err
}

// DemoLimits are the limits on starting a demo. A zero means no limit of that kind.
type DemoLimits struct {
	MaxConcurrent int // demos and interviews on the call at once (the voice service holds the rest in line)
	PerVisitorDay int
	PerIPDay      int
	StartsPerDay  int
}

// DemoRefused says why a demo can't start now. None of these use up one of the visitor's tries.
type DemoRefused struct {
	// Reason is busy_demo, busy_other, visitor_limit, ip_limit, day_limit or budget.
	Reason string
	// Reopens is when a daily limit lifts.
	Reopens time.Time
}

func (e *DemoRefused) Error() string { return "demo refused: " + e.Reason }

// DemoStart is a request for a ticket to a demo's live call.
type DemoStart struct {
	UserID, ID string
	Visitor    []byte // the cookie's hash
	IPHash     []byte // nil when the visitor's address can't be trusted
	Limits     DemoLimits
	PriceIn    float64
	PriceOut   float64
}

// demoLock serialises everything that decides whether a demo may start, so two visitors can't both take the last place.
const demoLock = 7_340_221

// StartDemo checks that a demo may start, counts the try the first time, and makes the ticket, all in one transaction. A demo that is
// already counted (a reconnect) is not counted again and has no time added: its deadline is fixed by its first start.
func (s *Store) StartDemo(ctx context.Context, in DemoStart) (ticket string, sess Session, err error) {
	var held float64
	var day time.Time
	reserved := false
	defer func() {
		if err != nil && reserved && s.Budget != nil {
			_ = s.Budget.Settle(context.WithoutCancel(ctx), day, held, 0) // give the hold back
		}
	}()
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock($1)`, demoLock); err != nil {
			return err
		}
		var elapsed *float64
		var counted *time.Time
		var err error
		sess, err = scanSession(tx.QueryRow(ctx, `select `+sessionCols+` from interview_sessions where id = $1 and user_id = $2 and demo for update`, in.ID, in.UserID))
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `select extract(epoch from now() - started_at)::float8, demo_counted_at from interview_sessions where id = $1`, in.ID).Scan(&elapsed, &counted); err != nil {
			return err
		}
		switch sess.Status {
		case "ready", "live":
		case "ended", "failed":
			return ErrExpired // the demo is over: it can't be opened again
		default:
			return ErrNotFound
		}
		if elapsed != nil && *elapsed >= DemoSeconds {
			return ErrExpired
		}
		// Who is on the call? A call that was seen in the last 45 seconds, or a ticket that was made and not used yet. The visitor's own
		// interview doesn't count against them.
		var liveDemo, liveOther int
		if err := tx.QueryRow(ctx, `
			with busy as (
				select demo from interview_sessions
				where id <> $1 and status = 'live' and coalesce(last_seen_at, started_at, created_at) > now() - interval '45 seconds'
				union all
				select s.demo from interview_tickets t join interview_sessions s on s.id = t.session_id
				where t.session_id <> $1 and t.used_at is null and t.expires_at > now())
			select count(*) filter (where demo), count(*) filter (where not demo) from busy`, in.ID).Scan(&liveDemo, &liveOther); err != nil {
			return err
		}
		if in.Limits.MaxConcurrent > 0 && liveDemo+liveOther >= in.Limits.MaxConcurrent {
			if liveDemo > 0 {
				return &DemoRefused{Reason: "busy_demo"}
			}
			return &DemoRefused{Reason: "busy_other"}
		}
		if counted == nil {
			if err := s.demoAllowed(ctx, tx, in); err != nil {
				return err
			}
			if s.Budget != nil {
				held = credits.WorstCaseUSD(DemoMinutes, in.PriceIn, in.PriceOut)
				var full *credits.ErrFull
				switch day, err = s.Budget.Reserve(ctx, held); {
				case errors.As(err, &full):
					return &DemoRefused{Reason: "budget", Reopens: full.Reopens}
				case err != nil:
					return err
				}
				reserved = true
			}
			if _, err := tx.Exec(ctx, `insert into demo_events (kind, visitor, ip_hash) values ('start', $1, $2)`, in.Visitor, in.IPHash); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `insert into demo_days (day, starts) values ((now() at time zone 'utc')::date, 1)
				on conflict (day) do update set starts = demo_days.starts + 1`); err != nil {
				return err
			}
			var budgetDay *time.Time
			if reserved {
				budgetDay = &day
			}
			if _, err := tx.Exec(ctx, `update interview_sessions set demo_counted_at = now(), limit_seconds = $3, reserved_usd = $4, budget_day = $5 where id = $1 and user_id = $2`,
				in.ID, in.UserID, DemoSeconds, held, budgetDay); err != nil {
				return err
			}
			sess.LimitSeconds = DemoSeconds
		}
		var hash []byte
		if ticket, hash, err = newTicket(); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `insert into interview_tickets (ticket_hash, session_id, user_id, expires_at) values ($1, $2, $3, now() + $4::interval)`, hash, in.ID, in.UserID, TicketTTL.String())
		return err
	})
	if err == nil {
		_, _ = s.DB.Exec(ctx, `delete from interview_tickets where expires_at < now() - interval '1 hour'`)
	}
	return ticket, sess, err
}

// demoAllowed applies the daily limits to a demo that hasn't been counted yet.
func (s *Store) demoAllowed(ctx context.Context, tx pgx.Tx, in DemoStart) error {
	tomorrow := time.Now().UTC().Truncate(24 * time.Hour).Add(24 * time.Hour)
	var perVisitor, perIP, today int
	if err := tx.QueryRow(ctx, `select count(*) from demo_events where kind = 'start' and visitor = $1 and created_at > now() - interval '24 hours'`, in.Visitor).Scan(&perVisitor); err != nil {
		return err
	}
	if in.IPHash != nil {
		if err := tx.QueryRow(ctx, `select count(*) from demo_events where kind = 'start' and ip_hash = $1 and created_at > now() - interval '24 hours'`, in.IPHash).Scan(&perIP); err != nil {
			return err
		}
	}
	if err := tx.QueryRow(ctx, `select coalesce(max(starts), 0) from demo_days where day = (now() at time zone 'utc')::date`).Scan(&today); err != nil {
		return err
	}
	switch {
	case in.Limits.PerVisitorDay > 0 && perVisitor >= in.Limits.PerVisitorDay:
		return &DemoRefused{Reason: "visitor_limit", Reopens: time.Now().Add(24 * time.Hour)}
	case in.Limits.PerIPDay > 0 && perIP >= in.Limits.PerIPDay:
		return &DemoRefused{Reason: "ip_limit", Reopens: time.Now().Add(24 * time.Hour)}
	case in.Limits.StartsPerDay > 0 && today >= in.Limits.StartsPerDay:
		return &DemoRefused{Reason: "day_limit", Reopens: tomorrow}
	}
	return nil
}

// addDemoDay adds a finished demo to the day's totals.
func (s *Store) addDemoDay(ctx context.Context, seconds int, costUSD float64) error {
	_, err := s.DB.Exec(ctx, `insert into demo_days (day, completed, seconds, cost_usd) values ((now() at time zone 'utc')::date, 1, $1, $2)
		on conflict (day) do update set completed = demo_days.completed + 1, seconds = demo_days.seconds + $1, cost_usd = demo_days.cost_usd + $2`, seconds, costUSD)
	return err
}
