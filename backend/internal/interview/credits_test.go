package interview

import (
	"context"
	"encoding/json"
	"testing"

	"pypr/backend/internal/credits"
)

func withCredits(c credits.Config, cap float64) func(*Store) {
	return func(s *Store) {
		s.Ledger = &credits.Ledger{DB: s.DB, Cfg: c}
		s.Budget = &credits.Budget{DB: s.DB, Cap: cap}
	}
}

func resetBudget(e *env) {
	e.pool.Exec(context.Background(), `delete from interview_budget_days where day = (now() at time zone 'utc')::date`)
}

var priced = Config{Enabled: true, VoiceURL: "wss://voice.test", PriceIn: 0.10, PriceOut: 0.60}

type creditsBody struct {
	Balance credits.Balance `json:"balance"`
	Enabled bool            `json:"enabled"`
}

func balance(c *client) credits.Balance {
	var b creditsBody
	c.do("GET", "/api/credits", nil, &b, 200)
	return b.Balance
}

func TestTicketHoldsCreditsAndEndingSettlesThem(t *testing.T) {
	e := newEnvWith(t, priced, withCredits(credits.DefaultConfig(), 0))
	a := e.user()
	s := a.start(a.resume("A"), 30)
	var tk struct{ LimitSeconds int }
	a.do("POST", "/api/interviews/"+s.ID+"/ticket", nil, &tk, 200)
	if tk.LimitSeconds != 1800 {
		t.Fatalf("limit %d", tk.LimitSeconds)
	}
	if b := balance(a); b.Credits != 60 {
		t.Fatalf("30 credits must be held: %+v", b)
	}
	a.do("POST", "/api/interviews/"+s.ID+"/ticket", nil, &tk, 200) // a reconnect holds nothing more
	if b := balance(a); b.Credits != 60 {
		t.Fatalf("a second ticket held credits again: %+v", b)
	}
	ctx := context.Background()
	e.store.LoadCall(ctx, a.id, s.ID)
	if err := e.store.EndCall(ctx, a.id, s.ID, 10*60+5, "user"); err != nil {
		t.Fatal(err)
	}
	e.store.EndCall(ctx, a.id, s.ID, 10*60+5, "user") // twice
	if b := balance(a); b.Credits != 90-11 || b.DailyLeft != 60-11 {
		t.Fatalf("11 minutes were used: %+v", b)
	}
}

func TestShortOnCreditsStartsWithWhatIsLeftOrNotAtAll(t *testing.T) {
	e := newEnvWith(t, priced, withCredits(credits.Config{FreeMonthly: 20, DailyMax: 60, PerMinute: 1, MinStart: 3}, 0))
	a := e.user()
	s := a.start(a.resume("A"), 30)
	var tk struct{ LimitSeconds int }
	a.do("POST", "/api/interviews/"+s.ID+"/ticket", nil, &tk, 200)
	if tk.LimitSeconds != 20*60 {
		t.Fatalf("a 30 minute interview with 20 credits runs 20 minutes: %d", tk.LimitSeconds)
	}
	// With 2 credits left it can't start: 402 with a reason and a renewal date.
	b := e.user()
	e.pool.Exec(context.Background(), `insert into credit_accounts (user_id) values ($1) on conflict do nothing`, b.id)
	e.store.Ledger.Balance(context.Background(), b.id)
	if _, err := e.pool.Exec(context.Background(), `insert into credit_entries (user_id, period_start, kind, credits, reference) select $1::uuid, period_start, 'reserve', -18, 'spent-'||$1::text from credit_entries where user_id = $1::uuid and kind = 'grant'`, b.id); err != nil {
		t.Fatal(err)
	}
	s2 := b.start(b.resume("B"), 15)
	var body struct {
		Error   struct{ Code string }
		Credits struct {
			Reason   string
			Minutes  int
			RenewsOn string
		}
	}
	b.do("POST", "/api/interviews/"+s2.ID+"/ticket", nil, &body, 402)
	if body.Error.Code != "insufficient_credits" || body.Credits.Reason != "balance" || body.Credits.RenewsOn == "" {
		t.Fatalf("%+v", body)
	}
	got, _ := e.store.Get(context.Background(), b.id, s2.ID)
	if got.LimitSeconds != 0 || got.Status == "live" {
		t.Errorf("a refused start must not fix a limit: %+v", got)
	}
}

func TestFullBudgetRefusesAndGivesCreditsBack(t *testing.T) {
	e := newEnvWith(t, priced, withCredits(credits.DefaultConfig(), 0.01)) // one cent a day: not even one interview
	resetBudget(e)
	a := e.user()
	s := a.start(a.resume("A"), 15)
	var body struct{ Error struct{ Code string } }
	a.do("POST", "/api/interviews/"+s.ID+"/ticket", nil, &body, 503)
	if body.Error.Code != "interviews_full" {
		t.Fatalf("%+v", body)
	}
	if b := balance(a); b.Credits != 90 {
		t.Fatalf("a refused interview must cost no credits: %+v", b)
	}
}

func TestBudgetIsSettledAtTheRealCost(t *testing.T) {
	e := newEnvWith(t, priced, withCredits(credits.DefaultConfig(), 0.50))
	resetBudget(e)
	a := e.user()
	s := a.start(a.resume("A"), 30)
	a.do("POST", "/api/interviews/"+s.ID+"/ticket", nil, nil, 200)
	ctx := context.Background()
	var reserved float64
	e.pool.QueryRow(ctx, `select reserved_usd from app.interview_budget_days where day = (now() at time zone 'utc')::date`).Scan(&reserved)
	if reserved < 0.08 || reserved > 0.09 {
		t.Fatalf("the worst case of 30 minutes is about 8 cents, held %f", reserved)
	}
	e.store.LoadCall(ctx, a.id, s.ID)
	e.store.AddUsage(ctx, a.id, s.ID, "reply", "m", 1000, 50, 0.002, 400)
	e.store.EndCall(ctx, a.id, s.ID, 300, "user")
	var held, spent float64
	e.pool.QueryRow(ctx, `select reserved_usd, spent_usd from app.interview_budget_days where day = (now() at time zone 'utc')::date`).Scan(&held, &spent)
	if held != 0 || spent < 0.002 || spent > 0.0021 {
		t.Fatalf("held %f spent %f", held, spent)
	}
	// Someone else's usage rows are not mine.
	b := e.user()
	bs := b.start(b.resume("B"), 15)
	if err := e.store.AddUsage(ctx, a.id, bs.ID, "reply", "m", 1, 1, 9, 1); err != nil {
		t.Fatal(err)
	}
	var n int
	e.pool.QueryRow(ctx, `select count(*) from app.ai_usage where session_id = $1`, bs.ID).Scan(&n)
	if n != 0 {
		t.Fatal("usage was written against another user's interview")
	}
}

func TestAbandonedInterviewIsEndedAndSettled(t *testing.T) {
	e := newEnvWith(t, priced, withCredits(credits.DefaultConfig(), 0))
	a := e.user()
	s := a.start(a.resume("A"), 15)
	a.do("POST", "/api/interviews/"+s.ID+"/ticket", nil, nil, 200)
	ctx := context.Background()
	e.store.LoadCall(ctx, a.id, s.ID)
	e.store.SaveUsed(ctx, a.id, s.ID, 200)
	if n, err := e.store.EndAbandoned(ctx); err != nil || containsID(e, s.ID) {
		t.Fatalf("a call seen a moment ago must not be ended: %d %v", n, err)
	}
	e.pool.Exec(ctx, `update interview_sessions set last_seen_at = now() - interval '4 minutes' where id = $1`, s.ID)
	if _, err := e.store.EndAbandoned(ctx); err != nil {
		t.Fatal(err)
	}
	got, _ := e.store.Get(ctx, a.id, s.ID)
	if got.Status != "ended" || got.EndReason != "abandoned" || got.UsedSeconds != 200 || got.ReportStatus != "pending" {
		t.Fatalf("%+v", got)
	}
	if b := balance(a); b.Credits != 90-4 { // 200 seconds rounds up to 4 minutes
		t.Fatalf("%+v", b)
	}
}

func containsID(e *env, id string) bool {
	var st string
	e.pool.QueryRow(context.Background(), `select status from interview_sessions where id = $1`, id).Scan(&st)
	return st == "ended"
}

func TestCreditsAreOwnPerUser(t *testing.T) {
	e := newEnvWith(t, priced, withCredits(credits.DefaultConfig(), 0))
	a, b := e.user(), e.user()
	s := a.start(a.resume("A"), 30)
	a.do("POST", "/api/interviews/"+s.ID+"/ticket", nil, nil, 200)
	if balance(a).Credits != 60 || balance(b).Credits != 90 {
		t.Fatal("one person's interview moved another's balance")
	}
	raw := json.RawMessage{}
	b.do("GET", "/api/credits", nil, &raw, 200)
}
