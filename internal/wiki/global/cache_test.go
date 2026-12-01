package global

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/wiki"
)

// testClock is a clock a test moves by hand.
type testClock struct {
	t time.Time
}

// Now is the clock's time.
func (c *testClock) Now() time.Time {
	return c.t
}

// Advance moves the clock forward by d.
func (c *testClock) Advance(d time.Duration) {
	c.t = c.t.Add(d)
}

// newTestClock starts at 2026-12-01T10:00:00Z.
func newTestClock() *testClock {
	return &testClock{t: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)}
}

// testPage is a valid global page with id, path and body.
func testPage(id, path, body string) *wiki.Page {
	return &wiki.Page{
		ID:        id,
		Scope:     globalScope(),
		Path:      path,
		Title:     "Title " + id,
		Tags:      []string{"ops"},
		Body:      body,
		CreatedAt: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
		UpdatedAt: time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC),
	}
}

// openTestCache opens a cache in a temporary directory on clock.
func openTestCache(t *testing.T, clock *testClock) *Cache {
	t.Helper()
	cache, err := OpenCache(filepath.Join(t.TempDir(), "cache"), clock.Now)
	require.NoError(t, err)
	return cache
}

func TestOpenCache(t *testing.T) {
	t.Parallel()
	t.Run("creates the pages directory owner-only", func(t *testing.T) {
		t.Parallel()
		dir := filepath.Join(t.TempDir(), "cache")
		_, err := OpenCache(dir, nil)
		require.NoError(t, err)
		info, err := os.Stat(filepath.Join(dir, pagesName))
		require.NoError(t, err)
		assert.True(t, info.IsDir())
		assert.Equal(t, os.FileMode(0o700), info.Mode().Perm())
	})
}

func TestCache_Store(t *testing.T) {
	t.Parallel()
	t.Run("stores a page that Find returns by id and by path", func(t *testing.T) {
		t.Parallel()
		cache := openTestCache(t, newTestClock())
		require.NoError(t, cache.Store(testPage("wp-0123456789ab", "ops/deploy", "# Deploy\n\nsteps")))
		byID, err := cache.Find(wiki.PageRef{ID: "wp-0123456789ab"})
		require.NoError(t, err)
		assert.Contains(t, byID.Body, "steps")
		byPath, err := cache.Find(wiki.PageRef{Path: "ops/deploy"})
		require.NoError(t, err)
		assert.Equal(t, "wp-0123456789ab", byPath.ID)
	})
	t.Run("refuses an id that is not a page id", func(t *testing.T) {
		t.Parallel()
		cache := openTestCache(t, newTestClock())
		err := cache.Store(testPage("../escape", "ops/x", "x"))
		require.ErrorIs(t, err, wiki.ErrInvalid)
	})
	t.Run("refuses a page the wiki rules reject, and writes nothing", func(t *testing.T) {
		t.Parallel()
		cache := openTestCache(t, newTestClock())
		err := cache.Store(testPage("wp-0123456789ac", "../outside", "x"))
		require.ErrorIs(t, err, wiki.ErrInvalid)
		pages, _, err := cache.Pages()
		require.NoError(t, err)
		assert.Empty(t, pages)
	})
	t.Run("keeps pages up to the byte limit and evicts the oldest past it", func(t *testing.T) {
		t.Parallel()
		clock := newTestClock()
		cache := openTestCache(t, clock)
		require.NoError(t, cache.Store(testPage("wp-000000000001", "b/p1", "1")))
		require.NoError(t, os.Chtimes(cache.pagePath("wp-000000000001"), clock.t.Add(-4*time.Hour), clock.t.Add(-4*time.Hour)))
		_, oneBytes, err := cache.Totals()
		require.NoError(t, err)
		cache.maxBytes = 3 * oneBytes
		require.NoError(t, cache.Store(testPage("wp-000000000002", "b/p2", "2")))
		require.NoError(t, os.Chtimes(cache.pagePath("wp-000000000002"), clock.t.Add(-3*time.Hour), clock.t.Add(-3*time.Hour)))
		require.NoError(t, cache.Store(testPage("wp-000000000003", "b/p3", "3")))
		require.NoError(t, os.Chtimes(cache.pagePath("wp-000000000003"), clock.t.Add(-2*time.Hour), clock.t.Add(-2*time.Hour)))
		count, _, err := cache.Totals()
		require.NoError(t, err)
		assert.Equal(t, 3, count)
		require.NoError(t, cache.Store(testPage("wp-000000000004", "b/p4", "4")))
		_, err = cache.Find(wiki.PageRef{ID: "wp-000000000001"})
		require.ErrorIs(t, err, wiki.ErrNotFound)
		count, total, err := cache.Totals()
		require.NoError(t, err)
		assert.Equal(t, 3, count)
		assert.LessOrEqual(t, total, cache.maxBytes)
	})
	t.Run("evicts the least recently read pages past the count limit", func(t *testing.T) {
		t.Parallel()
		clock := newTestClock()
		cache := openTestCache(t, clock)
		cache.maxPages = 2
		require.NoError(t, cache.Store(testPage("wp-000000000001", "a/one", "1")))
		require.NoError(t, os.Chtimes(cache.pagePath("wp-000000000001"), clock.t.Add(-3*time.Hour), clock.t.Add(-3*time.Hour)))
		require.NoError(t, cache.Store(testPage("wp-000000000002", "a/two", "2")))
		require.NoError(t, os.Chtimes(cache.pagePath("wp-000000000002"), clock.t.Add(-2*time.Hour), clock.t.Add(-2*time.Hour)))
		require.NoError(t, cache.Store(testPage("wp-000000000003", "a/three", "3")))
		_, err := cache.Find(wiki.PageRef{ID: "wp-000000000001"})
		require.ErrorIs(t, err, wiki.ErrNotFound)
		count, _, err := cache.Totals()
		require.NoError(t, err)
		assert.Equal(t, 2, count)
	})
}

func TestCache_Find(t *testing.T) {
	t.Parallel()
	t.Run("a page that is not cached is not found", func(t *testing.T) {
		t.Parallel()
		cache := openTestCache(t, newTestClock())
		_, err := cache.Find(wiki.PageRef{ID: "wp-0123456789ab"})
		require.ErrorIs(t, err, wiki.ErrNotFound)
	})
	t.Run("a path that is not cached is not found", func(t *testing.T) {
		t.Parallel()
		cache := openTestCache(t, newTestClock())
		_, err := cache.Find(wiki.PageRef{Path: "nowhere"})
		require.ErrorIs(t, err, wiki.ErrNotFound)
	})
}

func TestCache_Pages(t *testing.T) {
	t.Parallel()
	t.Run("drops a file the rules refuse, with a warning", func(t *testing.T) {
		t.Parallel()
		cache := openTestCache(t, newTestClock())
		require.NoError(t, cache.Store(testPage("wp-0123456789ab", "ops/ok", "fine")))
		require.NoError(t, os.WriteFile(cache.pagePath("wp-0123456789cd"), []byte("no front matter"), 0o600))
		require.NoError(t, os.WriteFile(cache.sidecarPath("wp-0123456789cd"), []byte("ops/bad"), 0o600))
		pages, warnings, err := cache.Pages()
		require.NoError(t, err)
		require.Len(t, pages, 1)
		assert.Equal(t, "wp-0123456789ab", pages[0].ID)
		require.Len(t, warnings, 1)
		assert.Contains(t, warnings[0], "wp-0123456789cd")
		_, statErr := os.Stat(cache.pagePath("wp-0123456789cd"))
		assert.ErrorIs(t, statErr, os.ErrNotExist)
	})
	t.Run("ignores files that are not pages", func(t *testing.T) {
		t.Parallel()
		cache := openTestCache(t, newTestClock())
		require.NoError(t, os.WriteFile(filepath.Join(cache.dir, pagesName, "notes.txt"), []byte("x"), 0o600))
		pages, warnings, err := cache.Pages()
		require.NoError(t, err)
		assert.Empty(t, pages)
		assert.Empty(t, warnings)
	})
}

func TestCache_Remove(t *testing.T) {
	t.Parallel()
	t.Run("removes a cached page and its path", func(t *testing.T) {
		t.Parallel()
		cache := openTestCache(t, newTestClock())
		require.NoError(t, cache.Store(testPage("wp-0123456789ab", "ops/gone", "x")))
		require.NoError(t, cache.Remove("wp-0123456789ab"))
		_, err := cache.Find(wiki.PageRef{ID: "wp-0123456789ab"})
		require.ErrorIs(t, err, wiki.ErrNotFound)
	})
	t.Run("removing a page that is not cached is no error", func(t *testing.T) {
		t.Parallel()
		cache := openTestCache(t, newTestClock())
		require.NoError(t, cache.Remove("wp-0123456789ab"))
	})
}

func TestCache_RecentFailure(t *testing.T) {
	t.Parallel()
	t.Run("a failure is recent for 60 seconds", func(t *testing.T) {
		t.Parallel()
		clock := newTestClock()
		cache := openTestCache(t, clock)
		require.NoError(t, cache.RecordFailure(reasonDial))
		assert.True(t, cache.RecentFailure())
		clock.Advance(59 * time.Second)
		assert.True(t, cache.RecentFailure())
		clock.Advance(2 * time.Second)
		assert.False(t, cache.RecentFailure())
	})
	t.Run("a success after the failure ends the window", func(t *testing.T) {
		t.Parallel()
		clock := newTestClock()
		cache := openTestCache(t, clock)
		require.NoError(t, cache.RecordFailure(reasonDial))
		clock.Advance(time.Second)
		require.NoError(t, cache.RecordOK())
		assert.False(t, cache.RecentFailure())
	})
	t.Run("no failure is recorded before the first answer", func(t *testing.T) {
		t.Parallel()
		cache := openTestCache(t, newTestClock())
		assert.False(t, cache.RecentFailure())
	})
}

func TestCache_Sync(t *testing.T) {
	t.Parallel()
	t.Run("the change feed position and the last sync are kept", func(t *testing.T) {
		t.Parallel()
		clock := newTestClock()
		cache := openTestCache(t, clock)
		since, err := cache.Since()
		require.NoError(t, err)
		assert.Empty(t, since)
		require.NoError(t, cache.SetSince("2026-12-01T09:00:00Z"))
		require.NoError(t, cache.MarkSync())
		since, err = cache.Since()
		require.NoError(t, err)
		assert.Equal(t, "2026-12-01T09:00:00Z", since)
		status, err := cache.Status()
		require.NoError(t, err)
		require.NotNil(t, status.LastSyncAt)
		assert.True(t, clock.t.Equal(*status.LastSyncAt))
	})
}
