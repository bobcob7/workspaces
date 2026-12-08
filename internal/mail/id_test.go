package mail

import (
	"bytes"
	"errors"
	"io"
	"regexp"
	"sort"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var idPattern = regexp.MustCompile(`^m-[0-7][0-9A-HJKMNP-TV-Z]{25}$`)

func TestNewID(t *testing.T) {
	t.Run("has the m- prefix and 26 Crockford characters", func(t *testing.T) {
		id, err := NewID(time.UnixMilli(1_700_000_000_000), bytes.NewReader(make([]byte, 10)))
		require.NoError(t, err)
		assert.Regexp(t, idPattern, id)
	})

	t.Run("encodes 48 bits of milliseconds then the random bits", func(t *testing.T) {
		// ms = 0, rnd = 0 gives all zeros.
		id, err := NewID(time.UnixMilli(0), bytes.NewReader(make([]byte, 10)))
		require.NoError(t, err)
		assert.Equal(t, "m-"+strings.Repeat("0", 26), id)
		// The lowest random bit sets only the last character.
		rnd := make([]byte, 10)
		rnd[9] = 1
		id, err = NewID(time.UnixMilli(0), bytes.NewReader(rnd))
		require.NoError(t, err)
		assert.Equal(t, "m-"+strings.Repeat("0", 25)+"1", id)
		// The lowest millisecond bit lands 80 bits up: character 26-16 = 10th from the end.
		id, err = NewID(time.UnixMilli(1), bytes.NewReader(make([]byte, 10)))
		require.NoError(t, err)
		assert.Equal(t, "m-"+strings.Repeat("0", 9)+"1"+strings.Repeat("0", 16), id)
		// All ones: 128 bits give a leading 3 after the two spare zero bits.
		id, err = NewID(time.UnixMilli(1<<48-1), bytes.NewReader(bytes.Repeat([]byte{0xff}, 10)))
		require.NoError(t, err)
		assert.Equal(t, "m-7"+strings.Repeat("Z", 25), id)
	})

	t.Run("sorts by time", func(t *testing.T) {
		base := time.UnixMilli(1_700_000_000_000)
		var ids []string
		for i := range 50 {
			id, err := NewID(base.Add(time.Duration(i)*time.Millisecond), bytes.NewReader(bytes.Repeat([]byte{byte(255 - i)}, 10)))
			require.NoError(t, err)
			ids = append(ids, id)
		}
		assert.True(t, sort.StringsAreSorted(ids))
	})

	t.Run("is unique across 10000 ids from real randomness", func(t *testing.T) {
		seen := make(map[string]bool, 10000)
		now := time.UnixMilli(1_700_000_000_000)
		for range 10000 {
			id, err := NewID(now, cryptoReader{})
			require.NoError(t, err)
			require.False(t, seen[id], "duplicate id %s", id)
			seen[id] = true
		}
	})

	t.Run("refuses a time that does not fit 48 bits", func(t *testing.T) {
		_, err := NewID(time.UnixMilli(1<<48), bytes.NewReader(make([]byte, 10)))
		require.Error(t, err)
		_, err = NewID(time.UnixMilli(-1), bytes.NewReader(make([]byte, 10)))
		require.Error(t, err)
	})

	t.Run("wraps a failing reader", func(t *testing.T) {
		boom := errors.New("boom")
		_, err := NewID(time.UnixMilli(1), iotest.ErrReader(boom))
		require.ErrorIs(t, err, boom)
		_, err = NewID(time.UnixMilli(1), bytes.NewReader(make([]byte, 9)))
		require.ErrorIs(t, err, io.ErrUnexpectedEOF)
	})
}

func TestUUIDFor(t *testing.T) {
	uuidPattern := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-8[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

	t.Run("is a version 8 variant 10 uuid", func(t *testing.T) {
		assert.Regexp(t, uuidPattern, UUIDFor("m-01JFA2C7XK3M9V0T8R4Q6W2B1D"))
	})

	t.Run("is stable per id and differs between ids", func(t *testing.T) {
		a := UUIDFor("m-A")
		assert.Equal(t, a, UUIDFor("m-A"))
		assert.NotEqual(t, a, UUIDFor("m-B"))
	})

	t.Run("is derived from the SHA-256 of the id", func(t *testing.T) {
		// Pinned: the first 16 bytes of sha256("m-A") with the version and variant bits set.
		assert.Equal(t, "437605f3-8837-8949-8f00-19afb1053eeb", UUIDFor("m-A"))
	})
}
