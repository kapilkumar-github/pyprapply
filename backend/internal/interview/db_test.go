package interview

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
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
type env struct {
	t     *testing.T
	srv   *httptest.Server
	pool  *pgxpool.Pool
	store *Store
	h     *Handler
}

func newEnv(t *testing.T, cfg Config) *env {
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
