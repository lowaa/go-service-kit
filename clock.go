package servicekit

import (
	"context"
	"time"
)

// clock is the time the launchd waits run by, so a test of a wait needn't
// wait.
type clock interface {
	Now() time.Time
	// Sleep returns after d, or with ctx's error once it ends.
	Sleep(ctx context.Context, d time.Duration) error
}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }

func (realClock) Sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
