package demo

import (
	"context"
	"time"
)

// KeepAfterCall is how long a guest and its transcript, notes and events stay after the call ends. Unused guests go after CookieLife.
const KeepAfterCall = time.Hour

// Cleanup deletes what a demo leaves behind. A guest goes within an hour of its call ending, or after a day if it never made one. Deleting the
// guest deletes its interviews, turns, notes, events, tickets and usage rows with it (they all cascade). The daily totals in demo_days, which hold
// the demo's seconds and cost, were written when the call ended, and are kept. Old visitors and limit rows go too. It returns the guests deleted.
func (h *Handler) Cleanup(ctx context.Context) (int, error) {
	tag, err := h.db.Exec(ctx, `delete from users u where u.is_guest
		and not exists (select 1 from interview_sessions s where s.user_id = u.id and s.status = 'live')
		and (u.created_at < now() - $1::interval
		     or exists (select 1 from interview_sessions s where s.user_id = u.id and s.status = 'ended' and s.ended_at < now() - $2::interval))`,
		CookieLife.String(), KeepAfterCall.String())
	if err != nil {
		return 0, err
	}
	if _, err := h.db.Exec(ctx, `delete from demo_visitors where created_at < now() - $1::interval and user_id is null`, CookieLife.String()); err != nil {
		return int(tag.RowsAffected()), err
	}
	// The limits look back 24 hours; a day more is kept so a clock edge can't matter.
	_, err = h.db.Exec(ctx, `delete from demo_events where created_at < now() - interval '48 hours'`)
	return int(tag.RowsAffected()), err
}

// RunCleanup runs Cleanup every five minutes until ctx ends.
func (h *Handler) RunCleanup(ctx context.Context) {
	t := time.NewTicker(5 * time.Minute)
	defer t.Stop()
	for {
		if n, err := h.Cleanup(ctx); err != nil {
			h.log.Error("demo cleanup", "err", err)
		} else if n > 0 {
			h.log.Info("demo cleanup", "guests_deleted", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
