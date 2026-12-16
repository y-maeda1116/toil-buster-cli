package cli

import (
	"context"
	"errors"

	"github.com/y-maeda1116/toil-buster-cli/internal/provider"
)

// selectTargetGroup はグループ引数を確定させる。省略時はロググループ一覧から対話選択する。
// 非対話環境 (TTY なし) ではエラーにして、CI やスクリプトからは明示的な指定を促す。
func selectTargetGroup(ctx context.Context, group *string, p provider.LogProvider, d Deps) (string, error) {
	if group != nil {
		return *group, nil
	}
	if !d.IsTTY() {
		return "", errors.New("ロググループ名を指定するか、ターミナル (TTY) から実行してください")
	}
	names, err := p.ListGroupNames(ctx, "")
	if err != nil {
		return "", err
	}
	if len(names) == 0 {
		return "", errors.New("選択できるロググループが見つかりませんでした")
	}
	return d.SelectGroup(ctx, names)
}
