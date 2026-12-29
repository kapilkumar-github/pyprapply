// Command voice runs the live call of AI mock interviews: WebSocket in, speech engines, language model, speech out.
// It is a second binary because it needs cgo and the speech libraries, and a fault in them must not take down the API.
//
//	VOICE_ENGINE=fake go run ./cmd/voice            no models, no key: the whole call runs with fakes
//	VOICE_ENGINE=sherpa VOICE_MODELS_DIR=... go run ./cmd/voice
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/joho/godotenv"

	"pypr/backend/internal/config"
	"pypr/backend/internal/credits"
	"pypr/backend/internal/db"
	"pypr/backend/internal/interview"
	"pypr/backend/internal/openrouter"
	"pypr/backend/internal/voice"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	if err := run(log); err != nil {
		log.Error("voice stopped", "err", err)
		os.Exit(1)
	}
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func run(log *slog.Logger) error {
	_ = godotenv.Load()
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if !cfg.InterviewEnabled {
		return errors.New("INTERVIEW_ENABLED is not true")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	maxCalls, _ := strconv.Atoi(env("INTERVIEW_MAX_CALLS", "1"))
	engines, err := buildEngines(cfg)
	if err != nil {
		return err
	}
	srv := &voice.Server{Store: &interview.Store{DB: pool, Ledger: &credits.Ledger{DB: pool, Cfg: credits.Config{FreeMonthly: cfg.CreditsFreeMonthly, DailyMax: cfg.CreditsDailyMax, PerMinute: cfg.CreditsPerMinute, MinStart: 3}},
		Budget: &credits.Budget{DB: pool, Cap: cfg.InterviewDailyBudget}}, Engines: engines, Log: log, Origins: []string{cfg.AppURL}, MaxCalls: maxCalls,
		Version: env("VOICE_VERSION", "dev")}
	go srv.WarmDemo(ctx)
	hs := &http.Server{Addr: env("VOICE_ADDR", "127.0.0.1:8082"), Handler: srv.Handler(), ReadHeaderTimeout: 5 * time.Second}
	errCh := make(chan error, 1)
	go func() { errCh <- hs.ListenAndServe() }()
	log.Info("voice listening", "addr", hs.Addr, "engine", engines.Name, "max_calls", maxCalls)
	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return hs.Shutdown(shutdown)
}

func buildEngines(cfg config.Config) (voice.Engines, error) {
	var e voice.Engines
	switch env("VOICE_ENGINE", "fake") {
	case "fake":
		e = voice.Engines{NewVAD: func() voice.VAD { return voice.NewFakeVAD() }, STT: &voice.FakeTranscriber{}, TTS: voice.FakeSynth{Pace: 15 * time.Millisecond}, Name: "fake"}
		e.LLM = &voice.FakeConductor{Script: []string{
			"Welcome. Thanks for joining. To start, give me a two minute summary of your background.",
			"Which project are you proudest of, and what was your own part in it?",
			"What numbers can you give me for the result?",
			"What would you do differently now?",
		}}
	case "sherpa":
		models := os.Getenv("VOICE_MODELS_DIR")
		if models == "" {
			return e, errors.New("VOICE_MODELS_DIR is required for VOICE_ENGINE=sherpa")
		}
		speaker, _ := strconv.Atoi(env("VOICE_SPEAKER", "5"))
		var err error
		if e, err = voice.NewSherpa(voice.SherpaConfig{ModelsDir: models, Provider: env("VOICE_PROVIDER", "cpu"), Whisper: env("VOICE_WHISPER", "base.en"), Speaker: speaker}); err != nil {
			return e, err
		}
		if os.Getenv("VOICE_LLM") == "fake" { // real speech with scripted questions: for testing the audio path without a key
			e.LLM = &voice.FakeConductor{Script: []string{"Welcome. To start, give me a short summary of your background.", "Which project are you proudest of?"}}
			return e, nil
		}
		if cfg.InterviewOpenRouterKey == "" {
			return e, errors.New("INTERVIEW_OPENROUTER_API_KEY is required for VOICE_ENGINE=sherpa")
		}
		models2 := cfg.InterviewModels
		if len(models2) == 0 {
			models2 = []string{"deepseek/deepseek-v4.1-flash-1214", "qwen/qwen4-35b-a3b"}
		}
		e.LLM = voice.OpenRouterConductor{
			Primary: openrouter.New(cfg.InterviewOpenRouterKey, models2[:1]).WithURL(cfg.InterviewLLMURL).WithTimeout(60 * time.Second),
			Backup:  openrouter.New(cfg.InterviewOpenRouterKey, models2[len(models2)-1:]).WithURL(cfg.InterviewLLMURL).WithTimeout(60 * time.Second),
		}
	default:
		return e, errors.New("VOICE_ENGINE must be fake or sherpa")
	}
	return e, nil
}
