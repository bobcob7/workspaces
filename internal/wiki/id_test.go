package wiki

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewID(t *testing.T) {
	t.Run("formats six random bytes as wp- and 12 hex digits", func(t *testing.T) {
		id, err := NewID(bytes.NewReader([]byte{0x0f, 0xa1, 0x00, 0x12, 0xab, 0xff}))
		require.NoError(t, err)
		assert.Equal(t, "wp-0fa10012abff", id)
		assert.True(t, ValidID(id))
	})
	t.Run("fails on a short reader", func(t *testing.T) {
		_, err := NewID(bytes.NewReader([]byte{1, 2, 3, 4, 5}))
		assert.Error(t, err)
	})
}

func TestValidID(t *testing.T) {
	cases := map[string]bool{
		"wp-0123456789ab":  true,
		"wp-0123456789AB":  false,
		"wp-0123456789a":   false,
		"wp-0123456789abc": false,
		"art-0123456789ab": false,
		"":                 false,
	}
	for id, want := range cases {
		t.Run(id, func(t *testing.T) {
			assert.Equal(t, want, ValidID(id))
		})
	}
}

func TestProvisionalID(t *testing.T) {
	t.Run("is the first 12 hex digits of SHA-256 over scope, newline and path", func(t *testing.T) {
		sum := sha256.Sum256([]byte("local\nnotes/a"))
		want := "wp-" + hex.EncodeToString(sum[:6])
		got := ProvisionalID(Scope{Kind: KindLocal}, "notes/a")
		assert.Equal(t, want, got)
		assert.True(t, ValidID(got))
	})
	t.Run("differs by scope and by path", func(t *testing.T) {
		base := ProvisionalID(Scope{Kind: KindLocal}, "notes/a")
		assert.NotEqual(t, base, ProvisionalID(Scope{Kind: KindGlobal}, "notes/a"))
		assert.NotEqual(t, base, ProvisionalID(Scope{Kind: KindLocal}, "notes/b"))
	})
}
