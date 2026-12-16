package provider

import (
	"errors"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs/types"
)

func TestInsightsProvider(t *testing.T) {
	t.Run("StartQuery は条件を渡して queryId を返し、窓は秒に切り捨て・切り上げ", func(t *testing.T) {
		api := &fakeCW{startQuery: func(*cloudwatchlogs.StartQueryInput) (*cloudwatchlogs.StartQueryOutput, error) {
			return &cloudwatchlogs.StartQueryOutput{QueryId: aws.String("q-1")}, nil
		}}
		start := time.UnixMilli(1759482000500)
		id, err := NewInsightsProvider(api).StartQuery(ctx, InsightsQuerySpec{
			LogGroups: []string{"/a", "/b"}, Start: start, End: start.Add(1500 * time.Millisecond), QueryString: "stats count()", Limit: 50,
		})
		in := api.startQueryInputs[0]
		if err != nil || id != "q-1" || len(in.LogGroupNames) != 2 || *in.QueryString != "stats count()" || *in.Limit != 50 ||
			*in.StartTime != 1759482000 || *in.EndTime != 1759482002 {
			t.Fatalf("id %q err %v input %+v", id, err, in)
		}
	})
	t.Run("queryId が無ければエラー", func(t *testing.T) {
		api := &fakeCW{startQuery: func(*cloudwatchlogs.StartQueryInput) (*cloudwatchlogs.StartQueryOutput, error) {
			return &cloudwatchlogs.StartQueryOutput{}, nil
		}}
		if _, err := NewInsightsProvider(api).StartQuery(ctx, InsightsQuerySpec{}); err == nil {
			t.Fatal("エラーにならない")
		}
	})
	t.Run("Status は状態をそのまま返し、空なら Unknown", func(t *testing.T) {
		status := types.QueryStatusRunning
		api := &fakeCW{getQueryResults: func(*cloudwatchlogs.GetQueryResultsInput) (*cloudwatchlogs.GetQueryResultsOutput, error) {
			return &cloudwatchlogs.GetQueryResultsOutput{Status: status}, nil
		}}
		p := NewInsightsProvider(api)
		if s, _ := p.Status(ctx, "q"); s != "Running" {
			t.Fatalf("got %q", s)
		}
		status = ""
		if s, _ := p.Status(ctx, "q"); s != "Unknown" {
			t.Fatalf("got %q", s)
		}
	})
	t.Run("Results は field/value を行に縮約する (field の無いセルは捨てる)", func(t *testing.T) {
		api := &fakeCW{getQueryResults: func(*cloudwatchlogs.GetQueryResultsInput) (*cloudwatchlogs.GetQueryResultsOutput, error) {
			return &cloudwatchlogs.GetQueryResultsOutput{Results: [][]types.ResultField{
				{{Field: aws.String("bucket"), Value: aws.String("b1")}, {Field: aws.String("count"), Value: aws.String("12")}, {Value: aws.String("x")}},
				{{Field: aws.String("count")}},
			}}, nil
		}}
		rows, err := NewInsightsProvider(api).Results(ctx, "q")
		if err != nil || len(rows) != 2 || rows[0].Values["count"] != "12" || len(rows[0].Fields) != 2 || rows[1].Values["count"] != "" {
			t.Fatalf("got %+v, %v", rows, err)
		}
	})
	t.Run("API エラーは伝播する", func(t *testing.T) {
		boom := errors.New("boom")
		api := &fakeCW{getQueryResults: func(*cloudwatchlogs.GetQueryResultsInput) (*cloudwatchlogs.GetQueryResultsOutput, error) {
			return nil, boom
		}}
		if _, err := NewInsightsProvider(api).Results(ctx, "q"); !errors.Is(err, boom) {
			t.Fatalf("got %v", err)
		}
	})
}
