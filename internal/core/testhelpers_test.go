package core

import (
	"strings"
	"testing"
	"time"
)

func mustTime(t testing.TB, s string) time.Time {
	t.Helper()
	ts, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		t.Fatalf("parse %q: %v", s, err)
	}
	return ts
}

func wantErrContains(t *testing.T, err error, sub string) {
	t.Helper()
	if err == nil {
		t.Fatalf("エラーになるはずが成功した (期待: %q を含む)", sub)
	}
	if !strings.Contains(err.Error(), sub) {
		t.Fatalf("エラー %q に %q が含まれない", err.Error(), sub)
	}
}
