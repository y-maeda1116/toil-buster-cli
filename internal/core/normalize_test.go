package core

import "testing"

func TestNormalizeMessage(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"UUID", "Request 550e8400-e29b-41d4-a716-446655440000 failed", "Request <uuid> failed"},
		{"ISO8601 (Z)", "at 2026-10-03T01:23:45.678Z timeout", "at <ts> timeout"},
		{"ISO8601 (+09:00)", "at 2026-10-03T01:23:45+09:00 timeout", "at <ts> timeout"},
		{"IPv4", "connect 192.168.10.5 refused", "connect <ip> refused"},
		{"IPv6", "from 2001:db8::1 blocked", "from <ip> blocked"},
		{"0x hex", "digest 0xdeadbeef ok", "digest <hex> ok"},
		{"8 文字以上の hex", "hash a1b2c3d4e5f6a7b8 done", "hash <hex> done"},
		{"数字だけの列は <num>", "id 123456789 end", "id <num> end"},
		{"4 桁以上は <num>、3 桁以下は保持", "port 8080 took 12345ms status=500 retries=3", "port <num> took <num>ms status=500 retries=3"},
		{"UUID は hex より優先", "id=550e8400-e29b-41d4-a716-446655440000", "id=<uuid>"},
		{"混在", "user 550e8400-e29b-41d4-a716-446655440000 from 10.0.0.1 count 12345 digest 0xcafebabe at 2026-01-02T03:04:05Z",
			"user <uuid> from <ip> count <num> digest <hex> at <ts>"},
		{"対象なし", "plain error message", "plain error message"},
		{"語の途中の hex は対象外", "xdeadbeefcafe", "xdeadbeefcafe"},
	}
	for _, c := range cases {
		if got := NormalizeMessage(c.in); got != c.want {
			t.Errorf("%s: NormalizeMessage(%q) = %q; want %q", c.name, c.in, got, c.want)
		}
	}
}
