package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/y-maeda1116/toil-buster-cli/internal/core"
)

// HTTPDoer は http.Client の Do だけに絞ったもの (テストで差し替える)。
type HTTPDoer interface {
	Do(req *http.Request) (*http.Response, error)
}

// DatadogConfig は Datadog の接続先と認証情報。認証情報は環境変数からだけ渡す。
type DatadogConfig struct {
	Site   string
	APIKey string
	AppKey string
}

const searchPageMax = 1000

// レスポンス本文の読み込み上限。
const maxResponseBytes = 32 << 20

// DatadogProvider は Datadog Log Management を LogProvider として扱う。
// 「ロググループ」は Datadog の service に対応付ける。
type DatadogProvider struct {
	http   HTTPDoer
	config DatadogConfig
}

// NewDatadogProvider は API キーと App キーがそろっていることを確かめて作る。
func NewDatadogProvider(doer HTTPDoer, cfg DatadogConfig) (*DatadogProvider, error) {
	if cfg.APIKey == "" {
		return nil, errors.New("DD_API_KEY が未設定です (--provider datadog には DD_API_KEY が必要です)")
	}
	if cfg.AppKey == "" {
		return nil, errors.New("DD_APP_KEY が未設定です (--provider datadog には DD_APP_KEY が必要です)")
	}
	return &DatadogProvider{http: doer, config: cfg}, nil
}

type searchRequest struct {
	Filter searchFilter `json:"filter"`
	Page   searchPage   `json:"page"`
	Sort   string       `json:"sort"`
}

type searchFilter struct {
	Query string `json:"query"`
	From  string `json:"from"`
	To    string `json:"to"`
}

type searchPage struct {
	Limit  int    `json:"limit"`
	Cursor string `json:"cursor,omitempty"`
}

type searchResponse struct {
	Data []struct {
		Attributes struct {
			Timestamp string `json:"timestamp"`
			Message   string `json:"message"`
		} `json:"attributes"`
	} `json:"data"`
	Meta struct {
		Page struct {
			NextLogID string `json:"nextLogId"`
		} `json:"page"`
	} `json:"meta"`
}

// ISOMillis は JavaScript の Date#toISOString と同じ UTC のミリ秒付き表記にする。
func ISOMillis(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000Z")
}

// Fetch は Logs Search API で service のログを取得する。
func (p *DatadogProvider) Fetch(ctx context.Context, q LogQuery) (FetchResult, error) {
	var events []core.LogEvent
	cursor := ""
	for {
		body := searchRequest{
			Filter: searchFilter{
				Query: buildSearchQuery(q.LogGroup, q.FilterPattern),
				From:  ISOMillis(q.StartTime),
				To:    ISOMillis(q.EndTime),
			},
			Page: searchPage{Limit: min(searchPageMax, q.Limit-len(events)), Cursor: cursor},
			Sort: "timestamp",
		}
		var resp searchResponse
		if err := p.request(ctx, "/api/v2/logs/events/search", body, &resp); err != nil {
			return FetchResult{}, err
		}
		for _, entry := range resp.Data {
			ts, err := time.Parse(time.RFC3339Nano, entry.Attributes.Timestamp)
			if err != nil {
				return FetchResult{}, fmt.Errorf("Datadog の timestamp を解釈できません: %q", entry.Attributes.Timestamp)
			}
			events = append(events, core.LogEvent{Timestamp: ts.UTC().Truncate(time.Millisecond), Message: entry.Attributes.Message})
			if len(events) >= q.Limit {
				break
			}
		}
		cursor = resp.Meta.Page.NextLogID
		// limit 到達で打ち切った場合のみ truncated (カーソルが尽きた取得は打ち切りではない)。
		if cursor == "" || len(events) >= q.Limit {
			return FetchResult{Events: events, Truncated: len(events) >= q.Limit && cursor != ""}, nil
		}
	}
}

// ListGroupNames は aggregate API の group_by で service 一覧を取得する。
func (p *DatadogProvider) ListGroupNames(ctx context.Context, prefix string) ([]string, error) {
	body := map[string]any{
		"filter":   map[string]string{"query": "service:" + prefix + "*", "from": "now-1d", "to": "now"},
		"group_by": []map[string]any{{"facet": "service", "limit": 100}},
	}
	var resp struct {
		Groups []struct {
			By map[string]any `json:"by"`
		} `json:"groups"`
	}
	if err := p.request(ctx, "/api/v2/logs/analytics/aggregate", body, &resp); err != nil {
		return nil, err
	}
	var names []string
	for _, g := range resp.Groups {
		if v, ok := g.By["service"]; ok && v != nil {
			if s := fmt.Sprint(v); s != "" {
				names = append(names, s)
			}
		}
	}
	return names, nil
}

func (p *DatadogProvider) request(ctx context.Context, path string, body, out any) error {
	payload, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+p.config.Site+path, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("DD-API-KEY", p.config.APIKey)
	req.Header.Set("DD-APPLICATION-KEY", p.config.AppKey)
	req.Header.Set("content-type", "application/json")
	res, err := p.http.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return fmt.Errorf("Datadog API エラー (%d) : %s", res.StatusCode, path)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxResponseBytes))
	if err != nil {
		return err
	}
	return json.Unmarshal(data, out)
}

// CloudWatch の filter 構文 (?TERM / /.../ など) は Datadog に翻訳しない。
// 空でない場合は自由文として service 条件と AND で結合する。
func buildSearchQuery(logGroup, filterPattern string) string {
	if filterPattern == "" {
		return "service:" + logGroup
	}
	return "service:" + logGroup + " " + filterPattern
}
