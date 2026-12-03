/** LLM へ送信する前に機密情報らしき文字列を置換するためのマスキング。 */
export const MASK = "***MASKED***";

// 上から順に適用する。誤検知より漏えい防止を優先して広めに置換する。
const RULES: readonly RegExp[] = [
  // 秘密鍵ブロック (本文込み)。閉じ行が無い切り詰めログにも備えてヘッダ以降を対象にする
  /-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*?(?:-----END [A-Z ]*PRIVATE KEY-----|$)/g,
  // JWT (header.payload.signature)
  /\beyJ[A-Za-z0-9_-]{5,}\.[A-Za-z0-9_-]{5,}\.[A-Za-z0-9_-]*/g,
  // AWS アクセスキー ID
  /\b(?:AKIA|ASIA|AGPA|AIDA|AROA|ANPA|ANVA|AIPA)[A-Z0-9]{16}\b/g,
  // Authorization ヘッダ等の Bearer / Basic トークン
  /\b(?:Bearer|Basic)\s+[A-Za-z0-9._~+/=-]{8,}/gi,
  // URL クエリ内のトークン類 (値のみ置換)
  /(?<=[?&](?:access_token|id_token|refresh_token|token|api_key|apikey|key|secret|password|passwd|signature|sig|X-Amz-Signature|X-Amz-Security-Token)=)[^&\s"'#]+/gi,
  // メールアドレス
  /[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}/g,
];

export function maskSecrets(text: string): string {
  return RULES.reduce((acc, re) => acc.replace(re, MASK), text);
}

export interface MaskOptions {
  /** true なら各グループの sample を送らない。 */
  dropSample?: boolean;
}

/**
 * JSON 安全なスナップショット内の全ての文字列をマスキングする。
 * dropSample 指定時は `sample` キーを削除する。
 */
export function maskSnapshot(value: unknown, options: MaskOptions = {}): unknown {
  if (typeof value === "string") return maskSecrets(value);
  if (Array.isArray(value)) return value.map((v) => maskSnapshot(v, options));
  if (value !== null && typeof value === "object") {
    const out: Record<string, unknown> = {};
    for (const [k, v] of Object.entries(value)) {
      if (options.dropSample === true && k === "sample") continue;
      out[k] = maskSnapshot(v, options);
    }
    return out;
  }
  return value;
}
