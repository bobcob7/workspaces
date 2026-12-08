package claudehost

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWriteInFlight(t *testing.T) {
	t.Parallel()
	t.Run("writes a 0600 file that ReadInFlight returns", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		since := time.Date(2026, 12, 6, 1, 2, 3, 0, time.UTC)
		require.NoError(t, WriteInFlight(dir, InFlight{Step: 3, Since: since}))
		info, err := os.Stat(filepath.Join(dir, "inflight.json"))
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
		got, err := ReadInFlight(dir)
		require.NoError(t, err)
		require.NotNil(t, got)
		assert.Equal(t, 3, got.Step)
		assert.True(t, since.Equal(got.Since))
	})
	t.Run("holds only the step and the time", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		require.NoError(t, WriteInFlight(dir, InFlight{Step: 1, Since: time.Unix(0, 0).UTC()}))
		data, err := os.ReadFile(filepath.Join(dir, "inflight.json"))
		require.NoError(t, err)
		assert.JSONEq(t, `{"step":1,"since":"1970-01-01T00:00:00Z"}`, string(data))
	})
	t.Run("an unwritable directory is an error", func(t *testing.T) {
		t.Parallel()
		require.Error(t, WriteInFlight(filepath.Join(t.TempDir(), "missing"), InFlight{}))
	})
}

func TestReadInFlight(t *testing.T) {
	t.Parallel()
	t.Run("is nil, nil when absent", func(t *testing.T) {
		t.Parallel()
		got, err := ReadInFlight(t.TempDir())
		require.NoError(t, err)
		assert.Nil(t, got)
	})
	t.Run("a corrupt file is an error", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "inflight.json"), []byte("{"), 0o600))
		_, err := ReadInFlight(dir)
		require.Error(t, err)
	})
}

func TestClearInFlight(t *testing.T) {
	t.Parallel()
	t.Run("removes the marker", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		require.NoError(t, WriteInFlight(dir, InFlight{Step: 1}))
		require.NoError(t, ClearInFlight(dir))
		got, err := ReadInFlight(dir)
		require.NoError(t, err)
		assert.Nil(t, got)
	})
	t.Run("an absent marker is fine", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, ClearInFlight(t.TempDir()))
	})
}

func TestInFlight_message(t *testing.T) {
	t.Parallel()
	t.Run("a marker with a message round-trips and holds no text", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		require.NoError(t, WriteInFlight(dir, InFlight{Step: 2, Since: time.Unix(0, 0).UTC(), Message: "m-abc"}))
		data, err := os.ReadFile(filepath.Join(dir, "inflight.json"))
		require.NoError(t, err)
		assert.JSONEq(t, `{"step":2,"since":"1970-01-01T00:00:00Z","message":"m-abc"}`, string(data))
		got, err := ReadInFlight(dir)
		require.NoError(t, err)
		assert.Equal(t, "m-abc", got.Message)
	})
	t.Run("an old marker with no message still decodes", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "inflight.json"), []byte(`{"step":4,"since":"1970-01-01T00:00:00Z"}`), 0o600))
		got, err := ReadInFlight(dir)
		require.NoError(t, err)
		require.NotNil(t, got)
		assert.Equal(t, 4, got.Step)
		assert.Empty(t, got.Message)
	})
}
