package cli

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/cache"
	"github.com/bobcob7/workspaces/internal/repo"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// stubPublished makes the cache hold two published branches of the repo: feat/a
// owned by workspace "buff" and feat/b by "gone", which no longer exists. The
// workspace "other" was started from feat/b.
func stubPublished(e *mockedApp) {
	e.cache.BranchesFunc = func(_ context.Context, id repo.ID) ([]cache.Branch, error) {
		return []cache.Branch{
			{ID: id, Name: "feat/b", Commit: "bbbbbbbbbb", Owner: "gone"},
			{ID: id, Name: "feat/a", Commit: "aaaaaaaaaa", Owner: "buff"},
			{ID: id, Name: "feat/c", Commit: "cccccccccc", Owner: "gone"},
		}, nil
	}
	e.store.ListFunc = func() ([]workspace.Workspace, error) {
		return []workspace.Workspace{
			publishWorkspace(),
			{ID: "other", Repos: []workspace.Repo{{ID: "github.com/bobcob7/buff-bear", RefKind: "cache-branch", Ref: "feat/b"}}},
			{ID: "plain", Repos: []workspace.Repo{{ID: "github.com/bobcob7/buff-bear", RefKind: "branch", Ref: "feat/c"}}},
		}, nil
	}
}

func TestApp_cacheRefsPublished(t *testing.T) {
	t.Run("has --published", func(t *testing.T) {
		app, _, _ := newTestApp()
		assertFlag(t, app.newCacheRefsCmd(), "published", "false")
	})
	t.Run("text lists owners, users and unused branches", func(t *testing.T) {
		e := newMockedApp()
		stubPublished(e)
		require.NoError(t, e.app.cachePublished(t.Context(), &parsed(t, "buff-bear")[0]))
		assert.Equal(t, "aaaaaaa  feat/a  owner buff\nbbbbbbb  feat/b  owner gone (gone)  started from by other\nccccccc  feat/c  owner gone (gone)  unused\n", e.stdout.String())
	})
	t.Run("json", func(t *testing.T) {
		e := newMockedApp()
		stubPublished(e)
		e.app.global.json = true
		require.NoError(t, e.app.cachePublished(t.Context(), &parsed(t, "buff-bear")[0]))
		assert.JSONEq(t, `{"id":"github.com/bobcob7/buff-bear","warnings":[],"branches":[
{"name":"feat/a","spec":"github.com/bobcob7/buff-bear@cache:feat/a","commit":"aaaaaaaaaa","owner":"buff","owner_exists":true,"started_from":[],"kept":true},
{"name":"feat/b","spec":"github.com/bobcob7/buff-bear@cache:feat/b","commit":"bbbbbbbbbb","owner":"gone","owner_exists":false,"started_from":["other"],"kept":true},
{"name":"feat/c","spec":"github.com/bobcob7/buff-bear@cache:feat/c","commit":"cccccccccc","owner":"gone","owner_exists":false,"started_from":[],"kept":false}]}`, e.stdout.String())
	})
	t.Run("none published is an empty list", func(t *testing.T) {
		e := newMockedApp()
		e.cache.BranchesFunc = func(context.Context, repo.ID) ([]cache.Branch, error) { return nil, nil }
		e.app.global.json = true
		require.NoError(t, e.app.cachePublished(t.Context(), &parsed(t, "buff-bear")[0]))
		assert.JSONEq(t, `{"id":"github.com/bobcob7/buff-bear","branches":[],"warnings":[]}`, e.stdout.String())
	})
	t.Run("a branch pushed without ws has no owner", func(t *testing.T) {
		e := newMockedApp()
		e.cache.BranchesFunc = func(_ context.Context, id repo.ID) ([]cache.Branch, error) {
			return []cache.Branch{{ID: id, Name: "x", Commit: "abcdef0123"}}, nil
		}
		require.NoError(t, e.app.cachePublished(t.Context(), &parsed(t, "buff-bear")[0]))
		assert.Equal(t, "abcdef0  x  owner no owner  unused\n", e.stdout.String())
	})
	t.Run("a repo that isn't cached is repo_not_found", func(t *testing.T) {
		e := newMockedApp()
		e.cache.BranchesFunc = func(context.Context, repo.ID) ([]cache.Branch, error) {
			return nil, cache.ErrRepoNotFound
		}
		requireCode(t, codeRepoNotFound, e.app.cachePublished(t.Context(), &parsed(t, "buff-bear")[0]))
	})
}

func TestApp_machinePublished(t *testing.T) {
	t.Run("lists the branches of the repo the directory is in, as JSON", func(t *testing.T) {
		e := newPublishApp(t, "/cfg/workspaces/buff/buff-bear/internal")
		stubPublished(e)
		require.Equal(t, exitOK, runMachine(t, e, "--json", "machine", "published"), e.stderr.String())
		require.Len(t, e.cache.BranchesCalls(), 1)
		assert.Equal(t, "github.com/bobcob7/buff-bear", e.cache.BranchesCalls()[0].ID.String())
		assert.Contains(t, e.stdout.String(), `"name":"feat/a"`)
		assert.Contains(t, e.stdout.String(), `"owner_exists":true`)
	})
	t.Run("--repo picks the repo", func(t *testing.T) {
		e := newPublishApp(t, "/cfg/workspaces/buff")
		stubPublished(e)
		require.Equal(t, exitOK, runMachine(t, e, "--json", "machine", "published", "--repo", "api"), e.stderr.String())
		assert.Equal(t, "github.com/bobcob7/api", e.cache.BranchesCalls()[0].ID.String())
	})
	t.Run("outside a workspace is outside_workspace", func(t *testing.T) {
		e := newPublishApp(t, "/elsewhere")
		assert.Equal(t, exitUsage, runMachine(t, e, "machine", "published"))
		assert.Empty(t, e.cache.BranchesCalls())
	})
	t.Run("takes no arguments", func(t *testing.T) {
		app, _, _ := newTestApp()
		cmd := app.newMachinePublishedCmd()
		requireUsageError(t, cmd.Args(cmd, []string{"x"}))
	})
}
