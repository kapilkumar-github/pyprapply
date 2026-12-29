package demo_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"pypr/backend/internal/auth"
	"pypr/backend/internal/credits"
	"pypr/backend/internal/db"
	"pypr/backend/internal/demo"
	"pypr/backend/internal/email"
	"pypr/backend/internal/interview"
	"pypr/backend/internal/pdf"
	"pypr/backend/internal/resumeparse"
	"pypr/backend/internal/server"
)

// These tests need a disposable Postgres: TEST_DATABASE_URL=postgres://… go test -p 1 ./internal/demo
// The tests share one database and each empties it first, so the daily totals of one never reach another. Run them with -p 1.

// The owner's resume, in made-up data. None of these strings may ever appear in anything the demo sends to a browser.
const (
	ownerEmail = "ola.owner@private-owner.example"
	ownerPhone = "+44 7700 900123"
	ownerLink  = "https://ola-owner.example/portfolio"
	ownerTitle = "Staff Platform Engineer, Quasar Division"
	ownerBody  = "Rebuilt the Quasar ingest pipeline"
)

func ownerResume(body string) string {
	return fmt.Sprintf(`{"personalInfo":{"fullName":"Ola Owner","jobTitle":%q,"email":%q,"phone":%q,"website":%q,"location":"Nowhere City"},
	  "experience":[{"position":"Staff Engineer","company":"Quasar Labs","startDate":"2015-01","endDate":"","current":true,
	   "description":{"type":"doc","content":[{"type":"bulletList","content":[{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":%q}]}]}]}]}}],
	  "skills":[{"name":"Languages","skills":"Go, SQL"}]}`, ownerTitle, ownerEmail, ownerPhone, ownerLink, body)
}

// uploaded is what the parser "finds" in a visitor's file: made-up contact details that must not reach the interviewer or a response.
var uploaded = resumeparse.Parsed{FullName: "Zed Visitor", JobTitle: "Data Engineer", Email: "zed.visitor@secret-visitor.example", Phone: "+1 555 010 9999", GitHub: "https://github.com/zed-secret",
	Summary:    "Data engineer. Write to zed.visitor@secret-visitor.example or call +1 555 010 9999.",
	Experience: []resumeparse.Experience{{Position: "Data Engineer", Company: "Nimbus", StartDate: "2019-03", Current: true, Bullets: []string{"Built the Nimbus lakehouse", "Cut batch time by 60%"}}}}

type fakeParser struct {
	out resumeparse.Parsed
	err error
}

func (f fakeParser) Parse(context.Context, resumeparse.Document) (resumeparse.Parsed, error) {
	return f.out, f.err
}

type rig struct {
	t      *testing.T
	srv    *httptest.Server
	pool   *pgxpool.Pool
	store  *interview.Store
	demo   *demo.Handler
	owner  string
	parser *fakeParser
}

type opts struct {
	cfg    func(*demo.Config)
	budget float64
	parser *fakeParser
}

// shared is the package's one database. Migrating takes seconds, so the tests share it and each starts by emptying the tables it uses.
var shared struct {
	url  string
	pool *pgxpool.Pool
}

func TestMain(m *testing.M) {
	base := os.Getenv("TEST_DATABASE_URL")
	if base == "" {
		os.Exit(m.Run())
	}
	ctx := context.Background()
	root, err := pgxpool.New(ctx, base)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	name := fmt.Sprintf("demo_test_%d", time.Now().UnixNano())
	if _, err := root.Exec(ctx, `create database `+name); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	u, _ := url.Parse(base)
	u.Path = "/" + name
	if err := db.Migrate(ctx, u.String()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if shared.pool, err = db.Open(ctx, u.String()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	code := m.Run()
	shared.pool.Close()
	_, _ = root.Exec(ctx, `drop database if exists `+name+` with (force)`)
	root.Close()
	os.Exit(code)
}

func newRig(t *testing.T, o opts) *rig {
	t.Helper()
	if shared.pool == nil {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool := shared.pool
	if _, err := pool.Exec(ctx, `truncate users, demo_visitors, demo_events, demo_days, demo_secret, interview_budget_days restart identity cascade`); err != nil {
		t.Fatal(err)
	}

	log := slog.New(slog.DiscardHandler)
	svc, err := auth.NewService(auth.PGStore{DB: pool}, &email.Fake{}, "http://localhost", log)
	if err != nil {
		t.Fatal(err)
	}
	if o.parser == nil {
		o.parser = &fakeParser{out: uploaded}
	}
	store := &interview.Store{DB: pool, Ledger: &credits.Ledger{DB: pool, Cfg: credits.DefaultConfig()}}
	if o.budget > 0 {
		store.Budget = &credits.Budget{DB: pool, Cap: o.budget}
	}
	cfg := demo.Config{Enabled: true, OwnerEmail: ownerEmail, InterviewEnabled: true, VoiceURL: "wss://voice.test", PriceIn: 0.1, PriceOut: 0.6,
		Limits:               interview.DemoLimits{MaxConcurrent: 1, PerVisitorDay: 3, PerIPDay: 10, StartsPerDay: 50},
		UploadsPerVisitorDay: 2, UploadsPerDay: 30}
	if o.cfg != nil {
		o.cfg(&cfg)
	}
	dh := demo.NewHandler(pool, store, o.parser, log, cfg)
	icfg := interview.Config{Enabled: true, VoiceURL: "wss://voice.test", PriceIn: 0.1, PriceOut: 0.6}
	r := &rig{t: t, pool: pool, store: store, demo: dh, parser: o.parser}
	r.srv = httptest.NewServer(server.New(log, pool, svc, &pdf.Fake{}, o.parser, nil, false, "http://localhost", "admin-secret", store, icfg, interview.Fallback{}, dh))
	t.Cleanup(r.srv.Close)
	r.owner = r.account(ownerEmail, "Ola Owner")
	return r
}

// account makes a verified account directly in the database and returns its id.
func (r *rig) account(addr, name string) string {
	var id string
	if err := r.pool.QueryRow(context.Background(), `insert into users (name, email, password_hash, email_verified_at) values ($1, $2, 'x', now()) returning id`, name, addr).Scan(&id); err != nil {
		r.t.Fatal(err)
	}
	return id
}

func (r *rig) resume(user, data string, updated time.Time) string {
	var id string
	if err := r.pool.QueryRow(context.Background(), `insert into resumes (user_id, title, data, updated_at) values ($1, 'My resume', $2, $3) returning id`, user, data, updated).Scan(&id); err != nil {
		r.t.Fatal(err)
	}
	return id
}

// who is one browser: its demo cookie, and the address Cloudflare would say it came from.
type who struct {
	cookie *http.Cookie
	ip     string
	extra  []*http.Cookie
}

type reply struct {
	status int
	body   string
}

func (rp reply) json(t *testing.T, out any) {
	t.Helper()
	if err := json.Unmarshal([]byte(rp.body), out); err != nil {
		t.Fatalf("not JSON: %s", rp.body)
	}
}

func (r *rig) call(w *who, method, path string, body any) reply {
	r.t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	} else if method != "GET" {
		buf.WriteString("{}")
	}
	req, _ := http.NewRequest(method, r.srv.URL+path, &buf)
	req.Header.Set("Content-Type", "application/json")
	if w != nil {
		if w.cookie != nil {
			req.AddCookie(w.cookie)
		}
		for _, c := range w.extra {
			req.AddCookie(c)
		}
		if w.ip != "" {
			req.Header.Set("CF-Connecting-IP", w.ip)
		}
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if w != nil {
		for _, c := range res.Cookies() {
			if c.Name == demo.CookieName {
				w.cookie = c
			}
		}
	}
	return reply{res.StatusCode, string(b)}
}

func (r *rig) want(w *who, method, path string, body any, status int) reply {
	r.t.Helper()
	rp := r.call(w, method, path, body)
	if rp.status != status {
		r.t.Fatalf("%s %s: status %d, want %d: %s", method, path, rp.status, status, rp.body)
	}
	return rp
}

// seen collects every body the demo sent, so a test can search them all for what must never be there.
type seen struct{ bodies []string }

func (s *seen) add(rp reply) reply { s.bodies = append(s.bodies, rp.body); return rp }

func (s *seen) forbid(t *testing.T, things ...string) {
	t.Helper()
	all := strings.Join(s.bodies, "\n")
	for _, x := range things {
		if x != "" && strings.Contains(strings.ToLower(all), strings.ToLower(x)) {
			t.Errorf("a demo response contains %q", x)
		}
	}
}

func (r *rig) createOwner(w *who) (id string, rp reply) {
	r.t.Helper()
	rp = r.want(w, "POST", "/api/demo/interviews", map[string]string{"resume": "owner"}, 201)
	var s struct{ ID string }
	rp.json(r.t, &s)
	return s.ID, rp
}

// finish plays the end of a call without the voice service: the interview is ended through the same store method the service uses.
func (r *rig) finish(id string, seconds int, reason string) {
	r.t.Helper()
	ctx := context.Background()
	var uid string
	if err := r.pool.QueryRow(ctx, `update interview_sessions set status = 'live', started_at = coalesce(started_at, now()) where id = $1 returning user_id`, id).Scan(&uid); err != nil {
		r.t.Fatal(err)
	}
	if err := r.store.EndCall(ctx, uid, id, seconds, reason); err != nil {
		r.t.Fatal(err)
	}
	if _, err := r.pool.Exec(ctx, `update interview_tickets set used_at = now() where session_id = $1`, id); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) count(query string, args ...any) int {
	var n int
	if err := r.pool.QueryRow(context.Background(), query, args...).Scan(&n); err != nil {
		r.t.Fatal(err)
	}
	return n
}

// ---- the owner's resume ----

func TestOptionsGivesOnlyTheDisplayName(t *testing.T) {
	r := newRig(t, opts{})
	pinned := r.resume(r.owner, ownerResume(ownerBody), time.Now())
	var out seen
	w := &who{}
	opt := out.add(r.want(w, "GET", "/api/demo/options", nil, 200))
	var o struct {
		Online bool
		Owner  *struct{ Name string }
	}
	opt.json(t, &o)
	if !o.Online || o.Owner == nil || o.Owner.Name != "Ola Owner" {
		t.Fatalf("options: %s", opt.body)
	}
	id, rp := r.createOwner(w)
	out.add(rp)
	out.add(r.want(w, "GET", "/api/demo/interviews/"+id, nil, 200))
	out.add(r.want(w, "POST", "/api/demo/interviews/"+id+"/ticket", nil, 200))
	out.forbid(t, ownerEmail, "private-owner.example", ownerPhone, "7700", ownerLink, "ola-owner.example", pinned, ownerTitle, "Quasar", ownerBody, "Nowhere City", r.owner)
	// The interviewer is given the work but never the contact details.
	var ctxText string
	if err := r.pool.QueryRow(context.Background(), `select resume_context from interview_sessions where id = $1`, id).Scan(&ctxText); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(ctxText, ownerBody) {
		t.Errorf("the interviewer wasn't given the work on the resume: %q", ctxText)
	}
	for _, bad := range []string{ownerEmail, ownerPhone, ownerLink, "Nowhere City"} {
		if strings.Contains(ctxText, bad) {
			t.Errorf("the interviewer's copy of the resume has %q", bad)
		}
	}
	var rid *string
	if err := r.pool.QueryRow(context.Background(), `select resume_id from interview_sessions where id = $1`, id).Scan(&rid); err != nil || rid != nil {
		t.Errorf("the session should have no resume id: %v %v", rid, err)
	}
}

func TestTheNewestResumeIsUsedUnlessOneIsPinned(t *testing.T) {
	r := newRig(t, opts{})
	older := r.resume(r.owner, ownerResume("OLDER-MARKER project"), time.Now().Add(-48*time.Hour))
	r.resume(r.owner, ownerResume("NEWER-MARKER project"), time.Now().Add(-time.Hour))
	used := func() string {
		id, _ := r.createOwner(&who{})
		var got string
		_ = r.pool.QueryRow(context.Background(), `select resume_context from interview_sessions where id = $1`, id).Scan(&got)
		return got
	}
	if got := used(); !strings.Contains(got, "NEWER-MARKER") {
		t.Fatalf("the newest resume wasn't used: %q", got)
	}
	r.demo.Pin(older)
	if got := used(); !strings.Contains(got, "OLDER-MARKER") || strings.Contains(got, "NEWER-MARKER") {
		t.Fatalf("the pinned resume wasn't used: %q", got)
	}
}

func TestAPinnedResumeOfAnotherAccountIsRefused(t *testing.T) {
	r := newRig(t, opts{})
	stranger := r.account("stranger@example.com", "Stranger")
	theirs := r.resume(stranger, ownerResume("STRANGER-MARKER project"), time.Now())
	r.demo.Pin(theirs)
	w := &who{}
	var o struct{ Owner *struct{ Name string } }
	r.want(w, "GET", "/api/demo/options", nil, 200).json(t, &o)
	if o.Owner != nil {
		t.Fatalf("someone else's resume was offered as the sample: %+v", o.Owner)
	}
	r.want(w, "POST", "/api/demo/interviews", map[string]string{"resume": "owner"}, 422)
}

func TestWithNoOwnerResumeOnlyUploadIsOffered(t *testing.T) {
	r := newRig(t, opts{cfg: func(c *demo.Config) { c.OwnerEmail = "" }})
	w := &who{}
	var o struct {
		Online bool
		Owner  *struct{ Name string }
	}
	r.want(w, "GET", "/api/demo/options", nil, 200).json(t, &o)
	if !o.Online || o.Owner != nil {
		t.Fatalf("%+v", o)
	}
}

// ---- off and on ----

func TestTheDemoIsOfflineWhenSwitchedOffOrWithoutInterviews(t *testing.T) {
	for name, tune := range map[string]func(*demo.Config){
		"switched off":    func(c *demo.Config) { c.Enabled = false },
		"no interviews":   func(c *demo.Config) { c.InterviewEnabled = false },
		"no voice":        func(c *demo.Config) { c.VoiceURL = "" },
		"voice not alive": func(c *demo.Config) { c.VoiceHealthURL = "http://127.0.0.1:1/healthz" },
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, opts{cfg: tune})
			w := &who{}
			var o struct {
				Online  bool
				Offline string
			}
			r.want(w, "GET", "/api/demo/options", nil, 200).json(t, &o)
			if o.Online || o.Offline == "" {
				t.Fatalf("%+v", o)
			}
			r.resume(r.owner, ownerResume(ownerBody), time.Now())
			rp := r.want(w, "POST", "/api/demo/interviews", map[string]string{"resume": "owner"}, 503)
			if !strings.Contains(rp.body, "demo_offline") {
				t.Errorf("%s", rp.body)
			}
			if r.count(`select count(*) from users where is_guest`) != 0 {
				t.Error("an offline demo still made a guest")
			}
		})
	}
}

// ---- who may see what ----

func TestTwoVisitorsNeverReachEachOther(t *testing.T) {
	r := newRig(t, opts{})
	r.resume(r.owner, ownerResume(ownerBody), time.Now())
	a, b := &who{}, &who{}
	idA, _ := r.createOwner(a)
	idB, _ := r.createOwner(b)
	if idA == idB {
		t.Fatal("the same interview for two visitors")
	}
	// B asks for A's interview, ticket and import.
	r.want(b, "GET", "/api/demo/interviews/"+idA, nil, 404)
	r.want(b, "POST", "/api/demo/interviews/"+idA+"/ticket", nil, 404)
	r.want(a, "GET", "/api/demo/interviews/"+idA, nil, 200)
	jobA := r.startUpload(a)
	r.want(b, "GET", "/api/demo/resume-imports/"+jobA, nil, 404)
	r.want(&who{}, "GET", "/api/demo/resume-imports/"+jobA, nil, 404) // no cookie at all
	r.want(&who{}, "GET", "/api/demo/interviews/"+idA, nil, 404)
	// B can't make an interview out of A's upload.
	r.waitDone(a, jobA)
	r.want(b, "POST", "/api/demo/interviews", map[string]string{"resume": "upload", "importId": jobA}, 422)
	// A made no transcript for B to read: B's own transcript and A's are separate, even after both are over.
	r.finish(idA, 60, "user")
	if _, err := r.pool.Exec(context.Background(), `insert into interview_turns (session_id, seq, role, text) values ($1, 1, 'candidate', 'A-PRIVATE-WORDS')`, idA); err != nil {
		t.Fatal(err)
	}
	if rp := r.want(b, "GET", "/api/demo/interviews/"+idB, nil, 200); strings.Contains(rp.body, "A-PRIVATE-WORDS") {
		t.Error("B read A's transcript")
	}
	if rp := r.want(a, "GET", "/api/demo/interviews/"+idA, nil, 200); !strings.Contains(rp.body, "A-PRIVATE-WORDS") {
		t.Error("A can't read its own transcript")
	}
}

func TestASignedInAccountOpensNoDemoAndTheDemoOpensNoAccount(t *testing.T) {
	r := newRig(t, opts{})
	r.resume(r.owner, ownerResume(ownerBody), time.Now())
	a := &who{}
	id, _ := r.createOwner(a)
	// A signed-in person, with a real session, asks the normal routes for the visitor's interview: it isn't theirs.
	svc, _ := auth.NewService(auth.PGStore{DB: r.pool}, &email.Fake{}, "http://localhost", slog.New(slog.DiscardHandler))
	s, err := svc.Signup(context.Background(), "Real", "real@example.com", "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.pool.Exec(context.Background(), `update users set email_verified_at = now() where email = 'real@example.com'`); err != nil {
		t.Fatal(err)
	}
	real := &who{extra: []*http.Cookie{{Name: auth.CookieName, Value: s.Token}}}
	r.want(real, "GET", "/api/interviews/"+id, nil, 404)
	r.want(real, "POST", "/api/interviews/"+id+"/ticket", nil, 404)
	r.want(real, "GET", "/api/interviews/"+id+"/events", nil, 404)
	var list []any
	r.want(real, "GET", "/api/interviews", nil, 200).json(t, &list)
	if len(list) != 0 {
		t.Errorf("a signed-in list holds a demo: %v", list)
	}
	// And a session cookie sent to the demo routes opens nothing: only the demo's own cookie counts there.
	r.want(real, "GET", "/api/demo/interviews/"+id, nil, 404)
	r.want(real, "POST", "/api/demo/interviews/"+id+"/ticket", nil, 404)
}

func TestTheGuestCookieIsRefusedByEveryNormalRoute(t *testing.T) {
	r := newRig(t, opts{})
	r.resume(r.owner, ownerResume(ownerBody), time.Now())
	a := &who{}
	id, _ := r.createOwner(a)
	token := a.cookie.Value
	routes := []struct{ method, path string }{
		{"GET", "/api/auth/me"}, {"POST", "/api/auth/resend-verification"}, {"GET", "/api/credits"},
		{"GET", "/api/interviews"}, {"GET", "/api/interviews/options"}, {"POST", "/api/interviews"},
		{"GET", "/api/interviews/" + id}, {"DELETE", "/api/interviews/" + id}, {"POST", "/api/interviews/" + id + "/ticket"},
		{"GET", "/api/interviews/" + id + "/events"}, {"GET", "/api/interviews/" + id + "/code"}, {"POST", "/api/interviews/" + id + "/report"}, {"POST", "/api/interviews/" + id + "/runs"},
		{"GET", "/api/resumes"}, {"POST", "/api/resumes"}, {"GET", "/api/resumes/" + id}, {"PUT", "/api/resumes/" + id}, {"DELETE", "/api/resumes/" + id},
		{"POST", "/api/resume-imports"}, {"GET", "/api/resume-imports/x"}, {"POST", "/api/feedback"},
		{"GET", "/api/resumes/" + id + "/versions"}, {"POST", "/api/resumes/" + id + "/pdf"},
	}
	for _, rt := range routes {
		for name, jar := range map[string]*who{
			"as its own cookie":     {cookie: &http.Cookie{Name: demo.CookieName, Value: token}},
			"as the session cookie": {extra: []*http.Cookie{{Name: auth.CookieName, Value: token}}},
		} {
			if rp := r.call(jar, rt.method, rt.path, nil); rp.status != 401 {
				t.Errorf("%s %s %s: status %d, want 401", rt.method, rt.path, name, rp.status)
			}
		}
	}
	if n := r.count(`select count(*) from sessions s join users u on u.id = s.user_id where u.is_guest`); n != 0 {
		t.Errorf("%d login sessions exist for guests", n)
	}
}

func TestGuestsCannotLogInOrResetAPassword(t *testing.T) {
	r := newRig(t, opts{})
	r.resume(r.owner, ownerResume(ownerBody), time.Now())
	r.createOwner(&who{})
	var addr string
	if err := r.pool.QueryRow(context.Background(), `select email from users where is_guest`).Scan(&addr); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(addr, ".invalid") {
		t.Errorf("a guest's address can receive mail: %s", addr)
	}
	for _, pw := range []string{"!", "", "correct horse battery"} {
		if rp := r.call(nil, "POST", "/api/auth/login", map[string]string{"email": addr, "password": pw}); rp.status != 401 {
			t.Errorf("login as a guest with %q: %d %s", pw, rp.status, rp.body)
		}
	}
	r.call(nil, "POST", "/api/auth/forgot-password", map[string]string{"email": addr})
	if n := r.count(`select count(*) from password_resets p join users u on u.id = p.user_id where u.is_guest`); n != 0 {
		t.Error("a password reset was made for a guest")
	}
	var guest string
	_ = r.pool.QueryRow(context.Background(), `select id from users where is_guest`).Scan(&guest)
	if err := (auth.PGStore{DB: r.pool}).CreateSession(context.Background(), guest, []byte("hash"), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if n := r.count(`select count(*) from sessions where user_id = $1`, guest); n != 0 {
		t.Error("a login session was made for a guest")
	}
}

func TestOnlyTheFixedRoundAndLengthCanBeAsked(t *testing.T) {
	r := newRig(t, opts{})
	r.resume(r.owner, ownerResume(ownerBody), time.Now())
	w := &who{}
	// Extra fields are refused outright.
	for _, body := range []map[string]any{
		{"resume": "owner", "round": "hr"}, {"resume": "owner", "minutes": 30}, {"resume": "owner", "resumeId": r.owner}, {"resume": "owner", "level": "staff"},
	} {
		r.want(w, "POST", "/api/demo/interviews", body, 400)
	}
	// An id in place of the fixed word is refused.
	rid := r.resume(r.owner, ownerResume(ownerBody), time.Now())
	r.want(w, "POST", "/api/demo/interviews", map[string]string{"resume": rid}, 422)
	r.want(w, "POST", "/api/demo/interviews", map[string]string{"resume": ""}, 422)
	id, _ := r.createOwner(w)
	var round string
	var minutes int
	var demoFlag bool
	if err := r.pool.QueryRow(context.Background(), `select round, chosen_minutes, demo from interview_sessions where id = $1`, id).Scan(&round, &minutes, &demoFlag); err != nil {
		t.Fatal(err)
	}
	if round != "hiring_manager" || minutes != 2 || !demoFlag {
		t.Errorf("%s %d %v", round, minutes, demoFlag)
	}
}

// ---- tries, limits and "busy" ----

func tries(t *testing.T, r *rig, w *who) int {
	t.Helper()
	var o struct{ TriesLeft *int }
	r.want(w, "GET", "/api/demo/options", nil, 200).json(t, &o)
	if o.TriesLeft == nil {
		t.Fatal("no tries left shown")
	}
	return *o.TriesLeft
}

func (r *rig) ticket(w *who, id string) reply {
	return r.call(w, "POST", "/api/demo/interviews/"+id+"/ticket", nil)
}

func TestEachVisitorGetsThreeDemosADay(t *testing.T) {
	r := newRig(t, opts{})
	r.resume(r.owner, ownerResume(ownerBody), time.Now())
	w := &who{}
	if n := tries(t, r, w); n != 3 {
		t.Fatalf("a new visitor has %d tries", n)
	}
	for i := 0; i < 3; i++ {
		id, _ := r.createOwner(w)
		rp := r.ticket(w, id)
		if rp.status != 200 {
			t.Fatalf("demo %d: %d %s", i+1, rp.status, rp.body)
		}
		r.finish(id, 100, "time")
	}
	id, _ := r.createOwner(w)
	rp := r.ticket(w, id)
	if rp.status != 429 || !strings.Contains(rp.body, "demo_limit") || !strings.Contains(rp.body, "Create an account") {
		t.Fatalf("a fourth demo: %d %s", rp.status, rp.body)
	}
	if n := tries(t, r, w); n != 0 {
		t.Errorf("%d tries left", n)
	}
	// A new cookie doesn't get past the address, or the day's total.
	if n := r.count(`select starts from demo_days`); n != 3 {
		t.Errorf("%d demos counted in the day's total", n)
	}
}

func TestAReconnectUsesNoTry(t *testing.T) {
	r := newRig(t, opts{})
	r.resume(r.owner, ownerResume(ownerBody), time.Now())
	w := &who{}
	id, _ := r.createOwner(w)
	for i := 0; i < 4; i++ {
		r.want(w, "POST", "/api/demo/interviews/"+id+"/ticket", nil, 200)
		if _, err := r.pool.Exec(context.Background(), `update interview_tickets set used_at = now() where session_id = $1`, id); err != nil {
			t.Fatal(err)
		}
	}
	if n := tries(t, r, w); n != 2 {
		t.Errorf("%d tries left after one demo with 4 tickets", n)
	}
}

func TestBusyAnswersUseNoTry(t *testing.T) {
	r := newRig(t, opts{})
	r.resume(r.owner, ownerResume(ownerBody), time.Now())
	a, b := &who{}, &who{}
	idA, _ := r.createOwner(a)
	r.want(a, "POST", "/api/demo/interviews/"+idA+"/ticket", nil, 200)
	// A is on the call (seen just now).
	if _, err := r.pool.Exec(context.Background(), `update interview_tickets set used_at = now() where session_id = $1`, idA); err != nil {
		t.Fatal(err)
	}
	if _, err := r.pool.Exec(context.Background(), `update interview_sessions set status = 'live', started_at = now(), last_seen_at = now() where id = $1`, idA); err != nil {
		t.Fatal(err)
	}
	idB, _ := r.createOwner(b)
	for i := 0; i < 5; i++ {
		rp := r.ticket(b, idB)
		var out struct {
			Error struct{ Code, Message string }
			Demo  struct {
				Reason            string
				RetryAfterSeconds int
			}
		}
		rp.json(t, &out)
		if rp.status != 503 || out.Error.Code != "demo_busy" || out.Demo.Reason != "busy_demo" || out.Demo.RetryAfterSeconds != 120 ||
			out.Error.Message != "Someone else is using the demo right now. Try again in about 2 minutes." {
			t.Fatalf("busy: %d %s", rp.status, rp.body)
		}
	}
	if n := tries(t, r, b); n != 3 {
		t.Errorf("the busy answers used tries: %d left", n)
	}
	if n := r.count(`select count(*) from demo_events where kind = 'start'`); n != 1 {
		t.Errorf("%d tries counted, want only A's", n)
	}
	// When A is over, B can go: and it was never counted before.
	r.finish(idA, 100, "time")
	r.want(b, "POST", "/api/demo/interviews/"+idB+"/ticket", nil, 200)
	if n := tries(t, r, b); n != 2 {
		t.Errorf("%d tries left", n)
	}
}

func TestARealInterviewOnTheCallMakesTheDemoBusyToo(t *testing.T) {
	r := newRig(t, opts{})
	r.resume(r.owner, ownerResume(ownerBody), time.Now())
	rid := r.resume(r.owner, ownerResume(ownerBody), time.Now())
	if _, err := r.pool.Exec(context.Background(), `insert into interview_sessions (user_id, resume_id, round, level, level_source, chosen_minutes, status, started_at, last_seen_at, limit_seconds)
		values ($1, $2, 'hiring_manager', 'mid', 'chosen', 15, 'live', now(), now(), 900)`, r.owner, rid); err != nil {
		t.Fatal(err)
	}
	w := &who{}
	id, _ := r.createOwner(w)
	rp := r.ticket(w, id)
	if rp.status != 503 || !strings.Contains(rp.body, "busy_other") {
		t.Fatalf("%d %s", rp.status, rp.body)
	}
	if n := tries(t, r, w); n != 3 {
		t.Errorf("%d", n)
	}
}

func TestTwoVisitorsAtOnceOnlyOneGetsThePlace(t *testing.T) {
	r := newRig(t, opts{})
	r.resume(r.owner, ownerResume(ownerBody), time.Now())
	ws := []*who{{}, {}, {}, {}}
	ids := make([]string, len(ws))
	for i, w := range ws {
		ids[i], _ = r.createOwner(w)
	}
	got := make(chan int, len(ws))
	for i := range ws {
		go func() { got <- r.ticket(ws[i], ids[i]).status }()
	}
	ok, busy := 0, 0
	for range ws {
		switch s := <-got; s {
		case 200:
			ok++
		case 503:
			busy++
		default:
			t.Errorf("status %d", s)
		}
	}
	if ok != 1 || busy != len(ws)-1 {
		t.Fatalf("%d got a ticket and %d were told it's busy", ok, busy)
	}
}

func TestLimitPerAddressAndPerDay(t *testing.T) {
	r := newRig(t, opts{cfg: func(c *demo.Config) { c.Limits.PerIPDay = 2; c.Limits.StartsPerDay = 3 }})
	r.resume(r.owner, ownerResume(ownerBody), time.Now())
	next := func(ip string) reply {
		w := &who{ip: ip}
		id, _ := r.createOwner(w)
		rp := r.ticket(w, id)
		if rp.status == 200 {
			r.finish(id, 100, "time")
		}
		return rp
	}
	// Three visitors behind one address: the third is stopped by the address, and used no try.
	for i := 0; i < 2; i++ {
		if rp := next("203.0.113.7"); rp.status != 200 {
			t.Fatalf("%d %s", rp.status, rp.body)
		}
	}
	rp := next("203.0.113.7")
	if rp.status != 429 || !strings.Contains(rp.body, "network") {
		t.Fatalf("by address: %d %s", rp.status, rp.body)
	}
	// Another address gets one more, then the whole day's total is used up.
	if rp := next("203.0.113.8"); rp.status != 200 {
		t.Fatalf("%d %s", rp.status, rp.body)
	}
	rp = next("203.0.113.9")
	if rp.status != 429 || !strings.Contains(rp.body, "limit for today") {
		t.Fatalf("by day: %d %s", rp.status, rp.body)
	}
	if n := r.count(`select starts from demo_days`); n != 3 {
		t.Errorf("%d", n)
	}
	// Clearing the cookie doesn't help: the totals are in the database.
	if rp := next("203.0.113.10"); rp.status != 429 {
		t.Errorf("a new visitor got in after the day was full: %d", rp.status)
	}
}

func TestAHeaderFromTheInternetIsNotBelieved(t *testing.T) {
	// The test server's own connection is loopback, so its header is believed; a connection from a public address is not.
	r := newRig(t, opts{})
	if ip := demo.ClientIPFor("8.8.8.8:5000", "203.0.113.50"); ip != "8.8.8.8" {
		t.Errorf("a caller on the internet set the header and was believed: %q", ip)
	}
	if ip := demo.ClientIPFor("127.0.0.1:5000", "203.0.113.50"); ip != "203.0.113.50" {
		t.Errorf("the proxy's header wasn't used: %q", ip)
	}
	if ip := demo.ClientIPFor("127.0.0.1:5000", "not an address"); ip != "" {
		t.Errorf("a bad header gave %q", ip)
	}
	if ip := demo.ClientIPFor("10.0.0.5:5000", ""); ip != "" {
		t.Errorf("a proxy with no header gave %q", ip)
	}
	_ = r
}

func TestDemoSpendStaysInsideTheDailyBudget(t *testing.T) {
	r := newRig(t, opts{budget: 0.004}) // a demo holds about $0.0054 in the worst case
	r.resume(r.owner, ownerResume(ownerBody), time.Now())
	w := &who{}
	id, _ := r.createOwner(w)
	rp := r.ticket(w, id)
	if rp.status != 429 || !strings.Contains(rp.body, "limit for today") {
		t.Fatalf("%d %s", rp.status, rp.body)
	}
	if n := tries(t, r, w); n != 3 {
		t.Errorf("a refused demo used a try: %d left", n)
	}

	r2 := newRig(t, opts{budget: 0.50})
	r2.resume(r2.owner, ownerResume(ownerBody), time.Now())
	w2 := &who{}
	id2, _ := r2.createOwner(w2)
	r2.want(w2, "POST", "/api/demo/interviews/"+id2+"/ticket", nil, 200)
	if n := r2.count(`select (reserved_usd * 1000000)::int from interview_budget_days`); n < 5000 || n > 6000 {
		t.Errorf("held %d micro-dollars", n)
	}
	// What it really cost replaces the hold when the call ends, and goes into the demo's own total.
	var guest string
	_ = r2.pool.QueryRow(context.Background(), `select user_id from interview_sessions where id = $1`, id2).Scan(&guest)
	if _, err := r2.pool.Exec(context.Background(), `insert into ai_usage (user_id, session_id, purpose, model, cost_usd) values ($1, $2, 'reply', 'm', 0.0012)`, guest, id2); err != nil {
		t.Fatal(err)
	}
	r2.finish(id2, 100, "time")
	if n := r2.count(`select (reserved_usd * 1000000)::int from interview_budget_days`); n != 0 {
		t.Errorf("hold not released: %d", n)
	}
	if n := r2.count(`select (spent_usd * 1000000)::int from interview_budget_days`); n != 1200 {
		t.Errorf("spent %d", n)
	}
	if n := r2.count(`select (cost_usd * 1000000)::int from demo_days`); n != 1200 {
		t.Errorf("the demo's own total has %d", n)
	}
}

// ---- time ----

func TestADemoCantBeOpenedAgainOnceItsTwoMinutesAreUp(t *testing.T) {
	r := newRig(t, opts{})
	r.resume(r.owner, ownerResume(ownerBody), time.Now())
	w := &who{}
	id, _ := r.createOwner(w)
	r.want(w, "POST", "/api/demo/interviews/"+id+"/ticket", nil, 200)
	ctx := context.Background()
	var guest string
	_ = r.pool.QueryRow(ctx, `select user_id from interview_sessions where id = $1`, id).Scan(&guest)

	// First call: starts the clock.
	call, err := r.store.LoadCall(ctx, guest, id)
	if err != nil {
		t.Fatal(err)
	}
	if left := time.Until(call.Deadline); left > 120*time.Second || left < 115*time.Second || call.LimitSeconds != 120 {
		t.Fatalf("a new demo has %v left, limit %d", left, call.LimitSeconds)
	}
	// A reconnect 70 seconds in gets what is left of the same deadline, not a new two minutes.
	if _, err := r.pool.Exec(ctx, `update interview_sessions set started_at = now() - interval '70 seconds' where id = $1`, id); err != nil {
		t.Fatal(err)
	}
	call, err = r.store.LoadCall(ctx, guest, id)
	if err != nil {
		t.Fatal(err)
	}
	if left := time.Until(call.Deadline); left > 51*time.Second || left < 48*time.Second {
		t.Fatalf("after a reconnect %v is left", left)
	}
	// The saved "used" seconds can't lengthen it: only the first start counts.
	if _, err := r.pool.Exec(ctx, `update interview_sessions set used_seconds = 0 where id = $1`, id); err != nil {
		t.Fatal(err)
	}
	call, _ = r.store.LoadCall(ctx, guest, id)
	if left := time.Until(call.Deadline); left > 51*time.Second {
		t.Fatalf("resetting used time added time: %v", left)
	}
	// Past two minutes the call can't be opened. The interview is closed, with the reason "time".
	if _, err := r.pool.Exec(ctx, `update interview_sessions set started_at = now() - interval '121 seconds' where id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := r.store.LoadCall(ctx, guest, id); err != interview.ErrExpired {
		t.Fatalf("LoadCall after the time: %v", err)
	}
	var status, reason string
	_ = r.pool.QueryRow(ctx, `select status, end_reason from interview_sessions where id = $1`, id).Scan(&status, &reason)
	if status != "ended" || reason != "time" {
		t.Errorf("%s %s", status, reason)
	}
	r.want(w, "POST", "/api/demo/interviews/"+id+"/ticket", nil, 409)
}

func TestAnExpiredDemoGetsNoNewTicket(t *testing.T) {
	r := newRig(t, opts{})
	r.resume(r.owner, ownerResume(ownerBody), time.Now())
	w := &who{}
	id, _ := r.createOwner(w)
	r.want(w, "POST", "/api/demo/interviews/"+id+"/ticket", nil, 200)
	if _, err := r.pool.Exec(context.Background(), `update interview_sessions set status = 'live', started_at = now() - interval '125 seconds' where id = $1`, id); err != nil {
		t.Fatal(err)
	}
	r.want(w, "POST", "/api/demo/interviews/"+id+"/ticket", nil, 409)
}

// ---- the visitor's own resume ----

func (r *rig) startUpload(w *who) string {
	r.t.Helper()
	rp := r.want(w, "POST", "/api/demo/resume-imports", map[string]string{"fileName": "cv.txt", "contentType": "text/plain", "data": base64.StdEncoding.EncodeToString([]byte("Zed Visitor\nData Engineer"))}, 202)
	var out struct{ ID string }
	rp.json(r.t, &out)
	return out.ID
}

func (r *rig) waitDone(w *who, job string) reply {
	r.t.Helper()
	for i := 0; i < 100; i++ {
		rp := r.call(w, "GET", "/api/demo/resume-imports/"+job, nil)
		if !strings.Contains(rp.body, `"pending"`) {
			return rp
		}
		time.Sleep(20 * time.Millisecond)
	}
	r.t.Fatal("the upload never finished")
	return reply{}
}

func TestUploadedResumeIsNeverSavedAndNeverShownBack(t *testing.T) {
	r := newRig(t, opts{})
	var out seen
	w := &who{}
	resumesBefore := r.count(`select count(*) from resumes`)
	job := r.startUpload(w)
	done := out.add(r.waitDone(w, job))
	if done.status != 200 || !strings.Contains(done.body, `"Zed Visitor"`) {
		t.Fatalf("%d %s", done.status, done.body)
	}
	rp := r.want(w, "POST", "/api/demo/interviews", map[string]string{"resume": "upload", "importId": job}, 201)
	out.add(rp)
	var s struct{ ID string }
	rp.json(t, &s)
	out.add(r.want(w, "GET", "/api/demo/interviews/"+s.ID, nil, 200))
	out.add(r.want(w, "POST", "/api/demo/interviews/"+s.ID+"/ticket", nil, 200))
	out.forbid(t, "zed.visitor@secret-visitor.example", "secret-visitor.example", "+1 555 010 9999", "555 010", "github.com/zed-secret", "Nimbus", "lakehouse", "Data Engineer")

	if n := r.count(`select count(*) from resumes`); n != resumesBefore {
		t.Errorf("the upload made %d resume rows", n-resumesBefore)
	}
	var text string
	var rid *string
	_ = r.pool.QueryRow(context.Background(), `select resume_context, resume_id from interview_sessions where id = $1`, s.ID).Scan(&text, &rid)
	if rid != nil || !strings.Contains(text, "lakehouse") {
		t.Errorf("the interviewer's copy: %v %q", rid, text)
	}
	for _, bad := range []string{"zed.visitor@secret-visitor.example", "555 010 9999", "github.com/zed-secret"} {
		if strings.Contains(text, bad) {
			t.Errorf("the interviewer's copy has %q", bad)
		}
	}
	// The upload is used once, and gone from memory.
	r.want(w, "POST", "/api/demo/interviews", map[string]string{"resume": "upload", "importId": job}, 422)
	r.want(w, "GET", "/api/demo/resume-imports/"+job, nil, 404)
	// When the call ends, the copy of the resume is cleared.
	r.finish(s.ID, 90, "user")
	_ = r.pool.QueryRow(context.Background(), `select resume_context from interview_sessions where id = $1`, s.ID).Scan(&text)
	if text != "" {
		t.Errorf("the resume text stayed after the call: %q", text)
	}
}

func TestUploadErrorsAreExplained(t *testing.T) {
	r := newRig(t, opts{parser: &fakeParser{err: resumeparse.ErrUnreadable}})
	w := &who{}
	job := r.startUpload(w)
	if rp := r.waitDone(w, job); rp.status != 422 || !strings.Contains(rp.body, "unreadable") {
		t.Errorf("%d %s", rp.status, rp.body)
	}
	// Wrong file type and a too-large file are refused like the normal upload.
	r.want(w, "POST", "/api/demo/resume-imports", map[string]string{"fileName": "cv.exe", "contentType": "application/x-msdownload", "data": "AAAA"}, 422)
	big := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte("a"), 3<<20+1))
	r.want(w, "POST", "/api/demo/resume-imports", map[string]string{"fileName": "cv.txt", "contentType": "text/plain", "data": big}, 422)
}

func TestUploadLimits(t *testing.T) {
	r := newRig(t, opts{cfg: func(c *demo.Config) { c.UploadsPerDay = 3 }})
	a := &who{ip: "198.51.100.1"}
	r.startUpload(a)
	r.startUpload(a)
	rp := r.call(a, "POST", "/api/demo/resume-imports", map[string]string{"fileName": "cv.txt", "contentType": "text/plain", "data": "QQ=="})
	if rp.status != 429 || !strings.Contains(rp.body, "demo_limit") {
		t.Fatalf("a visitor's third upload: %d %s", rp.status, rp.body)
	}
	b := &who{ip: "198.51.100.2"}
	r.startUpload(b) // the day's third
	c := &who{ip: "198.51.100.3"}
	rp = r.call(c, "POST", "/api/demo/resume-imports", map[string]string{"fileName": "cv.txt", "contentType": "text/plain", "data": "QQ=="})
	if rp.status != 429 {
		t.Fatalf("the day's fourth upload: %d %s", rp.status, rp.body)
	}
	if n := r.count(`select uploads from demo_days`); n != 3 {
		t.Errorf("%d uploads counted", n)
	}
}

// ---- cleanup ----

func TestCleanupRemovesAGuestAndNothingElse(t *testing.T) {
	r := newRig(t, opts{})
	r.resume(r.owner, ownerResume(ownerBody), time.Now())
	ctx := context.Background()
	mk := func() (*who, string, string) {
		w := &who{}
		id, _ := r.createOwner(w)
		var uid string
		_ = r.pool.QueryRow(ctx, `select user_id from interview_sessions where id = $1`, id).Scan(&uid)
		return w, id, uid
	}
	_, oldID, oldUser := mk()
	r.want(&who{cookie: nil}, "GET", "/api/demo/options", nil, 200)
	r.finish(oldID, 100, "time")
	if _, err := r.pool.Exec(ctx, `insert into interview_turns (session_id, seq, role, text) values ($1, 1, 'candidate', 'words')`, oldID); err != nil {
		t.Fatal(err)
	}
	if _, err := r.pool.Exec(ctx, `insert into interview_events (session_id, seq, at_ms, kind) values ($1, 1, 0, 'call_start')`, oldID); err != nil {
		t.Fatal(err)
	}
	if _, err := r.pool.Exec(ctx, `insert into interview_artifacts (session_id, tool, version, content) values ($1, 'notes', 1, '{}')`, oldID); err != nil {
		t.Fatal(err)
	}
	if _, err := r.pool.Exec(ctx, `insert into ai_usage (user_id, session_id, purpose, model, cost_usd) values ($1, $2, 'reply', 'm', 0.001)`, oldUser, oldID); err != nil {
		t.Fatal(err)
	}
	_, freshID, freshUser := mk() // ended 10 minutes ago: stays
	r.finish(freshID, 100, "time")
	_, _, unusedUser := mk()    // never started, 25 hours old: goes
	_, liveID, liveUser := mk() // on the call: stays whatever its age
	if _, err := r.pool.Exec(ctx, `update interview_sessions set status = 'live', started_at = now() where id = $1`, liveID); err != nil {
		t.Fatal(err)
	}
	if _, err := r.pool.Exec(ctx, `update interview_sessions set ended_at = now() - interval '2 hours' where id = $1`, oldID); err != nil {
		t.Fatal(err)
	}
	if _, err := r.pool.Exec(ctx, `update interview_sessions set ended_at = now() - interval '10 minutes' where id = $1`, freshID); err != nil {
		t.Fatal(err)
	}
	if _, err := r.pool.Exec(ctx, `update users set created_at = now() - interval '25 hours' where id in ($1, $2)`, unusedUser, liveUser); err != nil {
		t.Fatal(err)
	}
	if _, err := r.pool.Exec(ctx, `insert into demo_events (kind, visitor, created_at) values ('start', 'old', now() - interval '3 days'), ('start', 'new', now())`); err != nil {
		t.Fatal(err)
	}
	// A real account with a real interview and a resume.
	rid := r.resume(r.owner, ownerResume(ownerBody), time.Now())
	if _, err := r.pool.Exec(ctx, `insert into interview_sessions (user_id, resume_id, round, level, level_source, chosen_minutes, status, ended_at) values ($1, $2, 'hiring_manager', 'mid', 'chosen', 15, 'ended', now() - interval '5 days')`, r.owner, rid); err != nil {
		t.Fatal(err)
	}
	daysBefore := r.count(`select completed + starts from demo_days`)

	n, err := r.demo.Cleanup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Errorf("%d guests deleted, want 2 (the old call and the unused guest)", n)
	}
	for _, c := range []struct {
		what string
		q    string
		arg  string
		want int
	}{
		{"the old guest", `select count(*) from users where id = $1`, oldUser, 0},
		{"its interview", `select count(*) from interview_sessions where id = $1`, oldID, 0},
		{"its turns", `select count(*) from interview_turns where session_id = $1`, oldID, 0},
		{"its events", `select count(*) from interview_events where session_id = $1`, oldID, 0},
		{"its notes", `select count(*) from interview_artifacts where session_id = $1`, oldID, 0},
		{"its usage", `select count(*) from ai_usage where user_id = $1`, oldUser, 0},
		{"its tickets", `select count(*) from interview_tickets where session_id = $1`, oldID, 0},
		{"the unused guest", `select count(*) from users where id = $1`, unusedUser, 0},
		{"the fresh guest", `select count(*) from users where id = $1`, freshUser, 1},
		{"the fresh interview", `select count(*) from interview_sessions where id = $1`, freshID, 1},
		{"the live guest", `select count(*) from users where id = $1`, liveUser, 1},
		{"the owner", `select count(*) from users where id = $1`, r.owner, 1},
		{"the owner's resume", `select count(*) from resumes where id = $1`, rid, 1},
	} {
		if got := r.count(c.q, c.arg); got != c.want {
			t.Errorf("%s: %d rows, want %d", c.what, got, c.want)
		}
	}
	if n := r.count(`select count(*) from interview_sessions where user_id = $1`, r.owner); n != 1 {
		t.Errorf("the real account's interview: %d", n)
	}
	if n := r.count(`select completed + starts from demo_days`); n != daysBefore {
		t.Errorf("the demo's totals changed: %d, was %d", n, daysBefore)
	}
	if n := r.count(`select count(*) from demo_events where visitor = 'old'`); n != 0 {
		t.Error("an old limit row stayed")
	}
	if n := r.count(`select count(*) from demo_events where visitor = 'new'`); n != 1 {
		t.Error("a new limit row was deleted")
	}
}

func TestAVisitorKeepsItsTriesWhenItsGuestIsDeleted(t *testing.T) {
	r := newRig(t, opts{})
	r.resume(r.owner, ownerResume(ownerBody), time.Now())
	w := &who{}
	id, _ := r.createOwner(w)
	r.want(w, "POST", "/api/demo/interviews/"+id+"/ticket", nil, 200)
	r.finish(id, 100, "time")
	if _, err := r.pool.Exec(context.Background(), `update interview_sessions set ended_at = now() - interval '2 hours' where id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if n, err := r.demo.Cleanup(context.Background()); err != nil || n != 1 {
		t.Fatalf("%d %v", n, err)
	}
	r.want(w, "GET", "/api/demo/interviews/"+id, nil, 404) // the transcript is gone
	if n := tries(t, r, w); n != 2 {
		t.Fatalf("the visitor's tries were reset by the cleanup: %d left", n)
	}
	id2, _ := r.createOwner(w) // the same cookie gets a fresh guest
	r.want(w, "GET", "/api/demo/interviews/"+id2, nil, 200)
}

// ---- reports, admin numbers, signed-in interviews ----

func TestADemoMakesNoReportAndStaysOutOfAdminNumbers(t *testing.T) {
	r := newRig(t, opts{})
	r.resume(r.owner, ownerResume(ownerBody), time.Now())
	ctx := context.Background()
	admin := func(path string) reply {
		req, _ := http.NewRequest("GET", r.srv.URL+path, nil)
		req.Header.Set("X-Admin-Code", "admin-secret")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return reply{res.StatusCode, string(b)}
	}
	statsBefore, watchBefore := admin("/api/admin/stats"), admin("/api/admin/watch?days=7")
	w := &who{}
	id, _ := r.createOwner(w)
	r.want(w, "POST", "/api/demo/interviews/"+id+"/ticket", nil, 200)
	var guest string
	_ = r.pool.QueryRow(ctx, `select user_id from interview_sessions where id = $1`, id).Scan(&guest)
	if _, err := r.pool.Exec(ctx, `insert into ai_usage (user_id, session_id, purpose, model, cost_usd, duration_ms) values ($1, $2, 'reply', 'm', 0.002, 900)`, guest, id); err != nil {
		t.Fatal(err)
	}
	if _, err := r.pool.Exec(ctx, `insert into interview_events (session_id, seq, at_ms, kind, data) values ($1, 1, 100, 'speech_end', '{}'), ($1, 2, 900, 'tts_first_audio', '{"sinceReplyMs": 800}'), ($1, 3, 950, 'error', '{"stage":"llm"}')`, id); err != nil {
		t.Fatal(err)
	}
	r.finish(id, 100, "time")

	var rs string
	_ = r.pool.QueryRow(ctx, `select report_status from interview_sessions where id = $1`, id).Scan(&rs)
	if rs != "none" {
		t.Errorf("a demo's report status is %q", rs)
	}
	if job, ok, err := r.store.ClaimReport(ctx); err != nil || ok {
		t.Errorf("a report job exists for a demo: %v %v %v", job, ok, err)
	}
	r.want(w, "POST", "/api/interviews/"+id+"/report", nil, 401) // and a visitor has no way to ask for one

	statsAfter, watchAfter := admin("/api/admin/stats"), admin("/api/admin/watch?days=7")
	strip := func(s string) string { // the timestamps and the demo block are the only things that may differ
		var m map[string]any
		_ = json.Unmarshal([]byte(s), &m)
		delete(m, "updatedAt")
		delete(m, "demo")
		b, _ := json.Marshal(m)
		return string(b)
	}
	if strip(statsBefore.body) != strip(statsAfter.body) {
		t.Errorf("a demo changed the admin stats:\nbefore %s\nafter  %s", strip(statsBefore.body), strip(statsAfter.body))
	}
	if strip(watchBefore.body) != strip(watchAfter.body) {
		t.Errorf("a demo changed the watch numbers:\nbefore %s\nafter  %s", strip(watchBefore.body), strip(watchAfter.body))
	}
	var st struct {
		Demo struct {
			Starts, Completed int
			Minutes, CostUsd  float64
		}
	}
	statsAfter.json(t, &st)
	if st.Demo.Starts != 1 || st.Demo.Completed != 1 || st.Demo.CostUsd < 0.0019 || st.Demo.CostUsd > 0.0021 || st.Demo.Minutes < 1.6 || st.Demo.Minutes > 1.7 {
		t.Errorf("the demo total: %+v", st.Demo)
	}
	var wt struct {
		Demo struct{ Starts, Completed int }
	}
	watchAfter.json(t, &wt)
	if wt.Demo.Starts != 1 || wt.Demo.Completed != 1 {
		t.Errorf("the demo total on the watch page: %+v", wt.Demo)
	}
	var s struct{ Totals struct{ Users int } }
	statsAfter.json(t, &s)
	if s.Totals.Users != 1 {
		t.Errorf("guests were counted as users: %d", s.Totals.Users)
	}
	if strings.Contains(statsAfter.body, "guest-") || strings.Contains(statsAfter.body, "demo.invalid") {
		t.Error("a guest appears in the recent signups")
	}
}

func TestSignedInInterviewsDoNotOfferTwoMinutes(t *testing.T) {
	r := newRig(t, opts{})
	svc, _ := auth.NewService(auth.PGStore{DB: r.pool}, &email.Fake{}, "http://localhost", slog.New(slog.DiscardHandler))
	s, err := svc.Signup(context.Background(), "Real", "real2@example.com", "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.pool.Exec(context.Background(), `update users set email_verified_at = now() where email = 'real2@example.com'`); err != nil {
		t.Fatal(err)
	}
	real := &who{extra: []*http.Cookie{{Name: auth.CookieName, Value: s.Token}}}
	rid := r.resume(r.owner, ownerResume(ownerBody), time.Now())
	_ = rid
	var uid string
	_ = r.pool.QueryRow(context.Background(), `select id from users where email = 'real2@example.com'`).Scan(&uid)
	mine := r.resume(uid, ownerResume(ownerBody), time.Now())
	r.want(real, "POST", "/api/interviews", map[string]any{"resumeId": mine, "round": "hiring_manager", "minutes": 2}, 422)
	var o struct {
		Rounds []struct {
			Key     string
			Lengths []int
		}
	}
	r.want(real, "GET", "/api/interviews/options", nil, 200).json(t, &o)
	for _, rd := range o.Rounds {
		for _, l := range rd.Lengths {
			if l < 5 {
				t.Errorf("round %s offers %d minutes", rd.Key, l)
			}
		}
	}
	// The database refuses a short real interview too.
	if _, err := r.pool.Exec(context.Background(), `insert into interview_sessions (user_id, resume_id, round, level, level_source, chosen_minutes) values ($1, $2, 'hiring_manager', 'mid', 'chosen', 2)`, uid, mine); err == nil {
		t.Error("a real interview of 2 minutes was stored")
	}
	if _, err := r.pool.Exec(context.Background(), `insert into interview_sessions (user_id, round, level, level_source, chosen_minutes, demo) values ($1, 'hiring_manager', 'mid', 'chosen', 30, true)`, uid); err == nil {
		t.Error("a demo of 30 minutes was stored")
	}
}

func TestTheVisitorsCookieIsHttpOnlyAndScopedToTheDemo(t *testing.T) {
	r := newRig(t, opts{cfg: func(c *demo.Config) { c.CookieSecure = true }})
	r.resume(r.owner, ownerResume(ownerBody), time.Now())
	body, _ := json.Marshal(map[string]string{"resume": "owner"})
	req, _ := http.NewRequest("POST", r.srv.URL+"/api/demo/interviews", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	var c *http.Cookie
	for _, x := range res.Cookies() {
		if x.Name == demo.CookieName {
			c = x
		}
	}
	if c == nil {
		t.Fatal("no cookie")
	}
	if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.Path != "/api/demo" || c.MaxAge <= 0 || c.MaxAge > 86400 {
		t.Errorf("cookie: %+v", c)
	}
	var l int
	_ = r.pool.QueryRow(context.Background(), `select length(token_hash) from demo_visitors`).Scan(&l)
	if l != 32 { // a sha-256 hash, never the token itself
		t.Errorf("stored token hash: %d bytes", l)
	}
	var stored []byte
	_ = r.pool.QueryRow(context.Background(), `select token_hash from demo_visitors`).Scan(&stored)
	if bytes.Contains(stored, []byte(c.Value)) {
		t.Error("the token itself is stored")
	}
}
