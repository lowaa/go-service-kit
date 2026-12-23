package servicekit_test

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	servicekit "github.com/lowaa/go-service-kit"
)

func TestExec(t *testing.T) {
	t.Parallel()
	res, err := servicekit.Exec{}.Run(t.Context(), "sh", "-c", "echo out; echo err >&2; exit 3")
	require.NoError(t, err, "a non-zero exit is a result")
	assert.Equal(t, &servicekit.Result{Stdout: "out\n", Stderr: "err\n", ExitCode: 3}, res)

	_, err = servicekit.Exec{}.Run(t.Context(), "/nonexistent/systemctl")
	require.ErrorContains(t, err, "no such file")

	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(time.Millisecond, cancel)
	_, err = servicekit.Exec{}.Run(ctx, "sleep", "3600")
	require.ErrorIs(t, err, context.Canceled)
}

// hung is a service manager that never answers.
type hung struct{}

func (hung) Run(ctx context.Context, _ string, _ ...string) (*servicekit.Result, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

// A command is given up on, but only after the service's whole stop timeout,
// which a stop or restart rightly waits out. The time is synctest's.
func TestEveryCommandIsTimeLimited(t *testing.T) {
	t.Parallel()
	for _, goos := range []string{servicekit.Linux, servicekit.Darwin} {
		synctest.Test(t, func(t *testing.T) {
			s := notes("/h")
			m, err := servicekit.New(s, &servicekit.Options{
				Host: &servicekit.Host{OS: goos, Home: "/h"}, Runner: hung{},
			})
			require.NoError(t, err)
			start := time.Now()
			err = m.Preflight(t.Context())
			require.ErrorIs(t, err, context.DeadlineExceeded)
			require.ErrorIs(t, err, servicekit.ErrNoServiceManager)
			assert.Equal(t, s.StopTimeout+30*time.Second, time.Since(start))
		})
	}
}

func TestCommandsAreLogged(t *testing.T) {
	t.Parallel()
	f := newFixture(t, servicekit.Linux, notes)
	var out strings.Builder
	m, err := servicekit.New(f.svc, &servicekit.Options{
		Host: f.host, Runner: f.runner,
		Logger: slog.New(slog.NewTextHandler(&out, &slog.HandlerOptions{Level: slog.LevelDebug})),
	})
	require.NoError(t, err)
	require.NoError(t, m.Preflight(t.Context()))
	assert.Contains(t, out.String(), "show-environment")
}

func TestCurrentHost(t *testing.T) {
	t.Setenv("HOME", "/home/ada")
	t.Setenv("XDG_CONFIG_HOME", "relative")
	h, err := servicekit.CurrentHost()
	require.NoError(t, err)
	assert.Equal(t, "/home/ada", h.Home)
	assert.Empty(t, h.ConfigHome, "a relative one is ignored")
	t.Setenv("XDG_CONFIG_HOME", "/cfg")
	h, err = servicekit.CurrentHost()
	require.NoError(t, err)
	assert.Equal(t, "/cfg", h.ConfigHome)

	s := notes("/home/ada")
	m, err := servicekit.New(s, nil)
	require.NoError(t, err)
	assert.Contains(t, m.UnitPath(), s.Name)

	t.Setenv("HOME", "")
	_, err = servicekit.New(s, nil)
	require.Error(t, err)
}
