package provider

import (
	"context"

	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
)

// fakeCW は CloudWatchLogsAPI のテスト用実装。呼び出しの入力を記録する。
type fakeCW struct {
	filter          func(in *cloudwatchlogs.FilterLogEventsInput) (*cloudwatchlogs.FilterLogEventsOutput, error)
	describe        func(in *cloudwatchlogs.DescribeLogGroupsInput) (*cloudwatchlogs.DescribeLogGroupsOutput, error)
	startQuery      func(in *cloudwatchlogs.StartQueryInput) (*cloudwatchlogs.StartQueryOutput, error)
	getQueryResults func(in *cloudwatchlogs.GetQueryResultsInput) (*cloudwatchlogs.GetQueryResultsOutput, error)

	filterInputs     []*cloudwatchlogs.FilterLogEventsInput
	describeInputs   []*cloudwatchlogs.DescribeLogGroupsInput
	startQueryInputs []*cloudwatchlogs.StartQueryInput
}

func (f *fakeCW) FilterLogEvents(_ context.Context, in *cloudwatchlogs.FilterLogEventsInput, _ ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.FilterLogEventsOutput, error) {
	f.filterInputs = append(f.filterInputs, in)
	return f.filter(in)
}

func (f *fakeCW) DescribeLogGroups(_ context.Context, in *cloudwatchlogs.DescribeLogGroupsInput, _ ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.DescribeLogGroupsOutput, error) {
	f.describeInputs = append(f.describeInputs, in)
	return f.describe(in)
}

func (f *fakeCW) StartQuery(_ context.Context, in *cloudwatchlogs.StartQueryInput, _ ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.StartQueryOutput, error) {
	f.startQueryInputs = append(f.startQueryInputs, in)
	return f.startQuery(in)
}

func (f *fakeCW) GetQueryResults(_ context.Context, in *cloudwatchlogs.GetQueryResultsInput, _ ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.GetQueryResultsOutput, error) {
	return f.getQueryResults(in)
}
