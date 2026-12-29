package voice

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"

	"pypr/backend/internal/interview"
)

// closingAudio is a short tone standing in for the demo's closing line.
func closingAudio(ms int) func(context.Context) ([]int16, error) {
	return func(context.Context) ([]int16, error) {
		pcm := make([]int16, 24000*ms/1000)
		for i := range pcm {
			pcm[i] = int16(2000 * math.Sin(float64(i)*0.05))
		}
		return pcm, nil
	}
}

// demoCall is a demo's call that must end at deadline. The limit is the demo's own 120 seconds, so the prompt's clock reads as it does live.
func demoCall(deadline time.Time) interview.Call {
	return interview.Call{Session: interview.Session{ID: "d1", Round: "hiring_manager", Level: "mid", ChosenMinutes: 2, LimitSeconds: 120, Demo: true},
		Plan: interview.DemoPlan(), ResumeContext: "Backend engineer", Deadline: deadline}
}

func startDemo(t *testing.T, call interview.Call, llm Conductor, synth FakeSynth, closing func(context.Context) ([]int16, error)) *rig {
	t.Helper()
	fc, _ := llm.(*FakeConductor)
	r := &rig{t: t, in: make(chan Inbound, 256), out: &collector{}, st: &store{}, llm: fc, stt: &FakeTranscriber{}, done: make(chan string, 1)}
	tm := fast()
	tm.DemoClose = 600 * time.Millisecond
	tm.Tick = time.Second // only the demo's own timers can end it on time
	s := NewSession(call, r.in, r.out, Deps{NewVAD: func() VAD { return NewFakeVAD() }, STT: r.stt, TTS: synth, LLM: llm, Persist: r.st, Closing: closing}, tm)
	ctx, cancel := context.WithCancel(context.Background())
	r.stop = cancel
	t.Cleanup(cancel)
	go func() { r.done <- s.Run(ctx) }()
	return r
}

func (r *rig) endsBy(limit time.Time, slack time.Duration) string {
	r.t.Helper()
	select {
	case reason := <-r.done:
		if over := time.Since(limit); over > slack {
			r.t.Fatalf("the call ended %v after its deadline", over)
		}
		return reason
	case <-time.After(time.Until(limit) + 3*time.Second):
		r.t.Fatal("the call never ended")
		return ""
	}
}

const longReply = "This is a very long reply from the interviewer that just keeps on going and going, with many words to say about the project and the decisions that were made along the way, and the results that followed."

func TestDemoEndsAtTheDeadlineWhileTheInterviewerIsSpeaking(t *testing.T) {
	deadline := time.Now().Add(1500 * time.Millisecond)
	// Speech paced so the reply would take seconds: it is cut at the closing time, and the call still ends on the clock.
	r := startDemo(t, demoCall(deadline), &FakeConductor{Script: []string{longReply}}, FakeSynth{Pace: 20 * time.Millisecond}, closingAudio(300))
	if reason := r.endsBy(deadline, 250*time.Millisecond); reason != "time" {
		t.Fatalf("reason %q", reason)
	}
	got := r.st.turnTexts()
	if last := got[len(got)-1]; last != "interviewer: "+interview.DemoClosingLine {
		t.Errorf("the closing line wasn't the last thing said: %q", got)
	}
	if !r.out.has(func(f Frame) bool { return f.Type == MsgEnded && f.Reason == "time" }) {
		t.Error("no ended message")
	}
	r.st.mu.Lock()
	defer r.st.mu.Unlock()
	if r.st.ended != "time" {
		t.Errorf("end stored as %q", r.st.ended)
	}
}

func TestDemoEndsAtTheDeadlineWhileTheVisitorIsSpeaking(t *testing.T) {
	deadline := time.Now().Add(1500 * time.Millisecond)
	r := startDemo(t, demoCall(deadline), &FakeConductor{Script: []string{"Hello."}}, FakeSynth{}, closingAudio(300))
	r.wait("the opening", r.turns(1))
	go func() { // they keep talking right through the end
		for time.Now().Before(deadline.Add(300 * time.Millisecond)) {
			r.speak(100*time.Millisecond, 0)
		}
	}()
	if reason := r.endsBy(deadline, 250*time.Millisecond); reason != "time" {
		t.Fatalf("reason %q", reason)
	}
}

func TestDemoEndsOnTheClockWithNoClosingAudio(t *testing.T) {
	deadline := time.Now().Add(800 * time.Millisecond)
	r := startDemo(t, demoCall(deadline), &FakeConductor{Script: []string{longReply}}, FakeSynth{Pace: 20 * time.Millisecond}, nil)
	if reason := r.endsBy(deadline, 250*time.Millisecond); reason != "time" {
		t.Fatalf("reason %q", reason)
	}
}

// A reconnect, or a second tab, opens a call on the same deadline. It gets the time that is left, never a fresh two minutes.
func TestDemoReconnectAndSecondTabAddNoTime(t *testing.T) {
	deadline := time.Now().Add(1500 * time.Millisecond)
	first := startDemo(t, demoCall(deadline), &FakeConductor{Script: []string{"Hello."}}, FakeSynth{}, closingAudio(200))
	time.Sleep(500 * time.Millisecond)
	first.in <- Inbound{Frame: &Frame{Type: MsgText, Text: "I will drop now"}} // the first one is still open: a second tab
	second := startDemo(t, demoCall(deadline), &FakeConductor{Script: []string{"Hello again."}}, FakeSynth{}, closingAudio(200))
	if !second.out.has(func(f Frame) bool { return f.Type == MsgReady }) {
		second.wait("ready", func() bool { return second.out.has(func(f Frame) bool { return f.Type == MsgReady }) })
	}
	var ready Frame
	second.out.mu.Lock()
	for _, f := range second.out.frames {
		if f.Type == MsgReady {
			ready = f
		}
	}
	second.out.mu.Unlock()
	if ready.RemainingMS > 1100 || ready.RemainingMS < 500 {
		t.Errorf("the second call was told %d ms were left: it should be what is left of the deadline", ready.RemainingMS)
	}
	if r := first.endsBy(deadline, 250*time.Millisecond); r != "time" {
		t.Errorf("first: %q", r)
	}
	if r := second.endsBy(deadline, 250*time.Millisecond); r != "time" {
		t.Errorf("second: %q", r)
	}
}

func TestDemoPromptIsShortAndWrapsUpLate(t *testing.T) {
	llm := &FakeConductor{Script: []string{"Hi."}}
	startDemo(t, demoCall(time.Now().Add(60*time.Second)), llm, FakeSynth{}, closingAudio(100))
	deadline := time.Now().Add(20 * time.Second)
	late := &FakeConductor{Script: []string{"Hi."}}
	startDemo(t, demoCall(deadline), late, FakeSynth{}, closingAudio(100))
	time.Sleep(300 * time.Millisecond)
	llm.mu.Lock()
	early := llm.Seen[0]
	llm.mu.Unlock()
	late.mu.Lock()
	lateSeen := late.Seen[0]
	late.mu.Unlock()
	if early.OpeningLine != interview.DemoOpeningLine || !early.Opening {
		t.Errorf("the demo's opening instruction wasn't used: %q", early.OpeningLine)
	}
	if !strings.Contains(early.System, "at most 25 words") || !strings.Contains(early.System, "decline") {
		t.Error("the demo's rules are missing from the prompt")
	}
	if strings.Contains(early.System, "Ask nothing new") {
		t.Error("a demo with a minute left was told to ask nothing new")
	}
	if !strings.Contains(lateSeen.System, "Ask nothing new") {
		t.Error("a demo with 20 seconds left should be told to ask nothing new")
	}
	for _, s := range []string{early.System, lateSeen.System} {
		if strings.Contains(s, "minutes of it left") {
			t.Error("the prompt talks in minutes in a two-minute demo")
		}
	}
}

func TestDemoHasNoCodeOrWhiteboard(t *testing.T) {
	r := startDemo(t, demoCall(time.Now().Add(30*time.Second)), &FakeConductor{Script: []string{"Hi."}}, FakeSynth{}, closingAudio(100))
	r.wait("the opening", r.turns(1))
	r.in <- Inbound{Frame: &Frame{Type: MsgArtifact, Tool: "code", Version: 1, Content: []byte(`{"language":"python","source":"print(1)"}`)}}
	r.in <- Inbound{Frame: &Frame{Type: MsgArtifact, Tool: "notes", Version: 1, Content: []byte(`{"type":"doc","content":[]}`)}}
	r.wait("the note", func() bool { r.st.mu.Lock(); defer r.st.mu.Unlock(); return r.st.arts["notes"] == 1 })
	r.st.mu.Lock()
	defer r.st.mu.Unlock()
	if _, ok := r.st.arts["code"]; ok {
		t.Error("a code snapshot was kept in a demo")
	}
}
