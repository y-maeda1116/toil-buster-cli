package core

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

type fakeSource struct {
	byPrefix map[string][]string
	calls    []string
}

func (f *fakeSource) ListGroupNames(_ context.Context, prefix string) ([]string, error) {
	f.calls = append(f.calls, prefix)
	return f.byPrefix[prefix], nil
}

func TestResolveGroupExpressions(t *testing.T) {
	ctx := context.Background()
	aliases := map[string]string{"api": "/aws/lambda/prod-api", "workers": "/aws/ecs/worker-*"}
	src := &fakeSource{byPrefix: map[string][]string{
		"prod-":            {"prod-a", "prod-b"},
		"/aws/ecs/worker-": {"/aws/ecs/worker-1"},
	}}
	got, err := ResolveGroupExpressions(ctx, "/aws/lambda/x", aliases, src)
	if err != nil || !reflect.DeepEqual(got, []string{"/aws/lambda/x"}) || len(src.calls) != 0 {
		t.Fatalf("完全名は問い合わせない: %v %v %v", got, err, src.calls)
	}
	got, _ = ResolveGroupExpressions(ctx, " api , prod-* ,workers,api,prod-a", aliases, src)
	want := []string{"/aws/lambda/prod-api", "prod-a", "prod-b", "/aws/ecs/worker-1"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("エイリアス・展開・重複排除・空白: %v", got)
	}
	_, err = ResolveGroupExpressions(ctx, "nope-*", aliases, src)
	wantErrContains(t, err, "ロググループが見つかりません")

	many := make([]string, MaxGroups+1)
	for i := range many {
		many[i] = fmt.Sprintf("g-%d", i)
	}
	_, err = ResolveGroupExpressions(ctx, "g-*", nil, &fakeSource{byPrefix: map[string][]string{"g-": many}})
	wantErrContains(t, err, "上限")
	half := &fakeSource{byPrefix: map[string][]string{"a-": many[:15], "b-": many[:15]}}
	_, err = ResolveGroupExpressions(ctx, "a-*,b-*", nil, half)
	if err == nil || !strings.Contains(err.Error(), "30 件") {
		t.Fatalf("累積の上限: %v", err)
	}
}
