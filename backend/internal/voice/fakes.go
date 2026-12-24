package voice

import (
	"context"
	"math"
	"strings"
	"sync"
	"time"

	"pypr/backend/internal/openrouter"
)

// Fakes run the whole call with no models and no key (VOICE_ENGINE=fake), and are what the tests use.

const vadRate = 16000

func rms(pcm []float32) float64 {
	if len(pcm) == 0 {
		return 0
	}
	var s float64
	for _, v := range pcm {
		s += float64(v) * float64(v)
	}
	return math.Sqrt(s / float64(len(pcm)))
}

// FakeVAD calls anything louder than Threshold speech, and ends a segment after Silence of quiet.
type FakeVAD struct {
	Threshold float64
	Silence   time.Duration

	speaking bool
	quiet    int // samples of silence since speech
	seg      []float32
	pos      int // samples seen
	start    int
}

func NewFakeVAD() *FakeVAD { return &FakeVAD{Threshold: 0.02, Silence: 300 * time.Millisecond} }

func (f *FakeVAD) Accept(pcm []float32) []Segment {
	var out []Segment
	loud := rms(pcm) > f.Threshold
	if loud {
		if !f.speaking {
			f.speaking, f.start, f.seg = true, f.pos, nil
		}
		f.quiet = 0
	}
	if f.speaking {
		f.seg = append(f.seg, pcm...)
		if !loud {
			f.quiet += len(pcm)
			if f.quiet >= int(f.Silence.Seconds()*vadRate) {
				out = append(out, Segment{Samples: f.seg, StartMS: f.start * 1000 / vadRate})
				f.speaking, f.seg = false, nil
			}
		}
	}
	f.pos += len(pcm)
	return out
}

func (f *FakeVAD) IsSpeech() bool { return f.speaking }

func (f *FakeVAD) Flush() []Segment {
	if !f.speaking || len(f.seg) == 0 {
		return nil
	}
	s := Segment{Samples: f.seg, StartMS: f.start * 1000 / vadRate}
	f.speaking, f.seg = false, nil
	return []Segment{s}
}

// FakeTranscriber returns the next line of Script for each segment, then a plain description.
type FakeTranscriber struct {
	Script []string
	Delay  time.Duration
	mu     sync.Mutex
	n      int
}

func (f *FakeTranscriber) Transcribe(ctx context.Context, pcm []float32) (string, error) {
	select {
	case <-time.After(f.Delay):
	case <-ctx.Done():
		return "", ctx.Err()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.n++
	if f.n <= len(f.Script) {
		return f.Script[f.n-1], nil
	}
	return "I said something.", nil
}

// FakeSynth makes a quiet tone, 60 ms for each word, in pieces of 20 ms.
type FakeSynth struct {
	Rate  int
	Delay time.Duration // time before the first audio
	Pace  time.Duration // pause between 20 ms pieces, so a test can interrupt it
}

func (f FakeSynth) SampleRate() int {
	if f.Rate == 0 {
		return 24000
	}
	return f.Rate
}

func (f FakeSynth) Speak(ctx context.Context, text string, out func([]int16) error) error {
	select {
	case <-time.After(f.Delay):
	case <-ctx.Done():
		return ctx.Err()
	}
	rate := f.SampleRate()
	piece := rate / 50
	for i := 0; i < len(strings.Fields(text))*3; i++ {
		buf := make([]int16, piece)
		for j := range buf {
			buf[j] = int16(2000 * math.Sin(2*math.Pi*220*float64(i*piece+j)/float64(rate)))
		}
		if err := out(buf); err != nil {
			return err
		}
		select {
		case <-time.After(f.Pace):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return ctx.Err()
}

// FakeConductor answers from a script, a few words at a time.
type FakeConductor struct {
	Script []string
	Delay  time.Duration
	mu     sync.Mutex
	n      int
	Seen   []TurnInput
}

func (f *FakeConductor) Reply(ctx context.Context, in TurnInput, out func(string) error) (openrouter.Usage, error) {
	f.mu.Lock()
	if in.Opening {
		f.n = 0 // a new call starts the script again
	}
	reply := "Tell me more about that."
	if f.n < len(f.Script) {
		reply = f.Script[f.n]
	}
	f.n++
	f.Seen = append(f.Seen, in)
	f.mu.Unlock()
	select {
	case <-time.After(f.Delay):
	case <-ctx.Done():
		return openrouter.Usage{}, ctx.Err()
	}
	words := strings.SplitAfter(reply, " ")
	for i := 0; i < len(words); i += 3 {
		if err := out(strings.Join(words[i:min(i+3, len(words))], "")); err != nil {
			return openrouter.Usage{}, err
		}
		if ctx.Err() != nil {
			return openrouter.Usage{}, ctx.Err()
		}
	}
	return openrouter.Usage{Model: "fake", PromptTokens: len(in.System) / 4, CompletionTokens: len(words)}, nil
}
