package core

import (
	"testing"
	"time"
)

func ptr(s string) *string { return &s }

func TestResolveTimeWindow(t *testing.T) {
	now := mustTime(t, "2026-10-03T10:00:00Z")

	t.Run("since/until 両指定はそのままの時間窓になる", func(t *testing.T) {
		w, err := ResolveTimeWindow(TimeWindowSpec{Time: "15m", Since: ptr("2026-10-01T09:00:00Z"), Until: ptr("2026-10-01T10:30:00Z")}, now)
		if err != nil || !w.Start.Equal(mustTime(t, "2026-10-01T09:00:00Z")) || !w.End.Equal(mustTime(t, "2026-10-01T10:30:00Z")) {
			t.Fatalf("got %+v, %v", w, err)
		}
	})
	t.Run("since のみ指定は end が now になる", func(t *testing.T) {
		w, err := ResolveTimeWindow(TimeWindowSpec{Time: "15m", Since: ptr("2026-10-03T09:30:00Z")}, now)
		if err != nil || !w.Start.Equal(mustTime(t, "2026-10-03T09:30:00Z")) || !w.End.Equal(now) {
			t.Fatalf("got %+v, %v", w, err)
		}
	})
	t.Run("until のみ指定は start が until - time 窓になる", func(t *testing.T) {
		w, err := ResolveTimeWindow(TimeWindowSpec{Time: "1h", Until: ptr("2026-10-02T15:00:00Z")}, now)
		if err != nil || !w.Start.Equal(mustTime(t, "2026-10-02T14:00:00Z")) || !w.End.Equal(mustTime(t, "2026-10-02T15:00:00Z")) {
			t.Fatalf("got %+v, %v", w, err)
		}
	})
	t.Run("どちらも指定しなければ now - time が start になる", func(t *testing.T) {
		w, err := ResolveTimeWindow(TimeWindowSpec{Time: "15m"}, now)
		if err != nil || !w.Start.Equal(now.Add(-15*time.Minute)) || !w.End.Equal(now) {
			t.Fatalf("got %+v, %v", w, err)
		}
	})
	t.Run("タイムゾーンオフセット付きも解釈する", func(t *testing.T) {
		w, err := ResolveTimeWindow(TimeWindowSpec{Time: "15m", Since: ptr("2026-10-01T18:00:00+09:00"), Until: ptr("2026-10-01T19:30:00+0900")}, now)
		if err != nil || !w.Start.Equal(mustTime(t, "2026-10-01T09:00:00Z")) || !w.End.Equal(mustTime(t, "2026-10-01T10:30:00Z")) {
			t.Fatalf("got %+v, %v", w, err)
		}
	})
	t.Run("タイムゾーンなしはローカル時刻、日付だけは UTC の 0 時", func(t *testing.T) {
		got, err := ParseAbsoluteTime("2026-10-18T14:00", "--since")
		if err != nil || !got.Equal(time.Date(2026, 10, 18, 14, 0, 0, 0, time.Local)) {
			t.Fatalf("got %v, %v", got, err)
		}
		got, err = ParseAbsoluteTime("2026-10-18 14:00:05.5", "--since")
		if err != nil || !got.Equal(time.Date(2026, 10, 18, 14, 0, 5, 5e8, time.Local)) {
			t.Fatalf("got %v, %v", got, err)
		}
		got, err = ParseAbsoluteTime("2026-10-18", "--since")
		if err != nil || !got.Equal(mustTime(t, "2026-10-18T00:00:00Z")) {
			t.Fatalf("got %v, %v", got, err)
		}
	})
	for name, spec := range map[string]TimeWindowSpec{
		"不正な since":  {Time: "15m", Since: ptr("10/19/2026")},
		"空文字の until": {Time: "15m", Until: ptr("")},
		"存在しない日時":    {Time: "15m", Since: ptr("2026-13-99T99:00")},
		"日付プレフィックスに続く不正な文字列": {Time: "15m", Since: ptr("2026-10-18XYZ")},
	} {
		t.Run(name+"はエラーになる", func(t *testing.T) {
			_, err := ResolveTimeWindow(spec, now)
			wantErrContains(t, err, "Invalid datetime")
			wantErrContains(t, err, "ISO 8601")
		})
	}
	t.Run("since >= until はエラーになる", func(t *testing.T) {
		_, err := ResolveTimeWindow(TimeWindowSpec{Time: "15m", Since: ptr("2026-10-01T10:00:00Z"), Until: ptr("2026-10-01T10:00:00Z")}, now)
		wantErrContains(t, err, "--since には --until より前")
	})
	t.Run("until のみ + 不正な time は Invalid duration", func(t *testing.T) {
		_, err := ResolveTimeWindow(TimeWindowSpec{Time: "bad", Until: ptr("2026-10-02T15:00:00Z")}, now)
		wantErrContains(t, err, "Invalid duration")
	})
}
