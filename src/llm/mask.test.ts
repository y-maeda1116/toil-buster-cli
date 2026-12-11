import { describe, expect, it } from "vitest";
import { MASK, maskSecrets, maskSnapshot } from "./mask.js";

describe("maskSecrets", () => {
  it.each([
    ["AWS アクセスキー", "key=AKIAIOSFODNN7EXAMPLE failed", "AKIAIOSFODNN7EXAMPLE"],
    [
      "JWT",
      // テスト用のダミー JWT（シークレットスキャナの誤検知を避けるため連結で組み立てる）
      `token ${["eyJhbGciOiJIUzI1NiJ9", "eyJzdWIiOiIxMjM0NSJ9", "abc_DEF-123"].join(".")} invalid`,
      "eyJhbGciOiJIUzI1NiJ9",
    ],
    ["短い payload の JWT", "t eyJhbGciOiJIUzI1NiJ9.e.sig invalid", "eyJhbGciOiJIUzI1NiJ9"],
    ["短い Basic 認証", "Authorization: Basic dTpw", "dTpw"],
    ["英字だけの Basic 認証", "Authorization: Basic dXNlcmFi", "dXNlcmFi"],
    ["小文字のみ 8 文字以上の Basic 値", "authorization: basic abcdefghij", "abcdefghij"],
    ["スキーム名の大文字小文字違い", "Authorization: BaSiC abcdefghij", "abcdefghij"],
    ["Bearer トークン", "Authorization: Bearer abcdef1234567890XYZ", "abcdef1234567890XYZ"],
    ["メールアドレス", "user taro.yamada+x@example.co.jp not found", "taro.yamada"],
    ["URL クエリのトークン", "GET /cb?code=1&access_token=s3cr3tvalue&x=2", "s3cr3tvalue"],
    [
      "秘密鍵",
      "-----BEGIN RSA PRIVATE KEY-----\nMIIEabc\n-----END RSA PRIVATE KEY----- tail",
      "MIIEabc",
    ],
  ])("%s を置換する", (_name, input, secret) => {
    const out = maskSecrets(input);
    expect(out).not.toContain(secret);
    expect(out).toContain(MASK);
  });

  it("機密を含まない文字列は変更しない", () => {
    const s = "Connection reset by peer after <NUM> ms";
    expect(maskSecrets(s)).toBe(s);
  });

  // 8 文字以上の単語 (例: "Basic Authentication") は漏えい防止を優先して置換されうる
  it.each(["Basic usage of the API", "a basic setup", "Basic auth is disabled"])(
    "普通の文章 %j は Basic としてマスキングしない",
    (s) => {
      expect(maskSecrets(s)).toBe(s);
    }
  );

  it("クエリの他のパラメータは残す", () => {
    expect(maskSecrets("/cb?code=1&token=abc&x=2")).toBe(`/cb?code=1&token=${MASK}&x=2`);
  });
});

describe("maskSnapshot", () => {
  const snap = [
    {
      logGroup: "g",
      groups: [
        { pattern: "login failed for a@b.com", count: 2, sample: "login failed for a@b.com" },
      ],
    },
  ];

  it("ネストした全ての文字列をマスキングする", () => {
    const json = JSON.stringify(maskSnapshot(snap));
    expect(json).not.toContain("a@b.com");
    expect(json).toContain('"count":2');
    expect(json).toContain('"logGroup":"g"');
  });

  it("Date は ISO 文字列にして消さない", () => {
    const from = new Date("2026-12-01T00:00:00.000Z");
    const out = maskSnapshot({ timeWindow: { from, to: from }, firstSeen: from }) as {
      timeWindow: { from: string; to: string };
      firstSeen: string;
    };
    expect(out.timeWindow.from).toBe("2026-12-01T00:00:00.000Z");
    expect(out.timeWindow.to).toBe("2026-12-01T00:00:00.000Z");
    expect(out.firstSeen).toBe("2026-12-01T00:00:00.000Z");
  });

  it("不正な Date は null にする", () => {
    expect(maskSnapshot({ at: new Date("x") })).toEqual({ at: null });
  });

  it("dropSample で sample キーを送らない", () => {
    const json = JSON.stringify(maskSnapshot(snap, { dropSample: true }));
    expect(json).not.toContain("sample");
    expect(json).toContain('"count":2');
  });
});
