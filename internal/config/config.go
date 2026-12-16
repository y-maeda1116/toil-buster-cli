// Package config は ~/.config/toil-buster/config.json を読み込む。
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Defaults は CLI オプションを省略したときの既定値。
type Defaults struct {
	Region  string `json:"region,omitempty"`
	Time    string `json:"time,omitempty"`
	Format  string `json:"format,omitempty"`
	Profile string `json:"profile,omitempty"`
	Top     *int   `json:"top,omitempty"`
	Limit   *int   `json:"limit,omitempty"`
	// Provider は使用するログバックエンド (cloudwatch | datadog)。
	Provider string `json:"provider,omitempty"`
}

// AppConfig は設定ファイルの内容。
type AppConfig struct {
	Aliases map[string]string `json:"aliases"`
	// Ignore は抑制する既知エラーのパターン。/.../ 形式は正規表現、それ以外は正規化済みパターンとの完全一致。
	Ignore   []string `json:"ignore"`
	Defaults Defaults `json:"defaults"`
}

// Env は設定ファイルの場所を決める環境変数。
type Env struct {
	XDGConfigHome string
	Home          string
}

// FilePath は設定ファイルのパスを返す。XDG_CONFIG_HOME があればその直下、なければ $HOME/.config。
func FilePath(env Env) string {
	base := env.XDGConfigHome
	if base == "" {
		base = filepath.Join(env.Home, ".config")
	}
	return filepath.Join(base, "toil-buster", "config.json")
}

// Load は設定ファイルを読む。ファイルがなければ空の設定を返す。
func Load(env Env) (AppConfig, error) {
	path := FilePath(env)
	empty := AppConfig{Aliases: map[string]string{}, Ignore: []string{}}
	raw, err := os.ReadFile(path) // #nosec G304 -- 利用者自身の設定ファイルを読む
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return empty, nil
		}
		return empty, fmt.Errorf("設定ファイルを読み込めません: %s (%w)", path, err)
	}
	if !json.Valid(raw) {
		return empty, fmt.Errorf("設定ファイルのJSONが不正です: %s", path)
	}
	// 未知のキーは無視する (旧版の zod スキーマと同じ)。
	var cfg AppConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return empty, fmt.Errorf("設定ファイルの形式が不正です: %s", path)
	}
	if err := validate(cfg.Defaults); err != nil {
		return empty, fmt.Errorf("設定ファイルの形式が不正です: %s (%s)", path, err.Error())
	}
	if cfg.Aliases == nil {
		cfg.Aliases = map[string]string{}
	}
	if cfg.Ignore == nil {
		cfg.Ignore = []string{}
	}
	return cfg, nil
}

func validate(d Defaults) error {
	switch d.Format {
	case "", "table", "json", "md":
	default:
		return fmt.Errorf("defaults.format は table | json | md: %q", d.Format)
	}
	switch d.Provider {
	case "", "cloudwatch", "datadog":
	default:
		return fmt.Errorf("defaults.provider は cloudwatch | datadog: %q", d.Provider)
	}
	if d.Top != nil && *d.Top <= 0 {
		return errors.New("defaults.top は正の整数")
	}
	if d.Limit != nil && *d.Limit <= 0 {
		return errors.New("defaults.limit は正の整数")
	}
	return nil
}

// ResolveGroupName はエイリアスを解決する。未登録ならそのまま返す。
func ResolveGroupName(name string, aliases map[string]string) string {
	if v, ok := aliases[name]; ok {
		return v
	}
	return name
}
