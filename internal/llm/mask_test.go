package llm

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestMaskSecrets(t *testing.T) {
	// テスト用のダミー JWT (シークレットスキャナの誤検知を避けるため連結で組み立てる)
	// ダミー値。シークレット検査に本物と誤認されないよう、文字列を分けて組み立てる
	pk := "PRIVATE" + " KEY"
	jwt := strings.Join([]string{"eyJhbGciOiJIUzI1NiJ9", "eyJzdWIiOiIxMjM0NSJ9", "abc_DEF-123"}, ".")
	cases := []struct{ name, in, secret string }{
		{"AWS アクセスキー", "key=AKIAIOSFODNN7EXAMPLE failed", "AKIAIOSFODNN7EXAMPLE"},
		{"JWT", "token " + jwt + " invalid", "eyJhbGciOiJIUzI1NiJ9"},
		{"短い payload の JWT", "t eyJhbGciOiJIUzI1NiJ9.e.sig invalid", "eyJhbGciOiJIUzI1NiJ9"},
		{"短い Basic 認証", "Authorization: Basic dTpw", "dTpw"},
		{"英字だけの Basic 認証", "Authorization: Basic dXNlcmFi", "dXNlcmFi"},
		{"小文字のみ 8 文字以上の Basic 値", "authorization: basic abcdefghij", "abcdefghij"},
		{"スキーム名の大文字小文字違い", "Authorization: BaSiC abcdefghij", "abcdefghij"},
		{"Bearer トークン", "Authorization: Bearer abcdef1234567890XYZ", "abcdef1234567890XYZ"},
		{"メールアドレス", "user taro.yamada+x@example.co.jp not found", "taro.yamada"},
		{"URL クエリのトークン", "GET /cb?code=1&access_token=s3cr3tvalue&x=2", "s3cr3tvalue"},
		{"秘密鍵", "-----BEGIN RSA " + pk + "-----\nMIIEabc\n-----END RSA " + pk + "----- tail", "MIIEabc"},
		{"閉じ行の無い秘密鍵", "-----BEGIN " + pk + "-----\nMIIEabc", "MIIEabc"},
	}
	for _, c := range cases {
		out := MaskSecrets(c.in)
		if strings.Contains(out, c.secret) || !strings.Contains(out, Mask) {
			t.Errorf("%s: %q -> %q", c.name, c.in, out)
		}
	}
	for _, s := range []string{"Connection reset by peer after <NUM> ms", "Basic usage of the API", "a basic setup", "Basic auth is disabled"} {
		if got := MaskSecrets(s); got != s {
			t.Errorf("機密を含まない %q が %q に変わった", s, got)
		}
	}
	if got := MaskSecrets("/cb?code=1&token=abc&x=2"); got != "/cb?code=1&token="+Mask+"&x=2" {
		t.Errorf("クエリの他のパラメータは残す: %q", got)
	}
	if got := MaskSecrets("Basic dTpw== Basic x1yz"); got != Mask+" "+Mask {
		t.Errorf("短い Basic が続く: %q", got)
	}
}

func TestMaskSnapshot(t *testing.T) {
	var snap any
	_ = json.Unmarshal([]byte(`[{"logGroup":"g","groups":[{"pattern":"login failed for a@b.com","count":2,"sample":"login failed for a@b.com"}]}]`), &snap)
	out, _ := json.Marshal(MaskSnapshot(snap, MaskOptions{}))
	s := string(out)
	if strings.Contains(s, "a@b.com") || !strings.Contains(s, `"count":2`) || !strings.Contains(s, `"logGroup":"g"`) || !strings.Contains(s, `"sample"`) {
		t.Fatalf("全ての文字列をマスキングする: %s", s)
	}
	out, _ = json.Marshal(MaskSnapshot(snap, MaskOptions{DropSample: true}))
	if strings.Contains(string(out), "sample") || !strings.Contains(string(out), `"count":2`) {
		t.Fatalf("DropSample: %s", out)
	}
}
