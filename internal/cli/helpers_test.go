package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/y-maeda1116/toil-buster-cli/internal/core"
	"github.com/y-maeda1116/toil-buster-cli/internal/provider"
)

var now = time.Date(2026, 10, 3, 10, 0, 0, 0, time.UTC)

func at(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		panic(err)
	}
	return t
}

// fakeProvider は用意した取得結果を順に返す (最後の結果は繰り返す)。
type fakeProvider struct {
	results   []provider.FetchResult
	err       error
	fetchFn   func(q provider.LogQuery) (provider.FetchResult, error)
	names     []string
	queries   []provider.LogQuery
	listCalls []string
}

func (f *fakeProvider) Fetch(_ context.Context, q provider.LogQuery) (provider.FetchResult, error) {
	f.queries = append(f.queries, q)
	if f.fetchFn != nil {
		return f.fetchFn(q)
	}
	if f.err != nil {
		return provider.FetchResult{}, f.err
	}
	if len(f.results) == 0 {
		return provider.FetchResult{}, nil
	}
	r := f.results[0]
	if len(f.results) > 1 {
		f.results = f.results[1:]
	}
	return r, nil
}

func (f *fakeProvider) ListGroupNames(_ context.Context, prefix string) ([]string, error) {
	f.listCalls = append(f.listCalls, prefix)
	return f.names, nil
}

func events(pairs ...string) provider.FetchResult {
	var r provider.FetchResult
	for i := 0; i < len(pairs); i += 2 {
		r.Events = append(r.Events, core.LogEvent{Timestamp: at(pairs[i]), Message: pairs[i+1]})
	}
	return r
}

var okResult = events("2026-10-03T09:55:00Z", "timeout id=1111", "2026-10-03T09:58:00Z", "timeout id=2222")

// harness はテスト用の依存。selections に providerFactory へ渡った選択を記録する。
type harness struct {
	deps       Deps
	env        map[string]string
	selections []provider.Selection
	cleared    int
	saved      map[string]string
}

func newHarness(t *testing.T, p provider.LogProvider) *harness {
	h := &harness{env: map[string]string{"HOME": t.TempDir()}, saved: map[string]string{}}
	h.deps = Deps{
		ProviderFactory: func(_ context.Context, sel provider.Selection) (provider.LogProvider, error) {
			h.selections = append(h.selections, sel)
			return p, nil
		},
		Getenv:      func(k string) string { return h.env[k] },
		Now:         func() time.Time { return now },
		Sleep:       func(context.Context, time.Duration) error { return nil },
		ClearScreen: func() { h.cleared++ },
		WriteFile: func(path, content string) error {
			h.saved[path] = content
			return nil
		},
		IsTTY: func() bool { return false },
	}
	return h
}

// withConfig は一時ディレクトリに設定ファイルを置き、XDG_CONFIG_HOME をそこへ向ける。
func (h *harness) withConfig(t *testing.T, content string) *harness {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "toil-buster"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "toil-buster", "config.json"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	h.env["XDG_CONFIG_HOME"] = dir
	return h
}

type runResult struct {
	code           int
	stdout, stderr string
}

func (h *harness) run(args ...string) runResult {
	var out, errOut bytes.Buffer
	code := Run(context.Background(), args, IO{Stdout: &out, Stderr: &errOut}, h.deps)
	return runResult{code: code, stdout: out.String(), stderr: errOut.String()}
}

func expectCode(t *testing.T, r runResult, code int) {
	t.Helper()
	if r.code != code {
		t.Fatalf("終了コード %d (期待 %d)\nstdout:\n%s\nstderr:\n%s", r.code, code, r.stdout, r.stderr)
	}
}

func expectContains(t *testing.T, text string, subs ...string) {
	t.Helper()
	for _, s := range subs {
		if !strings.Contains(text, s) {
			t.Errorf("%q が含まれない:\n%s", s, text)
		}
	}
}

func expectNotContains(t *testing.T, text string, subs ...string) {
	t.Helper()
	for _, s := range subs {
		if strings.Contains(text, s) {
			t.Errorf("%q が含まれる:\n%s", s, text)
		}
	}
}

var errBoom = errors.New("boom")
