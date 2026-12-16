// Package provider はログの取得元 (CloudWatch Logs・Datadog・Logs Insights) を扱う。
package provider

import (
	"context"
	"time"

	"github.com/y-maeda1116/toil-buster-cli/internal/core"
)

// LogQuery は 1 ロググループ分の取得条件。
type LogQuery struct {
	LogGroup      string
	StartTime     time.Time
	EndTime       time.Time
	FilterPattern string
	Limit         int
}

// FetchResult は取得結果。Truncated は Limit で打ち切ったときに true。
type FetchResult struct {
	Events    []core.LogEvent
	Truncated bool
}

// LogProvider はログの取得元の契約。
type LogProvider interface {
	Fetch(ctx context.Context, q LogQuery) (FetchResult, error)
	// ListGroupNames は末尾ワイルドカード展開用の prefix 検索 (DescribeLogGroups)。
	ListGroupNames(ctx context.Context, prefix string) ([]string, error)
}
