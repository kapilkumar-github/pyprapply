package voice

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"pypr/backend/internal/interview"
)

// Engines are the models behind a call. NewVAD makes one detector for each call; the rest are shared.
type Engines struct {
	NewVAD func() VAD
	STT    Transcriber
	TTS    Synthesizer
	LLM    Conductor
	Name   string // "fake" or "sherpa-cpu" / "sherpa-cuda", shown on /healthz
}

// Server accepts the live calls (PRD section 6.4).
type Server struct {
	Store   CallStore
	Engines Engines
	Log     *slog.Logger
	Timing  Timing
	// Origins are the web addresses allowed to open a call, for example "www.example.com". Empty allows only the same host.
	Origins []string
	// MaxCalls is how many calls run at once. Others wait in line.
	MaxCalls int
	Version  string

	once    sync.Once
	slots   chan struct{}
	active  atomic.Int32
	waiting atomic.Int32
	deep    deepCache
	closeMu sync.Mutex
	closeAu []int16 // the demo's closing line, made once
}

func (s *Server) init() {
	s.once.Do(func() {
		if s.MaxCalls < 1 {
			s.MaxCalls = 1
		}
		s.slots = make(chan struct{}, s.MaxCalls)
		if s.Log == nil {
			s.Log = slog.New(slog.DiscardHandler)
		}
		if s.Timing.Tick == 0 {
			s.Timing = DefaultTiming()
		}
	})
}

// Handler serves /ws (the call) and /healthz.
func (s *Server) Handler() http.Handler {
	s.init()
	mux := http.NewServeMux()
	mux.HandleFunc("/ws", s.serveWS)
	mux.HandleFunc("/healthz", s.healthz)
	return mux
}

// wsSender writes from one goroutine, so many parts of a call can send safely, and a client that can't keep up is dropped.
type wsSender struct {
	q      chan func(ctx context.Context) error
	cancel context.CancelFunc
	closed atomic.Bool
}

var errSlow = errors.New("client is not keeping up")

func (w *wsSender) enqueue(f func(ctx context.Context) error) error {
	if w.closed.Load() {
		return errors.New("closed")
	}
	select {
	case w.q <- f:
		return nil
	default:
		w.closed.Store(true)
		w.cancel()
		return errSlow
	}
}

type connSender struct {
	wsSender
	conn *websocket.Conn
}

func (c *connSender) Send(f Frame) error {
	b, _ := json.Marshal(f)
	return c.enqueue(func(ctx context.Context) error { return c.conn.Write(ctx, websocket.MessageText, b) })
}

func (c *connSender) SendAudio(turn int, pcm []int16) error {
	b := make([]byte, 4+2*len(pcm))
	binary.BigEndian.PutUint32(b, uint32(turn))
	for i, v := range pcm {
		binary.LittleEndian.PutUint16(b[4+2*i:], uint16(v))
	}
	return c.enqueue(func(ctx context.Context) error { return c.conn.Write(ctx, websocket.MessageBinary, b) })
}

func (c *connSender) run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case f := <-c.q:
			wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			err := f(wctx)
			cancel()
			if err != nil {
				c.cancel()
				return
			}
		}
	}
}

func (s *Server) originPatterns() []string {
	var out []string
	for _, o := range s.Origins {
		if u, err := url.Parse(o); err == nil && u.Host != "" {
			o = u.Host
		}
		out = append(out, o)
	}
	return out
}

func (s *Server) serveWS(w http.ResponseWriter, r *http.Request) {
	s.init()
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: s.originPatterns()})
	if err != nil {
		return // Accept has already answered, including a refusal for an unknown origin
	}
	defer conn.CloseNow()
	conn.SetReadLimit(MaxFrameBytes)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	// Nothing but a valid ticket is accepted, and only within a few seconds.
	hctx, hcancel := context.WithTimeout(ctx, HelloTimeout*time.Second)
	kind, data, err := conn.Read(hctx)
	hcancel()
	var hello Frame
	if err != nil || kind != websocket.MessageText || json.Unmarshal(data, &hello) != nil || hello.Type != MsgHello ||
		hello.Ticket == "" || hello.SampleRate < 8000 || hello.SampleRate > 48000 {
		conn.Close(websocket.StatusPolicyViolation, "hello required")
		return
	}
	red, err := s.Store.RedeemTicket(ctx, hello.Ticket)
	if err != nil {
		writeError(ctx, conn, "bad_ticket", "This link has expired. Go back and click Start again.", false)
		conn.Close(websocket.StatusPolicyViolation, "bad ticket")
		return
	}
	call, err := s.Store.LoadCall(ctx, red.UserID, red.SessionID)
	if errors.Is(err, interview.ErrExpired) {
		writeError(ctx, conn, "demo_over", "The demo is over. Thanks for trying it.", false)
		conn.Close(websocket.StatusPolicyViolation, "demo over")
		return
	}
	if err != nil {
		writeError(ctx, conn, "not_available", "This interview can't be started.", false)
		conn.Close(websocket.StatusPolicyViolation, "not available")
		return
	}

	sender := &connSender{wsSender: wsSender{q: make(chan func(context.Context) error, 512), cancel: cancel}, conn: conn}
	go sender.run(ctx)
	inbound := make(chan Inbound, 256)
	queued := &atomic.Bool{}
	queued.Store(true)
	rs, err := NewResampler(ctx, hello.SampleRate)
	if err != nil {
		s.Log.Error("resampler", "err", err)
		_ = sender.Send(Frame{Type: MsgError, Code: "audio_unavailable", Message: "Audio isn't available right now.", Retryable: true})
		time.Sleep(200 * time.Millisecond)
		conn.Close(websocket.StatusInternalError, "audio")
		return
	}
	defer rs.Close()
	go s.readLoop(ctx, cancel, conn, rs, inbound, queued)
	go func() { // converted audio into the session
		for pcm := range rs.Out() {
			select {
			case inbound <- Inbound{PCM: pcm}:
			default: // the call is behind: drop audio, never block
			}
		}
	}()

	if !s.waitForSlot(ctx, sender) {
		return
	}
	s.active.Add(1)
	queued.Store(false)

	deps := Deps{NewVAD: s.Engines.NewVAD, STT: s.Engines.STT, TTS: s.Engines.TTS, LLM: s.Engines.LLM, Persist: persistFor{s.Store, red.UserID, red.SessionID}, Log: s.Log, Closing: s.closing}
	reason := NewSession(call, inbound, sender, deps, s.Timing).Run(ctx)
	// The slot is free as soon as the call is over, not when the browser finishes closing the socket.
	<-s.slots
	s.active.Add(-1)
	s.Log.Info("call ended", "interview", red.SessionID, "reason", reason)
	// Let queued messages (the closing audio, "ended") go out before the socket closes.
	for i := 0; i < 50 && len(sender.q) > 0; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if reason == "disconnected" {
		return
	}
	conn.Close(websocket.StatusNormalClosure, reason)
}

// waitForSlot waits in line for a free call slot, telling the browser its place. It returns false if the client left.
func (s *Server) waitForSlot(ctx context.Context, send Sender) bool {
	select {
	case s.slots <- struct{}{}:
		return true
	default:
	}
	s.waiting.Add(1)
	defer s.waiting.Add(-1)
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	_ = send.Send(Frame{Type: MsgState, Value: "queued", Position: int(s.waiting.Load())})
	for {
		select {
		case <-ctx.Done():
			return false
		case s.slots <- struct{}{}:
			return true
		case <-t.C:
			_ = send.Send(Frame{Type: MsgState, Value: "queued", Position: int(s.waiting.Load())})
		}
	}
}

// readLoop turns WebSocket messages into session input. While the call waits in line, audio is dropped.
func (s *Server) readLoop(ctx context.Context, cancel context.CancelFunc, conn *websocket.Conn, rs Resampler, in chan<- Inbound, queued *atomic.Bool) {
	defer cancel() // the session notices through the context; the channel is never closed, because two goroutines send on it
	for {
		kind, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		switch kind {
		case websocket.MessageBinary:
			if len(data) > 64<<10 {
				return // audio frames are small; a big one is not audio
			}
			if queued.Load() || len(data) < 2 || len(data)%2 != 0 {
				continue
			}
			pcm := make([]int16, len(data)/2)
			for i := range pcm {
				pcm[i] = int16(binary.LittleEndian.Uint16(data[2*i:]))
			}
			if err := rs.Write(pcm); err != nil {
				return
			}
		case websocket.MessageText:
			var f Frame
			if json.Unmarshal(data, &f) != nil || f.Type == MsgHello {
				continue
			}
			select {
			case in <- Inbound{Frame: &f}:
			case <-ctx.Done():
				return
			}
		}
	}
}

func writeError(ctx context.Context, conn *websocket.Conn, code, msg string, retry bool) {
	b, _ := json.Marshal(Frame{Type: MsgError, Code: code, Message: msg, Retryable: retry})
	wctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	_ = conn.Write(wctx, websocket.MessageText, b)
}

// deepCache keeps the last self-test for a minute, so frequent health checks don't use the models.
type deepCache struct {
	mu   sync.Mutex
	at   time.Time
	ok   bool
	step string
}

func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	s.init()
	out := map[string]any{"status": "ok", "calls": s.active.Load(), "waiting": s.waiting.Load(), "max_calls": s.MaxCalls, "models": "loaded",
		"engine": s.Engines.Name, "version": s.Version}
	if r.URL.Query().Get("deep") == "1" {
		ok, step := s.selftest(r.Context())
		if ok {
			out["selftest"] = "ok"
		} else {
			out["selftest"], out["failed_stage"], out["status"] = "failed", step, "degraded"
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if out["status"] != "ok" {
		w.WriteHeader(http.StatusServiceUnavailable)
	}
	_ = json.NewEncoder(w).Encode(out)
}

// selftest speaks a short sentence, transcribes it, and checks that something came back. Cached for a minute.
func (s *Server) selftest(ctx context.Context) (bool, string) {
	s.deep.mu.Lock()
	defer s.deep.mu.Unlock()
	if time.Since(s.deep.at) < time.Minute && !s.deep.at.IsZero() {
		return s.deep.ok, s.deep.step
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	ok, step := true, ""
	var audio []int16
	if err := s.Engines.TTS.Speak(ctx, "Testing one two three.", func(p []int16) error { audio = append(audio, p...); return nil }); err != nil || len(audio) == 0 {
		ok, step = false, "tts"
	} else if text, err := s.Engines.STT.Transcribe(ctx, resample16k(audio, s.Engines.TTS.SampleRate())); err != nil || strings.TrimSpace(text) == "" {
		ok, step = false, "stt"
	}
	s.deep.at, s.deep.ok, s.deep.step = time.Now(), ok, step
	return ok, step
}

// resample16k converts speech to 16 kHz for the self-test with plain linear interpolation. It is only used to check the pipeline.
func resample16k(in []int16, rate int) []float32 {
	if rate == 16000 {
		out := make([]float32, len(in))
		for i, v := range in {
			out[i] = float32(v) / 32768
		}
		return out
	}
	n := len(in) * 16000 / rate
	out := make([]float32, n)
	for i := range out {
		pos := float64(i) * float64(rate) / 16000
		j := int(pos)
		if j+1 >= len(in) {
			out[i] = float32(in[len(in)-1]) / 32768
			continue
		}
		frac := float32(pos - float64(j))
		out[i] = (float32(in[j])*(1-frac) + float32(in[j+1])*frac) / 32768
	}
	return out
}

var _ CallStore = (*interview.Store)(nil)

// closing gives the audio of a demo's closing line. It is made once, as the service starts (WarmDemo), because speech is slow on this
// machine; if a demo comes first it is made then.
func (s *Server) closing(ctx context.Context) ([]int16, error) {
	s.closeMu.Lock()
	defer s.closeMu.Unlock()
	if len(s.closeAu) > 0 {
		return s.closeAu, nil
	}
	var audio []int16
	if err := s.Engines.TTS.Speak(ctx, interview.DemoClosingLine, func(p []int16) error { audio = append(audio, p...); return nil }); err != nil {
		return nil, err
	}
	s.closeAu = audio
	return audio, nil
}

// WarmDemo makes the demo's closing line ahead of time. Run it in the background when the service starts.
func (s *Server) WarmDemo(ctx context.Context) {
	s.init()
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if _, err := s.closing(ctx); err != nil {
		s.Log.Warn("demo closing line not made ahead of time", "err", err)
	}
}
