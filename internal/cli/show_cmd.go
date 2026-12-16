package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"

	"github.com/spf13/cobra"

	"github.com/y-maeda1116/toil-buster-cli/internal/core"
	"github.com/y-maeda1116/toil-buster-cli/internal/provider"
	"github.com/y-maeda1116/toil-buster-cli/internal/render"
)

type showOptions struct {
	pattern, time, context, limit, provider, profile, region *string
}

func newShowCommand(ctx context.Context, out IO, deps Deps, code *int) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "show [group] --pattern <regex>",
		Short: "正規表現に一致した行と前後の文脈を生ログで表示 (グループ省略時は対話選択)",
		Args:  maxOneGroup,
	}
	fs := cmd.Flags()
	fs.String("pattern", "", "表示したい行の正規表現 (Go の正規表現構文)")
	fs.StringP("time", "t", "", "遡る時間窓。デフォルト 15m")
	fs.String("context", "", "マッチ行の前後文脈行数。デフォルト 2")
	fs.String("limit", "", "取得最大イベント数。デフォルト 1000")
	addProviderFlag(fs)
	addAWSFlags(fs)
	_ = cmd.MarkFlagRequired("pattern")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		*code = runShow(ctx, groupArg(args), showOptions{
			pattern: flagValue(fs, "pattern"), time: flagValue(fs, "time"), context: flagValue(fs, "context"),
			limit: flagValue(fs, "limit"), provider: flagValue(fs, "provider"), profile: flagValue(fs, "profile"),
			region: flagValue(fs, "region"),
		}, out, deps)
		return nil
	}
	return cmd
}

func runShow(ctx context.Context, group *string, o showOptions, out IO, deps Deps) int {
	if err := executeShow(ctx, group, o, out, deps); err != nil {
		if ctx.Err() != nil {
			return ExitInterrupted
		}
		_, _ = io.WriteString(out.Stderr, formatError(err))
		return ExitError
	}
	return ExitOK
}

func executeShow(ctx context.Context, group *string, o showOptions, out IO, deps Deps) error {
	if o.pattern == nil {
		return errors.New("--pattern で表示したい行の正規表現を指定してください")
	}
	matcher, err := regexp.Compile(*o.pattern)
	if err != nil {
		return fmt.Errorf("--pattern の正規表現が不正です: %q (%w)", *o.pattern, err)
	}
	cfg, err := deps.loadConfig()
	if err != nil {
		return err
	}
	window, err := core.ResolveTimeWindow(core.TimeWindowSpec{Time: firstNonEmpty(deref(o.time), "15m")}, deps.Now())
	if err != nil {
		return err
	}
	contextLines, err := positiveInt("--context", o.context, 2)
	if err != nil {
		return err
	}
	limit, err := positiveInt("--limit", o.limit, 1000)
	if err != nil {
		return err
	}
	p, err := deps.ProviderFactory(ctx, provider.Selection{
		Provider: firstNonEmpty(deref(o.provider), cfg.Defaults.Provider),
		Region:   firstNonEmpty(deref(o.region), cfg.Defaults.Region),
		Profile:  firstNonEmpty(deref(o.profile), cfg.Defaults.Profile),
	})
	if err != nil {
		return err
	}
	target, err := selectTargetGroup(ctx, group, p, deps)
	if err != nil {
		return err
	}
	groups, err := core.ResolveGroupExpressions(ctx, target, cfg.Aliases, p)
	if err != nil {
		return err
	}
	for _, logGroup := range groups {
		res, err := p.Fetch(ctx, provider.LogQuery{LogGroup: logGroup, StartTime: window.Start, EndTime: window.End, Limit: limit})
		if err != nil {
			return err
		}
		if len(groups) > 1 {
			_, _ = io.WriteString(out.Stdout, "=== "+render.SanitizeTerminal(logGroup)+" ===\n")
		}
		sorted := sortByTime(res.Events)
		var matches []int
		for i, e := range sorted {
			if matcher.MatchString(e.Message) {
				matches = append(matches, i)
			}
		}
		if len(matches) == 0 {
			_, _ = io.WriteString(out.Stdout, "パターンに一致する行は見つかりませんでした\n")
			continue
		}
		// 生ログは UTC ISO で出す。マッチ行には * を付ける。
		for _, line := range core.WithContext(sorted, matches, contextLines) {
			mark := " "
			if line.Matched {
				mark = "*"
			}
			_, _ = io.WriteString(out.Stdout, render.ISOMillis(line.Event.Timestamp)+" "+mark+" "+render.SanitizeTerminal(line.Event.Message)+"\n")
		}
	}
	return nil
}
