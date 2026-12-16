package core

import "testing"

func TestParseIgnoreSpecs(t *testing.T) {
	specs, err := ParseIgnoreSpecs([]string{"/Connection reset/", "NoSuchElementException", "", "   ", "/"})
	if err != nil {
		t.Fatal(err)
	}
	if len(specs) != 3 || specs[0].Regex == nil || specs[1].Exact != "NoSuchElementException" || specs[2].Exact != "/" {
		t.Fatalf("got %+v", specs)
	}
	if specs, _ := ParseIgnoreSpecs(nil); len(specs) != 0 {
		t.Fatalf("空配列は空: %+v", specs)
	}
	_, err = ParseIgnoreSpecs([]string{"/[unclosed/"})
	wantErrContains(t, err, "ignore パターンの正規表現が不正です")
}

func TestIsIgnored(t *testing.T) {
	specs, _ := ParseIgnoreSpecs([]string{"NoSuchElementException", "/reset by peer/"})
	cases := map[string]bool{
		"NoSuchElementException":           true,
		"NoSuchElementException at <num>":  false, // exact は完全一致
		"Connection reset by peer (<num>)": true,  // regex は部分一致
		"timeout":                          false,
	}
	for pattern, want := range cases {
		if got := IsIgnored(pattern, specs); got != want {
			t.Errorf("IsIgnored(%q) = %v; want %v", pattern, got, want)
		}
	}
	if IsIgnored("anything", nil) {
		t.Error("spec が空なら常に false")
	}
}
