package provider

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// fakeHTTP は送ったリクエストを記録し、用意したレスポンスを順に返す。
type fakeHTTP struct {
	responses []*http.Response
	requests  []*http.Request
	bodies    []map[string]any
}

func (f *fakeHTTP) Do(req *http.Request) (*http.Response, error) {
	f.requests = append(f.requests, req)
	raw, _ := io.ReadAll(req.Body)
	var body map[string]any
	_ = json.Unmarshal(raw, &body)
	f.bodies = append(f.bodies, body)
	res := f.responses[0]
	if len(f.responses) > 1 {
		f.responses = f.responses[1:]
	}
	return res, nil
}

func jsonResponse(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}
}

var ddConfig = DatadogConfig{Site: "us5.datadoghq.com", APIKey: "dd-api", AppKey: "dd-app"}

func TestDatadogFetch(t *testing.T) {
	start := time.Date(2026, 10, 3, 9, 0, 0, 0, time.UTC)
	q := LogQuery{LogGroup: "prod-api", StartTime: start, EndTime: start.Add(time.Hour), FilterPattern: "ERROR", Limit: 1000}

	t.Run("Logs Search API に service フィルタと時間窓で問い合わせ、イベントへ変換する", func(t *testing.T) {
		h := &fakeHTTP{responses: []*http.Response{jsonResponse(200, `{"data":[
			{"attributes":{"timestamp":"2026-10-03T09:58:00Z","message":"TimeoutError: api"}},
			{"attributes":{"timestamp":"2026-10-03T09:59:00+09:00","message":"OOM killed"}}]}`)}}
		p, _ := NewDatadogProvider(h, ddConfig)
		res, err := p.Fetch(ctx, q)
		if err != nil || len(res.Events) != 2 || res.Truncated || res.Events[0].Message != "TimeoutError: api" ||
			!res.Events[1].Timestamp.Equal(time.Date(2026, 10, 3, 0, 59, 0, 0, time.UTC)) {
			t.Fatalf("got %+v, %v", res, err)
		}
		req := h.requests[0]
		if req.URL.String() != "https://us5.datadoghq.com/api/v2/logs/events/search" || req.Method != "POST" ||
			req.Header.Get("DD-API-KEY") != "dd-api" || req.Header.Get("DD-APPLICATION-KEY") != "dd-app" || req.Header.Get("content-type") != "application/json" {
			t.Fatalf("request %+v", req)
		}
		body := h.bodies[0]
		filter := body["filter"].(map[string]any)
		if filter["query"] != "service:prod-api ERROR" || filter["from"] != "2026-10-03T09:00:00.000Z" || filter["to"] != "2026-10-03T10:00:00.000Z" ||
			body["page"].(map[string]any)["limit"] != float64(1000) || body["sort"] != "timestamp" {
			t.Fatalf("body %+v", body)
		}
	})
	t.Run("filterPattern が空なら service 指定のみ", func(t *testing.T) {
		h := &fakeHTTP{responses: []*http.Response{jsonResponse(200, `{"data":[]}`)}}
		p, _ := NewDatadogProvider(h, ddConfig)
		q2 := q
		q2.FilterPattern = ""
		_, _ = p.Fetch(ctx, q2)
		if h.bodies[0]["filter"].(map[string]any)["query"] != "service:prod-api" {
			t.Fatalf("body %+v", h.bodies[0])
		}
	})
	t.Run("nextLogId が続く限りページングし、limit 到達で truncated", func(t *testing.T) {
		h := &fakeHTTP{responses: []*http.Response{
			jsonResponse(200, `{"data":[{"attributes":{"timestamp":"2026-10-03T09:58:00Z","message":"a"}},{"attributes":{"timestamp":"2026-10-03T09:58:30Z","message":"b"}}],"meta":{"page":{"nextLogId":"cursor-1"}}}`),
			jsonResponse(200, `{"data":[{"attributes":{"timestamp":"2026-10-03T09:59:00Z","message":"c"}}],"meta":{"page":{"nextLogId":"cursor-2"}}}`),
		}}
		p, _ := NewDatadogProvider(h, ddConfig)
		q2 := q
		q2.Limit = 3
		res, _ := p.Fetch(ctx, q2)
		if len(res.Events) != 3 || !res.Truncated || len(h.requests) != 2 || h.bodies[1]["page"].(map[string]any)["cursor"] != "cursor-1" {
			t.Fatalf("got %+v, bodies %+v", res, h.bodies)
		}
	})
	t.Run("limit 未満でカーソルが尽きたら truncated false", func(t *testing.T) {
		h := &fakeHTTP{responses: []*http.Response{jsonResponse(200, `{"data":[{"attributes":{"timestamp":"2026-10-03T09:58:00Z","message":"a"}}],"meta":{"page":{}}}`)}}
		p, _ := NewDatadogProvider(h, ddConfig)
		res, _ := p.Fetch(ctx, q)
		if res.Truncated || len(h.requests) != 1 {
			t.Fatalf("got %+v", res)
		}
	})
	t.Run("非 2xx はステータスを含むエラー", func(t *testing.T) {
		h := &fakeHTTP{responses: []*http.Response{jsonResponse(403, `{"errors":[{"detail":"Forbidden"}]}`)}}
		p, _ := NewDatadogProvider(h, ddConfig)
		if _, err := p.Fetch(ctx, q); err == nil || !strings.Contains(err.Error(), "Datadog API エラー (403)") {
			t.Fatalf("got %v", err)
		}
	})
}

func TestDatadogKeysRequired(t *testing.T) {
	if _, err := NewDatadogProvider(&fakeHTTP{}, DatadogConfig{Site: "x", AppKey: "a"}); err == nil || !strings.Contains(err.Error(), "DD_API_KEY") {
		t.Fatalf("got %v", err)
	}
	if _, err := NewDatadogProvider(&fakeHTTP{}, DatadogConfig{Site: "x", APIKey: "a"}); err == nil || !strings.Contains(err.Error(), "DD_APP_KEY") {
		t.Fatalf("got %v", err)
	}
}

func TestDatadogListGroupNames(t *testing.T) {
	h := &fakeHTTP{responses: []*http.Response{jsonResponse(200, `{"groups":[{"by":{"service":"prod-api"}},{"by":{"service":"prod-batch"}},{"by":{}}]}`)}}
	p, _ := NewDatadogProvider(h, ddConfig)
	names, err := p.ListGroupNames(ctx, "prod")
	if err != nil || strings.Join(names, ",") != "prod-api,prod-batch" {
		t.Fatalf("got %v, %v", names, err)
	}
	body := h.bodies[0]
	if h.requests[0].URL.Path != "/api/v2/logs/analytics/aggregate" || body["filter"].(map[string]any)["query"] != "service:prod*" ||
		body["group_by"].([]any)[0].(map[string]any)["facet"] != "service" {
		t.Fatalf("body %+v", body)
	}
}
