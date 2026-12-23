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
