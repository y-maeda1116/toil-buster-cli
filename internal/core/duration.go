// Package core は取得済みログの集計・正規化など、AWS や画面に依存しない処理をまとめる。
package core

import (
	"fmt"
	"regexp"
	"strconv"
	"time"
)

var durationPattern = regexp.MustCompile(`^(\d+)([smhd])$`)

var unitDuration = map[string]time.Duration{
	"s": time.Second,
	"m": time.Minute,
	"h": time.Hour,
	"d": 24 * time.Hour,
}

// maxDurationValue は time.Duration (int64 ナノ秒) があふれない上限。日単位で約 290 年。
const maxDurationValue = int64(1<<63-1) / int64(24*time.Hour)

// ParseDuration は "10m" / "1h" / "2d" のような期間指定を解釈する。
func ParseDuration(input string) (time.Duration, error) {
	m := durationPattern.FindStringSubmatch(input)
	if m == nil {
		return 0, fmt.Errorf("Invalid duration: %q (例: 10m, 1h, 2d)", input)
	}
	value, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil || value > maxDurationValue {
		return 0, fmt.Errorf("Invalid duration: %q (値が大きすぎます)", input)
	}
	if value <= 0 {
		return 0, fmt.Errorf("Invalid duration: %q (0 より大きい値を指定してください)", input)
	}
	return time.Duration(value) * unitDuration[m[2]], nil
}
