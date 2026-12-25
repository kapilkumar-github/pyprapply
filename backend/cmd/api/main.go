package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/joho/godotenv"

	"pypr/backend/internal/auth"
	"pypr/backend/internal/config"
	"pypr/backend/internal/credits"
	"pypr/backend/internal/db"
	"pypr/backend/internal/design"
	"pypr/backend/internal/email"
	"pypr/backend/internal/interview"
	"pypr/backend/internal/jobmatch"
	"pypr/backend/internal/machine"
	"pypr/backend/internal/mcq"
	"pypr/backend/internal/openrouter"
	"pypr/backend/internal/pdf"
	"pypr/backend/internal/resumeparse"
	"pypr/backend/internal/runner"
	"pypr/backend/internal/server"
	"pypr/backend/internal/workspace"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	_ = godotenv.Load() // optional .env for local development
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := db.Migrate(ctx, cfg.DatabaseURL); err != nil {
		return err
	}
	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	mailer, err := email.New(cfg.EmailProvider, log, cfg.ResendAPIKey, cfg.EmailFrom)
	if err != nil {
		return err
	}
	authSvc, err := auth.NewService(auth.PGStore{DB: pool}, mailer, cfg.AppURL, log)
	if err != nil {
		return err
	}

	renderer, err := pdf.New(cfg.PDFProvider, cfg.ChromeNoSandbox, log)
	if err != nil {
		return err
	}
	defer renderer.Close()
	parser, err := resumeparse.New(cfg.AIProvider, cfg.OpenRouterKey, cfg.OpenRouterModels)
	if err != nil {
		return err
	}
	analyzer, err := jobmatch.New(cfg.AIProvider, cfg.OpenRouterKey, cfg.OpenRouterModels)
	if err != nil {
		return err
	}
	planner, err := workspace.NewPlanner(cfg.AIProvider, cfg.OpenRouterKey, cfg.OpenRouterModels)
	if err != nil {
		return err
	}

	tutor, err := mcq.NewGenerator(cfg.AIProvider, cfg.OpenRouterKey, cfg.OpenRouterModels)
	if err != nil {
		return err
	}
	if err := mcq.Sync(ctx, pool); err != nil {
		return err
	}

	reviewer, err := machine.NewReviewer(cfg.AIProvider, cfg.OpenRouterKey, cfg.OpenRouterModels)
	if err != nil {
		return err
	}
	designAI, err := design.NewEvaluator(cfg.AIProvider, cfg.OpenRouterKey, cfg.OpenRouterModels)
	if err != nil {
		return err
	}
	var codeRunner runner.Runner // nil keeps the server-side languages off
	if cfg.CodeRunner == "remote" {
		codeRunner = runner.NewRemote(cfg.RunnerURL, cfg.RunnerToken)
	}
	if cfg.CodeRunner == "docker" {
		d := runner.NewDocker(cfg.CodeRunnerImage)
		if err := d.Ensure(ctx); err != nil {
			log.Error("code runner not ready; it will retry on the first run", "err", err)
		}
		codeRunner = d
	}

	interviewStore := &interview.Store{DB: pool, Ledger: &credits.Ledger{DB: pool, Cfg: credits.Config{FreeMonthly: cfg.CreditsFreeMonthly, DailyMax: cfg.CreditsDailyMax, PerMinute: cfg.CreditsPerMinute, MinStart: 3}},
		Budget: &credits.Budget{DB: pool, Cap: cfg.InterviewDailyBudget}}
	interviewCfg := interview.Config{Enabled: cfg.InterviewEnabled, Rounds: cfg.InterviewRounds, AllowEmails: cfg.InterviewAllowEmails, VoiceURL: cfg.VoicePublicURL, CodeRounds: codeRunner != nil,
		PriceIn: cfg.InterviewMaxPriceIn, PriceOut: cfg.InterviewMaxPriceOut}
	var interviewPlanner interview.Planner = interview.Fallback{}
	if cfg.InterviewOpenRouterKey != "" {
		interviewPlanner = interview.LLMPlanner{Client: openrouter.New(cfg.InterviewOpenRouterKey, cfg.InterviewModels).WithTimeout(25 * time.Second)}
	}

	if cfg.InterviewEnabled {
		var assessor interview.Assessor
		if cfg.InterviewOpenRouterKey != "" {
			assessor = interview.LLMAssessor{Client: openrouter.New(cfg.InterviewOpenRouterKey, cfg.InterviewModels).WithTimeout(100 * time.Second)}
		}
		worker := &interview.ReportWorker{Store: interviewStore, Assessor: assessor, Log: log}
		go worker.Run(ctx)
	}

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           server.New(log, pool, authSvc, renderer, parser, analyzer, planner, tutor, codeRunner, reviewer, designAI, cfg.CookieSecure, cfg.AppURL, cfg.AdminCode, cfg.ExtensionIDs, interviewStore, interviewCfg, interviewPlanner, server.Features{Legacy: cfg.LegacyFeatures, RetiredOn: cfg.LegacyRetiredOn}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", cfg.Addr)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		log.Info("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	}
	return nil
}
