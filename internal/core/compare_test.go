package core

import (
	"reflect"
	"testing"
)

func TestCompareGroups(t *testing.T) {
	got := CompareGroups(
		[]GroupCount{{"same", 3}, {"down", 1}, {"up-small", 4}, {"new", 2}, {"up-big", 10}},
		[]GroupCount{{"same", 3}, {"down", 5}, {"up-small", 3}, {"gone-small", 1}, {"up-big", 1}, {"gone-big", 7}},
	)
	want := []ComparedGroup{
		{"new", 2, 0, 2, StatusNew},
		{"up-big", 10, 1, 9, StatusIncreased},
		{"up-small", 4, 3, 1, StatusIncreased},
		{"same", 3, 3, 0, StatusUnchanged},
		{"down", 1, 5, -4, StatusDecreased},
		{"gone-big", 0, 7, -7, StatusResolved},
		{"gone-small", 0, 1, -1, StatusResolved},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
	if len(CompareGroups(nil, nil)) != 0 {
		t.Fatal("両方空なら結果も空")
	}
}
