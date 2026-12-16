package core

import (
	"fmt"
	"regexp"
	"strings"
)

// IgnoreSpec は既知エラー抑制のパターン。
// `/.../` 形式は正規表現 (部分一致)、それ以外は正規化済みパターンとの完全一致。
type IgnoreSpec struct {
	Exact string
	Regex *regexp.Regexp
}

// ParseIgnoreSpecs は設定ファイルの ignore を解釈する。不正な正規表現はエラーにする。
func ParseIgnoreSpecs(raws []string) ([]IgnoreSpec, error) {
	specs := make([]IgnoreSpec, 0, len(raws))
	for _, raw := range raws {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		if len(trimmed) >= 2 && strings.HasPrefix(trimmed, "/") && strings.HasSuffix(trimmed, "/") {
			re, err := regexp.Compile(trimmed[1 : len(trimmed)-1])
			if err != nil {
				return nil, fmt.Errorf("ignore パターンの正規表現が不正です: %q: %w", trimmed, err)
			}
			specs = append(specs, IgnoreSpec{Regex: re})
			continue
		}
		specs = append(specs, IgnoreSpec{Exact: trimmed})
	}
	return specs, nil
}

// IsIgnored は正規化済みパターンがいずれかの ignore に当たるかを返す。
func IsIgnored(pattern string, specs []IgnoreSpec) bool {
	for _, s := range specs {
		if s.Regex != nil {
			if s.Regex.MatchString(pattern) {
				return true
			}
			continue
		}
		if pattern == s.Exact {
			return true
		}
	}
	return false
}
