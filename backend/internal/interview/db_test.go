package interview

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"pypr/backend/internal/auth"
	"pypr/backend/internal/db"
	"pypr/backend/internal/email"
	"pypr/backend/internal/httpx"
)

// These tests need a disposable Postgres: TEST_DATABASE_URL=postgres://… go test ./internal/interview
// TestMain gives this package its own database: the tests clear and fill the problem banks, and other packages' tests share the server.
func TestMain(m *testing.M) {
	base := os.Getenv("TEST_DATABASE_URL")
	if base == "" {
		os.Exit(m.Run())
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, base)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	name := fmt.Sprintf("interview_test_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, `create database `+name); err != nil {
		fmt.Fprintln(os.Stderr, "create database:", err)
		os.Exit(1)
	}
	u, _ := url.Parse(base)
	u.Path = "/" + name
	os.Setenv("TEST_DATABASE_URL", u.String())
	code := m.Run()
	_, _ = admin.Exec(ctx, `drop database if exists `+name+` with (force)`)
	admin.Close()
	os.Exit(code)
}

type env struct {
	t     *testing.T
	srv   *httptest.Server
	pool  *pgxpool.Pool
	store *Store
	h     *Handler
}

func newEnv(t *testing.T, cfg Config) *env { return newEnvWith(t, cfg, nil) }

// newEnvWith lets a test set up the store (credits, budget) before the routes are made.
func newEnvWith(t *testing.T, cfg Config, setup func(*Store)) *env {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	if err := db.Migrate(ctx, url); err != nil {
		t.Fatal(err)
	}
	pool, err := db.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	log := slog.New(slog.DiscardHandler)
	svc, err := auth.NewService(auth.PGStore{DB: pool}, &email.Fake{}, "http://localhost", log)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	ah := auth.NewHandler(svc, log, false)
	ah.Register(mux)
	store := &Store{DB: pool}
	if setup != nil {
		setup(store)
	}
	h := NewHandler(store, log, cfg, nil)
	h.Register(mux, ah.RequireUser, ah.RequireVerified)
	srv := httptest.NewServer(httpx.RequireJSON(mux))
	t.Cleanup(srv.Close)
	return &env{t, srv, pool, store, h}
}

type client struct {
	e         *env
	token, id string
	email     string
}

func (e *env) user() *client {
	ctx := context.Background()
	svc, _ := auth.NewService(auth.PGStore{DB: e.pool}, &email.Fake{}, "http://localhost", slog.New(slog.DiscardHandler))
	addr := fmt.Sprintf("ada-%d@example.com", time.Now().UnixNano())
	s, err := svc.Signup(ctx, "Ada", addr, "correct horse battery")
	if err != nil {
		e.t.Fatal(err)
	}
	c := &client{e: e, token: s.Token, email: addr}
	var me struct{ ID string }
	c.do("GET", "/api/auth/me", nil, &me, 200)
	c.id = me.ID
	if _, err := e.pool.Exec(ctx, `update users set email_verified_at = now() where id = $1`, c.id); err != nil {
		e.t.Fatal(err)
	}
	return c
}

func (c *client) resume(title string) string {
	var id string
	if err := c.e.pool.QueryRow(context.Background(),
		`insert into resumes (user_id, title, data) values ($1, $2, $3) returning id`, c.id, title, resumeJSON).Scan(&id); err != nil {
		c.e.t.Fatal(err)
	}
	return id
}

func (c *client) do(method, path string, body, out any, want int) {
	c.e.t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	} else if method != "GET" {
		buf.WriteString("{}")
	}
	req, _ := http.NewRequest(method, c.e.srv.URL+path, &buf)
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: c.token})
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		c.e.t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != want {
		var b bytes.Buffer
		_, _ = b.ReadFrom(res.Body)
		c.e.t.Fatalf("%s %s: status %d, want %d: %s", method, path, res.StatusCode, want, b.String())
	}
	if out != nil {
		if err := json.NewDecoder(res.Body).Decode(out); err != nil {
			c.e.t.Fatal(err)
		}
	}
}

func (c *client) start(resume string, minutes int) Session {
	var s Session
	c.do("POST", "/api/interviews", map[string]any{"resumeId": resume, "round": "hiring_manager", "minutes": minutes, "company": "Acme", "jobDescription": "Go backend"}, &s, 201)
	c.e.h.Wait()
	return s
}

var open = Config{Enabled: true, VoiceURL: "wss://voice.test"}

func TestCreateDetectsLevelAndPreparesPlan(t *testing.T) {
	e := newEnv(t, open)
	a := e.user()
	s := a.start(a.resume("A"), 30)
	if s.Status != "draft" || s.Level != Senior || s.LevelSource != "detected" || s.ChosenMinutes != 30 {
		t.Fatalf("created: %+v", s)
	}
	var d struct{ Session Session }
	a.do("GET", "/api/interviews/"+s.ID, nil, &d, 200)
	if d.Session.Status != "ready" || !d.Session.PlanReady {
		t.Fatalf("after the plan job: %+v", d.Session)
	}
	// The plan itself never reaches the browser.
	var raw map[string]json.RawMessage
	a.do("GET", "/api/interviews/"+s.ID, nil, &raw, 200)
	if bytes.Contains(raw["session"], []byte("strongSigns")) || bytes.Contains(raw["session"], []byte("resume_context")) {
		t.Error("plan or resume context leaked into the response")
	}
}

func TestOptionsDetectsLevelForOwnResumeOnly(t *testing.T) {
	e := newEnv(t, open)
	a, b := e.user(), e.user()
	r := a.resume("A")
	var o struct {
		DetectedLevel string
		Rounds        []roundView
	}
	a.do("GET", "/api/interviews/options?resumeId="+r, nil, &o, 200)
	if o.DetectedLevel != Senior || len(o.Rounds) != 7 {
		t.Fatalf("%+v", o)
	}
	on := 0
	for _, rd := range o.Rounds {
		if rd.Available {
			on++
		}
	}
	if on != 1 {
		t.Errorf("only hiring manager is open, got %d", on)
	}
	b.do("GET", "/api/interviews/options?resumeId="+r, nil, nil, 404)
}

func TestValidation(t *testing.T) {
	e := newEnv(t, open)
	a := e.user()
	r := a.resume("A")
	for name, body := range map[string]map[string]any{
		"unknown round":      {"resumeId": r, "round": "nope", "minutes": 30},
		"closed round":       {"resumeId": r, "round": "dsa", "minutes": 45},
		"length not offered": {"resumeId": r, "round": "hiring_manager", "minutes": 45},
		"no resume":          {"round": "hiring_manager", "minutes": 30},
		"bad level":          {"resumeId": r, "round": "hiring_manager", "minutes": 30, "level": "god"},
	} {
		a.do("POST", "/api/interviews", body, nil, 422)
		_ = name
	}
}

func TestTwoAccounts(t *testing.T) {
	e := newEnv(t, open)
	a, b := e.user(), e.user()
	aResume := a.resume("A")
	s := a.start(aResume, 15)

	// B cannot start an interview from A's resume.
	b.do("POST", "/api/interviews", map[string]any{"resumeId": aResume, "round": "hiring_manager", "minutes": 15}, nil, 404)
	// B cannot see, list, delete, ticket or read events of A's interview.
	b.do("GET", "/api/interviews/"+s.ID, nil, nil, 404)
	b.do("GET", "/api/interviews/"+s.ID+"/events", nil, nil, 404)
	b.do("POST", "/api/interviews/"+s.ID+"/ticket", nil, nil, 404)
	b.do("DELETE", "/api/interviews/"+s.ID, nil, nil, 404)
	var list []Session
	b.do("GET", "/api/interviews", nil, &list, 200)
	if len(list) != 0 {
		t.Fatalf("B sees %d interviews", len(list))
	}
	// A still has it.
	a.do("GET", "/api/interviews/"+s.ID, nil, nil, 200)

	// Writes that name A's interview through B's id do nothing.
	ctx := context.Background()
	if err := e.store.AppendTurn(ctx, b.id, s.ID, Turn{Seq: 1, Role: "candidate", Text: "injected"}); err != nil {
		t.Fatal(err)
	}
	if err := e.store.SaveArtifact(ctx, b.id, s.ID, "notes", 1, json.RawMessage(`{"x":1}`)); err != nil {
		t.Fatal(err)
	}
	if err := e.store.AppendEvents(ctx, b.id, s.ID, []Event{{Seq: 1, Kind: "x"}}); err != nil {
		t.Fatal(err)
	}
	var n int
	e.pool.QueryRow(ctx, `select (select count(*) from interview_turns where session_id = $1) + (select count(*) from interview_artifacts where session_id = $1)
		+ (select count(*) from interview_events where session_id = $1)`, s.ID).Scan(&n)
	if n != 0 {
		t.Fatalf("user B wrote %d rows into A's interview", n)
	}
	// A ticket for B's own interview cannot be redeemed for A's.
	bs := b.start(b.resume("B"), 15)
	var tk struct{ Ticket string }
	b.do("POST", "/api/interviews/"+bs.ID+"/ticket", nil, &tk, 200)
	red, err := e.store.RedeemTicket(ctx, tk.Ticket)
	if err != nil || red.UserID != b.id || red.SessionID != bs.ID {
		t.Fatalf("redeemed %+v %v", red, err)
	}
	if _, err := e.store.LoadCall(ctx, b.id, s.ID); err == nil {
		t.Error("B loaded A's interview for a call")
	}
}

func TestTicketRules(t *testing.T) {
	e := newEnv(t, open)
	a := e.user()
	s := a.start(a.resume("A"), 30)
	var tk struct {
		Ticket       string
		URL          string
		ExpiresIn    int
		LimitSeconds int
	}
	a.do("POST", "/api/interviews/"+s.ID+"/ticket", nil, &tk, 200)
	if tk.Ticket == "" || tk.URL != "wss://voice.test" || tk.ExpiresIn != 60 || tk.LimitSeconds != 1800 {
		t.Fatalf("%+v", tk)
	}
	ctx := context.Background()
	var stored int
	e.pool.QueryRow(ctx, `select count(*) from interview_tickets where ticket_hash = convert_to($1, 'UTF8')`, tk.Ticket).Scan(&stored)
	if stored != 0 {
		t.Error("the plain ticket must not be stored")
	}
	if _, err := e.store.RedeemTicket(ctx, tk.Ticket); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.RedeemTicket(ctx, tk.Ticket); err == nil {
		t.Error("a ticket worked twice")
	}
	if _, err := e.store.RedeemTicket(ctx, "made-up"); err == nil {
		t.Error("an unknown ticket worked")
	}
	// An expired ticket does not work.
	a.do("POST", "/api/interviews/"+s.ID+"/ticket", nil, &tk, 200)
	e.pool.Exec(ctx, `update interview_tickets set expires_at = now() - interval '1 second' where session_id = $1 and used_at is null`, s.ID)
	if _, err := e.store.RedeemTicket(ctx, tk.Ticket); err == nil {
		t.Error("an expired ticket worked")
	}
}

func TestClockStartsOnceAndEndIsFinal(t *testing.T) {
	e := newEnv(t, open)
	a := e.user()
	s := a.start(a.resume("A"), 15)
	ctx := context.Background()
	c1, err := e.store.LoadCall(ctx, a.id, s.ID)
	if err != nil || c1.StartedAt == nil || c1.Status != "live" || len(c1.Plan.Parts) == 0 || c1.ResumeContext == "" {
		t.Fatalf("%+v %v", c1, err)
	}
	time.Sleep(20 * time.Millisecond)
	c2, _ := e.store.LoadCall(ctx, a.id, s.ID) // a reconnect or a second tab
	if !c2.StartedAt.Equal(*c1.StartedAt) {
		t.Error("the start time moved on reconnect")
	}
	if err := e.store.SaveUsed(ctx, a.id, s.ID, 90); err != nil {
		t.Fatal(err)
	}
	e.store.SaveUsed(ctx, a.id, s.ID, 30) // never goes backwards
	if err := e.store.EndCall(ctx, a.id, s.ID, 100, "time"); err != nil {
		t.Fatal(err)
	}
	e.store.EndCall(ctx, a.id, s.ID, 5, "again") // a second end changes nothing
	got, _ := e.store.Get(ctx, a.id, s.ID)
	if got.Status != "ended" || got.UsedSeconds != 100 || got.EndReason != "time" || got.ReportStatus != "pending" {
		t.Fatalf("%+v", got)
	}
	a.do("POST", "/api/interviews/"+s.ID+"/ticket", nil, nil, 409)
	if _, err := e.store.LoadCall(ctx, a.id, s.ID); err == nil {
		t.Error("an ended interview was reopened")
	}
}

func TestArtifactVersionsOnlyMoveForward(t *testing.T) {
	e := newEnv(t, open)
	a := e.user()
	s := a.start(a.resume("A"), 15)
	ctx := context.Background()
	e.store.SaveArtifact(ctx, a.id, s.ID, "notes", 2, json.RawMessage(`{"v":2}`))
	e.store.SaveArtifact(ctx, a.id, s.ID, "notes", 1, json.RawMessage(`{"v":1}`))
	arts, _ := e.store.Artifacts(ctx, a.id, s.ID)
	if len(arts) != 1 || arts[0].Version != 2 || string(arts[0].Content) != `{"v": 2}` {
		t.Fatalf("%+v", arts)
	}
}

func TestDraftHasNoTicketAndFeatureGate(t *testing.T) {
	e := newEnv(t, open)
	a := e.user()
	ctx := context.Background()
	s, _ := e.store.Create(ctx, NewSession{UserID: a.id, ResumeID: a.resume("A"), Round: "hiring_manager", Level: Mid, LevelSource: "chosen", Minutes: 15})
	a.do("POST", "/api/interviews/"+s.ID+"/ticket", nil, nil, 409)

	off := newEnv(t, Config{})
	u := off.user()
	u.do("GET", "/api/interviews", nil, nil, 404)
	u.do("GET", "/api/interviews/options", nil, nil, 404)

	only := newEnv(t, Config{Enabled: true, AllowEmails: []string{"nobody@example.com"}, VoiceURL: "wss://x"})
	only.user().do("GET", "/api/interviews", nil, nil, 404)
}

func TestDeleteRemovesEverything(t *testing.T) {
	e := newEnv(t, open)
	a := e.user()
	s := a.start(a.resume("A"), 15)
	ctx := context.Background()
	e.store.AppendTurn(ctx, a.id, s.ID, Turn{Seq: 1, Role: "interviewer", Text: "hello"})
	e.store.SaveArtifact(ctx, a.id, s.ID, "notes", 1, json.RawMessage(`{}`))
	e.store.AppendEvents(ctx, a.id, s.ID, []Event{{Seq: 1, Kind: "x"}})
	a.do("DELETE", "/api/interviews/"+s.ID, nil, nil, 204)
	var n int
	e.pool.QueryRow(ctx, `select (select count(*) from interview_turns where session_id = $1) + (select count(*) from interview_artifacts where session_id = $1)
		+ (select count(*) from interview_events where session_id = $1) + (select count(*) from interview_sessions where id = $1)`, s.ID).Scan(&n)
	if n != 0 {
		t.Fatalf("%d rows left", n)
	}
}

func (e *env) finished(c *client, resume string, candidateText string) Session {
	ctx := context.Background()
	// Reports left over from other tests would be taken by the worker first; set them aside so this test sees only its own.
	e.pool.Exec(ctx, `update interview_sessions set report_status = 'ready' where report_status in ('pending', 'running')`)
	s := c.start(resume, 30)
	if _, err := e.store.LoadCall(ctx, c.id, s.ID); err != nil {
		e.t.Fatal(err)
	}
	e.store.AppendTurn(ctx, c.id, s.ID, Turn{Seq: 1, Role: "interviewer", Text: "Tell me about a project."})
	e.store.AppendTurn(ctx, c.id, s.ID, Turn{Seq: 2, Role: "candidate", Text: candidateText, EndedMS: 60000})
	if err := e.store.EndCall(ctx, c.id, s.ID, 1200, "time"); err != nil {
		e.t.Fatal(err)
	}
	return s
}

func TestReportWorkerAndRoutes(t *testing.T) {
	e := newEnv(t, open)
	a, b := e.user(), e.user()
	s := e.finished(a, a.resume("A"), "I led the migration and cut p99 latency from 800 ms to 120 ms. "+talk)
	ctx := context.Background()
	good := fakeAssessor{a: Assessment{Summary: "Solid.", Scores: []Score{{Area: "Ownership", Score: ip(4), Evidence: "I led the migration and cut p99 latency"}}}}
	w := &ReportWorker{Store: e.store, Assessor: good, Log: slog.New(slog.DiscardHandler)}
	var d struct {
		Session Session
		Report  json.RawMessage
	}
	a.do("GET", "/api/interviews/"+s.ID, nil, &d, 200)
	if d.Session.ReportStatus != "pending" || d.Report != nil && string(d.Report) != "null" {
		t.Fatalf("after the call: %+v", d.Session)
	}
	if !w.Once(ctx, time.Second) || w.Once(ctx, time.Second) {
		t.Fatal("the worker must take exactly one waiting report")
	}
	a.do("GET", "/api/interviews/"+s.ID, nil, &d, 200)
	var r Report
	if d.Session.ReportStatus != "ready" || json.Unmarshal(d.Report, &r) != nil || !r.Assessed || r.Summary == "" || len(r.Scores) != 5 {
		t.Fatalf("ready report: %+v %s", d.Session, d.Report)
	}
	// Another user sees nothing of it.
	b.do("GET", "/api/interviews/"+s.ID, nil, nil, 404)
	b.do("POST", "/api/interviews/"+s.ID+"/report", nil, nil, 404)
}

func TestReportRetryAfterFailure(t *testing.T) {
	e := newEnv(t, open)
	a := e.user()
	s := e.finished(a, a.resume("A"), "I led the migration. "+talk)
	ctx := context.Background()
	w := &ReportWorker{Store: e.store, Assessor: fakeAssessor{err: errors.New("model down")}, Log: slog.New(slog.DiscardHandler)}
	for i := 0; i < 3; i++ { // three attempts, then it stays failed
		if !w.Once(ctx, time.Second) {
			t.Fatalf("attempt %d found nothing", i+1)
		}
	}
	if w.Once(ctx, time.Second) {
		t.Fatal("a failed report must not be taken again on its own")
	}
	got, _ := e.store.Get(ctx, a.id, s.ID)
	if got.ReportStatus != "failed" {
		t.Fatalf("%+v", got)
	}
	a.do("POST", "/api/interviews/"+s.ID+"/report", nil, nil, 202)
	w.Assessor = fakeAssessor{a: Assessment{Summary: "Better now."}}
	if !w.Once(ctx, time.Second) {
		t.Fatal("the retry wasn't picked up")
	}
	if got, _ = e.store.Get(ctx, a.id, s.ID); got.ReportStatus != "ready" {
		t.Fatalf("%+v", got)
	}
	a.do("POST", "/api/interviews/"+s.ID+"/report", nil, nil, 404) // nothing to retry once it is ready
}

func TestStuckReportIsTakenAgain(t *testing.T) {
	e := newEnv(t, open)
	a := e.user()
	s := e.finished(a, a.resume("A"), "I led the migration. "+talk)
	ctx := context.Background()
	if _, ok, _ := e.store.ClaimReport(ctx); !ok { // a worker takes it and dies
		t.Fatal("nothing to claim")
	}
	if _, ok, _ := e.store.ClaimReport(ctx); ok {
		t.Fatal("a running report was taken twice")
	}
	e.pool.Exec(ctx, `update interview_sessions set report_updated_at = now() - interval '6 minutes' where id = $1`, s.ID)
	if _, ok, _ := e.store.ClaimReport(ctx); !ok {
		t.Fatal("a report stuck for over five minutes must be taken again")
	}
}

func TestDesignRoundAsksADifferentQuestionEachTimeAndHidesTheAnswer(t *testing.T) {
	e := newEnv(t, Config{Enabled: true, VoiceURL: "wss://x", Rounds: []string{"hld", "lld"}})
	a := e.user()
	r := a.resume("A")
	titles := map[string]bool{}
	for i := 0; i < 4; i++ {
		var s Session
		a.do("POST", "/api/interviews", map[string]any{"resumeId": r, "round": "hld", "minutes": 30}, &s, 201)
		e.h.Wait()
		var raw map[string]json.RawMessage
		a.do("GET", "/api/interviews/"+s.ID, nil, &raw, 200)
		var q PublicQuestion
		if err := json.Unmarshal(raw["question"], &q); err != nil || q.Title == "" || q.Statement == "" {
			t.Fatalf("no question: %s", raw["question"])
		}
		if titles[q.Title] {
			t.Fatalf("the same question twice in a row of fresh interviews: %s", q.Title)
		}
		titles[q.Title] = true
		for _, leak := range []string{"Non-functional", "Numbers a good answer", "Hidden", "checklist", "Needs"} {
			if bytes.Contains(raw["question"], []byte(leak)) || bytes.Contains(raw["session"], []byte(leak)) {
				t.Fatalf("the answer leaked (%s): %s", leak, raw["question"])
			}
		}
		call, err := e.store.LoadCall(context.Background(), a.id, s.ID)
		if err != nil || call.Question.Hidden == "" || len(call.Question.Needs) == 0 {
			t.Fatalf("the call must carry the full question: %+v %v", call.Question, err)
		}
	}
}
