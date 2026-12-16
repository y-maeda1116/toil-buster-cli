package cli

import (
	"context"
	"io"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/y-maeda1116/toil-buster-cli/internal/version"
)

// 終了コード: 0=正常 / 1=コマンドエラー / 2=閾値超過 (--fail-over) / 130=Ctrl+C で中断。
const (
	ExitOK          = 0
	ExitError       = 1
	ExitThreshold   = 2
	ExitInterrupted = 130
)

// flagValue は指定されたオプションの値を返す。指定がなければ nil (設定ファイルの既定値を使うため)。
func flagValue(fs *pflag.FlagSet, name string) *string {
	if !fs.Changed(name) {
		return nil
	}
	v, err := fs.GetString(name)
	if err != nil {
		return nil
	}
	return &v
}

func flagBool(fs *pflag.FlagSet, name string) bool {
	v, err := fs.GetBool(name)
	return err == nil && v
}

func groupArg(args []string) *string {
	if len(args) == 0 {
		return nil
	}
	return &args[0]
}

// Run は tb を実行して終了コードを返す。
func Run(ctx context.Context, args []string, out IO, deps Deps) int {
	deps = deps.withDefaults(out.Stdout)
	code := ExitOK
	root := &cobra.Command{
		Use:           "tb",
		Short:         "Toil Buster - CloudWatch Logs エラー抽出・統計CLI",
		Version:       version.Version,
		SilenceErrors: true,
		SilenceUsage:  true,
	}
	root.SetVersionTemplate("{{.Version}}\n")
	root.SetOut(out.Stdout)
	root.SetErr(out.Stderr)
	root.CompletionOptions.DisableDefaultCmd = true
	root.AddCommand(
		newErrorsCommand(ctx, out, deps, &code),
		newTailCommand(ctx, out, deps, &code),
		newShowCommand(ctx, out, deps, &code),
		newInsightsCommand(ctx, out, deps, &code),
	)
	root.SetArgs(args)
	if err := root.ExecuteContext(ctx); err != nil {
		_, _ = io.WriteString(out.Stderr, "error: "+err.Error()+"\n(tb --help で使い方を表示します)\n")
		return ExitError
	}
	if code != ExitOK && ctx.Err() != nil {
		return ExitInterrupted
	}
	return code
}

func addAWSFlags(fs *pflag.FlagSet) {
	fs.String("profile", "", "AWS profile")
	fs.String("region", "", "AWS region")
}

func addProviderFlag(fs *pflag.FlagSet) {
	fs.String("provider", "", "ログバックエンド (cloudwatch | datadog)。datadog は DD_API_KEY / DD_APP_KEY / DD_SITE を使う")
}

func maxOneGroup(cmd *cobra.Command, args []string) error {
	return cobra.MaximumNArgs(1)(cmd, args)
}
