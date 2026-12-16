package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// HTTPDoer は http.Client の Do だけに絞ったもの (テストで差し替える)。
type HTTPDoer interface {
	Do(req *http.Request) (*http.Response, error)
}

// Summarizer は --ai で集計結果を要約するクライアントの契約。
type Summarizer interface {
	// Summarize は JSON として安全な集計スナップショットを受け取り、自然言語の要約を返す。
	Summarize(ctx context.Context, snapshot []any) (string, error)
}

// AnthropicConfig は API キーとモデル。API キーは ANTHROPIC_API_KEY 環境変数からだけ渡す。
type AnthropicConfig struct {
	APIKey string
	Model  string
}

// DefaultModel は TB_AI_MODEL が未設定のときのモデル。
const DefaultModel = "claude-sonnet-5-5"

const messagesURL = "https://api.anthropic.com/v1/messages"

const systemPrompt = "あなたは SRE 向けログ分析アシスタントです。入力されるのは CloudWatch Logs のエラー集計" +
	"(正規化済みパターン・出現回数・時間窓) です。生ログは含まれません。" +
	"日本語で、上位パターンの傾向・注意すべき異常・次の調査アクションを簡潔に要約してください。"

// AnthropicSummarizer は Anthropic Messages API で集計結果を要約する。
type AnthropicSummarizer struct {
	http   HTTPDoer
	config AnthropicConfig
}

// NewAnthropicSummarizer は API キーがあることを確かめて作る。
func NewAnthropicSummarizer(doer HTTPDoer, cfg AnthropicConfig) (*AnthropicSummarizer, error) {
	if cfg.APIKey == "" {
		return nil, errors.New("ANTHROPIC_API_KEY が未設定です (--ai には ANTHROPIC_API_KEY が必要です)")
	}
	return &AnthropicSummarizer{http: doer, config: cfg}, nil
}

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type messagesRequest struct {
	Model     string    `json:"model"`
	MaxTokens int       `json:"max_tokens"`
	System    string    `json:"system"`
	Messages  []message `json:"messages"`
}

type messagesResponse struct {
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
}

// Summarize はスナップショットを送って要約テキストを受け取る。
func (s *AnthropicSummarizer) Summarize(ctx context.Context, snapshot []any) (string, error) {
	snap, err := json.Marshal(snapshot)
	if err != nil {
		return "", err
	}
	body, err := json.Marshal(messagesRequest{
		Model:     s.config.Model,
		MaxTokens: 1024,
		System:    systemPrompt,
		Messages:  []message{{Role: "user", Content: "次のエラー集計を要約してください:\n" + string(snap)}},
	})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, messagesURL, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("x-api-key", s.config.APIKey)
	req.Header.Set("anthropic-version", "2023-06-01")
	req.Header.Set("content-type", "application/json")
	res, err := s.http.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return "", fmt.Errorf("LLM API エラー (%d) : /v1/messages", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if err != nil {
		return "", err
	}
	var payload messagesResponse
	if err := json.Unmarshal(data, &payload); err != nil {
		return "", err
	}
	var b strings.Builder
	for _, part := range payload.Content {
		if part.Type == "text" {
			b.WriteString(part.Text)
		}
	}
	return b.String(), nil
}
