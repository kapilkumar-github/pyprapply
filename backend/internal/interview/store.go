package interview

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"pypr/backend/internal/credits"
)

var ErrNotFound = errors.New("interview: not found")

// ErrExpired says a demo's two minutes are over, so its call can't be opened again.
var ErrExpired = errors.New("interview: demo time is over")

// Store keeps interviews in Postgres. Every method that takes a userID only touches that user's rows: the owner is
// checked in the same statement, and anything else reads as not found (CLAUDE.md, user data isolation).
type Store struct {
	DB *pgxpool.Pool
	// Ledger and Budget are optional. Without them an interview isn't limited by credits.
	Ledger *credits.Ledger
	Budget *credits.Budget
}

type Session struct {
	ID            string     `json:"id"`
	ResumeID      *string    `json:"resumeId"`
	Round         string     `json:"round"`
	Level         string     `json:"level"`
	LevelSource   string     `json:"levelSource"`
	Company       string     `json:"company"`
	JobDesc       string     `json:"jobDescription"`
	Status        string     `json:"status"`
	EndReason     string     `json:"endReason"`
	ChosenMinutes int        `json:"minutes"`
	LimitSeconds  int        `json:"limitSeconds"`
	UsedSeconds   int        `json:"usedSeconds"`
	StartedAt     *time.Time `json:"startedAt"`
	EndedAt       *time.Time `json:"endedAt"`
	ReportStatus  string     `json:"reportStatus"`
	CreatedAt     time.Time  `json:"createdAt"`
	// ProblemRef says which question a design round asks. The question itself is public; what a good answer covers is not.
	ProblemRef string `json:"-"`
	// PlanReady says the question plan exists. Its content is never sent to the browser.
	PlanReady bool `json:"planReady"`
	// Demo marks an interview from the public demo page: owned by a guest, two minutes, no report and no credits.
	Demo bool `json:"-"`
}

const sessionCols = `id, resume_id, round, level, level_source, company, job_description, status, end_reason, chosen_minutes,
	limit_seconds, used_seconds, started_at, ended_at, report_status, created_at, plan is not null, problem_ref, demo`

func scanSession(row pgx.Row) (Session, error) {
	var s Session
	err := row.Scan(&s.ID, &s.ResumeID, &s.Round, &s.Level, &s.LevelSource, &s.Company, &s.JobDesc, &s.Status, &s.EndReason, &s.ChosenMinutes,
		&s.LimitSeconds, &s.UsedSeconds, &s.StartedAt, &s.EndedAt, &s.ReportStatus, &s.CreatedAt, &s.PlanReady, &s.ProblemRef, &s.Demo)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, ErrNotFound
	}
	return s, err
}

// ResumeData returns the user's own resume, or ErrNotFound.
func (s *Store) ResumeData(ctx context.Context, userID, resumeID string) (json.RawMessage, error) {
	var data json.RawMessage
	err := s.DB.QueryRow(ctx, `select data from resumes where id = $1 and user_id = $2`, resumeID, userID).Scan(&data)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return data, err
}

type NewSession struct {
	UserID, ResumeID, Round, Level, LevelSource, Company, JobDescription, ResumeContext, ProblemRef string
	Minutes                                                                                         int
}

func (s *Store) Create(ctx context.Context, n NewSession) (Session, error) {
	return scanSession(s.DB.QueryRow(ctx, `
		insert into interview_sessions (user_id, resume_id, round, level, level_source, company, job_description, resume_context, chosen_minutes, problem_ref)
		select $1, r.id, $3, $4, $5, $6, $7, $8, $9, $10 from resumes r where r.id = $2 and r.user_id = $1
		returning `+sessionCols,
		n.UserID, n.ResumeID, n.Round, n.Level, n.LevelSource, n.Company, n.JobDescription, n.ResumeContext, n.Minutes, n.ProblemRef))
}

func (s *Store) SetPlan(ctx context.Context, userID, id string, p Plan, model string) error {
	raw, _ := json.Marshal(p)
	_, err := s.DB.Exec(ctx, `update interview_sessions set plan = $3, model = $4, status = 'ready'
		where id = $1 and user_id = $2 and status = 'draft'`, id, userID, raw, model)
	return err
}

func (s *Store) Get(ctx context.Context, userID, id string) (Session, error) {
	return scanSession(s.DB.QueryRow(ctx, `select `+sessionCols+` from interview_sessions where id = $1 and user_id = $2`, id, userID))
}

func (s *Store) List(ctx context.Context, userID string) ([]Session, error) {
	rows, err := s.DB.Query(ctx, `select `+sessionCols+` from interview_sessions where user_id = $1 order by created_at desc limit 200`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Session{}
	for rows.Next() {
		x, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// Detail is everything the interview screen and the report page need, for one interview of one user.
type Detail struct {
	Session   Session         `json:"session"`
	Turns     []Turn          `json:"turns"`
	Artifacts []Artifact      `json:"artifacts"`
	Report    json.RawMessage `json:"report"`
	Question  *PublicQuestion `json:"question"`
	Round     roundView       `json:"round"`
}

// Detail reads an interview and its parts. Someone else's interview is ErrNotFound. A demo is shown as the two-minute round it is.
func (s *Store) Detail(ctx context.Context, userID, id string) (Detail, error) {
	d := Detail{}
	sess, err := s.Get(ctx, userID, id)
	if err != nil {
		return d, err
	}
	d.Session = sess
	if d.Turns, err = s.Turns(ctx, userID, id); err != nil {
		return d, err
	}
	if d.Artifacts, err = s.Artifacts(ctx, userID, id); err != nil {
		return d, err
	}
	round, _ := Lookup(sess.Round)
	if sess.ReportStatus == "ready" {
		if d.Report, err = s.Report(ctx, userID, id); err != nil {
			return d, err
		}
	}
	if CodeKind(sess.ProblemRef) != "" {
		if cp, err := s.LoadCode(ctx, sess.ProblemRef); err == nil {
			p := cp.QuestionFor(sess.ProblemRef).Public()
			d.Question = &p
		}
	} else if q, ok := QuestionByRef(sess.Round, sess.ProblemRef); ok && sess.ProblemRef != "" {
		p := q.Public()
		d.Question = &p
	}
	d.Round = roundView{Key: round.Key, Name: round.Name, Interviewer: round.Interviewer, Summary: round.Summary, Opens: round.Opens,
		Lengths: round.Lengths, Recommended: round.Recommended, Available: true, Parts: round.Parts[sess.ChosenMinutes]}
	if sess.Demo {
		d.Round.Lengths, d.Round.Recommended, d.Round.Parts = []int{DemoMinutes}, DemoMinutes, DemoPlan().Parts
	}
	return d, nil
}

func (s *Store) Delete(ctx context.Context, userID, id string) error {
	tag, err := s.DB.Exec(ctx, `delete from interview_sessions where id = $1 and user_id = $2`, id, userID)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

type Turn struct {
	Seq         int    `json:"seq"`
	Role        string `json:"role"`
	Text        string `json:"text"`
	StartedMS   int    `json:"startedMs"`
	EndedMS     int    `json:"endedMs"`
	Interrupted bool   `json:"interrupted"`
}

func (s *Store) Turns(ctx context.Context, userID, id string) ([]Turn, error) {
	rows, err := s.DB.Query(ctx, `select t.seq, t.role, t.text, t.started_ms, t.ended_ms, t.interrupted
		from interview_turns t join interview_sessions s on s.id = t.session_id
		where t.session_id = $1 and s.user_id = $2 order by t.seq`, id, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Turn{}
	for rows.Next() {
		var t Turn
		if err := rows.Scan(&t.Seq, &t.Role, &t.Text, &t.StartedMS, &t.EndedMS, &t.Interrupted); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

type Artifact struct {
	Tool      string          `json:"tool"`
	Version   int             `json:"version"`
	Content   json.RawMessage `json:"content"`
	UpdatedAt time.Time       `json:"updatedAt"`
}

func (s *Store) Artifacts(ctx context.Context, userID, id string) ([]Artifact, error) {
	rows, err := s.DB.Query(ctx, `select a.tool, a.version, a.content, a.updated_at
		from interview_artifacts a join interview_sessions s on s.id = a.session_id
		where a.session_id = $1 and s.user_id = $2 order by a.tool`, id, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Artifact{}
	for rows.Next() {
		var a Artifact
		if err := rows.Scan(&a.Tool, &a.Version, &a.Content, &a.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// TicketTTL is how long a ticket works. It is used once.
const TicketTTL = 60 * time.Second

func hashTicket(t string) []byte { h := sha256.Sum256([]byte(t)); return h[:] }

// MintTicket makes a one-time ticket for the live call of one of the user's interviews. The interview must be ready or live.
// It fixes the time limit on first use. Only the ticket's hash is stored.
func (s *Store) MintTicket(ctx context.Context, userID, id string) (ticket string, sess Session, err error) {
	sess, err = s.Get(ctx, userID, id)
	if err != nil {
		return "", sess, err
	}
	if sess.Status != "ready" && sess.Status != "live" {
		return "", sess, errors.New("not startable: " + sess.Status)
	}
	if sess.LimitSeconds == 0 { // no credits in use: the chosen length is the limit
		sess.LimitSeconds = sess.ChosenMinutes * 60
		if _, err = s.DB.Exec(ctx, `update interview_sessions set limit_seconds = $3 where id = $1 and user_id = $2 and limit_seconds = 0`, id, userID, sess.LimitSeconds); err != nil {
			return "", sess, err
		}
	}
	ticket, hash, err := newTicket()
	if err != nil {
		return "", sess, err
	}
	_, err = s.DB.Exec(ctx, `insert into interview_tickets (ticket_hash, session_id, user_id, expires_at) values ($1, $2, $3, now() + $4::interval)`,
		hash, id, userID, TicketTTL.String())
	// Old tickets are useless; keep the table small.
	_, _ = s.DB.Exec(ctx, `delete from interview_tickets where expires_at < now() - interval '1 hour'`)
	return ticket, sess, err
}

// newTicket makes a random ticket and the hash that is stored for it.
func newTicket() (ticket string, hash []byte, err error) {
	raw := make([]byte, 32)
	if _, err = rand.Read(raw); err != nil {
		return "", nil, err
	}
	ticket = base64.RawURLEncoding.EncodeToString(raw)
	return ticket, hashTicket(ticket), nil
}

// Redeemed is who a ticket was made for.
type Redeemed struct{ SessionID, UserID string }

// RedeemTicket spends a ticket. It works once, before it expires. It is called by the voice service.
func (s *Store) RedeemTicket(ctx context.Context, ticket string) (Redeemed, error) {
	var r Redeemed
	err := s.DB.QueryRow(ctx, `update interview_tickets set used_at = now()
		where ticket_hash = $1 and used_at is null and expires_at > now() returning session_id, user_id`, hashTicket(ticket)).Scan(&r.SessionID, &r.UserID)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, ErrNotFound
	}
	return r, err
}

// Call is what the voice service needs to run an interview.
type Call struct {
	Session
	UserID        string
	Plan          Plan
	ResumeContext string
	Resumed       bool
	// Question is what a design round asks, with the parts only the interviewer may see.
	Question Question
	// Deadline is when a demo must end, on this machine's clock, worked out from the database's clock when the call is loaded.
	// It is fixed by the first ticket, so a refresh, a reconnect or a second tab can't add time. Zero for a real interview.
	Deadline time.Time
}

// LoadCall reads an interview for the live call and marks it live. The start time is set once, so a reconnect or a second tab
// can't reset the clock. The caller must have a redeemed ticket for exactly this user and session.
func (s *Store) LoadCall(ctx context.Context, userID, id string) (Call, error) {
	c := Call{UserID: userID}
	var plan []byte
	tag, err := s.DB.Exec(ctx, `update interview_sessions set status = 'live', started_at = coalesce(started_at, now())
		where id = $1 and user_id = $2 and status in ('ready', 'live')`, id, userID)
	if err != nil {
		return c, err
	}
	if tag.RowsAffected() == 0 {
		return c, ErrNotFound
	}
	var sinceStart float64
	err = s.DB.QueryRow(ctx, `select `+sessionCols+`, plan, resume_context, extract(epoch from now() - started_at)::float8 from interview_sessions where id = $1 and user_id = $2`, id, userID).Scan(
		&c.ID, &c.ResumeID, &c.Round, &c.Level, &c.LevelSource, &c.Company, &c.JobDesc, &c.Status, &c.EndReason, &c.ChosenMinutes,
		&c.LimitSeconds, &c.UsedSeconds, &c.StartedAt, &c.EndedAt, &c.ReportStatus, &c.CreatedAt, &c.PlanReady, &c.ProblemRef, &c.Demo, &plan, &c.ResumeContext, &sinceStart)
	if err != nil {
		return c, err
	}
	if c.Demo {
		// A demo runs on the wall clock from its first ticket. Time spent away still counts, and a demo that is over can't be opened again.
		limit := time.Duration(c.LimitSeconds) * time.Second
		left := limit - time.Duration(sinceStart*float64(time.Second))
		if c.LimitSeconds == 0 || left <= 0 {
			if err := s.EndCall(ctx, userID, id, c.LimitSeconds, "time"); err != nil {
				return c, err
			}
			return c, ErrExpired
		}
		c.Deadline = time.Now().Add(left)
	}
	if err := json.Unmarshal(plan, &c.Plan); err != nil {
		return c, err
	}
	if CodeKind(c.ProblemRef) != "" {
		cp, err := s.LoadCode(ctx, c.ProblemRef)
		if err != nil {
			return c, err
		}
		c.Question = cp.QuestionFor(c.ProblemRef)
	} else if c.ProblemRef != "" {
		c.Question, _ = QuestionByRef(c.Round, c.ProblemRef)
	}
	return c, nil
}

func (s *Store) AppendTurn(ctx context.Context, userID, id string, t Turn) error {
	_, err := s.DB.Exec(ctx, `insert into interview_turns (session_id, seq, role, text, started_ms, ended_ms, interrupted)
		select $1, $3, $4, $5, $6, $7, $8 where exists (select 1 from interview_sessions where id = $1 and user_id = $2)
		on conflict (session_id, seq) do update set text = excluded.text, ended_ms = excluded.ended_ms, interrupted = excluded.interrupted`,
		id, userID, t.Seq, t.Role, t.Text, t.StartedMS, t.EndedMS, t.Interrupted)
	return err
}

// SaveArtifact stores the latest content of a tool. An older version never replaces a newer one.
func (s *Store) SaveArtifact(ctx context.Context, userID, id, tool string, version int, content json.RawMessage) error {
	_, err := s.DB.Exec(ctx, `insert into interview_artifacts (session_id, tool, version, content)
		select $1, $3, $4, $5 where exists (select 1 from interview_sessions where id = $1 and user_id = $2)
		on conflict (session_id, tool) do update set version = excluded.version, content = excluded.content, updated_at = now()
		where interview_artifacts.version < excluded.version`, id, userID, tool, version, content)
	return err
}

type Event struct {
	Seq  int             `json:"seq"`
	AtMS int             `json:"atMs"`
	Kind string          `json:"kind"`
	Data json.RawMessage `json:"data"`
}

func (s *Store) AppendEvents(ctx context.Context, userID, id string, events []Event) error {
	if len(events) == 0 {
		return nil
	}
	b := &pgx.Batch{}
	for _, e := range events {
		d := e.Data
		if len(d) == 0 {
			d = json.RawMessage(`{}`)
		}
		b.Queue(`insert into interview_events (session_id, seq, at_ms, kind, data)
			select $1, $3, $4, $5, $6 where exists (select 1 from interview_sessions where id = $1 and user_id = $2)
			on conflict do nothing`, id, userID, e.Seq, e.AtMS, e.Kind, d)
	}
	return s.DB.SendBatch(ctx, b).Close()
}

// Events returns the engine room replay for the owner.
func (s *Store) Events(ctx context.Context, userID, id string) ([]Event, error) {
	rows, err := s.DB.Query(ctx, `select e.seq, e.at_ms, e.kind, e.data from interview_events e join interview_sessions s on s.id = e.session_id
		where e.session_id = $1 and s.user_id = $2 order by e.seq`, id, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Event{}
	for rows.Next() {
		var e Event
		if err := rows.Scan(&e.Seq, &e.AtMS, &e.Kind, &e.Data); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// EndCall closes a live interview with the time used, once, and settles its credits and its share of the daily budget. A reason of
// "fault" (our system failed) returns every credit.
func (s *Store) EndCall(ctx context.Context, userID, id string, usedSeconds int, reason string) error {
	var used int
	var heldUSD float64
	var day *time.Time
	var demo bool
	// A demo makes no report, and its copy of the resume is cleared as soon as the call is over.
	err := s.DB.QueryRow(ctx, `update interview_sessions set status = 'ended', ended_at = now(), used_seconds = greatest(used_seconds, $3), end_reason = $4,
		report_status = case when report_status = 'none' and not demo then 'pending' else report_status end,
		resume_context = case when demo then '' else resume_context end
		where id = $1 and user_id = $2 and status = 'live' returning used_seconds, reserved_usd, budget_day, demo`, id, userID, usedSeconds, reason).Scan(&used, &heldUSD, &day, &demo)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // already ended: nothing to settle twice
	}
	if err != nil {
		return err
	}
	var spent float64
	if (s.Budget != nil && day != nil) || demo {
		if err := s.DB.QueryRow(ctx, `select coalesce(sum(cost_usd), 0) from ai_usage where session_id = $1 and user_id = $2`, id, userID).Scan(&spent); err != nil {
			return err
		}
	}
	if demo {
		// Guests have no credits. The demo's cost goes into a daily total before the guest and its usage rows are deleted.
		if err := s.addDemoDay(ctx, used, spent); err != nil {
			return err
		}
	} else if s.Ledger != nil {
		charge := used
		if reason == "fault" {
			charge = 0
		}
		if err := s.Ledger.Settle(ctx, userID, id, charge); err != nil {
			return err
		}
	}
	if s.Budget != nil && day != nil {
		return s.Budget.Settle(ctx, *day, heldUSD, spent)
	}
	return nil
}

// SaveUsed records the seconds used so far, and that the call is alive, so a crash loses at most a few seconds.
func (s *Store) SaveUsed(ctx context.Context, userID, id string, usedSeconds int) error {
	_, err := s.DB.Exec(ctx, `update interview_sessions set used_seconds = greatest(used_seconds, $3), last_seen_at = now() where id = $1 and user_id = $2`, id, userID, usedSeconds)
	return err
}

// SetLimit fixes the time limit of an interview when it first starts, with the money held for it. It only works once.
func (s *Store) SetLimit(ctx context.Context, userID, id string, limitSeconds int, heldUSD float64, day time.Time) error {
	_, err := s.DB.Exec(ctx, `update interview_sessions set limit_seconds = $3, reserved_usd = $4, budget_day = $5
		where id = $1 and user_id = $2 and limit_seconds = 0`, id, userID, limitSeconds, heldUSD, day)
	return err
}

// AddUsage records one language model call.
func (s *Store) AddUsage(ctx context.Context, userID, id, purpose, model string, promptTokens, completionTokens int, costUSD float64, durationMS int) error {
	_, err := s.DB.Exec(ctx, `insert into ai_usage (user_id, session_id, purpose, model, prompt_tokens, completion_tokens, cost_usd, duration_ms)
		select $1, $2, $3, $4, $5, $6, $7, $8 where exists (select 1 from interview_sessions where id = $2 and user_id = $1)`,
		userID, id, purpose, model, promptTokens, completionTokens, costUSD, durationMS)
	return err
}

// AbandonedAfter is how long a live interview may go without a sign of life before it is ended.
const AbandonedAfter = 3 * time.Minute

// EndAbandoned ends live interviews whose call has gone quiet (a closed tab, a crash, a restart), so their credits are settled and their
// reports are made. It returns how many it ended.
func (s *Store) EndAbandoned(ctx context.Context) (int, error) {
	rows, err := s.DB.Query(ctx, `select user_id, id, used_seconds from interview_sessions
		where status = 'live' and coalesce(last_seen_at, started_at, created_at) < now() - $1::interval limit 50`, AbandonedAfter.String())
	if err != nil {
		return 0, err
	}
	type job struct {
		user, id string
		used     int
	}
	var jobs []job
	for rows.Next() {
		var j job
		if err := rows.Scan(&j.user, &j.id, &j.used); err != nil {
			rows.Close()
			return 0, err
		}
		jobs = append(jobs, j)
	}
	rows.Close()
	for _, j := range jobs {
		if err := s.EndCall(ctx, j.user, j.id, j.used, "abandoned"); err != nil {
			return 0, err
		}
	}
	return len(jobs), nil
}

// ReportJob is an interview whose report a worker has taken.
type ReportJob struct{ UserID, ID string }

// ClaimReport takes one interview that needs a report. Several workers can run at once: a claimed interview is skipped by the others.
// One that has been 'running' for over five minutes is taken again (its worker died), up to three attempts.
func (s *Store) ClaimReport(ctx context.Context) (ReportJob, bool, error) {
	var j ReportJob
	err := s.DB.QueryRow(ctx, `update interview_sessions set report_status = 'running', report_attempts = report_attempts + 1, report_updated_at = now()
		where id = (select id from interview_sessions
			where status = 'ended' and report_attempts < 3
			  and (report_status = 'pending' or (report_status = 'running' and report_updated_at < now() - interval '5 minutes'))
			order by ended_at limit 1 for update skip locked)
		returning user_id, id`).Scan(&j.UserID, &j.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return j, false, nil
	}
	return j, err == nil, err
}

// ForReport reads what a report needs.
func (s *Store) ForReport(ctx context.Context, userID, id string) (Session, Plan, error) {
	var plan []byte
	var p Plan
	sess, err := scanSession(s.DB.QueryRow(ctx, `select `+sessionCols+` from interview_sessions where id = $1 and user_id = $2`, id, userID))
	if err != nil {
		return sess, p, err
	}
	if err := s.DB.QueryRow(ctx, `select plan from interview_sessions where id = $1 and user_id = $2`, id, userID).Scan(&plan); err != nil {
		return sess, p, err
	}
	if len(plan) > 0 {
		_ = json.Unmarshal(plan, &p)
	}
	return sess, p, nil
}

func (s *Store) SaveReport(ctx context.Context, userID, id string, report json.RawMessage) error {
	_, err := s.DB.Exec(ctx, `update interview_sessions set report = $3, report_status = 'ready', report_updated_at = now() where id = $1 and user_id = $2`, id, userID, report)
	return err
}

// FailReport marks an attempt as failed: back to pending while attempts remain, failed after the third.
func (s *Store) FailReport(ctx context.Context, userID, id string) error {
	_, err := s.DB.Exec(ctx, `update interview_sessions set report_updated_at = now(),
		report_status = case when report_attempts >= 3 then 'failed' else 'pending' end where id = $1 and user_id = $2 and report_status = 'running'`, id, userID)
	return err
}

// RequeueReport lets the owner ask again after a failure.
func (s *Store) RequeueReport(ctx context.Context, userID, id string) error {
	tag, err := s.DB.Exec(ctx, `update interview_sessions set report_status = 'pending', report_attempts = 0, report_updated_at = now()
		where id = $1 and user_id = $2 and status = 'ended' and report_status in ('failed', 'none')`, id, userID)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

func (s *Store) Report(ctx context.Context, userID, id string) (json.RawMessage, error) {
	var r []byte
	err := s.DB.QueryRow(ctx, `select report from interview_sessions where id = $1 and user_id = $2`, id, userID).Scan(&r)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return r, err
}

// SeenQuestions are the questions a person has already had in a round, so the next one is different.
func (s *Store) SeenQuestions(ctx context.Context, userID, round string) (map[string]bool, error) {
	rows, err := s.DB.Query(ctx, `select distinct problem_ref from interview_sessions where user_id = $1 and round = $2 and problem_ref <> ''`, userID, round)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seen := map[string]bool{}
	for rows.Next() {
		var ref string
		if err := rows.Scan(&ref); err != nil {
			return nil, err
		}
		seen[ref] = true
	}
	return seen, rows.Err()
}
