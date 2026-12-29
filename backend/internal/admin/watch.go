package admin

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"pypr/backend/internal/httpx"
)

// The watch view answers one question: is the interview product working, and is it getting better? Everything here is a total or a
// percentile over many interviews, never one person's session (CLAUDE.md: cross-user views are totals behind the admin code).

// Targets from section 21 of the interviewer PRD, "How we'll know it works". Reply time is section 6.7.
const (
	targetNormalEndPct = 70.0
	targetFaultPct     = 3.0
	targetReplyP50MS   = 1700.0
	targetReplyP95MS   = 2800.0
	targetRepeatPct    = 30.0
	targetCostUSD      = 0.02
	// minSample is how many interviews (or replies) a figure needs before it is judged against its target.
	minSample = 10
	// repeatWindow is how long after a finished interview a second one still counts as "another".
	repeatWindow = 7 * 24 * time.Hour
)

type Target struct {
	Key      string   `json:"key"`
	Label    string   `json:"label"`
	Unit     string   `json:"unit"` // "pct", "ms", "usd"
	Value    *float64 `json:"value"`
	Previous *float64 `json:"previous"`
	Target   float64  `json:"target"`
	Goal     string   `json:"goal"`   // "atLeast" or "atMost"
	Status   string   `json:"status"` // "met", "miss", "early" (too few to judge) or "nodata"
	Sample   int      `json:"sample"`
	Note     string   `json:"note"`
}

type Step struct {
	Label string `json:"label"`
	Count int    `json:"count"`
}

type WatchDay struct {
	Date      string   `json:"date"`
	Started   int      `json:"started"`
	Completed int      `json:"completed"`
	Faulted   int      `json:"faulted"`
	Other     int      `json:"other"` // ended early without a fault: abandoned, or closed by the system for another reason
	ReplyP50  *float64 `json:"replyP50"`
	ReplyP95  *float64 `json:"replyP95"`
	SpendUSD  float64  `json:"spendUsd"`
}

type Stage struct {
	Key     string  `json:"key"`
	Label   string  `json:"label"`
	P50     float64 `json:"p50"`
	P95     float64 `json:"p95"`
	Samples int     `json:"samples"`
}

type RoundRow struct {
	Round         string   `json:"round"`
	Started       int      `json:"started"`
	Finished      int      `json:"finished"`
	Completed     int      `json:"completed"`
	AvgMinutes    float64  `json:"avgMinutes"`
	CostPerStart  *float64 `json:"costPerStart"`
	CompletedRate *float64 `json:"completedRate"`
}

type Spend struct {
	TotalUSD    float64  `json:"totalUsd"`
	TodayUSD    float64  `json:"todayUsd"`
	PerStartUSD *float64 `json:"perStartUsd"`
	ByPurpose   []Amount `json:"byPurpose"`
	ByModel     []Amount `json:"byModel"`
	ModelCalls  int      `json:"modelCalls"`
	AvgCallMS   *float64 `json:"avgCallMs"`
}

type Amount struct {
	Name  string  `json:"name"`
	USD   float64 `json:"usd"`
	Calls int     `json:"calls"`
}

type Count struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

type Live struct {
	Live   int `json:"live"`
	Queued int `json:"queued"`
}

type Watch struct {
	Days      int        `json:"days"`
	From      string     `json:"from"`
	To        string     `json:"to"`
	Live      Live       `json:"live"`
	Targets   []Target   `json:"targets"`
	Funnel    []Step     `json:"funnel"`
	Daily     []WatchDay `json:"daily"`
	Stages    []Stage    `json:"stages"`
	Rounds    []RoundRow `json:"rounds"`
	Spend     Spend      `json:"spend"`
	Ends      []Count    `json:"ends"`
	Errors    []Count    `json:"errors"`
	Reports   []Count    `json:"reports"`
	Demo      Demo       `json:"demo"`
	UpdatedAt string     `json:"updatedAt"`
}

// core is the set of figures the targets are made from, for one window of time.
type core struct {
	Created, Started, Finished, Normal, Faulted int
	ReplyN                                      int
	ReplyP50, ReplyP95                          *float64
	RepeatN, RepeatYes                          int
	CostTotal                                   float64
}

func (h *Handler) watch(w http.ResponseWriter, r *http.Request) {
	if !h.guard(w, r) {
		return
	}
	days := 30
	if v := r.URL.Query().Get("days"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || (n != 7 && n != 30 && n != 90) {
			httpx.WriteError(w, http.StatusBadRequest, "bad_range", "days must be 7, 30 or 90.")
			return
		}
		days = n
	}
	out, err := h.loadWatch(r.Context(), days, time.Now().UTC())
	if err != nil {
		httpx.Internal(w, h.log, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handler) loadWatch(ctx context.Context, days int, now time.Time) (Watch, error) {
	today := now.Truncate(24 * time.Hour)
	from := today.AddDate(0, 0, -(days - 1))
	to := today.AddDate(0, 0, 1)
	prevFrom := from.AddDate(0, 0, -days)
	out := Watch{Days: days, From: from.Format("2006-01-02"), To: today.Format("2006-01-02"), UpdatedAt: now.Format(time.RFC3339)}

	cur, err := h.core(ctx, from, to)
	if err != nil {
		return out, err
	}
	prev, err := h.core(ctx, prevFrom, from)
	if err != nil {
		return out, err
	}
	out.Targets = targets(cur, prev)
	if out.Demo, err = h.demoTotals(ctx, from, to); err != nil {
		return out, err
	}

	if err := h.db.QueryRow(ctx, `
		select count(*) filter (where status = 'live' and coalesce(last_seen_at, started_at, created_at) > now() - interval '3 minutes'),
		       count(*) filter (where status = 'queued')
		from interview_sessions where status in ('live', 'queued') and not demo`).Scan(&out.Live.Live, &out.Live.Queued); err != nil {
		return out, err
	}

	var reportsReady int
	if err := h.db.QueryRow(ctx, `
		select count(*) filter (where report_status = 'ready') from interview_sessions
		where created_at >= $1 and created_at < $2 and started_at is not null and not demo`, from, to).Scan(&reportsReady); err != nil {
		return out, err
	}
	out.Funnel = []Step{
		{"Created", cur.Created},
		{"Started the call", cur.Started},
		{"Ended normally", cur.Normal},
		{"Report ready", reportsReady},
	}

	if out.Daily, err = h.daily(ctx, from, to); err != nil {
		return out, err
	}
	if out.Stages, err = h.stages(ctx, from, to); err != nil {
		return out, err
	}
	if out.Rounds, err = h.rounds(ctx, from, to); err != nil {
		return out, err
	}
	if out.Spend, err = h.spend(ctx, from, to, cur.Started); err != nil {
		return out, err
	}
	if out.Ends, err = h.counts(ctx, `
		select case when end_reason = '' then 'unknown' else end_reason end, count(*) from interview_sessions
		where status = 'ended' and not demo and created_at >= $1 and created_at < $2 group by 1 order by 2 desc, 1`, from, to); err != nil {
		return out, err
	}
	if out.Errors, err = h.counts(ctx, `
		select coalesce(nullif(e.data->>'stage', ''), 'unknown'), count(*) from interview_events e
		join interview_sessions s on s.id = e.session_id
		where e.kind = 'error' and not s.demo and s.created_at >= $1 and s.created_at < $2 group by 1 order by 2 desc, 1`, from, to); err != nil {
		return out, err
	}
	out.Reports, err = h.counts(ctx, `
		select report_status, count(*) from interview_sessions
		where status = 'ended' and not demo and created_at >= $1 and created_at < $2 group by 1 order by 2 desc, 1`, from, to)
	return out, err
}

// replyCTE gives, for each spoken reply that follows something the candidate said, the time from the end of their speech to the
// first sound of the reply. The opening line has nothing before it and is left out; so are gaps over 30 s (the candidate asked for a moment).
const replyCTE = `
	with reply as (
		select s.created_at::date as day, (fa.at_ms - se.at_ms)::float8 as ms
		from interview_events fa
		join interview_sessions s on s.id = fa.session_id
		cross join lateral (
			select max(p.at_ms) as at_ms from interview_events p
			where p.session_id = fa.session_id and p.kind = 'speech_end' and p.seq < fa.seq
			  and p.seq > coalesce((select max(q.seq) from interview_events q where q.session_id = fa.session_id and q.kind = 'tts_first_audio' and q.seq < fa.seq), -1)
		) se
		where fa.kind = 'tts_first_audio' and not s.demo and s.created_at >= $1 and s.created_at < $2
		  and se.at_ms is not null and fa.at_ms - se.at_ms between 0 and 30000
	)`

func (h *Handler) core(ctx context.Context, from, to time.Time) (core, error) {
	var c core
	err := h.db.QueryRow(ctx, `
		select count(*),
		       count(*) filter (where started_at is not null),
		       count(*) filter (where status in ('ended', 'failed')),
		       count(*) filter (where status = 'ended' and end_reason in ('user', 'time')),
		       count(*) filter (where status in ('ended', 'failed') and (status = 'failed' or end_reason = 'fault'))
		from interview_sessions where not demo and created_at >= $1 and created_at < $2`, from, to,
	).Scan(&c.Created, &c.Started, &c.Finished, &c.Normal, &c.Faulted)
	if err != nil {
		return c, err
	}
	if err := h.db.QueryRow(ctx, replyCTE+`
		select count(*), percentile_cont(0.5) within group (order by ms), percentile_cont(0.95) within group (order by ms) from reply`,
		from, to).Scan(&c.ReplyN, &c.ReplyP50, &c.ReplyP95); err != nil {
		return c, err
	}
	// Only interviews old enough to have had the full week count, so a recent window is not judged too early.
	cutoff := time.Now().UTC().Add(-repeatWindow)
	if cutoff.After(to) {
		cutoff = to
	}
	if err := h.db.QueryRow(ctx, `
		with first as (
			select user_id, min(ended_at) as t from interview_sessions
			where status = 'ended' and not demo and end_reason in ('user', 'time') and ended_at is not null group by user_id
		)
		select count(*) filter (where t >= $1 and t < $2),
		       count(*) filter (where t >= $1 and t < $2 and exists (
		         select 1 from interview_sessions n where n.user_id = f.user_id and not n.demo and n.started_at > f.t and n.started_at <= f.t + $3::interval))
		from first f`, from, cutoff, repeatWindow.String()).Scan(&c.RepeatN, &c.RepeatYes); err != nil {
		return c, err
	}
	err = h.db.QueryRow(ctx, `
		select coalesce(sum(u.cost_usd), 0)::float8 from ai_usage u
		join interview_sessions s on s.id = u.session_id
		where s.started_at is not null and not s.demo and s.created_at >= $1 and s.created_at < $2`, from, to).Scan(&c.CostTotal)
	return c, err
}

func ratio(a, b int) *float64 {
	if b == 0 {
		return nil
	}
	v := float64(a) / float64(b) * 100
	return &v
}

func perStart(total float64, started int) *float64 {
	if started == 0 {
		return nil
	}
	v := total / float64(started)
	return &v
}

func judge(v *float64, n int, target float64, atLeast bool) string {
	switch {
	case v == nil || n == 0:
		return "nodata"
	case n < minSample:
		return "early"
	case atLeast && *v >= target, !atLeast && *v <= target:
		return "met"
	}
	return "miss"
}

func targets(c, p core) []Target {
	normal, fault, repeat := ratio(c.Normal, c.Finished), ratio(c.Faulted, c.Finished), ratio(c.RepeatYes, c.RepeatN)
	cost := perStart(c.CostTotal, c.Started)
	mk := func(key, label, unit string, v, prev *float64, target float64, atLeast bool, n int, note string) Target {
		goal := "atMost"
		if atLeast {
			goal = "atLeast"
		}
		return Target{Key: key, Label: label, Unit: unit, Value: v, Previous: prev, Target: target, Goal: goal, Status: judge(v, n, target, atLeast), Sample: n, Note: note}
	}
	return []Target{
		mk("normal_end", "Interviews that end normally", "pct", normal, ratio(p.Normal, p.Finished), targetNormalEndPct, true, c.Finished,
			"Ran to the time limit or the candidate finished, out of interviews that are over."),
		mk("fault", "Interviews lost to our system", "pct", fault, ratio(p.Faulted, p.Finished), targetFaultPct, false, c.Finished,
			"Failed, or ended with a fault, out of interviews that are over."),
		mk("reply_p50", "Reply time, median", "ms", c.ReplyP50, p.ReplyP50, targetReplyP50MS, false, c.ReplyN,
			"From the end of the candidate's speech to the first sound of the reply."),
		mk("reply_p95", "Reply time, slowest 1 in 20", "ms", c.ReplyP95, p.ReplyP95, targetReplyP95MS, false, c.ReplyN,
			"The 95th percentile of the same figure."),
		mk("repeat", "Finished one, started another within 7 days", "pct", repeat, ratio(p.RepeatYes, p.RepeatN), targetRepeatPct, true, c.RepeatN,
			"Counts people whose first finished interview is over a week old."),
		mk("cost", "Model cost per started interview", "usd", cost, perStart(p.CostTotal, p.Started), targetCostUSD, false, c.Started,
			"Planning, replies and report, for interviews that started."),
	}
}

func (h *Handler) daily(ctx context.Context, from, to time.Time) ([]WatchDay, error) {
	days := int(to.Sub(from).Hours() / 24)
	rows, err := h.db.Query(ctx, replyCTE+`,
		d as (select generate_series($1::date, ($2::date - 1), '1 day')::date as day),
		lat as (select day, percentile_cont(0.5) within group (order by ms) as p50, percentile_cont(0.95) within group (order by ms) as p95 from reply group by day)
		select to_char(d.day, 'YYYY-MM-DD'),
		  (select count(*) from interview_sessions s where not s.demo and s.created_at::date = d.day and s.started_at is not null),
		  (select count(*) from interview_sessions s where not s.demo and s.created_at::date = d.day and s.status = 'ended' and s.end_reason in ('user', 'time')),
		  (select count(*) from interview_sessions s where not s.demo and s.created_at::date = d.day and (s.status = 'failed' or (s.status = 'ended' and s.end_reason = 'fault'))),
		  (select count(*) from interview_sessions s where not s.demo and s.created_at::date = d.day and s.status = 'ended' and s.end_reason not in ('user', 'time', 'fault')),
		  lat.p50, lat.p95,
		  (select coalesce(sum(u.cost_usd), 0)::float8 from ai_usage u where u.created_at::date = d.day and `+realUsage("u")+`)
		from d left join lat on lat.day = d.day order by d.day`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]WatchDay, 0, days)
	for rows.Next() {
		var d WatchDay
		if err := rows.Scan(&d.Date, &d.Started, &d.Completed, &d.Faulted, &d.Other, &d.ReplyP50, &d.ReplyP95, &d.SpendUSD); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

var stageLabels = []struct{ key, label string }{
	{"stt_done", "Transcribing the answer"},
	{"llm_first_token", "First words from the model"},
	{"tts_first_audio", "First sound after the reply starts"},
}

func (h *Handler) stages(ctx context.Context, from, to time.Time) ([]Stage, error) {
	rows, err := h.db.Query(ctx, `
		select kind, count(v), percentile_cont(0.5) within group (order by v), percentile_cont(0.95) within group (order by v) from (
			select e.kind, case e.kind when 'tts_first_audio' then (e.data->>'sinceReplyMs')::float8 else (e.data->>'ms')::float8 end as v
			from interview_events e join interview_sessions s on s.id = e.session_id
			where e.kind in ('stt_done', 'llm_first_token', 'tts_first_audio') and not s.demo and s.created_at >= $1 and s.created_at < $2
		) x where v is not null group by kind`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	got := map[string]Stage{}
	for rows.Next() {
		var s Stage
		if err := rows.Scan(&s.Key, &s.Samples, &s.P50, &s.P95); err != nil {
			return nil, err
		}
		got[s.Key] = s
	}
	out := []Stage{}
	for _, l := range stageLabels { // the order is the order things happen in
		if s, ok := got[l.key]; ok {
			s.Label = l.label
			out = append(out, s)
		}
	}
	return out, rows.Err()
}

func (h *Handler) rounds(ctx context.Context, from, to time.Time) ([]RoundRow, error) {
	rows, err := h.db.Query(ctx, `
		select s.round,
		  count(*) filter (where s.started_at is not null),
		  count(*) filter (where s.status in ('ended', 'failed')),
		  count(*) filter (where s.status = 'ended' and s.end_reason in ('user', 'time')),
		  coalesce(avg(s.used_seconds) filter (where s.started_at is not null), 0)::float8 / 60,
		  (select coalesce(sum(u.cost_usd), 0)::float8 from ai_usage u join interview_sessions x on x.id = u.session_id
		     where x.round = s.round and not x.demo and x.started_at is not null and x.created_at >= $1 and x.created_at < $2)
		from interview_sessions s where not s.demo and s.created_at >= $1 and s.created_at < $2
		group by s.round order by 2 desc, 1`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RoundRow{}
	for rows.Next() {
		var r RoundRow
		var cost float64
		if err := rows.Scan(&r.Round, &r.Started, &r.Finished, &r.Completed, &r.AvgMinutes, &cost); err != nil {
			return nil, err
		}
		r.CostPerStart = perStart(cost, r.Started)
		r.CompletedRate = ratio(r.Completed, r.Finished)
		out = append(out, r)
	}
	return out, rows.Err()
}

func (h *Handler) spend(ctx context.Context, from, to time.Time, started int) (Spend, error) {
	var s Spend
	if err := h.db.QueryRow(ctx, `
		select coalesce(sum(cost_usd), 0)::float8, coalesce(sum(cost_usd) filter (where created_at >= current_date), 0)::float8,
		       count(*), avg(duration_ms)::float8
		from ai_usage where created_at >= $1 and created_at < $2 and `+realUsage("ai_usage"), from, to).Scan(&s.TotalUSD, &s.TodayUSD, &s.ModelCalls, &s.AvgCallMS); err != nil {
		return s, err
	}
	s.PerStartUSD = perStart(s.TotalUSD, started)
	var err error
	if s.ByPurpose, err = h.amounts(ctx, "purpose", from, to); err != nil {
		return s, err
	}
	s.ByModel, err = h.amounts(ctx, "model", from, to)
	return s, err
}

// amounts groups the model spend by a column; col is one of two fixed names, never a request value.
func (h *Handler) amounts(ctx context.Context, col string, from, to time.Time) ([]Amount, error) {
	rows, err := h.db.Query(ctx, `
		select case when `+col+` = '' then 'unknown' else `+col+` end, coalesce(sum(cost_usd), 0)::float8, count(*)
		from ai_usage where created_at >= $1 and created_at < $2 and `+realUsage("ai_usage")+` group by 1 order by 2 desc, 1`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Amount{}
	for rows.Next() {
		var a Amount
		if err := rows.Scan(&a.Name, &a.USD, &a.Calls); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (h *Handler) counts(ctx context.Context, query string, from, to time.Time) ([]Count, error) {
	rows, err := h.db.Query(ctx, query, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Count{}
	for rows.Next() {
		var c Count
		if err := rows.Scan(&c.Name, &c.Count); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// realUsage keeps a guest's model calls (the public demo's) out of the interview numbers. The demo has its own totals.
func realUsage(table string) string {
	return "not exists (select 1 from users g where g.id = " + table + ".user_id and g.is_guest)"
}
