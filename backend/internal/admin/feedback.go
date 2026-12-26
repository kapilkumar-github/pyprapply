package admin

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"pypr/backend/internal/httpx"
)

// FeedbackItem is one report for the ops job. It has no user id, name or email: the GitHub issue it becomes
// must not identify the sender. "ref" is the feedback row id.
type FeedbackItem struct {
	Ref       string    `json:"ref"`
	Kind      string    `json:"kind"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	Rating    *int      `json:"rating"`
	Page      string    `json:"page"`
	UserAgent string    `json:"userAgent"`
	CreatedAt time.Time `json:"createdAt"`
}

// guard answers 401 or 429 and returns false unless the request carries the admin code.
// Only failed attempts count against the limit, so the hourly job is never throttled by its own calls.
func (h *Handler) guard(w http.ResponseWriter, r *http.Request) bool {
	if h.authorized(r) {
		return true
	}
	if !h.limit.Allow(clientIP(r)) {
		httpx.WriteError(w, http.StatusTooManyRequests, "rate_limited", "Too many attempts. Try again later.")
		return false
	}
	httpx.WriteError(w, http.StatusUnauthorized, "invalid_code", "Invalid code.")
	return false
}

// pendingFeedback lists reports that have no GitHub issue yet, oldest first.
func (h *Handler) pendingFeedback(w http.ResponseWriter, r *http.Request) {
	if !h.guard(w, r) {
		return
	}
	limit := 50
	if n, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && n > 0 && n <= 200 {
		limit = n
	}
	rows, err := h.db.Query(r.Context(),
		`select id, kind, title, body, rating, page, user_agent, created_at
		 from feedback where issue_url is null order by created_at limit $1`, limit)
	if err != nil {
		httpx.Internal(w, h.log, err)
		return
	}
	defer rows.Close()
	items := []FeedbackItem{}
	for rows.Next() {
		var f FeedbackItem
		var rating *int16
		if err := rows.Scan(&f.Ref, &f.Kind, &f.Title, &f.Body, &rating, &f.Page, &f.UserAgent, &f.CreatedAt); err != nil {
			httpx.Internal(w, h.log, err)
			return
		}
		if rating != nil {
			v := int(*rating)
			f.Rating = &v
		}
		items = append(items, f)
	}
	if err := rows.Err(); err != nil {
		httpx.Internal(w, h.log, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// linkFeedback records the GitHub issue a report became. A report that already has an issue keeps it.
func (h *Handler) linkFeedback(w http.ResponseWriter, r *http.Request) {
	if !h.guard(w, r) {
		return
	}
	var in struct {
		URL string `json:"url"`
	}
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	if !strings.HasPrefix(in.URL, "https://github.com/") || len(in.URL) > 300 {
		httpx.WriteValidation(w, map[string]string{"url": "Use a https://github.com/ issue URL."})
		return
	}
	var id string
	err := h.db.QueryRow(r.Context(), `update feedback set issue_url = coalesce(issue_url, $2) where id = $1 returning id`,
		r.PathValue("id"), in.URL).Scan(&id)
	var pgErr *pgconn.PgError
	if errors.Is(err, pgx.ErrNoRows) || (errors.As(err, &pgErr) && pgErr.Code == "22P02") { // no row, or not a uuid
		httpx.WriteError(w, http.StatusNotFound, "not_found", "No such report.")
		return
	}
	if err != nil {
		httpx.Internal(w, h.log, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
