package atomicfile

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// recorder logs the order of the steps the helper takes.
type recorder struct {
	steps   []string
	dirFail error
}

func (r *recorder) ops() Ops {
	return Ops{
		SyncFile: func(f *os.File) error {
			r.steps = append(r.steps, "sync-file")
			return f.Sync()
		},
		Rename: func(from, to string) error {
			r.steps = append(r.steps, "rename")
			return os.Rename(from, to)
		},
		SyncDir: func(dir string) error {
			r.steps = append(r.steps, "sync-dir:"+filepath.Base(dir))
			return r.dirFail
		},
	}
}

func TestWriteOps(t *testing.T) {
	t.Run("syncs the file before the rename and the directory after", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "out.json")
		r := &recorder{}
		require.NoError(t, WriteOps(dir, path, []byte("hello"), 0o600, r.ops()))
		assert.Equal(t, []string{"sync-file", "rename", "sync-dir:" + filepath.Base(dir)}, r.steps)
		got, err := os.ReadFile(path)
		require.NoError(t, err)
		assert.Equal(t, "hello", string(got))
	})
	t.Run("a failed file sync leaves the old file and no temp file", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "out.json")
		require.NoError(t, os.WriteFile(path, []byte("old"), 0o600))
		ops := Ops{SyncFile: func(*os.File) error { return errors.New("disk") }}
		require.Error(t, WriteOps(dir, path, []byte("new"), 0o600, ops))
		got, _ := os.ReadFile(path)
		assert.Equal(t, "old", string(got))
		entries, _ := os.ReadDir(dir)
		assert.Len(t, entries, 1)
	})
	t.Run("a failed directory sync is not an error", func(t *testing.T) {
		dir := t.TempDir()
		r := &recorder{dirFail: errors.New("nope")}
		require.NoError(t, WriteOps(dir, filepath.Join(dir, "f"), []byte("x"), 0o600, r.ops()))
	})
}

func TestWrite(t *testing.T) {
	t.Run("replaces an existing file", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "f")
		require.NoError(t, Write(path, []byte("old"), 0o600))
		require.NoError(t, Write(path, []byte("new"), 0o600))
		got, err := os.ReadFile(path)
		require.NoError(t, err)
		assert.Equal(t, "new", string(got))
	})
	t.Run("fails in a missing directory", func(t *testing.T) {
		assert.Error(t, Write(filepath.Join(t.TempDir(), "no", "f"), []byte("x"), 0o600))
	})
}
