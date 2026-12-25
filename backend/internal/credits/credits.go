// Package credits keeps the balance of interview minutes as a ledger (PRD section 9). Rows are only added. The balance is their sum
// for the current month. Reserving takes the most an interview could cost; settling gives back what wasn't used.
package credits

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Config holds the amounts. They are starting guesses and live in settings, not in the code that uses them.
type Config struct {
	FreeMonthly int // credits granted each month on the free plan
	DailyMax    int // most credits spendable in any 24 hours
	PerMinute   int // credits for one interview minute
	MinStart    int // fewest minutes an interview can start with
}

func DefaultConfig() Config { return Config{FreeMonthly: 90, DailyMax: 60, PerMinute: 1, MinStart: 3} }

// ErrInsufficient says why an interview can't start, and when to try again.
type ErrInsufficient struct {
	Reason   string // "balance" or "daily"
	Have     int    // minutes that could be given
	RenewsOn time.Time
	Reopens  time.Time // when the daily maximum frees up
}

func (e *ErrInsufficient) Error() string { return "not enough credits (" + e.Reason + ")" }

type Ledger struct {
	DB  *pgxpool.Pool
	Cfg Config
	Now func() time.Time // for tests
}

func (l *Ledger) now() time.Time {
	if l.Now != nil {
		return l.Now().UTC()
	}
	return time.Now().UTC()
}

func daysIn(y int, m time.Month) int { return time.Date(y, m+1, 0, 0, 0, 0, 0, time.UTC).Day() }

// anchor is the renewal day in a month, or the last day of a shorter month.
func anchor(y int, m time.Month, day int) time.Time {
	return time.Date(y, m, min(day, daysIn(y, m)), 0, 0, 0, 0, time.UTC)
}

// PeriodStart is the start of the credit month that contains now, for someone who joined on joined. It starts on the day they joined and
// renews on that day each month (the last day of a shorter month), so everyone doesn't renew at once.
func PeriodStart(joined, now time.Time) time.Time {
	joined, now = joined.UTC(), now.UTC()
	start := anchor(now.Year(), now.Month(), joined.Day())
	if start.After(now) {
		prev := time.Date(now.Year(), now.Month()-1, 1, 0, 0, 0, 0, time.UTC)
		start = anchor(prev.Year(), prev.Month(), joined.Day())
	}
	return start
}

// NextPeriod is when the month that began at start renews.
func NextPeriod(joined, start time.Time) time.Time {
	next := time.Date(start.Year(), start.Month()+1, 1, 0, 0, 0, 0, time.UTC)
	return anchor(next.Year(), next.Month(), joined.UTC().Day())
}

type Balance struct {
	Plan      string    `json:"plan"`
	Credits   int       `json:"credits"` // left this month
	Monthly   int       `json:"monthly"` // granted each month
	RenewsOn  time.Time `json:"renewsOn"`
	DailyLeft int       `json:"dailyLeft"` // of the daily maximum
	DailyMax  int       `json:"dailyMax"`
	PerMinute int       `json:"perMinute"`
	// Minutes is the longest interview that could start now.
	Minutes int       `json:"minutes"`
	Reopens time.Time `json:"reopens"` // when the daily maximum next frees up credits, if it is the limit
}

// ensure creates the account and this month's grant if they are missing. It is safe to call every time.
func (l *Ledger) ensure(ctx context.Context, tx pgx.Tx, userID string) (joined, period time.Time, err error) {
	if err = tx.QueryRow(ctx, `select created_at from users where id = $1`, userID).Scan(&joined); err != nil {
		return
	}
	if _, err = tx.Exec(ctx, `insert into credit_accounts (user_id) values ($1) on conflict do nothing`, userID); err != nil {
		return
	}
	period = PeriodStart(joined, l.now())
	_, err = tx.Exec(ctx, `insert into credit_entries (user_id, period_start, kind, credits, feature, reference, created_at)
		values ($1, $2, 'grant', $3, 'all', $4, $5) on conflict (reference, kind) do nothing`,
		userID, period, l.Cfg.FreeMonthly, fmt.Sprintf("grant:%s:%s", userID, period.Format("2006-01-02")), l.now())
	return
}

func lock(ctx context.Context, tx pgx.Tx, userID string) error {
	_, err := tx.Exec(ctx, `select pg_advisory_xact_lock(hashtextextended($1, 0))`, "credits:"+userID)
	return err
}

func (l *Ledger) balance(ctx context.Context, tx pgx.Tx, userID string, joined, period time.Time) (Balance, error) {
	b := Balance{Plan: "free", Monthly: l.Cfg.FreeMonthly, DailyMax: l.Cfg.DailyMax, PerMinute: l.Cfg.PerMinute, RenewsOn: NextPeriod(joined, period)}
	if err := tx.QueryRow(ctx, `select coalesce(sum(credits), 0) from credit_entries where user_id = $1 and period_start = $2`, userID, period).Scan(&b.Credits); err != nil {
		return b, err
	}
	// Spent in the last 24 hours: reserve, settle and return net to what was really used (our own faults are returned in full).
	var spent int
	var oldest *time.Time
	if err := tx.QueryRow(ctx, `select coalesce(-sum(credits), 0), min(created_at) filter (where kind = 'reserve') from credit_entries
		where user_id = $1 and kind in ('reserve', 'settle', 'return') and created_at > $2`, userID, l.now().Add(-24*time.Hour)).Scan(&spent, &oldest); err != nil {
		return b, err
	}
	b.DailyLeft = max(0, l.Cfg.DailyMax-spent)
	if oldest != nil {
		b.Reopens = oldest.Add(24 * time.Hour)
	}
	b.Minutes = min(b.Credits, b.DailyLeft) / max(1, l.Cfg.PerMinute)
	return b, nil
}

// Balance reads the current balance, creating the account and grant if needed.
func (l *Ledger) Balance(ctx context.Context, userID string) (Balance, error) {
	tx, err := l.DB.Begin(ctx)
	if err != nil {
		return Balance{}, err
	}
	defer tx.Rollback(ctx)
	if err := lock(ctx, tx, userID); err != nil {
		return Balance{}, err
	}
	joined, period, err := l.ensure(ctx, tx, userID)
	if err != nil {
		return Balance{}, err
	}
	b, err := l.balance(ctx, tx, userID, joined, period)
	if err != nil {
		return b, err
	}
	return b, tx.Commit(ctx)
}

// Reserve holds credits for an interview, in one transaction under a lock, so two tabs can't spend the same credits. It holds the least of
// what was asked for, the credits left and what the daily maximum allows. Asking again with the same ref changes nothing and returns
// the same answer. It fails with *ErrInsufficient when fewer than MinStart minutes are available.
func (l *Ledger) Reserve(ctx context.Context, userID, ref string, wantMinutes int) (int, error) {
	tx, err := l.DB.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	if err := lock(ctx, tx, userID); err != nil {
		return 0, err
	}
	joined, period, err := l.ensure(ctx, tx, userID)
	if err != nil {
		return 0, err
	}
	var held int
	err = tx.QueryRow(ctx, `select -credits from credit_entries where reference = $1 and kind = 'reserve' and user_id = $2`, ref, userID).Scan(&held)
	if err == nil {
		return held / max(1, l.Cfg.PerMinute), tx.Commit(ctx)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return 0, err
	}
	b, err := l.balance(ctx, tx, userID, joined, period)
	if err != nil {
		return 0, err
	}
	granted := min(wantMinutes, b.Minutes)
	if granted < l.Cfg.MinStart {
		reason := "balance"
		if b.DailyLeft < b.Credits {
			reason = "daily"
		}
		return 0, &ErrInsufficient{Reason: reason, Have: b.Minutes, RenewsOn: b.RenewsOn, Reopens: b.Reopens}
	}
	if _, err := tx.Exec(ctx, `insert into credit_entries (user_id, period_start, kind, credits, reference, created_at) values ($1, $2, 'reserve', $3, $4, $5)`,
		userID, period, -granted*l.Cfg.PerMinute, ref, l.now()); err != nil {
		return 0, err
	}
	return granted, tx.Commit(ctx)
}

// Settle gives back what an interview didn't use: the held credits minus the minutes used, rounded up to a whole minute. Settling twice
// changes nothing. usedSeconds of zero returns everything (an interview that ended because of a fault on our side).
func (l *Ledger) Settle(ctx context.Context, userID, ref string, usedSeconds int) error {
	tx, err := l.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := lock(ctx, tx, userID); err != nil {
		return err
	}
	var held int
	var period time.Time
	err = tx.QueryRow(ctx, `select -credits, period_start from credit_entries where reference = $1 and kind = 'reserve' and user_id = $2`, ref, userID).Scan(&held, &period)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // nothing was held for this interview
	}
	if err != nil {
		return err
	}
	used := int(math.Ceil(float64(usedSeconds)/60)) * l.Cfg.PerMinute
	back := max(0, held-used)
	if _, err := tx.Exec(ctx, `insert into credit_entries (user_id, period_start, kind, credits, reference, created_at) values ($1, $2, 'settle', $3, $4, $5)
		on conflict (reference, kind) do nothing`, userID, period, back, ref, l.now()); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Budget is the platform wide money limit for a day (PRD section 9.2). The worst case is held when an interview starts and the real
// cost replaces it when it ends.
type Budget struct {
	DB  *pgxpool.Pool
	Cap float64 // USD a day. Zero or less turns the limit off.
	Now func() time.Time
}

func (b *Budget) day() time.Time {
	n := time.Now()
	if b.Now != nil {
		n = b.Now()
	}
	n = n.UTC()
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
}

// ErrFull says today's budget can't cover another interview.
type ErrFull struct{ Reopens time.Time }

func (e *ErrFull) Error() string { return "the daily budget is used up" }

// Reserve holds usd for an interview. It returns the day it was held against.
func (b *Budget) Reserve(ctx context.Context, usd float64) (time.Time, error) {
	day := b.day()
	if b.Cap <= 0 {
		return day, nil
	}
	tag, err := b.DB.Exec(ctx, `insert into interview_budget_days (day, reserved_usd) values ($1, $2)
		on conflict (day) do update set reserved_usd = interview_budget_days.reserved_usd + $2
		where interview_budget_days.reserved_usd + interview_budget_days.spent_usd + $2 <= $3`, day, usd, b.Cap)
	if err != nil {
		return day, err
	}
	if tag.RowsAffected() == 0 || usd > b.Cap {
		return day, &ErrFull{Reopens: day.Add(24 * time.Hour)}
	}
	return day, nil
}

// Settle replaces a hold with what was really spent.
func (b *Budget) Settle(ctx context.Context, day time.Time, held, spent float64) error {
	if b.Cap <= 0 || day.IsZero() {
		return nil
	}
	_, err := b.DB.Exec(ctx, `update interview_budget_days set reserved_usd = greatest(0, reserved_usd - $2), spent_usd = spent_usd + $3 where day = $1`, day, held, spent)
	return err
}

// WorstCaseUSD is the most an interview of this many minutes can cost: the hidden token caps at the price ceiling.
func WorstCaseUSD(minutes int, priceIn, priceOut float64) float64 {
	return float64(minutes) * (float64(TokensInPerMinute)*priceIn + float64(TokensOutPerMinute)*priceOut) / 1e6
}

// The hidden token cap for each minute of an interview (PRD section 9.2): plan and report included.
const (
	TokensInPerMinute  = 23000
	TokensOutPerMinute = 700
)
