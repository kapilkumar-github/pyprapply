# PyprApply: rules for agents

## User data isolation (hard rule)
A user must never see or change another user's data. Everything stored for a user carries its owner, and the server filters every read, write, list, count, search, file download, background job, notification and cost line by the signed-in user, taken from the verified session. Ids that come from the client (URL, header, body) are looked up only inside that user's own data; anything else answers 404. Cross-user views exist only behind a separate, authenticated admin path. A new table, file store, cache or queue needs an owner before it ships. Test every such change with two accounts.

In the Go backend (`backend/internal/*`):
- Every handler gets the user from `auth.UserFrom(r.Context())` behind `requireUser` / `requireVerified`.
- Every query on a per-user table either filters by `user_id` or runs only after an owner check on its parent: `resume.Load(ctx, db, userID, id)` (resumes), `interview.Store` methods that take the user id (interviews, credits, runs), `jobs.Store.Get(id, owner)` (background jobs).
- Public routes are only the shared-resume pages (`publicResume`, `publicPDF`, by slug, only when the owner made it public), `renderData` (signed short-lived token), and the demo interview under `/api/demo/*` (`internal/demo`, see below).
- The demo interview (`/demo-interview`) has no account. A visitor is a temporary guest user (`users.is_guest`) held by its own cookie, `pypr_demo`, set for the path `/api/demo` only. Only `/api/demo/*` routes read it; `RequireUser` and `RequireVerified` never accept it, and a guest never has a login session, a usable password or an address that can receive mail. Every demo query is scoped by the guest's `user_id`, so one visitor gets 404 for another's interview, upload, ticket or transcript. The browser gets only the display name of the sample resume, never its owner's email, phone, links, id, title or text; those come from settings (`DEMO_OWNER_EMAIL`, `DEMO_RESUME_ID`), never from code, tests or docs. A visitor's own upload is never saved (no `resumes` row); only contact-free text is kept for the interview and cleared when the call ends, and the guest and everything it made are deleted within an hour (`demo.Cleanup`). Guests and demo calls stay out of the user and interview numbers in the admin pages; the demo has its own totals (`demo_days`).
- Admin numbers (`/api/admin/stats`, `/api/admin/watch`) are totals and percentiles only, behind the admin code. Only wrong codes count against the rate limit (`guard`), so the dashboard can refresh itself.
- Feedback (`feedback` table) is owned by its sender and has no read endpoint for users. The only cross-user read is `/api/admin/feedback`, behind the admin code, and it returns no user id, name or email.
- Logs are not a user-data store: log ids, counts and durations (`httpx.Event`), never emails, names, tokens or what a person typed.

More: `docs/architecture.md`, `web/AGENTS.md`.
