package global

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/wiki"
	"github.com/bobcob7/workspaces/internal/wiki/fsstore"
	"github.com/bobcob7/workspaces/internal/wiki/links"
	"github.com/bobcob7/workspaces/internal/wiki/search"
	"github.com/bobcob7/workspaces/internal/wiki/wikihttp"
)

// backendFixture is a live global server over a store, and a backend on a cache of it.
type backendFixture struct {
	store   *fsstore.Store
	changes *wikihttp.FileChangeLog
	srv     *httptest.Server
	stop    func()
	clock   *testClock
	cache   *Cache
	backend *Backend
}

// newBackendFixture starts the server and a backend whose cache keeps time on clock.
func newBackendFixture(t *testing.T) *backendFixture {
	t.Helper()
	dir := t.TempDir()
	store, err := fsstore.Open(globalScope(), filepath.Join(dir, "pages"), dir, fsstore.Options{})
	require.NoError(t, err)
	changes := wikihttp.NewFileChangeLog(dir, time.Now)
	srv := httptest.NewTLSServer(wikihttp.NewHandler(store, wikihttp.HandlerOptions{Version: "test", Changes: changes}))
	stop := sync.OnceFunc(srv.Close)
	t.Cleanup(stop)
	clock := newTestClock()
	cache := openTestCache(t, clock)
	client := newTestClient(t, srv, "")
	return &backendFixture{store: store, changes: changes, srv: srv, stop: stop, clock: clock, cache: cache, backend: NewBackend(client, cache, nil)}
}

// seed writes a page to the store, records it in the change feed, and returns its id.
func (f *backendFixture) seed(t *testing.T, path, body string) string {
	t.Helper()
	res, err := f.store.Put(t.Context(), &wiki.PutRequest{Path: path, Title: path, Body: body})
	require.NoError(t, err)
	require.NoError(t, f.changes.Append(wikihttp.Change{ID: res.Page.ID, Path: path, ETag: res.Page.ETag, UpdatedAt: res.Page.UpdatedAt}))
	return res.Page.ID
}

func TestBackend_Get(t *testing.T) {
	t.Parallel()
	t.Run("reads the server and caches the page", func(t *testing.T) {
		t.Parallel()
		f := newBackendFixture(t)
		id := f.seed(t, "ops/deploy", "# Deploy\n\nsteps")
		page, err := f.backend.Get(t.Context(), wiki.PageRef{ID: id})
		require.NoError(t, err)
		assert.Contains(t, page.Body, "steps")
		_, err = f.cache.Find(wiki.PageRef{ID: id})
		require.NoError(t, err)
	})
	t.Run("resolves a path through the server", func(t *testing.T) {
		t.Parallel()
		f := newBackendFixture(t)
		id := f.seed(t, "ops/by-path", "# By path")
		page, err := f.backend.Get(t.Context(), wiki.PageRef{Path: "ops/by-path"})
		require.NoError(t, err)
		assert.Equal(t, id, page.ID)
	})
	t.Run("falls back to the cache when the server is down", func(t *testing.T) {
		t.Parallel()
		f := newBackendFixture(t)
		id := f.seed(t, "ops/kept", "# Kept\n\nstill here")
		_, err := f.backend.Get(t.Context(), wiki.PageRef{ID: id})
		require.NoError(t, err)
		f.stop()
		page, err := f.backend.Get(t.Context(), wiki.PageRef{ID: id})
		require.NoError(t, err)
		assert.Contains(t, page.Body, "still here")
		assert.True(t, page.Stale)
	})
	t.Run("a page read from the server is not stale", func(t *testing.T) {
		t.Parallel()
		f := newBackendFixture(t)
		id := f.seed(t, "ops/fresh", "# Fresh")
		page, err := f.backend.Get(t.Context(), wiki.PageRef{ID: id})
		require.NoError(t, err)
		assert.False(t, page.Stale)
	})
	t.Run("an uncached page is unreachable when the server is down", func(t *testing.T) {
		t.Parallel()
		f := newBackendFixture(t)
		id := f.seed(t, "ops/unseen", "# Unseen")
		f.stop()
		_, err := f.backend.Get(t.Context(), wiki.PageRef{ID: id})
		require.ErrorIs(t, err, wiki.ErrUnreachable)
		assert.Equal(t, reasonDial, unreachableReason(err))
	})
	t.Run("a page the server sends that breaks the wiki rules is refused", func(t *testing.T) {
		t.Parallel()
		backend := NewBackend(fakeServer(t, invalidPageAnswer), openTestCache(t, newTestClock()), nil)
		_, err := backend.Get(t.Context(), wiki.PageRef{ID: "wp-0123456789ab"})
		require.ErrorIs(t, err, wiki.ErrUnreachable)
		assert.Equal(t, reasonProtocol, unreachableReason(err))
	})
}

// invalidPageAnswer answers a page whose path breaks the wiki rules.
func invalidPageAnswer(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set(wikihttp.HeaderProtocol, "1")
	_, _ = w.Write([]byte(`{"page":{"id":"wp-0123456789ab","scope":"global","path":"../escape","title":"x","tags":[],"aliases":[],"frontmatter":{},"created_at":"2026-11-01T00:00:00Z","updated_at":"2026-11-01T00:00:00Z","etag":"e","size":1,"body":"x"},"warnings":[]}`))
}

func TestBackend_Put(t *testing.T) {
	t.Parallel()
	t.Run("an update is written to the server", func(t *testing.T) {
		t.Parallel()
		f := newBackendFixture(t)
		id := f.seed(t, "ops/edit", "# Before")
		res, err := f.backend.Put(t.Context(), &wiki.PutRequest{ID: id, Path: "ops/edit", Title: "Edit", Body: "# After"})
		require.NoError(t, err)
		assert.False(t, res.Created)
		assert.Contains(t, res.Page.Body, "After")
	})
	t.Run("a write is refused while the server is down, and the cache keeps its copy", func(t *testing.T) {
		t.Parallel()
		f := newBackendFixture(t)
		id := f.seed(t, "ops/frozen", "# Frozen")
		_, err := f.backend.Get(t.Context(), wiki.PageRef{ID: id})
		require.NoError(t, err)
		f.stop()
		_, err = f.backend.Put(t.Context(), &wiki.PutRequest{ID: id, Path: "ops/frozen", Title: "Frozen", Body: "# Changed offline"})
		require.ErrorIs(t, err, wiki.ErrUnreachable)
		cached, err := f.cache.Find(wiki.PageRef{ID: id})
		require.NoError(t, err)
		assert.NotContains(t, cached.Body, "Changed offline")
	})
	t.Run("a create without an id makes a new page on the server", func(t *testing.T) {
		t.Parallel()
		f := newBackendFixture(t)
		res, err := f.backend.Put(t.Context(), &wiki.PutRequest{Path: "ops/new", Title: "New", Body: "# New", CreateOnly: true})
		require.NoError(t, err)
		assert.True(t, res.Created)
		assert.Equal(t, "ops/new", res.Page.Path)
	})
}

func TestBackend_Delete(t *testing.T) {
	t.Parallel()
	t.Run("a delete on the server removes the cached copy", func(t *testing.T) {
		t.Parallel()
		f := newBackendFixture(t)
		id := f.seed(t, "ops/doomed", "# Doomed")
		_, err := f.backend.Get(t.Context(), wiki.PageRef{ID: id})
		require.NoError(t, err)
		_, err = f.backend.Delete(t.Context(), id, "")
		require.NoError(t, err)
		_, err = f.cache.Find(wiki.PageRef{ID: id})
		require.ErrorIs(t, err, wiki.ErrNotFound)
	})
}

func TestBackend_List(t *testing.T) {
	t.Parallel()
	t.Run("lists the server's pages", func(t *testing.T) {
		t.Parallel()
		f := newBackendFixture(t)
		f.seed(t, "ops/one", "# One")
		f.seed(t, "ops/two", "# Two")
		res, err := f.backend.List(t.Context(), wiki.ListOptions{Prefix: "ops/"})
		require.NoError(t, err)
		assert.Len(t, res.Pages, 2)
	})
	t.Run("falls back to the cache, stale, with a warning", func(t *testing.T) {
		t.Parallel()
		f := newBackendFixture(t)
		id := f.seed(t, "ops/cached", "# Cached")
		_, err := f.backend.Get(t.Context(), wiki.PageRef{ID: id})
		require.NoError(t, err)
		f.stop()
		res, err := f.backend.List(t.Context(), wiki.ListOptions{})
		require.NoError(t, err)
		require.Len(t, res.Pages, 1)
		assert.True(t, res.Pages[0].Stale)
		require.NotEmpty(t, res.Warnings)
		assert.Contains(t, res.Warnings[len(res.Warnings)-1], "global wiki unreachable (dial): served from the cache of pages read before")
	})
}

func TestBackend_Search(t *testing.T) {
	t.Parallel()
	t.Run("searches the server", func(t *testing.T) {
		t.Parallel()
		f := newBackendFixture(t)
		f.seed(t, "ops/rollout", "# Rollout\n\nthe canary goes first")
		q, err := search.Parse("canary")
		require.NoError(t, err)
		res, err := f.backend.Search(t.Context(), q, search.Options{Limit: 10})
		require.NoError(t, err)
		require.Len(t, res.Hits, 1)
	})
	t.Run("falls back to the cache, marking the hits stale", func(t *testing.T) {
		t.Parallel()
		f := newBackendFixture(t)
		id := f.seed(t, "ops/rollout", "# Rollout\n\nthe canary goes first")
		_, err := f.backend.Get(t.Context(), wiki.PageRef{ID: id})
		require.NoError(t, err)
		f.stop()
		q, err := search.Parse("canary")
		require.NoError(t, err)
		res, err := f.backend.Search(t.Context(), q, search.Options{Limit: 10})
		require.NoError(t, err)
		require.Len(t, res.Hits, 1)
		assert.True(t, res.Hits[0].Summary.Stale)
		assert.NotEmpty(t, res.Warnings)
	})
}

func TestBackend_Outgoing(t *testing.T) {
	t.Parallel()
	t.Run("the server's links for a page", func(t *testing.T) {
		t.Parallel()
		f := newBackendFixture(t)
		id := f.seed(t, "ops/linker", "See [[ops/target]] for more.")
		got, err := f.backend.Outgoing(t.Context(), id)
		require.NoError(t, err)
		require.Len(t, got, 1)
	})
	t.Run("the links of the cached body when the server is down", func(t *testing.T) {
		t.Parallel()
		f := newBackendFixture(t)
		id := f.seed(t, "ops/linker", "See [[ops/target]] for more.")
		_, err := f.backend.Get(t.Context(), wiki.PageRef{ID: id})
		require.NoError(t, err)
		f.stop()
		got, err := f.backend.Outgoing(t.Context(), id)
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Contains(t, got[0].Text, "ops/target")
	})
}

func TestBackend_Table(t *testing.T) {
	t.Parallel()
	t.Run("resolves a cached page by path without dialing", func(t *testing.T) {
		t.Parallel()
		f := newBackendFixture(t)
		id := f.seed(t, "ops/resolvable", "# Resolvable")
		_, err := f.backend.Get(t.Context(), wiki.PageRef{ID: id})
		require.NoError(t, err)
		f.stop()
		table, err := f.backend.Table(t.Context())
		require.NoError(t, err)
		summary, ok := table.ByPath("ops/resolvable")
		require.True(t, ok)
		assert.Equal(t, id, summary.ID)
	})
}

func TestBackend_Graph(t *testing.T) {
	t.Parallel()
	t.Run("the graph needs the server", func(t *testing.T) {
		t.Parallel()
		f := newBackendFixture(t)
		f.seed(t, "ops/graphed", "# Graphed")
		f.stop()
		_, err := f.backend.Graph(t.Context(), links.GraphOptions{Depth: 1})
		require.ErrorIs(t, err, wiki.ErrUnreachable)
	})
}

func TestBackend_RecentFailure(t *testing.T) {
	t.Parallel()
	t.Run("a failed dial opens the 60-second window", func(t *testing.T) {
		t.Parallel()
		f := newBackendFixture(t)
		id := f.seed(t, "ops/window", "# Window")
		f.stop()
		_, err := f.backend.Get(t.Context(), wiki.PageRef{ID: id})
		require.ErrorIs(t, err, wiki.ErrUnreachable)
		assert.True(t, f.backend.RecentFailure())
		f.clock.Advance(61 * time.Second)
		assert.False(t, f.backend.RecentFailure())
	})
}

func TestBackend_Sync(t *testing.T) {
	t.Parallel()
	t.Run("pulls the server's pages into the cache", func(t *testing.T) {
		t.Parallel()
		f := newBackendFixture(t)
		idOne := f.seed(t, "ops/one", "# One")
		idTwo := f.seed(t, "ops/two", "# Two")
		res, err := f.backend.Sync(t.Context())
		require.NoError(t, err)
		assert.Equal(t, 2, res.Fetched)
		assert.Equal(t, 2, res.Pages)
		assert.NotEmpty(t, res.Since)
		for _, id := range []string{idOne, idTwo} {
			_, findErr := f.cache.Find(wiki.PageRef{ID: id})
			require.NoError(t, findErr)
		}
	})
	t.Run("a second sync with no changes fetches nothing", func(t *testing.T) {
		t.Parallel()
		f := newBackendFixture(t)
		f.seed(t, "ops/static", "# Static")
		_, err := f.backend.Sync(t.Context())
		require.NoError(t, err)
		res, err := f.backend.Sync(t.Context())
		require.NoError(t, err)
		assert.Equal(t, 0, res.Fetched)
	})
	t.Run("a page the server deleted leaves the cache", func(t *testing.T) {
		t.Parallel()
		f := newBackendFixture(t)
		id := f.seed(t, "ops/removed", "# Removed")
		_, err := f.backend.Sync(t.Context())
		require.NoError(t, err)
		_, err = f.store.Delete(t.Context(), id, "")
		require.NoError(t, err)
		require.NoError(t, f.changes.Append(wikihttp.Change{ID: id, Path: "ops/removed", UpdatedAt: time.Now().Add(time.Minute), Deleted: true}))
		res, err := f.backend.Sync(t.Context())
		require.NoError(t, err)
		assert.Equal(t, 1, res.Removed)
		_, err = f.cache.Find(wiki.PageRef{ID: id})
		require.ErrorIs(t, err, wiki.ErrNotFound)
	})
	t.Run("a page the rules refuse is dropped with a warning", func(t *testing.T) {
		t.Parallel()
		backend := NewBackend(fakeServer(t, badChangesServer(t)), openTestCache(t, newTestClock()), nil)
		res, err := backend.Sync(t.Context())
		require.NoError(t, err)
		assert.Equal(t, 0, res.Fetched)
		require.Len(t, res.Warnings, 1)
		assert.Contains(t, res.Warnings[0], "wp-0123456789ab")
	})
	t.Run("a sync with the cache off is not configured", func(t *testing.T) {
		t.Parallel()
		f := newBackendFixture(t)
		off := NewBackend(newTestClient(t, f.srv, ""), nil, nil)
		_, err := off.Sync(t.Context())
		assert.Equal(t, reasonNotConfigured, unreachableReason(err))
	})
	t.Run("a feed that says more without moving next_since is a protocol error", func(t *testing.T) {
		t.Parallel()
		var requests atomic.Int32
		backend := NewBackend(fakeServer(t, feedServer(&requests, func(int32) string {
			return "2026-11-01T00:00:00Z"
		})), openTestCache(t, newTestClock()), nil)
		_, err := backend.Sync(t.Context())
		require.Error(t, err)
		assert.Equal(t, reasonProtocol, unreachableReason(err))
		assert.Equal(t, int32(2), requests.Load())
	})
	t.Run("a feed that never ends is a protocol error after the page bound", func(t *testing.T) {
		t.Parallel()
		var requests atomic.Int32
		backend := NewBackend(fakeServer(t, feedServer(&requests, func(page int32) string {
			return time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(page) * time.Second).Format(time.RFC3339)
		})), openTestCache(t, newTestClock()), nil)
		_, err := backend.Sync(t.Context())
		require.Error(t, err)
		assert.Equal(t, reasonProtocol, unreachableReason(err))
		assert.Equal(t, int32(maxSyncPages), requests.Load())
	})
	t.Run("a cancelled context stops the sync before it asks for a page", func(t *testing.T) {
		t.Parallel()
		var requests atomic.Int32
		backend := NewBackend(fakeServer(t, feedServer(&requests, func(int32) string {
			return "2026-11-01T00:00:00Z"
		})), openTestCache(t, newTestClock()), nil)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, err := backend.Sync(ctx)
		assert.Equal(t, context.Canceled, err)
		assert.Equal(t, int32(0), requests.Load())
	})
}

// feedServer answers each change-feed page with more=true and the next_since
// that nextSince gives for the page's number. It fails the request after
// maxSyncPages+1 pages, so a sync that never stops cannot hang the test.
func feedServer(requests *atomic.Int32, nextSince func(page int32) string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		page := requests.Add(1)
		if page > maxSyncPages+1 {
			http.Error(w, "runaway feed", http.StatusInternalServerError)
			return
		}
		w.Header().Set(wikihttp.HeaderProtocol, "1")
		_, _ = w.Write([]byte(`{"changes":[],"next_since":"` + nextSince(page) + `","more":true,"warnings":[]}`))
	}
}

// badChangesServer answers one change to a page whose path breaks the wiki rules.
func badChangesServer(t *testing.T) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(wikihttp.HeaderProtocol, "1")
		if strings.HasSuffix(r.URL.Path, "/changes") {
			_, _ = w.Write([]byte(`{"changes":[{"id":"wp-0123456789ab","path":"../escape","etag":"e","updated_at":"2026-11-01T00:00:00Z","deleted":false}],"next_since":"2026-11-01T00:00:00Z","more":false,"warnings":[]}`))
			return
		}
		invalidPageAnswer(w, r)
	}
}

// noDial is a handler that fails the test when a request reaches the server.
func noDial(t *testing.T) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("dialled the server for %s", r.URL.Path)
		http.Error(w, "dialled", http.StatusInternalServerError)
	}
}

func TestBackend_CacheOnly(t *testing.T) {
	t.Parallel()
	t.Run("answers from the cache without dialing", func(t *testing.T) {
		t.Parallel()
		cache := openTestCache(t, newTestClock())
		require.NoError(t, cache.Store(testPage("wp-0123456789ab", "ops/cached", "# Cached\n\nthe canary goes first")))
		offline := NewBackend(fakeServer(t, noDial(t)), cache, nil).CacheOnly()
		page, err := offline.Get(t.Context(), wiki.PageRef{ID: "wp-0123456789ab"})
		require.NoError(t, err)
		assert.Contains(t, page.Body, "canary")
		assert.True(t, page.Stale)
		list, err := offline.List(t.Context(), wiki.ListOptions{})
		require.NoError(t, err)
		require.Len(t, list.Pages, 1)
		q, err := search.Parse("canary")
		require.NoError(t, err)
		res, err := offline.Search(t.Context(), q, search.Options{Limit: 10})
		require.NoError(t, err)
		require.Len(t, res.Hits, 1)
		assert.True(t, res.Hits[0].Summary.Stale)
	})
	t.Run("an uncached page is unreachable with the recent failure reason, and records nothing", func(t *testing.T) {
		t.Parallel()
		backend := NewBackend(fakeServer(t, noDial(t)), openTestCache(t, newTestClock()), nil)
		_, err := backend.CacheOnly().Get(t.Context(), wiki.PageRef{ID: "wp-0123456789ab"})
		require.ErrorIs(t, err, wiki.ErrUnreachable)
		assert.Equal(t, reasonRecentFailure, unreachableReason(err))
		assert.False(t, backend.RecentFailure())
	})
	t.Run("the server-only reads are unreachable without dialing", func(t *testing.T) {
		t.Parallel()
		offline := NewBackend(fakeServer(t, noDial(t)), openTestCache(t, newTestClock()), nil).CacheOnly()
		_, err := offline.Backlinks(t.Context(), wiki.Summary{ID: "wp-0123456789ab"})
		require.ErrorIs(t, err, wiki.ErrUnreachable)
		_, err = offline.Graph(t.Context(), links.GraphOptions{})
		require.ErrorIs(t, err, wiki.ErrUnreachable)
	})
	t.Run("without a cache there is nothing to answer from", func(t *testing.T) {
		t.Parallel()
		assert.Nil(t, NewBackend(fakeServer(t, noDial(t)), nil, nil).CacheOnly())
	})
}

func TestBackend_StaleWarning(t *testing.T) {
	t.Parallel()
	t.Run("names the recent failure while the failure window is open", func(t *testing.T) {
		t.Parallel()
		cache := openTestCache(t, newTestClock())
		require.NoError(t, cache.Store(testPage("wp-0123456789ab", "ops/cached", "# Cached")))
		offline := NewBackend(fakeServer(t, noDial(t)), cache, nil).CacheOnly()
		assert.Contains(t, offline.StaleWarning(), "global wiki unreachable ("+reasonRecentFailure+"): served from the cache of ")
	})
	t.Run("names the reason of the dial that failed and the cache answered", func(t *testing.T) {
		t.Parallel()
		f := newBackendFixture(t)
		id := f.seed(t, "ops/kept", "# Kept")
		_, err := f.backend.Get(t.Context(), wiki.PageRef{ID: id})
		require.NoError(t, err)
		f.stop()
		_, err = f.backend.Get(t.Context(), wiki.PageRef{ID: id})
		require.NoError(t, err)
		assert.Contains(t, f.backend.StaleWarning(), "global wiki unreachable ("+reasonDial+"): served from the cache of ")
	})
}
