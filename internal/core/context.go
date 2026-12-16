package core

// ContextLine は文脈表示の 1 行。Matched はパターンに一致した行。
type ContextLine[T any] struct {
	Event   T
	Matched bool
}

// WithContext はマッチ位置の前後 n 行を文脈として返す。
// 複数マッチの文脈が重なる場合は区間をマージし、元の順序を保つ。
func WithContext[T any](events []T, matchIndexes []int, n int) []ContextLine[T] {
	isMatch := make(map[int]bool, len(matchIndexes))
	taken := make([]bool, len(events))
	for _, idx := range matchIndexes {
		isMatch[idx] = true
		for i := max(0, idx-n); i <= min(len(events)-1, idx+n); i++ {
			taken[i] = true
		}
	}
	var lines []ContextLine[T]
	for i, ok := range taken {
		if ok {
			lines = append(lines, ContextLine[T]{Event: events[i], Matched: isMatch[i]})
		}
	}
	return lines
}
