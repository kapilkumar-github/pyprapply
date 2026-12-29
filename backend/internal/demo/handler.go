// Package demo is the public demo interview: a two-minute hiring manager round that anyone can try with no account, from /demo-interview.
//
// A visitor gets a temporary guest user, held by a cookie of its own, so every interview query stays scoped by user_id. Only the routes in this
// package read that cookie. Nothing a visitor makes is kept for long: the guest, its transcript, notes and events are deleted within an hour
// of the call ending (see Cleanup), and only daily totals remain.
package demo

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"pypr/backend/internal/httpx"
	"pypr/backend/internal/interview"
	"pypr/backend/internal/jobs"
	"pypr/backend/internal/resume"
	"pypr/backend/internal/resumeparse"
)

// Config switches the demo on and sets every limit. A zero limit means no limit of that kind.
type Config struct {
	Enabled bool
	// OwnerEmail is whose resume the demo uses, and ResumeID pins one of that account's resumes. Both come from settings: the repository is public.
	OwnerEmail string
	ResumeID   string
	Limits     interview.DemoLimits
	// UploadsPerVisitorDay and UploadsPerDay limit resume uploads.
	UploadsPerVisitorDay int
	UploadsPerDay        int
	CookieSecure         bool
	// InterviewEnabled, VoiceURL and the prices come from the interview settings: the demo needs the same voice service.
	InterviewEnabled bool
	VoiceURL         string
	// VoiceHealthURL is the voice service's /healthz. Empty skips the check and assumes the service is up.
	VoiceHealthURL string
	PriceIn        float64
	PriceOut       float64
}

// Handler serves /api/demo.
type Handler struct {
	db      *pgxpool.Pool
	store   *interview.Store
	parser  resumeparse.Parser
	cfg     Config
	log     *slog.Logger
	imports *jobs.Store[resumeparse.Parsed]
	// fresh limits how fast one address can make new visitors, so a script can't fill the users table.
	fresh *httpx.Limiter

	keyMu sync.Mutex
	key   []byte
	mu    sync.Mutex
	owner ownerCache
	probe probeCache
}

type ownerCache struct {
	at   time.Time
	data json.RawMessage
	name string
	ok   bool
}

type probeCache struct {
	at time.Time
	ok bool
}

func NewHandler(db *pgxpool.Pool, store *interview.Store, parser resumeparse.Parser, log *slog.Logger, cfg Config) *Handler {
	return &Handler{db: db, store: store, parser: parser, cfg: cfg, log: log, imports: jobs.NewStore[resumeparse.Parsed](), fresh: httpx.NewLimiter(30, time.Hour)}
}

// Register adds the routes. None of them uses RequireUser: a visitor has no account.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/demo/options", h.options)
	mux.HandleFunc("POST /api/demo/resume-imports", h.startImport)
	mux.HandleFunc("GET /api/demo/resume-imports/{id}", h.importStatus)
	mux.HandleFunc("POST /api/demo/interviews", h.create)
	mux.HandleFunc("GET /api/demo/interviews/{id}", h.get)
	mux.HandleFunc("POST /api/demo/interviews/{id}/ticket", h.ticket)
}

// reason says why the demo is offline, or "" when it is open.
func (h *Handler) offline(ctx context.Context) string {
	switch {
	case !h.cfg.Enabled:
		return "disabled"
	case !h.cfg.InterviewEnabled || h.cfg.VoiceURL == "":
		return "interviews"
	case !h.voiceUp(ctx):
		return "voice"
	}
	return ""
}

// voiceUp asks the voice service if it is running, at most every 20 seconds.
func (h *Handler) voiceUp(ctx context.Context) bool {
	if h.cfg.VoiceHealthURL == "" {
		return true
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if time.Since(h.probe.at) < 20*time.Second && !h.probe.at.IsZero() {
		return h.probe.ok
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	ok := false
	if req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.cfg.VoiceHealthURL, nil); err == nil {
		if res, err := http.DefaultClient.Do(req); err == nil {
			ok = res.StatusCode == http.StatusOK
			res.Body.Close()
		}
	}
	h.probe = probeCache{at: time.Now(), ok: ok}
	return ok
}

func (h *Handler) gate(w http.ResponseWriter, r *http.Request) bool {
	if h.offline(r.Context()) != "" {
		httpx.WriteError(w, http.StatusServiceUnavailable, "demo_offline", "The demo is offline right now.")
		return false
	}
	return true
}

// ownerResume is the resume the demo uses: the newest of the owner's, or the pinned one if it is theirs. It is cached for 30 seconds.
func (h *Handler) ownerResume(ctx context.Context) (data json.RawMessage, name string, ok bool) {
	if h.cfg.OwnerEmail == "" {
		return nil, "", false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if time.Since(h.owner.at) < 30*time.Second && !h.owner.at.IsZero() {
		return h.owner.data, h.owner.name, h.owner.ok
	}
	var raw json.RawMessage
	err := h.db.QueryRow(ctx, `select r.data from resumes r join users u on u.id = r.user_id
		where lower(u.email) = lower($1) and not u.is_guest and ($2 = '' or r.id::text = $2)
		order by r.updated_at desc limit 1`, h.cfg.OwnerEmail, h.cfg.ResumeID).Scan(&raw)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		h.log.Error("demo owner resume", "err", err)
	}
	c := ownerCache{at: time.Now()}
	if err == nil {
		c.data, c.name, c.ok = raw, interview.ResumeName(raw), true
		if c.name == "" {
			c.name = "The owner"
		}
	}
	h.owner = c
	return c.data, c.name, c.ok
}

// options is what the page needs to draw itself. It is public and makes no visitor. The only thing it says about the owner's resume is the
// name shown for it.
func (h *Handler) options(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"online": false, "minutes": interview.DemoMinutes}
	if why := h.offline(r.Context()); why != "" {
		out["offline"] = why
		httpx.WriteJSON(w, http.StatusOK, out)
		return
	}
	out["online"] = true
	if _, name, ok := h.ownerResume(r.Context()); ok {
		out["owner"] = map[string]string{"name": name}
	}
	if v, ok, err := h.visitorOf(w, r, false); err == nil && ok {
		var used int
		if err := h.db.QueryRow(r.Context(), `select count(*) from demo_events where kind = 'start' and visitor = $1 and created_at > now() - interval '24 hours'`, v.Hash).Scan(&used); err == nil && h.cfg.Limits.PerVisitorDay > 0 {
			out["triesLeft"] = max(h.cfg.Limits.PerVisitorDay-used, 0)
		}
	} else if h.cfg.Limits.PerVisitorDay > 0 {
		out["triesLeft"] = h.cfg.Limits.PerVisitorDay
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// startImport reads an uploaded resume for the visitor. The file is never saved: it goes to the parser and what comes back stays in memory,
// owned by the guest, until the interview is made.
func (h *Handler) startImport(w http.ResponseWriter, r *http.Request) {
	if !h.gate(w, r) {
		return
	}
	if h.parser == nil {
		httpx.WriteError(w, http.StatusServiceUnavailable, "import_unavailable", "Resume upload isn't available right now.")
		return
	}
	doc, ok := resume.ReadUpload(w, r)
	if !ok {
		return
	}
	v, ok := h.visitorFor(w, r)
	if !ok {
		return
	}
	if !h.countUpload(w, r, v) {
		return
	}
	id := h.imports.Go(v.UserID, func() (resumeparse.Parsed, error) {
		p, err := resume.ParseUpload(h.parser, doc)
		if err != nil && !errors.Is(err, resumeparse.ErrUnreadable) {
			h.log.Error("demo resume parse failed", "kind", doc.MIME, "err", err)
		}
		return p, err
	})
	httpx.Event(r.Context(), h.log, "demo.import_started", "mime", doc.MIME, "file_bytes", len(doc.Data))
	httpx.WriteJSON(w, http.StatusAccepted, map[string]string{"id": id})
}

// visitorFor finds or makes the visitor for a request that writes. A new visitor from one address is limited, so a script can't fill the users table.
func (h *Handler) visitorFor(w http.ResponseWriter, r *http.Request) (visitor, bool) {
	if _, have, _ := h.visitorOf(w, r, false); !have {
		if ip := clientIP(r); ip.IsValid() && !h.fresh.Allow(ip.String()) {
			httpx.WriteError(w, http.StatusTooManyRequests, "demo_limit", "Too many visitors from your network. Try again later.")
			return visitor{}, false
		}
	}
	v, ok, err := h.visitorOf(w, r, true)
	if err != nil {
		httpx.Internal(w, h.log, err)
		return visitor{}, false
	}
	return v, ok
}

// countUpload applies the upload limits and counts this one. The daily total is a single atomic statement, so it holds under load.
func (h *Handler) countUpload(w http.ResponseWriter, r *http.Request, v visitor) bool {
	ctx := r.Context()
	ip := h.ipHash(r)
	refuse := func(msg string) bool {
		httpx.WriteError(w, http.StatusTooManyRequests, "demo_limit", msg)
		return false
	}
	var mine int
	if err := h.db.QueryRow(ctx, `select count(*) from demo_events where kind = 'upload' and visitor = $1 and created_at > now() - interval '24 hours'`, v.Hash).Scan(&mine); err != nil {
		httpx.Internal(w, h.log, err)
		return false
	}
	if h.cfg.UploadsPerVisitorDay > 0 && mine >= h.cfg.UploadsPerVisitorDay {
		return refuse("You've uploaded as many resumes as the demo allows today. Use the sample resume, or create an account.")
	}
	if ip != nil && h.cfg.UploadsPerVisitorDay > 0 {
		var fromIP int
		if err := h.db.QueryRow(ctx, `select count(*) from demo_events where kind = 'upload' and ip_hash = $1 and created_at > now() - interval '24 hours'`, ip).Scan(&fromIP); err != nil {
			httpx.Internal(w, h.log, err)
			return false
		}
		if fromIP >= h.cfg.UploadsPerVisitorDay*5 {
			return refuse("Too many resumes have been uploaded from your network today. Use the sample resume, or create an account.")
		}
	}
	limit := h.cfg.UploadsPerDay
	if limit <= 0 {
		limit = 1 << 30
	}
	tag, err := h.db.Exec(ctx, `insert into demo_days (day, uploads) values ((now() at time zone 'utc')::date, 1)
		on conflict (day) do update set uploads = demo_days.uploads + 1 where demo_days.uploads < $1`, limit)
	if err != nil {
		httpx.Internal(w, h.log, err)
		return false
	}
	if tag.RowsAffected() == 0 {
		return refuse("The demo has taken as many uploads as it can today. Use the sample resume, or come back tomorrow.")
	}
	if _, err := h.db.Exec(ctx, `insert into demo_events (kind, visitor, ip_hash) values ('upload', $1, $2)`, v.Hash, ip); err != nil {
		httpx.Internal(w, h.log, err)
		return false
	}
	return true
}

// importStatus reports an upload. When it is done it gives back only the name shown for the resume, never what was in it.
func (h *Handler) importStatus(w http.ResponseWriter, r *http.Request) {
	v, ok, err := h.visitorOf(w, r, false)
	if err != nil {
		httpx.Internal(w, h.log, err)
		return
	}
	if !ok || v.UserID == "" {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "This upload has expired. Try again.")
		return
	}
	j, have := h.imports.Get(r.PathValue("id"), v.UserID)
	switch {
	case !have:
		httpx.WriteError(w, http.StatusNotFound, "not_found", "This upload has expired. Try again.")
	case !j.Done:
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "pending"})
	case j.Err == nil:
		name := interview.DisplayName(j.Result.FullName)
		if name == "" {
			name = "Your resume"
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"status": "done", "resume": map[string]string{"name": name}})
	case errors.Is(j.Err, resumeparse.ErrUnreadable):
		httpx.WriteError(w, http.StatusUnprocessableEntity, "unreadable", "We couldn't find resume text in that file. Scanned images aren't supported yet.")
	default:
		httpx.WriteError(w, http.StatusBadGateway, "parse_failed", "Couldn't read your resume right now. Try again in a minute.")
	}
}

type createInput struct {
	// Resume is "owner" (the sample resume) or "upload" (the one in ImportID). It is never an id.
	Resume   string `json:"resume"`
	ImportID string `json:"importId"`
}

// create makes the visitor's demo interview. The round, the length and the plan are fixed here: nothing in the request can change them.
func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	if !h.gate(w, r) {
		return
	}
	var in createInput
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	var data json.RawMessage
	switch in.Resume {
	case "owner":
		d, _, ok := h.ownerResume(r.Context())
		if !ok {
			httpx.WriteValidation(w, map[string]string{"resume": "The sample resume isn't available. Upload yours instead."})
			return
		}
		data = d
	case "upload":
	default:
		httpx.WriteValidation(w, map[string]string{"resume": "Choose a resume."})
		return
	}
	v, ok := h.visitorFor(w, r)
	if !ok {
		return
	}
	if in.Resume == "upload" {
		j, have := h.imports.Get(in.ImportID, v.UserID)
		if !have || !j.Done || j.Err != nil {
			httpx.WriteValidation(w, map[string]string{"resume": "Upload your resume again."})
			return
		}
		data = interview.ResumeFromParsed(j.Result)
	}
	level, _, _ := interview.Detect(data, time.Now())
	sess, err := h.store.CreateDemo(r.Context(), interview.NewDemo{UserID: v.UserID, Level: level, ResumeContext: interview.ResumeContext(data)})
	if err != nil {
		httpx.Internal(w, h.log, err)
		return
	}
	if in.Resume == "upload" {
		h.imports.Discard(in.ImportID, v.UserID) // the text now lives in the interview, until the call ends
	}
	httpx.Event(r.Context(), h.log, "demo.created", "interview", sess.ID, "source", in.Resume)
	httpx.WriteJSON(w, http.StatusCreated, sess)
}

// get is the same view as a signed-in interview, scoped to the visitor's guest user.
func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	v, ok, err := h.visitorOf(w, r, false)
	if err != nil {
		httpx.Internal(w, h.log, err)
		return
	}
	if !ok || v.UserID == "" {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "Interview not found.")
		return
	}
	d, err := h.store.Detail(r.Context(), v.UserID, r.PathValue("id"))
	if errors.Is(err, interview.ErrNotFound) {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "Interview not found.")
		return
	}
	if err != nil {
		httpx.Internal(w, h.log, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, d)
}

// ticket opens the live call. This is where a demo is counted against the limits, and where "busy" is decided. A busy answer uses no try.
func (h *Handler) ticket(w http.ResponseWriter, r *http.Request) {
	if !h.gate(w, r) {
		return
	}
	v, ok, err := h.visitorOf(w, r, false)
	if err != nil {
		httpx.Internal(w, h.log, err)
		return
	}
	if !ok || v.UserID == "" {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "Interview not found.")
		return
	}
	id := r.PathValue("id")
	ticket, sess, err := h.store.StartDemo(r.Context(), interview.DemoStart{UserID: v.UserID, ID: id, Visitor: v.Hash, IPHash: h.ipHash(r),
		Limits: h.cfg.Limits, PriceIn: h.cfg.PriceIn, PriceOut: h.cfg.PriceOut})
	var refused *interview.DemoRefused
	switch {
	case errors.As(err, &refused):
		h.refuse(w, refused)
		return
	case errors.Is(err, interview.ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, "not_found", "Interview not found.")
		return
	case errors.Is(err, interview.ErrExpired):
		httpx.WriteError(w, http.StatusConflict, "ended", "This demo has ended.")
		return
	case err != nil:
		httpx.Internal(w, h.log, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ticket": ticket, "url": h.cfg.VoiceURL, "expiresIn": int(interview.TicketTTL.Seconds()), "limitSeconds": sess.LimitSeconds})
}

func (h *Handler) refuse(w http.ResponseWriter, e *interview.DemoRefused) {
	msg := map[string]string{
		"busy_demo":     "Someone else is using the demo right now. Try again in about 2 minutes.",
		"busy_other":    "The interview server is busy with another interview. Try again in a few minutes.",
		"visitor_limit": "You've used your demos for today. Create an account to try the full interview.",
		"ip_limit":      "Too many demos have been started from your network today. Create an account to try the full interview, or come back tomorrow.",
		"day_limit":     "The demo has reached its limit for today. It opens again at midnight UTC.",
		"budget":        "The demo has reached its limit for today. It opens again at midnight UTC.",
	}[e.Reason]
	code, status := "demo_limit", http.StatusTooManyRequests
	if e.Reason == "busy_demo" || e.Reason == "busy_other" {
		code, status = "demo_busy", http.StatusServiceUnavailable
	}
	out := map[string]any{"error": httpx.APIError{Code: code, Message: msg}, "demo": map[string]any{"reason": e.Reason}}
	if !e.Reopens.IsZero() {
		out["demo"].(map[string]any)["reopens"] = e.Reopens
	}
	if code == "demo_busy" {
		out["demo"].(map[string]any)["retryAfterSeconds"] = 120
	}
	httpx.WriteJSON(w, status, out)
}
