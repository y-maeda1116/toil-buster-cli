package core

import (
	"sort"
	"time"
)

// LogEvent は取得したログ 1 件。
type LogEvent struct {
	Timestamp time.Time
	Message   string
}

// ErrorGroupStats は正規化後のパターンごとの集計。
type ErrorGroupStats struct {
	Pattern   string
	Count     int
	FirstSeen time.Time
	LastSeen  time.Time
	Sample    string
}

// ComparisonResult は --compare の比較窓の集計。
type ComparisonResult struct {
	TimeWindow  TimeWindow
	TotalEvents int
	Groups      []ComparedGroup
}

// SummaryResult は 1 ロググループ分の集計結果。
type SummaryResult struct {
	LogGroup    string
	TimeWindow  TimeWindow
	TotalEvents int
	Truncated   bool
	Groups      []ErrorGroupStats
	// IgnoredEvents は ignore パターンで除外 (または ShowIgnored 時に検出) したイベント数。0 件なら nil。
	IgnoredEvents *int
	Timeline      []TimeBucket
	Comparison    *ComparisonResult
}

// IgnoreOptions は既知エラーの抑制設定。ShowIgnored は --show-ignored 相当 (除外せず表示)。
type IgnoreOptions struct {
	Specs       []IgnoreSpec
	ShowIgnored bool
}

// AggregateEvents はイベントを正規化パターンごとに集計し、件数の多い順に並べる。
// bucket が 0 より大きければ (ignore で除外した後のイベントで) タイムラインも作る。
func AggregateEvents(logGroup string, window TimeWindow, events []LogEvent, truncated bool, bucket time.Duration, ignore IgnoreOptions) (SummaryResult, error) {
	index := map[string]int{}
	var groups []ErrorGroupStats
	visible := make([]LogEvent, 0, len(events))
	ignored := 0
	for _, e := range events {
		pattern := NormalizeMessage(e.Message)
		if len(ignore.Specs) > 0 && IsIgnored(pattern, ignore.Specs) {
			ignored++
			if !ignore.ShowIgnored {
				continue
			}
		}
		visible = append(visible, e)
		if i, ok := index[pattern]; ok {
			g := &groups[i]
			g.Count++
			if e.Timestamp.Before(g.FirstSeen) {
				g.FirstSeen = e.Timestamp
			}
			if e.Timestamp.After(g.LastSeen) {
				g.LastSeen = e.Timestamp
			}
			continue
		}
		index[pattern] = len(groups)
		groups = append(groups, ErrorGroupStats{Pattern: pattern, Count: 1, FirstSeen: e.Timestamp, LastSeen: e.Timestamp, Sample: e.Message})
	}
	// 同数のときは最初に現れた順を保つ。
	sort.SliceStable(groups, func(i, j int) bool { return groups[i].Count > groups[j].Count })
	result := SummaryResult{
		LogGroup:    logGroup,
		TimeWindow:  window,
		TotalEvents: len(events),
		Truncated:   truncated,
		Groups:      groups,
	}
	if ignored > 0 {
		result.IgnoredEvents = &ignored
	}
	if bucket > 0 {
		timeline, err := ComputeTimeline(visible, window, bucket)
		if err != nil {
			return SummaryResult{}, err
		}
		result.Timeline = timeline
	}
	return result, nil
}

// GroupCounts は集計結果をパターンと件数だけの一覧にする (比較用)。
func GroupCounts(groups []ErrorGroupStats) []GroupCount {
	out := make([]GroupCount, len(groups))
	for i, g := range groups {
		out[i] = GroupCount{Pattern: g.Pattern, Count: g.Count}
	}
	return out
}
