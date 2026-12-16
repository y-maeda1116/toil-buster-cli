# toil-buster-cli

Toil Buster CLI (`tb`) — SRE 向け CloudWatch Logs エラー抽出・統計ツール。
コマンド一発で指定期間のエラーログを取得し、パターン正規化して出現頻度ランキングを出力します。

## インストール

実行ファイル 1 つで動きます（Node.js などのランタイムは不要です）。
[Releases](https://github.com/y-maeda1116/toil-buster-cli/releases) から OS に合ったアーカイブを取得し、中の `tb`（Windows は `tb.exe`）を PATH の通ったディレクトリに置いてください。

| OS | ファイル |
| --- | --- |
| Linux (x86_64) | `tb_<version>_linux_amd64.tar.gz` |
| Linux (ARM64) | `tb_<version>_linux_arm64.tar.gz` |
| macOS (Apple Silicon) | `tb_<version>_darwin_arm64.tar.gz` |
| macOS (Intel) | `tb_<version>_darwin_amd64.tar.gz` |
| Windows (x86_64) | `tb_<version>_windows_amd64.zip` |

```bash
# 例: Linux (x86_64)。VERSION は Releases の版番号 (先頭の v は付けない)
VERSION=0.2.0
curl -fsSLO "https://github.com/y-maeda1116/toil-buster-cli/releases/download/v${VERSION}/tb_${VERSION}_linux_amd64.tar.gz"
curl -fsSLO "https://github.com/y-maeda1116/toil-buster-cli/releases/download/v${VERSION}/checksums.txt"
sha256sum --ignore-missing -c checksums.txt
tar -xzf "tb_${VERSION}_linux_amd64.tar.gz"
install -m 755 "tb_${VERSION}_linux_amd64/tb" ~/.local/bin/tb
tb --version
```

macOS で「開発元を確認できない」と表示された場合は、`xattr -d com.apple.quarantine ./tb` で隔離属性を外してください。

Go 1.27 以上があれば、ソースから入れることもできます。

```bash
go install github.com/y-maeda1116/toil-buster-cli/cmd/tb@latest
```

## 使い方

```bash
# 直近 10 分の ERROR を抽出して頻度ランキング表示
tb errors prod-api --time 10m

# WARN も含めて Markdown で報告用出力
tb errors prod-api --level WARN,ERROR --format md

# JSON で機械処理
tb errors /aws/lambda/prod-api --format json | jq '.groups[0]'

# 昨日の障害時間帯を振り返り調査 (絶対時刻指定)
tb errors prod-api --since 2026-10-18T14:00 --until 2026-10-18T15:30

# 5 分ごとのバーストをタイムライン表示
tb errors prod-api --time 2h --bucket 5m

# 直前 1 時間との比較で「新規 / 増えた」エラーだけ注目
tb errors prod-api --time 1h --compare 1h

# 複数グループをまとめて確認 (カンマ区切り)
tb errors prod-api,batch-worker --time 1h

# ワイルドカードでパターン一致するグループを一括抽出 (DescribeLogGroups で展開)
tb errors "prod-api-*" --time 30m

# 既知エラーを抑制して新しいパターンだけ注目 (--show-ignored で確認モード)
tb errors prod-api --time 1h
tb errors prod-api --time 1h --show-ignored

# インシデントレポートとして Markdown 保存 (実行時刻・フィルタ条件を含む)
tb errors prod-api --time 2h --save incident-20261019.md

# グループ名を省略すると fzf 風に一覧から対話選択 (ターミナルのみ)
tb errors

# 直近の生ログを時系列順に表示
tb tail prod-api --last 10m --lines 100

# 正規表現に一致した行と前後 3 行の文脈を表示
tb show prod-api --pattern "TimeoutError" --context 3

# CloudWatch Logs Insights クエリで 1 分ごとのエラー件数を集計
tb insights prod-api --time 2h

# Insights クエリを直接指定して自由に集計
tb insights prod-api --time 1h --query 'stats count() as count by @logStream | sort count desc'

# デプロイ後の経過監視: 30 秒間隔で再取得して再描画 (Ctrl+C で終了)
tb errors prod-api --time 30m --live 30s

# 10 回だけ監視して自動終了
tb errors prod-api --live 1m --count 10

# CI / cron で閾値超過時に異常終了 (exit 2)
tb errors prod-api --time 10m --fail-over 100 --format json

# 集計結果を LLM に渡して日本語要約 (ANTHROPIC_API_KEY が必要)
tb errors prod-api --time 1h --ai

# Datadog をバックエンドに使う (ロググループ = service)
DD_API_KEY=xxx DD_APP_KEY=yyy tb errors prod-api --time 1h --provider datadog
```

### ロググループの指定

各サブコマンドの `<group>` には次のいずれかを指定できます（カンマ区切りで併用可、重複は自動排除）:

- **エイリアス**: 設定ファイルの `aliases` で解決（例: `prod-api`）
- **完全名**: `/aws/lambda/prod-api` のようなロググループ名そのもの
- **末尾ワイルドカード**: `prod-api-*` のように末尾 `*` で prefix 一致するグループを
  DescribeLogGroups で展開（展開数は最大 20 グループ。0 件の場合はエラーで終了）

**グループ名を省略すると**、ターミナル (TTY) からは DescribeLogGroups の一覧を使った
fzf 風インクリメンタル検索で選択できます（入力で絞り込み / ↑↓ で移動 / Enter で確定 / Esc で中断）。
CI やスクリプトなど非対話環境では省略時にエラーになるため、必ず明示的に指定してください。

複数グループを指定した場合、各グループごとに fetch → 集計して出力します。
`--format table` / `md` はグループごとのセクション連結、`--format json` は結果の配列になります。

### 生ログの調査 (`tail` / `show`)

集計 (`errors`) → 個別調査を CLI 内で完結させるサブコマンドです。

- **`tb tail <group>`**: 直近の生ログを時系列昇順で表示（`--last` 遡る窓、`--lines` 最大行数。上限 10000）
- **`tb show <group> --pattern <regex>`**: 正規表現に一致した行と前後の文脈を表示
  （`--context` 文脈行数、マッチ行には `*` を付ける。複数マッチの文脈が重なる場合は 1 つの区間にマージ）。
  正規表現は Go の構文（RE2）で、先読み・後読みは使えません

どちらも `errors` と同じロググループ指定（エイリアス / 完全名 / 末尾ワイルドカード）が使え、
時刻は UTC ISO 8601 で出力します。

### Insights クエリ (`insights`)

CloudWatch Logs Insights (StartQuery / GetQueryResults) でサーバーサイド集計を行うサブコマンドです。
FetchLogEvents より大量のログを効率よく集計したいときに使います。

- **`tb insights <group>`**: 既定クエリ（`filter @message like /ERROR/ | stats count() as count by bin(1m) as bucket | sort bucket asc`）
  で 1 分ごとの件数をテーブル表示。`--level WARN,ERROR` で対象レベルを変更（OR 条件で filter）
- **`--query <queryString>`**: Insights クエリ構文で直接指定（既定クエリを上書き）。複数グループは
  `errors` と同じ指定（エイリアス / 完全名 / 末尾ワイルドカード）が使え、すべて 1 クエリに渡ります
- クエリは `--interval`（デフォルト 1s）ごとにポーリングし、`--timeout`（デフォルト 60s）以内に
  完了しなければエラー終了します。`--format json` で行オブジェクトの配列として出力

### オプション

| オプション             | 説明                                                                                                       | デフォルト |
| ---------------------- | ---------------------------------------------------------------------------------------------------------- | ---------- |
| `--time, -t <dur>`     | 時間窓 (`10m` / `1h` / `2d`)                                                                               | `15m`      |
| `--since <datetime>`   | 開始時刻 (ISO 8601)。`--time` と併用不可。省略時は `--until` から `--time` 分遡る、または現在時刻          | —          |
| `--until <datetime>`   | 終了時刻 (ISO 8601)。省略時は現在時刻                                                                      | 現在時刻   |
| `--bucket <dur>`       | タイムラインのバケット幅 (例: `5m`)。指定時は時間別カウントを表示                                          | —          |
| `--compare <dur>`      | 直前の指定幅の窓との比較。`new` / `increased` / `decreased` / `resolved` を表示                            | —          |
| `--level, -l <levels>` | 対象レベル (カンマ区切り)                                                                                  | `ERROR`    |
| `--format, -f <fmt>`   | `table` / `json` / `md`                                                                                    | `table`    |
| `--top <n>`            | ランキング上位件数                                                                                         | `20`       |
| `--limit <n>`          | 取得最大イベント数                                                                                         | `1000`     |
| `--filter <pattern>`   | CloudWatch フィルタパターン直接指定                                                                        | —          |
| `--show-ignored`       | config `ignore` に一致する既知パターンも表示する                                                           | 除外       |
| `--save <path>`        | メタ情報付きインシデントレポート (Markdown) を指定パスに保存。stdout 出力は通常どおり                      | —          |
| `--live <dur>`         | 監視モード: 指定間隔で再取得して画面をクリアし再描画。Ctrl+C で終了                                        | —          |
| `--count <n>`          | `--live` の繰り返し回数。省略時は Ctrl+C まで                                                              | —          |
| `--fail-over <n>`      | エラー件数 (取得イベント総数) が閾値を超えたら exit 2。閾値は `--limit` より小さく指定する。終了コードは 0=正常 / 1=コマンドエラー / 2=閾値超過 | —          |
| `--ai`                 | 集計結果を Anthropic API に送信して日本語要約を表示 (`ANTHROPIC_API_KEY` 必須、json/live 併用不可)         | —          |
| `--profile <name>`     | AWS profile                                                                                                | —          |
| `--region <region>`    | AWS region                                                                                                 | —          |

### 設定ファイル

`~/.config/toil-buster/config.json`:

```json
{
  "aliases": {
    "prod-api": "/aws/lambda/prod-api"
  },
  "ignore": ["NoSuchElementException", "/Connection reset by peer/"],
  "defaults": {
    "region": "ap-northeast-1",
    "time": "15m"
  }
}
```

### 既知エラーの抑制 (`ignore`)

`ignore` に登録したパターンはデフォルトで集計から除外され、出力の `ignored: N` に除外件数だけが表示されます。
除外するかどうかは正規化済みパターンに対して判定します:

- `/.../` 形式 → 正規表現（部分一致、Go の構文 RE2）。例: `/Connection reset by peer/`
- それ以外 → 完全一致。例: `NoSuchElementException`

`--show-ignored` を付けると除外パターンも含めて表示し、既知ノイズを確認できます。
`--compare` と組み合わせれば「新規パターンのみ」の抽出が強化されます。

認証は AWS 標準 credential chain（環境変数 / shared config / `--profile`）を利用します。

### LLM 要約 (`--ai`)

`--ai` を付けると、集計結果（正規化済みパターン・出現回数・時間窓・サンプル行）を
Anthropic API に送信し、日本語の要約を本文出力の後に追記します。

- API キーは環境変数のみ: `ANTHROPIC_API_KEY`（モデルは `TB_AI_MODEL` で変更可、既定 `claude-sonnet-5-5`）
- **送信データは集計スナップショットのみ**（正規化済みパターン・件数・時間窓・サンプル行）。生ログ全体は送信しませんが、サンプル行は生ログの1行です
- 送信前に、次の文字列を `***MASKED***` へ置換します: AWS アクセスキー ID / JWT / `Bearer`・`Basic` トークン / 秘密鍵ブロック / メールアドレス / URL クエリ内のトークン類（`token`・`access_token`・`api_key`・`password` など）。正規表現による検出のため、上記以外の形式の機密や個人情報は取り除けません
- `--ai-no-sample` を併用すると、サンプル行を送信しません（パターン・件数・時間窓のみ）
- `--format json` / `--live` とは併用できません（それぞれ機械処理用・監視ループ用のため）
- 要約は画面表示のみで、`--save` のレポートファイルには含まれません

### ログバックエンドの切替 (`--provider`)

`--provider datadog` (または config `defaults.provider: "datadog"`) で、CloudWatch Logs の代わりに
Datadog Log Management から取得します。

- 「ロググループ」は Datadog の **service** に対応付けられます（`tb errors prod-api` → `service:prod-api`）
- 認証情報は環境変数でのみ渡します: `DD_API_KEY` / `DD_APP_KEY` / `DD_SITE`（省略時 `datadoghq.com`）
- `--filter` は CloudWatch Logs のフィルタ構文であり、Datadog には翻訳されません
  （Datadog クエリ構文の自由文として service 条件と AND 結合されます）
- `tb tail` / `tb show` も `--provider datadog` で動作します（`tb insights` は CloudWatch Logs Insights 専用）

### 終了コード

| コード | 意味 |
| --- | --- |
| 0 | 正常 |
| 1 | コマンドエラー（オプション不正・取得失敗など） |
| 2 | `--fail-over` の閾値超過 |
| 130 | Ctrl+C で中断 |

表（`--format table`）の色付けは端末に出力するときだけ行います。パイプやファイルへの出力、`NO_COLOR` 環境変数があるときは色を付けません。

## 開発

Go 1.27 以上が必要です。

```bash
make test        # go test (PBT は rapid で 1 性質あたり 500 回)
make lint        # golangci-lint (gosec など。設定は .golangci.yml)
make vulncheck   # govulncheck
make build       # bin/tb
make build-all   # 配布対象の全 OS 向け (bin/<os>-<arch>/)
```

リリースは `v` で始まるタグ（例: `v0.2.0`）を push すると、`.github/workflows/release.yml` が各 OS 向けの実行ファイルを作って Releases に添付します。

## ライセンス

MIT
