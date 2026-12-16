package core

import (
	"testing"
	"time"
)

func TestAggregateEvents(t *testing.T) {
	start := mustTime(t, "2026-10-03T09:00:00Z")
	w := TimeWindow{Start: start, End: start.Add(15 * time.Minute)}
	ev := func(offsetMin int, msg string) LogEvent {
		return LogEvent{Timestamp: start.Add(time.Duration(offsetMin) * time.Minute), Message: msg}
	}

	t.Run("同じパターンは 1 グループに集計し count/firstSeen/lastSeen/sample を持つ", func(t *testing.T) {
		r, err := AggregateEvents("/g", w, []LogEvent{ev(5, "timeout id=2222"), ev(1, "timeout id=1111"), ev(9, "timeout id=3333")}, false, 0, IgnoreOptions{})
		if err != nil {
			t.Fatal(err)
		}
		g := r.Groups[0]
		if len(r.Groups) != 1 || g.Pattern != "timeout id=<num>" || g.Count != 3 || g.Sample != "timeout id=2222" ||
			!g.FirstSeen.Equal(start.Add(time.Minute)) || !g.LastSeen.Equal(start.Add(9*time.Minute)) {
			t.Fatalf("got %+v", r.Groups)
		}
	})
	t.Run("異なるパターンは count 降順、同数は出現順", func(t *testing.T) {
		r, _ := AggregateEvents("/g", w, []LogEvent{ev(1, "a"), ev(2, "b"), ev(3, "b"), ev(4, "c")}, true, 0, IgnoreOptions{})
		if r.Groups[0].Pattern != "b" || r.Groups[1].Pattern != "a" || r.Groups[2].Pattern != "c" {
			t.Fatalf("got %+v", r.Groups)
		}
		if r.TotalEvents != 4 || !r.Truncated || r.LogGroup != "/g" || r.TimeWindow != w {
			t.Fatalf("got %+v", r)
		}
	})
	t.Run("空なら groups も空、timeline も ignored も無し", func(t *testing.T) {
		r, _ := AggregateEvents("/g", w, nil, false, 0, IgnoreOptions{})
		if len(r.Groups) != 0 || r.Timeline != nil || r.IgnoredEvents != nil {
			t.Fatalf("got %+v", r)
		}
	})
	t.Run("bucket 指定時は timeline を含め、過多ならエラー", func(t *testing.T) {
		r, _ := AggregateEvents("/g", w, []LogEvent{ev(1, "a")}, false, 5*time.Minute, IgnoreOptions{})
		if len(r.Timeline) != 3 || r.Timeline[0].Count != 1 {
			t.Fatalf("got %+v", r.Timeline)
		}
		_, err := AggregateEvents("/g", w, nil, false, time.Second, IgnoreOptions{})
		wantErrContains(t, err, "バケット数が多すぎます")
	})
	t.Run("ignore", func(t *testing.T) {
		specs, _ := ParseIgnoreSpecs([]string{"NoSuchElementException", "/reset/"})
		events := []LogEvent{ev(1, "timeout id=1111"), ev(2, "NoSuchElementException"), ev(3, "Connection reset"), ev(4, "timeout id=2222")}
		r, _ := AggregateEvents("/g", w, events, false, 5*time.Minute, IgnoreOptions{Specs: specs})
		if len(r.Groups) != 1 || r.IgnoredEvents == nil || *r.IgnoredEvents != 2 || r.TotalEvents != 4 {
			t.Fatalf("除外: %+v", r)
		}
		if r.Timeline[0].Count != 2 {
			t.Fatalf("timeline は除外後のイベントで数える: %+v", r.Timeline)
		}
		r, _ = AggregateEvents("/g", w, events, false, 0, IgnoreOptions{Specs: specs, ShowIgnored: true})
		if len(r.Groups) != 3 || *r.IgnoredEvents != 2 {
			t.Fatalf("showIgnored: %+v", r)
		}
	})
}
