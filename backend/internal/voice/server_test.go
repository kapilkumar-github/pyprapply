package voice

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"pypr/backend/internal/interview"
)

type fakeStore struct {
	mu      sync.Mutex
	tickets map[string]interview.Redeemed
	turns   []interview.Turn
}

func (f *fakeStore) RedeemTicket(_ context.Context, t string) (interview.Redeemed, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.tickets[t]
	if !ok {
		return r, interview.ErrNotFound
	}
	delete(f.tickets, t) // one use
	return r, nil
}

func (f *fakeStore) LoadCall(_ context.Context, user, id string) (interview.Call, error) {
	if user != "u1" {
		return interview.Call{}, errors.New("not yours")
	}
	hm, _ := interview.Lookup("hiring_manager")
	plan, _ := interview.BuiltinPlan(hm, 15)
	return interview.Call{Session: interview.Session{ID: id, Round: "hiring_manager", Level: "mid", ChosenMinutes: 15, LimitSeconds: 900}, UserID: user, Plan: plan, ResumeContext: "x"}, nil
}
func (f *fakeStore) AppendTurn(_ context.Context, _, _ string, t interview.Turn) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.turns = append(f.turns, t)
	return nil
}
func (f *fakeStore) SaveArtifact(context.Context, string, string, string, int, json.RawMessage) error {
	return nil
}
func (f *fakeStore) AppendEvents(context.Context, string, string, []interview.Event) error {
	return nil
}
func (f *fakeStore) SaveUsed(context.Context, string, string, int) error        { return nil }
func (f *fakeStore) EndCall(context.Context, string, string, int, string) error { return nil }

func (f *fakeStore) AddUsage(context.Context, string, string, string, string, int, int, float64, int) error {
	return nil
}

func (f *fakeStore) Runs(context.Context, string, string) ([]interview.Run, error) { return nil, nil }

func testServer(t *testing.T, maxCalls int) (*Server, *fakeStore, string) {
	st := &fakeStore{tickets: map[string]interview.Redeemed{"good": {SessionID: "s1", UserID: "u1"}, "other": {SessionID: "s2", UserID: "u1"}, "stranger": {SessionID: "s1", UserID: "u2"}}}
	s := &Server{Store: st, MaxCalls: maxCalls, Version: "test", Origins: []string{"https://app.example.com"}, Timing: fast(),
		Engines: Engines{NewVAD: func() VAD { return NewFakeVAD() }, STT: &FakeTranscriber{Script: []string{"We moved to Postgres."}}, TTS: FakeSynth{Pace: 5 * time.Millisecond},
			LLM: &FakeConductor{Script: []string{"Welcome. Tell me about your last project.", "And what did you decide?"}}, Name: "fake"}}
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	return s, st, "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
}

func dial(t *testing.T, url, origin string) (*websocket.Conn, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	h := http.Header{}
	if origin != "" {
		h.Set("Origin", origin)
	}
	c, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: h})
	if c != nil {
		t.Cleanup(func() { c.CloseNow() })
	}
	return c, err
}

func hello(t *testing.T, c *websocket.Conn, ticket string) {
	b, _ := json.Marshal(Frame{Type: MsgHello, Ticket: ticket, SampleRate: 16000})
	if err := c.Write(context.Background(), websocket.MessageText, b); err != nil {
		t.Fatal(err)
	}
}

// next reads frames until one matches, or the connection ends.
func next(t *testing.T, c *websocket.Conn, want func(Frame) bool) (Frame, int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	audio := 0
	for {
		kind, data, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		if kind == websocket.MessageBinary {
			audio += len(data) - 4
			continue
		}
		var f Frame
		_ = json.Unmarshal(data, &f)
		if want(f) {
			return f, audio
		}
	}
}

func TestWSRejectsUnknownOrigin(t *testing.T) {
	_, _, url := testServer(t, 1)
	if _, err := dial(t, url, "https://evil.example.org"); err == nil {
		t.Fatal("an unknown origin must be refused")
	}
	if _, err := dial(t, url, "https://app.example.com"); err != nil {
		t.Fatalf("the app's origin must be accepted: %v", err)
	}
}

func TestWSNeedsAHelloFirst(t *testing.T) {
	_, _, url := testServer(t, 1)
	c, _ := dial(t, url, "https://app.example.com")
	_ = c.Write(context.Background(), websocket.MessageBinary, make([]byte, 640)) // audio before hello
	if _, _, err := c.Read(context.Background()); err == nil {
		t.Fatal("the connection must be closed")
	}
	c2, _ := dial(t, url, "https://app.example.com")
	b, _ := json.Marshal(Frame{Type: MsgEnd})
	_ = c2.Write(context.Background(), websocket.MessageText, b)
	if _, _, err := c2.Read(context.Background()); err == nil {
		t.Fatal("a first message that is not hello must close the connection")
	}
}

func TestWSTicketRules(t *testing.T) {
	_, _, url := testServer(t, 1)
	c, _ := dial(t, url, "https://app.example.com")
	hello(t, c, "made-up")
	f, _ := next(t, c, func(f Frame) bool { return f.Type == MsgError })
	if f.Code != "bad_ticket" {
		t.Fatalf("%+v", f)
	}
	// A ticket for another user's interview cannot open it.
	c2, _ := dial(t, url, "https://app.example.com")
	hello(t, c2, "stranger")
	if f, _ := next(t, c2, func(f Frame) bool { return f.Type == MsgError }); f.Code != "not_available" {
		t.Fatalf("%+v", f)
	}
	// A good ticket works once.
	c3, _ := dial(t, url, "https://app.example.com")
	hello(t, c3, "good")
	next(t, c3, func(f Frame) bool { return f.Type == MsgReady })
	c4, _ := dial(t, url, "https://app.example.com")
	hello(t, c4, "good")
	if f, _ := next(t, c4, func(f Frame) bool { return f.Type == MsgError }); f.Code != "bad_ticket" {
		t.Fatalf("a ticket worked twice: %+v", f)
	}
}

func TestWSFullTurnOverTheSocket(t *testing.T) {
	_, st, url := testServer(t, 1)
	c, _ := dial(t, url, "https://app.example.com")
	hello(t, c, "good")
	ready, _ := next(t, c, func(f Frame) bool { return f.Type == MsgReady })
	if ready.SampleRate != 24000 || ready.Round != "Hiring manager" || len(ready.Parts) != 4 {
		t.Fatalf("%+v", ready)
	}
	_, audio := next(t, c, func(f Frame) bool { return f.Type == MsgCaption && f.Role == "interviewer" && f.Final })
	if audio == 0 {
		t.Error("no reply audio reached the browser")
	}
	// Speak: loud 16 kHz PCM, then quiet.
	send := func(amp float64, ms int) {
		for i := 0; i < ms/20; i++ {
			b := make([]byte, 640)
			for j := 0; j < 320; j++ {
				binary.LittleEndian.PutUint16(b[2*j:], uint16(int16(amp*32767*math.Sin(float64(j)*0.3))))
			}
			_ = c.Write(context.Background(), websocket.MessageBinary, b)
			time.Sleep(20 * time.Millisecond)
		}
	}
	send(0.3, 300)
	send(0, 500)
	f, _ := next(t, c, func(f Frame) bool { return f.Type == MsgCaption && f.Role == "candidate" && f.Final })
	if f.Text != "We moved to Postgres." {
		t.Fatalf("%+v", f)
	}
	next(t, c, func(f Frame) bool {
		return f.Type == MsgCaption && f.Role == "interviewer" && f.Final && strings.Contains(f.Text, "decide")
	})
	b, _ := json.Marshal(Frame{Type: MsgEnd})
	_ = c.Write(context.Background(), websocket.MessageText, b)
	next(t, c, func(f Frame) bool { return f.Type == MsgEnded && f.Reason == "user" })
	st.mu.Lock()
	defer st.mu.Unlock()
	if len(st.turns) != 3 {
		t.Errorf("stored %d turns", len(st.turns))
	}
}

func TestWSQueueWhenFull(t *testing.T) {
	_, _, url := testServer(t, 1)
	a, _ := dial(t, url, "https://app.example.com")
	hello(t, a, "good")
	next(t, a, func(f Frame) bool { return f.Type == MsgReady })
	b, _ := dial(t, url, "https://app.example.com")
	hello(t, b, "other")
	f, _ := next(t, b, func(f Frame) bool { return f.Type == MsgState && f.Value == "queued" })
	if f.Position != 1 {
		t.Errorf("position %d", f.Position)
	}
	end, _ := json.Marshal(Frame{Type: MsgEnd})
	_ = a.Write(context.Background(), websocket.MessageText, end)
	next(t, b, func(f Frame) bool { return f.Type == MsgReady }) // the freed slot goes to the one waiting
}

func TestHealthz(t *testing.T) {
	s, _, url := testServer(t, 2)
	base := "http" + strings.TrimPrefix(strings.TrimSuffix(url, "/ws"), "ws")
	get := func(path string) (int, map[string]any) {
		res, err := http.Get(base + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var m map[string]any
		_ = json.NewDecoder(res.Body).Decode(&m)
		return res.StatusCode, m
	}
	code, m := get("/healthz")
	if code != 200 || m["status"] != "ok" || m["max_calls"] != float64(2) || m["models"] != "loaded" {
		t.Fatalf("%d %v", code, m)
	}
	if code, m = get("/healthz?deep=1"); code != 200 || m["selftest"] != "ok" {
		t.Fatalf("%d %v", code, m)
	}
	s.Engines.STT = failingSTT{}
	s.deep = deepCache{} // forget the cached result
	if code, m = get("/healthz?deep=1"); code != 503 || m["selftest"] != "failed" || m["failed_stage"] != "stt" {
		t.Fatalf("%d %v", code, m)
	}
	if _, ok := m["ticket"]; ok {
		t.Error("health must not expose anything about calls")
	}
}

type failingSTT struct{}

func (failingSTT) Transcribe(context.Context, []float32) (string, error) {
	return "", errors.New("down")
}

// A browser that vanishes while audio is still arriving must not crash the service (found by running the real flow in a browser).
func TestWSAbruptCloseWhileStreamingAudio(t *testing.T) {
	_, _, url := testServer(t, 2)
	for i := 0; i < 5; i++ {
		c, _ := dial(t, url, "https://app.example.com")
		b, _ := json.Marshal(Frame{Type: MsgHello, Ticket: []string{"good", "other"}[i%2], SampleRate: 16000})
		if i >= 2 { // tickets are single use: later rounds just exercise the hello path
			b, _ = json.Marshal(Frame{Type: MsgHello, Ticket: "none", SampleRate: 16000})
		}
		_ = c.Write(context.Background(), websocket.MessageText, b)
		go func() {
			for j := 0; j < 50; j++ {
				if c.Write(context.Background(), websocket.MessageBinary, make([]byte, 640)) != nil {
					return
				}
			}
		}()
		time.Sleep(50 * time.Millisecond)
		c.CloseNow()
	}
	time.Sleep(300 * time.Millisecond)
	res, err := http.Get(strings.Replace(strings.TrimSuffix(url, "/ws"), "ws://", "http://", 1) + "/healthz")
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("the service is not healthy after abrupt closes: %v", err)
	}
	res.Body.Close()
}

// The browser keeps sending microphone audio while the interview closes: nothing may send on a closed channel.
func TestWSEndWhileAudioStillArriving(t *testing.T) {
	_, _, url := testServer(t, 1)
	c, _ := dial(t, url, "https://app.example.com")
	b, _ := json.Marshal(Frame{Type: MsgHello, Ticket: "good", SampleRate: 48000}) // a browser's rate: audio goes through ffmpeg
	_ = c.Write(context.Background(), websocket.MessageText, b)
	next(t, c, func(f Frame) bool { return f.Type == MsgReady })
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for {
			select {
			case <-stop:
				return
			default:
			}
			if c.Write(context.Background(), websocket.MessageBinary, make([]byte, 1920)) != nil {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	end, _ := json.Marshal(Frame{Type: MsgEnd})
	_ = c.Write(context.Background(), websocket.MessageText, end)
	next(t, c, func(f Frame) bool { return f.Type == MsgEnded })
	time.Sleep(500 * time.Millisecond) // the server closes while audio is still coming in
}
