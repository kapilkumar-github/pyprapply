package feedback_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"pypr/backend/internal/admin"
	"pypr/backend/internal/auth"
	"pypr/backend/internal/db"
	"pypr/backend/internal/email"
	"pypr/backend/internal/feedback"
	"pypr/backend/internal/httpx"
)

// These tests need a disposable Postgres: TEST_DATABASE_URL=postgres://… go test -p 1 ./internal/feedback
const adminCode = "test-admin-code"

type env struct {
	t    *testing.T
	srv  *httptest.Server
	pool *pgxpool.Pool
	svc  *auth.Service
}

func newEnv(t *testing.T) *env {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	if err := db.Migrate(ctx, url); err != nil {
		t.Fatal(err)
	}
	pool, err := db.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	log := slog.New(slog.DiscardHandler)
	svc, err := auth.NewService(auth.PGStore{DB: pool}, &email.Fake{}, "http://localhost", log)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	ah := auth.NewHandler(svc, log, false)
	ah.Register(mux)
	feedback.NewHandler(pool, log).Register(mux, ah.RequireUser)
	admin.NewHandler(pool, log, adminCode).Register(mux)
	srv := httptest.NewServer(httpx.Logging(log, httpx.RequireJSON(mux)))
	t.Cleanup(srv.Close)
	return &env{t, srv, pool, svc}
}

type client struct {
	e     *env
	token string
	id    string
}

func (e *env) user() *client {
	s, err := e.svc.Signup(context.Background(), "Ada", fmt.Sprintf("ada-%d@example.com", time.Now().UnixNano()), "correct horse battery")
	if err != nil {
		e.t.Fatal(err)
	}
	return &client{e: e, token: s.Token, id: s.User.ID}
}

// call sends a request as c (cookie) and, when code is set, as the admin. It returns the status and decoded JSON body.
func (e *env) call(c *client, code, method, path string, body any) (int, map[string]any) {
	e.t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	} else if method != "GET" {
		buf.WriteString("{}")
	}
	req, _ := http.NewRequest(method, e.srv.URL+path, &buf)
	req.Header.Set("Content-Type", "application/json")
	if c != nil {
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: c.token})
	}
	if code != "" {
		req.Header.Set("X-Admin-Code", code)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	out := map[string]any{}
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

func (e *env) clearFeedback() {
	if _, err := e.pool.Exec(context.Background(), `delete from feedback`); err != nil {
		e.t.Fatal(err)
	}
}

func TestSubmitAndAdminFlow(t *testing.T) {
	e := newEnv(t)
	e.clearFeedback()
	a, b := e.user(), e.user()

	// Anonymous callers can't submit.
	if st, _ := e.call(nil, "", "POST", "/api/feedback", map[string]any{"kind": "bug", "title": "x y z", "body": "long enough body"}); st != 401 {
		t.Fatalf("anonymous submit: %d", st)
	}
	// Bad input is a validation error, nothing is stored.
	if st, _ := e.call(a, "", "POST", "/api/feedback", map[string]any{"kind": "bug", "body": "long enough body"}); st != 422 {
		t.Fatalf("missing title: %d", st)
	}

	st, got := e.call(a, "", "POST", "/api/feedback", map[string]any{"kind": "bug", "title": "Save fails", "body": "Saving my resume shows an error", "page": "/resumes/abc?token=s3cret"})
	if st != 201 {
		t.Fatalf("submit: %d %v", st, got)
	}
	aRef := got["id"].(string)
	five := 5
	if st, got = e.call(b, "", "POST", "/api/feedback", map[string]any{"kind": "feedback", "body": "Really like the templates", "rating": five}); st != 201 {
		t.Fatalf("submit b: %d %v", st, got)
	}
	bRef := got["id"].(string)

	// Each row is owned by its sender, and the query string was dropped from the page.
	var owner, page string
	if err := e.pool.QueryRow(context.Background(), `select user_id, page from feedback where id = $1`, aRef).Scan(&owner, &page); err != nil {
		t.Fatal(err)
	}
	if owner != a.id || page != "/resumes/abc" {
		t.Fatalf("owner=%s page=%q", owner, page)
	}

	// Users have no way to read feedback back, theirs or anyone else's.
	for _, c := range []*client{a, b} {
		if st, _ := e.call(c, "", "GET", "/api/feedback", nil); st == 200 {
			t.Fatal("GET /api/feedback must not exist for users")
		}
		if st, _ := e.call(c, "", "GET", "/api/admin/feedback", nil); st != 401 {
			t.Fatalf("user session must not open the admin path: %d", st)
		}
	}
	if st, _ := e.call(nil, "wrong-code", "GET", "/api/admin/feedback", nil); st != 401 {
		t.Fatalf("wrong code: %d", st)
	}

	// The admin sees both, with no user identity in the payload.
	st, list := e.call(nil, adminCode, "GET", "/api/admin/feedback", nil)
	if st != 200 {
		t.Fatalf("admin list: %d", st)
	}
	raw, _ := json.Marshal(list)
	for _, banned := range []string{a.id, b.id, "ada-", "@example.com"} {
		if strings.Contains(strings.ToLower(string(raw)), strings.ToLower(banned)) {
			t.Fatalf("admin payload leaks %q: %s", banned, raw)
		}
	}
	items := list["items"].([]any)
	if len(items) != 2 || items[0].(map[string]any)["ref"] != aRef || items[1].(map[string]any)["ref"] != bRef {
		t.Fatalf("items: %s", raw)
	}
	if items[1].(map[string]any)["rating"] != float64(5) || items[1].(map[string]any)["title"] != "Feedback" {
		t.Fatalf("feedback item: %v", items[1])
	}

	// Linking an issue removes it from the pending list; a second link does not overwrite the first.
	issue := "https://github.com/pyprwork/apply/issues/1"
	if st, _ := e.call(nil, adminCode, "POST", "/api/admin/feedback/"+aRef+"/issue", map[string]any{"url": issue}); st != 204 {
		t.Fatalf("link: %d", st)
	}
	if st, _ := e.call(nil, adminCode, "POST", "/api/admin/feedback/"+aRef+"/issue", map[string]any{"url": "https://github.com/pyprwork/apply/issues/2"}); st != 204 {
		t.Fatalf("relink: %d", st)
	}
	var stored string
	_ = e.pool.QueryRow(context.Background(), `select issue_url from feedback where id = $1`, aRef).Scan(&stored)
	if stored != issue {
		t.Fatalf("issue_url = %q, want first link kept", stored)
	}
	_, list = e.call(nil, adminCode, "GET", "/api/admin/feedback", nil)
	if items = list["items"].([]any); len(items) != 1 || items[0].(map[string]any)["ref"] != bRef {
		t.Fatalf("pending after link: %v", items)
	}

	// Bad link requests.
	if st, _ := e.call(nil, adminCode, "POST", "/api/admin/feedback/"+bRef+"/issue", map[string]any{"url": "https://evil.example/x"}); st != 422 {
		t.Fatalf("non-github url: %d", st)
	}
	if st, _ := e.call(nil, adminCode, "POST", "/api/admin/feedback/00000000-0000-0000-0000-000000000000/issue", map[string]any{"url": issue}); st != 404 {
		t.Fatalf("unknown id: %d", st)
	}
	if st, _ := e.call(nil, adminCode, "POST", "/api/admin/feedback/not-a-uuid/issue", map[string]any{"url": issue}); st != 404 {
		t.Fatalf("bad uuid: %d", st)
	}
	if st, _ := e.call(nil, "", "POST", "/api/admin/feedback/"+bRef+"/issue", map[string]any{"url": issue}); st != 401 {
		t.Fatalf("link without code: %d", st)
	}
}

func TestSubmitIsRateLimited(t *testing.T) {
	e := newEnv(t)
	a := e.user()
	var last int
	for i := 0; i < 11; i++ {
		last, _ = e.call(a, "", "POST", "/api/feedback", map[string]any{"kind": "feedback", "body": "A perfectly fine message"})
	}
	if last != 429 {
		t.Fatalf("11th submit: %d, want 429", last)
	}
}

func TestDeletingUserDeletesFeedback(t *testing.T) {
	e := newEnv(t)
	a := e.user()
	if st, _ := e.call(a, "", "POST", "/api/feedback", map[string]any{"kind": "feedback", "body": "A perfectly fine message"}); st != 201 {
		t.Fatal(st)
	}
	if _, err := e.pool.Exec(context.Background(), `delete from users where id = $1`, a.id); err != nil {
		t.Fatal(err)
	}
	var n int
	_ = e.pool.QueryRow(context.Background(), `select count(*) from feedback where user_id = $1`, a.id).Scan(&n)
	if n != 0 {
		t.Fatalf("feedback outlived its user: %d", n)
	}
}
