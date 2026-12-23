package servicekit

import (
	"context"
	"sync"
	"time"
)

// FakeClock is a clock whose Sleep moves it on at once.
type FakeClock struct {
	mu    sync.Mutex
	start time.Time
	now   time.Time
	naps  int
}

// UseFakeClock puts a FakeClock in m, a launchd Manager.
func UseFakeClock(m Manager) *FakeClock {
	c := &FakeClock{start: time.Unix(0, 0), now: time.Unix(0, 0)}
	m.(*launchd).clock = c
	return c
}

func (c *FakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *FakeClock) Sleep(ctx context.Context, d time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
	c.naps++
	return nil
}

// Elapsed is how far the clock has moved, and Naps how many sleeps moved it.
func (c *FakeClock) Elapsed() time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now.Sub(c.start)
}

func (c *FakeClock) Naps() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.naps
}

// LaunchdPoll is the interval of the launchd waits.
const LaunchdPoll = launchdPoll

// ShellQuote is shellQuote.
var ShellQuote = shellQuote
