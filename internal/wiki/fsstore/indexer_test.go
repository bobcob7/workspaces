package fsstore

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/wiki/search"
)

// searchPaths runs query in store and returns the paths of the hits.
func searchPaths(t *testing.T, store *Store, query string) []string {
	t.Helper()
	node, err := search.Parse(query)
	require.NoError(t, err)
	result, err := store.Search(t.Context(), node, search.Options{})
	require.NoError(t, err)
	paths := []string{}
	for i := range result.Hits {
		paths = append(paths, result.Hits[i].Summary.Path)
	}
	return paths
}

func TestStore_Index(t *testing.T) {
	t.Parallel()
	t.Run("sees a page file edited by hand", func(t *testing.T) {
		store := newTestStore(t, Options{})
		putNew(t, store, "a", "one")
		assert.Equal(t, []string{"a"}, searchPaths(t, store, "one"))
		file := filepath.Join(store.pageDir, "a.md")
		data, err := os.ReadFile(file)
		require.NoError(t, err)
		edited := strings.Replace(string(data), "one", "two words here", 1)
		require.NoError(t, os.WriteFile(file, []byte(edited), 0o600))
		assert.Equal(t, []string{"a"}, searchPaths(t, store, "words"))
		assert.Empty(t, searchPaths(t, store, "one"))
	})
	t.Run("drops a page whose file is removed", func(t *testing.T) {
		store := newTestStore(t, Options{})
		putNew(t, store, "a", "one")
		putNew(t, store, "b", "two")
		_, _, err := store.Index(t.Context())
		require.NoError(t, err)
		require.NoError(t, os.Remove(filepath.Join(store.pageDir, "a.md")))
		table, err := store.Table(t.Context())
		require.NoError(t, err)
		_, found := table.ByPath("a")
		assert.False(t, found)
		_, found = table.ByPath("b")
		assert.True(t, found)
	})
	t.Run("rebuilds a corrupt index with no error", func(t *testing.T) {
		store := newTestStore(t, Options{})
		putNew(t, store, "a", "one")
		_, _, err := store.Index(t.Context())
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(store.metaDir, indexName), []byte("not gob"), 0o600))
		assert.Equal(t, []string{"a"}, searchPaths(t, store, "one"))
	})
	t.Run("a second store on the same directories reads the saved index", func(t *testing.T) {
		store := newTestStore(t, Options{})
		putNew(t, store, "a", "one")
		_, _, err := store.Index(t.Context())
		require.NoError(t, err)
		require.FileExists(t, filepath.Join(store.metaDir, indexName))
		second, err := Open(store.Scope(), store.pageDir, store.metaDir, Options{})
		require.NoError(t, err)
		assert.Len(t, liveDocs(second.loadIndex()), 1)
	})
	t.Run("keeps the index unchanged when no file changed", func(t *testing.T) {
		store := newTestStore(t, Options{})
		putNew(t, store, "a", "one")
		ix, _, err := store.Index(t.Context())
		require.NoError(t, err)
		assert.False(t, refreshIndex(ix, mustScan(t, store)))
	})
}

func mustScan(t *testing.T, store *Store) []scanned {
	t.Helper()
	pages, _, err := store.scan(t.Context())
	require.NoError(t, err)
	return pages
}

func TestStore_Search(t *testing.T) {
	t.Parallel()
	t.Run("matches words in the body", func(t *testing.T) {
		store := newTestStore(t, Options{})
		putNew(t, store, "a", "alpha beta")
		putNew(t, store, "b", "gamma")
		assert.Equal(t, []string{"a"}, searchPaths(t, store, "alpha"))
	})
	t.Run("is:orphan finds pages no page links to", func(t *testing.T) {
		store := newTestStore(t, Options{})
		putNew(t, store, "a", "plain")
		putNew(t, store, "b", "see [[a]]")
		assert.Equal(t, []string{"b"}, searchPaths(t, store, "is:orphan"))
	})
	t.Run("is:orphan leaves out the index page", func(t *testing.T) {
		store := newTestStore(t, Options{})
		putNew(t, store, "index", "home")
		putNew(t, store, "a", "plain")
		assert.Equal(t, []string{"a"}, searchPaths(t, store, "is:orphan"))
	})
	t.Run("is:broken finds pages with a broken link", func(t *testing.T) {
		store := newTestStore(t, Options{})
		putNew(t, store, "a", "see [[missing]]")
		putNew(t, store, "b", "plain")
		assert.Equal(t, []string{"a"}, searchPaths(t, store, "is:broken"))
	})
	t.Run("keeps the link facts the caller supplies", func(t *testing.T) {
		store := newTestStore(t, Options{})
		a := putNew(t, store, "a", "plain")
		putNew(t, store, "b", "see [[a]]")
		node, err := search.Parse("is:orphan")
		require.NoError(t, err)
		facts := linkFacts{orphans: map[string]bool{a.ID: true}}
		result, err := store.Search(t.Context(), node, search.Options{Graph: facts})
		require.NoError(t, err)
		require.Len(t, result.Hits, 1)
		assert.Equal(t, "a", result.Hits[0].Summary.Path)
	})
	t.Run("returns the scan warnings", func(t *testing.T) {
		store := newTestStore(t, Options{})
		putNew(t, store, "a", "one")
		require.NoError(t, os.WriteFile(filepath.Join(store.pageDir, "bad.md"), []byte("---\n: :\n---\n"), 0o600))
		node, err := search.Parse("one")
		require.NoError(t, err)
		result, err := store.Search(t.Context(), node, search.Options{})
		require.NoError(t, err)
		assert.NotEmpty(t, result.Warnings)
	})
}
