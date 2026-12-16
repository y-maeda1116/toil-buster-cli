package render

import (
	"bytes"
	"encoding/json"

	"github.com/y-maeda1116/toil-buster-cli/internal/core"
)

// JSON 出力の形。キーの順序は旧版 (TypeScript) の出力に合わせる。
type jsonWindow struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

type jsonGroup struct {
	Pattern   string `json:"pattern"`
	Count     int    `json:"count"`
	FirstSeen string `json:"firstSeen"`
	LastSeen  string `json:"lastSeen"`
	Sample    string `json:"sample"`
}

type jsonBucket struct {
	Start string `json:"start"`
	End   string `json:"end"`
	Count int    `json:"count"`
}

type jsonCompared struct {
	Pattern   string `json:"pattern"`
	Count     int    `json:"count"`
	PrevCount int    `json:"prevCount"`
	Delta     int    `json:"delta"`
	Status    string `json:"status"`
}

type jsonComparison struct {
	TimeWindow  jsonWindow     `json:"timeWindow"`
	TotalEvents int            `json:"totalEvents"`
	Groups      []jsonCompared `json:"groups"`
}

// JSONSummary は 1 ロググループ分の JSON 出力。
type JSONSummary struct {
	LogGroup      string          `json:"logGroup"`
	TimeWindow    jsonWindow      `json:"timeWindow"`
	TotalEvents   int             `json:"totalEvents"`
	Truncated     bool            `json:"truncated"`
	Groups        []jsonGroup     `json:"groups"`
	IgnoredEvents *int            `json:"ignoredEvents,omitempty"`
	Timeline      []jsonBucket    `json:"timeline,omitempty"`
	Comparison    *jsonComparison `json:"comparison,omitempty"`
	Message       string          `json:"message,omitempty"`
}

func window(w core.TimeWindow) jsonWindow {
	return jsonWindow{Start: ISOMillis(w.Start), End: ISOMillis(w.End)}
}

// ToJSONValue は集計結果を JSON 出力の形にする。groups は上位 top 件に切り詰める。
func ToJSONValue(r core.SummaryResult, top int) JSONSummary {
	out := JSONSummary{
		LogGroup:      r.LogGroup,
		TimeWindow:    window(r.TimeWindow),
		TotalEvents:   r.TotalEvents,
		Truncated:     r.Truncated,
		Groups:        []jsonGroup{},
		IgnoredEvents: r.IgnoredEvents,
	}
	for _, g := range topGroups(r.Groups, top) {
		out.Groups = append(out.Groups, jsonGroup{
			Pattern: g.Pattern, Count: g.Count, FirstSeen: ISOMillis(g.FirstSeen), LastSeen: ISOMillis(g.LastSeen), Sample: g.Sample,
		})
	}
	if r.Timeline != nil {
		out.Timeline = make([]jsonBucket, len(r.Timeline))
		for i, b := range r.Timeline {
			out.Timeline[i] = jsonBucket{Start: ISOMillis(b.Start), End: ISOMillis(b.End), Count: b.Count}
		}
	}
	if r.Comparison != nil {
		c := &jsonComparison{TimeWindow: window(r.Comparison.TimeWindow), TotalEvents: r.Comparison.TotalEvents, Groups: []jsonCompared{}}
		for _, g := range r.Comparison.Groups {
			c.Groups = append(c.Groups, jsonCompared{Pattern: g.Pattern, Count: g.Count, PrevCount: g.PrevCount, Delta: g.Delta, Status: string(g.Status)})
		}
		out.Comparison = c
	}
	if len(r.Groups) == 0 {
		out.Message = emptyMessage
	}
	return out
}

// MarshalIndent は 2 文字インデントの JSON にする。<, >, & はエスケープしない。
func MarshalIndent(v any) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		// 出力の形は固定の構造体なので失敗しない。
		panic(err)
	}
	return buf.String()
}

// JSON は 1 ロググループ分の集計を JSON にする。
func JSON(r core.SummaryResult, top int) string {
	return MarshalIndent(ToJSONValue(r, top))
}
