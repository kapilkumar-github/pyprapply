package sandbox

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Server is the HTTP face of the sandbox: POST /run (needs the bearer token) and GET /healthz (needs nothing and runs no code).
// The token check lives here because the platform can't protect one path of a service and leave another open.
type Server struct {
	Sandbox *Sandbox
	Token   string
	Log     *slog.Logger
	// AllowNetwork turns off the network check. Development only.
	AllowNetwork bool
	// Reach says whether the network is open. It defaults to CheckNetwork and is replaceable for tests.
	Reach func() bool

	once     sync.Once
	netOpen  bool
	checked  time.Time
	mu       sync.Mutex
	inflight sync.Mutex
}

const (
	maxBody    = 256 << 10
	maxStdins  = 40
	maxSource  = 128 << 10
	maxStdinKB = 1 << 20
)

func (s *Server) log() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return slog.New(slog.DiscardHandler)
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.health)
	mux.HandleFunc("POST /run", s.run)
	return mux
}

// networkOpen checks the network, again after a minute, because a deployment can change under the service.
func (s *Server) networkOpen() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.AllowNetwork {
		return false
	}
	if time.Since(s.checked) > time.Minute {
		reach := s.Reach
		if reach == nil {
			reach = CheckNetwork
		}
		s.netOpen, s.checked = reach(), time.Now()
	}
	return s.netOpen
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	out := map[string]any{"status": "ok", "languages": Languages()}
	problem := ""
	if err := s.Sandbox.Check(); err != nil {
		problem = "not_root"
	} else if s.networkOpen() {
		problem = "network_open"
	}
	if problem != "" {
		out["status"], out["problem"] = "degraded", problem
	}
	w.Header().Set("Content-Type", "application/json")
	if problem != "" {
		w.WriteHeader(http.StatusServiceUnavailable)
	}
	_ = json.NewEncoder(w).Encode(out)
}

func writeErr(w http.ResponseWriter, code int, key, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": key, "message": msg}})
}

type runBody struct {
	Language string   `json:"language"`
	Source   string   `json:"source"`
	Stdin    string   `json:"stdin"`
	Stdins   []string `json:"stdins"`
}

func (s *Server) run(w http.ResponseWriter, r *http.Request) {
	if s.Token == "" {
		writeErr(w, http.StatusServiceUnavailable, "no_token", "The service has no token configured.")
		return
	}
	got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if subtle.ConstantTimeCompare([]byte(got), []byte(s.Token)) != 1 {
		writeErr(w, http.StatusUnauthorized, "unauthorized", "Missing or wrong token.")
		return
	}
	if err := s.Sandbox.Check(); err != nil {
		writeErr(w, http.StatusServiceUnavailable, "not_isolated", "The service can't run code safely here.")
		return
	}
	if s.networkOpen() { // fail closed: with the network open, a program could call out
		s.log().Error("refusing to run code: the network is open")
		writeErr(w, http.StatusServiceUnavailable, "network_open", "The service refuses to run code while its network is open.")
		return
	}
	var b runBody
	if err := json.NewDecoder(io.LimitReader(r.Body, maxBody)).Decode(&b); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "The request must be JSON.")
		return
	}
	if len(b.Source) > maxSource || len(b.Stdins) > maxStdins {
		writeErr(w, http.StatusRequestEntityTooLarge, "too_large", "The program or the number of inputs is too large.")
		return
	}
	stdins := b.Stdins
	if len(stdins) == 0 {
		stdins = []string{b.Stdin}
	}
	for _, in := range stdins {
		if len(in) > maxStdinKB {
			writeErr(w, http.StatusRequestEntityTooLarge, "too_large", "An input is too large.")
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
	defer cancel()
	resp, err := s.Sandbox.Run(ctx, Request{Language: b.Language, Source: b.Source, Stdins: stdins})
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		writeErr(w, http.StatusServiceUnavailable, "busy", "The runner is busy. Try again.")
		return
	case err != nil && strings.HasPrefix(err.Error(), "unsupported language"):
		writeErr(w, http.StatusBadRequest, "unsupported_language", err.Error())
		return
	case err != nil:
		s.log().Error("run failed", "err", err)
		writeErr(w, http.StatusInternalServerError, "internal", "The run failed.")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}
