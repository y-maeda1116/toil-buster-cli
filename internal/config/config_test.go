package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func withConfig(t *testing.T, content string) Env {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "toil-buster"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "toil-buster", "config.json"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return Env{XDGConfigHome: dir, Home: dir}
}

func TestFilePath(t *testing.T) {
	if got := FilePath(Env{XDGConfigHome: "/x", Home: "/h"}); got != filepath.Join("/x", "toil-buster", "config.json") {
		t.Fatal(got)
	}
	if got := FilePath(Env{Home: "/h"}); got != filepath.Join("/h", ".config", "toil-buster", "config.json") {
		t.Fatal(got)
	}
}

func TestLoad(t *testing.T) {
	cfg, err := Load(Env{Home: t.TempDir()})
	if err != nil || len(cfg.Aliases) != 0 || len(cfg.Ignore) != 0 || cfg.Defaults.Top != nil {
		t.Fatalf("ファイルがなければ既定: %+v, %v", cfg, err)
	}
	cfg, err = Load(withConfig(t, `{"aliases":{"prod-api":"/aws/lambda/prod-api"},"ignore":["NoSuch","/reset/"],
		"defaults":{"region":"ap-northeast-1","time":"30m","format":"md","top":5,"limit":200,"provider":"datadog"},"unknown":1}`))
	if err != nil || cfg.Aliases["prod-api"] != "/aws/lambda/prod-api" || len(cfg.Ignore) != 2 || cfg.Defaults.Region != "ap-northeast-1" ||
		*cfg.Defaults.Top != 5 || *cfg.Defaults.Limit != 200 || cfg.Defaults.Format != "md" || cfg.Defaults.Provider != "datadog" {
		t.Fatalf("有効な設定: %+v, %v", cfg, err)
	}
	cfg, err = Load(withConfig(t, `{"defaults":{"time":"1h"}}`))
	if err != nil || cfg.Defaults.Time != "1h" || cfg.Aliases == nil || cfg.Ignore == nil {
		t.Fatalf("部分的な指定: %+v, %v", cfg, err)
	}
	for content, want := range map[string]string{
		"{ broken":                             "JSONが不正",
		`{"aliases": 1}`:                       "形式が不正",
		`{"ignore": [1]}`:                      "形式が不正",
		`{"defaults": {"top": 0}}`:             "形式が不正",
		`{"defaults": {"top": 1.5}}`:           "形式が不正",
		`{"defaults": {"format": "csv"}}`:      "形式が不正",
		`{"defaults": {"provider": "splunk"}}`: "形式が不正",
	} {
		if _, err := Load(withConfig(t, content)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v", content, err)
		}
	}
}

func TestResolveGroupName(t *testing.T) {
	aliases := map[string]string{"api": "/real/api"}
	if ResolveGroupName("api", aliases) != "/real/api" || ResolveGroupName("other", aliases) != "other" {
		t.Fatal("alias")
	}
}
