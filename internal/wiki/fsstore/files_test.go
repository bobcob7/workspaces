package fsstore

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/wiki"
)

func TestStore_writeFileAtomic(t *testing.T) {
	t.Parallel()
	t.Run("replaces the file and leaves no temp file behind", func(t *testing.T) {
		store := newTestStore(t, Options{})
		require.NoError(t, store.writeFileAtomic(mustRoot(t, store), "a.md", []byte("one")))
		require.NoError(t, store.writeFileAtomic(mustRoot(t, store), "a.md", []byte("two")))
		data, err := os.ReadFile(filepath.Join(store.pageDir, "a.md"))
		require.NoError(t, err)
		assert.Equal(t, "two", string(data))
		entries, err := os.ReadDir(store.pageDir)
		require.NoError(t, err)
		assert.Len(t, entries, 1)
	})
	t.Run("writes files 0600 by default", func(t *testing.T) {
		store := newTestStore(t, Options{})
		require.NoError(t, store.writeFileAtomic(mustRoot(t, store), "a.md", []byte("one")))
		info, err := os.Stat(filepath.Join(store.pageDir, "a.md"))
		require.NoError(t, err)
		assert.Equal(t, fs.FileMode(0o600), info.Mode().Perm())
	})
}

func mustRoot(t *testing.T, store *Store) *os.Root {
	t.Helper()
	root, err := store.openRoot(true)
	require.NoError(t, err)
	t.Cleanup(func() { closeRoot(root) })
	return root
}

func TestRefuseSymlinks(t *testing.T) {
	t.Parallel()
	t.Run("accepts names whose directories do not exist yet", func(t *testing.T) {
		store := newTestStore(t, Options{})
		require.NoError(t, os.MkdirAll(store.pageDir, 0o700))
		assert.NoError(t, refuseSymlinks(mustRoot(t, store), "new/dir/a.md"))
	})
	t.Run("refuses a name whose directory is a symlink", func(t *testing.T) {
		store := newTestStore(t, Options{})
		require.NoError(t, os.MkdirAll(store.pageDir, 0o700))
		require.NoError(t, os.Symlink(t.TempDir(), filepath.Join(store.pageDir, "link")))
		assert.ErrorIs(t, refuseSymlinks(mustRoot(t, store), "link/a.md"), wiki.ErrInvalid)
	})
}

func TestAliasesAfterMove(t *testing.T) {
	t.Parallel()
	t.Run("adds the old path and removes the new one", func(t *testing.T) {
		assert.Equal(t, []string{"b", "a"}, aliasesAfterMove([]string{"b", "c"}, "a", "c"))
	})
	t.Run("drops the oldest alias past MaxAliases", func(t *testing.T) {
		full := make([]string, wiki.MaxAliases)
		for i := range full {
			full[i] = "old" + string(rune('a'+i%26))
		}
		next := aliasesAfterMove(full, "fresh", "elsewhere")
		assert.Len(t, next, wiki.MaxAliases)
		assert.Equal(t, full[1], next[0])
		assert.Equal(t, "fresh", next[wiki.MaxAliases-1])
	})
}

func TestCheckBaseETag(t *testing.T) {
	t.Parallel()
	t.Run("passes an empty base, which means no check", func(t *testing.T) {
		assert.NoError(t, checkBaseETag("", "sha256:now"))
	})
	t.Run("passes a base that matches", func(t *testing.T) {
		assert.NoError(t, checkBaseETag("sha256:now", "sha256:now"))
	})
	t.Run("conflicts on a base that differs, with the current etag", func(t *testing.T) {
		err := checkBaseETag("sha256:old", "sha256:now")
		require.ErrorIs(t, err, wiki.ErrConflict)
		var conflict *wiki.ConflictError
		require.ErrorAs(t, err, &conflict)
		assert.Equal(t, "sha256:now", conflict.ETag)
	})
}
