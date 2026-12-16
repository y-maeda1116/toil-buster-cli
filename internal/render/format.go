package render

import (
	"math/big"
	"strings"
	"time"

	"github.com/y-maeda1116/toil-buster-cli/internal/core"
)

const (
	emptyMessage = "該当時間帯にエラーは見つかりませんでした"
	patternMax   = 80
)

// FormatTime はローカル時刻の HH:MM:SS。
func FormatTime(t time.Time) string {
	return t.Local().Format("15:04:05")
}

// FormatWindow は「YYYY-MM-DD HH:MM:SS 〜 HH:MM:SS」(ローカル時刻)。
func FormatWindow(w core.TimeWindow) string {
	return w.Start.Local().Format("2006-01-02") + " " + FormatTime(w.Start) + " 〜 " + FormatTime(w.End)
}

// ISOMillis は UTC のミリ秒付き ISO 8601 (例: 2026-10-03T09:00:00.000Z)。
func ISOMillis(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000Z")
}

// ISOShort はミリ秒が 0 のときに省いた ISO 8601 (例: 2026-10-03T09:00:00Z)。
func ISOShort(t time.Time) string {
	return strings.Replace(ISOMillis(t), ".000Z", "Z", 1)
}

// Percent は count / total を百分率にし、小数点以下 1 桁で四捨五入する
// (JavaScript の toFixed(1) と同じく、ちょうど半分は大きい方へ丸める)。
func Percent(count, total int) string {
	if total == 0 {
		return "0.0"
	}
	x := float64(count) / float64(total) * 100
	r := new(big.Rat).SetFloat64(x)
	r.Mul(r, big.NewRat(10, 1))
	r.Add(r, big.NewRat(1, 2))
	n := new(big.Int).Quo(r.Num(), r.Denom()) // x >= 0 なので切り捨て = floor
	s := n.String()
	if len(s) < 2 {
		s = "0" + s
	}
	return s[:len(s)-1] + "." + s[len(s)-1:]
}

// truncatePattern は 80 文字を超えるパターンを切り詰めて … を付ける。
// 文字数は JavaScript の String#length と同じく UTF-16 のコード単位で数える。
func truncatePattern(pattern string) string {
	pattern = SanitizeTerminal(pattern)
	if utf16Len(pattern) <= patternMax {
		return pattern
	}
	n := 0
	for i, r := range pattern {
		w := 1
		if r >= 0x10000 {
			w = 2
		}
		if n+w > patternMax {
			return pattern[:i] + "…"
		}
		n += w
	}
	return pattern
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return n
}

func topGroups[T any](groups []T, top int) []T {
	if top < len(groups) {
		return groups[:top]
	}
	return groups
}
