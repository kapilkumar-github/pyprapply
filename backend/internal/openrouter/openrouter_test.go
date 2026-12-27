package openrouter

import "testing"

func TestJSONObject(t *testing.T) {
	if got := jsonObject("```json\n{\"a\":1}\n```"); got != `{"a":1}` {
		t.Errorf("got %q", got)
	}
}

func TestSetModels(t *testing.T) {
	c := New("k", []string{"a", "b"})
	p := map[string]any{}
	c.setModels(p)
	if got, ok := p["models"].([]string); !ok || len(got) != 2 || p["model"] != nil {
		t.Errorf("OpenRouter body: %v", p)
	}
	p = map[string]any{}
	c.WithURL("http://127.0.0.1:1/v1/chat/completions").setModels(p)
	if p["model"] != "a" || p["models"] != nil {
		t.Errorf("custom address body: %v", p)
	}
	if c.WithURL("").url != chatURL {
		t.Error("an empty address must keep OpenRouter")
	}
}
