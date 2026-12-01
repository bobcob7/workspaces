package wiki

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExistsError_Is(t *testing.T) {
	t.Run("matches ErrExists through wrapping", func(t *testing.T) {
		err := fmt.Errorf("creating: %w", &ExistsError{ID: "wp-0123456789ab"})
		require.ErrorIs(t, err, ErrExists)
		require.NotErrorIs(t, err, ErrConflict)
	})
	t.Run("is found by errors.As", func(t *testing.T) {
		var target *ExistsError
		require.ErrorAs(t, &ExistsError{ID: "wp-0123456789ab"}, &target)
		assert.Equal(t, "wp-0123456789ab", target.ID)
	})
}

func TestConflictError_Is(t *testing.T) {
	t.Run("matches ErrConflict and not ErrExists", func(t *testing.T) {
		err := fmt.Errorf("writing: %w", &ConflictError{ETag: "sha256:x", Reason: "etag"})
		require.ErrorIs(t, err, ErrConflict)
		require.NotErrorIs(t, err, ErrExists)
	})
}

func TestForbiddenError_Is(t *testing.T) {
	t.Run("matches ErrForbidden", func(t *testing.T) {
		err := fmt.Errorf("reading: %w", &ForbiddenError{Reason: "scope"})
		require.ErrorIs(t, err, ErrForbidden)
		require.NotErrorIs(t, err, ErrUnreachable)
	})
}

func TestUnreachableError_Is(t *testing.T) {
	t.Run("matches ErrUnreachable", func(t *testing.T) {
		err := fmt.Errorf("dialing: %w", &UnreachableError{Reason: "timeout", Endpoint: "https://x"})
		require.ErrorIs(t, err, ErrUnreachable)
		require.NotErrorIs(t, err, ErrForbidden)
	})
	t.Run("unwraps to the underlying error", func(t *testing.T) {
		cause := errors.New("connection refused")
		err := &UnreachableError{Reason: "dial", Err: cause}
		require.ErrorIs(t, err, cause)
		assert.Equal(t, cause, err.Unwrap())
	})
}
