package render

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/y-maeda1116/toil-buster-cli/internal/core"
)

func at(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

func group(pattern string, count int) core.ErrorGroupStats {
	return core.ErrorGroupStats{Pattern: pattern, Count: count, FirstSeen: at("2026-10-03T09:01:00Z"), LastSeen: at("2026-10-03T09:05:00Z"), Sample: pattern}
}

func result(groups ...core.ErrorGroupStats) core.SummaryResult {
	total := 0
	for _, g := range groups {
		total += g.Count
	}
	return core.SummaryResult{
		LogGroup:    "/aws/lambda/prod-api",
		TimeWindow:  core.TimeWindow{Start: at("2026-10-03T09:00:00Z"), End: at("2026-10-03T09:15:00Z")},
		TotalEvents: total,
		Groups:      groups,
	}
}

var timeline = []core.TimeBucket{
	{Start: at("2026-10-03T09:00:00Z"), End: at("2026-10-03T09:05:00Z"), Count: 3},
	{Start: at("2026-10-03T09:05:00Z"), End: at("2026-10-03T09:10:00Z"), Count: 0},
}

var comparison = &core.ComparisonResult{
	TimeWindow:  core.TimeWindow{Start: at("2026-10-03T08:00:00Z"), End: at("2026-10-03T09:00:00Z")},
	TotalEvents: 3,
	Groups: []core.ComparedGroup{
		{Pattern: "timeout <num>", Count: 5, PrevCount: 3, Delta: 2, Status: core.StatusIncreased},
		{Pattern: "oom <uuid>", Count: 1, Delta: 1, Status: core.StatusNew},
		{Pattern: "old-err", PrevCount: 4, Delta: -4, Status: core.StatusResolved},
	},
}

func mustContain(t *testing.T, out string, subs ...string) {
	t.Helper()
	for _, s := range subs {
		if !strings.Contains(out, s) {
			t.Errorf("出力に %q が含まれない:\n%s", s, out)
		}
	}
}

func mustNotContain(t *testing.T, out string, subs ...string) {
	t.Helper()
	for _, s := range subs {
		if strings.Contains(out, s) {
			t.Errorf("出力に %q が含まれる:\n%s", s, out)
		}
	}
}

func TestTable(t *testing.T) {
	out := Table(Style{}, result(group("timeout <num>", 3), group("connect <ip>", 1)), 20)
	mustContain(t, out, "/aws/lambda/prod-api", "timeout <num>", "connect <ip>", "75.0")
	if strings.Index(out, "timeout <num>") > strings.Index(out, "connect <ip>") {
		t.Error("件数順")
	}
	mustNotContain(t, Table(Style{}, result(group("a", 2), group("b", 1)), 1), " b ")
	mustContain(t, Table(Style{}, result(), 20), "該当時間帯にエラーは見つかりませんでした")
	r := result(group("a", 1))
	r.Truncated = true
	mustContain(t, Table(Style{}, r, 20), "--limit")
	r = result(group("a", 3))
	r.Timeline = timeline
	mustContain(t, Table(Style{}, r, 20), "Timeline", strings.Repeat("█", 30)+" │")
	mustNotContain(t, Table(Style{}, result(group("a", 1)), 20), "Timeline", "Comparison")
	r = result(group("timeout <num>", 5))
	r.Comparison = comparison
	mustContain(t, Table(Style{}, r, 20), "Comparison (vs ", "NEW", "UP", "RESOLVED", "+2", "-4", "oom <uuid>")
	r = result()
	r.Comparison = comparison
	mustContain(t, Table(Style{}, r, 20), "該当時間帯にエラーは見つかりませんでした", "RESOLVED")
	ignored := 2
	r = result(group("a", 1))
	r.IgnoredEvents = &ignored
	mustContain(t, Table(Style{}, r, 20), "(ignored: 2)")
}

func TestTableColor(t *testing.T) {
	out := Table(Style{Color: true}, result(group("a", 1)), 20)
	mustContain(t, out, "\x1b[1mLog Group:", "\x1b[90m┌")
	mustNotContain(t, Table(Style{}, result(group("a", 1)), 20), "\x1b[")
}

func TestBoxTableWideAndMultiline(t *testing.T) {
	out := BoxTable(Style{}, []string{"A", "B"}, [][]string{{"日本", "x\ny"}})
	want := strings.Join([]string{
		"┌──────┬───┐",
		"│ A    │ B │",
		"├──────┼───┤",
		"│ 日本 │ x │",
		"│      │ y │",
		"└──────┴───┘",
	}, "\n")
	if out != want {
		t.Fatalf("got\n%s\nwant\n%s", out, want)
	}
}

func TestMarkdown(t *testing.T) {
	out := Markdown(result(group("pipe | inside", 1)), 20)
	mustContain(t, out, "| # |", `pipe \| inside`)
	mustNotContain(t, out, "pipe | inside")

	out = Markdown(result(group("TypeError\n  at foo (/app/a.ts:1:1)\n  at bar (/app/b.ts:2:2)", 1)), 20)
	lines := strings.Split(out, "\n")
	for i, l := range lines {
		if strings.HasPrefix(l, "| # |") {
			if !strings.Contains(lines[i+2], "TypeError at foo (/app/a.ts:1:1) at bar") || lines[i+3] != "" {
				t.Fatalf("複数行は 1 行に: %q", lines[i+2:i+4])
			}
		}
	}
	mustNotContain(t, out, "\n  at ")

	out = Markdown(result(group(strings.Repeat("x", 120), 1)), 20)
	mustContain(t, out, strings.Repeat("x", 80)+"…")
	mustNotContain(t, out, strings.Repeat("x", 81))

	out = Markdown(result(group(`a\|b`, 1)), 20)
	mustContain(t, out, `a\\\|b`)
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "| 1 |") {
			// エスケープされていない | だけで区切ると 6 セル + 前後の空文字列で 8 つ
			if n := len(regexp.MustCompile(`(^|[^\\])\|`).FindAllStringIndex(l, -1)); n != 7 {
				t.Fatalf("セル数が変わった (%d 本の区切り): %s", n, l)
			}
		}
	}

	out = Markdown(core.SummaryResult{LogGroup: "/g", TimeWindow: result().TimeWindow}, 20)
	mustContain(t, out, "該当時間帯にエラーは見つかりませんでした")
	mustNotContain(t, out, "| # |", "Comparison")

	r := result(group("a", 1))
	r.Timeline = timeline
	r.Comparison = comparison
	out = Markdown(r, 20)
	mustContain(t, out, "## Timeline", "| bucket (UTC) | count | bar |", "| 2026-10-03T09:00:00Z | 3 | ▇", "| 2026-10-03T09:05:00Z | 0 |   |",
		"## Comparison", "| status | count | prev | delta | pattern |", "| increased | 5 | 3 | +2 | `timeout <num>` |", "| resolved | 0 | 4 | -4 | `old-err` |",
		"- 比較窓: 2026-10-03T08:00:00.000Z 〜 2026-10-03T09:00:00.000Z (イベント数: 3)")
}

func TestJSON(t *testing.T) {
	r := result(group("timeout <num>", 2), group("x", 1))
	var parsed map[string]any
	if err := json.Unmarshal([]byte(JSON(r, 1)), &parsed); err != nil {
		t.Fatal(err)
	}
	groups := parsed["groups"].([]any)
	g0 := groups[0].(map[string]any)
	if len(groups) != 1 || g0["pattern"] != "timeout <num>" || g0["firstSeen"] != "2026-10-03T09:01:00.000Z" ||
		parsed["timeWindow"].(map[string]any)["start"] != "2026-10-03T09:00:00.000Z" || parsed["logGroup"] != "/aws/lambda/prod-api" {
		t.Fatalf("got %+v", parsed)
	}
	mustContain(t, JSON(r, 1), `"pattern": "timeout <num>"`) // < > はエスケープしない
	if _, ok := parsed["message"]; ok {
		t.Error("message は 0 件のときだけ")
	}

	out := JSON(result(), 20)
	mustContain(t, out, `"groups": []`, `"message": "該当時間帯にエラーは見つかりませんでした"`)

	r.Timeline = timeline
	r.Comparison = comparison
	mustContain(t, JSON(r, 20), `"timeline": [`, `"start": "2026-10-03T09:00:00.000Z"`, `"totalEvents": 3`, `"status": "resolved"`)

	// キーの順序は旧版と同じ
	keys := regexp.MustCompile(`(?m)^  "(\w+)"`).FindAllStringSubmatch(JSON(r, 20), -1)
	var order []string
	for _, k := range keys {
		order = append(order, k[1])
	}
	if strings.Join(order, ",") != "logGroup,timeWindow,totalEvents,truncated,groups,timeline,comparison" {
		t.Fatalf("キーの順序: %v", order)
	}
}

func TestReport(t *testing.T) {
	meta := ReportMeta{GeneratedAt: at("2026-10-03T10:05:00Z"), FilterPattern: "?ERROR", Limit: 1000}
	r := result(group("timeout id=<num>", 2))
	out := Report([]core.SummaryResult{r}, meta)
	mustContain(t, out, "# Toil Buster Report", "2026-10-03T10:05:00Z", "`?ERROR`", "1000", "# Log Summary: /aws/lambda/prod-api", "timeout id=<num>")
	b := r
	b.LogGroup = "/b"
	b.Truncated = true
	mustContain(t, Report([]core.SummaryResult{r, b}, meta), "# Log Summary: /b", "打ち切り")
}

func TestPercentRoundsHalfUp(t *testing.T) {
	cases := map[[2]int]string{{1, 8}: "12.5", {1, 3}: "33.3", {2, 3}: "66.7", {1, 1}: "100.0", {0, 5}: "0.0", {1, 400}: "0.3", {1, 800}: "0.1"}
	for in, want := range cases {
		if got := Percent(in[0], in[1]); got != want {
			t.Errorf("Percent(%d, %d) = %s; want %s", in[0], in[1], got, want)
		}
	}
}
