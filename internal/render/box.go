// Package render は集計結果を表 (table)・Markdown・JSON に整形する。
package render

import (
	"strings"

	"github.com/mattn/go-runewidth"
)

// Style は端末向けの装飾をするかどうか。パイプやファイルへの出力では Color を false にする。
type Style struct {
	Color bool
}

const (
	ansiBold  = "\x1b[1m"
	ansiRed   = "\x1b[31m"
	ansiGray  = "\x1b[90m"
	ansiReset = "\x1b[0m"
)

func (s Style) wrap(code, text string) string {
	if !s.Color || text == "" {
		return text
	}
	return code + text + ansiReset
}

// Bold は太字にする。
func (s Style) Bold(text string) string { return s.wrap(ansiBold, text) }

// Yellow は黄色にする。
func (s Style) Yellow(text string) string { return s.wrap("\x1b[33m", text) }

// BoxTable は罫線付きの表を描く (旧版の cli-table3 と同じ形: 各行の間に区切り線、左右に 1 文字の余白)。
func BoxTable(style Style, head []string, rows [][]string) string {
	cols := len(head)
	widths := make([]int, cols)
	measure := func(cells []string) {
		for i := 0; i < cols && i < len(cells); i++ {
			for _, line := range strings.Split(cells[i], "\n") {
				widths[i] = max(widths[i], runewidth.StringWidth(line))
			}
		}
	}
	measure(head)
	for _, r := range rows {
		measure(r)
	}
	border := func(left, mid, right string) string {
		parts := make([]string, cols)
		for i, w := range widths {
			parts[i] = strings.Repeat("─", w+2)
		}
		return style.wrap(ansiGray, left+strings.Join(parts, mid)+right)
	}
	bar := style.wrap(ansiGray, "│")
	renderRow := func(cells []string, isHead bool) []string {
		split := make([][]string, cols)
		height := 1
		for i := range cols {
			text := ""
			if i < len(cells) {
				text = cells[i]
			}
			split[i] = strings.Split(text, "\n")
			height = max(height, len(split[i]))
		}
		lines := make([]string, height)
		for h := range height {
			var b strings.Builder
			b.WriteString(bar)
			for i := range cols {
				text := ""
				if h < len(split[i]) {
					text = split[i][h]
				}
				cell := " " + text + strings.Repeat(" ", widths[i]-runewidth.StringWidth(text)) + " "
				if isHead {
					cell = style.wrap(ansiRed+ansiBold, cell)
				}
				b.WriteString(cell)
				b.WriteString(bar)
			}
			lines[h] = b.String()
		}
		return lines
	}
	out := []string{border("┌", "┬", "┐")}
	out = append(out, renderRow(head, true)...)
	for _, r := range rows {
		out = append(out, border("├", "┼", "┤"))
		out = append(out, renderRow(r, false)...)
	}
	out = append(out, border("└", "┴", "┘"))
	return strings.Join(out, "\n")
}
