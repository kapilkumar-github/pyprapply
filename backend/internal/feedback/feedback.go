// Package feedback takes bug reports, feature requests and general feedback from signed-in users.
// Each row belongs to its sender. The cross-user read the ops job needs lives in the admin package, behind the admin code.
package feedback

import (
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgxpool"

	"pypr/backend/internal/auth"
	"pypr/backend/internal/httpx"
)

const (
	KindBug      = "bug"
	KindFeature  = "feature"
	KindFeedback = "feedback"

	maxTitle = 120
	minBody  = 10
	maxBody  = 4000
	maxPage  = 200
	maxAgent = 200
)

type Handler struct {
	db    *pgxpool.Pool
	log   *slog.Logger
	limit *httpx.Limiter
}

func NewHandler(db *pgxpool.Pool, log *slog.Logger) *Handler {
	return &Handler{db: db, log: log, limit: httpx.NewLimiter(10, time.Hour)}
}

func (h *Handler) Register(mux *http.ServeMux, requireUser func(http.Handler) http.Handler) {
	mux.Handle("POST /api/feedback", requireUser(http.HandlerFunc(h.submit)))
}

type input struct {
	Kind   string `json:"kind"`
	Title  string `json:"title"`
	Body   string `json:"body"`
	Rating *int   `json:"rating"`
	Page   string `json:"page"`
}

// clean trims the input and returns the field errors, if any. Feedback may omit the title; bugs and features may not.
func (in *input) clean() map[string]string {
	errs := map[string]string{}
	in.Title, in.Body = strings.TrimSpace(in.Title), strings.TrimSpace(in.Body)
	switch in.Kind {
	case KindBug, KindFeature:
		if utf8.RuneCountInString(in.Title) < 3 {
			errs["title"] = "Give it a short title."
		}
	case KindFeedback:
		if in.Title == "" {
			in.Title = "Feedback"
		}
	default:
		errs["kind"] = "Choose bug, feature or feedback."
	}
	if utf8.RuneCountInString(in.Title) > maxTitle {
		errs["title"] = "Keep the title under 120 characters."
	}
	if n := utf8.RuneCountInString(in.Body); n < minBody {
		errs["body"] = "Tell us a bit more (at least 10 characters)."
	} else if n > maxBody {
		errs["body"] = "Keep it under 4,000 characters."
	}
	if in.Rating != nil && (*in.Rating < 1 || *in.Rating > 5) {
		errs["rating"] = "Rating is 1 to 5."
	}
	// Only the path is kept: query strings can carry tokens.
	page, _, _ := strings.Cut(in.Page, "?")
	page, _, _ = strings.Cut(page, "#")
	in.Page = truncate(page, maxPage)
	return errs
}

func truncate(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

func (h *Handler) submit(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFrom(r.Context())
	if !h.limit.Allow(user.ID) {
		httpx.WriteError(w, http.StatusTooManyRequests, "rate_limited", "Too many reports. Try again in an hour.")
		return
	}
	var in input
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	if errs := in.clean(); len(errs) > 0 {
		httpx.WriteValidation(w, errs)
		return
	}
	var id string
	err := h.db.QueryRow(r.Context(),
		`insert into feedback (user_id, kind, title, body, rating, page, user_agent)
		 values ($1, $2, $3, $4, $5, $6, $7) returning id`,
		user.ID, in.Kind, in.Title, in.Body, in.Rating, in.Page, truncate(r.UserAgent(), maxAgent)).Scan(&id)
	if err != nil {
		httpx.Internal(w, h.log, err)
		return
	}
	httpx.Event(r.Context(), h.log, "feedback.submitted", "feedback", id, "kind", in.Kind, "page", in.Page)
	httpx.WriteJSON(w, http.StatusCreated, map[string]string{"id": id})
}
