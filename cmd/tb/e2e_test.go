package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// tb を実際にビルドして起動する (E2E)。AWS には接続しない範囲を確かめる。
var tbBin string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "tb-e2e-")
	if err != nil {
		panic(err)
	}
	tbBin = filepath.Join(dir, "tb")
	if runtime.GOOS == "windows" {
		tbBin += ".exe"
	}
	out, err := exec.Command("go", "build", "-o", tbBin, ".").CombinedOutput() // #nosec G204 -- テスト用のビルド
	if err != nil {
		panic(string(out))
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

type result struct {
	code           int
	stdout, stderr string
}

func runTB(t *testing.T, args ...string) result {
	t.Helper()
	cmd := exec.Command(tbBin, args...) // #nosec G204 -- テスト用のバイナリ
	home := t.TempDir()
	cmd.Env = append(os.Environ(), "HOME="+home, "XDG_CONFIG_HOME="+home, "NO_COLOR=1")
	var out, errOut strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	code := 0
	if exitErr, ok := err.(*exec.ExitError); ok {
		code = exitErr.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return result{code, out.String(), errOut.String()}
}

func TestE2E(t *testing.T) {
	r := runTB(t, "--help")
	if r.code != 0 || !strings.Contains(r.stdout, "errors") || !strings.Contains(r.stdout, "insights") {
		t.Errorf("--help: %+v", r)
	}
	if r = runTB(t, "errors", "--help"); r.code != 0 || !strings.Contains(r.stdout, "errors [group]") {
		t.Errorf("errors --help: %+v", r)
	}
	if r = runTB(t, "tail", "--help"); r.code != 0 || !strings.Contains(r.stdout, "tail [group]") {
		t.Errorf("tail --help: %+v", r)
	}
	if r = runTB(t, "--version"); r.code != 0 || strings.TrimSpace(r.stdout) != "0.1.0" {
		t.Errorf("--version: %+v", r)
	}
	if r = runTB(t, "errors", "some-group", "--time", "bad"); r.code != 1 || !strings.Contains(r.stderr, "Invalid duration") {
		t.Errorf("不正な --time: %+v", r)
	}
	if r = runTB(t, "errors", "g", "--bogus"); r.code == 0 || !strings.Contains(r.stderr, "error") {
		t.Errorf("未知のオプション: %+v", r)
	}
	if r = runTB(t, "show", "some-group"); r.code == 0 {
		t.Errorf("show の --pattern 未指定: %+v", r)
	}
	// 標準入力が端末でないときは、グループ名の省略をエラーにする
	if r = runTB(t, "errors"); r.code != 1 || !strings.Contains(r.stderr, "TTY") {
		t.Errorf("グループ名省略 (非 TTY): %+v", r)
	}
	if r = runTB(t, "errors", "g", "--format", "json", "--fail-over", "5000"); r.code != 1 || !strings.HasPrefix(r.stderr, `{"error":`) {
		t.Errorf("json のエラーは構造化: %+v", r)
	}
}
