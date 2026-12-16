package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/y-maeda1116/toil-buster-cli/internal/core"
	"github.com/y-maeda1116/toil-buster-cli/internal/provider"
	"github.com/y-maeda1116/toil-buster-cli/internal/render"
)

// insightsMaxLimit は StartQuery の limit の上限 (API の仕様)。
const insightsMaxLimit = 10000

var terminalFailures = []string{"Failed", "Cancelled", "Timeout"}

type insightsOptions struct {
	time, level, query, format, limit, interval, timeout, profile, region *string
}

func newInsightsCommand(ctx context.Context, out IO, deps Deps, code *int) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "insights [group]",
		Short: "CloudWatch Logs Insights クエリで集計して表示 (グループ省略時は対話選択)",
		Args:  maxOneGroup,
	}
	fs := cmd.Flags()
	fs.StringP("time", "t", "", "集計する時間窓 (10m / 1h / 2d)。デフォルト 15m")
	fs.StringP("level", "l", "", "既定クエリの対象レベル (カンマ区切り)。デフォルト ERROR")
	fs.String("query", "", "Insights クエリを直接指定 (既定クエリを上書き)")
	fs.StringP("format", "f", "", "出力形式: table | json。デフォルト table")
	fs.String("limit", "", "クエリの最大結果行数 (10000 まで)。デフォルト 1000")
	fs.String("interval", "", "ポーリング間隔。デフォルト 1s")
	fs.String("timeout", "", "クエリ完了を待つ上限時間。デフォルト 60s")
	addAWSFlags(fs)
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		*code = runInsights(ctx, groupArg(args), insightsOptions{
			time: flagValue(fs, "time"), level: flagValue(fs, "level"), query: flagValue(fs, "query"),
			format: flagValue(fs, "format"), limit: flagValue(fs, "limit"), interval: flagValue(fs, "interval"),
			timeout: flagValue(fs, "timeout"), profile: flagValue(fs, "profile"), region: flagValue(fs, "region"),
		}, out, deps)
		return nil
	}
	return cmd
}

// buildDefaultQuery は Insights の既定クエリを作る。filter は /.../ 部分一致で、
// レベル語は大文字表記が支配的のため大文字で探す。
func buildDefaultQuery(levels []string) (string, error) {
	var clauses []string
	for _, l := range levels {
		l = strings.TrimSpace(l)
		if l != "" {
			clauses = append(clauses, "@message like /"+strings.ToUpper(l)+"/")
		}
	}
	if len(clauses) == 0 {
		return "", errors.New("レベルが指定されていません (--level WARN,ERROR の形式で指定してください)")
	}
	return "filter " + strings.Join(clauses, " or ") + " | stats count() as count by bin(1m) as bucket | sort bucket asc", nil
}

// orderedRow は field の出現順を保って JSON にする。
type orderedRow provider.InsightsRow

func (r orderedRow) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, f := range r.Fields {
		if i > 0 {
			buf.WriteByte(',')
		}
		for _, s := range []string{f, r.Values[f]} {
			b, err := json.Marshal(s)
			if err != nil {
				return nil, err
			}
			buf.Write(b)
			if s == f {
				buf.WriteByte(':')
			}
		}
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

func renderInsightsTable(style render.Style, rows []provider.InsightsRow) string {
	if len(rows) == 0 {
		return "クエリ結果は 0 件でした\n"
	}
	var columns []string
	for _, r := range rows {
		for _, f := range r.Fields {
			if !slices.Contains(columns, f) {
				columns = append(columns, f)
			}
		}
	}
	cells := make([][]string, len(rows))
	for i, r := range rows {
		cells[i] = make([]string, len(columns))
		for j, c := range columns {
			cells[i][j] = render.SanitizeTerminal(r.Values[c])
		}
	}
	head := make([]string, len(columns))
	for i, c := range columns {
		head[i] = render.SanitizeTerminal(c)
	}
	return render.BoxTable(style, head, cells) + "\n"
}

func runInsights(ctx context.Context, group *string, o insightsOptions, out IO, deps Deps) int {
	if err := executeInsights(ctx, group, o, out, deps); err != nil {
		if ctx.Err() != nil {
			return ExitInterrupted
		}
		_, _ = io.WriteString(out.Stderr, formatError(err))
		return ExitError
	}
	return ExitOK
}

func executeInsights(ctx context.Context, group *string, o insightsOptions, out IO, deps Deps) error {
	cfg, err := deps.loadConfig()
	if err != nil {
		return err
	}
	format := firstNonEmpty(deref(o.format), "table")
	if format != "table" && format != "json" {
		return fmt.Errorf("不正なフォーマット: %q (table | json)", format)
	}
	window, err := core.ResolveTimeWindow(core.TimeWindowSpec{Time: firstNonEmpty(deref(o.time), cfg.Defaults.Time, "15m")}, deps.Now())
	if err != nil {
		return err
	}
	limit, err := positiveInt("--limit", o.limit, 1000)
	if err != nil {
		return err
	}
	if limit > insightsMaxLimit {
		return fmt.Errorf("--limit は %d 以下を指定してください: \"%d\"", insightsMaxLimit, limit)
	}
	interval, err := core.ParseDuration(firstNonEmpty(deref(o.interval), "1s"))
	if err != nil {
		return err
	}
	timeoutSpec := firstNonEmpty(deref(o.timeout), "60s")
	timeout, err := core.ParseDuration(timeoutSpec)
	if err != nil {
		return err
	}
	queryString := deref(o.query)
	if o.query == nil {
		if queryString, err = buildDefaultQuery(strings.Split(firstNonEmpty(deref(o.level), "ERROR"), ",")); err != nil {
			return err
		}
	}
	region := firstNonEmpty(deref(o.region), cfg.Defaults.Region)
	profile := firstNonEmpty(deref(o.profile), cfg.Defaults.Profile)
	// エイリアス / ワイルドカード解決は CloudWatch の LogProvider を使う。
	p, err := deps.ProviderFactory(ctx, provider.Selection{Region: region, Profile: profile})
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
	client, err := deps.InsightsFactory(ctx, region, profile)
	if err != nil {
		return err
	}
	queryID, err := client.StartQuery(ctx, provider.InsightsQuerySpec{
		LogGroups: groups, Start: window.Start, End: window.End, QueryString: queryString, Limit: limit,
	})
	if err != nil {
		return err
	}
	// 締切は実時刻ではなくポーリング回数で判定する (時刻を固定したテストでも決まった結果になる)。
	maxPolls := max(1, int((timeout+interval-time.Nanosecond)/interval))
	for poll := 0; ; poll++ {
		state, err := client.Status(ctx, queryID)
		if err != nil {
			return err
		}
		if state == "Complete" {
			break
		}
		if slices.Contains(terminalFailures, state) {
			return fmt.Errorf("Insights クエリが失敗しました (status: %s)", state)
		}
		if poll+1 >= maxPolls {
			return fmt.Errorf("Insights クエリがタイムアウトしました (%s 以内に完了しませんでした)", timeoutSpec)
		}
		if err := deps.Sleep(ctx, interval); err != nil {
			return err
		}
	}
	rows, err := client.Results(ctx, queryID)
	if err != nil {
		return err
	}
	if format == "json" {
		ordered := make([]orderedRow, len(rows))
		for i, r := range rows {
			ordered[i] = orderedRow(r)
		}
		_, _ = io.WriteString(out.Stdout, render.MarshalIndent(ordered))
		return nil
	}
	_, _ = io.WriteString(out.Stdout, renderInsightsTable(deps.Style, rows))
	return nil
}
