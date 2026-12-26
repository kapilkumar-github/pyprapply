package voice

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"pypr/backend/internal/db"
	"pypr/backend/internal/interview"
)

// The real store: a ticket made by the interview API opens the call, the call writes turns and events, and ending closes the interview.
// Needs a disposable Postgres: TEST_DATABASE_URL=postgres://… go test ./internal/voice
func TestCallAgainstRealStore(t *testing.T) {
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
	defer pool.Close()
	var userID, resumeID string
	email := fmt.Sprintf("voice-%d@example.com", time.Now().UnixNano())
	if err := pool.QueryRow(ctx, `insert into users (name, email, password_hash) values ('V', $1, 'x') returning id`, email).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `insert into resumes (user_id, title, data) values ($1, 'r', '{}') returning id`, userID).Scan(&resumeID); err != nil {
		t.Fatal(err)
	}
	store := &interview.Store{DB: pool}
	sess, err := store.Create(ctx, interview.NewSession{UserID: userID, ResumeID: resumeID, Round: "hiring_manager", Level: "mid", LevelSource: "chosen", Minutes: 15})
	if err != nil {
		t.Fatal(err)
	}
	hm, _ := interview.Lookup("hiring_manager")
	plan, _ := interview.BuiltinPlan(hm, 15)
	if err := store.SetPlan(ctx, userID, sess.ID, plan, "builtin"); err != nil {
		t.Fatal(err)
	}
	ticket, _, err := store.MintTicket(ctx, userID, sess.ID)
	if err != nil {
		t.Fatal(err)
	}

	s := &Server{Store: store, MaxCalls: 1, Timing: fast(), Origins: []string{"https://app.example.com"},
		Engines: Engines{NewVAD: func() VAD { return NewFakeVAD() }, STT: &FakeTranscriber{}, TTS: FakeSynth{}, LLM: &FakeConductor{Script: []string{"Welcome. Tell me about a project."}}, Name: "fake"}}
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	c, _ := dial(t, "ws"+strings.TrimPrefix(srv.URL, "http")+"/ws", "https://app.example.com")
	hello(t, c, ticket)
	next(t, c, func(f Frame) bool { return f.Type == MsgReady })
	next(t, c, func(f Frame) bool { return f.Type == MsgCaption && f.Role == "interviewer" && f.Final })
	b, _ := json.Marshal(Frame{Type: MsgArtifact, Tool: "notes", Version: 1, Content: json.RawMessage(`{"type":"doc"}`)})
	_ = c.Write(ctx, websocket.MessageText, b)
	next(t, c, func(f Frame) bool { return f.Type == MsgSaved })
	end, _ := json.Marshal(Frame{Type: MsgEnd})
	_ = c.Write(ctx, websocket.MessageText, end)
	next(t, c, func(f Frame) bool { return f.Type == MsgEnded })

	var got interview.Session
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if got, _ = store.Get(ctx, userID, sess.ID); got.Status == "ended" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got.Status != "ended" || got.EndReason != "user" || got.StartedAt == nil || got.ReportStatus != "pending" {
		t.Fatalf("session after the call: %+v", got)
	}
	turns, _ := store.Turns(ctx, userID, sess.ID)
	arts, _ := store.Artifacts(ctx, userID, sess.ID)
	events, _ := store.Events(ctx, userID, sess.ID)
	if len(turns) != 1 || turns[0].Role != "interviewer" || !strings.HasPrefix(turns[0].Text, "Welcome") || len(arts) != 1 || len(events) < 5 {
		t.Fatalf("turns %+v, artifacts %+v, %d events", turns, arts, len(events))
	}
	// The ticket is spent: the same one can't open the call again.
	c2, _ := dial(t, "ws"+strings.TrimPrefix(srv.URL, "http")+"/ws", "https://app.example.com")
	hello(t, c2, ticket)
	if f, _ := next(t, c2, func(f Frame) bool { return f.Type == MsgError }); f.Code != "bad_ticket" {
		t.Fatalf("%+v", f)
	}
}
