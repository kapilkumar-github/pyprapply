//go:build cgo

package voice

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	sherpa "github.com/k2-fsa/sherpa-onnx-go/sherpa_onnx"
)

// SherpaConfig says where the models are and where to run them (PRD section 6.3).
type SherpaConfig struct {
	ModelsDir string
	// Provider is "cpu" or "cuda". On cuda the full-precision Whisper is used, because int8 gains nothing on a GPU.
	Provider string
	Whisper  string // "base.en" (default) or "small.en"
	Speaker  int    // Kokoro voice number
	Threads  int
}

// NewSherpa loads the models. It fails if a file is missing, so a bad install shows up at start-up, not in the first call.
func NewSherpa(c SherpaConfig) (Engines, error) {
	if c.Provider == "" {
		c.Provider = "cpu"
	}
	if c.Whisper == "" {
		c.Whisper = "base.en"
	}
	if c.Threads == 0 {
		c.Threads = 1
	}
	vadModel := filepath.Join(c.ModelsDir, "silero_vad.onnx")
	if _, err := os.Stat(vadModel); err != nil {
		return Engines{}, fmt.Errorf("voice activity model: %w", err)
	}

	suffix := ".onnx"
	if c.Provider == "cpu" {
		suffix = ".int8.onnx"
	}
	wdir := filepath.Join(c.ModelsDir, "sherpa-onnx-whisper-"+c.Whisper)
	wcfg := sherpa.OfflineRecognizerConfig{
		FeatConfig: sherpa.FeatureConfig{SampleRate: 16000, FeatureDim: 80},
		ModelConfig: sherpa.OfflineModelConfig{
			Whisper:    sherpa.OfflineWhisperModelConfig{Encoder: filepath.Join(wdir, c.Whisper+"-encoder"+suffix), Decoder: filepath.Join(wdir, c.Whisper+"-decoder"+suffix), Language: "en", Task: "transcribe"},
			Tokens:     filepath.Join(wdir, c.Whisper+"-tokens.txt"),
			NumThreads: c.Threads, Provider: c.Provider,
		},
		DecodingMethod: "greedy_search",
	}
	for _, f := range []string{wcfg.ModelConfig.Whisper.Encoder, wcfg.ModelConfig.Whisper.Decoder, wcfg.ModelConfig.Tokens} {
		if _, err := os.Stat(f); err != nil {
			return Engines{}, fmt.Errorf("speech to text model: %w", err)
		}
	}
	rec := sherpa.NewOfflineRecognizer(&wcfg)
	if rec == nil {
		return Engines{}, errors.New("speech to text model could not be loaded")
	}

	kdir := filepath.Join(c.ModelsDir, "kokoro-en-v0_19")
	kcfg := sherpa.OfflineTtsConfig{
		Model: sherpa.OfflineTtsModelConfig{
			Kokoro: sherpa.OfflineTtsKokoroModelConfig{Model: filepath.Join(kdir, "model.onnx"), Voices: filepath.Join(kdir, "voices.bin"),
				Tokens: filepath.Join(kdir, "tokens.txt"), DataDir: filepath.Join(kdir, "espeak-ng-data"), LengthScale: 1.0},
			NumThreads: c.Threads, Provider: c.Provider,
		},
		MaxNumSentences: 1,
	}
	for _, f := range []string{kcfg.Model.Kokoro.Model, kcfg.Model.Kokoro.Voices, kcfg.Model.Kokoro.Tokens} {
		if _, err := os.Stat(f); err != nil {
			return Engines{}, fmt.Errorf("text to speech model: %w", err)
		}
	}
	tts := sherpa.NewOfflineTts(&kcfg)
	if tts == nil {
		return Engines{}, errors.New("text to speech model could not be loaded")
	}

	vadCfg := sherpa.VadModelConfig{
		SileroVad:  sherpa.SileroVadModelConfig{Model: vadModel, Threshold: 0.5, MinSilenceDuration: 0.3, MinSpeechDuration: 0.25, WindowSize: 512, MaxSpeechDuration: 30},
		SampleRate: 16000, NumThreads: 1, Provider: "cpu",
	}
	probe := sherpa.NewVoiceActivityDetector(&vadCfg, 60)
	if probe == nil {
		return Engines{}, errors.New("voice activity model could not be loaded")
	}
	sherpa.DeleteVoiceActivityDetector(probe)

	return Engines{
		NewVAD: func() VAD { return &sherpaVAD{v: sherpa.NewVoiceActivityDetector(&vadCfg, 60)} },
		STT:    &sherpaSTT{rec: rec},
		TTS:    &sherpaTTS{tts: tts, sid: c.Speaker},
		Name:   "sherpa-" + c.Provider,
	}, nil
}

// sherpaSTT serves one request at a time: sharing a recognizer between threads isn't documented as safe, and on a small GPU
// one at a time is what fits anyway.
type sherpaSTT struct {
	mu  sync.Mutex
	rec *sherpa.OfflineRecognizer
}

func (s *sherpaSTT) Transcribe(ctx context.Context, pcm []float32) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	st := sherpa.NewOfflineStream(s.rec)
	defer sherpa.DeleteOfflineStream(st)
	st.AcceptWaveform(16000, pcm)
	s.rec.Decode(st)
	return strings.TrimSpace(st.GetResult().Text), nil
}

type sherpaTTS struct {
	mu  sync.Mutex
	tts *sherpa.OfflineTts
	sid int
}

func (s *sherpaTTS) SampleRate() int { return s.tts.SampleRate() }

func (s *sherpaTTS) Speak(ctx context.Context, text string, out func([]int16) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var sendErr error
	s.tts.GenerateWithCallback(text, s.sid, 1.0, func(samples []float32) bool {
		if ctx.Err() != nil {
			return false
		}
		pcm := make([]int16, len(samples))
		for i, v := range samples {
			if v > 1 {
				v = 1
			} else if v < -1 {
				v = -1
			}
			pcm[i] = int16(v * 32767)
		}
		if sendErr = out(pcm); sendErr != nil {
			return false
		}
		return true
	})
	if sendErr != nil {
		return sendErr
	}
	return ctx.Err()
}

type sherpaVAD struct{ v *sherpa.VoiceActivityDetector }

func (s *sherpaVAD) drain() []Segment {
	var out []Segment
	for !s.v.IsEmpty() {
		seg := s.v.Front()
		out = append(out, Segment{Samples: append([]float32(nil), seg.Samples...), StartMS: seg.Start * 1000 / 16000})
		s.v.Pop()
	}
	return out
}

func (s *sherpaVAD) Accept(pcm []float32) []Segment {
	s.v.AcceptWaveform(pcm)
	return s.drain()
}
func (s *sherpaVAD) IsSpeech() bool { return s.v.IsSpeech() }
func (s *sherpaVAD) Flush() []Segment {
	s.v.Flush()
	return s.drain()
}
func (s *sherpaVAD) Close() error { sherpa.DeleteVoiceActivityDetector(s.v); return nil }
