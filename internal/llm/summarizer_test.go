package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

type fakeHTTP struct {
	status int
	body   string
	req    *http.Request
	sent   map[string]any
}

func (f *fakeHTTP) Do(req *http.Request) (*http.Response, error) {
	f.req = req
	raw, _ := io.ReadAll(req.Body)
	_ = json.Unmarshal(raw, &f.sent)
	return &http.Response{StatusCode: f.status, Body: io.NopCloser(strings.NewReader(f.body))}, nil
}

func TestAnthropicSummarizer(t *testing.T) {
	h := &fakeHTTP{status: 200, body: `{"content":[{"type":"text","text":"要約"},{"type":"tool_use"},{"type":"text","text":"です"}]}`}
	s, err := NewAnthropicSummarizer(h, AnthropicConfig{APIKey: "sk-test", Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	text, err := s.Summarize(context.Background(), []any{map[string]any{"logGroup": "g"}})
	if err != nil || text != "要約です" {
		t.Fatalf("got %q, %v", text, err)
	}
	if h.req.URL.String() != "https://api.anthropic.com/v1/messages" || h.req.Header.Get("x-api-key") != "sk-test" || h.req.Header.Get("anthropic-version") != "2023-06-01" {
		t.Fatalf("request %+v", h.req)
	}
	msgs := h.sent["messages"].([]any)
	content := msgs[0].(map[string]any)["content"].(string)
	if h.sent["model"] != "m" || h.sent["max_tokens"] != float64(1024) || !strings.Contains(content, `{"logGroup":"g"}`) || !strings.Contains(h.sent["system"].(string), "SRE") {
		t.Fatalf("body %+v", h.sent)
	}

	h = &fakeHTTP{status: 401, body: `{}`}
	s, _ = NewAnthropicSummarizer(h, AnthropicConfig{APIKey: "x", Model: "m"})
	if _, err := s.Summarize(context.Background(), nil); err == nil || !strings.Contains(err.Error(), "LLM API エラー (401)") {
		t.Fatalf("got %v", err)
	}
	if _, err := NewAnthropicSummarizer(h, AnthropicConfig{}); err == nil || !strings.Contains(err.Error(), "ANTHROPIC_API_KEY") {
		t.Fatalf("got %v", err)
	}
}
