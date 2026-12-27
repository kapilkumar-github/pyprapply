package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"pypr/backend/internal/db"
)

// These tests need a disposable Postgres: TEST_DATABASE_URL=postgres://… go test -p 1 ./internal/admin
// Each run gets its own database, so the seeded interviews are the only ones counted.
func watchEnv(t *testing.T) (*Handler, *pgxpool.Pool) {
	base := os.Getenv("TEST_DATABASE_URL")
	if base == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	root, err := pgxpool.New(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("admin_watch_%d", time.Now().UnixNano())
	if _, err := root.Exec(ctx, `create database `+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = root.Exec(ctx, `drop database if exists `+name+` with (force)`)
		root.Close()
	})
	u, _ := url.Parse(base)
	u.Path = "/" + name
	if err := db.Migrate(ctx, u.String()); err != nil {
		t.Fatal(err)
	}
	pool, err := db.Open(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return NewHandler(pool, slog.New(slog.DiscardHandler), "secret"), pool
}

type seed struct {
	t    *testing.T
	pool *pgxpool.Pool
}

func (s seed) user(n int) string {
	var id string
	if err := s.pool.QueryRow(context.Background(), `insert into users (name, email, password_hash) values ($1, $2, 'x') returning id`,
		fmt.Sprintf("u%d", n), fmt.Sprintf("u%d@example.com", n)).Scan(&id); err != nil {
		s.t.Fatal(err)
	}
	return id
}

// session adds an interview created daysAgo days ago. startedAgo and endedAgo are in hours before now; zero means "never".
func (s seed) session(user, status, reason string, createdDaysAgo float64, started, ended bool) string {
	var id string
	err := s.pool.QueryRow(context.Background(), `
		insert into interview_sessions (user_id, round, level, level_source, chosen_minutes, status, end_reason, used_seconds, created_at, started_at, ended_at, report_status)
		values ($1, 'hiring_manager', 'mid', 'chosen', 30, $2, $3, 1200,
		  now() - make_interval(secs => $4 * 86400),
		  case when $5 then now() - make_interval(secs => $4 * 86400) end,
		  case when $6 then now() - make_interval(secs => $4 * 86400) + interval '20 minutes' end,
		  case when $2 = 'ended' then 'ready' else 'none' end)
		returning id`, user, status, reason, createdDaysAgo, started, ended).Scan(&id)
	if err != nil {
		s.t.Fatal(err)
	}
	return id
}

func (s seed) event(id string, seq, at int, kind, data string) {
	if _, err := s.pool.Exec(context.Background(), `insert into interview_events (session_id, seq, at_ms, kind, data) values ($1, $2, $3, $4, $5::jsonb)`, id, seq, at, kind, data); err != nil {
		s.t.Fatal(err)
	}
}

func (s seed) usage(user, session, purpose string, usd float64) {
	if _, err := s.pool.Exec(context.Background(), `insert into ai_usage (user_id, session_id, purpose, model, cost_usd, duration_ms) values ($1, $2, $3, 'm1', $4, 900)`, user, session, purpose, usd); err != nil {
		s.t.Fatal(err)
	}
}

func get(t *testing.T, h *Handler, path, code string) (int, Watch) {
	req := httptest.NewRequest("GET", path, nil)
	req.Header.Set("X-Admin-Code", code)
	req.Header.Set("CF-Connecting-IP", "9.9.9.9")
	rec := httptest.NewRecorder()
	mux := http.NewServeMux()
	h.Register(mux)
	mux.ServeHTTP(rec, req)
	var w Watch
	if rec.Code == 200 {
		if err := json.Unmarshal(rec.Body.Bytes(), &w); err != nil {
			t.Fatal(err)
		}
	}
	return rec.Code, w
}

func target(w Watch, key string) Target {
	for _, t := range w.Targets {
		if t.Key == key {
			return t
		}
	}
	return Target{}
}

func near(v *float64, want float64) bool { return v != nil && math.Abs(*v-want) < 0.01 }

func TestWatchFigures(t *testing.T) {
	h, pool := watchEnv(t)
	s := seed{t, pool}
	u1, u2, u3, u4, u5, u6 := s.user(1), s.user(2), s.user(3), s.user(4), s.user(5), s.user(6)

	a := s.session(u1, "ended", "user", 1, true, true)
	s.event(a, 1, 5000, "speech_end", `{}`)
	s.event(a, 2, 6200, "tts_first_audio", `{"sinceReplyMs": 400}`)
	s.event(a, 3, 20000, "speech_end", `{}`)
	s.event(a, 4, 22000, "tts_first_audio", `{"sinceReplyMs": 500}`)
	s.event(a, 5, 100, "stt_done", `{"ms": 300}`)
	s.event(a, 6, 100, "error", `{"stage": "stt"}`)
	s.usage(u1, a, "plan", 0.01)
	s.usage(u1, a, "reply", 0.02)
	s.session(u2, "ended", "time", 1, true, true)
	s.session(u3, "ended", "fault", 1, true, true)
	d := s.session(u4, "failed", "", 1, false, false) // never started: its cost is not counted per started interview
	s.usage(u4, d, "plan", 0.50)
	// u5 finished one 10 days ago and started another 7 days ago (inside the week); u6 finished one and never came back.
	s.session(u5, "ended", "user", 10, true, true)
	s.session(u5, "ended", "user", 7, true, true)
	s.session(u6, "ended", "user", 10, true, true)

	if code, _ := get(t, h, "/api/admin/watch", "wrong"); code != http.StatusUnauthorized {
		t.Fatalf("wrong code: got %d, want 401", code)
	}
	if code, _ := get(t, h, "/api/admin/watch?days=5", "secret"); code != http.StatusBadRequest {
		t.Fatalf("days=5: got %d, want 400", code)
	}
	code, w := get(t, h, "/api/admin/watch?days=30", "secret")
	if code != 200 {
		t.Fatalf("got %d", code)
	}

	if got := w.Funnel[0].Count; got != 7 {
		t.Errorf("created = %d, want 7", got)
	}
	if got := w.Funnel[1].Count; got != 6 {
		t.Errorf("started = %d, want 6", got)
	}
	if n := target(w, "normal_end"); !near(n.Value, 5.0/7*100) || n.Sample != 7 || n.Status != "early" {
		t.Errorf("normal_end = %+v, want 71.4%% of 7, early", n)
	}
	if n := target(w, "fault"); !near(n.Value, 2.0/7*100) {
		t.Errorf("fault = %+v, want 28.6%%", n)
	}
	if n := target(w, "reply_p50"); !near(n.Value, 1600) || n.Sample != 2 {
		t.Errorf("reply_p50 = %+v, want 1600 ms from 2 replies", n)
	}
	if n := target(w, "repeat"); !near(n.Value, 50) || n.Sample != 2 {
		t.Errorf("repeat = %+v, want 50%% of 2", n)
	}
	if n := target(w, "cost"); !near(n.Value, 0.03/6) {
		t.Errorf("cost = %+v, want 0.005 per started interview", n)
	}
	if len(w.Daily) != 30 {
		t.Errorf("daily has %d days, want 30", len(w.Daily))
	}
	if len(w.Stages) != 2 {
		t.Errorf("stages = %+v, want stt_done and tts_first_audio", w.Stages)
	}
	if len(w.Errors) != 1 || w.Errors[0].Name != "stt" {
		t.Errorf("errors = %+v", w.Errors)
	}
	ends := map[string]int{}
	for _, e := range w.Ends {
		ends[e.Name] = e.Count
	}
	if ends["user"] != 4 || ends["time"] != 1 || ends["fault"] != 1 {
		t.Errorf("ends = %+v", ends)
	}
	if w.Spend.TotalUSD < 0.529 || w.Spend.TotalUSD > 0.531 {
		t.Errorf("spend total = %v, want 0.53", w.Spend.TotalUSD)
	}
	if len(w.Rounds) != 1 || w.Rounds[0].Started != 6 {
		t.Errorf("rounds = %+v", w.Rounds)
	}
}

func TestWatchEmpty(t *testing.T) {
	h, _ := watchEnv(t)
	code, w := get(t, h, "/api/admin/watch?days=7", "secret")
	if code != 200 {
		t.Fatalf("got %d", code)
	}
	for _, tg := range w.Targets {
		if tg.Status != "nodata" || tg.Value != nil {
			t.Errorf("%s = %+v, want no data", tg.Key, tg)
		}
	}
	if len(w.Daily) != 7 || w.Funnel[0].Count != 0 {
		t.Errorf("daily %d, funnel %+v", len(w.Daily), w.Funnel)
	}
}
