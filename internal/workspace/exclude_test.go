package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWriteExclude(t *testing.T) {
	t.Parallel()
	read := func(t *testing.T, dir string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(dir, ".git", "info", "exclude"))
		require.NoError(t, err)
		return string(data)
	}
	want := excludeComment + "\n" + strings.Join(WSExcludes, "\n") + "\n"
	t.Run("a missing file", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(dir, ".git", "info"), 0o750))
		require.NoError(t, writeExclude(dir))
		assert.Equal(t, want, read(t, dir))
		info, err := os.Stat(filepath.Join(dir, ".git", "info", "exclude"))
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o644), info.Mode().Perm())
	})
	t.Run("a missing info directory", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(dir, ".git"), 0o750))
		require.NoError(t, writeExclude(dir))
		assert.Equal(t, want, read(t, dir))
	})
	t.Run("an existing file without a trailing newline", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, ".git", "info", "exclude"), "*.log")
		require.NoError(t, writeExclude(dir))
		assert.Equal(t, "*.log\n"+want, read(t, dir))
	})
	t.Run("a second call adds nothing", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(dir, ".git"), 0o750))
		require.NoError(t, writeExclude(dir))
		require.NoError(t, writeExclude(dir))
		assert.Equal(t, want, read(t, dir))
	})
	t.Run("a line already present isn't repeated", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, ".git", "info", "exclude"), "/.ws-wiki/\n")
		require.NoError(t, writeExclude(dir))
		got := read(t, dir)
		assert.Equal(t, 1, strings.Count(got, "/.ws-wiki/\n"))
		for _, line := range WSExcludes {
			assert.Contains(t, got, line+"\n")
		}
	})
	t.Run("a CRLF file isn't given its entries twice", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		crlf := strings.ReplaceAll(want, "\n", "\r\n")
		writeFile(t, filepath.Join(dir, ".git", "info", "exclude"), crlf)
		require.NoError(t, writeExclude(dir))
		assert.Equal(t, crlf, read(t, dir))
	})
	t.Run("only the missing line is appended, once, in order", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		head := excludeComment + "\n" + WSExcludes[0] + "\n" + WSExcludes[2] + "\n"
		writeFile(t, filepath.Join(dir, ".git", "info", "exclude"), head)
		require.NoError(t, writeExclude(dir))
		assert.Equal(t, head+WSExcludes[1]+"\n"+WSExcludes[3]+"\n", read(t, dir))
	})
}
