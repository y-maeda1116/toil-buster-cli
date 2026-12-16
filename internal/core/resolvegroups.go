package core

import (
	"context"
	"fmt"
	"strings"
)

// MaxGroups はワイルドカード展開で扱うロググループ数の上限
// (展開しすぎて大量の順次取得にならないようにする)。
const MaxGroups = 20

// GroupSource は末尾ワイルドカード展開用の prefix 検索。
type GroupSource interface {
	ListGroupNames(ctx context.Context, prefix string) ([]string, error)
}

// ResolveGroupExpressions はカンマ区切り + 末尾ワイルドカード (prefix 一致) のロググループ式を解決する。
// 各要素はまずエイリアス解決され、その値の末尾 `*` が prefix 検索に置き換わる。
// 完全名は問い合わせずそのまま使う。
func ResolveGroupExpressions(ctx context.Context, expr string, aliases map[string]string, source GroupSource) ([]string, error) {
	var items []string
	seenItem := map[string]bool{}
	for _, s := range strings.Split(expr, ",") {
		s = strings.TrimSpace(s)
		if s == "" || seenItem[s] {
			continue
		}
		seenItem[s] = true
		items = append(items, s)
	}
	var resolved []string
	for _, item := range items {
		name := item
		if v, ok := aliases[item]; ok {
			name = v
		}
		if !strings.HasSuffix(name, "*") {
			resolved = append(resolved, name)
			continue
		}
		prefix := strings.TrimSuffix(name, "*")
		names, err := source.ListGroupNames(ctx, prefix)
		if err != nil {
			return nil, err
		}
		if len(names) == 0 {
			return nil, fmt.Errorf("ロググループが見つかりません: %q (prefix %q に一致するグループがありません)", item, prefix)
		}
		if len(resolved)+len(names) > MaxGroups {
			return nil, fmt.Errorf("ロググループの展開数が上限 (%d) を超えました: %d 件。パターンを狭めてください", MaxGroups, len(resolved)+len(names))
		}
		resolved = append(resolved, names...)
	}
	out := make([]string, 0, len(resolved))
	seen := map[string]bool{}
	for _, n := range resolved {
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	return out, nil
}
