package voice

import (
	"context"
	"errors"
	"time"

	"pypr/backend/internal/openrouter"
)

// OpenRouterConductor streams replies from OpenRouter with the settings in PRD section 7.2: no reasoning, a price ceiling,
// no provider that keeps data, and a second model if the first gives no word within FirstTokenWait.
type OpenRouterConductor struct {
	Primary, Backup *openrouter.Client
	MaxPriceIn      float64
	MaxPriceOut     float64
	MaxTokens       int
	FirstTokenWait  time.Duration
}

func (c OpenRouterConductor) body() map[string]any {
	in, out := c.MaxPriceIn, c.MaxPriceOut
	if in == 0 {
		in = 0.10
	}
	if out == 0 {
		out = 0.60
	}
	return map[string]any{
		"reasoning": map[string]any{"enabled": false},
		"provider": map[string]any{
			"sort": "latency", "max_price": map[string]float64{"prompt": in, "completion": out},
			"data_collection": "deny", "require_parameters": true,
		},
	}
}

func messages(in TurnInput) []openrouter.Message {
	m := []openrouter.Message{{Role: "system", Content: in.System}}
	for _, h := range RecentMessages(in.History, 30) {
		if h.Role == "user" {
			m = append(m, openrouter.Message{Role: "user", Content: Wrap(h.Text)})
		} else {
			m = append(m, openrouter.Message{Role: "assistant", Content: h.Text})
		}
	}
	if in.Opening || len(in.History) == 0 {
		line := in.OpeningLine
		if line == "" {
			line = OpeningLine
		}
		m = append(m, openrouter.Message{Role: "user", Content: line})
	}
	return m
}

func (c OpenRouterConductor) Reply(ctx context.Context, in TurnInput, out func(string) error) (openrouter.Usage, error) {
	req := openrouter.StreamRequest{Messages: messages(in), MaxTokens: max(c.MaxTokens, 160), Body: c.body()}
	wait := c.FirstTokenWait
	if wait == 0 {
		wait = 2500 * time.Millisecond
	}
	// First try. If nothing has been said yet when the wait is over, stop it and ask the backup. Never both: once a word has
	// gone to the speaker, the first answer is the one that stands.
	first, cancel := context.WithCancel(ctx)
	defer cancel()
	started := make(chan struct{})
	var once = make(chan struct{}, 1)
	timer := time.AfterFunc(wait, func() {
		select {
		case <-started:
		default:
			once <- struct{}{}
			cancel()
		}
	})
	defer timer.Stop()
	spoke := false
	usage, err := c.Primary.Stream(first, req, func(t string) error {
		if !spoke {
			spoke = true
			close(started)
			timer.Stop()
		}
		return out(t)
	})
	if err == nil || spoke || c.Backup == nil || ctx.Err() != nil {
		return usage, err
	}
	select {
	case <-once: // timed out with nothing said: fall through
	default: // failed on its own with nothing said: also try the backup
	}
	if err != nil && errors.Is(err, context.Canceled) && ctx.Err() != nil {
		return usage, err
	}
	return c.Backup.Stream(ctx, req, out)
}
