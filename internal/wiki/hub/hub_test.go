package hub

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/wiki"
	wikiglobal "github.com/bobcob7/workspaces/internal/wiki/global"
	"github.com/bobcob7/workspaces/internal/wiki/links"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// fixture is a wiki directory and a workspace directory under one temp dir.
type fixture struct {
	root    string
	wikiDir string
	wsPath  string
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	root := t.TempDir()
	return fixture{root: root, wikiDir: filepath.Join(root, "wiki"), wsPath: filepath.Join(root, "ws")}
}

// workspace is a workspace whose repos are named by repoNames: each gets the
// checkout directory <ws>/<name>, and the id github.com/o/<name>.
func (f fixture) workspace(t *testing.T, repoNames ...string) *workspace.Workspace {
	t.Helper()
	ws := &workspace.Workspace{ID: "ws-1", Path: f.wsPath}
	for _, name := range repoNames {
		require.NoError(t, os.MkdirAll(filepath.Join(f.wsPath, name), 0o755))
		ws.Repos = append(ws.Repos, workspace.Repo{ID: repoID(name), Path: name})
	}
	return ws
}

func repoID(name string) string {
	return "github.com/o/" + name
}

func repoScope(name string) wiki.Scope {
	return wiki.Scope{Kind: wiki.KindRepo, Name: repoID(name)}
}

func projectScope(name string) wiki.Scope {
	return wiki.Scope{Kind: wiki.KindProject, Name: name}
}

var localScope = wiki.Scope{Kind: wiki.KindLocal}

func (f fixture) hub(caller Caller, global Backend) *Hub {
	return New(Config{WikiDir: f.wikiDir, Global: global, Now: func() time.Time {
		return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	}}, caller)
}

// putPage creates a page at path in b.
func putPage(t *testing.T, b Backend, path, body string) *wiki.Page {
	t.Helper()
	result, err := b.Put(t.Context(), &wiki.PutRequest{Path: path, Title: path, Body: body, CreateOnly: true})
	require.NoError(t, err)
	return result.Page
}

// writeRawPage writes a page file with a fixed id straight into dir, as a
// person hand-writing a page in a repo would.
func writeRawPage(t *testing.T, dir, name, id, body string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte("---\nid: "+id+"\n---\n"+body+"\n"), 0o600))
}

func (f fixture) projectPages(name string) string {
	return filepath.Join(f.wikiDir, "projects", name, "pages")
}

func (f fixture) localPages() string {
	return filepath.Join(f.wikiDir, "local", "pages")
}

// cachedGlobal is the global scope answering from a cache that holds one page
// at path with body.
func cachedGlobal(t *testing.T, path, body string) Backend {
	t.Helper()
	cache, err := wikiglobal.OpenCache(t.TempDir(), nil)
	require.NoError(t, err)
	at := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	page := &wiki.Page{ID: "wp-0123456789ab", Scope: wiki.Scope{Kind: wiki.KindGlobal}, Path: path, Title: "Runbook", Body: body, CreatedAt: at, UpdatedAt: at}
	require.NoError(t, cache.Store(page))
	return wikiglobal.NewBackend(nil, cache, nil)
}

// staleBackend is a global backend whose stale pages carry warning.
type staleBackend struct {
	*BackendMock
	warning string
}

// StaleWarning is the warning for a stale page.
func (b *staleBackend) StaleWarning() string { return b.warning }

// windowHub is a hub whose global scope is in its failure window.
func (f fixture) windowHub(caller Caller, global Backend) *Hub {
	return New(Config{WikiDir: f.wikiDir, Global: global, GlobalSkip: func() bool { return true }}, caller)
}

func backendOf(t *testing.T, h *Hub, s wiki.Scope) Backend {
	t.Helper()
	b, err := h.Backend(t.Context(), s)
	require.NoError(t, err)
	return b
}

func TestHub_Backend(t *testing.T) {
	t.Parallel()
	t.Run("a repo write prunes caches of checkouts that are gone", func(t *testing.T) {
		t.Parallel()
		writes := []struct {
			name    string
			write   func(ctx context.Context, b Backend, page *wiki.Page) error
			wantErr error
		}{
			{name: "put", write: func(ctx context.Context, b Backend, page *wiki.Page) error {
				_, err := b.Put(ctx, &wiki.PutRequest{ID: page.ID, Path: page.Path, Title: page.Title, Body: "changed"})
				return err
			}},
			{name: "put with a stale etag fails", wantErr: wiki.ErrConflict, write: func(ctx context.Context, b Backend, page *wiki.Page) error {
				_, err := b.Put(ctx, &wiki.PutRequest{ID: page.ID, Path: page.Path, Title: page.Title, Body: "changed", BaseETag: "stale"})
				return err
			}},
			{name: "move", write: func(ctx context.Context, b Backend, page *wiki.Page) error {
				_, err := b.Move(ctx, &wiki.MoveRequest{ID: page.ID, NewPath: "guides/y"})
				return err
			}},
			{name: "move to an invalid path fails", wantErr: wiki.ErrInvalid, write: func(ctx context.Context, b Backend, page *wiki.Page) error {
				_, err := b.Move(ctx, &wiki.MoveRequest{ID: page.ID, NewPath: "../escape"})
				return err
			}},
			{name: "delete", write: func(ctx context.Context, b Backend, page *wiki.Page) error {
				_, err := b.Delete(ctx, page.ID, "")
				return err
			}},
			{name: "delete with a stale etag fails", wantErr: wiki.ErrConflict, write: func(ctx context.Context, b Backend, page *wiki.Page) error {
				_, err := b.Delete(ctx, page.ID, "stale")
				return err
			}},
		}
		for _, tc := range writes {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				f := newFixture(t)
				b := backendOf(t, f.hub(Caller{Workspace: f.workspace(t, "a")}, nil), repoScope("a"))
				page := putPage(t, b, "guides/x", "body")
				stale := filepath.Join(f.wikiDir, "cache", "repo", "stale")
				require.NoError(t, os.MkdirAll(stale, 0o755))
				require.NoError(t, os.WriteFile(filepath.Join(stale, "checkout"), []byte(filepath.Join(f.root, "gone")), 0o600))
				err := tc.write(t.Context(), b, page)
				if tc.wantErr != nil {
					require.ErrorIs(t, err, tc.wantErr)
				} else {
					require.NoError(t, err)
				}
				_, err = os.Stat(stale)
				require.ErrorIs(t, err, os.ErrNotExist)
			})
		}
	})
	t.Run("a repo's cache is named by the hash of its checkout and records the checkout", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		checkout := filepath.Join(f.wsPath, "a")
		sum := sha256.Sum256([]byte(checkout))
		cache := filepath.Join(f.wikiDir, "cache", "repo", hex.EncodeToString(sum[:8]))
		h := f.hub(Caller{Workspace: f.workspace(t, "a")}, nil)
		backendOf(t, h, repoScope("a"))
		recorded, err := os.ReadFile(filepath.Join(cache, "checkout"))
		require.NoError(t, err)
		assert.Equal(t, checkout, string(recorded))
	})
	t.Run("a remote environment refuses project and local", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		h := f.hub(Caller{Remote: true, Project: "infra", Workspace: f.workspace(t, "a")}, nil)
		for _, s := range []wiki.Scope{projectScope("infra"), localScope} {
			_, err := h.Backend(t.Context(), s)
			var unreachable *wiki.UnreachableError
			require.ErrorAs(t, err, &unreachable)
			assert.Equal(t, "remote_environment", unreachable.Reason)
		}
		_, err := h.Backend(t.Context(), repoScope("a"))
		assert.NoError(t, err)
	})
	t.Run("global without configuration is not configured", func(t *testing.T) {
		t.Parallel()
		h := newFixture(t).hub(Caller{Person: true}, nil)
		_, err := h.Backend(t.Context(), wiki.Scope{Kind: wiki.KindGlobal})
		var unreachable *wiki.UnreachableError
		require.ErrorAs(t, err, &unreachable)
		assert.Equal(t, "not_configured", unreachable.Reason)
	})
}

func TestHub_Resolve(t *testing.T) {
	t.Parallel()
	t.Run("a bare path resolves in the repo before the project and names the other match", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		caller := Caller{Workspace: f.workspace(t, "a"), Project: "infra"}
		h := f.hub(caller, nil)
		putPage(t, backendOf(t, h, repoScope("a")), "guides/deploy", "repo")
		putPage(t, backendOf(t, h, projectScope("infra")), "guides/deploy", "project")
		_, page, warnings, err := h.ResolvePathOrRef(t.Context(), "guides/deploy")
		require.NoError(t, err)
		assert.Equal(t, repoScope("a"), page.Scope)
		require.Len(t, warnings, 1)
		assert.Contains(t, warnings[0], "project:infra")
	})
	t.Run("an id is found in the local scope", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		writeRawPage(t, f.localPages(), "a.md", "wp-111111111111", "local page")
		h := f.hub(Caller{Project: "infra"}, nil)
		_, page, warnings, err := h.Resolve(t.Context(), wiki.Ref{ID: "wp-111111111111"})
		require.NoError(t, err)
		assert.Equal(t, localScope, page.Scope)
		assert.Empty(t, warnings)
	})
	t.Run("an id shared by two scopes resolves to the first in order and warns", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		writeRawPage(t, f.localPages(), "a.md", "wp-111111111111", "local page")
		writeRawPage(t, f.projectPages("infra"), "a.md", "wp-111111111111", "project page")
		h := f.hub(Caller{Project: "infra"}, nil)
		_, page, warnings, err := h.Resolve(t.Context(), wiki.Ref{ID: "wp-111111111111"})
		require.NoError(t, err)
		assert.Equal(t, projectScope("infra"), page.Scope)
		require.Len(t, warnings, 1)
		assert.Contains(t, warnings[0], "local")
	})
	t.Run("in the failure window a bare path resolves to the cached global page", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		h := f.windowHub(Caller{Project: "infra"}, cachedGlobal(t, "ops/runbook", "deploy"))
		_, page, warnings, err := h.ResolvePathOrRef(t.Context(), "ops/runbook")
		require.NoError(t, err)
		assert.Equal(t, wiki.KindGlobal, page.Scope.Kind)
		assert.True(t, page.Stale)
		assert.Contains(t, warnings, "global wiki unreachable (recent_failure): served from the cache of pages read before")
	})
	t.Run("a stale page found in a scope carries that scope's warning", func(t *testing.T) {
		t.Parallel()
		global := &staleBackend{BackendMock: &BackendMock{ScopeFunc: func() wiki.Scope { return wiki.Scope{Kind: wiki.KindGlobal} }}, warning: "global wiki unreachable (dial): served from the cache of x"}
		global.GetFunc = func(context.Context, wiki.PageRef) (*wiki.Page, error) {
			return &wiki.Page{ID: "wp-0123456789ab", Scope: wiki.Scope{Kind: wiki.KindGlobal}, Path: "ops/a", Stale: true}, nil
		}
		h := newFixture(t).hub(Caller{Project: "infra"}, global)
		scope := wiki.Scope{Kind: wiki.KindGlobal}
		_, _, warnings, err := h.Resolve(t.Context(), wiki.Ref{Scope: &scope, Path: "ops/a"})
		require.NoError(t, err)
		assert.Equal(t, []string{global.warning}, warnings)
	})
	t.Run("a fresh page carries no stale warning", func(t *testing.T) {
		t.Parallel()
		global := &staleBackend{BackendMock: &BackendMock{ScopeFunc: func() wiki.Scope { return wiki.Scope{Kind: wiki.KindGlobal} }}, warning: "unused"}
		global.GetFunc = func(context.Context, wiki.PageRef) (*wiki.Page, error) {
			return &wiki.Page{ID: "wp-0123456789ab", Scope: wiki.Scope{Kind: wiki.KindGlobal}, Path: "ops/a"}, nil
		}
		h := newFixture(t).hub(Caller{Project: "infra"}, global)
		scope := wiki.Scope{Kind: wiki.KindGlobal}
		_, _, warnings, err := h.Resolve(t.Context(), wiki.Ref{Scope: &scope, Path: "ops/a"})
		require.NoError(t, err)
		assert.Empty(t, warnings)
	})
	t.Run("in the failure window a path the cache lacks is not found", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		h := f.windowHub(Caller{Project: "infra"}, cachedGlobal(t, "ops/other", "deploy"))
		_, _, _, err := h.ResolvePathOrRef(t.Context(), "ops/runbook")
		require.ErrorIs(t, err, wiki.ErrNotFound)
	})
	t.Run("a missing page is not found", func(t *testing.T) {
		t.Parallel()
		h := newFixture(t).hub(Caller{Project: "infra"}, nil)
		_, _, _, err := h.ResolvePathOrRef(t.Context(), "nope")
		assert.ErrorIs(t, err, wiki.ErrNotFound)
	})
	t.Run("a scoped ref reads only its scope, even when an earlier scope has the path", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		h := f.hub(Caller{Workspace: f.workspace(t, "a"), Project: "infra"}, nil)
		putPage(t, backendOf(t, h, repoScope("a")), "a", "repo")
		putPage(t, backendOf(t, h, projectScope("infra")), "a", "project")
		scope := projectScope("infra")
		_, page, warnings, err := h.Resolve(t.Context(), wiki.Ref{Scope: &scope, Path: "a"})
		require.NoError(t, err)
		assert.Equal(t, projectScope("infra"), page.Scope)
		assert.Empty(t, warnings)
	})
	t.Run("a scoped ref to another project is forbidden", func(t *testing.T) {
		t.Parallel()
		h := newFixture(t).hub(Caller{Project: "infra"}, nil)
		scope := projectScope("web")
		_, _, _, err := h.Resolve(t.Context(), wiki.Ref{Scope: &scope, Path: "a"})
		var forbidden *wiki.ForbiddenError
		require.ErrorAs(t, err, &forbidden)
		assert.Equal(t, "other_project", forbidden.Reason)
	})
}

func TestHub_Scopes(t *testing.T) {
	t.Parallel()
	t.Run("lists the visible scopes with their pages, and an unreachable global as offline", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		caller := Caller{Workspace: f.workspace(t, "a"), Project: "infra"}
		global := &BackendMock{
			ScopeFunc: func() wiki.Scope { return wiki.Scope{Kind: wiki.KindGlobal} },
			ListFunc: func(context.Context, wiki.ListOptions) (wiki.ListResult, error) {
				return wiki.ListResult{}, &wiki.UnreachableError{Reason: "dial"}
			},
		}
		h := f.hub(caller, global)
		putPage(t, backendOf(t, h, projectScope("infra")), "a", "one")
		statuses, warnings, err := h.Scopes(t.Context())
		require.NoError(t, err)
		require.Len(t, statuses, 4)
		assert.Equal(t, repoScope("a"), statuses[0].Scope)
		assert.Equal(t, filepath.Join(f.wsPath, "a", "docs", "wiki"), statuses[0].Dir)
		assert.Equal(t, 1, statuses[1].Pages)
		assert.Equal(t, "ok", statuses[2].Status)
		assert.Equal(t, statusOffline, statuses[3].Status)
		assert.Equal(t, "dial", statuses[3].Reason)
		assert.Equal(t, []string{"global wiki unreachable (dial)"}, warnings)
	})
}

func TestHub_RepoScopeForPeople(t *testing.T) {
	t.Parallel()
	t.Run("a person with a workspace sees its uncommitted repo pages in Scopes and Resolve", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		ws := f.workspace(t, "a")
		writeRawPage(t, filepath.Join(f.wsPath, "a", "docs", "wiki"), "note.md", "wp-0123456789ab", "agent wrote this, uncommitted")
		h := f.hub(Caller{Person: true, Workspace: ws}, nil)
		statuses, _, err := h.Scopes(t.Context())
		require.NoError(t, err)
		require.Equal(t, repoScope("a"), statuses[0].Scope)
		assert.Equal(t, 1, statuses[0].Pages)
		assert.True(t, statuses[0].Writable)
		scope := repoScope("a")
		_, page, _, err := h.Resolve(t.Context(), wiki.Ref{Scope: &scope, ID: "wp-0123456789ab"})
		require.NoError(t, err)
		assert.Contains(t, page.Body, "uncommitted")
	})
	t.Run("a person with no workspace still has no repo scope and is refused it", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		h := f.hub(Caller{Person: true}, nil)
		statuses, _, err := h.Scopes(t.Context())
		require.NoError(t, err)
		for _, status := range statuses {
			assert.NotEqual(t, wiki.KindRepo, status.Scope.Kind)
		}
		_, err = h.Backend(t.Context(), repoScope("a"))
		var forbidden *wiki.ForbiddenError
		require.ErrorAs(t, err, &forbidden)
		assert.Equal(t, "not_in_workspace", forbidden.Reason)
		require.ErrorAs(t, h.access(repoScope("a")), &forbidden)
		assert.Equal(t, "not_in_workspace", forbidden.Reason)
	})
	t.Run("two workspaces with the same repo id read their own checkouts", func(t *testing.T) {
		t.Parallel()
		first, second := newFixture(t), newFixture(t)
		writeRawPage(t, filepath.Join(first.wsPath, "a", "docs", "wiki"), "one.md", "wp-111111111111", "first")
		first.workspace(t, "a")
		second.workspace(t, "a")
		h1 := first.hub(Caller{Person: true, Workspace: first.workspace(t, "a")}, nil)
		h2 := second.hub(Caller{Person: true, Workspace: second.workspace(t, "a")}, nil)
		s1, _, err := h1.Scopes(t.Context())
		require.NoError(t, err)
		s2, _, err := h2.Scopes(t.Context())
		require.NoError(t, err)
		assert.Equal(t, 1, s1[0].Pages)
		assert.Equal(t, 0, s2[0].Pages)
	})
}

func TestHub_Backlinks(t *testing.T) {
	t.Parallel()
	t.Run("a local link into a project page is a backlink of it, and not an orphan", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		caller := Caller{Project: "infra"}
		h := f.hub(caller, nil)
		target := putPage(t, backendOf(t, h, projectScope("infra")), "a", "target")
		putPage(t, backendOf(t, h, projectScope("infra")), "lonely", "no links in")
		putPage(t, backendOf(t, h, localScope), "from-local", "See [[wiki:project:infra/a]].")
		edges, err := h.Backlinks(t.Context(), target)
		require.NoError(t, err)
		require.Len(t, edges, 1)
		assert.Equal(t, localScope, edges[0].From.Scope)
		result, _, err := h.Check(t.Context(), []wiki.Scope{projectScope("infra")}, false)
		require.NoError(t, err)
		require.Len(t, result.Orphans, 1)
		assert.Equal(t, "lonely", result.Orphans[0].Path)
	})
}

func TestHub_Outgoing(t *testing.T) {
	t.Parallel()
	t.Run("a link into another scope resolves through its table", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		h := f.hub(Caller{Project: "infra"}, nil)
		putPage(t, backendOf(t, h, projectScope("infra")), "a", "target")
		source := putPage(t, backendOf(t, h, localScope), "from-local", "[[wiki:project:infra/a]] [[missing]]")
		resolved, err := h.Outgoing(t.Context(), source)
		require.NoError(t, err)
		require.Len(t, resolved, 2)
		assert.Equal(t, links.StatusOK, resolved[0].Status)
		assert.Equal(t, projectScope("infra"), resolved[0].Scope)
		assert.Equal(t, links.StatusBroken, resolved[1].Status)
	})
}

func TestHub_Graph(t *testing.T) {
	t.Parallel()
	t.Run("an edge into another scope is kept only when that scope is named", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		h := f.hub(Caller{Project: "infra"}, nil)
		target := putPage(t, backendOf(t, h, projectScope("infra")), "a", "target")
		putPage(t, backendOf(t, h, localScope), "from-local", "See [[wiki:project:infra/a]].")
		local, err := h.Graph(t.Context(), []wiki.Scope{localScope}, links.GraphOptions{})
		require.NoError(t, err)
		assert.Empty(t, local.Edges)
		both, err := h.Graph(t.Context(), []wiki.Scope{localScope, projectScope("infra")}, links.GraphOptions{})
		require.NoError(t, err)
		require.Len(t, both.Edges, 1)
		assert.Equal(t, target.ID, both.Edges[0].To)
	})
}

func TestHub_Check(t *testing.T) {
	t.Parallel()
	t.Run("fixIDs gives a provisional page an id", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		dir := f.projectPages("infra")
		require.NoError(t, os.MkdirAll(dir, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "a.md"), []byte("---\ntitle: a\n---\nbody\n"), 0o600))
		h := f.hub(Caller{Project: "infra"}, nil)
		scopes := []wiki.Scope{projectScope("infra")}
		before, _, err := h.Check(t.Context(), scopes, false)
		require.NoError(t, err)
		require.Len(t, before.Provisional, 1)
		_, fixed, err := h.Check(t.Context(), scopes, true)
		require.NoError(t, err)
		require.Len(t, fixed, 1)
		assert.NotEmpty(t, fixed[0].ID)
		after, _, err := h.Check(t.Context(), scopes, false)
		require.NoError(t, err)
		assert.Empty(t, after.Provisional)
	})
}

func TestPruneRepoCaches(t *testing.T) {
	t.Parallel()
	t.Run("removes only the cache directories whose checkout is gone", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		cacheRoot := filepath.Join(f.wikiDir, "cache", "repo")
		live := filepath.Join(cacheRoot, "live")
		gone := filepath.Join(cacheRoot, "gone")
		require.NoError(t, os.MkdirAll(f.wsPath, 0o755))
		require.NoError(t, os.MkdirAll(live, 0o755))
		require.NoError(t, os.MkdirAll(gone, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(live, "checkout"), []byte(f.wsPath), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(gone, "checkout"), []byte(filepath.Join(f.root, "missing")), 0o600))
		require.NoError(t, pruneRepoCaches(cacheRoot))
		_, err := os.Stat(live)
		require.NoError(t, err)
		_, err = os.Stat(gone)
		assert.ErrorIs(t, err, os.ErrNotExist)
	})
}
