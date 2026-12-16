package core

import (
	"testing"
	"time"
)

func TestParseDuration(t *testing.T) {
	ok := map[string]time.Duration{
		"30s": 30 * time.Second, "10m": 10 * time.Minute, "1h": time.Hour, "2d": 48 * time.Hour, "007m": 7 * time.Minute,
	}
	for in, want := range ok {
		got, err := ParseDuration(in)
		if err != nil || got != want {
			t.Errorf("ParseDuration(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, in := range []string{"abc", "10", "10x", "m10", "", "1.5h", "0m", "00m", "-5m", "99999999999999999999d"} {
		_, err := ParseDuration(in)
		wantErrContains(t, err, "Invalid duration")
	}
}
