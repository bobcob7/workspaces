package fsstore

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testPageID = "wp-0123456789ab"

func TestTrashTime(t *testing.T) {
	t.Parallel()
	t.Run("reads back the time a trash name records", func(t *testing.T) {
		when, ok := trashTime(trashName(testPageID, testTime))
		assert.True(t, ok)
		assert.Equal(t, testTime, when)
	})
	t.Run("refuses names trashName did not write", func(t *testing.T) {
		for _, name := range []string{"plain.md", testPageID + ".md", testPageID + "-notatime.md", testPageID + "-20261130T120000Z.txt"} {
			_, ok := trashTime(name)
			assert.False(t, ok, name)
		}
	})
}

func TestStore_trashPage(t *testing.T) {
	t.Parallel()
	t.Run("keeps both copies when one id is deleted twice", func(t *testing.T) {
		now := testTime
		store := newTestStore(t, Options{TrashDays: DefaultTrashDays, Now: func() time.Time { return now }})
		require.NoError(t, os.MkdirAll(store.pageDir, 0o700))
		writeAgain := func() {
			require.NoError(t, os.WriteFile(filepath.Join(store.pageDir, "again.md"), []byte("---\nid: "+testPageID+"\n---\nx\n"), 0o600))
		}
		writeAgain()
		first, err := store.Delete(t.Context(), testPageID, "")
		require.NoError(t, err)
		writeAgain()
		now = now.Add(time.Second)
		second, err := store.Delete(t.Context(), testPageID, "")
		require.NoError(t, err)
		assert.NotEqual(t, first.Trash, second.Trash)
		for _, trash := range []string{first.Trash, second.Trash} {
			_, err := os.Stat(trash)
			assert.NoError(t, err)
		}
	})
	t.Run("writes the trash file under the metadata directory's trash folder", func(t *testing.T) {
		store := newTestStore(t, Options{TrashDays: DefaultTrashDays})
		page := putNew(t, store, "a", "one")
		result, err := store.Delete(t.Context(), page.ID, "")
		require.NoError(t, err)
		assert.Equal(t, filepath.Join(store.metaDir, trashDir, fmt.Sprintf("%s-20261130T120000Z.md", page.ID)), result.Trash)
	})
}

func TestStore_pruneTrash(t *testing.T) {
	t.Parallel()
	t.Run("removes trash older than TrashDays and keeps the rest", func(t *testing.T) {
		store := newTestStore(t, Options{TrashDays: DefaultTrashDays})
		trash := filepath.Join(store.metaDir, trashDir)
		old := trashName(testPageID, testTime.Add(-31*24*time.Hour))
		recent := trashName("wp-aaaaaaaaaaaa", testTime.Add(-29*24*time.Hour))
		writeFile(t, trash, old, "x")
		writeFile(t, trash, recent, "x")
		writeFile(t, trash, "notes.md", "x")
		require.NoError(t, store.pruneTrash(testTime))
		_, err := os.Stat(filepath.Join(trash, old))
		assert.ErrorIs(t, err, fs.ErrNotExist)
		_, err = os.Stat(filepath.Join(trash, recent))
		assert.NoError(t, err)
		_, err = os.Stat(filepath.Join(trash, "notes.md"))
		assert.NoError(t, err)
	})
	t.Run("removes nothing when TrashDays is zero", func(t *testing.T) {
		store := newTestStore(t, Options{})
		trash := filepath.Join(store.metaDir, trashDir)
		old := trashName(testPageID, testTime.Add(-400*24*time.Hour))
		writeFile(t, trash, old, "x")
		require.NoError(t, store.pruneTrash(testTime))
		_, err := os.Stat(filepath.Join(trash, old))
		assert.NoError(t, err)
	})
	t.Run("is a no-op when there is no trash folder", func(t *testing.T) {
		store := newTestStore(t, Options{TrashDays: DefaultTrashDays})
		assert.NoError(t, store.pruneTrash(testTime))
	})
	t.Run("runs on each write", func(t *testing.T) {
		store := newTestStore(t, Options{TrashDays: DefaultTrashDays})
		old := trashName(testPageID, testTime.Add(-31*24*time.Hour))
		writeFile(t, filepath.Join(store.metaDir, trashDir), old, "x")
		putNew(t, store, "a", "one")
		_, err := os.Stat(filepath.Join(store.metaDir, trashDir, old))
		assert.ErrorIs(t, err, fs.ErrNotExist)
	})
}
