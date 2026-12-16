package core

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// 形状は「ISO 8601 の日付で始まること」だけを見る。
// 日時部分の詳細な妥当性 (存在しない日付・時刻) は time.Parse の結果で判定する。
var datePrefixPattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}`)

const maxDatetimeLength = 64

// TimeWindowSpec は --time / --since / --until の指定。
type TimeWindowSpec struct {
	Time  string
	Since *string
	Until *string
}

// TimeWindow は [Start, End) の時間窓。
type TimeWindow struct {
	Start time.Time
	End   time.Time
}

// タイムゾーン付きの書式 (Z / +09:00 / +0900)。
var zonedLayouts = []string{
	"2006-01-02T15:04Z07:00",
	"2006-01-02T15:04:05Z07:00",
	"2006-01-02T15:04:05.999999999Z07:00",
	"2006-01-02T15:04-0700",
	"2006-01-02T15:04:05-0700",
	"2006-01-02T15:04:05.999999999-0700",
}

// タイムゾーンなしの日時はローカル時刻として解釈する (JavaScript の Date と同じ)。
var localLayouts = []string{
	"2006-01-02T15:04",
	"2006-01-02T15:04:05",
	"2006-01-02T15:04:05.999999999",
}

// ParseAbsoluteTime は ISO 8601 の日時を解釈する。日付だけなら UTC の 0 時、
// 時刻があってタイムゾーンがなければローカル時刻とする。
func ParseAbsoluteTime(input, flag string) (time.Time, error) {
	invalid := fmt.Errorf("Invalid datetime: %q (%s には ISO 8601 形式を指定してください。例: 2026-10-18T14:00)", input, flag)
	s := strings.TrimSpace(input)
	if len(s) > maxDatetimeLength || !datePrefixPattern.MatchString(s) {
		return time.Time{}, invalid
	}
	// 日付と時刻の区切りは T のほか空白も受け付ける。
	if len(s) > 10 && s[10] == ' ' {
		s = s[:10] + "T" + s[11:]
	}
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return t.UTC(), nil
	}
	for _, layout := range zonedLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Truncate(time.Millisecond), nil
		}
	}
	for _, layout := range localLayouts {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t.Truncate(time.Millisecond), nil
		}
	}
	return time.Time{}, invalid
}

// ResolveTimeWindow は --since/--until/--time から時間窓を決める。
func ResolveTimeWindow(spec TimeWindowSpec, now time.Time) (TimeWindow, error) {
	switch {
	case spec.Since != nil && spec.Until != nil:
		start, err := ParseAbsoluteTime(*spec.Since, "--since")
		if err != nil {
			return TimeWindow{}, err
		}
		end, err := ParseAbsoluteTime(*spec.Until, "--until")
		if err != nil {
			return TimeWindow{}, err
		}
		return buildWindow(start, end)
	case spec.Since != nil:
		start, err := ParseAbsoluteTime(*spec.Since, "--since")
		if err != nil {
			return TimeWindow{}, err
		}
		return buildWindow(start, now)
	case spec.Until != nil:
		end, err := ParseAbsoluteTime(*spec.Until, "--until")
		if err != nil {
			return TimeWindow{}, err
		}
		d, err := ParseDuration(spec.Time)
		if err != nil {
			return TimeWindow{}, err
		}
		return buildWindow(end.Add(-d), end)
	default:
		d, err := ParseDuration(spec.Time)
		if err != nil {
			return TimeWindow{}, err
		}
		return buildWindow(now.Add(-d), now)
	}
}

func buildWindow(start, end time.Time) (TimeWindow, error) {
	if !start.Before(end) {
		return TimeWindow{}, errors.New("--since には --until より前の時刻を指定してください")
	}
	return TimeWindow{Start: start, End: end}, nil
}
