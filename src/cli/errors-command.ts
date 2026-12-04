import { writeFileSync } from "node:fs";
import { Command, CommanderError } from "commander";
import { aggregateEvents } from "../core/aggregate.js";
import type { SummaryResult } from "../core/aggregate.js";
import { parseDuration } from "../core/duration.js";
import { compareGroups } from "../core/compare.js";
import { resolveGroupExpressions } from "../core/resolve-groups.js";
import { parseIgnoreSpecs } from "../core/ignore.js";
import { loadConfig } from "../config/load.js";
import { providerFor } from "../providers/factory.js";
import { AnthropicSummarizer } from "../llm/summarizer.js";
import type { AiSummarizer } from "../llm/summarizer.js";
import type { InsightsClient } from "../providers/insights.js";
import type { LogProvider } from "../providers/types.js";
import { renderJson, toJsonValue } from "../render/json.js";
import { renderMarkdown } from "../render/markdown.js";
import { renderReport } from "../render/report.js";
import { renderTable } from "../render/table.js";
import { maskSnapshot } from "../llm/mask.js";
import { VERSION } from "../version.js";
import { buildFilterPattern } from "./filter-pattern.js";
import { resolveTimeWindow } from "../core/time-window.js";
import { liveLoop, LiveInterrupted } from "./watch.js";
import { selectTargetGroup } from "./select-target.js";

export interface CliIo {
  stdout(text: string): void;
  stderr(text: string): void;
}

export interface RunDeps {
  providerFactory(opts: { provider?: string; region?: string; profile?: string }): LogProvider;
  env: NodeJS.ProcessEnv;
  now(): Date;
  /** --save 用のファイル書き込み (テストで注入する)。 */
  writeFile(path: string, content: string): void;
  /** --live の監視間隔の待機 (テストで注入する)。 */
  sleep(ms: number): Promise<void>;
  /** --live の画面クリア (テストで注入する)。 */
  clearScreen(): void;
  /** insights コマンド用の Insights クライアント生成 (テストで注入する)。tail/show では未使用。 */
  insightsFactory?(opts: { region?: string; profile?: string }): InsightsClient;
  /** --ai 用の LLM 要約クライアント生成 (テストで注入する)。 */
  aiFactory?(): AiSummarizer;
  /** グループ名省略時の対話選択 UI (テストで注入する)。 */
  selectGroup?(choices: readonly string[]): Promise<string>;
  /** stdin が TTY かどうか (テストで注入する)。 */
  isTTY?(): boolean;
}

interface ErrorsOptions {
  time?: string;
  since?: string;
  until?: string;
  bucket?: string;
  compare?: string;
  level?: string;
  format?: string;
  top?: string;
  limit?: string;
  filter?: string;
  save?: string;
  live?: string;
  count?: string;
  failOver?: string;
  ai?: boolean;
  aiNoSample?: boolean;
  showIgnored?: boolean;
  profile?: string;
  region?: string;
  provider?: string;
}

const DEFAULTS = { time: "15m", level: "ERROR", format: "table", top: 20, limit: 1000 } as const;
const FORMATS = ["table", "json", "md"] as const;

function positiveInt(flag: string, raw: string | number | undefined, fallback: number): number {
  if (raw === undefined) return fallback;
  const n = Number(raw);
  if (!Number.isInteger(n) || n <= 0) {
    throw new Error(`${flag} には正の整数を指定してください: "${raw}"`);
  }
  return n;
}

function classifyError(err: unknown): string {
  const name = (err as { name?: string }).name;
  const message = err instanceof Error ? err.message : String(err);
  switch (name) {
    case "ResourceNotFoundException":
      return `ロググループが見つかりません。グループ名と ~/.config/toil-buster/config.json のエイリアスを確認してください (${message})`;
    case "CredentialsProviderError":
    case "AccessDeniedException":
      return `AWS 認証エラー。aws configure または --profile を確認してください (${message})`;
    default:
      return `エラー: ${message}`;
  }
}

function formatError(err: unknown, format: string): string {
  const message = classifyError(err);
  if (format === "json") return `${JSON.stringify({ error: message })}\n`;
  return `${message}\n`;
}

// 単一グループは従来どおり 1 オブジェクト、複数グループは table/md はセクション連結、
// json は配列で出す。
function renderResults(results: SummaryResult[], format: string, top: number): string {
  const renderer = format === "json" ? renderJson : format === "md" ? renderMarkdown : renderTable;
  if (results.length === 1) return renderer(results[0]!, top);
  if (format === "json")
    return `${JSON.stringify(
      results.map((r) => toJsonValue(r, top)),
      null,
      2
    )}\n`;
  return results.map((r) => renderer(r, top)).join("\n");
}

async function execute(
  group: string | undefined,
  o: ErrorsOptions,
  io: CliIo,
  deps: RunDeps
): Promise<number> {
  // loadConfig が throw しても --format json のエラーを構造化 JSON にできるよう、
  // format は try の前における値で初期化する (妥当性検証は try 内)。
  let format: string = o.format ?? DEFAULTS.format;
  try {
    const config = loadConfig(deps.env);
    format = o.format ?? config.defaults.format ?? DEFAULTS.format;
    if (!(FORMATS as readonly string[]).includes(format)) {
      throw new Error(`不正なフォーマット: "${format}" (table | json | md)`);
    }
    const timeSpec = o.time ?? config.defaults.time ?? DEFAULTS.time;
    if (o.aiNoSample === true && o.ai !== true) {
      throw new Error("--ai-no-sample は --ai と併用してください");
    }
    if (o.ai !== undefined && o.ai) {
      if (format === "json") {
        throw new Error("--ai は --format json と併用できません (json は機械処理用のため)");
      }
      if (o.live !== undefined) {
        throw new Error("--ai は --live と併用できません");
      }
    }
    if (o.time !== undefined && (o.since !== undefined || o.until !== undefined)) {
      throw new Error(
        "--time と --since/--until は同時に指定できません。絶対時刻は --since/--until を使ってください"
      );
    }
    const bucketMs = o.bucket === undefined ? undefined : parseDuration(o.bucket);
    const levelSpec = o.level ?? DEFAULTS.level;
    const top = positiveInt("--top", o.top ?? config.defaults.top, DEFAULTS.top);
    const limit = positiveInt("--limit", o.limit ?? config.defaults.limit, DEFAULTS.limit);
    const region = o.region ?? config.defaults.region;
    const profile = o.profile ?? config.defaults.profile;
    // バックエンドは CLI オプション > config defaults > cloudwatch の順で決める。
    const providerName = o.provider ?? config.defaults.provider;

    const filterPattern = o.filter ?? buildFilterPattern(levelSpec.split(","));
    const compareMs = o.compare === undefined ? undefined : parseDuration(o.compare);
    const provider = deps.providerFactory({ provider: providerName, region, profile });
    // グループ名省略時は一覧からの対話選択 (非 TTY ではエラー)。
    const target = await selectTargetGroup(group, provider, deps);
    const groups = await resolveGroupExpressions(target, config.aliases, provider);
    // --show-ignored は既知パターンも確認するモード。比較は表示 groups 基準で行う。
    const ignore = { specs: parseIgnoreSpecs(config.ignore), showIgnored: o.showIgnored };

    // --live の各 tick で窓を now から再計算するため、collect の中で解決する
    // (--time なら常に「直近 --time」、--since/--until は固定窓のまま)。
    const collectResults = async (): Promise<SummaryResult[]> => {
      const window = resolveTimeWindow(
        { time: timeSpec, since: o.since, until: o.until },
        deps.now()
      );
      const results: SummaryResult[] = [];
      for (const logGroup of groups) {
        const { events, truncated } = await provider.fetch({
          logGroup,
          startTime: window.start,
          endTime: window.end,
          filterPattern,
          limit,
        });

        const summary = aggregateEvents(
          logGroup,
          window.start,
          window.end,
          events,
          truncated,
          bucketMs,
          ignore
        );

        if (compareMs === undefined) {
          results.push(summary);
          continue;
        }
        // 比較窓は現在窓の直前に隣接する同 filterPattern / limit のクエリ。
        const compareEnd = window.start;
        const compareStart = new Date(compareEnd.getTime() - compareMs);
        const prev = await provider.fetch({
          logGroup,
          startTime: compareStart,
          endTime: compareEnd,
          filterPattern,
          limit,
        });
        const prevSummary = aggregateEvents(
          logGroup,
          compareStart,
          compareEnd,
          prev.events,
          prev.truncated,
          undefined,
          ignore
        );
        results.push({
          ...summary,
          comparison: {
            timeWindow: { start: compareStart, end: compareEnd },
            totalEvents: prevSummary.totalEvents,
            groups: compareGroups(summary.groups, prevSummary.groups),
          },
        });
      }
      return results;
    };

    let reportResults: SummaryResult[] = [];
    let breached: SummaryResult | undefined;
    // totalEvents (ignore 適用前の取得イベント数) が閾値を超えたら exit 2。
    // 終了コードは 0=正常 / 1=コマンドエラー / 2=閾値超過 で CI から区別できる。
    const threshold =
      o.failOver === undefined ? undefined : positiveInt("--fail-over", o.failOver, 1);
    // totalEvents は --limit で頭打ちになるため、閾値が --limit 以上だと超過を検知できない。
    if (threshold !== undefined && threshold >= limit) {
      throw new Error(
        `--fail-over (${threshold}) は --limit (${limit}) より小さくしてください。取得が --limit で打ち切られるため超過を判定できません`
      );
    }
    const findBreach = (results: SummaryResult[]): SummaryResult | undefined =>
      threshold === undefined ? undefined : results.find((r) => r.totalEvents > threshold);
    if (o.live === undefined) {
      reportResults = await collectResults();
      io.stdout(renderResults(reportResults, format, top));
      if (o.ai !== undefined && o.ai) {
        // 集計スナップショット (正規化済みパターン・件数・サンプル) を LLM へ渡して要約。
        // 送信内容は --help に明記しており、生ログそのものは送らない。
        if (deps.aiFactory === undefined) {
          throw new Error("--ai 用の AiSummarizer が構成されていません");
        }
        const summarizer = deps.aiFactory();
        // 送信前に機密らしき文字列をマスキングし、--ai-no-sample ならサンプル行自体を除く。
        const snapshot = reportResults.map((r) =>
          maskSnapshot(toJsonValue(r, top), { dropSample: o.aiNoSample === true })
        );
        io.stdout(`## AI 要約\n\n${await summarizer.summarize(snapshot)}\n`);
      }
      breached = findBreach(reportResults);
    } else {
      // 監視モード: --live 間隔で再取得して画面をクリアし再描画する。
      // 終了は Ctrl+C (プロセス既定) または --count 指定の回数。
      const intervalMs = parseDuration(o.live);
      const liveCount = o.count === undefined ? undefined : positiveInt("--count", o.count, 1);
      await liveLoop(
        { intervalMs, count: liveCount },
        async () => {
          const results = await collectResults();
          reportResults = results; // --save には最後の tick の集計を書く
          const header = `監視中: ${o.live}間隔で更新 (Ctrl+C で終了)  最終更新: ${deps.now().toISOString()}\n\n`;
          io.stdout(header + renderResults(results, format, top));
          const hit = findBreach(results);
          if (hit !== undefined) {
            breached = hit;
            throw new LiveInterrupted(); // 超過したら次の sleep を待たず中断
          }
        },
        { sleep: deps.sleep, clearScreen: deps.clearScreen }
      );
    }
    if (o.save !== undefined) {
      try {
        // レポートは --format と独立に Markdown で書き、top 制限もかけない (報告書は全件)。
        deps.writeFile(
          o.save,
          renderReport(reportResults, {
            generatedAt: deps.now(),
            filterPattern,
            limit,
          })
        );
      } catch (cause) {
        const message = cause instanceof Error ? cause.message : String(cause);
        throw new Error(`レポートの保存に失敗しました: ${o.save} (${message})`, { cause });
      }
      io.stderr(`レポートを保存しました: ${o.save}\n`);
    }
    if (breached !== undefined) {
      io.stderr(
        `エラー件数が閾値 (${threshold}) を超えました: ${breached.logGroup} = ${breached.totalEvents} 件\n`
      );
      return 2;
    }
    return 0;
  } catch (err) {
    io.stderr(formatError(err, format));
    return 1;
  }
}

// CloudWatchProvider の Sender 型は callable (client.send) なので、
// client オブジェクトではなく send を bind した関数を渡す (Task 7 の ruling)。
// 既定ファクトリは src/providers/factory.ts に切り出した。

export async function runErrorsCommand(
  argv: string[],
  io: CliIo,
  deps?: Partial<RunDeps>
): Promise<number> {
  const program = new Command();
  program
    .name("tb")
    .description("Toil Buster - CloudWatch Logs エラー抽出・統計CLI")
    .version(VERSION);
  program.exitOverride();
  program.configureOutput({
    writeOut: (s) => io.stdout(s),
    writeErr: (s) => io.stderr(s),
  });
  // commander v15 のサブコマンド一覧は "[options]" を自動付与する (legacy 仕様)。
  // usage() ベースの表示に上書きして "errors <group>" という語を出す。
  program.configureHelp({
    subcommandTerm: (cmd) => `${cmd.name()} ${cmd.usage()}`,
  });
  let parsed: { group: string | undefined; options: ErrorsOptions } | undefined;
  program
    .command("errors [group]")
    .usage("[group]")
    .description("指定期間のエラーログを抽出して統計表示 (グループ省略時は対話選択)")
    .option("-t, --time <dur>", "時間窓 (10m / 1h / 2d)。デフォルト 15m")
    .option("--since <datetime>", "開始時刻 (ISO 8601。例: 2026-10-18T14:00)。--time と併用不可")
    .option("--until <datetime>", "終了時刻 (ISO 8601)。省略時は現在時刻")
    .option("--bucket <dur>", "タイムラインのバケット幅 (例: 5m)。指定時は時間別カウントを表示")
    .option("--compare <dur>", "直前の指定幅の窓と比較 (NEW/増減を表示)")
    .option("-l, --level <levels>", "対象レベル (カンマ区切り)。デフォルト ERROR")
    .option("-f, --format <fmt>", "出力形式: table | json | md。デフォルト table")
    .option("--top <n>", "頻度ランキング上位件数。デフォルト 20")
    .option("--limit <n>", "取得最大イベント数。デフォルト 1000")
    .option("--filter <pattern>", "CloudWatch フィルタパターン直接指定")
    .option("--save <path>", "インシデントレポート (Markdown) を指定パスに保存する")
    .option("--live <dur>", "監視モード: 指定間隔で再取得して再描画 (例: 30s)")
    .option("--count <n>", "--live の繰り返し回数。省略時は Ctrl+C まで")
    .option("--fail-over <n>", "エラー件数がこの件数を超えたら exit 2 (CI / cron 向け)")
    .option(
      "--ai",
      "集計結果 (正規化パターン・件数・サンプル) を LLM (Anthropic API) に送信して日本語要約を表示。" +
        "ANTHROPIC_API_KEY が必要。生ログ全体は送信せず、サンプル行は機密情報らしき文字列をマスキングして送る"
    )
    .option("--ai-no-sample", "--ai でサンプル行 (生ログ1行) を送信しない")
    .option("--show-ignored", "config ignore に一致するパターンも表示する")
    .option("--profile <name>", "AWS profile")
    .option("--region <region>", "AWS region")
    .option(
      "--provider <name>",
      "ログバックエンド (cloudwatch | datadog)。datadog は DD_API_KEY / DD_APP_KEY / DD_SITE を使う"
    )
    .action((group, options) => {
      parsed = { group, options: options as ErrorsOptions };
    });
  try {
    await program.parseAsync(argv, { from: "user" });
  } catch (err) {
    if (err instanceof CommanderError) return err.exitCode;
    throw err; // 予期しない例外は index.ts の .catch が拾って exit 1
  }
  if (parsed === undefined) return 0; // --help / --version
  const env = deps?.env ?? process.env;
  const fullDeps: RunDeps = {
    providerFactory: deps?.providerFactory ?? ((opts) => providerFor(opts, env)),
    env,
    now: deps?.now ?? (() => new Date()),
    writeFile: deps?.writeFile ?? ((path, content) => writeFileSync(path, content, "utf8")),
    sleep: deps?.sleep ?? ((ms) => new Promise<void>((resolve) => setTimeout(resolve, ms))),
    clearScreen: deps?.clearScreen ?? (() => process.stdout.write("\x1b[2J\x1b[H")),
    aiFactory:
      deps?.aiFactory ??
      (() =>
        new AnthropicSummarizer(globalThis.fetch, {
          apiKey: env.ANTHROPIC_API_KEY ?? "",
          model: env.TB_AI_MODEL ?? "claude-sonnet-5-5",
        })),
  };
  return execute(parsed.group, parsed.options, io, fullDeps);
}
