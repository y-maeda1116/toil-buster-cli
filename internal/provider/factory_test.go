package provider

import (
	"strings"
	"testing"
)

func TestFor(t *testing.T) {
	env := map[string]string{"DD_API_KEY": "k", "DD_APP_KEY": "a"}
	getenv := func(k string) string { return env[k] }
	// 認証情報の読み込みは遅延するので、AWS の資格情報なしでもクライアントは作れる。
	t.Setenv("AWS_REGION", "ap-northeast-1")
	t.Setenv("AWS_CONFIG_FILE", "/nonexistent")
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", "/nonexistent")
	if p, err := For(ctx, Selection{}, getenv); err != nil {
		t.Fatalf("既定は cloudwatch: %v", err)
	} else if _, ok := p.(*CloudWatchProvider); !ok {
		t.Fatalf("got %T", p)
	}
	p, err := For(ctx, Selection{Provider: "datadog"}, getenv)
	if err != nil {
		t.Fatal(err)
	}
	if dd, ok := p.(*DatadogProvider); !ok || dd.config.Site != "datadoghq.com" {
		t.Fatalf("got %+v", p)
	}
	delete(env, "DD_API_KEY")
	if _, err := For(ctx, Selection{Provider: "datadog"}, getenv); err == nil || !strings.Contains(err.Error(), "DD_API_KEY") {
		t.Fatalf("got %v", err)
	}
	if _, err := For(ctx, Selection{Provider: "splunk"}, getenv); err == nil || !strings.Contains(err.Error(), "不明な provider") {
		t.Fatalf("got %v", err)
	}
	if c, err := NewInsights(ctx, "ap-northeast-1", ""); err != nil || c == nil {
		t.Fatalf("got %v", err)
	}
}
