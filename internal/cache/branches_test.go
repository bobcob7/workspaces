package cache

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/git"
	"github.com/bobcob7/workspaces/internal/gittest"
	"github.com/bobcob7/workspaces/internal/repo"
)

// workspaceClone clones id's cached repo the way a workspace does, with the
// cache as remote "cache", and commits once so there is something to publish.
func workspaceClone(t *testing.T, c *Cache, up *gittest.Upstream, id repo.ID) string {
	t.Helper()
	parent := t.TempDir()
	dir := filepath.Join(parent, "ws")
	up.Git(t, parent, "clone", "-q", "-o", "cache", c.Path(id), dir)
	up.Git(t, dir, "commit", "-q", "--allow-empty", "-m", "work")
	return dir
}

// headOf gives the commit HEAD points at in dir.
func headOf(t *testing.T, up *gittest.Upstream, dir string) string {
	t.Helper()
	return up.Git(t, dir, "rev-parse", "HEAD")
}

func TestCache_Publish(t *testing.T) {
	t.Parallel()
	t.Run("publishes a new branch", func(t *testing.T) {
		t.Parallel()
		c, up := newGitCache(t)
		id := addRepo(t, c, up)
		ws := workspaceClone(t, c, up, id)
		got, err := c.Publish(t.Context(), id, "feat/x-t1", ws, "ws-1", false)
		require.NoError(t, err)
		assert.Equal(t, PublishedBranch{Branch: Branch{ID: id, Name: "feat/x-t1", Commit: headOf(t, up, ws), Owner: "ws-1"}, Created: true}, got)
	})
	t.Run("moves a published branch on a fast-forward", func(t *testing.T) {
		t.Parallel()
		c, up := newGitCache(t)
		id := addRepo(t, c, up)
		ws := workspaceClone(t, c, up, id)
		_, err := c.Publish(t.Context(), id, "feat/x-t1", ws, "ws-1", false)
		require.NoError(t, err)
		up.Git(t, ws, "commit", "-q", "--allow-empty", "-m", "more")
		got, err := c.Publish(t.Context(), id, "feat/x-t1", ws, "ws-1", false)
		require.NoError(t, err)
		assert.False(t, got.Created)
		assert.Equal(t, headOf(t, up, ws), got.Branch.Commit)
	})
	t.Run("refuses a rewrite without force", func(t *testing.T) {
		t.Parallel()
		c, up := newGitCache(t)
		id := addRepo(t, c, up)
		ws := workspaceClone(t, c, up, id)
		_, err := c.Publish(t.Context(), id, "feat/x-t1", ws, "ws-1", false)
		require.NoError(t, err)
		up.Git(t, ws, "commit", "-q", "--amend", "--allow-empty", "-m", "rewritten")
		_, err = c.Publish(t.Context(), id, "feat/x-t1", ws, "ws-1", false)
		assert.ErrorIs(t, err, ErrNotFastForward)
	})
	t.Run("replaces a rewrite with force", func(t *testing.T) {
		t.Parallel()
		c, up := newGitCache(t)
		id := addRepo(t, c, up)
		ws := workspaceClone(t, c, up, id)
		_, err := c.Publish(t.Context(), id, "feat/x-t1", ws, "ws-1", false)
		require.NoError(t, err)
		up.Git(t, ws, "commit", "-q", "--amend", "--allow-empty", "-m", "rewritten")
		got, err := c.Publish(t.Context(), id, "feat/x-t1", ws, "ws-1", true)
		require.NoError(t, err)
		assert.Equal(t, headOf(t, up, ws), got.Branch.Commit)
	})
	t.Run("rejects an invalid name", func(t *testing.T) {
		t.Parallel()
		c, up := newGitCache(t)
		id := addRepo(t, c, up)
		ws := workspaceClone(t, c, up, id)
		for _, name := range []string{"", "-x", "a..b", "a b", "x.lock"} {
			_, err := c.Publish(t.Context(), id, name, ws, "ws-1", false)
			assert.ErrorContains(t, err, "invalid cache branch name", name)
		}
	})
	t.Run("refuses a repo that isn't cached", func(t *testing.T) {
		t.Parallel()
		c, _ := newGitCache(t)
		_, err := c.Publish(t.Context(), testID(t, "o", "n"), "feat", t.TempDir(), "ws-1", false)
		assert.ErrorIs(t, err, ErrRepoNotFound)
	})
	t.Run("reports a failed name check", func(t *testing.T) {
		t.Parallel()
		g := &gitRunnerMock{RunFunc: func(context.Context, string, ...string) ([]byte, error) { return nil, errTest }}
		c := newTestCache(t, g)
		fakeEntry(t, c, testID(t, "o", "n"))
		_, err := c.Publish(t.Context(), testID(t, "o", "n"), "feat", t.TempDir(), "ws-1", false)
		assert.ErrorIs(t, err, errTest)
	})
	t.Run("reports a failed push", func(t *testing.T) {
		t.Parallel()
		g := publishMock(errTest, nil)
		c := newTestCache(t, g)
		fakeEntry(t, c, testID(t, "o", "n"))
		_, err := c.Publish(t.Context(), testID(t, "o", "n"), "feat", t.TempDir(), "ws-1", false)
		require.ErrorIs(t, err, errTest)
		assert.NotErrorIs(t, err, ErrNotFastForward)
	})
	t.Run("reports a failed owner record", func(t *testing.T) {
		t.Parallel()
		c := newTestCache(t, publishMock(nil, errTest))
		fakeEntry(t, c, testID(t, "o", "n"))
		_, err := c.Publish(t.Context(), testID(t, "o", "n"), "feat", t.TempDir(), "ws-1", false)
		assert.ErrorIs(t, err, errTest)
	})
}

// publishMock is a git runner for Publish. The name check passes, the branch
// doesn't exist yet, and the push fails with pushErr; the owner record fails
// with cfgErr.
func publishMock(pushErr, cfgErr error) *gitRunnerMock {
	return &gitRunnerMock{RunFunc: func(_ context.Context, _ string, args ...string) ([]byte, error) {
		switch args[0] {
		case "check-ref-format":
			return nil, nil
		case "rev-parse":
			return nil, &git.CommandError{ExitCode: 1}
		case "push":
			return nil, pushErr
		}
		return nil, cfgErr
	}}
}

func TestCache_Branches(t *testing.T) {
	t.Parallel()
	t.Run("lists published branches with their owners", func(t *testing.T) {
		t.Parallel()
		c, up := newGitCache(t)
		id := addRepo(t, c, up)
		ws := workspaceClone(t, c, up, id)
		published, err := c.Publish(t.Context(), id, "feat/x-t1", ws, "ws-1", false)
		require.NoError(t, err)
		branches, err := c.Branches(t.Context(), id)
		require.NoError(t, err)
		assert.Equal(t, []Branch{published.Branch}, branches)
	})
	t.Run("lists a branch pushed without ws with no owner", func(t *testing.T) {
		t.Parallel()
		c, up := newGitCache(t)
		id := addRepo(t, c, up)
		ws := workspaceClone(t, c, up, id)
		up.Git(t, ws, "push", "-q", "cache", "HEAD:refs/ws/branches/raw")
		branches, err := c.Branches(t.Context(), id)
		require.NoError(t, err)
		require.Len(t, branches, 1)
		assert.Empty(t, branches[0].Owner)
	})
	t.Run("lists nothing when no branch is published", func(t *testing.T) {
		t.Parallel()
		c, up := newGitCache(t)
		id := addRepo(t, c, up)
		branches, err := c.Branches(t.Context(), id)
		require.NoError(t, err)
		assert.Empty(t, branches)
	})
	t.Run("refuses a repo that isn't cached", func(t *testing.T) {
		t.Parallel()
		c, _ := newGitCache(t)
		_, err := c.Branches(t.Context(), testID(t, "o", "n"))
		assert.ErrorIs(t, err, ErrRepoNotFound)
	})
	t.Run("reports a failed listing", func(t *testing.T) {
		t.Parallel()
		c := newTestCache(t, failingGit())
		fakeEntry(t, c, testID(t, "o", "n"))
		_, err := c.Branches(t.Context(), testID(t, "o", "n"))
		assert.ErrorIs(t, err, errTest)
	})
	t.Run("reports an owner read that fails for another reason", func(t *testing.T) {
		t.Parallel()
		g := &gitRunnerMock{RunFunc: func(_ context.Context, _ string, args ...string) ([]byte, error) {
			if args[0] == "for-each-ref" {
				return []byte("refs/ws/branches/x\x00abc\n"), nil
			}
			return nil, errTest
		}}
		c := newTestCache(t, g)
		fakeEntry(t, c, testID(t, "o", "n"))
		_, err := c.Branches(t.Context(), testID(t, "o", "n"))
		assert.ErrorIs(t, err, errTest)
	})
}

func TestCache_resolvePublished(t *testing.T) {
	t.Parallel()
	t.Run("resolves cache:name to the published commit", func(t *testing.T) {
		t.Parallel()
		c, up := newGitCache(t)
		id := addRepo(t, c, up)
		ws := workspaceClone(t, c, up, id)
		_, err := c.Publish(t.Context(), id, "feat/x-t1", ws, "ws-1", false)
		require.NoError(t, err)
		ref, err := c.ResolveRef(t.Context(), id, "cache:feat/x-t1")
		require.NoError(t, err)
		assert.Equal(t, Ref{Name: "feat/x-t1", Kind: RefCacheBranch, Commit: headOf(t, up, ws)}, ref)
	})
	t.Run("a bare name doesn't resolve a published branch", func(t *testing.T) {
		t.Parallel()
		c, up := newGitCache(t)
		id := addRepo(t, c, up)
		ws := workspaceClone(t, c, up, id)
		_, err := c.Publish(t.Context(), id, "feat/x-t1", ws, "ws-1", false)
		require.NoError(t, err)
		_, err = c.ResolveRef(t.Context(), id, "feat/x-t1")
		assert.ErrorIs(t, err, ErrRefNotFound)
	})
	t.Run("an upstream branch of the same name isn't shadowed", func(t *testing.T) {
		t.Parallel()
		c, up := newGitCache(t)
		id := addRepo(t, c, up)
		upstream := up.Commit(t, "o", "n", "refs/heads/feat/x-t1")
		require.NoError(t, c.Fetch(t.Context(), id))
		ws := workspaceClone(t, c, up, id)
		_, err := c.Publish(t.Context(), id, "feat/x-t1", ws, "ws-1", false)
		require.NoError(t, err)
		branch, err := c.ResolveRef(t.Context(), id, "feat/x-t1")
		require.NoError(t, err)
		assert.Equal(t, Ref{Name: "feat/x-t1", Kind: RefBranch, Commit: upstream}, branch)
		published, err := c.ResolveRef(t.Context(), id, "cache:feat/x-t1")
		require.NoError(t, err)
		assert.Equal(t, headOf(t, up, ws), published.Commit)
	})
	t.Run("a published branch survives a fetch", func(t *testing.T) {
		t.Parallel()
		c, up := newGitCache(t)
		id := addRepo(t, c, up)
		ws := workspaceClone(t, c, up, id)
		_, err := c.Publish(t.Context(), id, "feat/x-t1", ws, "ws-1", false)
		require.NoError(t, err)
		require.NoError(t, c.Fetch(t.Context(), id))
		ref, err := c.ResolveRef(t.Context(), id, "cache:feat/x-t1")
		require.NoError(t, err)
		assert.Equal(t, headOf(t, up, ws), ref.Commit)
	})
	t.Run("reports a missing published branch", func(t *testing.T) {
		t.Parallel()
		c, up := newGitCache(t)
		id := addRepo(t, c, up)
		_, err := c.ResolveRef(t.Context(), id, "cache:nope")
		assert.ErrorIs(t, err, ErrRefNotFound)
	})
	t.Run("reports a failed lookup", func(t *testing.T) {
		t.Parallel()
		c := newTestCache(t, failingGit())
		fakeEntry(t, c, testID(t, "o", "n"))
		_, err := c.ResolveRef(t.Context(), testID(t, "o", "n"), "cache:x")
		assert.ErrorIs(t, err, errTest)
	})
}

// keepNoBranch keeps no published branch.
func keepNoBranch(Branch) (bool, error) { return false, nil }

func TestCache_PruneBranches(t *testing.T) {
	t.Parallel()
	t.Run("deletes an unkept branch and its owner record", func(t *testing.T) {
		t.Parallel()
		c, up := newGitCache(t)
		id := addRepo(t, c, up)
		ws := workspaceClone(t, c, up, id)
		published, err := c.Publish(t.Context(), id, "feat/x-t1", ws, "ws-1", false)
		require.NoError(t, err)
		pruned, err := c.PruneBranches(t.Context(), keepNoBranch, false)
		require.NoError(t, err)
		assert.Equal(t, []PrunedBranch{{ID: id, Name: "feat/x-t1", Commit: published.Branch.Commit}}, pruned)
		branches, err := c.Branches(t.Context(), id)
		require.NoError(t, err)
		assert.Empty(t, branches)
		_, err = c.git.Run(t.Context(), c.Path(id), "config", "--get", "ws-branch.feat/x-t1.owner")
		assert.Error(t, err)
	})
	t.Run("deletes a branch pushed without an owner", func(t *testing.T) {
		t.Parallel()
		c, up := newGitCache(t)
		id := addRepo(t, c, up)
		ws := workspaceClone(t, c, up, id)
		up.Git(t, ws, "push", "-q", "cache", "HEAD:refs/ws/branches/raw")
		pruned, err := c.PruneBranches(t.Context(), keepNoBranch, false)
		require.NoError(t, err)
		assert.Len(t, pruned, 1)
		branches, err := c.Branches(t.Context(), id)
		require.NoError(t, err)
		assert.Empty(t, branches)
	})
	t.Run("keeps a branch the keep check needs", func(t *testing.T) {
		t.Parallel()
		c, up := newGitCache(t)
		id := addRepo(t, c, up)
		ws := workspaceClone(t, c, up, id)
		_, err := c.Publish(t.Context(), id, "feat/x-t1", ws, "ws-1", false)
		require.NoError(t, err)
		keep := func(b Branch) (bool, error) { return b.Owner == "ws-1", nil }
		pruned, err := c.PruneBranches(t.Context(), keep, false)
		require.NoError(t, err)
		assert.Empty(t, pruned)
	})
	t.Run("dry run deletes nothing", func(t *testing.T) {
		t.Parallel()
		c, up := newGitCache(t)
		id := addRepo(t, c, up)
		ws := workspaceClone(t, c, up, id)
		_, err := c.Publish(t.Context(), id, "feat/x-t1", ws, "ws-1", false)
		require.NoError(t, err)
		pruned, err := c.PruneBranches(t.Context(), keepNoBranch, true)
		require.NoError(t, err)
		assert.Len(t, pruned, 1)
		branches, err := c.Branches(t.Context(), id)
		require.NoError(t, err)
		assert.Len(t, branches, 1)
		_, err = c.git.Run(t.Context(), c.Path(id), "config", "--get", "ws-branch.feat/x-t1.owner")
		assert.NoError(t, err)
	})
	t.Run("a keep error stops pruning", func(t *testing.T) {
		t.Parallel()
		c, up := newGitCache(t)
		id := addRepo(t, c, up)
		ws := workspaceClone(t, c, up, id)
		_, err := c.Publish(t.Context(), id, "feat/x-t1", ws, "ws-1", false)
		require.NoError(t, err)
		keep := func(Branch) (bool, error) { return false, errTest }
		_, err = c.PruneBranches(t.Context(), keep, false)
		require.ErrorIs(t, err, errTest)
		branches, err := c.Branches(t.Context(), id)
		require.NoError(t, err)
		assert.Len(t, branches, 1)
	})
	t.Run("empty cache", func(t *testing.T) {
		t.Parallel()
		pruned, err := newTestCache(t, failingGit()).PruneBranches(t.Context(), keepNoBranch, false)
		require.NoError(t, err)
		assert.Empty(t, pruned)
	})
	t.Run("stops at a failing repo", func(t *testing.T) {
		t.Parallel()
		c := newTestCache(t, failingGit())
		fakeEntry(t, c, testID(t, "o", "n"))
		_, err := c.PruneBranches(t.Context(), keepNoBranch, false)
		assert.ErrorIs(t, err, errTest)
	})
	t.Run("reports a failed delete", func(t *testing.T) {
		t.Parallel()
		g := &gitRunnerMock{RunFunc: func(_ context.Context, _ string, args ...string) ([]byte, error) {
			switch args[0] {
			case "for-each-ref":
				return []byte("refs/ws/branches/x\x00abc\n"), nil
			case "config":
				return nil, &git.CommandError{ExitCode: 1}
			}
			return nil, errTest
		}}
		c := newTestCache(t, g)
		_, err := c.pruneBranchesRepo(t.Context(), testID(t, "o", "n"), keepNoBranch, false)
		assert.ErrorIs(t, err, errTest)
	})
}
