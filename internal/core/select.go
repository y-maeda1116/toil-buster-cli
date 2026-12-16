package core

import "strings"

// SelectKeyKind は対話選択 UI のキー種別。
type SelectKeyKind int

// キー種別。KeyChar は 1 文字の入力 (絞り込みクエリに追加)。
const (
	KeyChar SelectKeyKind = iota
	KeyEnter
	KeyEscape
	KeyUp
	KeyDown
	KeyBackspace
)

// SelectKey は 1 回のキー入力。
type SelectKey struct {
	Kind SelectKeyKind
	Char rune
}

// SelectState は対話選択の状態。
type SelectState struct {
	Choices       []string
	Query         string
	Filtered      []string
	SelectedIndex int
}

// SelectAction は Enter 確定 / Esc 中断。どちらでもなければ継続。
type SelectAction int

// 選択の結果。
const (
	ActionNone SelectAction = iota
	ActionAccept
	ActionCancel
)

// SelectResult はキー処理後の状態と結果。
type SelectResult struct {
	State  SelectState
	Action SelectAction
	Value  string
}

// clampIndex は選択位置を 0 〜 len-1 に収める (候補が 0 件なら 0)。
// 0 件のときに -1 にすると、Backspace で候補が戻っても -1 のままで Enter が効かなくなる。
func clampIndex(index, n int) int {
	if n == 0 {
		return 0
	}
	return min(max(index, 0), n-1)
}

func filterChoices(choices []string, query string) []string {
	q := strings.ToLower(query)
	out := make([]string, 0, len(choices))
	for _, c := range choices {
		if strings.Contains(strings.ToLower(c), q) {
			out = append(out, c)
		}
	}
	return out
}

// NewSelectState は先頭を選択した初期状態を作る。
func NewSelectState(choices []string) SelectState {
	return SelectState{Choices: choices, Filtered: choices}
}

// HandleKey は 1 キー分の状態遷移を行う。
func HandleKey(state SelectState, key SelectKey) SelectResult {
	switch key.Kind {
	case KeyEnter:
		if state.SelectedIndex < 0 || state.SelectedIndex >= len(state.Filtered) {
			return SelectResult{State: state}
		}
		return SelectResult{State: state, Action: ActionAccept, Value: state.Filtered[state.SelectedIndex]}
	case KeyEscape:
		return SelectResult{State: state, Action: ActionCancel}
	case KeyDown:
		state.SelectedIndex = clampIndex(state.SelectedIndex+1, len(state.Filtered))
		return SelectResult{State: state}
	case KeyUp:
		state.SelectedIndex = clampIndex(state.SelectedIndex-1, len(state.Filtered))
		return SelectResult{State: state}
	case KeyBackspace:
		r := []rune(state.Query)
		if len(r) > 0 {
			r = r[:len(r)-1]
		}
		return SelectResult{State: requery(state, string(r))}
	case KeyChar:
		return SelectResult{State: requery(state, state.Query+string(key.Char))}
	default:
		return SelectResult{State: state}
	}
}

func requery(state SelectState, query string) SelectState {
	filtered := filterChoices(state.Choices, query)
	return SelectState{
		Choices:       state.Choices,
		Query:         query,
		Filtered:      filtered,
		SelectedIndex: clampIndex(state.SelectedIndex, len(filtered)),
	}
}
