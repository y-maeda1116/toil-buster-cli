package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"

	"github.com/y-maeda1116/toil-buster-cli/internal/core"
	"github.com/y-maeda1116/toil-buster-cli/internal/render"
)

func TestDecodeKeys(t *testing.T) {
	k := func(kind core.SelectKeyKind) core.SelectKey { return core.SelectKey{Kind: kind} }
	ch := func(r rune) core.SelectKey { return core.SelectKey{Kind: core.KeyChar, Char: r} }
	cases := []struct {
		in   string
		want []core.SelectKey
	}{
		{"\r", []core.SelectKey{k(core.KeyEnter)}},
		{"\x1b", []core.SelectKey{k(core.KeyEscape)}},
		{"\x1b[A\x1b[B\x1bOA", []core.SelectKey{k(core.KeyUp), k(core.KeyDown), k(core.KeyUp)}},
		{"\x7f\x08", []core.SelectKey{k(core.KeyBackspace), k(core.KeyBackspace)}},
		{"a-日", []core.SelectKey{ch('a'), ch('-'), ch('日')}},
		{"\t\x1b[C\x1b[1;5D\x01", nil}, // 制御文字・他のエスケープシーケンスは無視
		{"\x03", []core.SelectKey{k(core.KeyEscape)}},
	}
	for _, c := range cases {
		if got := DecodeKeys([]byte(c.in)); !reflect.DeepEqual(got, c.want) {
			t.Errorf("DecodeKeys(%q) = %+v; want %+v", c.in, got, c.want)
		}
	}
}

// chunkReader は 1 回の Read で 1 チャンクずつ返す (キー入力 1 回分)。
type chunkReader struct{ chunks []string }

func (r *chunkReader) Read(p []byte) (int, error) {
	if len(r.chunks) == 0 {
		return 0, io.EOF
	}
	n := copy(p, r.chunks[0])
	r.chunks = r.chunks[1:]
	return n, nil
}

func TestRunSelect(t *testing.T) {
	choices := []string{"/a/prod-api", "/a/prod-batch"}
	var out bytes.Buffer
	got, err := RunSelect(context.Background(), choices, &chunkReader{chunks: []string{"b", "\r"}}, &out, render.Style{})
	if err != nil || got != "/a/prod-batch" {
		t.Fatalf("got %q, %v", got, err)
	}
	expectContains(t, out.String(), "ロググループを選択", "/a/prod-api", "> b", "\x1b[?25l", "\x1b[?25h")

	_, err = RunSelect(context.Background(), choices, &chunkReader{chunks: []string{"\x1b"}}, &out, render.Style{})
	if !errors.Is(err, ErrSelectCanceled) {
		t.Fatalf("Esc で中断: %v", err)
	}
	_, err = RunSelect(context.Background(), choices, &chunkReader{chunks: []string{"zzz", "\r", "\x1b"}}, &out, render.Style{})
	if !errors.Is(err, ErrSelectCanceled) {
		t.Fatalf("0 件のとき Enter は無効でキャンセルで抜けられる: %v", err)
	}
	_, err = RunSelect(context.Background(), choices, &chunkReader{}, &out, render.Style{})
	if !errors.Is(err, ErrSelectCanceled) {
		t.Fatalf("入力が尽きたら中断: %v", err)
	}
}

func TestRenderSelectScrollsWindow(t *testing.T) {
	choices := make([]string, 40)
	for i := range choices {
		choices[i] = strings.Repeat("x", i+1)
	}
	s := core.NewSelectState(choices)
	s.SelectedIndex = 30
	out := renderSelect(s, render.Style{})
	lines := strings.Split(out, "\r\n")
	if len(lines) != 2+maxVisible || !strings.Contains(out, "> "+choices[30]) || strings.Contains(out, "  "+choices[0]+"\r") {
		t.Fatalf("選択位置を中心に 15 件:\n%s", out)
	}
}
