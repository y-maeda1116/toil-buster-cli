// プロパティベーステスト (rapid)。
// 性質は、別途の検証 (形式証明) で確かめたものと同じ。モデルをテスト内に素朴に書いて実装と比べる。
// 境界の値 (一致しない文字で 0 件、窓の端ちょうど、バケット幅ちょうど、重複なしの重なり) は生成器に混ぜる。
package core

import (
	"flag"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"
)

// ---- select: 選択位置の不変条件 ----

// 候補は小さな文字集合から作る (絞り込みが 0 件にも全件にもなりやすい)。
// 旧版 (fast-check) と同じく 1 性質あたり 500 回試す。-rapid.checks で上書きできる。
func init() {
	if f := flag.Lookup("rapid.checks"); f != nil && f.Value.String() == f.DefValue {
		_ = flag.Set("rapid.checks", "500")
	}
}

func choiceGen() *rapid.Generator[string] {
	return rapid.Custom(func(t *rapid.T) string {
		cs := rapid.SliceOfN(rapid.SampledFrom([]string{"a", "b", "c", "/"}), 0, 4).Draw(t, "chars")
		return strings.Join(cs, "")
	})
}

// 'z' はどの候補にも一致しない文字 (反例: 0 件にして Backspace で戻す)。
// Kind 99 は「どのキーでもない」入力 (旧版の tab や複数文字に当たる) で、状態を変えない。
func keyGen() *rapid.Generator[SelectKey] {
	return rapid.OneOf(
		rapid.SampledFrom([]SelectKey{key('a'), key('b'), key('c'), key('/'), key('A')}),
		rapid.Just(key('z')),
		rapid.Just(backspace),
		rapid.Just(backspace),
		rapid.SampledFrom([]SelectKey{up, down}),
		rapid.SampledFrom([]SelectKey{enter, escape, {Kind: 99}}),
	)
}

func inRange(s SelectState) bool {
	return len(s.Filtered) == 0 || (s.SelectedIndex >= 0 && s.SelectedIndex < len(s.Filtered))
}

func TestPropSelectIndexStaysInRange(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		choices := rapid.SliceOfN(choiceGen(), 0, 6).Draw(t, "choices")
		keys := rapid.SliceOfN(keyGen(), 0, 30).Draw(t, "keys")
		state := NewSelectState(choices)
		if !inRange(state) {
			t.Fatalf("初期状態が範囲外: %+v", state)
		}
		for _, k := range keys {
			result := HandleKey(state, k)
			state = result.State
			if !inRange(state) || state.SelectedIndex < 0 {
				t.Fatalf("範囲外: %+v (key %+v)", state, k)
			}
			if k.Kind == KeyEnter && len(state.Filtered) > 0 {
				if result.Action != ActionAccept || result.Value != state.Filtered[state.SelectedIndex] {
					t.Fatalf("Enter で確定できない: %+v", result)
				}
			}
		}
	})
}

func TestPropSelectRecoversAfterEmptyFilter(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		choices := rapid.SliceOfN(choiceGen(), 1, 6).Draw(t, "choices")
		downs := rapid.IntRange(0, 5).Draw(t, "downs")
		zs := rapid.IntRange(1, 3).Draw(t, "zs")
		state := NewSelectState(choices)
		for range downs {
			state = HandleKey(state, down).State
		}
		for range zs {
			state = HandleKey(state, key('z')).State
		}
		if len(state.Filtered) != 0 {
			t.Fatalf("z で 0 件にならない: %+v", state)
		}
		for range zs {
			state = HandleKey(state, backspace).State
		}
		if !reflect.DeepEqual(state.Filtered, choices) {
			t.Fatalf("Backspace で候補が戻らない: %+v", state)
		}
		if r := HandleKey(state, enter); r.Action != ActionAccept || state.SelectedIndex < 0 {
			t.Fatalf("Enter で確定できない: %+v", r)
		}
	})
}

func TestPropSelectUpDownMatchesModel(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		choices := rapid.SliceOfN(choiceGen(), 1, 6).Draw(t, "choices")
		keys := rapid.SliceOfN(rapid.SampledFrom([]SelectKey{up, down}), 0, 20).Draw(t, "keys")
		state := NewSelectState(choices)
		model := 0
		for _, k := range keys {
			state = HandleKey(state, k).State
			if k.Kind == KeyDown {
				model = min(model+1, len(choices)-1)
			} else {
				model = max(model-1, 0)
			}
			if state.SelectedIndex != model {
				t.Fatalf("位置 %d、モデル %d", state.SelectedIndex, model)
			}
		}
	})
}

// ---- timeline: バケットへの集計 ----

type timelineCase struct {
	bucketMs, windowMs int64
	offsets            []int64
}

func timelineCaseGen() *rapid.Generator[timelineCase] {
	return rapid.Custom(func(t *rapid.T) timelineCase {
		bucketMs := rapid.OneOf(rapid.SampledFrom([]int64{1, 1000, 60_000, 300_000}), rapid.Int64Range(1, 100_000)).Draw(t, "bucketMs")
		buckets := rapid.Int64Range(1, 30).Draw(t, "buckets")
		// 窓が幅で割り切れないとき (最後のバケットが短い) も混ぜる
		tail := rapid.OneOf(rapid.Just(int64(0)), rapid.Int64Range(0, 99_999)).Draw(t, "tail")
		last := tail % bucketMs
		if last == 0 {
			last = bucketMs
		}
		windowMs := max(1, (buckets-1)*bucketMs+last)
		// 境界: 窓の直前・開始ちょうど・終了の 1 ms 前・終了ちょうど・バケットの継ぎ目
		edge := rapid.Custom(func(t *rapid.T) int64 {
			k := rapid.Int64Range(0, buckets).Draw(t, "k")
			d := rapid.Int64Range(-1, 1).Draw(t, "d")
			return min(k*bucketMs, windowMs) + d
		})
		offset := rapid.OneOf(
			rapid.Int64Range(-2*bucketMs, windowMs+2*bucketMs),
			edge,
			rapid.SampledFrom([]int64{-1, 0, windowMs - 1, windowMs}),
		)
		return timelineCase{bucketMs: bucketMs, windowMs: windowMs, offsets: rapid.SliceOfN(offset, 0, 60).Draw(t, "offsets")}
	})
}

func TestPropTimelineCountsEachEventOnce(t *testing.T) {
	t0 := time.Date(2026, 10, 3, 9, 0, 0, 0, time.UTC).UnixMilli()
	rapid.Check(t, func(t *rapid.T) {
		c := timelineCaseGen().Draw(t, "case")
		w := TimeWindow{Start: time.UnixMilli(t0), End: time.UnixMilli(t0 + c.windowMs)}
		events := make([]LogEvent, len(c.offsets))
		for i, o := range c.offsets {
			events[i] = LogEvent{Timestamp: time.UnixMilli(t0 + o)}
		}
		buckets, err := ComputeTimeline(events, w, time.Duration(c.bucketMs)*time.Millisecond)
		if err != nil {
			t.Fatal(err)
		}
		// バケット数は ceil(窓 / 幅)、区間は隙間なく重ならず、最後は窓の終わりで切れる
		if want := (c.windowMs + c.bucketMs - 1) / c.bucketMs; int64(len(buckets)) != want {
			t.Fatalf("バケット数 %d、期待 %d", len(buckets), want)
		}
		if !buckets[0].Start.Equal(w.Start) || !buckets[len(buckets)-1].End.Equal(w.End) {
			t.Fatalf("端が窓と合わない: %+v", buckets)
		}
		total := 0
		for i, b := range buckets {
			if i > 0 && !b.Start.Equal(buckets[i-1].End) {
				t.Fatalf("隙間か重なり: %d", i)
			}
			// モデル: 各イベントについて、含むバケットを数え上げる
			want := 0
			for _, o := range c.offsets {
				if ms := t0 + o; ms >= b.Start.UnixMilli() && ms < b.End.UnixMilli() {
					want++
				}
			}
			if b.Count != want {
				t.Fatalf("bucket %d: %d 件、期待 %d", i, b.Count, want)
			}
			total += b.Count
		}
		inWindow := 0
		for _, o := range c.offsets {
			if o >= 0 && o < c.windowMs {
				inWindow++
			}
		}
		if total != inWindow {
			t.Fatalf("合計 %d、窓内 %d", total, inWindow)
		}
	})
}

func TestPropTimelineRejectsOnlyTooManyBuckets(t *testing.T) {
	t0 := time.Date(2026, 10, 3, 9, 0, 0, 0, time.UTC)
	rapid.Check(t, func(t *rapid.T) {
		windowMs := rapid.Int64Range(1, 1000).Draw(t, "windowMs")
		bucketMs := rapid.Int64Range(1, 5000).Draw(t, "bucketMs")
		w := TimeWindow{Start: t0, End: t0.Add(time.Duration(windowMs) * time.Millisecond)}
		n := (windowMs + bucketMs - 1) / bucketMs
		buckets, err := ComputeTimeline(nil, w, time.Duration(bucketMs)*time.Millisecond)
		if n > MaxBuckets {
			if err == nil {
				t.Fatalf("%d バケットでエラーにならない", n)
			}
		} else if err != nil || int64(len(buckets)) != n {
			t.Fatalf("%d バケットのはずが %d, %v", n, len(buckets), err)
		}
	})
}

// ---- duration: ParseDuration ----

var unitMs = map[string]time.Duration{"s": time.Second, "m": time.Minute, "h": time.Hour, "d": 24 * time.Hour}

func TestPropParseDurationAccepts(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		v := rapid.OneOf(rapid.SampledFrom([]int{1, 2, 59, 60, 1000}), rapid.IntRange(1, 100_000)).Draw(t, "v")
		u := rapid.SampledFrom([]string{"s", "m", "h", "d"}).Draw(t, "u")
		pad := rapid.IntRange(0, 3).Draw(t, "pad") // 先頭の 0 埋め ("007m") も同じ値
		d, err := ParseDuration(strings.Repeat("0", pad) + fmt.Sprint(v) + u)
		if err != nil || d != time.Duration(v)*unitMs[u] || d <= 0 {
			t.Fatalf("got %v, %v", d, err)
		}
	})
}

func TestPropParseDurationRejects(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s := rapid.OneOf(
			rapid.Custom(func(t *rapid.T) string {
				return strings.Repeat("0", rapid.IntRange(1, 4).Draw(t, "n")) + rapid.SampledFrom([]string{"s", "m", "h", "d"}).Draw(t, "u")
			}),
			rapid.SampledFrom([]string{"", "m", "10", "-5m", "1.5h", "+1h", "10w", "10 m", "1h ", "１０m"}),
			rapid.Custom(func(t *rapid.T) string { return fmt.Sprint(rapid.IntRange(1, 999).Draw(t, "n")) }),
			rapid.Custom(func(t *rapid.T) string {
				return fmt.Sprint(rapid.IntRange(1, 999).Draw(t, "n")) + rapid.SampledFrom([]string{"w", "M", "H", "ms", "y"}).Draw(t, "u")
			}),
		).Draw(t, "s")
		if _, err := ParseDuration(s); err == nil {
			t.Fatalf("%q が受け付けられた", s)
		}
	})
}

// ---- compare: 前回との比較 ----

func groupsGen() *rapid.Generator[[]GroupCount] {
	return rapid.Custom(func(t *rapid.T) []GroupCount {
		// パターンは小さな集合から重複なしで作る (今回・前回で重なりやすい)
		ps := rapid.SliceOfNDistinct(rapid.SampledFrom([]string{"a", "b", "c", "d", "e", "f"}), 0, 6, rapid.ID[string]).Draw(t, "patterns")
		out := make([]GroupCount, len(ps))
		for i, p := range ps {
			out[i] = GroupCount{Pattern: p, Count: rapid.IntRange(1, 20).Draw(t, "count")}
		}
		return out
	})
}

func TestPropCompareCoversUnionOnce(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		cur := groupsGen().Draw(t, "cur")
		prev := groupsGen().Draw(t, "prev")
		seen := map[string]int{}
		for _, r := range CompareGroups(cur, prev) {
			seen[r.Pattern]++
		}
		union := map[string]int{}
		for _, g := range append(append([]GroupCount{}, cur...), prev...) {
			union[g.Pattern] = 1
		}
		if !reflect.DeepEqual(seen, union) {
			t.Fatalf("出現 %v、和集合 %v", seen, union)
		}
	})
}

func TestPropCompareStatusMatchesDefinition(t *testing.T) {
	modelStatus := func(count, prev int) CompareStatus {
		switch {
		case prev == 0:
			return StatusNew
		case prev < count:
			return StatusIncreased
		case count < prev:
			return StatusDecreased
		default:
			return StatusUnchanged
		}
	}
	rapid.Check(t, func(t *rapid.T) {
		cur := groupsGen().Draw(t, "cur")
		prev := groupsGen().Draw(t, "prev")
		curMap, prevMap := map[string]int{}, map[string]int{}
		for _, g := range cur {
			curMap[g.Pattern] = g.Count
		}
		for _, g := range prev {
			prevMap[g.Pattern] = g.Count
		}
		for _, r := range CompareGroups(cur, prev) {
			p := prevMap[r.Pattern]
			if r.PrevCount != p {
				t.Fatalf("prevCount: %+v", r)
			}
			c, ok := curMap[r.Pattern]
			if !ok {
				if r.Status != StatusResolved || r.Count != 0 || r.Delta != -p {
					t.Fatalf("resolved: %+v", r)
				}
				continue
			}
			if r.Count != c || r.Delta != c-p || r.Status != modelStatus(c, p) {
				t.Fatalf("定義と違う: %+v", r)
			}
			if r.Status == StatusUnchanged && (c != p || p <= 0) {
				t.Fatalf("unchanged は前回 1 以上で同数のときだけ: %+v", r)
			}
		}
	})
}
