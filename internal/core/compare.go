package core

import "sort"

// CompareStatus は前回窓との比較結果。
type CompareStatus string

// 比較結果の種類。
const (
	StatusNew       CompareStatus = "new"
	StatusIncreased CompareStatus = "increased"
	StatusUnchanged CompareStatus = "unchanged"
	StatusDecreased CompareStatus = "decreased"
	StatusResolved  CompareStatus = "resolved"
)

var statusOrder = map[CompareStatus]int{
	StatusNew: 0, StatusIncreased: 1, StatusUnchanged: 2, StatusDecreased: 3, StatusResolved: 4,
}

// GroupCount はパターンごとの件数。
type GroupCount struct {
	Pattern string
	Count   int
}

// ComparedGroup は今回と前回の件数の比較。
type ComparedGroup struct {
	Pattern   string
	Count     int
	PrevCount int
	Delta     int
	Status    CompareStatus
}

// CompareGroups は今回と前回のパターン別件数を比べる。
// 並びは new → increased → unchanged → decreased → resolved、同じ status では変化の大きい順。
func CompareGroups(current, previous []GroupCount) []ComparedGroup {
	prevByPattern := make(map[string]int, len(previous))
	for _, g := range previous {
		prevByPattern[g.Pattern] = g.Count
	}
	currentPatterns := make(map[string]bool, len(current))
	result := make([]ComparedGroup, 0, len(current)+len(previous))
	for _, g := range current {
		currentPatterns[g.Pattern] = true
		prev := prevByPattern[g.Pattern]
		delta := g.Count - prev
		status := StatusUnchanged
		switch {
		case prev == 0:
			status = StatusNew
		case delta > 0:
			status = StatusIncreased
		case delta < 0:
			status = StatusDecreased
		}
		result = append(result, ComparedGroup{Pattern: g.Pattern, Count: g.Count, PrevCount: prev, Delta: delta, Status: status})
	}
	for _, g := range previous {
		if !currentPatterns[g.Pattern] {
			result = append(result, ComparedGroup{Pattern: g.Pattern, PrevCount: g.Count, Delta: -g.Count, Status: StatusResolved})
		}
	}
	// resolved は delta が常に負のため「消えた件数が大きい順」を明示する。
	sort.SliceStable(result, func(i, j int) bool {
		a, b := result[i], result[j]
		if statusOrder[a.Status] != statusOrder[b.Status] {
			return statusOrder[a.Status] < statusOrder[b.Status]
		}
		if a.Status == StatusResolved {
			return a.PrevCount > b.PrevCount
		}
		return a.Delta > b.Delta
	})
	return result
}
