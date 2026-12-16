package core

import (
	"testing"
	"time"
)

func TestComputeTimeline(t *testing.T) {
	start := mustTime(t, "2026-10-03T09:00:00Z")
	w := TimeWindow{Start: start, End: start.Add(15 * time.Minute)}
	at := func(s string) LogEvent { return LogEvent{Timestamp: mustTime(t, s)} }

	b, err := ComputeTimeline([]LogEvent{at("2026-10-03T09:01:00Z"), at("2026-10-03T09:04:59Z"), at("2026-10-03T09:12:00Z")}, w, 5*time.Minute)
	if err != nil || len(b) != 3 || b[0].Count != 2 || b[1].Count != 0 || b[2].Count != 1 {
		t.Fatalf("集計: %+v, %v", b, err)
	}
	if !b[1].Start.Equal(start.Add(5*time.Minute)) || !b[1].End.Equal(start.Add(10*time.Minute)) {
		t.Fatalf("等間隔: %+v", b[1])
	}
	b, _ = ComputeTimeline([]LogEvent{at("2026-10-03T09:05:00Z")}, w, 5*time.Minute)
	if b[1].Count != 1 {
		t.Fatalf("境界は後続バケット: %+v", b)
	}
	b, _ = ComputeTimeline(nil, TimeWindow{Start: start, End: start.Add(12 * time.Minute)}, 5*time.Minute)
	if len(b) != 3 || !b[2].End.Equal(start.Add(12*time.Minute)) {
		t.Fatalf("端数バケット: %+v", b)
	}
	b, _ = ComputeTimeline([]LogEvent{at("2026-10-03T08:59:59Z"), at("2026-10-03T09:15:00Z")}, w, 5*time.Minute)
	for _, x := range b {
		if x.Count != 0 {
			t.Fatalf("窓外は無視: %+v", b)
		}
	}
	_, err = ComputeTimeline(nil, TimeWindow{Start: start, End: start.Add(48 * time.Hour)}, time.Second)
	wantErrContains(t, err, "バケット数が多すぎます")
}
