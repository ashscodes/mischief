package mischief

import (
	"context"
	"time"
)

func waitForDelay(ctx context.Context, done <-chan struct{}, d time.Duration) bool {
	if d > 0 {
		timer := time.NewTimer(d)
		defer timer.Stop()

		select {
		case <-ctx.Done():
			return false

		case <-done:
			return false

		case <-timer.C:
		}
	}

	select {
	case <-ctx.Done():
		return false

	case <-done:
		return false

	default:
		return true
	}
}
