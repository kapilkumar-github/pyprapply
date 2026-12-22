# PyprApply: rules for agents

## User data isolation (hard rule)
A user must never see or change another user's data. Everything stored for a user carries its owner, and the server filters every read, write, list, count, search, file download, background job, notification and cost line by the signed-in user, taken from the verified session. Ids that come from the client (URL, header, body) are looked up only inside that user's own data; anything else answers 404. Cross-user views exist only behind a separate, authenticated admin path. A new table, file store, cache or queue needs an owner before it ships. Test every such change with two accounts.

In the Go backend (`backend/internal/*`):
- Every handler gets the user from `auth.UserFrom(r.Context())` behind `requireUser` / `requireVerified`.
- Every query on a per-user table either filters by `user_id` or runs only after an owner check on its parent: `owns` / `Load(ctx, db, userID, id)` / `lockWorkspace` (workspaces), `ownsWorkspace` (mcq, codeprob, machine, design), `ownedSession` (machine coding), `lockJob` / `loadDetail(userID)` (job tracker), `jobs.Store.Get(id, owner)` (background jobs).
- Public routes are only the shared-resume pages (`publicResume`, `publicPDF`, by slug, only when the owner made it public) and `renderData` (signed short-lived token).
- Admin numbers (`/api/admin/stats`) are totals only, behind the admin code.

More: `docs/architecture.md`, `web/AGENTS.md`.
