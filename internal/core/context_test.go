package core

import (
	"reflect"
	"testing"
)

func TestWithContext(t *testing.T) {
	events := []string{"a", "b", "c", "d", "e", "f", "g"}
	got := WithContext(events, []int{3}, 1)
	want := []ContextLine[string]{{"c", false}, {"d", true}, {"e", false}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("前後 N 行: %+v", got)
	}
	got = WithContext(events, []int{2, 3}, 1)
	if len(got) != 4 || got[0].Event != "b" || got[3].Event != "e" || !got[1].Matched || !got[2].Matched {
		t.Fatalf("重なりはマージ: %+v", got)
	}
	got = WithContext(events, []int{0, 6}, 2)
	if len(got) != 6 || got[0].Event != "a" || got[5].Event != "g" {
		t.Fatalf("端: %+v", got)
	}
	if len(WithContext(events, nil, 2)) != 0 {
		t.Fatal("マッチなしなら空")
	}
}
