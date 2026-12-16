package provider

import (
	"context"
	"errors"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"github.com/aws/smithy-go"

	"github.com/y-maeda1116/toil-buster-cli/internal/core"
)

// CloudWatchLogsAPI は使う API だけに絞った CloudWatch Logs クライアント (テストで差し替える)。
type CloudWatchLogsAPI interface {
	FilterLogEvents(ctx context.Context, in *cloudwatchlogs.FilterLogEventsInput, optFns ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.FilterLogEventsOutput, error)
	DescribeLogGroups(ctx context.Context, in *cloudwatchlogs.DescribeLogGroupsInput, optFns ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.DescribeLogGroupsOutput, error)
	StartQuery(ctx context.Context, in *cloudwatchlogs.StartQueryInput, optFns ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.StartQueryOutput, error)
	GetQueryResults(ctx context.Context, in *cloudwatchlogs.GetQueryResultsInput, optFns ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.GetQueryResultsOutput, error)
}

// CloudWatchProvider は FilterLogEvents / DescribeLogGroups でログを取得する。
type CloudWatchProvider struct {
	api        CloudWatchLogsAPI
	retryDelay time.Duration
	maxRetries int
	sleep      func(ctx context.Context, d time.Duration) error
}

// NewCloudWatchProvider は既定の再試行設定 (500ms からの指数バックオフ、最大 3 回) で作る。
func NewCloudWatchProvider(api CloudWatchLogsAPI) *CloudWatchProvider {
	return &CloudWatchProvider{api: api, retryDelay: 500 * time.Millisecond, maxRetries: 3, sleep: SleepContext}
}

// WithRetry は再試行の間隔と回数を変える (テスト用)。
func (p *CloudWatchProvider) WithRetry(delay time.Duration, maxRetries int) *CloudWatchProvider {
	p.retryDelay = delay
	p.maxRetries = maxRetries
	return p
}

// ListGroupNames は prefix に一致するロググループ名を返す。
// 上限 (MaxGroups) を超えたら残りのページは取りに行かない。
func (p *CloudWatchProvider) ListGroupNames(ctx context.Context, prefix string) ([]string, error) {
	var names []string
	var nextToken *string
	for {
		in := &cloudwatchlogs.DescribeLogGroupsInput{NextToken: nextToken}
		if prefix != "" {
			in.LogGroupNamePrefix = aws.String(prefix)
		}
		var out *cloudwatchlogs.DescribeLogGroupsOutput
		err := p.withRetry(ctx, func() error {
			var e error
			out, e = p.api.DescribeLogGroups(ctx, in)
			return e
		})
		if err != nil {
			return nil, err
		}
		for _, g := range out.LogGroups {
			if g.LogGroupName != nil {
				names = append(names, *g.LogGroupName)
			}
		}
		nextToken = out.NextToken
		if nextToken == nil || len(names) > core.MaxGroups {
			return names, nil
		}
	}
}

// Fetch は時間窓のログを Limit 件まで取得する。
func (p *CloudWatchProvider) Fetch(ctx context.Context, q LogQuery) (FetchResult, error) {
	var events []core.LogEvent
	var nextToken *string
	for {
		in := &cloudwatchlogs.FilterLogEventsInput{
			LogGroupName: aws.String(q.LogGroup),
			StartTime:    aws.Int64(q.StartTime.UnixMilli()),
			EndTime:      aws.Int64(q.EndTime.UnixMilli()),
			NextToken:    nextToken,
		}
		if q.FilterPattern != "" {
			in.FilterPattern = aws.String(q.FilterPattern)
		}
		var out *cloudwatchlogs.FilterLogEventsOutput
		err := p.withRetry(ctx, func() error {
			var e error
			out, e = p.api.FilterLogEvents(ctx, in)
			return e
		})
		if err != nil {
			return FetchResult{}, err
		}
		for _, e := range out.Events {
			if len(events) >= q.Limit {
				return FetchResult{Events: events, Truncated: true}, nil
			}
			events = append(events, core.LogEvent{
				Timestamp: time.UnixMilli(aws.ToInt64(e.Timestamp)).UTC(),
				Message:   aws.ToString(e.Message),
			})
		}
		nextToken = out.NextToken
		if nextToken == nil {
			return FetchResult{Events: events}, nil
		}
	}
}

func (p *CloudWatchProvider) withRetry(ctx context.Context, call func() error) error {
	for attempt := 0; ; attempt++ {
		err := call()
		if err == nil {
			return nil
		}
		if IsThrottling(err) && attempt < p.maxRetries {
			if serr := p.sleep(ctx, p.retryDelay*time.Duration(1<<attempt)); serr != nil {
				return serr
			}
			continue
		}
		return err
	}
}

// IsThrottling は ThrottlingException かどうかを返す。
func IsThrottling(err error) bool {
	return ErrorCode(err) == "ThrottlingException"
}

// ErrorCode は AWS API エラーのコード (例: ResourceNotFoundException) を返す。API エラーでなければ空。
func ErrorCode(err error) string {
	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		return apiErr.ErrorCode()
	}
	return ""
}

// SleepContext は d だけ待つ。ctx が終わったら待たずに ctx.Err() を返す。
func SleepContext(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
