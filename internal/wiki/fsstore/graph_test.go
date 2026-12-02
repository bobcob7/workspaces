package fsstore

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/wiki"
	"github.com/bobcob7/workspaces/internal/wiki/links"
)

func noBacklinks(wiki.Summary) int {
	return 0
}

func TestStore_Backlinks(t *testing.T) {
	t.Parallel()
	t.Run("finds links by path", func(t *testing.T) {
		store := newTestStore(t, Options{})
		target := putNew(t, store, "a", "one")
		putNew(t, store, "b", "see [[a]]")
		edges, err := store.Backlinks(t.Context(), target.Summary())
		require.NoError(t, err)
		require.Len(t, edges, 1)
		assert.Equal(t, "b", edges[0].From.Path)
	})
	t.Run("finds links by alias after a move", func(t *testing.T) {
		store := newTestStore(t, Options{})
		page := putNew(t, store, "a", "one")
		putNew(t, store, "b", "see [[a]]")
		moved, err := store.Move(t.Context(), &wiki.MoveRequest{ID: page.ID, NewPath: "c"})
		require.NoError(t, err)
		edges, err := store.Backlinks(t.Context(), moved.Page.Summary())
		require.NoError(t, err)
		require.Len(t, edges, 1)
		assert.Equal(t, "b", edges[0].From.Path)
	})
	t.Run("finds links by id", func(t *testing.T) {
		store := newTestStore(t, Options{})
		target := putNew(t, store, "a", "one")
		putNew(t, store, "b", "see [x](wiki:"+target.ID+")")
		edges, err := store.Backlinks(t.Context(), target.Summary())
		require.NoError(t, err)
		require.Len(t, edges, 1)
	})
	t.Run("finds a link into another scope by path", func(t *testing.T) {
		store := newTestStore(t, Options{})
		putNew(t, store, "b", "see @wiki:project:other/a")
		edges, err := store.Backlinks(t.Context(), foreignSummary("a"))
		require.NoError(t, err)
		require.Len(t, edges, 1)
		assert.Equal(t, "b", edges[0].From.Path)
	})
	t.Run("ignores links into this scope for a target in another scope", func(t *testing.T) {
		store := newTestStore(t, Options{})
		putNew(t, store, "a", "one")
		putNew(t, store, "b", "see [[a]]")
		edges, err := store.Backlinks(t.Context(), foreignSummary("a"))
		require.NoError(t, err)
		assert.Empty(t, edges)
	})
	t.Run("ignores links into another scope for a target in this scope", func(t *testing.T) {
		store := newTestStore(t, Options{})
		target := putNew(t, store, "a", "one")
		putNew(t, store, "b", "see @wiki:project:other/a")
		edges, err := store.Backlinks(t.Context(), target.Summary())
		require.NoError(t, err)
		assert.Empty(t, edges)
	})
	t.Run("finds nothing for a page nothing links to", func(t *testing.T) {
		store := newTestStore(t, Options{})
		target := putNew(t, store, "a", "one")
		edges, err := store.Backlinks(t.Context(), target.Summary())
		require.NoError(t, err)
		assert.Empty(t, edges)
	})
}

func foreignSummary(path string) wiki.Summary {
	return wiki.Summary{
		ID:    "wp-222222222222",
		Path:  path,
		Title: "Title " + path,
		Scope: wiki.Scope{Kind: wiki.KindProject, Name: "other"},
	}
}

func TestStore_pointsAt(t *testing.T) {
	t.Parallel()
	other := wiki.Scope{Kind: wiki.KindProject, Name: "other"}
	store := newTestStore(t, Options{})
	target := foreignSummary("a")
	t.Run("matches a foreign link by path", func(t *testing.T) {
		res := links.Resolved{Raw: links.Raw{Kind: links.KindReference, Scope: &other, Path: "a"}, Scope: other}
		assert.True(t, store.pointsAt(&res, &target))
	})
	t.Run("matches a foreign link by id", func(t *testing.T) {
		res := links.Resolved{Raw: links.Raw{Kind: links.KindReference, Scope: &other, ID: target.ID}, Scope: other}
		assert.True(t, store.pointsAt(&res, &target))
	})
	t.Run("matches a foreign link by title", func(t *testing.T) {
		res := links.Resolved{Raw: links.Raw{Kind: links.KindWikilink, Scope: &other, Title: "Title a"}, Scope: other}
		assert.True(t, store.pointsAt(&res, &target))
	})
	t.Run("does not match a foreign link to another page", func(t *testing.T) {
		res := links.Resolved{Raw: links.Raw{Kind: links.KindWikilink, Scope: &other, Path: "b", Title: "Title b"}, Scope: other}
		assert.False(t, store.pointsAt(&res, &target))
	})
	t.Run("does not match an untitled foreign link by an empty title", func(t *testing.T) {
		untitled := wiki.Summary{ID: "wp-333333333333", Path: "a", Scope: other}
		res := links.Resolved{Raw: links.Raw{Kind: links.KindReference, Scope: &other, Path: "b"}, Scope: other}
		assert.False(t, store.pointsAt(&res, &untitled))
	})
	t.Run("does not match a link without a target to a page in this scope", func(t *testing.T) {
		local := wiki.Summary{ID: "wp-111111111111", Path: "a", Scope: wiki.Scope{Kind: wiki.KindLocal}}
		res := links.Resolved{Raw: links.Raw{Kind: links.KindReference, Path: "a"}, Scope: local.Scope}
		assert.False(t, store.pointsAt(&res, &local))
	})
}

func TestStore_Outgoing(t *testing.T) {
	t.Parallel()
	t.Run("returns the links of the page", func(t *testing.T) {
		store := newTestStore(t, Options{})
		putNew(t, store, "a", "one")
		from := putNew(t, store, "b", "see [[a]]")
		raws, err := store.Outgoing(t.Context(), from.ID)
		require.NoError(t, err)
		require.Len(t, raws, 1)
		assert.Equal(t, "a", raws[0].Path)
	})
	t.Run("is not found for an unknown id", func(t *testing.T) {
		store := newTestStore(t, Options{})
		_, err := store.Outgoing(t.Context(), "wp-0123456789ab")
		require.ErrorIs(t, err, wiki.ErrNotFound)
	})
}

func TestStore_Graph(t *testing.T) {
	t.Parallel()
	t.Run("keeps a missing node for a broken link", func(t *testing.T) {
		store := newTestStore(t, Options{})
		putNew(t, store, "p1", "[[p2]]")
		putNew(t, store, "p2", "[[p3]]")
		putNew(t, store, "p3", "[[p4]]")
		putNew(t, store, "p4", "[[p5]]")
		putNew(t, store, "p5", "[[missing]]")
		graph, err := store.Graph(t.Context(), links.GraphOptions{})
		require.NoError(t, err)
		require.Len(t, graph.Nodes, 6)
		missing := 0
		for _, node := range graph.Nodes {
			if node.Missing {
				missing++
				assert.True(t, strings.HasPrefix(node.ID, "missing:local/"))
			}
		}
		assert.Equal(t, 1, missing)
	})
}

func TestStore_Table(t *testing.T) {
	t.Parallel()
	t.Run("resolves an alias to its page", func(t *testing.T) {
		store := newTestStore(t, Options{})
		page := putNew(t, store, "a", "one")
		_, err := store.Move(t.Context(), &wiki.MoveRequest{ID: page.ID, NewPath: "b"})
		require.NoError(t, err)
		table, err := store.Table(t.Context())
		require.NoError(t, err)
		got, ok := table.ByAlias("a")
		require.True(t, ok)
		assert.Equal(t, page.ID, got.ID)
	})
}

func TestStore_Check(t *testing.T) {
	t.Parallel()
	t.Run("reports broken and unresolved links", func(t *testing.T) {
		store := newTestStore(t, Options{})
		putNew(t, store, "a", "see [[missing]] and @wiki:project:other/a")
		result, err := store.Check(t.Context(), noBacklinks)
		require.NoError(t, err)
		require.Len(t, result.Broken, 1)
		assert.Equal(t, "a", result.Broken[0].Page.Path)
		require.Len(t, result.Unresolved, 1)
	})
	t.Run("reports orphans but not the index page", func(t *testing.T) {
		store := newTestStore(t, Options{})
		putNew(t, store, "index", "home")
		putNew(t, store, "a", "one")
		result, err := store.Check(t.Context(), noBacklinks)
		require.NoError(t, err)
		require.Len(t, result.Orphans, 1)
		assert.Equal(t, "a", result.Orphans[0].Path)
	})
	t.Run("counts backlinks from the callback, not only this scope", func(t *testing.T) {
		store := newTestStore(t, Options{})
		putNew(t, store, "a", "one")
		fromElsewhere := func(page wiki.Summary) int {
			if page.Path == "a" {
				return 1
			}
			return 0
		}
		result, err := store.Check(t.Context(), fromElsewhere)
		require.NoError(t, err)
		assert.Empty(t, result.Orphans)
	})
	t.Run("reports provisional ids", func(t *testing.T) {
		store := newTestStore(t, Options{})
		writeLooseFile(t, store, "loose", "loose body")
		result, err := store.Check(t.Context(), noBacklinks)
		require.NoError(t, err)
		require.Len(t, result.Provisional, 1)
		assert.Equal(t, "loose", result.Provisional[0].Path)
	})
}

func writeLooseFile(t *testing.T, store *Store, path, body string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(store.pageDir, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(store.pageDir, path+".md"), []byte(body), 0o600))
}

func TestStore_FixIDs(t *testing.T) {
	t.Parallel()
	t.Run("writes ids into provisional pages and keeps them", func(t *testing.T) {
		store := newTestStore(t, Options{})
		writeLooseFile(t, store, "loose", "loose body")
		fixed, err := store.FixIDs(t.Context())
		require.NoError(t, err)
		require.Len(t, fixed, 1)
		assert.False(t, fixed[0].IDProvisional)
		assert.NotEqual(t, wiki.ProvisionalID(store.Scope(), "loose"), fixed[0].ID)
		again, err := store.FixIDs(t.Context())
		require.NoError(t, err)
		assert.Empty(t, again)
		page, err := store.Get(t.Context(), wiki.PageRef{Path: "loose"})
		require.NoError(t, err)
		assert.Equal(t, fixed[0].ID, page.ID)
		assert.False(t, page.IDProvisional)
	})
}

func TestStore_rewriteLinked(t *testing.T) {
	t.Parallel()
	t.Run("rewrites same-scope links to the moved page's old path", func(t *testing.T) {
		store := newTestStore(t, Options{})
		page := putNew(t, store, "a", "one")
		from := putNew(t, store, "b", "see [[a]]")
		result, err := store.Move(t.Context(), &wiki.MoveRequest{ID: page.ID, NewPath: "c", Rewrite: true})
		require.NoError(t, err)
		require.Len(t, result.Rewritten, 1)
		assert.Equal(t, from.ID, result.Rewritten[0].ID)
		updated, err := store.Get(t.Context(), wiki.PageRef{ID: from.ID})
		require.NoError(t, err)
		assert.Contains(t, updated.Body, "[[c]]")
		assert.NotEqual(t, from.ETag, updated.ETag)
	})
	t.Run("leaves links into other scopes alone", func(t *testing.T) {
		store := newTestStore(t, Options{})
		page := putNew(t, store, "a", "one")
		from := putNew(t, store, "b", "see @wiki:project:other/a")
		result, err := store.Move(t.Context(), &wiki.MoveRequest{ID: page.ID, NewPath: "c", Rewrite: true})
		require.NoError(t, err)
		assert.Empty(t, result.Rewritten)
		updated, err := store.Get(t.Context(), wiki.PageRef{ID: from.ID})
		require.NoError(t, err)
		assert.Equal(t, "see @wiki:project:other/a", updated.Body)
	})
	t.Run("leaves provisional pages alone", func(t *testing.T) {
		store := newTestStore(t, Options{})
		page := putNew(t, store, "a", "one")
		writeLooseFile(t, store, "loose", "see [[a]]")
		result, err := store.Move(t.Context(), &wiki.MoveRequest{ID: page.ID, NewPath: "c", Rewrite: true})
		require.NoError(t, err)
		assert.Empty(t, result.Rewritten)
		loose, err := store.Get(t.Context(), wiki.PageRef{Path: "loose"})
		require.NoError(t, err)
		assert.True(t, loose.IDProvisional)
		assert.Equal(t, "see [[a]]", loose.Body)
	})
	t.Run("does nothing without Rewrite", func(t *testing.T) {
		store := newTestStore(t, Options{})
		page := putNew(t, store, "a", "one")
		from := putNew(t, store, "b", "see [[a]]")
		result, err := store.Move(t.Context(), &wiki.MoveRequest{ID: page.ID, NewPath: "c"})
		require.NoError(t, err)
		assert.Empty(t, result.Rewritten)
		updated, err := store.Get(t.Context(), wiki.PageRef{ID: from.ID})
		require.NoError(t, err)
		assert.Equal(t, "see [[a]]", updated.Body)
	})
}
