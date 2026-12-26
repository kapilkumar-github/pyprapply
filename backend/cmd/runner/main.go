// Command runner is the code runner service: one operation, "run this source in this language with these inputs". It is the only thing that
// executes a candidate's code, so it holds no secrets, no database access and no user data, and runs on its own away from the rest of the system.
//
//	RUNNER_TOKEN=...  runner          listens on $PORT (default 8080)
//
// It refuses to run code unless it is root (each program gets its own user id) and the network is closed. See internal/sandbox.
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"pypr/backend/internal/sandbox"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	s := &sandbox.Server{
		Sandbox:      &sandbox.Sandbox{Insecure: os.Getenv("RUNNER_INSECURE") == "1"},
		Token:        os.Getenv("RUNNER_TOKEN"),
		Log:          log,
		AllowNetwork: os.Getenv("RUNNER_ALLOW_NETWORK") == "1",
	}
	if s.Token == "" {
		log.Warn("RUNNER_TOKEN is not set: /run will refuse every request")
	}
	if err := s.Sandbox.Check(); err != nil {
		log.Warn("code will not run", "reason", err.Error())
	}
	hs := &http.Server{Addr: ":" + port, Handler: s.Handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 150 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = hs.Shutdown(c)
	}()
	log.Info("runner listening", "addr", hs.Addr, "languages", sandbox.Languages())
	if err := hs.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Error("runner stopped", "err", err)
		os.Exit(1)
	}
}
