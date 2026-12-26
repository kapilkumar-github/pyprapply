package interview

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"pypr/backend/internal/auth"
	"pypr/backend/internal/credits"
	"pypr/backend/internal/httpx"
	"pypr/backend/internal/runner"
)

// Config switches the feature on and says who may use it.
type Config struct {
	Enabled bool
	// Rounds are the rounds users can start; others show as "Soon". Empty means hiring_manager only.
	Rounds []string
	// AllowEmails limits the feature to these accounts while it is being built. Empty means every verified user.
	AllowEmails []string
	// CodeRounds opens DSA and machine coding. They need the code runner service, so they stay shut without it.
	CodeRounds bool
	// PriceIn and PriceOut are the price ceiling, USD per million tokens, used to hold the worst case against the daily budget.
	PriceIn, PriceOut float64
	// VoiceURL is where the browser opens the live call (a wss:// address), given back with a ticket.
	VoiceURL string
}

func (c Config) roundOn(key string) bool {
	r, ok := Lookup(key)
	if !ok || !r.Implemented() {
		return false
	}
	if (key == "dsa" || key == "machine_coding") && !c.CodeRounds {
		return false
	}
	if len(c.Rounds) == 0 {
		return key == "hiring_manager"
	}
	return slices.Contains(c.Rounds, key)
}

func (c Config) allows(email string) bool {
	return c.Enabled && (len(c.AllowEmails) == 0 || slices.Contains(c.AllowEmails, strings.ToLower(email)))
}

type Handler struct {
	store   *Store
	cfg     Config
	planner Planner
	log     *slog.Logger
	create  *httpx.Limiter
	runs    *httpx.Limiter
	runner  runner.Runner
	jobs    sync.WaitGroup // background plans, waited for by tests
}

// WithRunner gives the handler the code runner. Without one, code rounds are shut and runs answer "offline".
func (h *Handler) WithRunner(r runner.Runner) *Handler {
	h.runner = r
	return h
}

func NewHandler(store *Store, log *slog.Logger, cfg Config, planner Planner) *Handler {
	if planner == nil {
		planner = Fallback{}
	}
	return &Handler{store: store, cfg: cfg, planner: planner, log: log, create: httpx.NewLimiter(20, time.Hour), runs: httpx.NewLimiter(60, 10*time.Minute)}
}

// Register adds the routes. Everything answers 404 when the feature is off or the account isn't allowed, so the API doesn't reveal it.
func (h *Handler) Register(mux *http.ServeMux, requireUser, requireVerified func(http.Handler) http.Handler) {
	read := func(p string, f http.HandlerFunc) { mux.Handle(p, requireUser(h.gate(f))) }
	write := func(p string, f http.HandlerFunc) { mux.Handle(p, requireVerified(h.gate(f))) }
	read("GET /api/interviews/options", h.options)
	read("GET /api/credits", h.creditsView)
	read("GET /api/interviews", h.list)
	write("POST /api/interviews", h.createSession)
	read("GET /api/interviews/{id}", h.get)
	write("DELETE /api/interviews/{id}", h.delete)
	write("POST /api/interviews/{id}/ticket", h.ticket)
	read("GET /api/interviews/{id}/code", h.codeView)
	write("POST /api/interviews/{id}/runs", h.codeRun)
	write("POST /api/interviews/{id}/report", h.retryReport)
	read("GET /api/interviews/{id}/events", h.events)
}

func (h *Handler) gate(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !h.cfg.allows(auth.UserFrom(r.Context()).Email) {
			httpx.WriteError(w, http.StatusNotFound, "not_found", "Not found.")
			return
		}
		next(w, r)
	}
}

func notFound(w http.ResponseWriter) {
	httpx.WriteError(w, http.StatusNotFound, "not_found", "Interview not found.")
}

func (h *Handler) fail(w http.ResponseWriter, err error) {
	if errors.Is(err, ErrNotFound) {
		notFound(w)
		return
	}
	h.log.Error("interview", "err", err)
	httpx.WriteError(w, http.StatusInternalServerError, "internal", "Something went wrong.")
}

type roundView struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Interviewer string `json:"interviewer"`
	Summary     string `json:"summary"`
	Opens       string `json:"opens"`
	Lengths     []int  `json:"lengths"`
	Recommended int    `json:"recommended"`
	Available   bool   `json:"available"`
	Parts       []Part `json:"parts,omitempty"` // for the recommended length: what the interview covers
}

func (h *Handler) options(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFrom(r.Context())
	out := struct {
		Rounds        []roundView `json:"rounds"`
		Levels        []string    `json:"levels"`
		DetectedLevel string      `json:"detectedLevel,omitempty"`
		Years         float64     `json:"years,omitempty"`
		Title         string      `json:"title,omitempty"`
	}{Levels: Levels, Rounds: []roundView{}}
	for _, rd := range All() {
		out.Rounds = append(out.Rounds, roundView{Key: rd.Key, Name: rd.Name, Interviewer: rd.Interviewer, Summary: rd.Summary, Opens: rd.Opens,
			Lengths: rd.Lengths, Recommended: rd.Recommended, Available: h.cfg.roundOn(rd.Key), Parts: rd.Parts[rd.Recommended]})
	}
	if id := r.URL.Query().Get("resumeId"); id != "" {
		data, err := h.store.ResumeData(r.Context(), user.ID, id)
		if err != nil {
			h.fail(w, err)
			return
		}
		out.DetectedLevel, out.Years, out.Title = Detect(data, time.Now())
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	list, err := h.store.List(r.Context(), auth.UserFrom(r.Context()).ID)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, list)
}

type createInput struct {
	ResumeID       string `json:"resumeId"`
	Round          string `json:"round"`
	Minutes        int    `json:"minutes"`
	Level          string `json:"level"`
	JobDescription string `json:"jobDescription"`
	Company        string `json:"company"`
}

func (h *Handler) createSession(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFrom(r.Context())
	var in createInput
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	in.JobDescription, in.Company = strings.TrimSpace(in.JobDescription), strings.TrimSpace(in.Company)
	errs := map[string]string{}
	round, ok := Lookup(in.Round)
	switch {
	case !ok:
		errs["round"] = "Choose a round."
	case !h.cfg.roundOn(in.Round):
		errs["round"] = "This round isn't open yet."
	case !round.AllowsLength(in.Minutes):
		errs["minutes"] = "Choose one of the lengths this round offers."
	}
	if in.ResumeID == "" {
		errs["resumeId"] = "Choose a resume."
	}
	if in.Level != "" && !slices.Contains(Levels, in.Level) {
		errs["level"] = "Choose a level."
	}
	if len(in.JobDescription) > 20000 {
		errs["jobDescription"] = "Keep the job description under 20,000 characters."
	}
	if len(in.Company) > 100 {
		errs["company"] = "Keep the company name under 100 characters."
	}
	if len(errs) > 0 {
		httpx.WriteValidation(w, errs)
		return
	}
	if !h.create.Allow(user.ID) {
		httpx.WriteError(w, http.StatusTooManyRequests, "rate_limited", "You are starting interviews too quickly. Try again later.")
		return
	}
	data, err := h.store.ResumeData(r.Context(), user.ID, in.ResumeID)
	if err != nil {
		h.fail(w, err)
		return
	}
	level, source := in.Level, "chosen"
	if level == "" {
		level, _, _ = Detect(data, time.Now())
		source = "detected"
	}
	resumeCtx := ResumeContext(data)
	ref := ""
	if in.Round == "dsa" || in.Round == "machine_coding" {
		var perr error
		if ref, perr = h.store.PickCodeProblem(r.Context(), user.ID, in.Round, level, in.Minutes, fmt.Sprintf("%s:%d", user.ID, time.Now().UnixNano())); perr != nil {
			h.fail(w, perr)
			return
		}
		if ref == "" {
			httpx.WriteValidation(w, map[string]string{"round": "This round has no problems ready yet."})
			return
		}
	} else if _, ok := PickQuestion(in.Round, nil, ""); ok {
		seen, err := h.store.SeenQuestions(r.Context(), user.ID, in.Round)
		if err != nil {
			h.fail(w, err)
			return
		}
		q, _ := PickQuestion(in.Round, seen, fmt.Sprintf("%s:%d", user.ID, time.Now().UnixNano()))
		ref = q.Ref
	}
	sess, err := h.store.Create(r.Context(), NewSession{ProblemRef: ref, UserID: user.ID, ResumeID: in.ResumeID, Round: in.Round, Level: level, LevelSource: source,
		Company: in.Company, JobDescription: in.JobDescription, ResumeContext: resumeCtx, Minutes: in.Minutes})
	if err != nil {
		h.fail(w, err)
		return
	}
	h.jobs.Add(1)
	go h.plan(user.ID, sess.ID, PlanInput{Round: round, Minutes: in.Minutes, Level: level, Company: in.Company, JobDescription: in.JobDescription, ResumeContext: resumeCtx})
	httpx.WriteJSON(w, http.StatusCreated, sess)
}

// plan runs after the response. A failed or slow model gives the built-in plan, so the interview can always start.
func (h *Handler) plan(userID, id string, in PlanInput) {
	defer h.jobs.Done()
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	p, err := h.planner.Plan(ctx, in)
	if err != nil {
		h.log.Warn("interview plan fell back", "interview", id, "err", err)
		if p, err = BuiltinPlan(in.Round, in.Minutes); err != nil {
			h.log.Error("interview plan", "interview", id, "err", err)
			return
		}
	}
	if err := h.store.SetPlan(ctx, userID, id, p, p.Source); err != nil {
		h.log.Error("interview plan save", "interview", id, "err", err)
	}
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	uid, id := auth.UserFrom(r.Context()).ID, r.PathValue("id")
	sess, err := h.store.Get(r.Context(), uid, id)
	if err != nil {
		h.fail(w, err)
		return
	}
	turns, err := h.store.Turns(r.Context(), uid, id)
	if err != nil {
		h.fail(w, err)
		return
	}
	arts, err := h.store.Artifacts(r.Context(), uid, id)
	if err != nil {
		h.fail(w, err)
		return
	}
	round, _ := Lookup(sess.Round)
	var report json.RawMessage
	if sess.ReportStatus == "ready" {
		if report, err = h.store.Report(r.Context(), uid, id); err != nil {
			h.fail(w, err)
			return
		}
	}
	var question *PublicQuestion
	if CodeKind(sess.ProblemRef) != "" {
		if cp, err := h.store.LoadCode(r.Context(), sess.ProblemRef); err == nil {
			p := cp.QuestionFor(sess.ProblemRef).Public()
			question = &p
		}
	} else if q, ok := QuestionByRef(sess.Round, sess.ProblemRef); ok && sess.ProblemRef != "" {
		p := q.Public()
		question = &p
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"session": sess, "turns": turns, "artifacts": arts, "report": report, "question": question,
		"round": roundView{Key: round.Key, Name: round.Name, Interviewer: round.Interviewer, Summary: round.Summary, Opens: round.Opens,
			Lengths: round.Lengths, Recommended: round.Recommended, Available: true, Parts: round.Parts[sess.ChosenMinutes]}})
}

func (h *Handler) delete(w http.ResponseWriter, r *http.Request) {
	if err := h.store.Delete(r.Context(), auth.UserFrom(r.Context()).ID, r.PathValue("id")); err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) events(w http.ResponseWriter, r *http.Request) {
	uid, id := auth.UserFrom(r.Context()).ID, r.PathValue("id")
	if _, err := h.store.Get(r.Context(), uid, id); err != nil { // someone else's interview is a 404, not an empty list
		h.fail(w, err)
		return
	}
	ev, err := h.store.Events(r.Context(), uid, id)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, ev)
}

// ticket is called by the Start button. It makes a one-time ticket for the live call. The clock doesn't start here: it starts when
// the voice service accepts the ticket.
func (h *Handler) ticket(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFrom(r.Context())
	if h.cfg.VoiceURL == "" {
		httpx.WriteError(w, http.StatusServiceUnavailable, "voice_unavailable", "Voice interviews aren't available right now.")
		return
	}
	sess, err := h.store.Get(r.Context(), user.ID, r.PathValue("id"))
	if err != nil {
		h.fail(w, err)
		return
	}
	switch sess.Status {
	case "draft":
		httpx.WriteError(w, http.StatusConflict, "preparing", "Your interview is still being prepared.")
		return
	case "ended", "failed":
		httpx.WriteError(w, http.StatusConflict, "ended", "This interview has ended.")
		return
	}
	if sess.LimitSeconds == 0 && h.store.Ledger != nil {
		if !h.holdCredits(w, r, user.ID, sess) {
			return
		}
	}
	ticket, sess, err := h.store.MintTicket(r.Context(), user.ID, sess.ID)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ticket": ticket, "url": h.cfg.VoiceURL, "expiresIn": int(TicketTTL.Seconds()), "limitSeconds": sess.LimitSeconds})
}

// holdCredits reserves the credits and the day's budget for an interview that is about to start, and fixes its time limit. It answers the
// request itself and returns false when the interview can't start.
func (h *Handler) holdCredits(w http.ResponseWriter, r *http.Request, userID string, sess Session) bool {
	ctx := r.Context()
	granted, err := h.store.Ledger.Reserve(ctx, userID, sess.ID, sess.ChosenMinutes)
	var short *credits.ErrInsufficient
	if errors.As(err, &short) {
		msg := "You don't have enough credits for this interview. They renew on " + short.RenewsOn.Format("2 January") + "."
		if short.Reason == "daily" {
			msg = "You have reached today's limit. It frees up again " + short.Reopens.Format("2 January at 15:04 UTC") + "."
		}
		httpx.WriteJSON(w, http.StatusPaymentRequired, map[string]any{
			"error":   httpx.APIError{Code: "insufficient_credits", Message: msg},
			"credits": map[string]any{"reason": short.Reason, "minutes": short.Have, "renewsOn": short.RenewsOn, "reopens": short.Reopens},
		})
		return false
	}
	if err != nil {
		h.fail(w, err)
		return false
	}
	var day time.Time
	held := 0.0
	if h.store.Budget != nil {
		held = credits.WorstCaseUSD(granted, h.cfg.PriceIn, h.cfg.PriceOut)
		var full *credits.ErrFull
		if day, err = h.store.Budget.Reserve(ctx, held); errors.As(err, &full) {
			_ = h.store.Ledger.Settle(ctx, userID, sess.ID, 0) // give the credits back
			httpx.WriteJSON(w, http.StatusServiceUnavailable, map[string]any{
				"error":   httpx.APIError{Code: "interviews_full", Message: "Interviews are full today. They reopen at midnight UTC."},
				"credits": map[string]any{"reopens": full.Reopens},
			})
			return false
		} else if err != nil {
			h.fail(w, err)
			return false
		}
	}
	if err := h.store.SetLimit(ctx, userID, sess.ID, granted*60, held, day); err != nil {
		h.fail(w, err)
		return false
	}
	return true
}

// creditsView is GET /api/credits: the balance, and what could start now.
func (h *Handler) creditsView(w http.ResponseWriter, r *http.Request) {
	if h.store.Ledger == nil {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"enabled": false})
		return
	}
	b, err := h.store.Ledger.Balance(r.Context(), auth.UserFrom(r.Context()).ID)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"enabled": true, "balance": b})
}

// Wait blocks until background plans finish. For tests.
func (h *Handler) Wait() { h.jobs.Wait() }

// retryReport asks for the report again after a failure. It answers 202: the worker makes it in the background.
func (h *Handler) retryReport(w http.ResponseWriter, r *http.Request) {
	if err := h.store.RequeueReport(r.Context(), auth.UserFrom(r.Context()).ID, r.PathValue("id")); err != nil {
		h.fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusAccepted, map[string]string{"reportStatus": "pending"})
}
