package core

import (
	"regexp"
	"strings"
)

// 適用順序が重要: UUID → 時刻 → IP → hex → 数値
// (先にマスクされたプレースホルダは後続ルールの入力にならない)
var normalizeRules = []struct {
	re    *regexp.Regexp
	token string
}{
	{regexp.MustCompile(`(?i)\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b`), "<uuid>"},
	{regexp.MustCompile(`\b\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})\b`), "<ts>"},
	{regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`), "<ip>"},
	{regexp.MustCompile(`(?i)\b(?:[0-9a-f]{1,4}:){3,7}[0-9a-f]{0,4}\b`), "<ip>"},
	{regexp.MustCompile(`(?i)\b(?:[0-9a-f]{1,4}:){2,7}:[0-9a-f]{1,4}\b`), "<ip>"},
	{regexp.MustCompile(`(?i)\b0x[0-9a-f]+\b`), "<hex>"},
}

// 8 文字以上の hex 列。英字 (a-f) を 1 つ以上含むものだけを置換する
// (数字だけの列は後続の <num> にする)。RE2 には先読みがないので関数で判定する。
var hexRunPattern = regexp.MustCompile(`(?i)\b[0-9a-f]{8,}\b`)

var numPattern = regexp.MustCompile(`\b\d{4,}`)

// NormalizeMessage はログ 1 行の可変部分 (ID・時刻・IP・数値など) をプレースホルダに置き換える。
func NormalizeMessage(message string) string {
	s := message
	for _, r := range normalizeRules {
		s = r.re.ReplaceAllLiteralString(s, r.token)
	}
	s = hexRunPattern.ReplaceAllStringFunc(s, func(run string) string {
		if strings.ContainsAny(run, "abcdefABCDEF") {
			return "<hex>"
		}
		return run
	})
	return numPattern.ReplaceAllLiteralString(s, "<num>")
}
