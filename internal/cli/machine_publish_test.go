package cli

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/cache"
	"github.com/bobcob7/workspaces/internal/git"
	"github.com/bobcob7/workspaces/internal/repo"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// publishWorkspace is a workspace of two repos, api and buff-bear, under
// /cfg/workspaces/buff.
func publishWorkspace() workspace.Workspace {
	return workspace.Workspace{ID: "buff", Path: "/cfg/workspaces/buff", Repos: []workspace.Repo{
		{ID: "github.com/bobcob7/buff-bear", Path: "buff-bear"},
		{ID: "github.com/bobcob7/api", Path: "api"},
	}}
}

// newPublishApp is a test App whose working directory is dir. Only the
// workspace publishWorkspace contains a directory.
func newPublishApp(t *testing.T, dir string) *mockedApp {
	t.Helper()
	e := newMockedApp()
	ws := publishWorkspace()
	e.store.ContainingFunc = func(d string) (workspace.Workspace, error) {
		if strings.HasPrefix(d, ws.Path) {
			return ws, nil
		}
		return workspace.Workspace{}, workspace.ErrNotFound
	}
	e.app.getwd = func() (string, error) { return dir, nil }
	e.cache.PublishFunc = func(_ context.Context, id repo.ID, name, _, owner string, _ bool) (cache.PublishedBranch, error) {
		return cache.PublishedBranch{Branch: cache.Branch{ID: id, Name: name, Commit: "3f2a9c1", Owner: owner}, Created: true}, nil
	}
	return e
}

func TestPublishRepo(t *testing.T) {
	ws := publishWorkspace()
	t.Run("the only repo is published from anywhere in the workspace", func(t *testing.T) {
		one := workspace.Workspace{ID: "buff", Path: "/cfg/workspaces/buff", Repos: []workspace.Repo{{ID: "github.com/bobcob7/api", Path: "api"}}}
		r, err := publishRepo(&one, "/cfg/workspaces/buff/elsewhere", "")
		require.NoError(t, err)
		assert.Equal(t, "github.com/bobcob7/api", r.ID)
	})
	t.Run("the repo containing the directory is published", func(t *testing.T) {
		r, err := publishRepo(&ws, "/cfg/workspaces/buff/api/internal", "")
		require.NoError(t, err)
		assert.Equal(t, "github.com/bobcob7/api", r.ID)
	})
	t.Run("the repo's own directory is inside it", func(t *testing.T) {
		r, err := publishRepo(&ws, "/cfg/workspaces/buff/api", "")
		require.NoError(t, err)
		assert.Equal(t, "github.com/bobcob7/api", r.ID)
	})
	t.Run("a relative directory is not inside any repo", func(t *testing.T) {
		_, err := publishRepo(&ws, "api", "")
		requireCode(t, codeUsage, err)
	})
	t.Run("outside every repo is a usage error", func(t *testing.T) {
		_, err := publishRepo(&ws, "/cfg/workspaces/buff", "")
		requireCode(t, codeUsage, err)
	})
	t.Run("a sibling whose name starts with a repo's is not inside it", func(t *testing.T) {
		_, err := publishRepo(&ws, "/cfg/workspaces/buff/apix", "")
		requireCode(t, codeUsage, err)
	})
	t.Run("--repo names a repo by its id", func(t *testing.T) {
		r, err := publishRepo(&ws, "/cfg/workspaces/buff/buff-bear", "github.com/bobcob7/api")
		require.NoError(t, err)
		assert.Equal(t, "github.com/bobcob7/api", r.ID)
	})
	t.Run("--repo names a repo by its path", func(t *testing.T) {
		r, err := publishRepo(&ws, "/cfg/workspaces/buff", "./buff-bear/")
		require.NoError(t, err)
		assert.Equal(t, "github.com/bobcob7/buff-bear", r.ID)
	})
	t.Run("--repo names a repo by the end of its id", func(t *testing.T) {
		r, err := publishRepo(&ws, "/cfg/workspaces/buff", "bobcob7/api")
		require.NoError(t, err)
		assert.Equal(t, "github.com/bobcob7/api", r.ID)
	})
	t.Run("--repo must match whole segments of the id's end", func(t *testing.T) {
		_, err := publishRepo(&ws, "/cfg/workspaces/buff", "ob7/api")
		requireCode(t, codeRepoNotFound, err)
		_, err = publishRepo(&ws, "/cfg/workspaces/buff", "pi")
		requireCode(t, codeRepoNotFound, err)
	})
	t.Run("an unknown --repo is repo_not_found", func(t *testing.T) {
		_, err := publishRepo(&ws, "/cfg/workspaces/buff/api", "nope")
		requireCode(t, codeRepoNotFound, err)
	})
	t.Run("a --repo naming two repos is repo_ambiguous", func(t *testing.T) {
		two := workspace.Workspace{ID: "buff", Path: "/cfg/workspaces/buff", Repos: []workspace.Repo{
			{ID: "github.com/bobcob7/api", Path: "a"},
			{ID: "gitlab.com/bobcob7/api", Path: "b"},
		}}
		_, err := publishRepo(&two, "/cfg/workspaces/buff", "bobcob7/api")
		requireCode(t, codeRepoAmbiguous, err)
	})
	t.Run("a workspace without repos is a usage error", func(t *testing.T) {
		_, err := publishRepo(&workspace.Workspace{ID: "buff", Path: "/cfg/workspaces/buff"}, "/cfg/workspaces/buff", "")
		requireCode(t, codeUsage, err)
	})
}

func TestPublishArgs(t *testing.T) {
	app, _, _ := newTestApp()
	cmd := app.newMachinePublishCmd()
	t.Run("has --repo and --force", func(t *testing.T) {
		assertFlag(t, cmd, "repo", "")
		assertFlag(t, cmd, "force", "false")
	})
	t.Run("takes exactly one branch name", func(t *testing.T) {
		requireUsageError(t, cmd.Args(cmd, nil))
		requireUsageError(t, cmd.Args(cmd, []string{"a", "b"}))
		require.NoError(t, cmd.Args(cmd, []string{"feat/x"}))
	})
}

func TestApp_machinePublish(t *testing.T) {
	t.Run("publishes the checkout the directory is in, owned by the workspace", func(t *testing.T) {
		e := newPublishApp(t, "/cfg/workspaces/buff/api/internal")
		require.NoError(t, e.app.machinePublish(t.Context(), &machinePublishOptions{}, "feat/x"))
		require.Len(t, e.cache.PublishCalls(), 1)
		call := e.cache.PublishCalls()[0]
		assert.Equal(t, "github.com/bobcob7/api", call.ID.String())
		assert.Equal(t, "feat/x", call.Name)
		assert.Equal(t, "/cfg/workspaces/buff/api", call.SrcDir)
		assert.Equal(t, "buff", call.Owner)
		assert.False(t, call.Force)
		assert.Equal(t, "published  github.com/bobcob7/api@cache:feat/x  3f2a9c1\n", e.stdout.String())
	})
	t.Run("--repo and --force are passed on", func(t *testing.T) {
		e := newPublishApp(t, "/cfg/workspaces/buff")
		require.Equal(t, exitOK, runMachine(t, e, "machine", "publish", "--repo", "buff-bear", "--force", "feat/x"), e.stderr.String())
		call := e.cache.PublishCalls()[0]
		assert.Equal(t, "github.com/bobcob7/buff-bear", call.ID.String())
		assert.Equal(t, "/cfg/workspaces/buff/buff-bear", call.SrcDir)
		assert.True(t, call.Force)
	})
	t.Run("moving an existing branch says updated", func(t *testing.T) {
		e := newPublishApp(t, "/cfg/workspaces/buff/api")
		e.cache.PublishFunc = func(_ context.Context, id repo.ID, name, _, owner string, _ bool) (cache.PublishedBranch, error) {
			return cache.PublishedBranch{Branch: cache.Branch{ID: id, Name: name, Commit: "9d0e1f", Owner: owner}}, nil
		}
		require.NoError(t, e.app.machinePublish(t.Context(), &machinePublishOptions{}, "feat/x"))
		assert.Equal(t, "updated  github.com/bobcob7/api@cache:feat/x  9d0e1f\n", e.stdout.String())
	})
	t.Run("JSON, which agent commands always print", func(t *testing.T) {
		e := newPublishApp(t, "/cfg/workspaces/buff/api")
		require.Equal(t, exitOK, runMachine(t, e, "--json", "machine", "publish", "feat/x"), e.stderr.String())
		assert.JSONEq(t, `{"repo":"github.com/bobcob7/api","name":"feat/x","commit":"3f2a9c1","owner":"buff","created":true,"spec":"github.com/bobcob7/api@cache:feat/x","warnings":[]}`, e.stdout.String())
	})
	t.Run("outside a workspace is outside_workspace", func(t *testing.T) {
		e := newPublishApp(t, "/elsewhere")
		assert.Equal(t, exitUsage, runMachine(t, e, "machine", "publish", "feat/x"))
		assert.Empty(t, e.cache.PublishCalls())
	})
	t.Run("a publish that isn't a fast-forward is git_failed", func(t *testing.T) {
		e := newPublishApp(t, "/cfg/workspaces/buff/api")
		e.cache.PublishFunc = func(context.Context, repo.ID, string, string, string, bool) (cache.PublishedBranch, error) {
			return cache.PublishedBranch{}, fmt.Errorf("publishing: %w", cache.ErrNotFastForward)
		}
		requireCode(t, codeGitFailed, e.app.machinePublish(t.Context(), &machinePublishOptions{}, "feat/x"))
	})
	t.Run("another owner's branch is git_failed", func(t *testing.T) {
		e := newPublishApp(t, "/cfg/workspaces/buff/api")
		e.cache.PublishFunc = func(context.Context, repo.ID, string, string, string, bool) (cache.PublishedBranch, error) {
			return cache.PublishedBranch{}, fmt.Errorf("publishing: %w", cache.ErrNotOwner)
		}
		requireCode(t, codeGitFailed, e.app.machinePublish(t.Context(), &machinePublishOptions{}, "feat/x"))
	})
	t.Run("an invalid branch name is a usage error", func(t *testing.T) {
		e := newPublishApp(t, "/cfg/workspaces/buff/api")
		e.cache.PublishFunc = func(context.Context, repo.ID, string, string, string, bool) (cache.PublishedBranch, error) {
			return cache.PublishedBranch{}, fmt.Errorf("publishing: %w", cache.ErrInvalidBranchName)
		}
		requireCode(t, codeUsage, e.app.machinePublish(t.Context(), &machinePublishOptions{}, "x~3"))
	})
	t.Run("a repo id in the record that doesn't parse is an error", func(t *testing.T) {
		e := newPublishApp(t, "/cfg/workspaces/buff/api")
		e.store.ContainingFunc = func(string) (workspace.Workspace, error) {
			return workspace.Workspace{ID: "buff", Path: "/cfg/workspaces/buff", Repos: []workspace.Repo{{ID: "not a repo id", Path: "api"}}}, nil
		}
		err := e.app.machinePublish(t.Context(), &machinePublishOptions{}, "feat/x")
		require.Error(t, err)
		require.ErrorContains(t, err, "reading repo not a repo id of workspace buff")
		assert.Empty(t, e.cache.PublishCalls())
	})
	t.Run("a repo the cache doesn't hold is repo_not_found", func(t *testing.T) {
		e := newPublishApp(t, "/cfg/workspaces/buff/api")
		e.cache.PublishFunc = func(context.Context, repo.ID, string, string, string, bool) (cache.PublishedBranch, error) {
			return cache.PublishedBranch{}, fmt.Errorf("%w: not cached", cache.ErrRepoNotFound)
		}
		requireCode(t, codeRepoNotFound, e.app.machinePublish(t.Context(), &machinePublishOptions{}, "feat/x"))
	})
	t.Run("a git failure is git_failed", func(t *testing.T) {
		e := newPublishApp(t, "/cfg/workspaces/buff/api")
		e.cache.PublishFunc = func(context.Context, repo.ID, string, string, string, bool) (cache.PublishedBranch, error) {
			return cache.PublishedBranch{}, &git.CommandError{Args: []string{"push"}, Err: errTest}
		}
		requireCode(t, codeGitFailed, e.app.machinePublish(t.Context(), &machinePublishOptions{}, "feat/x"))
	})
	t.Run("an unknown --repo fails before publishing", func(t *testing.T) {
		e := newPublishApp(t, "/cfg/workspaces/buff/api")
		assert.Equal(t, exitNotFound, runMachine(t, e, "machine", "publish", "--repo", "nope", "feat/x"))
		assert.Empty(t, e.cache.PublishCalls())
	})
}
