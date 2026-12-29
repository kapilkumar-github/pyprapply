package voice

import (
	"context"

	"pypr/backend/internal/openrouter"
)

// Segment is one stretch of speech the voice detector found, as 16 kHz mono samples.
type Segment struct {
	Samples []float32
	StartMS int
}

// VAD finds speech in a continuous 16 kHz stream. One per call, never shared.
type VAD interface {
	// Accept adds audio and returns the segments that just ended.
	Accept(pcm []float32) []Segment
	// IsSpeech says whether speech is going on right now.
	IsSpeech() bool
	Flush() []Segment
}

// Transcriber turns one segment of speech into text. It may be shared by calls; it must be safe for concurrent use.
type Transcriber interface {
	Transcribe(ctx context.Context, pcm []float32) (string, error)
}

// Synthesizer turns text into speech and hands over audio as it is made. Shared by calls and safe for concurrent use.
type Synthesizer interface {
	SampleRate() int
	Speak(ctx context.Context, text string, out func(pcm []int16) error) error
}

// Msg is one line of the conversation. Role is "assistant" (the interviewer) or "user" (the candidate).
type Msg struct {
	Role string
	Text string
}

// TurnInput is everything the interviewer needs to say the next thing.
type TurnInput struct {
	System  string
	History []Msg
	// Opening is true for the first turn: nobody has spoken yet.
	Opening bool
	// OpeningLine replaces the usual instruction for the first turn. Empty keeps OpeningLine.
	OpeningLine string
}

// Conductor streams the interviewer's next words. out is called with each piece of text as it arrives.
type Conductor interface {
	Reply(ctx context.Context, in TurnInput, out func(text string) error) (openrouter.Usage, error)
}
