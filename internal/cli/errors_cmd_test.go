package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aws/smithy-go"

	"github.com/y-maeda1116/toil-buster-cli/internal/core"
	"github.com/y-maeda1116/toil-buster-cli/internal/llm"
	"github.com/y-maeda1116/toil-buster-cli/internal/provider"
)

func TestErrorsSkeleton(t *testing.T) {
	h := newHarness(t, &fakeProvider{})
	r := h.run("--help")
	expectCode(t, r, 0)
	expectContains(t, r.stdout, "tb", "errors")
	r = h.run("--version")
	expectCode(t, r, 0)
	if strings.TrimSpace(r.stdout) != "0.1.0" {
		t.Fatalf("version %q", r.stdout)
	}
	r = h.run("--bogus")
	if r.code == 0 {
		t.Fatal("未知のオプションは 0 以外")
	}
	r = h.run("errors", "--help")
	expectCode(t, r, 0)
	expectContains(t, r.stdout, "errors [group]", "ANTHROPIC_API_KEY") // 外部送信の内容を --help に明記
}

func TestErrorsDefaults(t *testing.T) {
	p := &fakeProvider{results: []provider.FetchResult{okResult}}
	h := newHarness(t, p)
	r := h.run("errors", "prod-api")
	expectCode(t, r, 0)
	q := p.queries[0]
	if len(p.queries) != 1 || q.LogGroup != "prod-api" || q.FilterPattern != "?ERROR ?Error ?error" || q.Limit != 1000 || !q.StartTime.Equal(now.Add(-15*time.Minute)) {
		t.Fatalf("query %+v", q)
	}
	expectContains(t, r.stdout, "timeout id=<num>", "Log Group: prod-api")
	if h.selections[0] != (provider.Selection{}) {
		t.Fatalf("selection %+v", h.selections[0])
	}
}

func TestErrorsConfigAndOptions(t *testing.T) {
	t.Run("--time とエイリアス・defaults が反映される", func(t *testing.T) {
		p := &fakeProvider{results: []provider.FetchResult{okResult}}
		h := newHarness(t, p).withConfig(t, `{"aliases":{"prod-api":"/aws/lambda/prod-api"},"defaults":{"top":1,"region":"ap-northeast-1","profile":"cfg"}}`)
		expectCode(t, h.run("errors", "prod-api", "--time", "10m"), 0)
		if p.queries[0].LogGroup != "/aws/lambda/prod-api" || !p.queries[0].StartTime.Equal(now.Add(-10*time.Minute)) {
			t.Fatalf("query %+v", p.queries[0])
		}
		if h.selections[0].Region != "ap-northeast-1" || h.selections[0].Profile != "cfg" {
			t.Fatalf("selection %+v", h.selections[0])
		}
	})
	t.Run("--profile/--region を providerFactory へ渡す", func(t *testing.T) {
		h := newHarness(t, &fakeProvider{results: []provider.FetchResult{okResult}})
		expectCode(t, h.run("errors", "g", "--profile", "prod", "--region", "ap-northeast-1"), 0)
		if h.selections[0] != (provider.Selection{Region: "ap-northeast-1", Profile: "prod"}) {
			t.Fatalf("selection %+v", h.selections[0])
		}
	})
	t.Run("--filter は level 由来のパターンを上書きする", func(t *testing.T) {
		p := &fakeProvider{results: []provider.FetchResult{okResult}}
		expectCode(t, newHarness(t, p).run("errors", "g", "--filter", `{ $.level = "ERROR" }`), 0)
		if p.queries[0].FilterPattern != `{ $.level = "ERROR" }` {
			t.Fatal(p.queries[0].FilterPattern)
		}
	})
	t.Run("--level WARN,ERROR", func(t *testing.T) {
		p := &fakeProvider{results: []provider.FetchResult{okResult}}
		expectCode(t, newHarness(t, p).run("errors", "g", "-l", "WARN,ERROR"), 0)
		if p.queries[0].FilterPattern != "?WARN ?Warn ?warn ?ERROR ?Error ?error" {
			t.Fatal(p.queries[0].FilterPattern)
		}
	})
	t.Run("config の defaults.format が既定になる", func(t *testing.T) {
		h := newHarness(t, &fakeProvider{results: []provider.FetchResult{okResult}}).withConfig(t, `{"defaults":{"format":"md"}}`)
		r := h.run("errors", "g")
		expectCode(t, r, 0)
		expectContains(t, r.stdout, "# Log Summary: g")
	})
	for _, args := range [][]string{{"--top", "0"}, {"--limit", "x"}, {"--format", "csv"}, {"--count", "0", "--live", "1s"}} {
		t.Run("不正な "+strings.Join(args, " "), func(t *testing.T) {
			r := newHarness(t, &fakeProvider{}).run(append([]string{"errors", "g"}, args...)...)
			expectCode(t, r, 1)
		})
	}
}

func TestErrorsFormatsAndFailures(t *testing.T) {
	t.Run("--format json はパース可能な JSON", func(t *testing.T) {
		r := newHarness(t, &fakeProvider{results: []provider.FetchResult{okResult}}).run("errors", "g", "--format", "json")
		expectCode(t, r, 0)
		var parsed map[string]any
		if err := json.Unmarshal([]byte(r.stdout), &parsed); err != nil {
			t.Fatal(err)
		}
		g := parsed["groups"].([]any)[0].(map[string]any)
		if g["pattern"] != "timeout id=<num>" || g["count"] != float64(2) {
			t.Fatalf("got %+v", parsed)
		}
	})
	// 利用者の ~/.aws の内容に左右されないようにする
	t.Setenv("AWS_CONFIG_FILE", filepath.Join(t.TempDir(), "none"))
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", filepath.Join(t.TempDir(), "none"))
	notFound := &smithy.GenericAPIError{Code: "ResourceNotFoundException", Message: "missing"}
	t.Run("--format json の実行時エラーは構造化して stderr へ", func(t *testing.T) {
		r := newHarness(t, &fakeProvider{err: notFound}).run("errors", "g", "--format", "json")
		expectCode(t, r, 1)
		var parsed map[string]string
		if err := json.Unmarshal([]byte(r.stderr), &parsed); err != nil || !strings.Contains(parsed["error"], "ロググループ") {
			t.Fatalf("stderr %q", r.stderr)
		}
	})
	t.Run("ResourceNotFoundException はグループ確認のガイド", func(t *testing.T) {
		r := newHarness(t, &fakeProvider{err: notFound}).run("errors", "g")
		expectCode(t, r, 1)
		expectContains(t, r.stderr, "ロググループが見つかりません")
	})
	for name, err := range map[string]error{
		"AccessDenied": &smithy.GenericAPIError{Code: "AccessDeniedException", Message: "no"},
		"資格情報が取れない":    fmt.Errorf("operation error: get identity: get credentials: %w", errBoom),
		"プロファイルが存在しない": fmt.Errorf("wrap: %w", awsProfileErr()),
	} {
		t.Run(name+"は --profile のガイド", func(t *testing.T) {
			r := newHarness(t, &fakeProvider{err: err}).run("errors", "g")
			expectCode(t, r, 1)
			expectContains(t, r.stderr, "--profile")
		})
	}
	t.Run("その他のエラーは エラー: を付ける", func(t *testing.T) {
		r := newHarness(t, &fakeProvider{err: errBoom}).run("errors", "g")
		expectCode(t, r, 1)
		expectContains(t, r.stderr, "エラー: boom")
	})
	t.Run("不正な --time は Invalid duration", func(t *testing.T) {
		r := newHarness(t, &fakeProvider{}).run("errors", "g", "--time", "bad")
		expectCode(t, r, 1)
		expectContains(t, r.stderr, "Invalid duration")
	})
	t.Run("破損した設定ファイルは exit 1 (--format json なら構造化)", func(t *testing.T) {
		r := newHarness(t, &fakeProvider{}).withConfig(t, "{ broken").run("errors", "g")
		expectCode(t, r, 1)
		expectContains(t, r.stderr, "設定ファイル")
		r = newHarness(t, &fakeProvider{}).withConfig(t, "{ broken").run("errors", "g", "--format", "json")
		var parsed map[string]string
		if err := json.Unmarshal([]byte(r.stderr), &parsed); err != nil || !strings.Contains(parsed["error"], "設定ファイル") {
			t.Fatalf("stderr %q", r.stderr)
		}
	})
	t.Run("0 件は exit 0 でメッセージ表示", func(t *testing.T) {
		r := newHarness(t, &fakeProvider{}).run("errors", "g")
		expectCode(t, r, 0)
		expectContains(t, r.stdout, "該当時間帯にエラーは見つかりませんでした")
	})
}

func TestErrorsSinceUntil(t *testing.T) {
	p := &fakeProvider{results: []provider.FetchResult{okResult}}
	expectCode(t, newHarness(t, p).run("errors", "g", "--since", "2026-10-01T09:00:00Z", "--until", "2026-10-01T10:30:00Z"), 0)
	if !p.queries[0].StartTime.Equal(at("2026-10-01T09:00:00Z")) || !p.queries[0].EndTime.Equal(at("2026-10-01T10:30:00Z")) {
		t.Fatalf("query %+v", p.queries[0])
	}
	p = &fakeProvider{results: []provider.FetchResult{okResult}}
	expectCode(t, newHarness(t, p).run("errors", "g", "--since", "2026-10-03T09:30:00Z"), 0)
	if !p.queries[0].EndTime.Equal(now) {
		t.Fatalf("query %+v", p.queries[0])
	}
	r := newHarness(t, &fakeProvider{}).run("errors", "g", "--time", "1h", "--since", "2026-10-03T09:30:00Z")
	expectCode(t, r, 1)
	expectContains(t, r.stderr, "--time")
	r = newHarness(t, &fakeProvider{}).run("errors", "g", "--since", "10/19/2026")
	expectCode(t, r, 1)
	expectContains(t, r.stderr, "Invalid datetime")
	p = &fakeProvider{results: []provider.FetchResult{okResult}}
	expectCode(t, newHarness(t, p).withConfig(t, `{"defaults":{"time":"30m"}}`).run("errors", "g", "--until", "2026-10-02T15:00:00Z"), 0)
	if !p.queries[0].StartTime.Equal(at("2026-10-02T14:30:00Z")) {
		t.Fatalf("--until と defaults.time: %+v", p.queries[0])
	}
}

func TestErrorsBucket(t *testing.T) {
	r := newHarness(t, &fakeProvider{results: []provider.FetchResult{okResult}}).run("errors", "g", "--bucket", "5m")
	expectCode(t, r, 0)
	expectContains(t, r.stdout, "Timeline")
	r = newHarness(t, &fakeProvider{results: []provider.FetchResult{okResult}}).run("errors", "g", "--format", "json", "--bucket", "5m")
	var parsed struct {
		Timeline []struct{ Count int } `json:"timeline"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &parsed); err != nil || len(parsed.Timeline) != 3 || parsed.Timeline[2].Count != 2 {
		t.Fatalf("timeline %+v (%v)", parsed, err)
	}
	r = newHarness(t, &fakeProvider{}).run("errors", "g", "--bucket", "bad")
	expectCode(t, r, 1)
	expectContains(t, r.stderr, "Invalid duration")
	r = newHarness(t, &fakeProvider{}).run("errors", "g", "--time", "2d", "--bucket", "1s")
	expectCode(t, r, 1)
	expectContains(t, r.stderr, "バケット数が多すぎます")
}

func TestErrorsCompare(t *testing.T) {
	prev := events("2026-10-03T09:35:00Z", "timeout id=3333", "2026-10-03T09:40:00Z", "oom id=aaaa-bbbb")
	p := &fakeProvider{results: []provider.FetchResult{okResult, prev}}
	r := newHarness(t, p).run("errors", "g", "--compare", "1h")
	expectCode(t, r, 0)
	// 現在窓: 09:45〜10:00 / 比較窓: 08:45〜09:45 (直前に隣接・幅 1h)
	if len(p.queries) != 2 || !p.queries[1].StartTime.Equal(at("2026-10-03T08:45:00Z")) || !p.queries[1].EndTime.Equal(at("2026-10-03T09:45:00Z")) {
		t.Fatalf("queries %+v", p.queries)
	}
	expectContains(t, r.stdout, "Comparison")

	p = &fakeProvider{results: []provider.FetchResult{okResult}}
	r = newHarness(t, p).run("errors", "g")
	if len(p.queries) != 1 || strings.Contains(r.stdout, "Comparison") {
		t.Fatal("--compare 未指定は 1 回だけ取得")
	}
	r = newHarness(t, &fakeProvider{results: []provider.FetchResult{okResult, {}}}).run("errors", "g", "--compare", "15m")
	expectContains(t, r.stdout, "NEW", "timeout id=<num>")

	r = newHarness(t, &fakeProvider{results: []provider.FetchResult{okResult, prev}}).run("errors", "g", "--format", "json", "--compare", "15m")
	var parsed struct {
		Comparison struct {
			TotalEvents int `json:"totalEvents"`
			Groups      []struct{ Pattern, Status string }
		}
	}
	if err := json.Unmarshal([]byte(r.stdout), &parsed); err != nil || parsed.Comparison.TotalEvents != 2 {
		t.Fatalf("%+v %v", parsed, err)
	}
	statuses := map[string]string{}
	for _, g := range parsed.Comparison.Groups {
		statuses[g.Pattern] = g.Status
	}
	if statuses["timeout id=<num>"] != "increased" || statuses["oom id=aaaa-bbbb"] != "resolved" {
		t.Fatalf("statuses %v", statuses)
	}
	r = newHarness(t, &fakeProvider{}).run("errors", "g", "--compare", "bad")
	expectCode(t, r, 1)
	expectContains(t, r.stderr, "Invalid duration")
}

func TestErrorsMultiGroups(t *testing.T) {
	p := &fakeProvider{results: []provider.FetchResult{okResult}}
	r := newHarness(t, p).run("errors", "/a,/b")
	expectCode(t, r, 0)
	if p.queries[0].LogGroup != "/a" || p.queries[1].LogGroup != "/b" {
		t.Fatalf("queries %+v", p.queries)
	}
	expectContains(t, r.stdout, "Log Group: /a", "Log Group: /b")

	r = newHarness(t, &fakeProvider{results: []provider.FetchResult{okResult}}).run("errors", "/a,/b", "--format", "json")
	var parsed []struct{ LogGroup string }
	if err := json.Unmarshal([]byte(r.stdout), &parsed); err != nil || len(parsed) != 2 || parsed[1].LogGroup != "/b" {
		t.Fatalf("%+v %v", parsed, err)
	}

	p = &fakeProvider{results: []provider.FetchResult{okResult}, names: []string{"/aws/lambda/prod-api", "/aws/lambda/prod-api-worker"}}
	expectCode(t, newHarness(t, p).run("errors", "prod-api-*"), 0)
	if p.listCalls[0] != "prod-api-" || p.queries[1].LogGroup != "/aws/lambda/prod-api-worker" {
		t.Fatalf("list %v queries %+v", p.listCalls, p.queries)
	}
	r = newHarness(t, &fakeProvider{}).run("errors", "nope-*")
	expectCode(t, r, 1)
	expectContains(t, r.stderr, "ロググループが見つかりません")
}

func TestErrorsIgnore(t *testing.T) {
	res := events("2026-10-03T09:55:00Z", "timeout id=1111", "2026-10-03T09:56:00Z", "NoSuchElementException")
	cfg := `{"ignore":["NoSuchElementException"]}`
	r := newHarness(t, &fakeProvider{results: []provider.FetchResult{res}}).withConfig(t, cfg).run("errors", "g")
	expectCode(t, r, 0)
	expectContains(t, r.stdout, "timeout id=<num>", "ignored: 1")
	expectNotContains(t, r.stdout, "NoSuchElementException")
	r = newHarness(t, &fakeProvider{results: []provider.FetchResult{res}}).withConfig(t, cfg).run("errors", "g", "--show-ignored")
	expectContains(t, r.stdout, "NoSuchElementException")
	r = newHarness(t, &fakeProvider{}).withConfig(t, `{"ignore":["/[unclosed/"]}`).run("errors", "g")
	expectCode(t, r, 1)
	expectContains(t, r.stderr, "ignore パターンの正規表現が不正です")
}

func TestErrorsSave(t *testing.T) {
	h := newHarness(t, &fakeProvider{results: []provider.FetchResult{okResult}})
	r := h.run("errors", "g", "--save", "report.md")
	expectCode(t, r, 0)
	expectContains(t, h.saved["report.md"], "# Toil Buster Report", "# Log Summary: g", "実行時刻: 2026-10-03T10:00:00Z")
	expectContains(t, r.stdout, "Log Group: g")
	expectContains(t, r.stderr, "レポートを保存しました: report.md")

	h = newHarness(t, &fakeProvider{results: []provider.FetchResult{okResult}})
	r = h.run("errors", "g", "--format", "json", "--save", "report.md")
	expectCode(t, r, 0)
	expectContains(t, h.saved["report.md"], "# Toil Buster Report")
	expectContains(t, r.stdout, `"logGroup"`)

	h = newHarness(t, &fakeProvider{results: []provider.FetchResult{okResult}})
	h.deps.WriteFile = func(string, string) error { return errors.New("ENOENT") }
	r = h.run("errors", "g", "--save", "/nonexistent-tb-dir/report.md")
	expectCode(t, r, 1)
	expectContains(t, r.stderr, "レポートの保存に失敗しました")
}

func TestErrorsLive(t *testing.T) {
	p := &fakeProvider{results: []provider.FetchResult{okResult}}
	h := newHarness(t, p)
	r := h.run("errors", "g", "--live", "30s", "--count", "2", "--save", "report.md")
	expectCode(t, r, 0)
	if h.cleared != 2 || len(p.queries) != 2 || !p.queries[1].StartTime.Equal(p.queries[0].StartTime) {
		t.Fatalf("cleared %d queries %+v", h.cleared, p.queries)
	}
	expectContains(t, r.stdout, "監視中", "Ctrl+C で終了")
	expectContains(t, h.saved["report.md"], "# Log Summary: g")

	r = newHarness(t, &fakeProvider{}).run("errors", "g", "--live", "bad")
	expectCode(t, r, 1)
	expectContains(t, r.stderr, "Invalid duration")

	t.Run("Ctrl+C (ctx の中断) は 130 で終わり、レポートは書かない", func(t *testing.T) {
		h := newHarness(t, &fakeProvider{results: []provider.FetchResult{okResult}})
		c, cancel := context.WithCancel(context.Background())
		h.deps.Sleep = func(ctx context.Context, d time.Duration) error {
			cancel()
			return provider.SleepContext(ctx, d)
		}
		var out strings.Builder
		code := Run(c, []string{"errors", "g", "--live", "1s", "--save", "r.md"}, IO{Stdout: &out, Stderr: &out}, h.deps)
		if code != ExitInterrupted || len(h.saved) != 0 {
			t.Fatalf("code %d saved %v", code, h.saved)
		}
	})
}

func TestErrorsFailOver(t *testing.T) {
	eventsOf := func(n int) provider.FetchResult {
		r := provider.FetchResult{}
		for i := range n {
			r.Events = append(r.Events, core.LogEvent{Timestamp: at("2026-10-03T09:55:00Z"), Message: fmt.Sprintf("error %d", i)})
		}
		return r
	}
	expectCode(t, newHarness(t, &fakeProvider{results: []provider.FetchResult{eventsOf(5)}}).run("errors", "g", "--fail-over", "10"), 0)
	r := newHarness(t, &fakeProvider{results: []provider.FetchResult{eventsOf(15)}}).run("errors", "g", "--fail-over", "10")
	expectCode(t, r, 2)
	expectContains(t, r.stderr, "閾値 (10) を超えました", "15")
	expectCode(t, newHarness(t, &fakeProvider{results: []provider.FetchResult{eventsOf(3), eventsOf(20)}}).run("errors", "a,b", "--fail-over", "10"), 2)

	h := newHarness(t, &fakeProvider{results: []provider.FetchResult{eventsOf(15)}})
	h.deps.Sleep = func(context.Context, time.Duration) error { return errors.New("超過後に待ってはいけない") }
	expectCode(t, h.run("errors", "g", "--live", "30s", "--fail-over", "10"), 2)
	if h.cleared != 1 {
		t.Fatalf("2 回目の tick の前に中断する: %d", h.cleared)
	}

	p := &fakeProvider{}
	r = newHarness(t, p).run("errors", "g", "--fail-over", "1000")
	expectCode(t, r, 1)
	expectContains(t, r.stderr, "--limit (1000) より小さく")
	if len(p.queries) != 0 {
		t.Fatal("取得しない")
	}
	r = newHarness(t, &fakeProvider{}).run("errors", "g", "--fail-over", "0")
	expectCode(t, r, 1)
	expectContains(t, r.stderr, "正の整数")
}

func TestErrorsProvider(t *testing.T) {
	h := newHarness(t, &fakeProvider{results: []provider.FetchResult{okResult}})
	expectCode(t, h.run("errors", "g", "--provider", "datadog"), 0)
	if h.selections[0].Provider != "datadog" {
		t.Fatalf("%+v", h.selections)
	}
	h = newHarness(t, &fakeProvider{results: []provider.FetchResult{okResult}}).withConfig(t, `{"defaults":{"provider":"datadog"}}`)
	expectCode(t, h.run("errors", "g"), 0)
	expectCode(t, h.run("errors", "g", "--provider", "cloudwatch"), 0)
	if h.selections[0].Provider != "datadog" || h.selections[1].Provider != "cloudwatch" {
		t.Fatalf("%+v", h.selections)
	}
}

type fakeSummarizer struct {
	snapshots [][]any
	text      string
}

func (f *fakeSummarizer) Summarize(_ context.Context, snapshot []any) (string, error) {
	f.snapshots = append(f.snapshots, snapshot)
	return f.text, nil
}

func TestErrorsAI(t *testing.T) {
	aiHarness := func(t *testing.T, res provider.FetchResult) (*harness, *fakeSummarizer) {
		s := &fakeSummarizer{text: "timeout パターンが優勢です。"}
		h := newHarness(t, &fakeProvider{results: []provider.FetchResult{res}})
		h.deps.AIFactory = func() (llm.Summarizer, error) { return s, nil }
		return h, s
	}
	h, s := aiHarness(t, okResult)
	r := h.run("errors", "g", "--ai")
	expectCode(t, r, 0)
	sent, _ := json.Marshal(s.snapshots[0])
	expectContains(t, string(sent), `"logGroup":"g"`, `"firstSeen":"2026-10-03T09:55:00.000Z"`)
	expectContains(t, r.stdout, "## AI 要約", "timeout パターンが優勢です。")

	h, s = aiHarness(t, events("2026-01-01T00:00:00Z", "ERROR login failed for taro@example.com Bearer abcdef1234567890XYZ"))
	expectCode(t, h.run("errors", "g", "--ai"), 0)
	sent, _ = json.Marshal(s.snapshots[0])
	expectNotContains(t, string(sent), "taro@example.com", "abcdef1234567890XYZ")
	expectContains(t, string(sent), "***MASKED***", `"sample"`)

	h, s = aiHarness(t, okResult)
	expectCode(t, h.run("errors", "g", "--ai", "--ai-no-sample"), 0)
	sent, _ = json.Marshal(s.snapshots[0])
	expectNotContains(t, string(sent), `"sample"`)

	h, _ = aiHarness(t, okResult)
	r = h.run("errors", "g", "--ai-no-sample")
	expectCode(t, r, 1)
	expectContains(t, r.stderr, "--ai-no-sample")
	r = h.run("errors", "g", "--ai", "--format", "json")
	expectCode(t, r, 1)
	expectContains(t, r.stderr, "--ai")
	r = h.run("errors", "g", "--ai", "--live", "1m")
	expectCode(t, r, 1)
	expectContains(t, r.stderr, "--live")

	h = newHarness(t, &fakeProvider{results: []provider.FetchResult{okResult}})
	r = h.run("errors", "g", "--ai") // 既定の要約クライアントは ANTHROPIC_API_KEY が必要
	expectCode(t, r, 1)
	expectContains(t, r.stderr, "ANTHROPIC_API_KEY")
}

func TestSelectTarget(t *testing.T) {
	p := &fakeProvider{results: []provider.FetchResult{okResult}, names: []string{"/a/prod-api", "/a/prod-batch"}}
	h := newHarness(t, p)
	r := h.run("errors")
	expectCode(t, r, 1)
	expectContains(t, r.stderr, "TTY")

	h.deps.IsTTY = func() bool { return true }
	var offered []string
	h.deps.SelectGroup = func(_ context.Context, choices []string) (string, error) {
		offered = choices
		return choices[1], nil
	}
	expectCode(t, h.run("errors"), 0)
	if len(offered) != 2 || p.listCalls[0] != "" || p.queries[0].LogGroup != "/a/prod-batch" {
		t.Fatalf("offered %v list %v queries %+v", offered, p.listCalls, p.queries)
	}
	h = newHarness(t, &fakeProvider{})
	h.deps.IsTTY = func() bool { return true }
	r = h.run("tail")
	expectCode(t, r, 1)
	expectContains(t, r.stderr, "選択できるロググループが見つかりませんでした")
}

// awsProfileErr は存在しないプロファイルを指定したときの SDK のエラーを作る。
func awsProfileErr() error {
	_, err := provider.NewCloudWatchClient(context.Background(), "ap-northeast-1", "tb-test-no-such-profile")
	return err
}
