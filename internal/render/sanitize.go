package render

import (
	"fmt"
	"strings"
)

// SanitizeTerminal は、ログ本文などの外から来た文字列を端末に出す前に、
// 制御文字 (C0・DEL・C1。改行とタブは除く) を \xNN の形の文字に置き換える。
// ログにエスケープシーケンス (ESC など) を仕込まれても、端末の表示や
// タイトルを書き換えられないようにするため。
func SanitizeTerminal(s string) string {
	if !strings.ContainsFunc(s, isUnsafeControl) {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		if isUnsafeControl(r) {
			fmt.Fprintf(&b, `\x%02x`, r)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func isUnsafeControl(r rune) bool {
	if r == '\n' || r == '\t' {
		return false
	}
	return r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f)
}
