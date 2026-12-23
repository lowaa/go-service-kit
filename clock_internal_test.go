package servicekit

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRealClockSleep(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	require.ErrorIs(t, realClock{}.Sleep(ctx, launchdPoll*1000), context.Canceled)
	before := realClock{}.Now()
	require.NoError(t, realClock{}.Sleep(t.Context(), 1))
	assert.False(t, realClock{}.Now().Before(before))
}
