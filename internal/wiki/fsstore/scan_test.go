package fsstore

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/wiki"
)

func TestStore_scan(t *testing.T) {
	t.Parallel()
	t.Run("lists a hand-written file with a provisional id", func(t *testing.T) {
		store := newTestStore(t, Options{})
		writeFile(t, store.pageDir, "hand.md", "# Hand written\n\nBody.\n")
		pages, warnings, err := store.scan(t.Context())
		require.NoError(t, err)
		assert.Empty(t, warnings)
		require.Len(t, pages, 1)
		assert.Equal(t, wiki.ProvisionalID(store.scope, "hand"), pages[0].page.ID)
		assert.True(t, pages[0].page.IDProvisional)
		assert.Equal(t, "Hand written", pages[0].page.Title)
	})
	t.Run("skips symlinks with a warning and never reads their targets", func(t *testing.T) {
		store := newTestStore(t, Options{})
		outside := t.TempDir()
		writeFile(t, outside, "secret.md", "outside")
		require.NoError(t, os.MkdirAll(store.pageDir, 0o700))
		require.NoError(t, os.Symlink(filepath.Join(outside, "secret.md"), filepath.Join(store.pageDir, "link.md")))
		require.NoError(t, os.Symlink(outside, filepath.Join(store.pageDir, "outdir")))
		require.NoError(t, os.MkdirAll(filepath.Join(store.pageDir, "real"), 0o700))
		writeFile(t, store.pageDir, "real/inside.md", "inside")
		require.NoError(t, os.Symlink(filepath.Join(store.pageDir, "real"), filepath.Join(store.pageDir, "indir")))
		pages, warnings, err := store.scan(t.Context())
		require.NoError(t, err)
		require.Len(t, pages, 1)
		assert.Equal(t, "real/inside", pages[0].page.Path)
		assert.Contains(t, warnings, "link.md: symlink skipped")
		assert.Contains(t, warnings, "outdir: symlink skipped")
		assert.Contains(t, warnings, "indir: symlink skipped")
	})
	t.Run("ignores dot files, temp files and non-Markdown files", func(t *testing.T) {
		store := newTestStore(t, Options{})
		writeFile(t, store.pageDir, ".hidden.md", "x")
		writeFile(t, store.pageDir, ".tmp-abc.md", "x")
		writeFile(t, store.pageDir, "note.txt", "x")
		pages, warnings, err := store.scan(t.Context())
		require.NoError(t, err)
		assert.Empty(t, pages)
		assert.Empty(t, warnings)
	})
	t.Run("warns and ignores files deeper than eight directories", func(t *testing.T) {
		store := newTestStore(t, Options{})
		deep := filepath.Join("d1", "d2", "d3", "d4", "d5", "d6", "d7", "d8", "d9")
		writeFile(t, store.pageDir, filepath.Join(deep, "x.md"), "x")
		pages, warnings, err := store.scan(t.Context())
		require.NoError(t, err)
		assert.Empty(t, pages)
		require.Len(t, warnings, 1)
		assert.True(t, strings.HasSuffix(warnings[0], "d9: deeper than 8 directories, ignored"), warnings[0])
	})
	t.Run("gives a later page a provisional id when an earlier page has its id", func(t *testing.T) {
		store := newTestStore(t, Options{})
		writeFile(t, store.pageDir, "a.md", "---\nid: wp-aaaaaaaaaaaa\n---\nA\n")
		writeFile(t, store.pageDir, "b.md", "---\nid: wp-aaaaaaaaaaaa\n---\nB\n")
		pages, warnings, err := store.scan(t.Context())
		require.NoError(t, err)
		require.Len(t, pages, 2)
		assert.Equal(t, "wp-aaaaaaaaaaaa", pages[0].page.ID)
		assert.Equal(t, wiki.ProvisionalID(store.scope, "b"), pages[1].page.ID)
		assert.True(t, pages[1].page.IDProvisional)
		assert.Equal(t, []string{"b: id wp-aaaaaaaaaaaa is also used by a"}, warnings)
	})
	t.Run("skips a file that breaks the page rules with a warning", func(t *testing.T) {
		store := newTestStore(t, Options{})
		writeFile(t, store.pageDir, "bad.md", "---\nid: nope\n---\nbody\n")
		writeFile(t, store.pageDir, "Upper.md", "body\n")
		pages, warnings, err := store.scan(t.Context())
		require.NoError(t, err)
		assert.Empty(t, pages)
		assert.Len(t, warnings, 2)
	})
	t.Run("is empty for a page directory that does not exist", func(t *testing.T) {
		store := newTestStore(t, Options{})
		pages, warnings, err := store.scan(t.Context())
		require.NoError(t, err)
		assert.Empty(t, pages)
		assert.Empty(t, warnings)
	})
	t.Run("stops at MaxPages with a warning", func(t *testing.T) {
		store := newTestStore(t, Options{})
		writePlainPages(t, store.pageDir, wiki.MaxPages+1)
		pages, warnings, err := store.scan(t.Context())
		require.NoError(t, err)
		assert.Len(t, pages, wiki.MaxPages)
		assert.Equal(t, []string{fmt.Sprintf("scan stopped at %d pages", wiki.MaxPages)}, warnings)
	})
}

// writeFile writes content to rel under dir, making its directories.
func writeFile(t *testing.T, dir, rel, content string) {
	t.Helper()
	full := filepath.Join(dir, rel)
	require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o700))
	require.NoError(t, os.WriteFile(full, []byte(content), 0o600))
}
