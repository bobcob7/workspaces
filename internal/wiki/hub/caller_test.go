package hub

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/wiki"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// makeProjectDirs creates the project directories names under the wiki directory.
func (f fixture) makeProjectDirs(t *testing.T, names ...string) {
	t.Helper()
	for _, name := range names {
		require.NoError(t, os.MkdirAll(filepath.Join(f.wikiDir, "projects", name), 0o755))
	}
}

func globalMock() *BackendMock {
	return &BackendMock{ScopeFunc: func() wiki.Scope { return wiki.Scope{Kind: wiki.KindGlobal} }}
}

func TestHub_VisibleScopes(t *testing.T) {
	t.Parallel()
	t.Run("an agent sees its repos, its project, then local", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		caller := Caller{Workspace: f.workspace(t, "a", "b"), Project: "infra"}
		got, err := f.hub(caller, nil).visibleScopes()
		require.NoError(t, err)
		assert.Equal(t, []wiki.Scope{repoScope("a"), repoScope("b"), projectScope("infra"), localScope}, got)
	})
	t.Run("global follows local when configured", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		caller := Caller{Workspace: f.workspace(t, "a"), Project: "infra"}
		got, err := f.hub(caller, globalMock()).visibleScopes()
		require.NoError(t, err)
		assert.Equal(t, []wiki.Scope{repoScope("a"), projectScope("infra"), localScope, {Kind: wiki.KindGlobal}}, got)
	})
	t.Run("an agent with no project sees no project", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		got, err := f.hub(Caller{Workspace: f.workspace(t, "a")}, nil).visibleScopes()
		require.NoError(t, err)
		assert.Equal(t, []wiki.Scope{repoScope("a"), localScope}, got)
	})
	t.Run("a repo whose checkout is missing is not visible", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		ws := f.workspace(t, "a")
		ws.Repos = append(ws.Repos, workspace.Repo{ID: repoID("missing"), Path: "missing"})
		got, err := f.hub(Caller{Workspace: ws}, nil).visibleScopes()
		require.NoError(t, err)
		assert.Equal(t, []wiki.Scope{repoScope("a"), localScope}, got)
	})
	t.Run("a person sees its repos and every project with a directory, by name", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.makeProjectDirs(t, "infra", "alpha", "Not_Valid")
		caller := Caller{Person: true, Workspace: f.workspace(t, "a"), Project: "infra"}
		got, err := f.hub(caller, nil).visibleScopes()
		require.NoError(t, err)
		assert.Equal(t, []wiki.Scope{repoScope("a"), projectScope("infra"), projectScope("alpha"), localScope}, got)
	})
	t.Run("a person with no workspace sees every project by name", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.makeProjectDirs(t, "infra", "alpha")
		got, err := f.hub(Caller{Person: true}, nil).visibleScopes()
		require.NoError(t, err)
		assert.Equal(t, []wiki.Scope{projectScope("alpha"), projectScope("infra"), localScope}, got)
	})
}

func TestHub_Access(t *testing.T) {
	t.Parallel()
	t.Run("an agent cannot use another project", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		h := f.hub(Caller{Workspace: f.workspace(t, "a"), Project: "infra"}, nil)
		_, err := h.Backend(context.Background(), projectScope("other"))
		var forbidden *wiki.ForbiddenError
		require.ErrorAs(t, err, &forbidden)
		assert.Equal(t, "other_project", forbidden.Reason)
	})
	t.Run("an agent cannot use a repo outside its workspace", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		h := f.hub(Caller{Workspace: f.workspace(t, "a"), Project: "infra"}, nil)
		var forbidden *wiki.ForbiddenError
		require.ErrorAs(t, h.access(repoScope("z")), &forbidden)
		assert.Equal(t, "not_in_workspace", forbidden.Reason)
		_, err := h.Backend(context.Background(), repoScope("z"))
		require.ErrorAs(t, err, &forbidden)
	})
	t.Run("a person can use any project", func(t *testing.T) {
		t.Parallel()
		h := newFixture(t).hub(Caller{Person: true}, nil)
		_, err := h.Backend(context.Background(), projectScope("other"))
		assert.NoError(t, err)
	})
}
