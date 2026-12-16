// Package cli は tb のサブコマンド (errors / tail / show / insights) を実装する。
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"golang.org/x/term"

	"github.com/y-maeda1116/toil-buster-cli/internal/config"
	"github.com/y-maeda1116/toil-buster-cli/internal/llm"
	"github.com/y-maeda1116/toil-buster-cli/internal/provider"
	"github.com/y-maeda1116/toil-buster-cli/internal/render"
)

// IO は標準出力と標準エラー。
type IO struct {
	Stdout io.Writer
	Stderr io.Writer
}

// Deps は外部とのやりとり。テストで差し替える。nil の項目は既定の実装を使う。
type Deps struct {
	ProviderFactory func(ctx context.Context, sel provider.Selection) (provider.LogProvider, error)
	InsightsFactory func(ctx context.Context, region, profile string) (provider.InsightsClient, error)
	Getenv          func(string) string
	Now             func() time.Time
	// WriteFile は --save のファイル書き込み。
	WriteFile func(path, content string) error
	// Sleep は --live の監視間隔・insights のポーリング間隔の待機。
	Sleep func(ctx context.Context, d time.Duration) error
	// ClearScreen は --live の画面クリア。
	ClearScreen func()
	// AIFactory は --ai の要約クライアントを作る。
	AIFactory func() (llm.Summarizer, error)
	// SelectGroup はグループ名省略時の対話選択 UI。
	SelectGroup func(ctx context.Context, choices []string) (string, error)
	// IsTTY は標準入力が端末かどうか。
	IsTTY func() bool
	// Style は表の色付け。
	Style render.Style
}

// DefaultDeps は実際の AWS・HTTP・端末を使う依存を作る。
func DefaultDeps(stdout io.Writer) Deps {
	color := false
	if f, ok := stdout.(*os.File); ok {
		color = term.IsTerminal(int(f.Fd())) && os.Getenv("NO_COLOR") == "" // #nosec G115 -- ファイル記述子は小さい値
	}
	return Deps{Style: render.Style{Color: color}}
}

func (d Deps) withDefaults(stdout io.Writer) Deps {
	if d.Getenv == nil {
		d.Getenv = os.Getenv
	}
	if d.ProviderFactory == nil {
		getenv := d.Getenv
		d.ProviderFactory = func(ctx context.Context, sel provider.Selection) (provider.LogProvider, error) {
			return provider.For(ctx, sel, getenv)
		}
	}
	if d.InsightsFactory == nil {
		d.InsightsFactory = provider.NewInsights
	}
	if d.Now == nil {
		d.Now = func() time.Time { return time.Now().Truncate(time.Millisecond) }
	}
	if d.WriteFile == nil {
		d.WriteFile = func(path, content string) error {
			return os.WriteFile(path, []byte(content), 0o644) // #nosec G306 -- 利用者が指定したレポートの保存先
		}
	}
	if d.Sleep == nil {
		d.Sleep = provider.SleepContext
	}
	if d.ClearScreen == nil {
		d.ClearScreen = func() { _, _ = io.WriteString(stdout, "\x1b[2J\x1b[H") }
	}
	if d.AIFactory == nil {
		getenv := d.Getenv
		d.AIFactory = func() (llm.Summarizer, error) {
			model := getenv("TB_AI_MODEL")
			if model == "" {
				model = llm.DefaultModel
			}
			return llm.NewAnthropicSummarizer(&http.Client{Timeout: 120 * time.Second}, llm.AnthropicConfig{
				APIKey: getenv("ANTHROPIC_API_KEY"),
				Model:  model,
			})
		}
	}
	if d.IsTTY == nil {
		d.IsTTY = func() bool { return term.IsTerminal(int(os.Stdin.Fd())) } // #nosec G115 -- ファイル記述子は小さい値
	}
	if d.SelectGroup == nil {
		d.SelectGroup = func(ctx context.Context, choices []string) (string, error) {
			return InteractiveSelect(ctx, choices, os.Stdin, os.Stderr, d.Style)
		}
	}
	return d
}

func (d Deps) loadConfig() (config.AppConfig, error) {
	return config.Load(config.Env{XDGConfigHome: d.Getenv("XDG_CONFIG_HOME"), Home: d.Getenv("HOME")})
}

// positiveInt は raw (nil なら fallback) を正の整数として解釈する。
func positiveInt(flag string, raw *string, fallback int) (int, error) {
	if raw == nil {
		return fallback, nil
	}
	n, err := strconv.Atoi(strings.TrimSpace(*raw))
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("%s には正の整数を指定してください: %q", flag, *raw)
	}
	return n, nil
}

func intString(n *int) *string {
	if n == nil {
		return nil
	}
	s := strconv.Itoa(*n)
	return &s
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// classifyError は AWS のよくあるエラーに対処のガイドを添える。
func classifyError(err error) string {
	switch provider.ErrorCode(err) {
	case "ResourceNotFoundException":
		return "ロググループが見つかりません。グループ名と ~/.config/toil-buster/config.json のエイリアスを確認してください (" + err.Error() + ")"
	case "AccessDeniedException", "UnrecognizedClientException", "ExpiredTokenException":
		return authMessage(err)
	}
	var noProfile awsconfig.SharedConfigProfileNotExistError
	if errors.As(err, &noProfile) || isCredentialsError(err) {
		return authMessage(err)
	}
	return "エラー: " + err.Error()
}

func isCredentialsError(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "get credentials:") || strings.Contains(msg, "failed to refresh cached credentials")
}

func authMessage(err error) string {
	return "AWS 認証エラー。aws configure または --profile を確認してください (" + err.Error() + ")"
}

func formatError(err error) string {
	return "エラー: " + err.Error() + "\n"
}
