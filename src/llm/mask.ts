/** LLM へ送信する前に機密情報らしき文字列を置換するためのマスキング。 */
export const MASK = "***MASKED***";

// 上から順に適用する。誤検知より漏えい防止を優先して広めに置換する。
const RULES: readonly RegExp[] = [
  // 秘密鍵ブロック (本文込み)。閉じ行が無い切り詰めログにも備えてヘッダ以降を対象にする
  /-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*?(?:-----END [A-Z ]*PRIVATE KEY-----|$)/g,
  // JWT (header.payload.signature)
  /\beyJ[A-Za-z0-9_-]{5,}\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]*/g,
  // AWS アクセスキー ID
  /\b(?:AKIA|ASIA|AGPA|AIDA|AROA|ANPA|ANVA|AIPA)[A-Z0-9]{16}\b/g,
  // Authorization ヘッダ等の Bearer トークン
  /\bBearer\s+[A-Za-z0-9._~+/=-]{8,}/gi,
  // Basic 認証 (base64 の "user:pass" は短くなりうるため 4 文字以上)。
  // 「Basic usage」のような普通の文章を誤検知しないよう、数字・+/=・小文字→大文字の並びを含む値だけを対象にする
  // (大文字小文字を区別するためフラグ i は付けない)。
  /\b(?:[Bb]asic|BASIC)\s+(?=[A-Za-z0-9._~+/-]*(?:[0-9+/=]|[a-z][A-Z]))[A-Za-z0-9._~+/-]{4,}={0,2}/g,
  // URL クエリ内のトークン類 (値のみ置換)
  /(?<=[?&](?:access_token|id_token|refresh_token|token|api_key|apikey|key|secret|password|passwd|signature|sig|X-Amz-Signature|X-Amz-Security-Token)=)[^&\s"'#]+/gi,
  // メールアドレス (長い入力での二次的な走査コストを避けるため RFC の上限で長さを制限)
  /[A-Za-z0-9._%+-]{1,64}@[A-Za-z0-9.-]{1,255}\.[A-Za-z]{2,}/g,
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
  // Date は Object.entries が空になり `{}` に潰れるため、JSON.stringify と同じ ISO 文字列にする
  if (value instanceof Date) return Number.isNaN(value.getTime()) ? null : value.toISOString();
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
