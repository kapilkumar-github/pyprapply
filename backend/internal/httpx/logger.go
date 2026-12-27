package httpx

import (
	"io"
	"log/slog"
	"time"
)

// NewLogger builds the process logger. format "json" writes one JSON object per line with the field names
// "severity" and "message", which log tools can filter on. Anything else writes human-readable text, for local development.
func NewLogger(w io.Writer, format string) *slog.Logger {
	if format != "json" {
		return slog.New(slog.NewTextHandler(w, nil))
	}
	return slog.New(slog.NewJSONHandler(w, &slog.HandlerOptions{ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
		if len(groups) > 0 {
			return a
		}
		switch a.Key {
		case slog.LevelKey:
			a.Key = "severity"
			if l, ok := a.Value.Any().(slog.Level); ok && l == slog.LevelWarn {
				a.Value = slog.StringValue("WARNING")
			}
		case slog.MessageKey:
			a.Key = "message"
		}
		if d, ok := a.Value.Any().(time.Duration); ok {
			a.Key += "_ms"
			a.Value = slog.Float64Value(float64(d.Microseconds()) / 1000)
		}
		return a
	}}))
}
