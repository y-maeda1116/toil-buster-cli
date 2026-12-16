package cli

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

// BuildFilterPattern はレベル一覧から CloudWatch のフィルタパターンを作る。
// 各レベルを大文字・先頭だけ大文字・小文字の 3 通りで OR 結合する (例: ?ERROR ?Error ?error)。
func BuildFilterPattern(levels []string) (string, error) {
	var terms []string
	seen := map[string]bool{}
	add := func(t string) {
		if !seen[t] {
			seen[t] = true
			terms = append(terms, "?"+t)
		}
	}
	for _, raw := range levels {
		level := strings.ToLower(strings.TrimSpace(raw))
		if level == "" {
			continue
		}
		add(strings.ToUpper(level))
		r, size := utf8.DecodeRuneInString(level)
		add(string(unicode.ToUpper(r)) + level[size:])
		add(level)
	}
	if len(terms) == 0 {
		return "", errors.New("レベルが指定されていません (--level WARN,ERROR の形式で指定してください)")
	}
	return strings.Join(terms, " "), nil
}
