package server

import (
	"log/slog"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"pypr/backend/internal/auth"
	"pypr/backend/internal/export"
	"pypr/backend/internal/httpx"
)

// Features says which parts of the product are open (PRD section 13.3). Retiring the old features is done in steps: first writes stop and
// the pages go away, the data stays, and switching Legacy back restores everything.
type Features struct {
	Legacy    bool   // workspaces, practice, the job tracker and job match
	RetiredOn string // shown to people who have data there
}

// legacyPrefixes are the API routes of the features being retired.
var legacyPrefixes = []string{"/api/workspaces", "/api/workspace-features", "/api/skills", "/api/tracked-jobs", "/api/job-extractions", "/api/job-analyses", "/api/ext/"}

// legacyGuard stops writes to the retired features. Reads keep working, so people can still see and export what they have.
func legacyGuard(f Features, next http.Handler) http.Handler {
	if f.Legacy {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			for _, p := range legacyPrefixes {
				if strings.HasPrefix(r.URL.Path, p) {
					httpx.WriteError(w, http.StatusGone, "feature_retired", "This feature has been retired. You can still download your data.")
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func registerFeatures(mux *http.ServeMux, db *pgxpool.Pool, log *slog.Logger, f Features, requireUser func(http.Handler) http.Handler) {
	mux.Handle("GET /api/features", requireUser(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		has := false
		if !f.Legacy {
			var err error
			if has, err = export.HasData(r.Context(), db, auth.UserFrom(r.Context()).ID); err != nil {
				httpx.Internal(w, log, err)
				return
			}
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"legacy": f.Legacy, "retiredOn": f.RetiredOn, "hasLegacyData": has})
	})))
	export.NewHandler(db, log).Register(mux, requireUser)
}
