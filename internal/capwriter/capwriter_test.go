package capwriter

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWriter(t *testing.T) {
	t.Parallel()
	t.Run("exactly the limit is not an overflow", func(t *testing.T) {
		t.Parallel()
		calls := 0
		w := New(4, func() { calls++ })
		n, err := w.Write([]byte("abcd"))
		assert.Equal(t, 4, n)
		require.NoError(t, err)
		assert.False(t, w.Overflowed())
		assert.Equal(t, 0, calls)
		assert.Equal(t, "abcd", string(w.Bytes()))
	})
	t.Run("excess is dropped, reported written and signalled once", func(t *testing.T) {
		t.Parallel()
		calls := 0
		w := New(4, func() { calls++ })
		n, err := w.Write([]byte("abcdef"))
		assert.Equal(t, 6, n)
		require.NoError(t, err)
		n, err = w.Write([]byte("gh"))
		assert.Equal(t, 2, n)
		require.NoError(t, err)
		assert.True(t, w.Overflowed())
		assert.Equal(t, 1, calls)
		assert.Equal(t, "abcd", string(w.Bytes()))
	})
	t.Run("a nil callback is fine", func(t *testing.T) {
		t.Parallel()
		w := New(1, nil)
		_, _ = w.Write([]byte("xy"))
		assert.True(t, w.Overflowed())
	})
}
