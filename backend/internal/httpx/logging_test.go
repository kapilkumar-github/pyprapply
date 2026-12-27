package httpx

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func logLines(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if l == "" {
			continue
		}
		m := map[string]any{}
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("bad log line %q: %v", l, err)
		}
		out = append(out, m)
	}
	return out
}

func TestLoggingRequestLine(t *testing.T) {
	cases := []struct {
		name     string
		status   int
		severity string
	}{{"ok", 200, "INFO"}, {"client error", 404, "WARNING"}, {"server error", 502, "ERROR"}}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var buf bytes.Buffer
			log := NewLogger(&buf, "json")
			mux := http.NewServeMux()
			mux.HandleFunc("GET /api/things/{id}", func(w http.ResponseWriter, r *http.Request) {
				SetUser(r.Context(), "user-1")
				Event(r.Context(), log, "thing.read", "thing", r.PathValue("id"))
				w.WriteHeader(c.status)
				_, _ = w.Write([]byte("hello"))
			})
			rec := httptest.NewRecorder()
			Logging(log, RequireJSON(mux)).ServeHTTP(rec, httptest.NewRequest("GET", "/api/things/42", nil))

			lines := logLines(t, &buf)
			if len(lines) != 2 {
				t.Fatalf("want event + request lines, got %d: %s", len(lines), buf.String())
			}
			ev, req := lines[0], lines[1]
			id := rec.Header().Get("X-Request-Id")
			if id == "" || ev["req"] != id || req["req"] != id {
				t.Fatalf("request id not shared: header=%q event=%v request=%v", id, ev["req"], req["req"])
			}
			if ev["event"] != "thing.read" || ev["user"] != "user-1" || ev["severity"] != "INFO" {
				t.Fatalf("event line: %v", ev)
			}
			if req["route"] != "GET /api/things/{id}" || req["path"] != "/api/things/42" || req["user"] != "user-1" {
				t.Fatalf("request line: %v", req)
			}
			if req["severity"] != c.severity || req["message"] != "request" || req["status"] != float64(c.status) || req["bytes"] != float64(5) {
				t.Fatalf("request line: %v", req)
			}
			if _, ok := req["dur_ms"]; !ok {
				t.Fatalf("missing dur_ms: %v", req)
			}
		})
	}
}

func TestLoggingPanicKeepsRequestID(t *testing.T) {
	var buf bytes.Buffer
	log := NewLogger(&buf, "json")
	h := Logging(log, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") }))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/x", nil))
	if rec.Code != 500 {
		t.Fatalf("status %d", rec.Code)
	}
	lines := logLines(t, &buf)
	if lines[0]["message"] != "panic" || lines[0]["err"] != "boom" || !strings.Contains(lines[0]["stack"].(string), "logging_test.go") {
		t.Fatalf("panic line: %v", lines[0])
	}
	if lines[1]["severity"] != "ERROR" || lines[1]["route"] != "unmatched" {
		t.Fatalf("request line: %v", lines[1])
	}
}

func TestInternalLogsRequestID(t *testing.T) {
	var buf bytes.Buffer
	log := NewLogger(&buf, "json")
	h := Logging(log, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { Internal(w, log, assertErr("db down")) }))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/x", nil))
	first := logLines(t, &buf)[0]
	if first["message"] != "internal error" || first["req"] != rec.Header().Get("X-Request-Id") || first["err"] != "db down" {
		t.Fatalf("internal line: %v", first)
	}
}

type assertErr string

func (e assertErr) Error() string { return string(e) }

func TestTextLoggerIsDefault(t *testing.T) {
	var buf bytes.Buffer
	NewLogger(&buf, "").Info("hi", "a", 1)
	if !strings.Contains(buf.String(), "msg=hi") {
		t.Fatalf("not text: %s", buf.String())
	}
	_ = slog.LevelInfo
}
