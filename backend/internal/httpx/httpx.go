// Package httpx holds JSON request/response helpers and middleware shared by handlers.
package httpx

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"runtime/debug"
	"sync/atomic"
	"time"
)

const maxBodyBytes = 1 << 20

type errorBody struct {
	Error APIError `json:"error"`
}

type APIError struct {
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Fields  map[string]string `json:"fields,omitempty"`
}

func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}

func WriteError(w http.ResponseWriter, status int, code, message string) {
	WriteJSON(w, status, errorBody{APIError{Code: code, Message: message}})
}

func WriteValidation(w http.ResponseWriter, fields map[string]string) {
	WriteJSON(w, http.StatusUnprocessableEntity, errorBody{APIError{
		Code: "validation_failed", Message: "Please fix the highlighted fields.", Fields: fields,
	}})
}

// DecodeJSON reads a size-limited JSON body into dst. It writes the error response itself and returns false on failure.
func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	return DecodeJSONLimit(w, r, dst, maxBodyBytes)
}

// DecodeJSONLimit is DecodeJSON with a custom body size limit, for endpoints that take uploads.
func DecodeJSONLimit(w http.ResponseWriter, r *http.Request, dst any, limit int64) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			WriteError(w, http.StatusRequestEntityTooLarge, "body_too_large", "Request body is too large.")
		} else {
			WriteError(w, http.StatusBadRequest, "invalid_json", "Request body must be valid JSON.")
		}
		return false
	}
	if dec.Decode(&struct{}{}) != io.EOF {
		WriteError(w, http.StatusBadRequest, "invalid_json", "Request body must contain a single JSON value.")
		return false
	}
	return true
}

// RequireJSON rejects state-changing requests that are not application/json.
// Browsers cannot send that content type cross-site without a CORS preflight, which this API never grants,
// so together with SameSite=Lax cookies this blocks CSRF.
func RequireJSON(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if mt != "application/json" {
				WriteError(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "Content-Type must be application/json.")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
	bytes  int
	reqID  string
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Write(b []byte) (int, error) {
	n, err := s.ResponseWriter.Write(b)
	s.bytes += n
	return n, err
}

// Unwrap lets http.ResponseController reach the real writer (flush, deadlines).
func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

// RequestID returns the id of the request w answers, for correlating error logs with the request line.
func (s *statusRecorder) RequestID() string { return s.reqID }

// reqInfo is the per-request log context. Handlers fill in the user once it is known.
type reqInfo struct {
	id   string
	user atomic.Pointer[string]
}

type reqInfoKey struct{}

func infoFrom(ctx context.Context) *reqInfo {
	i, _ := ctx.Value(reqInfoKey{}).(*reqInfo)
	return i
}

// SetUser records the signed-in user on the request log line and on every Event of the request.
func SetUser(ctx context.Context, id string) {
	if i := infoFrom(ctx); i != nil {
		i.user.Store(&id)
	}
}

// RequestID returns the id of the request ctx belongs to, or "" outside a request.
func RequestID(ctx context.Context) string {
	if i := infoFrom(ctx); i != nil {
		return i.id
	}
	return ""
}

func (i *reqInfo) userID() string {
	if u := i.user.Load(); u != nil {
		return *u
	}
	return ""
}

// Event logs one business event ("auth.login", "resume.pdf"...). It carries the request id and user, never
// emails, names, tokens or document text. kv are extra slog key/value pairs.
func Event(ctx context.Context, log *slog.Logger, name string, kv ...any) {
	log.Log(ctx, slog.LevelInfo, "event", append([]any{"event", name, "req", RequestID(ctx), "user", userOf(ctx)}, kv...)...)
}

// EventWarn is Event for expected failures a person may need to look at (a rejected login, a failed import).
func EventWarn(ctx context.Context, log *slog.Logger, name string, kv ...any) {
	log.Log(ctx, slog.LevelWarn, "event", append([]any{"event", name, "req", RequestID(ctx), "user", userOf(ctx)}, kv...)...)
}

func userOf(ctx context.Context) string {
	if i := infoFrom(ctx); i != nil {
		return i.userID()
	}
	return ""
}

func newRequestID() string { return rand.Text()[:12] }

// Logging logs one line per request (level follows the status: 5xx error, 4xx warn), recovers panics with a stack,
// and gives every request an id that is also returned in the X-Request-Id header.
func Logging(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		info := &reqInfo{id: newRequestID()}
		r = r.WithContext(context.WithValue(r.Context(), reqInfoKey{}, info))
		w.Header().Set("X-Request-Id", info.id)
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK, reqID: info.id}
		defer func() {
			if p := recover(); p != nil {
				log.Error("panic", "req", info.id, "user", info.userID(), "err", p, "path", r.URL.Path, "stack", string(debug.Stack()))
				WriteError(rec, http.StatusInternalServerError, "internal", "Something went wrong.")
			}
			level := slog.LevelInfo
			switch {
			case rec.status >= 500:
				level = slog.LevelError
			case rec.status >= 400:
				level = slog.LevelWarn
			}
			route := r.Pattern // set by the mux on this same request
			if route == "" {
				route = "unmatched"
			}
			log.Log(r.Context(), level, "request", "req", info.id, "method", r.Method, "route", route, "path", r.URL.Path,
				"status", rec.status, "dur", time.Since(start), "bytes", rec.bytes, "user", info.userID())
		}()
		next.ServeHTTP(rec, r)
	})
}

func Internal(w http.ResponseWriter, log *slog.Logger, err error) {
	req := ""
	if r, ok := w.(interface{ RequestID() string }); ok {
		req = r.RequestID()
	}
	log.Error("internal error", "req", req, "err", err)
	WriteError(w, http.StatusInternalServerError, "internal", "Something went wrong.")
}
