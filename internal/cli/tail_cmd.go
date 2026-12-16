package cli

import (
	"context"
	"fmt"
	"io"
	"sort"
	"time"

	"github.com/spf13/cobra"

	"github.com/y-maeda1116/toil-buster-cli/internal/core"
	"github.com/y-maeda1116/toil-buster-cli/internal/provider"
	"github.com/y-maeda1116/toil-buster-cli/internal/render"
)

// tailFetchCap は 1 回の取得の最大件数 (--lines の上限も兼ねる)。maxProbes は開始時刻の二分探索の最大回数。
const (
	tailFetchCap = 10000
	maxProbes    = 20
)

func newTailCommand(ctx context.Context, out IO, deps Deps, code *int) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "tail [group]",
		Short: "直近の生ログを時系列順に表示 (グループ省略時は対話選択)",
		Args:  maxOneGroup,
	}
	fs := cmd.Flags()
	fs.String("last", "", "遡る時間窓 (10m / 1h)。デフォルト 5m")
	fs.String("lines", "", "表示する最大行数。デフォルト 50")
	addProviderFlag(fs)
	addAWSFlags(fs)
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		*code = runTail(ctx, groupArg(args), tailOptions{
			last: flagValue(fs, "last"), lines: flagValue(fs, "lines"), provider: flagValue(fs, "provider"),
			profile: flagValue(fs, "profile"), region: flagValue(fs, "region"),
		}, out, deps)
		return nil
	}
	return cmd
}

type tailOptions struct {
	last, lines, provider, profile, region *string
}

// sortByTime は返却順に依存せず時系列昇順に並べる (同時刻は元の順を保つ)。
func sortByTime(events []core.LogEvent) []core.LogEvent {
	sorted := append([]core.LogEvent(nil), events...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Timestamp.Before(sorted[j].Timestamp) })
	return sorted
}

// fetchTail は窓の末尾 lines 件を取得する。FilterLogEvents は古い順に返して limit で打ち切るため、
// 窓全体を取ると窓の先頭 (最古) の行になる。打ち切られずに lines 件以上が収まる開始時刻を
// 窓の末尾側へ二分探索し、その範囲を取得する (少量の窓なら 1 回の取得で済む)。
func fetchTail(ctx context.Context, p provider.LogProvider, logGroup string, window core.TimeWindow, lines int) ([]core.LogEvent, error) {
	lo := window.Start.UnixMilli() // ここから取ると打ち切られる (多すぎる) 側
	hi := window.End.UnixMilli()   // ここから取ると lines 件に満たない (少なすぎる) 側
	start := lo
	var best []core.LogEvent
	for range maxProbes {
		res, err := p.Fetch(ctx, provider.LogQuery{
			LogGroup: logGroup, StartTime: time.UnixMilli(start).UTC(), EndTime: window.End, Limit: tailFetchCap,
		})
		if err != nil {
			return nil, err
		}
		if res.Truncated {
			lo = start
		} else {
			best = res.Events
			if len(res.Events) >= lines || start == window.Start.UnixMilli() {
				break
			}
			hi = start
		}
		next := lo + (hi-lo)/2
		if next == start {
			break
		}
		start = next
	}
	return best, nil
}

func runTail(ctx context.Context, group *string, o tailOptions, out IO, deps Deps) int {
	if err := executeTail(ctx, group, o, out, deps); err != nil {
		if ctx.Err() != nil {
			return ExitInterrupted
		}
		_, _ = io.WriteString(out.Stderr, formatError(err))
		return ExitError
	}
	return ExitOK
}

func executeTail(ctx context.Context, group *string, o tailOptions, out IO, deps Deps) error {
	cfg, err := deps.loadConfig()
	if err != nil {
		return err
	}
	window, err := core.ResolveTimeWindow(core.TimeWindowSpec{Time: firstNonEmpty(deref(o.last), "5m")}, deps.Now())
	if err != nil {
		return err
	}
	lines, err := positiveInt("--lines", o.lines, 50)
	if err != nil {
		return err
	}
	if lines > tailFetchCap {
		return fmt.Errorf("--lines は %d 以下を指定してください: \"%d\"", tailFetchCap, lines)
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
		events, err := fetchTail(ctx, p, logGroup, window, lines)
		if err != nil {
			return err
		}
		if len(groups) > 1 {
			_, _ = io.WriteString(out.Stdout, "=== "+render.SanitizeTerminal(logGroup)+" ===\n")
		}
		if len(events) == 0 {
			_, _ = io.WriteString(out.Stdout, "該当時間帯にログは見つかりませんでした\n")
			continue
		}
		sorted := sortByTime(events)
		// 生ログは調査の起点になるため UTC ISO で出す (タイムゾーンの読み違いを防ぐ)。
		for _, e := range sorted[max(0, len(sorted)-lines):] {
			_, _ = io.WriteString(out.Stdout, render.ISOMillis(e.Timestamp)+" "+render.SanitizeTerminal(e.Message)+"\n")
		}
	}
	return nil
}
