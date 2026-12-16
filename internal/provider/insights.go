package provider

import (
	"context"
	"errors"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
)

// InsightsRow は GetQueryResults の 1 行を field 名 → value に縮約したもの。
// Fields は field の出現順 (表の列順に使う)。
type InsightsRow struct {
	Fields []string
	Values map[string]string
}

// InsightsQuerySpec は StartQuery の条件。
type InsightsQuerySpec struct {
	LogGroups   []string
	Start       time.Time
	End         time.Time
	QueryString string
	Limit       int
}

// InsightsClient はポーリング制御を CLI 側に委ねるための 3 操作。
type InsightsClient interface {
	StartQuery(ctx context.Context, spec InsightsQuerySpec) (string, error)
	Status(ctx context.Context, queryID string) (string, error)
	Results(ctx context.Context, queryID string) ([]InsightsRow, error)
}

// InsightsProvider は CloudWatch Logs Insights (StartQuery / GetQueryResults) を扱う。
type InsightsProvider struct {
	api CloudWatchLogsAPI
}

// NewInsightsProvider は InsightsProvider を作る。
func NewInsightsProvider(api CloudWatchLogsAPI) *InsightsProvider {
	return &InsightsProvider{api: api}
}

// InsightsEpochRange は時間窓を StartQuery のエポック秒にする。
// どちらも境界を含むので、窓を取りこぼさないよう開始は切り捨て、終了は切り上げる。
func InsightsEpochRange(start, end time.Time) (int64, int64) {
	s := floorDiv(start.UnixMilli(), 1000)
	e := -floorDiv(-end.UnixMilli(), 1000)
	return s, e
}

func floorDiv(a, b int64) int64 {
	q := a / b
	if (a%b != 0) && ((a < 0) != (b < 0)) {
		q--
	}
	return q
}

// StartQuery はクエリを開始して queryId を返す。
func (p *InsightsProvider) StartQuery(ctx context.Context, spec InsightsQuerySpec) (string, error) {
	s, e := InsightsEpochRange(spec.Start, spec.End)
	out, err := p.api.StartQuery(ctx, &cloudwatchlogs.StartQueryInput{
		LogGroupNames: append([]string(nil), spec.LogGroups...),
		StartTime:     aws.Int64(s),
		EndTime:       aws.Int64(e),
		QueryString:   aws.String(spec.QueryString),
		Limit:         aws.Int32(int32(min(spec.Limit, 10000))), // #nosec G115 -- 上限で切ってから変換する
	})
	if err != nil {
		return "", err
	}
	if out.QueryId == nil {
		return "", errors.New("Insights クエリの開始に失敗しました (queryId が返されませんでした)")
	}
	return *out.QueryId, nil
}

// Status はクエリの状態 (Scheduled / Running / Complete / Failed ...) を返す。
func (p *InsightsProvider) Status(ctx context.Context, queryID string) (string, error) {
	out, err := p.api.GetQueryResults(ctx, &cloudwatchlogs.GetQueryResultsInput{QueryId: aws.String(queryID)})
	if err != nil {
		return "", err
	}
	if out.Status == "" {
		return "Unknown", nil
	}
	return string(out.Status), nil
}

// Results はクエリ結果を行の一覧にする。
func (p *InsightsProvider) Results(ctx context.Context, queryID string) ([]InsightsRow, error) {
	out, err := p.api.GetQueryResults(ctx, &cloudwatchlogs.GetQueryResultsInput{QueryId: aws.String(queryID)})
	if err != nil {
		return nil, err
	}
	rows := make([]InsightsRow, 0, len(out.Results))
	for _, cells := range out.Results {
		row := InsightsRow{Values: map[string]string{}}
		for _, c := range cells {
			if c.Field == nil {
				continue
			}
			if _, dup := row.Values[*c.Field]; !dup {
				row.Fields = append(row.Fields, *c.Field)
			}
			row.Values[*c.Field] = aws.ToString(c.Value)
		}
		rows = append(rows, row)
	}
	return rows, nil
}
