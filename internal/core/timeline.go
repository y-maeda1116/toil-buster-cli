package core

import (
	"fmt"
	"time"
)

// TimeBucket はタイムラインの 1 区間 [Start, End) の件数。
type TimeBucket struct {
	Start time.Time
	End   time.Time
	Count int
}

// MaxBuckets はタイムラインのバケット数の上限。
const MaxBuckets = 200

// ComputeTimeline は窓を bucket 幅で区切り、窓内のイベントを数える。
// 窓が幅で割り切れないときは最後のバケットが短くなる。
func ComputeTimeline(events []LogEvent, window TimeWindow, bucket time.Duration) ([]TimeBucket, error) {
	windowMs := window.End.Sub(window.Start).Milliseconds()
	bucketMs := bucket.Milliseconds()
	if bucketMs <= 0 {
		return nil, fmt.Errorf("バケット幅は 1ms 以上を指定してください")
	}
	n := (windowMs + bucketMs - 1) / bucketMs
	if n > MaxBuckets {
		return nil, fmt.Errorf("バケット数が多すぎます (%d > %d)。--bucket にもっと大きい幅を指定してください (例: 5m, 15m, 1h)", n, MaxBuckets)
	}
	startMs := window.Start.UnixMilli()
	endMs := window.End.UnixMilli()
	buckets := make([]TimeBucket, n)
	for i := range buckets {
		bs := startMs + int64(i)*bucketMs
		be := min(bs+bucketMs, endMs)
		buckets[i] = TimeBucket{Start: time.UnixMilli(bs).UTC(), End: time.UnixMilli(be).UTC()}
	}
	for _, e := range events {
		offset := e.Timestamp.UnixMilli() - startMs
		if offset < 0 || offset >= windowMs {
			continue
		}
		buckets[offset/bucketMs].Count++
	}
	return buckets, nil
}
