package openrouter

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestReadStream(t *testing.T) {
	in := strings.Join([]string{
		": OPENROUTER PROCESSING",
		`data: {"model":"m1","choices":[{"delta":{"content":"Hello"}}]}`,
		"",
		`data: {"choices":[{"delta":{"content":" there."}}]}`,
		`data: {"choices":[],"usage":{"prompt_tokens":120,"completion_tokens":7,"cost":0.0002,"completion_tokens_details":{"reasoning_tokens":0}}}`,
		"data: [DONE]",
	}, "\n")
	var got strings.Builder
	usage, err := readStream(strings.NewReader(in), func(s string) error { got.WriteString(s); return nil })
	if err != nil {
		t.Fatal(err)
	}
	if got.String() != "Hello there." {
		t.Errorf("text %q", got.String())
	}
	if usage.Model != "m1" || usage.PromptTokens != 120 || usage.CompletionTokens != 7 || usage.Cost != 0.0002 {
		t.Errorf("usage %+v", usage)
	}
}

func TestReadStreamErrorInside200(t *testing.T) {
	in := "data: {\"choices\":[{\"delta\":{\"content\":\"Hi\"}}]}\ndata: {\"error\":{\"message\":\"provider overloaded\"}}\n"
	_, err := readStream(strings.NewReader(in), func(string) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "provider overloaded") {
		t.Fatalf("want provider error, got %v", err)
	}
}

func TestReadStreamNoDone(t *testing.T) {
	_, err := readStream(strings.NewReader("data: {\"choices\":[{\"delta\":{\"content\":\"Hi\"}}]}\n"), func(string) error { return nil })
	if err == nil {
		t.Fatal("want error for a stream that was cut off")
	}
}

func TestReadStreamCallbackError(t *testing.T) {
	stop := errors.New("stop")
	in := "data: {\"choices\":[{\"delta\":{\"content\":\"Hi\"}}]}\ndata: [DONE]\n"
	if _, err := readStream(strings.NewReader(in), func(string) error { return stop }); !errors.Is(err, stop) {
		t.Fatalf("want callback error, got %v", err)
	}
}

func TestStreamRequest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer k" {
			t.Errorf("auth header %q", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n"))
	}))
	defer srv.Close()
	c := New("k", []string{"a/b"})
	c.url = srv.URL
	var got string
	if _, err := c.Stream(context.Background(), StreamRequest{Messages: []Message{{Role: "user", Content: "hi"}}, MaxTokens: 10}, func(s string) error { got += s; return nil }); err != nil {
		t.Fatal(err)
	}
	if got != "ok" {
		t.Errorf("got %q", got)
	}
}

func TestStreamStatusError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "no credit", http.StatusPaymentRequired) }))
	defer srv.Close()
	c := New("k", nil)
	c.url = srv.URL
	if _, err := c.Stream(context.Background(), StreamRequest{}, func(string) error { return nil }); err == nil || !strings.Contains(err.Error(), "402") {
		t.Fatalf("want 402 error, got %v", err)
	}
}
