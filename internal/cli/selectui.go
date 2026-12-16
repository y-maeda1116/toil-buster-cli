package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf8"

	"golang.org/x/term"

	"github.com/y-maeda1116/toil-buster-cli/internal/core"
	"github.com/y-maeda1116/toil-buster-cli/internal/render"
)

const (
	maxVisible   = 15
	selectHeader = "ロググループを選択 (入力で絞り込み / Enter 確定 / Esc 中断)"
)

// ErrSelectCanceled は対話選択を Esc / Ctrl+C で中断したときのエラー。
var ErrSelectCanceled = errors.New("ロググループの選択を中断しました")

// DecodeKeys は raw モードの端末から読んだバイト列を選択 UI のキーに変換する。
// 矢印キー (ESC [ A / ESC [ B) 以外のエスケープシーケンスと制御文字は無視する。
// ESC が単独で届いたときは Esc キー、Ctrl+C も中断として扱う。
func DecodeKeys(buf []byte) []core.SelectKey {
	var keys []core.SelectKey
	for i := 0; i < len(buf); {
		c := buf[i]
		switch {
		case c == '\r' || c == '\n':
			keys = append(keys, core.SelectKey{Kind: core.KeyEnter})
			i++
		case c == 0x7f || c == 0x08:
			keys = append(keys, core.SelectKey{Kind: core.KeyBackspace})
			i++
		case c == 0x03:
			keys = append(keys, core.SelectKey{Kind: core.KeyEscape})
			i++
		case c == 0x1b:
			if i+1 >= len(buf) || (buf[i+1] != '[' && buf[i+1] != 'O') {
				keys = append(keys, core.SelectKey{Kind: core.KeyEscape})
				i++
				continue
			}
			// CSI / SS3: パラメータの後の終端文字 (0x40-0x7e) までを 1 つのシーケンスとして読む。
			j := i + 2
			for j < len(buf) && (buf[j] < 0x40 || buf[j] > 0x7e) {
				j++
			}
			if j < len(buf) {
				switch buf[j] {
				case 'A':
					keys = append(keys, core.SelectKey{Kind: core.KeyUp})
				case 'B':
					keys = append(keys, core.SelectKey{Kind: core.KeyDown})
				}
			}
			i = j + 1
		case c < 0x20:
			i++
		default:
			r, size := utf8.DecodeRune(buf[i:])
			if r != utf8.RuneError {
				keys = append(keys, core.SelectKey{Kind: core.KeyChar, Char: r})
			}
			i += size
		}
	}
	return keys
}

// renderSelect は候補一覧を描く。選択位置が見えるよう最大 15 件の窓をずらす。
func renderSelect(state core.SelectState, style render.Style) string {
	half := maxVisible / 2
	start := max(0, min(state.SelectedIndex-half, max(len(state.Filtered)-maxVisible, 0)))
	end := min(start+maxVisible, len(state.Filtered))
	lines := []string{selectHeader, "> " + render.SanitizeTerminal(state.Query)}
	for i, choice := range state.Filtered[start:end] {
		if start+i == state.SelectedIndex {
			lines = append(lines, style.Bold("> "+render.SanitizeTerminal(choice)))
		} else {
			lines = append(lines, "  "+render.SanitizeTerminal(choice))
		}
	}
	for i := range lines {
		lines[i] = "\x1b[2K" + lines[i]
	}
	return strings.Join(lines, "\r\n")
}

// RunSelect はキー入力 in を読みながら out に描画し、確定した候補を返す。
// 端末の raw モード切り替えは呼び出し側で行う (テストではパイプを渡す)。
func RunSelect(ctx context.Context, choices []string, in io.Reader, out io.Writer, style render.Style) (string, error) {
	state := core.NewSelectState(choices)
	lastLines := 0
	draw := func() {
		if lastLines > 0 {
			_, _ = fmt.Fprintf(out, "\x1b[%dA\r", lastLines-1)
		}
		rendered := renderSelect(state, style)
		_, _ = io.WriteString(out, rendered)
		lastLines = strings.Count(rendered, "\r\n") + 1
	}
	_, _ = io.WriteString(out, "\x1b[?25l") // カーソル非表示
	defer func() { _, _ = io.WriteString(out, "\x1b[?25h\r\n") }()
	draw()
	buf := make([]byte, 256)
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		n, err := in.Read(buf)
		for _, key := range DecodeKeys(buf[:n]) {
			result := core.HandleKey(state, key)
			state = result.State
			switch result.Action {
			case core.ActionAccept:
				return result.Value, nil
			case core.ActionCancel:
				return "", ErrSelectCanceled
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return "", ErrSelectCanceled
			}
			return "", err
		}
		draw()
	}
}

// InteractiveSelect は端末を raw モードにして fzf 風のインクリメンタル検索で 1 つ選ばせる。
func InteractiveSelect(ctx context.Context, choices []string, in *os.File, out io.Writer, style render.Style) (string, error) {
	fd := int(in.Fd()) // #nosec G115 -- ファイル記述子は小さい値
	old, err := term.MakeRaw(fd)
	if err != nil {
		return "", fmt.Errorf("端末を対話モードにできません: %w", err)
	}
	defer func() { _ = term.Restore(fd, old) }()
	return RunSelect(ctx, choices, in, out, style)
}
