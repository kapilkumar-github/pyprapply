package credits

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"pypr/backend/internal/db"
)

func d(y int, m time.Month, day int) time.Time { return time.Date(y, m, day, 10, 0, 0, 0, time.UTC) }

func TestPeriodStartFollowsTheJoiningDay(t *testing.T) {
	cases := []struct {
		joined, now time.Time
		start       string
		renews      string
	}{
		{d(2026, 1, 15), d(2026, 12, 24), "2026-12-15", "2027-01-15"},
		{d(2026, 1, 15), d(2026, 12, 10), "2026-11-15", "2026-12-15"},
		{d(2026, 1, 31), d(2026, 2, 28), "2026-02-28", "2026-03-31"}, // the 31st clamps to the last day of a short month
		{d(2026, 1, 31), d(2026, 3, 5), "2026-02-28", "2026-03-31"},
		{d(2026, 1, 31), d(2026, 4, 30), "2026-04-30", "2026-05-31"},
		{d(2024, 1, 31), d(2024, 2, 29), "2024-02-29", "2024-03-31"}, // leap year
		{d(2026, 1, 1), d(2026, 1, 1), "2026-01-01", "2026-02-01"},
		{d(2026, 5, 20), d(2027, 1, 2), "2026-12-20", "2027-01-20"}, // across a year
	}
	for _, c := range cases {
		got := PeriodStart(c.joined, c.now)
		if got.Format("2006-01-02") != c.start {
			t.Errorf("joined %s, now %s: start %s, want %s", c.joined.Format("01-02"), c.now.Format("2006-01-02"), got.Format("2006-01-02"), c.start)
		}
		if n := NextPeriod(c.joined, got).Format("2006-01-02"); n != c.renews {
			t.Errorf("joined %s, start %s: renews %s, want %s", c.joined.Format("01-02"), got.Format("2006-01-02"), n, c.renews)
		}
	}
}

func TestWorstCase(t *testing.T) {
	got := WorstCaseUSD(30, 0.10, 0.60)
	if got < 0.08 || got > 0.085 {
		t.Errorf("30 minutes at the price ceiling should be about $0.082, got %f", got)
	}
}

// Database tests: TEST_DATABASE_URL=postgres://… go test ./internal/credits
type env struct {
	t    *testing.T
	pool *pgxpool.Pool
	now  time.Time
	l    *Ledger
}

func newEnv(t *testing.T) *env {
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
	e := &env{t: t, pool: pool, now: d(2026, 12, 24)}
	e.l = &Ledger{DB: pool, Cfg: DefaultConfig(), Now: func() time.Time { return e.now }}
	return e
}

func (e *env) user(joined time.Time) string {
	var id string
	if err := e.pool.QueryRow(context.Background(), `insert into users (name, email, password_hash, created_at) values ('C', $1, 'x', $2) returning id`,
		fmt.Sprintf("c-%d@example.com", time.Now().UnixNano()), joined).Scan(&id); err != nil {
		e.t.Fatal(err)
	}
	return id
}

func TestNewAccountGetsTheMonthlyGrant(t *testing.T) {
	e := newEnv(t)
	u := e.user(d(2026, 12, 1))
	b, err := e.l.Balance(context.Background(), u)
	if err != nil || b.Credits != 90 || b.DailyLeft != 60 || b.Minutes != 60 || b.RenewsOn.Format("2006-01-02") != "2027-01-01" {
		t.Fatalf("%+v %v", b, err)
	}
	b2, _ := e.l.Balance(context.Background(), u) // asking again must not grant again
	if b2.Credits != 90 {
		t.Errorf("granted twice: %d", b2.Credits)
	}
}

func TestReserveSettleAndRounding(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	u := e.user(d(2026, 12, 1))
	got, err := e.l.Reserve(ctx, u, u+"s1", 30)
	if err != nil || got != 30 {
		t.Fatalf("%d %v", got, err)
	}
	if again, _ := e.l.Reserve(ctx, u, u+"s1", 30); again != 30 { // a retry
		t.Errorf("retry gave %d", again)
	}
	if b, _ := e.l.Balance(ctx, u); b.Credits != 60 {
		t.Errorf("held credits: %d left", b.Credits)
	}
	// 12 minutes and 1 second counts as 13.
	if err := e.l.Settle(ctx, u, u+"s1", 12*60+1); err != nil {
		t.Fatal(err)
	}
	e.l.Settle(ctx, u, u+"s1", 5) // a second settle changes nothing
	b, _ := e.l.Balance(ctx, u)
	if b.Credits != 90-13 || b.DailyLeft != 60-13 {
		t.Fatalf("after settling: %+v", b)
	}
	// An interview that never ran is returned in full.
	e.l.Reserve(ctx, u, u+"s2", 15)
	e.l.Settle(ctx, u, u+"s2", 0)
	if b, _ = e.l.Balance(ctx, u); b.Credits != 77 || b.DailyLeft != 47 {
		t.Fatalf("a fault must return everything and not count toward the daily maximum: %+v", b)
	}
	if err := e.l.Settle(ctx, u, u+"never-held", 600); err != nil {
		t.Errorf("settling something never held must be harmless: %v", err)
	}
}

func TestDailyMaximumAndLastMinutes(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	u := e.user(d(2026, 12, 1))
	if got, _ := e.l.Reserve(ctx, u, u+"a", 45); got != 45 {
		t.Fatalf("%d", got)
	}
	e.l.Settle(ctx, u, u+"a", 45*60)
	// 15 credits left today (60 - 45), though 45 remain this month: a 30 minute interview gets 15 minutes.
	got, err := e.l.Reserve(ctx, u, u+"b", 30)
	if err != nil || got != 15 {
		t.Fatalf("limit is the smallest of the length, the credits and the daily maximum: %d %v", got, err)
	}
	e.l.Settle(ctx, u, u+"b", 15*60)
	_, err = e.l.Reserve(ctx, u, u+"c", 15)
	var short *ErrInsufficient
	if !errors.As(err, &short) || short.Reason != "daily" || short.Reopens.IsZero() {
		t.Fatalf("want a daily limit error with a reopening time: %v", err)
	}
	// A day later the daily maximum is free again.
	e.now = e.now.Add(25 * time.Hour)
	if got, err = e.l.Reserve(ctx, u, u+"d", 15); err != nil || got != 15 {
		t.Fatalf("%d %v", got, err)
	}
}

func TestUnderThreeMinutesCannotStartAndCreditsDoNotRollOver(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	u := e.user(d(2026, 11, 24)) // renews on the 24th
	e.l.Cfg.DailyMax = 1000
	e.l.Reserve(ctx, u, u+"x", 88) // leaves 2
	e.l.Settle(ctx, u, u+"x", 88*60)
	_, err := e.l.Reserve(ctx, u, u+"y", 15)
	var short *ErrInsufficient
	if !errors.As(err, &short) || short.Reason != "balance" || short.Have != 2 {
		t.Fatalf("with 2 credits no interview can start: %v", err)
	}
	e.now = d(2027, 1, 24) // a new month: a fresh 90, not 92
	if b, _ := e.l.Balance(ctx, u); b.Credits != 90 {
		t.Fatalf("unused credits must not roll over: %+v", b)
	}
}

func TestTwoTabsCannotSpendTheSameCredits(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	u := e.user(d(2026, 12, 1))
	e.l.Cfg.DailyMax = 1000
	var wg sync.WaitGroup
	var mu sync.Mutex
	total := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			got, err := e.l.Reserve(ctx, u, fmt.Sprintf("race-%d-%s", i, u), 30)
			if err == nil {
				mu.Lock()
				total += got
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if total > 90 {
		t.Fatalf("eight tabs reserved %d minutes from 90 credits", total)
	}
	if b, _ := e.l.Balance(ctx, u); b.Credits != 90-total || b.Credits < 0 {
		t.Fatalf("balance %d after reserving %d", b.Credits, total)
	}
}

func TestUsersDoNotShareACredits(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	a, b := e.user(d(2026, 12, 1)), e.user(d(2026, 12, 1))
	e.l.Reserve(ctx, a, a+"shared-ref", 30)
	if bb, _ := e.l.Balance(ctx, b); bb.Credits != 90 {
		t.Fatalf("B's balance moved when A reserved: %+v", bb)
	}
	// B using A's reference reads as nothing held: it can neither settle nor see A's reservation.
	if err := e.l.Settle(ctx, b, a+"shared-ref", 0); err != nil {
		t.Fatal(err)
	}
	if ab, _ := e.l.Balance(ctx, a); ab.Credits != 60 {
		t.Fatalf("B settled A's reservation: %+v", ab)
	}
}

func TestBudgetCapsTheDay(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	b := &Budget{DB: e.pool, Cap: 0.20, Now: func() time.Time { return time.Date(2031, 3, 3, 8, 0, 0, 0, time.UTC) }}
	e.pool.Exec(ctx, `delete from interview_budget_days where day = '2031-03-03'`)
	day, err := b.Reserve(ctx, 0.08)
	if err != nil {
		t.Fatal(err)
	}
	b.Reserve(ctx, 0.08)
	var full *ErrFull
	if _, err = b.Reserve(ctx, 0.08); !errors.As(err, &full) || full.Reopens.Day() != 4 {
		t.Fatalf("a third hold of 0.08 must not fit under 0.20: %v", err)
	}
	// Settling at the real, smaller cost frees room.
	if err := b.Settle(ctx, day, 0.08, 0.01); err != nil {
		t.Fatal(err)
	}
	if _, err = b.Reserve(ctx, 0.08); err != nil {
		t.Fatalf("room should have been freed: %v", err)
	}
	if _, err = (&Budget{DB: e.pool}).Reserve(ctx, 5); err != nil {
		t.Errorf("a zero cap turns the limit off: %v", err)
	}
}
