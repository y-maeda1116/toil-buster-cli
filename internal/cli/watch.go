package cli

import (
	"context"
	"time"
)

// LiveLoop は interval ごとに tick を繰り返す監視ループ。各 tick の前に画面をクリアする。
// count が nil でなければその回数で終わる。tick が stop=true を返したら次を待たずに終わる。
// 最後の tick の後は待たない。
func LiveLoop(ctx context.Context, interval time.Duration, count *int, tick func() (stop bool, err error),
	sleep func(context.Context, time.Duration) error, clearScreen func()) error {
	for i := 0; count == nil || i < *count; i++ {
		clearScreen()
		stop, err := tick()
		if err != nil {
			return err
		}
		if stop {
			return nil
		}
		if count != nil && i+1 >= *count {
			return nil
		}
		if err := sleep(ctx, interval); err != nil {
			return err
		}
	}
	return nil
}
