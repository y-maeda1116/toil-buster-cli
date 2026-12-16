// Package llm は --ai の要約 (Anthropic Messages API) と、送信前の機密情報のマスキングを扱う。
package llm

import (
	"regexp"
	"strings"
)

// Mask は機密情報らしき文字列の置換先。
const Mask = "***MASKED***"

// 上から順に適用する。誤検知より漏えい防止を優先して広めに置換する。
// RE2 は先読み・後読みを持たないため、Basic の短い値と URL クエリは関数で判定する。
var (
	// 秘密鍵ブロック (本文込み)。閉じ行が無い切り詰めログにも備えてヘッダ以降を対象にする。
	privateKeyRe = regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*?(?:-----END [A-Z ]*PRIVATE KEY-----|$)`)
	// JWT (header.payload.signature)
	jwtRe = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{5,}\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]*`)
	// AWS アクセスキー ID
	awsKeyRe = regexp.MustCompile(`\b(?:AKIA|ASIA|AGPA|AIDA|AROA|ANPA|ANVA|AIPA)[A-Z0-9]{16}\b`)
	// Authorization ヘッダ等の Bearer トークン
	bearerRe = regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._~+/=-]{8,}`)
	// Basic 認証。8 文字以上の値は Bearer と同じく無条件に置換する。
	basicLongRe = regexp.MustCompile(`(?i)\bBasic\s+[A-Za-z0-9._~+/=-]{8,}`)
	// 4〜7 文字の短い Basic 値の候補 (スキーム名と空白まで)。値の判定は maskShortBasic で行う。
	basicSchemeRe = regexp.MustCompile(`\b[Bb][Aa][Ss][Ii][Cc]\s+`)
	// URL クエリ内のトークン類 (値のみ置換)
	queryTokenRe = regexp.MustCompile(`(?i)([?&](?:access_token|id_token|refresh_token|token|api_key|apikey|key|secret|password|passwd|signature|sig|X-Amz-Signature|X-Amz-Security-Token)=)[^&\s"'#]+`)
	// メールアドレス (長い入力での走査コストを避けるため RFC の上限で長さを制限)
	emailRe = regexp.MustCompile(`[A-Za-z0-9._%+-]{1,64}@[A-Za-z0-9.-]{1,255}\.[A-Za-z]{2,}`)
)

// MaskSecrets は機密情報らしき文字列を Mask に置き換える。
func MaskSecrets(text string) string {
	s := privateKeyRe.ReplaceAllLiteralString(text, Mask)
	s = jwtRe.ReplaceAllLiteralString(s, Mask)
	s = awsKeyRe.ReplaceAllLiteralString(s, Mask)
	s = bearerRe.ReplaceAllLiteralString(s, Mask)
	s = basicLongRe.ReplaceAllLiteralString(s, Mask)
	s = maskShortBasic(s)
	s = queryTokenRe.ReplaceAllString(s, "${1}"+Mask)
	return emailRe.ReplaceAllLiteralString(s, Mask)
}

func isBasicValueChar(c byte) bool {
	return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || strings.IndexByte("._~+/-", c) >= 0
}

// maskShortBasic は 4〜7 文字の短い Basic 値 (base64 の "u:p" など) を置換する。
// 「Basic usage」のような普通の文章と区別するため、値の先頭 7 文字以内に
// 数字・+/=、または「小文字の直後に大文字」の並びを含むものだけを対象にする。
// 値の後ろには = が 2 つまで続いてよく、その次は値の文字でも = でもないこと。
func maskShortBasic(s string) string {
	var b strings.Builder
	last := 0
	for _, loc := range basicSchemeRe.FindAllStringIndex(s, -1) {
		if loc[0] < last {
			continue // 直前に置換した値の中から始まる候補 (正規表現の走査では読み飛ばされる)
		}
		v := loc[1]
		n := 0
		for v+n < len(s) && isBasicValueChar(s[v+n]) {
			n++
		}
		if n < 4 || n > 7 {
			continue
		}
		eq := 0
		for v+n+eq < len(s) && s[v+n+eq] == '=' && eq < 2 {
			eq++
		}
		if end := v + n + eq; end < len(s) && (isBasicValueChar(s[end]) || s[end] == '=') {
			continue
		}
		if !hasShortBasicSignal(s[v:]) {
			continue
		}
		b.WriteString(s[last:loc[0]])
		b.WriteString(Mask)
		last = v + n + eq
	}
	if last == 0 {
		return s
	}
	b.WriteString(s[last:])
	return b.String()
}

// hasShortBasicSignal は先読み (?=[A-Za-z0-9._~+/-]{0,6}(?:[0-9+/=]|[a-z][A-Z])) と同じ判定。
func hasShortBasicSignal(v string) bool {
	for i := 0; i <= 6 && i < len(v); i++ {
		c := v[i]
		if c >= '0' && c <= '9' || c == '+' || c == '/' || c == '=' {
			return true
		}
		if c >= 'a' && c <= 'z' && i+1 < len(v) && v[i+1] >= 'A' && v[i+1] <= 'Z' {
			return true
		}
		if !isBasicValueChar(c) {
			return false
		}
	}
	return false
}

// MaskOptions はスナップショットのマスキング設定。
type MaskOptions struct {
	// DropSample が true なら各グループの sample を送らない。
	DropSample bool
}

// MaskSnapshot は JSON として読み直したスナップショット内のすべての文字列をマスキングする。
// DropSample のときは "sample" キーを除く。
func MaskSnapshot(value any, opts MaskOptions) any {
	switch v := value.(type) {
	case string:
		return MaskSecrets(v)
	case []any:
		out := make([]any, len(v))
		for i, e := range v {
			out[i] = MaskSnapshot(e, opts)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, e := range v {
			if opts.DropSample && k == "sample" {
				continue
			}
			out[k] = MaskSnapshot(e, opts)
		}
		return out
	default:
		return v
	}
}
