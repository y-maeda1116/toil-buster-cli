// プロパティベーステスト (rapid)。性質は、別途の検証 (形式証明) で確かめたものと同じ。
package provider

import (
	"context"
	"flag"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"pgregory.net/rapid"
)

// 旧版 (fast-check) と同じく 1 性質あたり 500 回試す。-rapid.checks で上書きできる。
func init() {
	if f := flag.Lookup("rapid.checks"); f != nil && f.Value.String() == f.DefValue {
		_ = flag.Set("rapid.checks", "500")
	}
}

func TestPropInsightsEpochRangeCoversWindow(t *testing.T) {
	// ミリ秒の端数あり・秒ちょうど・境界 (エポック直後など) を混ぜる
	msGen := rapid.OneOf(
		rapid.Int64Range(0, 4_102_444_800_000),
		rapid.Map(rapid.Int64Range(0, 4_102_444_800), func(s int64) int64 { return s * 1000 }),
		rapid.Map(rapid.Int64Range(0, 4_102_444_800), func(s int64) int64 { return s*1000 + 999 }),
		rapid.Map(rapid.Int64Range(0, 4_102_444_800), func(s int64) int64 { return s*1000 + 1 }),
	)
	rapid.Check(t, func(t *rapid.T) {
		startMs := msGen.Draw(t, "startMs")
		widthMs := rapid.Int64Range(0, 7*86_400_000).Draw(t, "widthMs")
		api := &fakeCW{startQuery: func(in *cloudwatchlogs.StartQueryInput) (*cloudwatchlogs.StartQueryOutput, error) {
			return &cloudwatchlogs.StartQueryOutput{QueryId: aws.String("q")}, nil
		}}
		_, err := NewInsightsProvider(api).StartQuery(context.Background(), InsightsQuerySpec{
			LogGroups: []string{"/a"}, Start: time.UnixMilli(startMs), End: time.UnixMilli(startMs + widthMs), QueryString: "stats count()", Limit: 10,
		})
		if err != nil {
			t.Fatal(err)
		}
		in := api.startQueryInputs[0]
		s, e := *in.StartTime, *in.EndTime
		if s*1000 > startMs || startMs-s*1000 >= 1000 {
			t.Fatalf("開始 %d 秒は %d ms を切り捨てていない", s, startMs)
		}
		if end := startMs + widthMs; e*1000 < end || e*1000-end >= 1000 {
			t.Fatalf("終了 %d 秒は %d ms を切り上げていない", e, end)
		}
	})
}
