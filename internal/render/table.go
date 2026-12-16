package render

import (
	"strconv"
	"strings"

	"github.com/y-maeda1116/toil-buster-cli/internal/core"
)

const (
	barMaxWidth = 30
	barChar     = "█"
)

var statusLabel = map[core.CompareStatus]string{
	core.StatusNew:       "NEW",
	core.StatusIncreased: "UP",
	core.StatusUnchanged: "SAME",
	core.StatusDecreased: "DOWN",
	core.StatusResolved:  "RESOLVED",
}

// barWidth は max を barMax 文字としたときの count の棒の長さ (四捨五入)。
func barWidth(count, maxCount, barMax int) int {
	if maxCount < 1 {
		maxCount = 1
	}
	// Math.round と同じく 0.5 は切り上げる。整数演算で誤差なく計算する。
	return (2*count*barMax + maxCount) / (2 * maxCount)
}

func maxCount(buckets []core.TimeBucket) int {
	m := 1
	for _, b := range buckets {
		m = max(m, b.Count)
	}
	return m
}

func timelineRows(style Style, buckets []core.TimeBucket) []string {
	m := maxCount(buckets)
	rows := make([][]string, len(buckets))
	for i, b := range buckets {
		rows[i] = []string{FormatTime(b.Start), strconv.Itoa(b.Count), strings.Repeat(barChar, barWidth(b.Count, m, barMaxWidth))}
	}
	return []string{style.Bold("Timeline"), BoxTable(style, []string{"TIME", "COUNT", "BAR"}, rows)}
}

func comparisonRows(style Style, c *core.ComparisonResult, top int) []string {
	groups := topGroups(c.Groups, top)
	rows := make([][]string, len(groups))
	for i, g := range groups {
		delta := strconv.Itoa(g.Delta)
		if g.Delta > 0 {
			delta = "+" + delta
		}
		rows[i] = []string{statusLabel[g.Status], strconv.Itoa(g.Count), strconv.Itoa(g.PrevCount), delta, truncatePattern(g.Pattern)}
	}
	return []string{
		style.Bold("Comparison (vs " + FormatWindow(c.TimeWindow) + ")"),
		BoxTable(style, []string{"STATUS", "COUNT", "PREV", "DELTA", "PATTERN"}, rows),
	}
}

// Table は端末向けの表で 1 ロググループ分の集計を描く。
func Table(style Style, r core.SummaryResult, top int) string {
	header := "Window: " + FormatWindow(r.TimeWindow) + "  Events: " + strconv.Itoa(r.TotalEvents)
	if r.IgnoredEvents != nil {
		header += " (ignored: " + strconv.Itoa(*r.IgnoredEvents) + ")"
	}
	lines := []string{style.Bold("Log Group: " + SanitizeTerminal(r.LogGroup)), header}
	if r.Truncated {
		lines = append(lines, style.Yellow("⚠ --limit に達したため結果を打ち切りました"))
	}
	if len(r.Groups) == 0 {
		lines = append(lines, emptyMessage)
	} else {
		groups := topGroups(r.Groups, top)
		rows := make([][]string, len(groups))
		for i, g := range groups {
			rows[i] = []string{
				strconv.Itoa(i + 1),
				strconv.Itoa(g.Count),
				Percent(g.Count, r.TotalEvents),
				FormatTime(g.FirstSeen),
				FormatTime(g.LastSeen),
				truncatePattern(g.Pattern),
			}
		}
		lines = append(lines, BoxTable(style, []string{"#", "COUNT", "%", "FIRST", "LAST", "PATTERN"}, rows))
	}
	if r.Timeline != nil {
		lines = append(lines, timelineRows(style, r.Timeline)...)
	}
	if r.Comparison != nil {
		lines = append(lines, comparisonRows(style, r.Comparison, top)...)
	}
	return strings.Join(lines, "\n") + "\n"
}
