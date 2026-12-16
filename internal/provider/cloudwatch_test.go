package provider

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs/types"
	"github.com/aws/smithy-go"

	"github.com/y-maeda1116/toil-buster-cli/internal/core"
)

var ctx = context.Background()

func query(limit int) LogQuery {
	start := time.Date(2026, 10, 3, 9, 0, 0, 0, time.UTC)
	return LogQuery{LogGroup: "/g", StartTime: start, EndTime: start.Add(15 * time.Minute), FilterPattern: "?ERROR", Limit: limit}
}

func page(next *string, msgs ...string) *cloudwatchlogs.FilterLogEventsOutput {
	out := &cloudwatchlogs.FilterLogEventsOutput{NextToken: next}
	for i, m := range msgs {
		out.Events = append(out.Events, types.FilteredLogEvent{Timestamp: aws.Int64(1759482000000 + int64(i)), Message: aws.String(m)})
	}
	return out
}

func throttling() error {
	return &smithy.GenericAPIError{Code: "ThrottlingException", Message: "slow down"}
}

// noSleep は待機せずに呼び出し回数と待ち時間を記録する。
func noSleep(waits *[]time.Duration) func(context.Context, time.Duration) error {
	return func(_ context.Context, d time.Duration) error {
		*waits = append(*waits, d)
		return nil
	}
}

func TestCloudWatchFetch(t *testing.T) {
	t.Run("1 ページを LogEvent に変換し、条件を渡す", func(t *testing.T) {
		api := &fakeCW{filter: func(*cloudwatchlogs.FilterLogEventsInput) (*cloudwatchlogs.FilterLogEventsOutput, error) {
			return page(nil, "a", "b"), nil
		}}
		res, err := NewCloudWatchProvider(api).Fetch(ctx, query(1000))
		if err != nil || len(res.Events) != 2 || res.Truncated || res.Events[1].Message != "b" ||
			!res.Events[0].Timestamp.Equal(time.UnixMilli(1759482000000)) {
			t.Fatalf("got %+v, %v", res, err)
		}
		in := api.filterInputs[0]
		if *in.LogGroupName != "/g" || *in.FilterPattern != "?ERROR" || *in.StartTime != query(1).StartTime.UnixMilli() || *in.EndTime != query(1).EndTime.UnixMilli() {
			t.Fatalf("input %+v", in)
		}
	})
	t.Run("nextToken がある限りページングする", func(t *testing.T) {
		pages := []*cloudwatchlogs.FilterLogEventsOutput{page(aws.String("t1"), "a"), page(nil, "b")}
		api := &fakeCW{filter: func(*cloudwatchlogs.FilterLogEventsInput) (*cloudwatchlogs.FilterLogEventsOutput, error) {
			p := pages[0]
			pages = pages[1:]
			return p, nil
		}}
		res, _ := NewCloudWatchProvider(api).Fetch(ctx, query(1000))
		if len(res.Events) != 2 || aws.ToString(api.filterInputs[1].NextToken) != "t1" {
			t.Fatalf("got %+v", res)
		}
	})
	t.Run("limit 到達で打ち切り truncated=true", func(t *testing.T) {
		api := &fakeCW{filter: func(*cloudwatchlogs.FilterLogEventsInput) (*cloudwatchlogs.FilterLogEventsOutput, error) {
			return page(aws.String("more"), "a", "b", "c"), nil
		}}
		res, _ := NewCloudWatchProvider(api).Fetch(ctx, query(2))
		if len(res.Events) != 2 || !res.Truncated || len(api.filterInputs) != 1 {
			t.Fatalf("got %+v", res)
		}
	})
	t.Run("ThrottlingException は指数バックオフで再試行する", func(t *testing.T) {
		calls := 0
		api := &fakeCW{filter: func(*cloudwatchlogs.FilterLogEventsInput) (*cloudwatchlogs.FilterLogEventsOutput, error) {
			calls++
			if calls <= 2 {
				return nil, throttling()
			}
			return page(nil, "a"), nil
		}}
		var waits []time.Duration
		p := NewCloudWatchProvider(api).WithRetry(10*time.Millisecond, 3)
		p.sleep = noSleep(&waits)
		res, err := p.Fetch(ctx, query(10))
		if err != nil || len(res.Events) != 1 || fmt.Sprint(waits) != "[10ms 20ms]" {
			t.Fatalf("got %+v, %v, waits %v", res, err, waits)
		}
	})
	t.Run("再試行上限を超えた ThrottlingException は伝播する", func(t *testing.T) {
		api := &fakeCW{filter: func(*cloudwatchlogs.FilterLogEventsInput) (*cloudwatchlogs.FilterLogEventsOutput, error) {
			return nil, throttling()
		}}
		var waits []time.Duration
		p := NewCloudWatchProvider(api).WithRetry(time.Millisecond, 2)
		p.sleep = noSleep(&waits)
		_, err := p.Fetch(ctx, query(10))
		if !IsThrottling(err) || len(api.filterInputs) != 3 {
			t.Fatalf("err %v, calls %d", err, len(api.filterInputs))
		}
	})
	t.Run("ThrottlingException 以外は即座に伝播する", func(t *testing.T) {
		boom := errors.New("boom")
		api := &fakeCW{filter: func(*cloudwatchlogs.FilterLogEventsInput) (*cloudwatchlogs.FilterLogEventsOutput, error) {
			return nil, boom
		}}
		_, err := NewCloudWatchProvider(api).Fetch(ctx, query(10))
		if !errors.Is(err, boom) || len(api.filterInputs) != 1 {
			t.Fatalf("err %v", err)
		}
	})
}

func TestCloudWatchListGroupNames(t *testing.T) {
	groups := func(next *string, names ...string) *cloudwatchlogs.DescribeLogGroupsOutput {
		out := &cloudwatchlogs.DescribeLogGroupsOutput{NextToken: next}
		for _, n := range names {
			out.LogGroups = append(out.LogGroups, types.LogGroup{LogGroupName: aws.String(n)})
		}
		return out
	}
	t.Run("prefix 一致のグループ名を返し、nextToken がある限りページングする", func(t *testing.T) {
		pages := []*cloudwatchlogs.DescribeLogGroupsOutput{groups(aws.String("n"), "/a/1"), groups(nil, "/a/2")}
		api := &fakeCW{describe: func(*cloudwatchlogs.DescribeLogGroupsInput) (*cloudwatchlogs.DescribeLogGroupsOutput, error) {
			p := pages[0]
			pages = pages[1:]
			return p, nil
		}}
		names, err := NewCloudWatchProvider(api).ListGroupNames(ctx, "/a/")
		if err != nil || fmt.Sprint(names) != "[/a/1 /a/2]" || *api.describeInputs[0].LogGroupNamePrefix != "/a/" || *api.describeInputs[1].NextToken != "n" {
			t.Fatalf("got %v, %v", names, err)
		}
	})
	t.Run("収集数が MaxGroups を超えたら残りのページを取りに行かない", func(t *testing.T) {
		many := make([]string, core.MaxGroups+1)
		for i := range many {
			many[i] = fmt.Sprintf("/g/%d", i)
		}
		api := &fakeCW{describe: func(*cloudwatchlogs.DescribeLogGroupsInput) (*cloudwatchlogs.DescribeLogGroupsOutput, error) {
			return groups(aws.String("more"), many...), nil
		}}
		names, _ := NewCloudWatchProvider(api).ListGroupNames(ctx, "/g/")
		if len(names) != core.MaxGroups+1 || len(api.describeInputs) != 1 {
			t.Fatalf("got %d names, %d calls", len(names), len(api.describeInputs))
		}
	})
	t.Run("prefix が空なら prefix を付けずに一覧する", func(t *testing.T) {
		api := &fakeCW{describe: func(*cloudwatchlogs.DescribeLogGroupsInput) (*cloudwatchlogs.DescribeLogGroupsOutput, error) {
			return groups(nil, "/x"), nil
		}}
		_, _ = NewCloudWatchProvider(api).ListGroupNames(ctx, "")
		if api.describeInputs[0].LogGroupNamePrefix != nil {
			t.Fatal("空の prefix を送っている")
		}
	})
}

func TestSleepContextStopsOnCancel(t *testing.T) {
	c, cancel := context.WithCancel(ctx)
	cancel()
	if err := SleepContext(c, time.Hour); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
	if err := SleepContext(ctx, time.Millisecond); err != nil {
		t.Fatal(err)
	}
}
