package voice

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"strings"
	"sync"
	"time"

	"pypr/backend/internal/interview"
)

// Inbound is one thing from the browser: a control message or a chunk of audio already converted to 16 kHz mono.
type Inbound struct {
	Frame *Frame
	PCM   []float32
}

// Sender delivers to the browser. Implementations must not block for long; a client too slow to follow is dropped.
type Sender interface {
	Send(Frame) error
	SendAudio(turn int, pcm []int16) error
}

// Persist stores what happens in the call. The session never waits on it in the audio path.
type Persist interface {
	AppendTurn(ctx context.Context, t interview.Turn) error
	SaveArtifact(ctx context.Context, tool string, version int, content json.RawMessage) error
	AppendEvents(ctx context.Context, e []interview.Event) error
	SaveUsed(ctx context.Context, seconds int) error
	AddUsage(ctx context.Context, model string, promptTokens, completionTokens int, costUSD float64, durationMS int) error
	// Runs are the code runs the API recorded, from its own judge. The browser can't write them.
	Runs(ctx context.Context) ([]interview.Run, error)
	EndCall(ctx context.Context, seconds int, reason string) error
}

// Deps are the engines a call uses.
type Deps struct {
	NewVAD  func() VAD
	STT     Transcriber
	TTS     Synthesizer
	LLM     Conductor
	Persist Persist
	Log     *slog.Logger
	// Closing gives the audio of a demo's closing line, made ahead of time. A demo without it ends without a spoken closing.
	Closing func(ctx context.Context) ([]int16, error)
}

// Timing can be shortened in tests.
type Timing struct {
	EndWait, EndWaitLong time.Duration // silence before an answer counts as finished
	BargeIn              time.Duration // speech needed during a reply to interrupt it
	BargeThreshold       float64       // loudness (RMS) that counts as speech for interrupting
	Hold                 time.Duration // "give me a moment"
	Tick, SaveEvery      time.Duration
	ClosingGrace         time.Duration // longest the closing line may take
	ToolQuiet            time.Duration // a pause in typing or drawing shorter than this isn't the end of an answer
	RunPoll              time.Duration // how often to look for new code runs
	Nudge, NudgeGap      time.Duration // quiet for this long gets one gentle prompt; at least this long before the next
	LimitGrace           time.Duration // longest a reply that is being spoken may run past the time limit
	DemoClose            time.Duration // a demo says its closing line this long before its end
}

func DefaultTiming() Timing {
	return Timing{EndWait: DefaultEndWait, EndWaitLong: DefaultEndWaitLong, BargeIn: 250 * time.Millisecond, BargeThreshold: 0.03,
		Hold: 60 * time.Second, Tick: time.Second, SaveEvery: 15 * time.Second, ClosingGrace: 20 * time.Second, LimitGrace: 8 * time.Second,
		RunPoll: 2 * time.Second, ToolQuiet: 4 * time.Second, Nudge: 90 * time.Second, NudgeGap: 2 * time.Minute, DemoClose: interview.DemoCloseAt}
}

type phase int

const (
	listening phase = iota
	thinking
	speaking
	closing
)

// workState is one tool's latest content. Only the latest version is kept, so a long session doesn't fill the prompt with old copies.
type workState struct {
	version, sent int
	text          string
	findings      []interview.Finding
}

type segJob struct {
	id    int
	pcm   []float32
	start int
}

type sttResult struct {
	id   int
	text string
	err  error
}

type replyResult struct {
	silent      bool
	turn        int
	spoken      string
	interrupted bool
	err         error
	opening     bool
}

// Session is one live interview call. Run drives it until it ends.
type Session struct {
	call interview.Call
	in   <-chan Inbound
	out  Sender
	d    Deps
	t    Timing

	limit, used0 time.Duration
	began        time.Time

	phase     phase
	muted     bool
	holdUntil time.Time
	answer    []string // transcribed pieces of the current answer
	pending   int      // segments waiting for the transcriber
	turn      int      // interviewer turn number; also the seq of audio frames
	seq       int      // turn sequence for storage, shared by both roles
	history   []Msg
	loud      time.Duration
	chunkDur  time.Duration

	vad       VAD
	segs      chan segJob
	results   chan sttResult
	replies   chan replyResult
	speakNow  chan int // the first audio of a reply is on its way: the turn number
	cancelRep context.CancelFunc
	replyTurn int
	endTimer  *time.Timer
	works     map[string]*workState // the latest content of each tool, as text for the interviewer
	toolInUse string
	lastHeard time.Time // the last sign of the candidate: speech, typing, drawing
	lastNudge time.Time
	lastEdit  time.Time
	nudgeNext bool
	runsCh    chan []interview.Run
	seenRuns  int
	runNext   bool
	useMu     sync.Mutex
	tokensIn  int // language model tokens used so far in this interview (PRD section 9.2 caps them)
	tokensOut int
	sentMu    sync.Mutex
	sent      []string // phrases of the current reply that have been sent to the speaker
	curText   string   // the phrase being spoken now
	curSamps  int      // audio samples of it sent so far
	doneAsked bool     // "I'm done" arrived before the transcript did

	evMu     sync.Mutex // events are recorded from several goroutines
	events   []interview.Event
	evSeq    int
	pqMu     sync.RWMutex // guards closing persistQ: goroutines still finishing a reply may try to store after the call ends
	pqClosed bool
	persistQ chan func(context.Context)
	persistW sync.WaitGroup
	notices  map[string]bool
	recorded bool      // the running reply was already stored (it was interrupted)
	limitAt  time.Time // set when the time limit is reached while the interviewer is talking: the end of the grace period
	// A demo ends at a fixed time. closed is set when its closing line has been sent; the call then ends when that audio has played.
	closed   bool
	closingC chan []int16
}

func NewSession(call interview.Call, in <-chan Inbound, out Sender, d Deps, t Timing) *Session {
	return &Session{call: call, in: in, out: out, d: d, t: t,
		limit:   time.Duration(call.LimitSeconds) * time.Second,
		used0:   time.Duration(call.UsedSeconds) * time.Second,
		segs:    make(chan segJob, 16),
		results: make(chan sttResult, 16),
		replies: make(chan replyResult, 4), speakNow: make(chan int, 4),
		works: map[string]*workState{}, runsCh: make(chan []interview.Run, 4), notices: map[string]bool{}, persistQ: make(chan func(context.Context), 512)}
}

// tokenCaps are the hidden limits for this interview: per minute of its length (PRD section 9.2).
func (s *Session) tokenCaps() (in, out int) {
	return s.call.ChosenMinutes * 23000, s.call.ChosenMinutes * 700
}

// tokenUse says how much of the token cap is used, as a fraction of the nearer limit.
func (s *Session) tokenUse() float64 {
	in, out := s.tokenCaps()
	s.useMu.Lock()
	defer s.useMu.Unlock()
	return max(float64(s.tokensIn)/float64(in), float64(s.tokensOut)/float64(out))
}

// demo is true for the public demo, which runs on a fixed deadline set by its first ticket instead of on time spent connected.
func (s *Session) demo() bool { return s.call.Demo && !s.call.Deadline.IsZero() }

func (s *Session) elapsed() time.Duration {
	if s.demo() {
		return min(max(s.limit-time.Until(s.call.Deadline), 0), s.limit)
	}
	return s.used0 + time.Since(s.began)
}
func (s *Session) remaining() time.Duration {
	if s.demo() {
		return time.Until(s.call.Deadline)
	}
	return s.limit - s.elapsed()
}
func (s *Session) ms() int { return int(time.Since(s.began).Milliseconds()) }

func (s *Session) log() *slog.Logger {
	if s.d.Log != nil {
		return s.d.Log
	}
	return slog.New(slog.DiscardHandler)
}

// Run drives the call and returns why it ended: time, user, or disconnected. A disconnect leaves the interview resumable.
func (s *Session) Run(ctx context.Context) string {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	s.began = time.Now()
	s.lastHeard = s.began
	s.vad = s.d.NewVAD()
	s.endTimer = time.NewTimer(time.Hour)
	s.endTimer.Stop()
	s.startWorkers(ctx)

	parts := make([]PartInfo, 0, len(s.call.Plan.Parts))
	for _, p := range s.call.Plan.Parts {
		parts = append(parts, PartInfo{Name: p.Name, Minutes: p.Minutes})
	}
	round, _ := interview.Lookup(s.call.Round)
	if s.send(Frame{Type: MsgReady, SampleRate: s.d.TTS.SampleRate(), LimitMS: s.limit.Milliseconds(), RemainingMS: s.remaining().Milliseconds(),
		Round: round.Name, Interviewer: round.Interviewer, Parts: parts, Resumed: s.call.UsedSeconds > 0}) != nil {
		return "disconnected"
	}
	s.event("call_start", nil)
	s.openingReply(ctx)

	tick, save := time.NewTicker(s.t.Tick), time.NewTicker(s.t.SaveEvery)
	defer tick.Stop()
	defer save.Stop()
	// A demo has two clocks of its own: the closing line, and the hard end, which comes whatever is happening.
	var closeC, stopC <-chan time.Time
	var closeAt <-chan time.Time
	if s.demo() {
		// The closing line is fetched now, ahead of when it is needed. It is normally ready at once (it is made as the service starts).
		s.closingC = make(chan []int16, 1)
		go func() {
			var pcm []int16
			if s.d.Closing != nil {
				pcm, _ = s.d.Closing(ctx)
			}
			s.closingC <- pcm
		}()
		stop := time.NewTimer(max(s.remaining(), 0))
		defer stop.Stop()
		stopC = stop.C
		cl := time.NewTimer(max(s.remaining()-s.t.DemoClose, 0))
		defer cl.Stop()
		closeC = cl.C
	}
	reason := "disconnected"
loop:
	for {
		select {
		case <-ctx.Done():
			break loop
		case <-stopC:
			reason = "time"
			break loop
		case <-closeC:
			closeC = nil
			closeAt = s.demoClose(ctx)
		case <-closeAt:
			reason = "time"
			break loop
		case m, ok := <-s.in:
			if !ok {
				break loop
			}
			if r := s.handle(ctx, m); r != "" {
				reason = r
				break loop
			}
		case r := <-s.results:
			s.transcribed(ctx, r)
		case runs := <-s.runsCh:
			s.onRuns(ctx, runs)
		case t := <-s.speakNow:
			if t == s.replyTurn && s.phase == thinking {
				s.setPhase(speaking)
			}
		case r := <-s.replies:
			if r2 := s.replyFinished(ctx, r); r2 != "" {
				reason = r2
				break loop
			}
		case <-s.endTimer.C:
			s.maybeFinalize(ctx)
		case <-tick.C:
			if r := s.onTick(ctx); r != "" {
				reason = r
				break loop
			}
		case <-save.C:
			s.flush()
		}
	}
	return s.finish(ctx, reason)
}

func (s *Session) startWorkers(ctx context.Context) {
	// One transcription worker keeps segments in order and limits the load a single call puts on the engine.
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case j := <-s.segs:
				s.event("stt_start", map[string]any{"samples": len(j.pcm)})
				t0 := time.Now()
				text, err := s.d.STT.Transcribe(ctx, j.pcm)
				s.event("stt_done", map[string]any{"ms": time.Since(t0).Milliseconds(), "chars": len(text)})
				select {
				case s.results <- sttResult{j.id, strings.TrimSpace(text), err}:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	if s.call.Round == "dsa" || s.call.Round == "machine_coding" {
		go func() { // watches for code the person ran: what the interviewer is told comes from the API's judge, never from the browser
			poll := s.t.RunPoll
			if poll <= 0 {
				poll = 2 * time.Second
			}
			t := time.NewTicker(poll)
			defer t.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-t.C:
					qctx, cancel := context.WithTimeout(ctx, 2*time.Second)
					runs, err := s.d.Persist.Runs(qctx)
					cancel()
					if err == nil {
						select {
						case s.runsCh <- runs:
						default:
						}
					}
				}
			}
		}()
	}
	s.persistW.Add(1)
	go func() { // stores in the background; the audio path never waits for the database
		defer s.persistW.Done()
		for f := range s.persistQ {
			pc, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			f(pc)
			cancel()
		}
	}()
}

func (s *Session) send(f Frame) error {
	if err := s.out.Send(f); err != nil {
		s.log().Debug("send failed", "err", err)
		return err
	}
	return nil
}

func (s *Session) setPhase(p phase) {
	s.phase = p
	name := map[phase]string{listening: "listening", thinking: "thinking", speaking: "speaking", closing: "thinking"}[p]
	_ = s.send(Frame{Type: MsgState, Value: name})
}

// event records something with a time, shows it in the engine room, and stores it later in a batch.
func (s *Session) event(kind string, data map[string]any) {
	raw, _ := json.Marshal(data)
	s.evMu.Lock()
	s.evSeq++
	e := interview.Event{Seq: s.evSeq, AtMS: s.ms(), Kind: kind, Data: raw}
	s.events = append(s.events, e)
	s.evMu.Unlock()
	_ = s.out.Send(Frame{Type: MsgEvent, At: int64(e.AtMS), Kind: kind, Data: raw})
}

func (s *Session) takeEvents() []interview.Event {
	s.evMu.Lock()
	defer s.evMu.Unlock()
	ev := s.events
	s.events = nil
	return ev
}

func (s *Session) flush() {
	ev := s.takeEvents()
	used := int(s.elapsed().Seconds())
	s.persistFn(false, func(c context.Context) {
		_ = s.d.Persist.AppendEvents(c, ev)
		_ = s.d.Persist.SaveUsed(c, used)
	})
}

// persistFn queues a write. Writes that must not be lost wait for room; the others are dropped when the queue is full.
func (s *Session) persistFn(critical bool, f func(context.Context)) {
	s.pqMu.RLock()
	defer s.pqMu.RUnlock()
	if s.pqClosed {
		return // the call is over; what comes late is dropped
	}
	if critical {
		s.persistQ <- f
		return
	}
	select {
	case s.persistQ <- f:
	default:
		s.log().Warn("persist queue full, dropped a write")
	}
}

func (s *Session) addTurn(role, text string, interrupted bool, startedMS int) {
	s.seq++
	t := interview.Turn{Seq: s.seq, Role: role, Text: text, StartedMS: startedMS, EndedMS: s.ms(), Interrupted: interrupted}
	s.persistFn(true, func(c context.Context) { _ = s.d.Persist.AppendTurn(c, t) })
}

func (s *Session) handle(ctx context.Context, m Inbound) string {
	if m.PCM != nil {
		s.audio(ctx, m.PCM)
		return ""
	}
	f := m.Frame
	if f == nil {
		return ""
	}
	switch f.Type {
	case MsgAnswerDone:
		// The last words may still be in the voice detector or the transcriber: collect them, then finish.
		for _, sg := range s.vad.Flush() {
			s.queue(sg)
		}
		if s.pending > 0 {
			s.doneAsked = true
		} else {
			s.finalize(ctx)
		}
	case MsgHold:
		s.holdUntil = time.Now().Add(s.t.Hold)
		s.event("hold", nil)
	case MsgText:
		text := strings.TrimSpace(f.Text)
		if text == "" || len(text) > MaxTextChars || s.phase == closing {
			return ""
		}
		if s.phase == speaking || s.phase == thinking {
			s.interrupt()
		}
		s.lastHeard = time.Now()
		s.answer = append(s.answer, text)
		s.finalize(ctx)
	case MsgMute:
		s.muted = f.On
	case MsgEnd:
		return "user"
	case MsgArtifact:
		s.onArtifact(f)
	case MsgTool:
		switch f.Name {
		case "conversation", "notes", "code", "board", "engine":
			s.toolInUse = f.Name
		}
		s.event("tool", map[string]any{"name": f.Name})
	case MsgPlayed:
		s.event("playback", map[string]any{"turn": f.Turn, "ms": f.MS})
	case MsgPing:
		_ = s.send(Frame{Type: MsgPong})
	}
	return ""
}

// onArtifact takes a snapshot of a tool. The browser is never trusted: a board is validated and cleaned before it is stored, and code is cut to a size the
// interviewer can read.
func (s *Session) onArtifact(f *Frame) {
	if s.call.Demo && f.Tool != "notes" {
		return // the demo has no code or whiteboard tool
	}
	limit := MaxArtifactJSON
	if f.Tool == "board" {
		limit = interview.MaxSceneBytes
	}
	if f.Version <= 0 || len(f.Content) == 0 || len(f.Content) > limit {
		return
	}
	var text string
	var findings []interview.Finding
	content := f.Content
	switch f.Tool {
	case "notes":
		text = interview.PlainText(content)
	case "code":
		var c struct{ Language, Source string }
		if json.Unmarshal(content, &c) != nil {
			return
		}
		text = numbered(c.Language, c.Source)
	case "board":
		clean, err := interview.SanitizeScene(content)
		if err == nil {
			var b interview.Board
			if b, err = interview.ParseBoard(clean); err == nil {
				content, text, findings = clean, b.Text(), interview.Check(b, s.call.Round, s.call.Question)
			}
		}
		if err != nil {
			_ = s.send(Frame{Type: MsgError, Code: "board_rejected", Message: "The whiteboard couldn't be saved: it is too large or not readable.", Retryable: true})
			return
		}
	default:
		return
	}
	prev := s.works[f.Tool]
	if prev != nil && f.Version <= prev.version {
		return // an old snapshot never replaces a newer one
	}
	w := &workState{version: f.Version, text: text, findings: findings}
	if prev != nil {
		w.sent = prev.sent
	}
	s.works[f.Tool] = w
	now := time.Now()
	s.lastHeard, s.lastEdit = now, now
	tool, v := f.Tool, f.Version
	s.persistFn(true, func(c context.Context) { _ = s.d.Persist.SaveArtifact(c, tool, v, content) })
	_ = s.send(Frame{Type: MsgSaved, Tool: tool, Version: v})
	s.armEnd() // working at the tool is not the end of an answer
}

// onRuns takes the newest runs. A new one is shown to the interviewer with the next reply, and if the candidate isn't in the middle of saying
// something, the interviewer says a word about it now (PRD section 5.4).
func (s *Session) onRuns(ctx context.Context, runs []interview.Run) {
	if len(runs) <= s.seenRuns {
		return
	}
	s.seenRuns = len(runs)
	last := runs[len(runs)-1]
	best := interview.Summarize(runs, 0, 0)
	text := last.Summary + fmt.Sprintf("\nIn all: %d run(s), %d submit(s).", best.Runs, best.Submits)
	version := len(runs)
	prev := s.works["tests"]
	s.works["tests"] = &workState{version: version, text: text}
	if prev != nil {
		s.works["tests"].sent = prev.sent
	}
	s.event("code_run", map[string]any{"passed": last.Passed, "total": last.Total, "submitted": last.Submitted, "stage": last.Stage})
	s.lastHeard = time.Now()
	if s.phase == listening && len(s.answer) == 0 && s.pending == 0 && !s.vad.IsSpeech() && !s.muted && s.remaining() > time.Minute {
		s.runNext = true
		s.startReply(ctx, false)
	}
}

// numbered is code as the interviewer reads it: the language, then each line with its number, cut at 12 KB.
func numbered(lang, src string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Language: %s\n", lang)
	for i, line := range strings.Split(src, "\n") {
		fmt.Fprintf(&b, "%3d  %s\n", i+1, line)
		if b.Len() > 12<<10 {
			b.WriteString("[code cut]\n")
			break
		}
	}
	return b.String()
}

// workBlock is the part of the instructions that shows the tools, and marks what has now been seen.
func (s *Session) workBlock() string {
	var items []Work
	changed := map[string]bool{}
	for _, tool := range []string{"board", "code", "tests", "notes"} {
		if w := s.works[tool]; w != nil {
			items = append(items, Work{Tool: tool, Version: w.version, Text: w.text, Findings: w.findings})
			changed[tool] = w.version > w.sent
		}
	}
	block := WorkBlock(items, changed, s.toolInUse)
	for _, w := range s.works {
		w.sent = w.version
	}
	return block
}

func rmsDur(n int) time.Duration { return time.Duration(n) * time.Second / vadRate }

// audio feeds the voice detector and watches for the candidate talking over the interviewer.
func (s *Session) audio(ctx context.Context, pcm []float32) {
	if s.muted || s.phase == closing {
		return
	}
	d := rmsDur(len(pcm))
	if s.phase == speaking {
		if rms(pcm) > s.t.BargeThreshold {
			s.loud += d
			if s.loud >= s.t.BargeIn {
				s.event("barge_in", nil)
				s.interrupt()
			}
		} else {
			s.loud = 0
		}
	} else {
		s.loud = 0
	}
	wasSpeech := s.vad.IsSpeech()
	segs := s.vad.Accept(pcm)
	if s.vad.IsSpeech() && !wasSpeech {
		s.event("speech_start", nil)
		s.lastHeard = time.Now()
		s.endTimer.Stop() // they are talking again
	}
	for _, sg := range segs {
		s.queue(sg)
	}
}

func (s *Session) queue(sg Segment) {
	if len(sg.Samples) < vadRate/4 { // under a quarter of a second is a click or a cough, not an answer
		return
	}
	s.event("speech_end", map[string]any{"ms": len(sg.Samples) * 1000 / vadRate})
	select {
	case s.segs <- segJob{id: s.pending, pcm: sg.Samples, start: sg.StartMS}:
		s.pending++
	default:
		s.log().Warn("transcription queue full, dropped a segment")
	}
}

func (s *Session) transcribed(ctx context.Context, r sttResult) {
	s.pending--
	if r.err != nil {
		s.event("error", map[string]any{"stage": "stt"})
		_ = s.send(Frame{Type: MsgError, Code: "stt_failed", Message: "I didn't catch that. Please say it again.", Retryable: true})
	} else if r.text != "" {
		s.lastHeard = time.Now()
		s.answer = append(s.answer, r.text)
		_ = s.send(Frame{Type: MsgCaption, Role: "candidate", Turn: s.seq + 1, Text: strings.Join(s.answer, " "), Final: false})
		if s.phase == speaking {
			s.interrupt() // speech got through that the energy check missed
		}
	}
	if s.doneAsked && s.pending == 0 {
		s.doneAsked = false
		s.finalize(ctx)
		return
	}
	s.armEnd()
}

// armEnd starts the silence timer that decides the answer is finished.
func (s *Session) armEnd() {
	if len(s.answer) == 0 || s.phase == closing {
		return
	}
	wait := EndWait(strings.Join(s.answer, " "), s.t.EndWait, s.t.EndWaitLong)
	// While someone types or draws, a pause isn't the end of what they are saying (PRD section 5.4).
	if left := s.t.ToolQuiet - time.Since(s.lastHeardEdit()); left > wait {
		wait = left
	}
	if until := time.Until(s.holdUntil); until > wait {
		wait = until
	}
	s.endTimer.Reset(wait)
}

// lastHeardEdit is when a tool was last edited, or the zero time.
func (s *Session) lastHeardEdit() time.Time { return s.lastEdit }

func (s *Session) maybeFinalize(ctx context.Context) {
	if len(s.answer) == 0 {
		return
	}
	if s.pending > 0 || s.vad.IsSpeech() {
		return // more is coming; armEnd runs again when it lands
	}
	if time.Now().Before(s.holdUntil) {
		s.armEnd()
		return
	}
	s.finalize(ctx)
}

// finalize takes the answer as given and starts the interviewer's reply.
func (s *Session) finalize(ctx context.Context) {
	if len(s.answer) == 0 || s.phase == closing {
		return
	}
	s.endTimer.Stop()
	text := strings.Join(s.answer, " ")
	s.answer = nil
	s.event("turn_end", map[string]any{"chars": len(text)})
	s.history = append(s.history, Msg{Role: "user", Text: text})
	s.addTurn("candidate", text, false, s.ms())
	_ = s.send(Frame{Type: MsgCaption, Role: "candidate", Turn: s.seq, Text: text, Final: true})
	s.startReply(ctx, false)
}

func (s *Session) openingReply(ctx context.Context) { s.startReply(ctx, true) }

func (s *Session) startReply(ctx context.Context, opening bool) {
	s.setPhase(thinking)
	s.turn++
	turn := s.turn
	rctx, cancel := context.WithCancel(ctx)
	s.cancelRep, s.replyTurn, s.recorded = cancel, turn, false
	s.sentMu.Lock()
	s.sent = nil
	s.sentMu.Unlock()
	system := BuildSystem(s.call, s.elapsed(), s.limit, s.tokenUse() >= 0.9) + s.workBlock()
	if s.nudgeNext {
		system += NudgeLine
		s.nudgeNext = false
	}
	if s.runNext {
		system += RunLine
		s.runNext = false
	}
	in := TurnInput{System: system, History: append([]Msg(nil), s.history...), Opening: opening}
	if s.call.Demo {
		in.OpeningLine = interview.DemoOpeningLine
	}
	go s.runReply(rctx, turn, in, opening)
}

// runReply asks the model for the reply, cuts it into phrases, and speaks each one as soon as it is ready.
func (s *Session) runReply(ctx context.Context, turn int, in TurnInput, opening bool) {
	phrases := make(chan string, 16)
	var spoke sync.WaitGroup
	spoke.Add(1)
	firstAudio := true
	t0 := time.Now()
	go func() {
		defer spoke.Done()
		for p := range phrases {
			if ctx.Err() != nil {
				continue
			}
			// A tool suggestion is a hint to the screen, never speech. The person switches tools; the interviewer never does.
			p, tool, hint := StripMarkers(p)
			if tool != "" {
				_ = s.send(Frame{Type: MsgSuggestTool, Name: tool})
			}
			if hint {
				s.event("hint", nil) // counted for the report
			}
			if p == "" {
				continue
			}
			s.event("tts_start", map[string]any{"chars": len(p)})
			s.sentMu.Lock()
			s.curText, s.curSamps = p, 0
			s.sentMu.Unlock()
			err := s.d.TTS.Speak(ctx, p, func(pcm []int16) error {
				s.sentMu.Lock()
				s.curSamps += len(pcm)
				s.sentMu.Unlock()
				if firstAudio {
					firstAudio = false
					s.event("tts_first_audio", map[string]any{"sinceReplyMs": time.Since(t0).Milliseconds()})
					s.replySpeaking(turn)
				}
				return s.out.SendAudio(turn, pcm)
			})
			if err == nil && ctx.Err() == nil {
				s.sentMu.Lock()
				s.curText = ""
				s.sent = append(s.sent, p)
				all := strings.Join(s.sent, " ")
				s.sentMu.Unlock()
				_ = s.send(Frame{Type: MsgCaption, Role: "interviewer", Turn: turn, Text: all, Final: false})
			}
		}
	}()
	var sp Splitter
	s.event("llm_start", nil)
	gotFirst := false
	// The model may answer with exactly <silent/> to say nothing, for instance while the candidate is working. That has to be known before
	// any text reaches the voice, so the start of the reply is held until it can't be the marker.
	const silentMark = "<silent/>"
	var head strings.Builder
	decided, silent := false, false
	usage, err := s.d.LLM.Reply(ctx, in, func(text string) error {
		if !gotFirst {
			gotFirst = true
			s.event("llm_first_token", map[string]any{"ms": time.Since(t0).Milliseconds()})
		}
		if !decided {
			head.WriteString(text)
			h := strings.TrimLeft(head.String(), " \n")
			if len(h) < len(silentMark) && strings.HasPrefix(silentMark, h) {
				return ctx.Err() // might still be the marker
			}
			decided = true
			if strings.HasPrefix(h, silentMark) {
				silent = true
				return ctx.Err()
			}
			text = TrimLabel(head.String())
		} else if silent {
			return ctx.Err()
		}
		for _, p := range sp.Push(text) {
			phrases <- p
		}
		return ctx.Err()
	})
	if err == nil && !silent {
		if !decided && head.Len() > 0 { // a reply too short to be the marker
			for _, p := range sp.Push(TrimLabel(head.String())) {
				phrases <- p
			}
		}
		if rest := sp.Flush(); rest != "" {
			phrases <- rest
		}
	}
	close(phrases)
	spoke.Wait()
	s.event("llm_done", map[string]any{"model": usage.Model, "promptTokens": usage.PromptTokens, "completionTokens": usage.CompletionTokens, "cost": usage.Cost})
	s.useMu.Lock()
	s.tokensIn += usage.PromptTokens
	s.tokensOut += usage.CompletionTokens
	s.useMu.Unlock()
	if usage.PromptTokens+usage.CompletionTokens > 0 {
		ms := int(time.Since(t0).Milliseconds())
		s.persistFn(false, func(c context.Context) {
			_ = s.d.Persist.AddUsage(c, usage.Model, usage.PromptTokens, usage.CompletionTokens, usage.Cost, ms)
		})
	}
	s.sentMu.Lock()
	spoken := strings.Join(s.sent, " ")
	s.sentMu.Unlock()
	select {
	case s.replies <- replyResult{silent: silent, turn: turn, spoken: spoken, interrupted: ctx.Err() != nil, err: err, opening: opening}:
	case <-time.After(5 * time.Second):
	}
}

// heard is what the candidate has heard of the current reply: the finished phrases, and the part of the phrase being spoken that
// its audio covers (estimated at about 2.6 words a second, because the speaker's real position isn't known here).
func (s *Session) heard() string {
	s.sentMu.Lock()
	defer s.sentMu.Unlock()
	out := strings.Join(s.sent, " ")
	if s.curText != "" && s.curSamps > 0 {
		words := strings.Fields(s.curText)
		n := min(len(words), int(math.Ceil(float64(s.curSamps)/float64(s.d.TTS.SampleRate())*2.6)))
		if n > 0 {
			out = strings.TrimSpace(out + " " + strings.Join(words[:n], " "))
		}
	}
	return out
}

// replySpeaking runs on the speech goroutine when the first audio of a reply is ready.
func (s *Session) replySpeaking(turn int) {
	select {
	case s.speakNow <- turn:
	default:
	}
}

func (s *Session) interrupt() {
	if s.cancelRep == nil || (s.phase != speaking && s.phase != thinking) {
		return
	}
	s.cancelRep()
	s.cancelRep = nil
	s.loud = 0
	_ = s.send(Frame{Type: MsgStopPlayback, Turn: s.replyTurn})
	s.event("interrupted", map[string]any{"turn": s.replyTurn})
	// What was heard so far is what the interviewer said. Store it now, so what the candidate says next comes after it.
	spoken := s.heard()
	s.recorded = true
	if spoken != "" {
		s.history = append(s.history, Msg{Role: "assistant", Text: spoken})
		s.addTurn("interviewer", spoken, true, s.ms())
		_ = s.send(Frame{Type: MsgCaption, Role: "interviewer", Turn: s.replyTurn, Text: spoken, Final: true})
	}
	s.setPhase(listening)
}

// replyFinished records what the interviewer actually said (not what was planned) and hands the floor back.
func (s *Session) replyFinished(ctx context.Context, r replyResult) string {
	if r.turn != s.replyTurn {
		return ""
	}
	s.cancelRep = nil
	alreadyStored := s.recorded
	if r.silent && !alreadyStored && r.err == nil {
		// The interviewer chose to say nothing. Nothing is stored or shown; the floor is simply the candidate's.
		s.event("silent", nil)
		s.setPhase(listening)
		s.lastHeard = time.Now()
		return ""
	}
	if !alreadyStored {
		if r.err != nil && !r.interrupted {
			s.event("error", map[string]any{"stage": "llm"})
			_ = s.send(Frame{Type: MsgError, Code: "interviewer_unavailable", Message: "Something went wrong on my side. Say or type your answer again.", Retryable: true})
		}
		if r.spoken != "" {
			s.history = append(s.history, Msg{Role: "assistant", Text: r.spoken})
			s.addTurn("interviewer", r.spoken, r.interrupted, s.ms())
			_ = s.send(Frame{Type: MsgCaption, Role: "interviewer", Turn: r.turn, Text: r.spoken, Final: true})
		}
	}
	if !s.limitAt.IsZero() {
		return "time" // the interviewer finished the sentence it was on; now the closing line
	}
	if s.tokenUse() >= 1 {
		return "time" // the hidden cost cap is reached: close the interview cleanly instead of cutting off
	}
	if !alreadyStored && s.phase != closing {
		s.lastHeard = time.Now()
		s.setPhase(listening)
		s.armEnd() // they may have started answering while the interviewer was still talking
	}
	return ""
}

func (s *Session) onTick(ctx context.Context) string {
	rem := s.remaining()
	_ = s.send(Frame{Type: MsgTime, RemainingMS: max(rem.Milliseconds(), 0), Running: true})
	for _, n := range []struct {
		kind string
		at   time.Duration
	}{{"five_minutes", 5 * time.Minute}, {"one_minute", time.Minute}} {
		if rem <= n.at && !s.notices[n.kind] && s.limit > n.at*2 {
			s.notices[n.kind] = true
			_ = s.send(Frame{Type: MsgNotice, Kind: n.kind})
		}
	}
	if s.t.Nudge > 0 && s.phase == listening && len(s.answer) == 0 && s.pending == 0 && !s.vad.IsSpeech() && !s.muted &&
		time.Since(s.lastHeard) >= s.t.Nudge && time.Since(s.lastNudge) >= s.t.NudgeGap && rem > time.Minute {
		s.lastNudge, s.lastHeard = time.Now(), time.Now()
		s.nudgeNext = true
		s.event("nudge", nil)
		s.startReply(ctx, false)
	}
	if s.demo() && rem <= 0 {
		return "time" // a demo ends on the clock, whatever is happening
	}
	if rem <= 0 && s.phase != closing {
		// Nobody is cut off mid-sentence: if the interviewer is talking, let that reply end, for a few seconds at most.
		if s.phase != speaking {
			return "time"
		}
		if s.limitAt.IsZero() {
			s.limitAt = time.Now().Add(s.t.LimitGrace)
		}
		if time.Now().After(s.limitAt) {
			return "time"
		}
	}
	return ""
}

// finish ends the call. At the time limit the interviewer says one fixed closing line and nobody is cut off mid-sentence.
func (s *Session) finish(ctx context.Context, reason string) string {
	if s.cancelRep != nil {
		// What the interviewer was saying when the call ended is part of the transcript, as far as it was heard.
		if spoken := s.heard(); spoken != "" && !s.recorded && reason != "disconnected" {
			s.history = append(s.history, Msg{Role: "assistant", Text: spoken})
			s.addTurn("interviewer", spoken, true, s.ms())
			s.recorded = true
		}
		s.cancelRep()
	}
	s.endTimer.Stop()
	if reason == "time" && !s.demo() {
		s.phase = closing
		s.speakClosing(ctx)
	}
	used := int(s.elapsed().Seconds())
	s.event("call_end", map[string]any{"reason": reason})
	ev := s.takeEvents()
	s.persistFn(true, func(c context.Context) {
		_ = s.d.Persist.AppendEvents(c, ev)
		if reason == "disconnected" {
			_ = s.d.Persist.SaveUsed(c, used)
		} else {
			_ = s.d.Persist.EndCall(c, used, reason)
		}
	})
	s.pqMu.Lock()
	s.pqClosed = true
	close(s.persistQ)
	s.pqMu.Unlock()
	s.persistW.Wait()
	// Only now tell the browser: when it asks the server for the interview, it must already be ended.
	if reason != "disconnected" {
		_ = s.send(Frame{Type: MsgState, Value: "ended"})
		_ = s.send(Frame{Type: MsgEnded, Reason: reason})
	}
	if c, ok := s.vad.(io.Closer); ok {
		_ = c.Close()
	}
	return reason
}

func (s *Session) speakClosing(ctx context.Context) {
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.t.ClosingGrace)
	defer cancel()
	s.turn++
	turn := s.turn
	_ = s.send(Frame{Type: MsgState, Value: "speaking"})
	err := s.d.TTS.Speak(cctx, ClosingLine, func(pcm []int16) error { return s.out.SendAudio(turn, pcm) })
	if err == nil {
		s.history = append(s.history, Msg{Role: "assistant", Text: ClosingLine})
		s.addTurn("interviewer", ClosingLine, false, s.ms())
		_ = s.send(Frame{Type: MsgCaption, Role: "interviewer", Turn: turn, Text: ClosingLine, Final: true})
	}
}

// demoClose runs when a demo has DemoClose left. It stops whatever the interviewer was saying, sends the closing line from the audio made
// ahead of time, and returns a channel that fires when that audio has played, so the call ends right after the last word. The call
// can't run past the hard end either way.
func (s *Session) demoClose(ctx context.Context) <-chan time.Time {
	if s.phase == closing {
		return nil
	}
	s.interrupt() // keeps what was heard of an unfinished reply
	s.endTimer.Stop()
	s.answer = nil
	s.phase = closing
	s.closed = true
	var pcm []int16
	select {
	case pcm = <-s.closingC:
	case <-time.After(max(min(s.remaining()-500*time.Millisecond, 1500*time.Millisecond), 0)): // not ready: end without it, on time
	}
	if len(pcm) == 0 {
		return time.After(0)
	}
	s.turn++
	turn := s.turn
	_ = s.send(Frame{Type: MsgState, Value: "speaking"})
	for i := 0; i < len(pcm); i += 4800 {
		if s.out.SendAudio(turn, pcm[i:min(i+4800, len(pcm))]) != nil {
			return time.After(0)
		}
	}
	s.history = append(s.history, Msg{Role: "assistant", Text: interview.DemoClosingLine})
	s.addTurn("interviewer", interview.DemoClosingLine, false, s.ms())
	_ = s.send(Frame{Type: MsgCaption, Role: "interviewer", Turn: turn, Text: interview.DemoClosingLine, Final: true})
	play := time.Duration(len(pcm)) * time.Second / time.Duration(s.d.TTS.SampleRate())
	return time.After(min(play+300*time.Millisecond, max(s.remaining()-200*time.Millisecond, 0)))
}
