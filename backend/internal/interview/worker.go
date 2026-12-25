package interview

import (
	"context"
	"log/slog"
	"time"
)

// ReportWorker makes reports in the background. Reports live in the database (status 'pending'), so a restart loses none.
type ReportWorker struct {
	Store    *Store
	Assessor Assessor // nil makes reports with only the counted parts
	Log      *slog.Logger
	Every    time.Duration
	Timeout  time.Duration
}

// Run works until ctx ends.
func (w *ReportWorker) Run(ctx context.Context) {
	every, timeout := w.Every, w.Timeout
	if every == 0 {
		every = 5 * time.Second
	}
	if timeout == 0 {
		timeout = 120 * time.Second
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		if n, err := w.Store.EndAbandoned(ctx); err != nil {
			w.Log.Error("ending abandoned interviews", "err", err)
		} else if n > 0 {
			w.Log.Info("ended abandoned interviews", "count", n)
		}
		for w.Once(ctx, timeout) { // drain what is waiting
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Once makes one report if any is waiting. It reports whether it found one.
func (w *ReportWorker) Once(ctx context.Context, timeout time.Duration) bool {
	if ctx.Err() != nil {
		return false
	}
	job, ok, err := w.Store.ClaimReport(ctx)
	if err != nil {
		w.Log.Error("report claim", "err", err)
		return false
	}
	if !ok {
		return false
	}
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	defer cancel()
	sess, plan, err := w.Store.ForReport(cctx, job.UserID, job.ID)
	var turns []Turn
	if err == nil {
		turns, err = w.Store.Turns(cctx, job.UserID, job.ID)
	}
	var rep Report
	if err == nil {
		var arts []Artifact
		if arts, err = w.Store.Artifacts(cctx, job.UserID, job.ID); err == nil {
			q, _ := QuestionByRef(sess.Round, sess.ProblemRef)
			ex := Extra{Question: q, Artifacts: arts}
			if CodeKind(sess.ProblemRef) != "" {
				ex.IsCode = true
				if cp, lerr := w.Store.LoadCode(cctx, sess.ProblemRef); lerr == nil {
					q = cp.QuestionFor(sess.ProblemRef)
					ex.Question = q
					if cp.Kind == "machine" {
						ex.Stages = len(cp.MC.Stages)
					}
				}
				if ex.Runs, err = w.Store.Runs(cctx, job.UserID, job.ID); err == nil {
					ex.Hints, err = w.Store.Hints(cctx, job.UserID, job.ID)
				}
			}
			if err == nil {
				rep, err = BuildReport(cctx, sess, plan, turns, w.Assessor, ex)
			}
		}
	}
	if err != nil {
		w.Log.Warn("report failed", "interview", job.ID, "err", err)
		_ = w.Store.FailReport(cctx, job.UserID, job.ID)
		return true
	}
	if err := w.Store.SaveReport(cctx, job.UserID, job.ID, MarshalReport(rep)); err != nil {
		w.Log.Error("report save", "interview", job.ID, "err", err)
	}
	return true
}
