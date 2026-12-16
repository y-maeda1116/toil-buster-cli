package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/y-maeda1116/toil-buster-cli/internal/core"
	"github.com/y-maeda1116/toil-buster-cli/internal/provider"
	"github.com/y-maeda1116/toil-buster-cli/internal/render"
)

func TestTail(t *testing.T) {
	t.Run("直近のイベントを時系列昇順で表示する", func(t *testing.T) {
		res := events("2026-10-03T09:59:00Z", "second", "2026-10-03T09:58:00Z", "first", "2026-10-03T09:57:00Z", "oldest")
		r := newHarness(t, &fakeProvider{results: []provider.FetchResult{res}}).run("tail", "g")
		expectCode(t, r, 0)
		if strings.Index(r.stdout, "oldest") > strings.Index(r.stdout, "second") {
			t.Fatal("昇順でない")
		}
		expectContains(t, r.stdout, "2026-10-03T09:57:00.000Z oldest")
	})
	t.Run("空 filterPattern・--last が時間窓", func(t *testing.T) {
		p := &fakeProvider{}
		expectCode(t, newHarness(t, p).run("tail", "g", "--last", "1h", "--lines", "25"), 0)
		q := p.queries[0]
		if q.FilterPattern != "" || !q.StartTime.Equal(now.Add(-time.Hour)) || !q.EndTime.Equal(now) {
			t.Fatalf("query %+v", q)
		}
	})
	t.Run("打ち切られる量のログでも最古ではなく直近の --lines 件を出す", func(t *testing.T) {
		// CloudWatch と同じく古い順に返し、limit 件で打ち切る provider。
		all := make([]core.LogEvent, 30000)
		for i := range all {
			all[i] = core.LogEvent{Timestamp: now.Add(-time.Duration(30000-i) * 100 * time.Millisecond), Message: fmt.Sprintf("line-%d", i)}
		}
		p := &fakeProvider{fetchFn: func(q provider.LogQuery) (provider.FetchResult, error) {
			var in []core.LogEvent
			for _, e := range all {
				if !e.Timestamp.Before(q.StartTime) && !e.Timestamp.After(q.EndTime) {
					in = append(in, e)
				}
			}
			if len(in) > q.Limit {
				return provider.FetchResult{Events: in[:q.Limit], Truncated: true}, nil
			}
			return provider.FetchResult{Events: in}, nil
		}}
		r := newHarness(t, p).run("tail", "g", "--last", "1h", "--lines", "3")
		expectCode(t, r, 0)
		expectContains(t, r.stdout, "line-29999", "line-29997")
		expectNotContains(t, r.stdout, "line-29996", "line-0\n")
	})
	t.Run("--lines の上限超え・イベントなし・エイリアス", func(t *testing.T) {
		r := newHarness(t, &fakeProvider{}).run("tail", "g", "--lines", "10001")
		expectCode(t, r, 1)
		expectContains(t, r.stderr, "10000")
		r = newHarness(t, &fakeProvider{}).run("tail", "g")
		expectCode(t, r, 0)
		expectContains(t, r.stdout, "該当時間帯にログは見つかりませんでした")
		p := &fakeProvider{}
		expectCode(t, newHarness(t, p).withConfig(t, `{"aliases":{"api":"/real/api"}}`).run("tail", "api"), 0)
		if p.queries[0].LogGroup != "/real/api" {
			t.Fatal(p.queries[0].LogGroup)
		}
	})
	t.Run("--provider datadog が providerFactory へ渡り、複数グループは見出しを付ける", func(t *testing.T) {
		h := newHarness(t, &fakeProvider{results: []provider.FetchResult{events("2026-10-03T09:58:00Z", "hello")}})
		r := h.run("tail", "a,b", "--provider", "datadog")
		expectCode(t, r, 0)
		expectContains(t, r.stdout, "=== a ===", "=== b ===")
		if h.selections[0].Provider != "datadog" {
			t.Fatalf("%+v", h.selections)
		}
	})
}

func TestShow(t *testing.T) {
	res := events(
		"2026-10-03T09:51:00Z", "l1", "2026-10-03T09:52:00Z", "l2", "2026-10-03T09:53:00Z", "TimeoutError here",
		"2026-10-03T09:54:00Z", "l4", "2026-10-03T09:55:00Z", "TimeoutError again", "2026-10-03T09:56:00Z", "l6", "2026-10-03T09:57:00Z", "l7",
	)
	p := &fakeProvider{results: []provider.FetchResult{res}}
	r := newHarness(t, p).run("show", "g", "--pattern", "Timeout\\w+", "--context", "1")
	expectCode(t, r, 0)
	want := strings.Join([]string{
		"2026-10-03T09:52:00.000Z   l2",
		"2026-10-03T09:53:00.000Z * TimeoutError here",
		"2026-10-03T09:54:00.000Z   l4",
		"2026-10-03T09:55:00.000Z * TimeoutError again",
		"2026-10-03T09:56:00.000Z   l6",
	}, "\n") + "\n"
	if r.stdout != want {
		t.Fatalf("got\n%s\nwant\n%s", r.stdout, want)
	}
	if p.queries[0].FilterPattern != "" {
		t.Fatal("生メッセージに対して判定する")
	}
	r = newHarness(t, &fakeProvider{results: []provider.FetchResult{res}}).run("show", "g", "--pattern", "nomatch")
	expectCode(t, r, 0)
	expectContains(t, r.stdout, "パターンに一致する行は見つかりませんでした")
	r = newHarness(t, &fakeProvider{}).run("show", "g")
	if r.code == 0 {
		t.Fatal("--pattern 未指定はエラー")
	}
	r = newHarness(t, &fakeProvider{}).run("show", "g", "--pattern", "([")
	expectCode(t, r, 1)
	expectContains(t, r.stderr, "--pattern の正規表現が不正です")
	h := newHarness(t, &fakeProvider{results: []provider.FetchResult{res}})
	expectCode(t, h.run("show", "g", "--pattern", "x", "--provider", "datadog"), 0)
	if h.selections[0].Provider != "datadog" {
		t.Fatalf("%+v", h.selections)
	}
}

type fakeInsights struct {
	statuses []string
	rows     []provider.InsightsRow
	specs    []provider.InsightsQuerySpec
	polls    int
	results  int
}

func (f *fakeInsights) StartQuery(_ context.Context, spec provider.InsightsQuerySpec) (string, error) {
	f.specs = append(f.specs, spec)
	return "q-1", nil
}

func (f *fakeInsights) Status(_ context.Context, id string) (string, error) {
	if id != "q-1" {
		return "", fmt.Errorf("unexpected id %q", id)
	}
	s := f.statuses[min(f.polls, len(f.statuses)-1)]
	f.polls++
	return s, nil
}

func (f *fakeInsights) Results(context.Context, string) ([]provider.InsightsRow, error) {
	f.results++
	return f.rows, nil
}

func row(kv ...string) provider.InsightsRow {
	r := provider.InsightsRow{Values: map[string]string{}}
	for i := 0; i < len(kv); i += 2 {
		r.Fields = append(r.Fields, kv[i])
		r.Values[kv[i]] = kv[i+1]
	}
	return r
}

func insightsHarness(t *testing.T, client *fakeInsights) (*harness, *int) {
	h := newHarness(t, &fakeProvider{})
	sleeps := 0
	h.deps.Sleep = func(context.Context, time.Duration) error { sleeps++; return nil }
	h.deps.InsightsFactory = func(context.Context, string, string) (provider.InsightsClient, error) { return client, nil }
	return h, &sleeps
}

func TestInsights(t *testing.T) {
	c := &fakeInsights{statuses: []string{"Complete"}, rows: []provider.InsightsRow{row("bucket", "2026-10-03 09:58", "count", "12"), row("bucket", "2026-10-03 09:59", "count", "3")}}
	h, _ := insightsHarness(t, c)
	r := h.run("insights", "g")
	expectCode(t, r, 0)
	spec := c.specs[0]
	if len(spec.LogGroups) != 1 || spec.LogGroups[0] != "g" || spec.Limit != 1000 || !strings.Contains(spec.QueryString, "stats count()") ||
		!strings.Contains(spec.QueryString, "@message like /ERROR/") || !spec.Start.Equal(now.Add(-15*time.Minute)) {
		t.Fatalf("spec %+v", spec)
	}
	expectContains(t, r.stdout, "2026-10-03 09:58", "12", "bucket")

	c = &fakeInsights{statuses: []string{"Complete"}, rows: []provider.InsightsRow{row("errors", "7")}}
	h, _ = insightsHarness(t, c)
	expectCode(t, h.run("insights", "g", "--query", "stats count() as errors"), 0)
	if c.specs[0].QueryString != "stats count() as errors" {
		t.Fatal(c.specs[0].QueryString)
	}

	c = &fakeInsights{statuses: []string{"Running", "Running", "Complete"}, rows: []provider.InsightsRow{row("bucket", "b", "count", "1")}}
	h, sleeps := insightsHarness(t, c)
	r = h.run("insights", "g")
	if c.polls != 3 || *sleeps != 2 || !strings.Contains(r.stdout, " b ") {
		t.Fatalf("polls %d sleeps %d\n%s", c.polls, *sleeps, r.stdout)
	}

	c = &fakeInsights{statuses: []string{"Failed"}}
	h, _ = insightsHarness(t, c)
	r = h.run("insights", "g")
	expectCode(t, r, 1)
	expectContains(t, r.stderr, "Insights クエリが失敗しました")
	if c.results != 0 {
		t.Fatal("失敗なら結果を取りに行かない")
	}

	c = &fakeInsights{statuses: []string{"Running"}}
	h, _ = insightsHarness(t, c)
	r = h.run("insights", "g", "--timeout", "1s")
	expectCode(t, r, 1)
	expectContains(t, r.stderr, "タイムアウト")

	c = &fakeInsights{statuses: []string{"Complete"}, rows: []provider.InsightsRow{row("count", "5", "bucket", "b")}}
	h, _ = insightsHarness(t, c)
	r = h.run("insights", "g", "--format", "json")
	expectCode(t, r, 0)
	var parsed []map[string]string
	if err := json.Unmarshal([]byte(r.stdout), &parsed); err != nil || parsed[0]["count"] != "5" || strings.Index(r.stdout, "count") > strings.Index(r.stdout, "bucket") {
		t.Fatalf("field の順を保った JSON: %s (%v)", r.stdout, err)
	}

	c = &fakeInsights{statuses: []string{"Complete"}}
	h, _ = insightsHarness(t, c)
	r = h.run("insights", "g", "-l", "WARN,ERROR")
	expectContains(t, r.stdout, "クエリ結果は 0 件でした")
	if !strings.Contains(c.specs[0].QueryString, "@message like /WARN/ or @message like /ERROR/") {
		t.Fatal(c.specs[0].QueryString)
	}
	for _, args := range [][]string{{"--format", "md"}, {"--limit", "10001"}, {"--interval", "x"}, {"-l", ","}} {
		h, _ = insightsHarness(t, &fakeInsights{statuses: []string{"Complete"}})
		expectCode(t, h.run(append([]string{"insights", "g"}, args...)...), 1)
	}
}

func TestBuildFilterPattern(t *testing.T) {
	cases := map[string]string{
		"ERROR":       "?ERROR ?Error ?error",
		"WARN,ERROR":  "?WARN ?Warn ?warn ?ERROR ?Error ?error",
		"error,ERROR": "?ERROR ?Error ?error",
	}
	for in, want := range cases {
		if got, err := BuildFilterPattern(strings.Split(in, ",")); err != nil || got != want {
			t.Errorf("%q: %q, %v", in, got, err)
		}
	}
	for _, in := range [][]string{nil, {"", " "}} {
		if _, err := BuildFilterPattern(in); err == nil {
			t.Errorf("%q はエラー", in)
		}
	}
}

func TestLiveLoop(t *testing.T) {
	ctx := context.Background()
	ticks, clears, sleeps := 0, 0, 0
	sleep := func(context.Context, time.Duration) error { sleeps++; return nil }
	clear := func() { clears++ }
	count := 3
	err := LiveLoop(ctx, time.Second, &count, func() (bool, error) { ticks++; return false, nil }, sleep, clear)
	if err != nil || ticks != 3 || clears != 3 || sleeps != 2 {
		t.Fatalf("count 指定: ticks %d clears %d sleeps %d", ticks, clears, sleeps)
	}
	ticks = 0
	err = LiveLoop(ctx, time.Second, nil, func() (bool, error) { ticks++; return ticks == 4, nil }, sleep, clear)
	if err != nil || ticks != 4 {
		t.Fatalf("stop まで繰り返す: %d", ticks)
	}
	if err := LiveLoop(ctx, time.Second, nil, func() (bool, error) { return false, errBoom }, sleep, clear); err != errBoom {
		t.Fatalf("tick のエラーは伝播: %v", err)
	}
}

func TestOutputEscapesControlChars(t *testing.T) {
	evil := "pwn \x1b]0;title\x07 \x1b[2J"
	res := events("2026-10-03T09:58:00Z", evil)
	for _, args := range [][]string{{"tail", "g"}, {"show", "g", "--pattern", "pwn"}, {"errors", "g"}} {
		r := newHarness(t, &fakeProvider{results: []provider.FetchResult{res}}).run(args...)
		expectCode(t, r, 0)
		if strings.ContainsAny(r.stdout, "\x1b\x07") {
			t.Errorf("%v に制御文字が残った: %q", args, r.stdout)
		}
	}
	c := &fakeInsights{statuses: []string{"Complete"}, rows: []provider.InsightsRow{row("msg\x1b", evil)}}
	h, _ := insightsHarness(t, c)
	r := h.run("insights", "g")
	if strings.ContainsAny(r.stdout, "\x1b\x07") || !strings.Contains(r.stdout, `\x1b]0;title`) {
		t.Errorf("insights の表: %q", r.stdout)
	}
	out := renderSelect(core.NewSelectState([]string{"/g\x1b[31m"}), render.Style{})
	if strings.Contains(out, "\x1b[31m") {
		t.Errorf("選択 UI: %q", out)
	}
}
