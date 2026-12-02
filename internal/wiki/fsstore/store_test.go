package fsstore

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/lockfile"
	"github.com/bobcob7/workspaces/internal/wiki"
)

var testTime = time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)

// testIDs is a random source whose ids are wp-010101010101, wp-020202020202 and so on.
func testIDs() *bytes.Reader {
	buf := make([]byte, 6*200)
	for i := range buf {
		buf[i] = byte(i/6 + 1)
	}
	return bytes.NewReader(buf)
}

// newTestStore opens a local-scope store in a fresh directory with a fixed
// random source and clock, unless opts sets them.
func newTestStore(t *testing.T, opts Options) *Store {
	t.Helper()
	base := t.TempDir()
	if opts.Random == nil {
		opts.Random = testIDs()
	}
	if opts.Now == nil {
		opts.Now = func() time.Time { return testTime }
	}
	store, err := Open(wiki.Scope{Kind: wiki.KindLocal}, filepath.Join(base, "pages"), base, opts)
	require.NoError(t, err)
	return store
}

func putNew(t *testing.T, store *Store, path, body string) *wiki.Page {
	t.Helper()
	result, err := store.Put(t.Context(), &wiki.PutRequest{Path: path, Title: "Title " + path, Body: body})
	require.NoError(t, err)
	return result.Page
}

// writePlainPages writes n files without front matter into dir.
func writePlainPages(t *testing.T, dir string, n int) {
	t.Helper()
	require.NoError(t, os.MkdirAll(dir, 0o700))
	for i := range n {
		require.NoError(t, os.WriteFile(filepath.Join(dir, fmt.Sprintf("p%05d.md", i)), []byte("x"), 0o600))
	}
}

func TestOpen(t *testing.T) {
	t.Parallel()
	t.Run("rejects a scope with no kind", func(t *testing.T) {
		_, err := Open(wiki.Scope{}, t.TempDir(), t.TempDir(), Options{})
		require.ErrorIs(t, err, wiki.ErrInvalid)
	})
	t.Run("takes the default modes and lock wait for zero options", func(t *testing.T) {
		store, err := Open(wiki.Scope{Kind: wiki.KindLocal}, t.TempDir(), t.TempDir(), Options{})
		require.NoError(t, err)
		assert.Equal(t, fs.FileMode(0o600), store.fileMode)
		assert.Equal(t, fs.FileMode(0o700), store.dirMode)
		assert.Equal(t, 5*time.Second, store.lockWait)
		assert.Equal(t, 0, store.trashDays)
	})
}

func TestStore_Scope(t *testing.T) {
	t.Parallel()
	store := newTestStore(t, Options{})
	assert.Equal(t, wiki.Scope{Kind: wiki.KindLocal}, store.Scope())
}

func TestStore_Put(t *testing.T) {
	t.Parallel()
	t.Run("creates a page with a drawn id and its front matter", func(t *testing.T) {
		store := newTestStore(t, Options{})
		result, err := store.Put(t.Context(), &wiki.PutRequest{Path: "runbooks/deploy", Title: "Deploy", Tags: []string{"Ops"}, Body: "Steps.\n"})
		require.NoError(t, err)
		assert.True(t, result.Created)
		assert.Equal(t, "wp-010101010101", result.Page.ID)
		assert.False(t, result.Page.IDProvisional)
		assert.Equal(t, []string{"ops"}, result.Page.Tags)
		assert.Equal(t, testTime, result.Page.CreatedAt)
		data, err := os.ReadFile(filepath.Join(store.pageDir, "runbooks", "deploy.md"))
		require.NoError(t, err)
		assert.Contains(t, string(data), "id: wp-010101010101\n")
		assert.Equal(t, wiki.ETag(data), result.Page.ETag)
	})
	t.Run("updates a page in place when the base etag matches", func(t *testing.T) {
		store := newTestStore(t, Options{})
		page := putNew(t, store, "a", "one")
		result, err := store.Put(t.Context(), &wiki.PutRequest{ID: page.ID, Path: "a", Title: "A", Body: "two", BaseETag: page.ETag})
		require.NoError(t, err)
		assert.False(t, result.Created)
		assert.Equal(t, page.ID, result.Page.ID)
		assert.NotEqual(t, page.ETag, result.Page.ETag)
		assert.Equal(t, "two", result.Page.Body)
	})
	t.Run("an update keeps created_at and aliases and advances updated_at", func(t *testing.T) {
		clock := testTime
		store := newTestStore(t, Options{Now: func() time.Time { return clock }})
		page := putNew(t, store, "a", "one")
		moved, err := store.Move(t.Context(), &wiki.MoveRequest{ID: page.ID, NewPath: "b"})
		require.NoError(t, err)
		clock = testTime.Add(time.Hour)
		result, err := store.Put(t.Context(), &wiki.PutRequest{ID: page.ID, Path: "b", Title: "B", Body: "two", BaseETag: moved.Page.ETag})
		require.NoError(t, err)
		assert.Equal(t, testTime, result.Page.CreatedAt)
		assert.Equal(t, clock, result.Page.UpdatedAt)
		assert.Equal(t, []string{"a"}, result.Page.Aliases)
	})
	t.Run("conflicts on a stale base etag with the current etag", func(t *testing.T) {
		store := newTestStore(t, Options{})
		page := putNew(t, store, "a", "one")
		_, err := store.Put(t.Context(), &wiki.PutRequest{ID: page.ID, Path: "a", Body: "two", BaseETag: "sha256:stale"})
		var conflict *wiki.ConflictError
		require.ErrorAs(t, err, &conflict)
		assert.Equal(t, page.ETag, conflict.ETag)
		assert.Equal(t, "etag", conflict.Reason)
	})
	t.Run("refuses an update that names another path", func(t *testing.T) {
		store := newTestStore(t, Options{})
		page := putNew(t, store, "a", "one")
		_, err := store.Put(t.Context(), &wiki.PutRequest{ID: page.ID, Path: "b", Body: "two"})
		require.ErrorIs(t, err, wiki.ErrInvalid)
	})
	t.Run("creates the page under the id the client names when that id is absent", func(t *testing.T) {
		store := newTestStore(t, Options{})
		result, err := store.Put(t.Context(), &wiki.PutRequest{ID: "wp-0123456789ab", Path: "a", Body: "x"})
		require.NoError(t, err)
		assert.True(t, result.Created)
		assert.Equal(t, "wp-0123456789ab", result.Page.ID)
		data, err := os.ReadFile(filepath.Join(store.pageDir, "a.md"))
		require.NoError(t, err)
		assert.Contains(t, string(data), "id: wp-0123456789ab\n")
	})
	t.Run("refuses a client id that is not a page id", func(t *testing.T) {
		store := newTestStore(t, Options{})
		_, err := store.Put(t.Context(), &wiki.PutRequest{ID: "not-an-id", Path: "a", Body: "x"})
		require.ErrorIs(t, err, wiki.ErrInvalid)
	})
	t.Run("refuses a create on a taken path when CreateOnly is set", func(t *testing.T) {
		store := newTestStore(t, Options{})
		page := putNew(t, store, "a", "one")
		_, err := store.Put(t.Context(), &wiki.PutRequest{Path: "a", Body: "two", CreateOnly: true})
		var exists *wiki.ExistsError
		require.ErrorAs(t, err, &exists)
		assert.Equal(t, page.ID, exists.ID)
	})
	t.Run("refuses a create on a taken alias when CreateOnly is set", func(t *testing.T) {
		store := newTestStore(t, Options{})
		putNew(t, store, "a", "one")
		_, err := store.Move(t.Context(), &wiki.MoveRequest{ID: "wp-010101010101", NewPath: "b"})
		require.NoError(t, err)
		_, err = store.Put(t.Context(), &wiki.PutRequest{Path: "a", Body: "two", CreateOnly: true})
		require.ErrorIs(t, err, wiki.ErrExists)
	})
	t.Run("replaces a page at a taken path without CreateOnly", func(t *testing.T) {
		store := newTestStore(t, Options{})
		putNew(t, store, "a", "one")
		result, err := store.Put(t.Context(), &wiki.PutRequest{Path: "a", Body: "two"})
		require.NoError(t, err)
		assert.True(t, result.Created)
		assert.Equal(t, "wp-020202020202", result.Page.ID)
	})
	t.Run("refuses hostile paths", func(t *testing.T) {
		store := newTestStore(t, Options{})
		for _, path := range []string{"../x", "a/../../x", "/etc/passwd", `a\b`, "C:x", "a/./b", "%2e%2e/x"} {
			_, err := store.Put(t.Context(), &wiki.PutRequest{Path: path, Body: "x"})
			require.ErrorIs(t, err, wiki.ErrInvalid, path)
		}
	})
	t.Run("refuses an extra value that front matter cannot hold", func(t *testing.T) {
		store := newTestStore(t, Options{})
		_, err := store.Put(t.Context(), &wiki.PutRequest{Path: "a", Body: "x", Extra: map[string]any{"n": 1}})
		require.ErrorIs(t, err, wiki.ErrInvalid)
	})
	t.Run("accepts a page of exactly MaxPageBytes and refuses one byte more", func(t *testing.T) {
		store := newTestStore(t, Options{})
		putNew(t, store, "probe", "")
		info, err := os.Stat(filepath.Join(store.pageDir, "probe.md"))
		require.NoError(t, err)
		body := strings.Repeat("a", wiki.MaxPageBytes-int(info.Size()))
		putNew(t, store, "extra", body)
		info, err = os.Stat(filepath.Join(store.pageDir, "extra.md"))
		require.NoError(t, err)
		assert.Equal(t, int64(wiki.MaxPageBytes), info.Size())
		_, err = store.Put(t.Context(), &wiki.PutRequest{Path: "extra", Title: "Title extra", Body: body + "a"})
		require.ErrorIs(t, err, wiki.ErrInvalid)
	})
	t.Run("refuses a create when the scope is full", func(t *testing.T) {
		store := newTestStore(t, Options{})
		writePlainPages(t, store.pageDir, wiki.MaxPages)
		_, err := store.Put(t.Context(), &wiki.PutRequest{Path: "one-more", Body: "x"})
		require.ErrorIs(t, err, wiki.ErrFull)
	})
	t.Run("is busy when another holder keeps the scope lock", func(t *testing.T) {
		store := newTestStore(t, Options{LockWait: 20 * time.Millisecond})
		unlock, err := lockfile.Exclusive(t.Context(), store.lockPath)
		require.NoError(t, err)
		defer unlock()
		_, err = store.Put(t.Context(), &wiki.PutRequest{Path: "a", Body: "x"})
		var conflict *wiki.ConflictError
		require.ErrorAs(t, err, &conflict)
		assert.Equal(t, "busy", conflict.Reason)
	})
	t.Run("refuses to write through symlinks and leaves the target alone", func(t *testing.T) {
		store := newTestStore(t, Options{})
		outside := t.TempDir()
		require.NoError(t, os.MkdirAll(store.pageDir, 0o700))
		victim := filepath.Join(outside, "victim.md")
		require.NoError(t, os.WriteFile(victim, []byte("keep"), 0o600))
		require.NoError(t, os.Symlink(victim, filepath.Join(store.pageDir, "link.md")))
		require.NoError(t, os.Symlink(outside, filepath.Join(store.pageDir, "outdir")))
		require.NoError(t, os.MkdirAll(filepath.Join(store.pageDir, "real"), 0o700))
		require.NoError(t, os.Symlink(filepath.Join(store.pageDir, "real"), filepath.Join(store.pageDir, "indir")))
		for _, path := range []string{"link", "outdir/x", "indir/x"} {
			_, err := store.Put(t.Context(), &wiki.PutRequest{Path: path, Body: "x"})
			require.ErrorIs(t, err, wiki.ErrInvalid, path)
		}
		data, err := os.ReadFile(victim)
		require.NoError(t, err)
		assert.Equal(t, "keep", string(data))
		entries, err := os.ReadDir(outside)
		require.NoError(t, err)
		assert.Len(t, entries, 1)
	})
	t.Run("writes repo pages 0644 in 0755 directories with no trash", func(t *testing.T) {
		base := t.TempDir()
		repo := wiki.Scope{Kind: wiki.KindRepo, Name: "github.com/owner/name"}
		store, err := Open(repo, filepath.Join(base, "docs", "wiki"), base, Options{FileMode: 0o644, DirMode: 0o755, Random: testIDs(), Now: func() time.Time { return testTime }})
		require.NoError(t, err)
		putNew(t, store, "guides/a", "x")
		info, err := os.Stat(filepath.Join(store.pageDir, "guides", "a.md"))
		require.NoError(t, err)
		assert.Equal(t, fs.FileMode(0o644), info.Mode().Perm())
		dirInfo, err := os.Stat(filepath.Join(store.pageDir, "guides"))
		require.NoError(t, err)
		assert.Equal(t, fs.FileMode(0o755), dirInfo.Mode().Perm())
	})
}

func TestStore_Get(t *testing.T) {
	t.Parallel()
	t.Run("finds a page by id", func(t *testing.T) {
		store := newTestStore(t, Options{})
		page := putNew(t, store, "a", "one")
		got, err := store.Get(t.Context(), wiki.PageRef{ID: page.ID})
		require.NoError(t, err)
		assert.Equal(t, "a", got.Path)
		assert.Equal(t, "one", got.Body)
	})
	t.Run("finds a page by path and by alias", func(t *testing.T) {
		store := newTestStore(t, Options{})
		page := putNew(t, store, "a", "one")
		_, err := store.Move(t.Context(), &wiki.MoveRequest{ID: page.ID, NewPath: "b"})
		require.NoError(t, err)
		byPath, err := store.Get(t.Context(), wiki.PageRef{Path: "b"})
		require.NoError(t, err)
		assert.Equal(t, page.ID, byPath.ID)
		byAlias, err := store.Get(t.Context(), wiki.PageRef{Path: "a"})
		require.NoError(t, err)
		assert.Equal(t, page.ID, byAlias.ID)
	})
	t.Run("is not found for an unknown page", func(t *testing.T) {
		store := newTestStore(t, Options{})
		_, err := store.Get(t.Context(), wiki.PageRef{Path: "missing"})
		require.ErrorIs(t, err, wiki.ErrNotFound)
	})
	t.Run("refuses a reference with neither id nor path", func(t *testing.T) {
		store := newTestStore(t, Options{})
		_, err := store.Get(t.Context(), wiki.PageRef{})
		require.ErrorIs(t, err, wiki.ErrInvalid)
	})
}

func TestStore_List(t *testing.T) {
	t.Parallel()
	t.Run("filters by path prefix and tag", func(t *testing.T) {
		store := newTestStore(t, Options{})
		putNew(t, store, "ops/a", "x")
		_, err := store.Put(t.Context(), &wiki.PutRequest{Path: "ops/b", Tags: []string{"deploy"}, Body: "x"})
		require.NoError(t, err)
		putNew(t, store, "dev/c", "x")
		byPrefix, err := store.List(t.Context(), wiki.ListOptions{Prefix: "ops/"})
		require.NoError(t, err)
		assert.Len(t, byPrefix.Pages, 2)
		byTag, err := store.List(t.Context(), wiki.ListOptions{Tag: "Deploy"})
		require.NoError(t, err)
		require.Len(t, byTag.Pages, 1)
		assert.Equal(t, "ops/b", byTag.Pages[0].Path)
	})
	t.Run("pages with a limit and a cursor", func(t *testing.T) {
		store := newTestStore(t, Options{})
		for _, path := range []string{"a", "b", "c"} {
			putNew(t, store, path, "x")
		}
		first, err := store.List(t.Context(), wiki.ListOptions{Limit: 2})
		require.NoError(t, err)
		require.Len(t, first.Pages, 2)
		assert.Equal(t, "b", first.Next)
		second, err := store.List(t.Context(), wiki.ListOptions{Limit: 2, Cursor: first.Next})
		require.NoError(t, err)
		require.Len(t, second.Pages, 1)
		assert.Equal(t, "c", second.Pages[0].Path)
		assert.Empty(t, second.Next)
	})
	t.Run("returns an empty list for an empty scope", func(t *testing.T) {
		store := newTestStore(t, Options{})
		result, err := store.List(t.Context(), wiki.ListOptions{})
		require.NoError(t, err)
		assert.Equal(t, []wiki.Summary{}, result.Pages)
	})
	t.Run("refuses a limit outside 1 to 1000", func(t *testing.T) {
		store := newTestStore(t, Options{})
		for _, limit := range []int{-1, 1001} {
			_, err := store.List(t.Context(), wiki.ListOptions{Limit: limit})
			require.ErrorIs(t, err, wiki.ErrInvalid, strconv.Itoa(limit))
		}
	})
}

func TestStore_Move(t *testing.T) {
	t.Parallel()
	t.Run("moves the page, keeps its id and keeps the old path as an alias", func(t *testing.T) {
		store := newTestStore(t, Options{})
		page := putNew(t, store, "a", "one")
		result, err := store.Move(t.Context(), &wiki.MoveRequest{ID: page.ID, NewPath: "b"})
		require.NoError(t, err)
		assert.Equal(t, "a", result.OldPath)
		assert.Equal(t, "b", result.Page.Path)
		assert.Equal(t, page.ID, result.Page.ID)
		assert.Equal(t, []string{"a"}, result.Page.Aliases)
		_, err = os.Stat(filepath.Join(store.pageDir, "a.md"))
		require.ErrorIs(t, err, fs.ErrNotExist)
	})
	t.Run("removes directories the move empties", func(t *testing.T) {
		store := newTestStore(t, Options{})
		page := putNew(t, store, "old/dir/a", "one")
		_, err := store.Move(t.Context(), &wiki.MoveRequest{ID: page.ID, NewPath: "b"})
		require.NoError(t, err)
		_, err = os.Stat(filepath.Join(store.pageDir, "old"))
		require.ErrorIs(t, err, fs.ErrNotExist)
	})
	t.Run("refuses a target that another page holds or aliases", func(t *testing.T) {
		store := newTestStore(t, Options{})
		first := putNew(t, store, "a", "one")
		putNew(t, store, "b", "two")
		_, err := store.Move(t.Context(), &wiki.MoveRequest{ID: first.ID, NewPath: "b"})
		require.ErrorIs(t, err, wiki.ErrExists)
	})
	t.Run("refuses a move to the page's own path", func(t *testing.T) {
		store := newTestStore(t, Options{})
		page := putNew(t, store, "a", "one")
		_, err := store.Move(t.Context(), &wiki.MoveRequest{ID: page.ID, NewPath: "a"})
		require.ErrorIs(t, err, wiki.ErrInvalid)
	})
	t.Run("moves back onto its own alias and drops that alias", func(t *testing.T) {
		store := newTestStore(t, Options{})
		page := putNew(t, store, "a", "one")
		_, err := store.Move(t.Context(), &wiki.MoveRequest{ID: page.ID, NewPath: "b"})
		require.NoError(t, err)
		result, err := store.Move(t.Context(), &wiki.MoveRequest{ID: page.ID, NewPath: "a"})
		require.NoError(t, err)
		assert.Equal(t, []string{"b"}, result.Page.Aliases)
	})
	t.Run("keeps at most MaxAliases aliases and drops the oldest", func(t *testing.T) {
		store := newTestStore(t, Options{})
		page := putNew(t, store, "p0", "one")
		var result *wiki.MoveResult
		for i := 1; i <= wiki.MaxAliases+1; i++ {
			var err error
			result, err = store.Move(t.Context(), &wiki.MoveRequest{ID: page.ID, NewPath: fmt.Sprintf("p%d", i)})
			require.NoError(t, err)
		}
		require.Len(t, result.Page.Aliases, wiki.MaxAliases)
		assert.Equal(t, "p1", result.Page.Aliases[0])
		assert.Equal(t, "p32", result.Page.Aliases[wiki.MaxAliases-1])
	})
	t.Run("conflicts on a stale base etag", func(t *testing.T) {
		store := newTestStore(t, Options{})
		page := putNew(t, store, "a", "one")
		_, err := store.Move(t.Context(), &wiki.MoveRequest{ID: page.ID, NewPath: "b", BaseETag: "sha256:stale"})
		require.ErrorIs(t, err, wiki.ErrConflict)
	})
	t.Run("is not found for an unknown id", func(t *testing.T) {
		store := newTestStore(t, Options{})
		_, err := store.Move(t.Context(), &wiki.MoveRequest{ID: "wp-0123456789ab", NewPath: "b"})
		require.ErrorIs(t, err, wiki.ErrNotFound)
	})
}

func TestStore_Delete(t *testing.T) {
	t.Parallel()
	t.Run("removes the page and keeps a copy in the trash for TrashDays", func(t *testing.T) {
		store := newTestStore(t, Options{TrashDays: DefaultTrashDays})
		page := putNew(t, store, "a", "one")
		original, err := os.ReadFile(filepath.Join(store.pageDir, "a.md"))
		require.NoError(t, err)
		result, err := store.Delete(t.Context(), page.ID, "")
		require.NoError(t, err)
		assert.Equal(t, page.ID, result.Removed.ID)
		trashed, err := os.ReadFile(result.Trash)
		require.NoError(t, err)
		assert.Equal(t, original, trashed)
		_, err = os.Stat(filepath.Join(store.pageDir, "a.md"))
		require.ErrorIs(t, err, fs.ErrNotExist)
	})
	t.Run("keeps no trash when TrashDays is zero", func(t *testing.T) {
		store := newTestStore(t, Options{})
		page := putNew(t, store, "a", "one")
		result, err := store.Delete(t.Context(), page.ID, "")
		require.NoError(t, err)
		assert.Empty(t, result.Trash)
		_, err = os.Stat(filepath.Join(store.metaDir, trashDir))
		require.ErrorIs(t, err, fs.ErrNotExist)
	})
	t.Run("conflicts on a stale base etag", func(t *testing.T) {
		store := newTestStore(t, Options{})
		page := putNew(t, store, "a", "one")
		_, err := store.Delete(t.Context(), page.ID, "sha256:stale")
		require.ErrorIs(t, err, wiki.ErrConflict)
	})
	t.Run("removes directories the delete empties", func(t *testing.T) {
		store := newTestStore(t, Options{})
		page := putNew(t, store, "old/a", "one")
		_, err := store.Delete(t.Context(), page.ID, "")
		require.NoError(t, err)
		_, err = os.Stat(filepath.Join(store.pageDir, "old"))
		require.ErrorIs(t, err, fs.ErrNotExist)
	})
	t.Run("is not found for an unknown id", func(t *testing.T) {
		store := newTestStore(t, Options{})
		_, err := store.Delete(t.Context(), "wp-0123456789ab", "")
		require.ErrorIs(t, err, wiki.ErrNotFound)
	})
}
