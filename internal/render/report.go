package render

import (
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/y-maeda1116/toil-buster-cli/internal/core"
)

// ReportMeta はレポート冒頭のメタ情報。
type ReportMeta struct {
	GeneratedAt   time.Time
	FilterPattern string
	Limit         int
}

// Report はインシデント報告にそのまま貼れる Markdown レポートを作る。
// 冒頭に実行条件を置き、各ロググループのサマリを全件 (top 制限なし) で続ける。
func Report(results []core.SummaryResult, meta ReportMeta) string {
	head := strings.Join([]string{
		"# Toil Buster Report",
		"",
		"- 実行時刻: " + ISOShort(meta.GeneratedAt),
		"- フィルタ: `" + meta.FilterPattern + "`",
		"- 取得上限 (--limit): " + strconv.Itoa(meta.Limit),
		"",
		"---",
		"",
	}, "\n")
	parts := make([]string, len(results))
	for i, r := range results {
		parts[i] = Markdown(r, math.MaxInt)
	}
	return head + strings.Join(parts, "\n")
}
