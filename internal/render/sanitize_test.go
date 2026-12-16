package render

import (
	"strings"
	"testing"

	"pgregory.net/rapid"
)

func TestSanitizeTerminal(t *testing.T) {
	cases := map[string]string{
		"plain 日本語":                   "plain 日本語",
		"line1\n\tline2":              "line1\n\tline2",
		"\x1b]0;pwned\x07title":       `\x1b]0;pwned\x07title`,
		"red \x1b[31mERR\x1b[0m":      `red \x1b[31mERR\x1b[0m`,
		"cr\roverwrite \x7f \u009b2J": `cr\x0doverwrite \x7f \x9b2J`,
		"":                            "",
	}
	for in, want := range cases {
		if got := SanitizeTerminal(in); got != want {
			t.Errorf("SanitizeTerminal(%q) = %q; want %q", in, got, want)
		}
	}
}

// 性質: 結果に端末を操作できる制御文字が残らず、もともと安全な文字列は変わらない。
func TestSanitizeTerminalProperties(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s := rapid.String().Draw(t, "s")
		got := SanitizeTerminal(s)
		if strings.ContainsFunc(got, isUnsafeControl) {
			t.Fatalf("制御文字が残った: %q", got)
		}
		if !strings.ContainsFunc(s, isUnsafeControl) && got != s {
			t.Fatalf("安全な文字列が変わった: %q -> %q", s, got)
		}
	})
}

func TestTableAndMarkdownEscapeControlChars(t *testing.T) {
	r := result(group("boom \x1b]0;x\x07", 3))
	r.LogGroup = "/g\x1b[2J"
	for name, out := range map[string]string{"table": Table(Style{}, r, 10), "md": Markdown(r, 10)} {
		if strings.Contains(out, "\x1b") || strings.Contains(out, "\x07") {
			t.Errorf("%s に制御文字が残った:\n%q", name, out)
		}
		// md の表のセルではバックスラッシュ自体もエスケープされる
		if !strings.Contains(out, `x1b]0;x`) || !strings.Contains(out, `/g\x1b[2J`) {
			t.Errorf("%s にエスケープした形で出ていない:\n%s", name, out)
		}
	}
}
