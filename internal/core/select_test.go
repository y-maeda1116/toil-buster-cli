package core

import (
	"reflect"
	"testing"
)

func key(r rune) SelectKey { return SelectKey{Kind: KeyChar, Char: r} }

var (
	enter     = SelectKey{Kind: KeyEnter}
	escape    = SelectKey{Kind: KeyEscape}
	up        = SelectKey{Kind: KeyUp}
	down      = SelectKey{Kind: KeyDown}
	backspace = SelectKey{Kind: KeyBackspace}
)

func TestSelectStateMachine(t *testing.T) {
	choices := []string{"/aws/lambda/prod-api", "/aws/lambda/prod-batch", "/aws/ecs/STG-web"}
	s := NewSelectState(choices)
	if s.Query != "" || s.SelectedIndex != 0 || !reflect.DeepEqual(s.Filtered, choices) {
		t.Fatalf("初期状態: %+v", s)
	}
	s = HandleKey(s, key('s')).State
	s = HandleKey(s, key('T')).State
	s = HandleKey(s, key('g')).State
	if !reflect.DeepEqual(s.Filtered, []string{"/aws/ecs/STG-web"}) {
		t.Fatalf("大文字小文字を無視して絞り込む: %+v", s.Filtered)
	}
	s = HandleKey(NewSelectState(choices), down).State
	s = HandleKey(s, down).State
	s = HandleKey(s, down).State
	if s.SelectedIndex != 2 {
		t.Fatalf("down は範囲内: %d", s.SelectedIndex)
	}
	s = HandleKey(HandleKey(HandleKey(s, up).State, up).State, up).State
	if s.SelectedIndex != 0 {
		t.Fatalf("up は範囲内: %d", s.SelectedIndex)
	}
	r := HandleKey(HandleKey(s, down).State, enter)
	if r.Action != ActionAccept || r.Value != choices[1] {
		t.Fatalf("Enter で確定: %+v", r)
	}
	if HandleKey(s, escape).Action != ActionCancel {
		t.Fatal("Esc でキャンセル")
	}
	s = HandleKey(HandleKey(NewSelectState(choices), key('z')).State, enter).State
	if r := HandleKey(s, enter); len(s.Filtered) != 0 || r.Action != ActionNone {
		t.Fatalf("0 件で Enter は無効: %+v", r)
	}
	s = HandleKey(s, backspace).State
	if r := HandleKey(s, enter); r.Action != ActionAccept || r.Value != choices[0] {
		t.Fatalf("Backspace で候補が戻ると先頭を確定できる: %+v", r)
	}
	s = HandleKey(HandleKey(HandleKey(NewSelectState(choices), down).State, down).State, key('h')).State
	if s.SelectedIndex != 0 {
		t.Fatalf("絞り込み後の範囲に収める: %+v", s)
	}
}
