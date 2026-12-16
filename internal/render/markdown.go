package render

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/y-maeda1116/toil-buster-cli/internal/core"
)

// backslash を先に二重化してから pipe をエスケープする
// (pipe だけをエスケープすると入力の backslash と結合して壊れる)。
func escapeCell(text string) string {
	return strings.ReplaceAll(strings.ReplaceAll(text, `\`, `\\`), "|", `\|`)
}

// JavaScript の \s と同じく、Unicode の空白も含める。
var whitespaceRun = regexp.MustCompile(`[\s\p{Z}\x{FEFF}]+`)

// flattenPattern はスタックトレース等の複数行パターンを 1 行にし、表と同じ長さで切る。
func flattenPattern(pattern string) string {
	flat := strings.TrimSpace(whitespaceRun.ReplaceAllString(pattern, " "))
	return truncatePattern(flat)
}

func signedDelta(d int) string {
	if d > 0 {
		return "+" + strconv.Itoa(d)
	}
	return strconv.Itoa(d)
}

// Markdown は報告用の Markdown で 1 ロググループ分の集計を描く。
func Markdown(r core.SummaryResult, top int) string {
	events := "- イベント数: " + strconv.Itoa(r.TotalEvents)
	if r.Truncated {
		events += "（--limit により打ち切り）"
	}
	if r.IgnoredEvents != nil {
		events += "（ignored: " + strconv.Itoa(*r.IgnoredEvents) + "）"
	}
	lines := []string{
		"# Log Summary: " + SanitizeTerminal(r.LogGroup),
		"",
		"- 期間: " + FormatWindow(r.TimeWindow),
		events,
	}
	if len(r.Groups) == 0 {
		lines = append(lines, "", emptyMessage)
	} else {
		lines = append(lines, "", "| # | count | % | pattern | first | last |", "|---|---|---|---|---|---|")
		for i, g := range topGroups(r.Groups, top) {
			lines = append(lines, "| "+strconv.Itoa(i+1)+" | "+strconv.Itoa(g.Count)+" | "+Percent(g.Count, r.TotalEvents)+"% | `"+
				escapeCell(flattenPattern(g.Pattern))+"` | "+FormatTime(g.FirstSeen)+" | "+FormatTime(g.LastSeen)+" |")
		}
	}
	if r.Timeline != nil {
		lines = append(lines, markdownTimeline(r.Timeline)...)
	}
	if r.Comparison != nil {
		lines = append(lines, markdownComparison(r.Comparison, top)...)
	}
	return strings.Join(lines, "\n") + "\n"
}

func markdownComparison(c *core.ComparisonResult, top int) []string {
	lines := []string{
		"",
		"## Comparison",
		"",
		"- 比較窓: " + ISOMillis(c.TimeWindow.Start) + " 〜 " + ISOMillis(c.TimeWindow.End) + " (イベント数: " + strconv.Itoa(c.TotalEvents) + ")",
		"",
		"| status | count | prev | delta | pattern |",
		"|---|---|---|---|---|",
	}
	for _, g := range topGroups(c.Groups, top) {
		lines = append(lines, "| "+string(g.Status)+" | "+strconv.Itoa(g.Count)+" | "+strconv.Itoa(g.PrevCount)+" | "+signedDelta(g.Delta)+" | `"+escapeCell(flattenPattern(g.Pattern))+"` |")
	}
	return lines
}

// 報告書は GitHub で閲覧されるため bar はどの環境でも見える文字を使う。
func markdownTimeline(buckets []core.TimeBucket) []string {
	m := maxCount(buckets)
	lines := []string{"", "## Timeline", "", "| bucket (UTC) | count | bar |", "|---|---|---|"}
	for _, b := range buckets {
		bar := strings.Repeat("▇", barWidth(b.Count, m, barMaxWidth))
		if bar == "" {
			bar = " "
		}
		lines = append(lines, "| "+ISOShort(b.Start)+" | "+strconv.Itoa(b.Count)+" | "+bar+" |")
	}
	return lines
}
