//go:build cgo

package voice

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// Runs the real speech models: VOICE_MODELS_DIR=~/voice-models [VOICE_PROVIDER=cuda] go test -run Sherpa ./internal/voice
// For the GPU, also put the CUDA build of the libraries first on LD_LIBRARY_PATH.
func TestSherpaEnginesEndToEnd(t *testing.T) {
	dir := os.Getenv("VOICE_MODELS_DIR")
	if dir == "" {
		t.Skip("VOICE_MODELS_DIR not set")
	}
	e, err := NewSherpa(SherpaConfig{ModelsDir: dir, Provider: os.Getenv("VOICE_PROVIDER"), Speaker: 5})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	var audio []int16
	t0 := time.Now()
	if err := e.TTS.Speak(ctx, "We moved the session store from Redis to PostgreSQL.", func(p []int16) error { audio = append(audio, p...); return nil }); err != nil || len(audio) == 0 {
		t.Fatalf("speak: %v, %d samples", err, len(audio))
	}
	t.Logf("spoke %.1f s of audio in %v (%s)", float64(len(audio))/float64(e.TTS.SampleRate()), time.Since(t0), e.Name)

	pcm := resample16k(audio, e.TTS.SampleRate())
	// The voice detector finds the sentence inside silence, and speech to text reads it back.
	quiet := make([]float32, 16000)
	stream := append(append(append([]float32{}, quiet...), pcm...), quiet...)
	vad := e.NewVAD()
	var segs []Segment
	for i := 0; i+320 <= len(stream); i += 320 {
		segs = append(segs, vad.Accept(stream[i:i+320])...)
	}
	segs = append(segs, vad.Flush()...)
	if c, ok := vad.(interface{ Close() error }); ok {
		defer c.Close()
	}
	if len(segs) != 1 {
		t.Fatalf("voice detector found %d segments, want 1", len(segs))
	}
	t0 = time.Now()
	text, err := e.STT.Transcribe(ctx, segs[0].Samples)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("heard %q in %v", text, time.Since(t0))
	low := strings.ToLower(text)
	// Whisper base.en may hear "Redis" as "Riddies"; that is a known limit (docs/ai-interviewer.md), so check the rest.
	if !strings.Contains(low, "session store") || !strings.Contains(low, "postgres") {
		t.Errorf("transcript %q lost too much", text)
	}
}
