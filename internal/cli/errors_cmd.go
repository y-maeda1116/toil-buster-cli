package cli

import (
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
	"github.com/y-maeda1116/toil-buster-cli/internal/llm"
	"github.com/y-maeda1116/toil-buster-cli/internal/provider"
	"github.com/y-maeda1116/toil-buster-cli/internal/render"
)

type errorsOptions struct {
	time, since, until, bucket, compare, level, format, top, limit, filter *string
	save, live, count, failOver, profile, region, provider                 *string
	ai, aiNoSample, showIgnored                                            bool
}

var formats = []string{"table", "json", "md"}

func newErrorsCommand(ctx context.Context, out IO, deps Deps, code *int) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "errors [group]",
		Short: "指定期間のエラーログを抽出して統計表示 (グループ省略時は対話選択)",
		Args:  maxOneGroup,
	}
	fs := cmd.Flags()
	fs.StringP("time", "t", "", "時間窓 (10m / 1h / 2d)。デフォルト 15m")
	fs.String("since", "", "開始時刻 (ISO 8601。例: 2026-10-18T14:00)。--time と併用不可")
	fs.String("until", "", "終了時刻 (ISO 8601)。省略時は現在時刻")
	fs.String("bucket", "", "タイムラインのバケット幅 (例: 5m)。指定時は時間別カウントを表示")
	fs.String("compare", "", "直前の指定幅の窓と比較 (NEW/増減を表示)")
	fs.StringP("level", "l", "", "対象レベル (カンマ区切り)。デフォルト ERROR")
	fs.StringP("format", "f", "", "出力形式: table | json | md。デフォルト table")
	fs.String("top", "", "頻度ランキング上位件数。デフォルト 20")
	fs.String("limit", "", "取得最大イベント数。デフォルト 1000")
	fs.String("filter", "", "CloudWatch フィルタパターン直接指定")
	fs.String("save", "", "インシデントレポート (Markdown) を指定パスに保存する")
	fs.String("live", "", "監視モード: 指定間隔で再取得して再描画 (例: 30s)")
	fs.String("count", "", "--live の繰り返し回数。省略時は Ctrl+C まで")
	fs.String("fail-over", "", "エラー件数がこの件数を超えたら exit 2 (CI / cron 向け)")
	fs.Bool("ai", false, "集計結果 (正規化パターン・件数・サンプル) を LLM (Anthropic API) に送信して日本語要約を表示。"+
		"ANTHROPIC_API_KEY が必要。生ログ全体は送信せず、サンプル行は機密情報らしき文字列をマスキングして送る")
	fs.Bool("ai-no-sample", false, "--ai でサンプル行 (生ログ1行) を送信しない")
	fs.Bool("show-ignored", false, "config ignore に一致するパターンも表示する")
	addAWSFlags(fs)
	addProviderFlag(fs)
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		o := errorsOptions{
			time: flagValue(fs, "time"), since: flagValue(fs, "since"), until: flagValue(fs, "until"),
			bucket: flagValue(fs, "bucket"), compare: flagValue(fs, "compare"), level: flagValue(fs, "level"),
			format: flagValue(fs, "format"), top: flagValue(fs, "top"), limit: flagValue(fs, "limit"),
			filter: flagValue(fs, "filter"), save: flagValue(fs, "save"), live: flagValue(fs, "live"),
			count: flagValue(fs, "count"), failOver: flagValue(fs, "fail-over"), profile: flagValue(fs, "profile"),
			region: flagValue(fs, "region"), provider: flagValue(fs, "provider"),
			ai: flagBool(fs, "ai"), aiNoSample: flagBool(fs, "ai-no-sample"), showIgnored: flagBool(fs, "show-ignored"),
		}
		*code = runErrors(ctx, groupArg(args), o, out, deps)
		return nil
	}
	return cmd
}

// errorsRun は errors コマンド 1 回分の確定した設定。
type errorsRun struct {
	o             errorsOptions
	deps          Deps
	provider      provider.LogProvider
	groups        []string
	timeSpec      string
	filterPattern string
	limit         int
	bucket        time.Duration
	compare       time.Duration
	ignore        core.IgnoreOptions
}

func runErrors(ctx context.Context, group *string, o errorsOptions, out IO, deps Deps) int {
	// 設定の読み込みに失敗しても --format json のエラーを構造化 JSON にできるよう、先に決めておく。
	format := firstNonEmpty(deref(o.format), "table")
	code, err := executeErrors(ctx, group, o, out, deps, &format)
	if err == nil {
		return code
	}
	if ctx.Err() != nil {
		return ExitInterrupted
	}
	message := classifyError(err)
	if format == "json" {
		_, _ = io.WriteString(out.Stderr, mustCompactJSON(map[string]string{"error": message})+"\n")
	} else {
		_, _ = io.WriteString(out.Stderr, message+"\n")
	}
	return ExitError
}

func mustCompactJSON(v any) string {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		panic(err)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func executeErrors(ctx context.Context, group *string, o errorsOptions, out IO, deps Deps, format *string) (int, error) {
	cfg, err := deps.loadConfig()
	if err != nil {
		return 0, err
	}
	*format = firstNonEmpty(deref(o.format), cfg.Defaults.Format, "table")
	if !slices.Contains(formats, *format) {
		return 0, fmt.Errorf("不正なフォーマット: %q (table | json | md)", *format)
	}
	if o.aiNoSample && !o.ai {
		return 0, errors.New("--ai-no-sample は --ai と併用してください")
	}
	if o.ai {
		if *format == "json" {
			return 0, errors.New("--ai は --format json と併用できません (json は機械処理用のため)")
		}
		if o.live != nil {
			return 0, errors.New("--ai は --live と併用できません")
		}
	}
	if o.time != nil && (o.since != nil || o.until != nil) {
		return 0, errors.New("--time と --since/--until は同時に指定できません。絶対時刻は --since/--until を使ってください")
	}
	run := errorsRun{o: o, deps: deps, timeSpec: firstNonEmpty(deref(o.time), cfg.Defaults.Time, "15m")}
	if o.bucket != nil {
		if run.bucket, err = core.ParseDuration(*o.bucket); err != nil {
			return 0, err
		}
	}
	top, err := positiveInt("--top", firstPtr(o.top, intString(cfg.Defaults.Top)), 20)
	if err != nil {
		return 0, err
	}
	if run.limit, err = positiveInt("--limit", firstPtr(o.limit, intString(cfg.Defaults.Limit)), 1000); err != nil {
		return 0, err
	}
	if o.filter != nil {
		run.filterPattern = *o.filter
	} else if run.filterPattern, err = BuildFilterPattern(strings.Split(firstNonEmpty(deref(o.level), "ERROR"), ",")); err != nil {
		return 0, err
	}
	if o.compare != nil {
		if run.compare, err = core.ParseDuration(*o.compare); err != nil {
			return 0, err
		}
	}
	// 閾値は取得イベント総数 (ignore 適用前) と比べる。総数は --limit で頭打ちになるため、
	// 閾値が --limit 以上だと超過を検知できない。
	var threshold *int
	if o.failOver != nil {
		t, err := positiveInt("--fail-over", o.failOver, 1)
		if err != nil {
			return 0, err
		}
		if t >= run.limit {
			return 0, fmt.Errorf("--fail-over (%d) は --limit (%d) より小さくしてください。取得が --limit で打ち切られるため超過を判定できません", t, run.limit)
		}
		threshold = &t
	}
	var interval time.Duration
	var liveCount *int
	if o.live != nil {
		if interval, err = core.ParseDuration(*o.live); err != nil {
			return 0, err
		}
		if o.count != nil {
			c, err := positiveInt("--count", o.count, 1)
			if err != nil {
				return 0, err
			}
			liveCount = &c
		}
	}
	// バックエンドは CLI オプション > config defaults > cloudwatch の順で決める。
	run.provider, err = deps.ProviderFactory(ctx, provider.Selection{
		Provider: firstNonEmpty(deref(o.provider), cfg.Defaults.Provider),
		Region:   firstNonEmpty(deref(o.region), cfg.Defaults.Region),
		Profile:  firstNonEmpty(deref(o.profile), cfg.Defaults.Profile),
	})
	if err != nil {
		return 0, err
	}
	target, err := selectTargetGroup(ctx, group, run.provider, deps)
	if err != nil {
		return 0, err
	}
	if run.groups, err = core.ResolveGroupExpressions(ctx, target, cfg.Aliases, run.provider); err != nil {
		return 0, err
	}
	specs, err := core.ParseIgnoreSpecs(cfg.Ignore)
	if err != nil {
		return 0, err
	}
	run.ignore = core.IgnoreOptions{Specs: specs, ShowIgnored: o.showIgnored}

	findBreach := func(results []core.SummaryResult) *core.SummaryResult {
		if threshold == nil {
			return nil
		}
		for i := range results {
			if results[i].TotalEvents > *threshold {
				return &results[i]
			}
		}
		return nil
	}
	var reportResults []core.SummaryResult
	var breached *core.SummaryResult
	if o.live == nil {
		if reportResults, err = run.collect(ctx); err != nil {
			return 0, err
		}
		_, _ = io.WriteString(out.Stdout, renderResults(reportResults, *format, top, deps.Style))
		if o.ai {
			if err := summarize(ctx, reportResults, top, o.aiNoSample, out, deps); err != nil {
				return 0, err
			}
		}
		breached = findBreach(reportResults)
	} else {
		// 監視モード: --live 間隔で再取得して画面をクリアし再描画する。
		// 終了は Ctrl+C または --count 指定の回数。閾値を超えたら次の待機をせずに終わる。
		err := LiveLoop(ctx, interval, liveCount, func() (bool, error) {
			results, err := run.collect(ctx)
			if err != nil {
				return false, err
			}
			reportResults = results // --save には最後の tick の集計を書く
			header := "監視中: " + *o.live + "間隔で更新 (Ctrl+C で終了)  最終更新: " + render.ISOMillis(deps.Now()) + "\n\n"
			_, _ = io.WriteString(out.Stdout, header+renderResults(results, *format, top, deps.Style))
			breached = findBreach(results)
			return breached != nil, nil
		}, deps.Sleep, deps.ClearScreen)
		if err != nil {
			return 0, err
		}
	}
	if o.save != nil {
		// レポートは --format と独立に Markdown で書き、top 制限もかけない (報告書は全件)。
		report := render.Report(reportResults, render.ReportMeta{GeneratedAt: deps.Now(), FilterPattern: run.filterPattern, Limit: run.limit})
		if err := deps.WriteFile(*o.save, report); err != nil {
			return 0, fmt.Errorf("レポートの保存に失敗しました: %s (%w)", *o.save, err)
		}
		_, _ = io.WriteString(out.Stderr, "レポートを保存しました: "+*o.save+"\n")
	}
	if breached != nil {
		_, _ = fmt.Fprintf(out.Stderr, "エラー件数が閾値 (%d) を超えました: %s = %d 件\n", *threshold, breached.LogGroup, breached.TotalEvents)
		return ExitThreshold, nil
	}
	return ExitOK, nil
}

func firstPtr(values ...*string) *string {
	for _, v := range values {
		if v != nil {
			return v
		}
	}
	return nil
}

// collect は各グループを取得して集計する。--live の各 tick で窓を now から計算し直す
// (--time なら常に「直近 --time」、--since/--until は固定窓のまま)。
func (r errorsRun) collect(ctx context.Context) ([]core.SummaryResult, error) {
	window, err := core.ResolveTimeWindow(core.TimeWindowSpec{Time: r.timeSpec, Since: r.o.since, Until: r.o.until}, r.deps.Now())
	if err != nil {
		return nil, err
	}
	results := make([]core.SummaryResult, 0, len(r.groups))
	for _, logGroup := range r.groups {
		fetched, err := r.provider.Fetch(ctx, provider.LogQuery{
			LogGroup: logGroup, StartTime: window.Start, EndTime: window.End, FilterPattern: r.filterPattern, Limit: r.limit,
		})
		if err != nil {
			return nil, err
		}
		summary, err := core.AggregateEvents(logGroup, window, fetched.Events, fetched.Truncated, r.bucket, r.ignore)
		if err != nil {
			return nil, err
		}
		if r.compare > 0 {
			// 比較窓は現在窓の直前に隣接する、同じ filterPattern / limit のクエリ。
			prevWindow := core.TimeWindow{Start: window.Start.Add(-r.compare), End: window.Start}
			prev, err := r.provider.Fetch(ctx, provider.LogQuery{
				LogGroup: logGroup, StartTime: prevWindow.Start, EndTime: prevWindow.End, FilterPattern: r.filterPattern, Limit: r.limit,
			})
			if err != nil {
				return nil, err
			}
			prevSummary, err := core.AggregateEvents(logGroup, prevWindow, prev.Events, prev.Truncated, 0, r.ignore)
			if err != nil {
				return nil, err
			}
			summary.Comparison = &core.ComparisonResult{
				TimeWindow:  prevWindow,
				TotalEvents: prevSummary.TotalEvents,
				Groups:      core.CompareGroups(core.GroupCounts(summary.Groups), core.GroupCounts(prevSummary.Groups)),
			}
		}
		results = append(results, summary)
	}
	return results, nil
}

// renderResults は単一グループなら 1 つ、複数グループなら table/md はセクション連結、json は配列で出す。
func renderResults(results []core.SummaryResult, format string, top int, style render.Style) string {
	render1 := func(r core.SummaryResult) string {
		switch format {
		case "json":
			return render.JSON(r, top)
		case "md":
			return render.Markdown(r, top)
		default:
			return render.Table(style, r, top)
		}
	}
	if len(results) == 1 {
		return render1(results[0])
	}
	if format == "json" {
		values := make([]render.JSONSummary, len(results))
		for i, r := range results {
			values[i] = render.ToJSONValue(r, top)
		}
		return render.MarshalIndent(values)
	}
	parts := make([]string, len(results))
	for i, r := range results {
		parts[i] = render1(r)
	}
	return strings.Join(parts, "\n")
}

// summarize は集計スナップショット (正規化済みパターン・件数・サンプル) を LLM へ渡して要約を追記する。
// 送信前に機密らしき文字列をマスキングし、--ai-no-sample ならサンプル行自体を除く。
func summarize(ctx context.Context, results []core.SummaryResult, top int, noSample bool, out IO, deps Deps) error {
	summarizer, err := deps.AIFactory()
	if err != nil {
		return err
	}
	snapshot := make([]any, len(results))
	for i, r := range results {
		raw, err := json.Marshal(render.ToJSONValue(r, top))
		if err != nil {
			return err
		}
		var v any
		dec := json.NewDecoder(strings.NewReader(string(raw)))
		dec.UseNumber()
		if err := dec.Decode(&v); err != nil {
			return err
		}
		snapshot[i] = llm.MaskSnapshot(v, llm.MaskOptions{DropSample: noSample})
	}
	text, err := summarizer.Summarize(ctx, snapshot)
	if err != nil {
		return err
	}
	_, _ = io.WriteString(out.Stdout, "## AI 要約\n\n"+text+"\n")
	return nil
}
