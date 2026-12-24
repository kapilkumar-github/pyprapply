package openrouter

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// Message is one chat turn. Content is plain text.
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// StreamRequest is one streamed chat call for a live reply.
type StreamRequest struct {
	Messages  []Message
	MaxTokens int
	// Body holds extra top-level fields, such as "provider" or "reasoning". They override the defaults set here.
	Body map[string]any
}

// Usage is what the provider reported for one call. Cost is in USD and is zero when OpenRouter didn't report it.
type Usage struct {
	Model            string
	PromptTokens     int
	CompletionTokens int
	ReasoningTokens  int
	Cost             float64
}

// Stream sends req and calls onText with each piece of reply text as it arrives.
// It returns the usage from the last chunk. Cancelling ctx stops the read; the provider may still bill the full reply.
// A non-nil error from onText stops the stream and is returned.
func (c *Client) Stream(ctx context.Context, req StreamRequest, onText func(string) error) (Usage, error) {
	payload := map[string]any{
		"models":      c.models,
		"messages":    req.Messages,
		"stream":      true,
		"temperature": 0.7,
	}
	if req.MaxTokens > 0 {
		payload["max_tokens"] = req.MaxTokens
	}
	for k, v := range req.Body {
		payload[k] = v
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return Usage{}, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, bytes.NewReader(body))
	if err != nil {
		return Usage{}, err
	}
	httpReq.Header.Set("Authorization", "Bearer "+c.key)
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")
	httpReq.Header.Set("X-Title", "pypr")
	res, err := c.http.Do(httpReq)
	if err != nil {
		return Usage{}, fmt.Errorf("openrouter: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(res.Body, 4<<10))
		return Usage{}, fmt.Errorf("openrouter: status %d: %s", res.StatusCode, truncate(raw, 300))
	}
	return readStream(res.Body, onText)
}

type streamChunk struct {
	Model   string `json:"model"`
	Choices []struct {
		Delta struct {
			Content string `json:"content"`
		} `json:"delta"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens      int     `json:"prompt_tokens"`
		CompletionTokens  int     `json:"completion_tokens"`
		Cost              float64 `json:"cost"`
		CompletionDetails struct {
			ReasoningTokens int `json:"reasoning_tokens"`
		} `json:"completion_tokens_details"`
	} `json:"usage"`
	// An error can arrive inside a 200 response as a chunk of its own.
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// readStream decodes server-sent events. Lines starting with ":" are keep-alive comments and are skipped.
func readStream(r io.Reader, onText func(string) error) (Usage, error) {
	var usage Usage
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			return usage, nil
		}
		var ch streamChunk
		if err := json.Unmarshal([]byte(data), &ch); err != nil {
			return usage, fmt.Errorf("openrouter: decode chunk: %w", err)
		}
		if ch.Error != nil {
			return usage, fmt.Errorf("openrouter: %s", ch.Error.Message)
		}
		if ch.Model != "" {
			usage.Model = ch.Model
		}
		if ch.Usage != nil {
			usage.PromptTokens = ch.Usage.PromptTokens
			usage.CompletionTokens = ch.Usage.CompletionTokens
			usage.ReasoningTokens = ch.Usage.CompletionDetails.ReasoningTokens
			usage.Cost = ch.Usage.Cost
		}
		for _, choice := range ch.Choices {
			if choice.Delta.Content == "" {
				continue
			}
			if err := onText(choice.Delta.Content); err != nil {
				return usage, err
			}
		}
	}
	if err := sc.Err(); err != nil {
		return usage, fmt.Errorf("openrouter: %w", err)
	}
	return usage, errors.New("openrouter: stream ended without [DONE]")
}
