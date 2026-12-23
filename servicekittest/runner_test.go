package servicekittest_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	servicekit "github.com/lowaa/go-service-kit"
	"github.com/lowaa/go-service-kit/servicekittest"
)

func TestRunner(t *testing.T) {
	t.Parallel()
	r := servicekittest.NewRunner()
	_, err := r.Run(t.Context(), "a", "b")
	require.ErrorContains(t, err, `no answer for "a b"`)
	r.Answer("a b", &servicekit.Result{Stdout: "x"})
	res, err := r.Run(t.Context(), "a", "b")
	require.NoError(t, err)
	assert.Equal(t, "x", res.Stdout)
	broken := errors.New("broken")
	r.Fail("a b", broken)
	_, err = r.Run(t.Context(), "a", "b")
	require.ErrorIs(t, err, broken)
	assert.Equal(t, []string{"a b", "a b", "a b"}, r.Calls())
	r.Reset()
	assert.Empty(t, r.Calls())
}

func TestRunnerAnswersInTurn(t *testing.T) {
	t.Parallel()
	r := servicekittest.NewRunner()
	r.AnswerSequence("a", &servicekit.Result{Stdout: "1"}, &servicekit.Result{Stdout: "2"})
	for _, want := range []string{"1", "2", "2"} {
		res, err := r.Run(t.Context(), "a")
		require.NoError(t, err)
		assert.Equal(t, want, res.Stdout)
	}
	assert.Panics(t, func() { r.AnswerSequence("a") })
}

func TestHealthyRunnerFollowsTheLaunchdJob(t *testing.T) {
	t.Parallel()
	svc := &servicekit.Service{Launchd: servicekit.Launchd{Label: "com.example.x"}}
	r := servicekittest.NewHealthyRunner(svc, &servicekit.Host{OS: servicekit.Darwin, UID: 501})
	loaded := func() int {
		res, err := r.Run(t.Context(), "launchctl", "print", "gui/501/com.example.x")
		require.NoError(t, err)
		return res.ExitCode
	}
	run := func(args ...string) {
		_, err := r.Run(t.Context(), "launchctl", args...)
		require.NoError(t, err)
	}
	assert.Zero(t, loaded())
	run("bootout", "gui/501/com.example.x")
	assert.Equal(t, 113, loaded())
	run("bootstrap", "gui/501", "/x.plist")
	assert.Zero(t, loaded())

	// A failed bootout leaves it loaded, and the test's own answer wins.
	r.Answer("launchctl bootout gui/501/com.example.x", &servicekit.Result{ExitCode: 5})
	run("bootout", "gui/501/com.example.x")
	assert.Zero(t, loaded())
	r.Answer("launchctl print gui/501/com.example.x", &servicekit.Result{ExitCode: 113})
	run("bootstrap", "gui/501", "/x.plist")
	assert.Equal(t, 113, loaded())
}
