// Package export gives a person all they stored in the features that are being retired (workspaces, practice, the job tracker, job
// match), as one JSON file. It only ever reads rows that belong to the signed-in user (PRD section 13.3, step 2).
package export

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"pypr/backend/internal/auth"
	"pypr/backend/internal/httpx"
)

type Handler struct {
	db    *pgxpool.Pool
	log   *slog.Logger
	limit *httpx.Limiter
}

func NewHandler(db *pgxpool.Pool, log *slog.Logger) *Handler {
	return &Handler{db: db, log: log, limit: httpx.NewLimiter(5, time.Hour)}
}

func (h *Handler) Register(mux *http.ServeMux, requireUser func(http.Handler) http.Handler) {
	mux.Handle("GET /api/me/export", requireUser(http.HandlerFunc(h.download)))
}

// sections is what is exported. Every query starts from a table with a user_id, or joins to one, and takes only $1, the signed-in user.
var sections = []struct{ name, sql string }{
	{"workspaces", `select to_jsonb(w) from workspaces w where w.user_id = $1`},
	{"workspace_context_versions", `select to_jsonb(x) from workspace_context_versions x join workspaces w on w.id = x.workspace_id where w.user_id = $1`},
	{"workspace_resumes", `select to_jsonb(x) from workspace_resumes x join workspaces w on w.id = x.workspace_id where w.user_id = $1`},
	{"skills", `select to_jsonb(s) from user_skills s where s.user_id = $1`},
	{"workspace_skills", `select to_jsonb(x) from workspace_skills x where x.user_id = $1`},
	{"plan_activities", `select to_jsonb(a) from prep_activities a join workspaces w on w.id = a.workspace_id where w.user_id = $1`},
	{"plan_completions", `select to_jsonb(c) from activity_completions c join prep_activities a on a.id = c.activity_id join workspaces w on w.id = a.workspace_id where w.user_id = $1`},
	{"practice_tests", `select to_jsonb(t) from mcq_tests t join workspaces w on w.id = t.workspace_id where w.user_id = $1`},
	{"practice_test_questions", `select to_jsonb(q) from mcq_test_questions q join mcq_tests t on t.id = q.test_id join workspaces w on w.id = t.workspace_id where w.user_id = $1`},
	{"coding_attempts", `select to_jsonb(a) from code_attempts a join workspaces w on w.id = a.workspace_id where w.user_id = $1`},
	{"machine_coding_sessions", `select to_jsonb(s) from mc_sessions s join workspaces w on w.id = s.workspace_id where w.user_id = $1`},
	{"machine_coding_attempts", `select to_jsonb(a) from mc_attempts a join mc_sessions s on s.id = a.session_id join workspaces w on w.id = s.workspace_id where w.user_id = $1`},
	{"design_boards", `select to_jsonb(b) from design_boards b join workspaces w on w.id = b.workspace_id where w.user_id = $1`},
	{"design_messages", `select to_jsonb(m) from design_messages m join design_boards b on b.id = m.board_id join workspaces w on w.id = b.workspace_id where w.user_id = $1`},
	{"tracked_jobs", `select to_jsonb(j) from tracked_jobs j where j.user_id = $1`},
	{"job_status_events", `select to_jsonb(e) from job_status_events e join tracked_jobs j on j.id = e.job_id where j.user_id = $1`},
	{"job_notes", `select to_jsonb(n) from job_notes n join tracked_jobs j on j.id = n.job_id where j.user_id = $1`},
	{"job_interviews", `select to_jsonb(i) from job_interviews i join tracked_jobs j on j.id = i.job_id where j.user_id = $1`},
	{"job_resume_snapshots", `select to_jsonb(s) from job_resume_snapshots s join tracked_jobs j on j.id = s.job_id where j.user_id = $1`},
}

// Build reads everything the user has in the retired features.
func Build(ctx context.Context, db *pgxpool.Pool, userID string) (map[string]any, error) {
	out := map[string]any{"exportedAt": time.Now().UTC().Format(time.RFC3339)}
	for _, s := range sections {
		rows, err := db.Query(ctx, s.sql, userID)
		if err != nil {
			return nil, err
		}
		list := []json.RawMessage{}
		for rows.Next() {
			var raw json.RawMessage
			if err := rows.Scan(&raw); err != nil {
				rows.Close()
				return nil, err
			}
			list = append(list, raw)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		out[s.name] = list
	}
	return out, nil
}

// HasData says whether the user has anything in the retired features, to decide who sees the notice.
func HasData(ctx context.Context, db *pgxpool.Pool, userID string) (bool, error) {
	var n int
	err := db.QueryRow(ctx, `select (select count(*) from workspaces where user_id = $1) + (select count(*) from tracked_jobs where user_id = $1)
		+ (select count(*) from user_skills where user_id = $1)`, userID).Scan(&n)
	return n > 0, err
}

func (h *Handler) download(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFrom(r.Context())
	if !h.limit.Allow(user.ID) {
		httpx.WriteError(w, http.StatusTooManyRequests, "rate_limited", "You have downloaded your data a few times already. Try again in an hour.")
		return
	}
	data, err := Build(r.Context(), h.db, user.ID)
	if err != nil {
		httpx.Internal(w, h.log, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", `attachment; filename="my-pypr-data.json"`)
	w.Header().Set("Cache-Control", "no-store")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(data)
}
