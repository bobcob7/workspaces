package cache

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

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
	t.Run("refuses a push the cache has moved past", func(t *testing.T) {
		t.Parallel()
		c, up := newGitCache(t)
		id := addRepo(t, c, up)
		first := workspaceClone(t, c, up, id)
		parent := t.TempDir()
		second := filepath.Join(parent, "ws")
		up.Git(t, parent, "clone", "-q", "-o", "cache", c.Path(id), second)
		up.Git(t, second, "commit", "-q", "--allow-empty", "-m", "other work, never fetched from first")
		_, err := c.Publish(t.Context(), id, "feat/x-t1", first, "ws-1", false)
		require.NoError(t, err)
		_, err = c.Publish(t.Context(), id, "feat/x-t1", second, "ws-1", false)
		require.ErrorIs(t, err, ErrNotFastForward)
		assert.ErrorContains(t, err, "git fetch cache refs/ws/branches/feat/x-t1")
	})
	t.Run("a failed push leaves no owner and no branch", func(t *testing.T) {
		t.Parallel()
		c, up := newGitCache(t)
		id := addRepo(t, c, up)
		ws := workspaceClone(t, c, up, id)
		up.Git(t, ws, "remote", "remove", "cache")
		_, err := c.Publish(t.Context(), id, "feat/x-t1", ws, "ws-1", false)
		require.Error(t, err)
		require.NotErrorIs(t, err, ErrNotFastForward)
		branches, err := c.Branches(t.Context(), id)
		require.NoError(t, err)
		assert.Empty(t, branches)
		_, err = c.git.Run(t.Context(), c.Path(id), "config", "--get-regexp", `^ws-branch\.`)
		assert.Error(t, err, "no owner record is left")
	})
	t.Run("a failed forced takeover restores the previous owner", func(t *testing.T) {
		t.Parallel()
		c, up := newGitCache(t)
		id := addRepo(t, c, up)
		ws := workspaceClone(t, c, up, id)
		_, err := c.Publish(t.Context(), id, "feat/x-t1", ws, "ws-1", false)
		require.NoError(t, err)
		up.Git(t, ws, "remote", "remove", "cache")
		_, err = c.Publish(t.Context(), id, "feat/x-t1", ws, "ws-2", true)
		require.Error(t, err)
		branches, err := c.Branches(t.Context(), id)
		require.NoError(t, err)
		require.Len(t, branches, 1)
		assert.Equal(t, "ws-1", branches[0].Owner)
	})
	t.Run("a failed owner record never pushes", func(t *testing.T) {
		t.Parallel()
		g := publishMock(nil, errTest)
		c := newTestCache(t, g)
		fakeEntry(t, c, testID(t, "o", "n"))
		_, err := c.Publish(t.Context(), testID(t, "o", "n"), "feat", t.TempDir(), "ws-1", false)
		require.ErrorIs(t, err, errTest)
		for _, call := range g.RunCalls() {
			assert.NotEqual(t, "push", call.Args[0])
		}
	})
	t.Run("refuses another owner's branch without force", func(t *testing.T) {
		t.Parallel()
		c, up := newGitCache(t)
		id := addRepo(t, c, up)
		ws := workspaceClone(t, c, up, id)
		_, err := c.Publish(t.Context(), id, "feat/x-t1", ws, "ws-1", false)
		require.NoError(t, err)
		up.Git(t, ws, "commit", "-q", "--allow-empty", "-m", "more")
		_, err = c.Publish(t.Context(), id, "feat/x-t1", ws, "ws-2", false)
		require.ErrorIs(t, err, ErrNotOwner)
		require.ErrorContains(t, err, "ws-1")
		require.ErrorContains(t, err, "--force overwrites the published branch, discarding commits that aren't ancestors of yours, and takes ownership of it")
		branches, err := c.Branches(t.Context(), id)
		require.NoError(t, err)
		require.Len(t, branches, 1)
		assert.Equal(t, "ws-1", branches[0].Owner)
		assert.NotEqual(t, headOf(t, up, ws), branches[0].Commit)
	})
	t.Run("another owner's diverged branch reports the owner, not the fast-forward", func(t *testing.T) {
		t.Parallel()
		c, up := newGitCache(t)
		id := addRepo(t, c, up)
		ws := workspaceClone(t, c, up, id)
		_, err := c.Publish(t.Context(), id, "feat/x-t1", ws, "ws-1", false)
		require.NoError(t, err)
		other := workspaceClone(t, c, up, id)
		up.Git(t, other, "commit", "-q", "--allow-empty", "-m", "diverged")
		_, err = c.Publish(t.Context(), id, "feat/x-t1", other, "ws-2", false)
		require.ErrorIs(t, err, ErrNotOwner)
		assert.NotErrorIs(t, err, ErrNotFastForward)
	})
	t.Run("a leftover owner record on a missing branch doesn't block another owner", func(t *testing.T) {
		t.Parallel()
		c, up := newGitCache(t)
		id := addRepo(t, c, up)
		ws := workspaceClone(t, c, up, id)
		_, err := c.git.Run(t.Context(), c.Path(id), "config", "ws-branch.feat/x-t1.owner", "ws-1")
		require.NoError(t, err)
		got, err := c.Publish(t.Context(), id, "feat/x-t1", ws, "ws-2", false)
		require.NoError(t, err)
		assert.Equal(t, "ws-2", got.Branch.Owner)
	})
	t.Run("a push rejected as a non-fast-forward or fetch-first is ErrNotFastForward", func(t *testing.T) {
		t.Parallel()
		for _, reason := range []string{"(non-fast-forward)", "(fetch first)"} {
			pushErr := &git.CommandError{Args: []string{"push"}, ExitCode: 1, Stderr: " ! [rejected]  HEAD -> refs/ws/branches/feat " + reason, Err: errTest}
			c := newTestCache(t, publishMock(pushErr, nil))
			fakeEntry(t, c, testID(t, "o", "n"))
			_, err := c.Publish(t.Context(), testID(t, "o", "n"), "feat", t.TempDir(), "ws-1", false)
			require.ErrorIs(t, err, ErrNotFastForward, reason)
			require.ErrorContains(t, err, "git fetch cache refs/ws/branches/feat", reason)
			assert.ErrorContains(t, err, "then rebase or merge, or publish with --force", reason)
		}
	})
	t.Run("another rejection isn't ErrNotFastForward", func(t *testing.T) {
		t.Parallel()
		pushErr := &git.CommandError{Args: []string{"push"}, ExitCode: 1, Stderr: " ! [rejected]  HEAD -> refs/ws/branches/feat (needs force)", Err: errTest}
		c := newTestCache(t, publishMock(pushErr, nil))
		fakeEntry(t, c, testID(t, "o", "n"))
		_, err := c.Publish(t.Context(), testID(t, "o", "n"), "feat", t.TempDir(), "ws-1", false)
		require.Error(t, err)
		assert.NotErrorIs(t, err, ErrNotFastForward)
	})
	t.Run("a context cancelled during the push still restores the owner", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var restored, restoreCtxErr bool
		g := &gitRunnerMock{RunFunc: func(callCtx context.Context, _ string, args ...string) ([]byte, error) {
			switch args[0] {
			case "rev-parse":
				return nil, &git.CommandError{ExitCode: 1}
			case "push":
				cancel()
				return nil, callCtx.Err()
			case "config":
				if args[1] == "--get" {
					return nil, &git.CommandError{ExitCode: 1}
				}
				if args[1] == "--remove-section" {
					restored = true
					restoreCtxErr = callCtx.Err() != nil
				}
			}
			return nil, nil
		}}
		c := newTestCache(t, g)
		fakeEntry(t, c, testID(t, "o", "n"))
		_, err := c.Publish(ctx, testID(t, "o", "n"), "feat", t.TempDir(), "ws-1", false)
		require.ErrorIs(t, err, context.Canceled)
		assert.True(t, restored, "the owner record is removed")
		assert.False(t, restoreCtxErr, "the restore ran on a live context")
	})
	t.Run("a failed restore reports both errors", func(t *testing.T) {
		t.Parallel()
		errPush, errRestore := errors.New("push failed"), errors.New("restore failed")
		configs := 0
		g := &gitRunnerMock{RunFunc: func(_ context.Context, _ string, args ...string) ([]byte, error) {
			switch args[0] {
			case "rev-parse":
				return nil, &git.CommandError{ExitCode: 1}
			case "push":
				return nil, errPush
			case "config":
				if args[1] == "--get" {
					return nil, &git.CommandError{ExitCode: 1}
				}
				configs++
				if configs > 1 {
					return nil, errRestore
				}
			}
			return nil, nil
		}}
		c := newTestCache(t, g)
		fakeEntry(t, c, testID(t, "o", "n"))
		_, err := c.Publish(t.Context(), testID(t, "o", "n"), "feat", t.TempDir(), "ws-1", false)
		require.ErrorIs(t, err, errPush)
		assert.ErrorIs(t, err, errRestore)
	})
	t.Run("force transfers another owner's branch", func(t *testing.T) {
		t.Parallel()
		c, up := newGitCache(t)
		id := addRepo(t, c, up)
		ws := workspaceClone(t, c, up, id)
		_, err := c.Publish(t.Context(), id, "feat/x-t1", ws, "ws-1", false)
		require.NoError(t, err)
		got, err := c.Publish(t.Context(), id, "feat/x-t1", ws, "ws-2", true)
		require.NoError(t, err)
		assert.Equal(t, "ws-2", got.Branch.Owner)
		branches, err := c.Branches(t.Context(), id)
		require.NoError(t, err)
		require.Len(t, branches, 1)
		assert.Equal(t, "ws-2", branches[0].Owner)
	})
	t.Run("the same owner publishes again without force", func(t *testing.T) {
		t.Parallel()
		c, up := newGitCache(t)
		id := addRepo(t, c, up)
		ws := workspaceClone(t, c, up, id)
		_, err := c.Publish(t.Context(), id, "feat/x-t1", ws, "ws-1", false)
		require.NoError(t, err)
		up.Git(t, ws, "commit", "-q", "--allow-empty", "-m", "more")
		_, err = c.Publish(t.Context(), id, "feat/x-t1", ws, "ws-1", false)
		assert.NoError(t, err)
	})
	t.Run("claims a branch pushed without an owner", func(t *testing.T) {
		t.Parallel()
		c, up := newGitCache(t)
		id := addRepo(t, c, up)
		ws := workspaceClone(t, c, up, id)
		up.Git(t, ws, "push", "-q", "cache", "HEAD:refs/ws/branches/raw")
		got, err := c.Publish(t.Context(), id, "raw", ws, "ws-1", false)
		require.NoError(t, err)
		assert.Equal(t, "ws-1", got.Branch.Owner)
	})
	t.Run("waits on the repo's lock", func(t *testing.T) {
		t.Parallel()
		c, up := newGitCache(t)
		id := addRepo(t, c, up)
		ws := workspaceClone(t, c, up, id)
		unlock, err := c.lock(t.Context(), id)
		require.NoError(t, err)
		defer unlock()
		ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
		defer cancel()
		_, err = c.Publish(ctx, id, "feat/x-t1", ws, "ws-1", false)
		require.ErrorIs(t, err, context.DeadlineExceeded)
		branches, err := c.Branches(t.Context(), id)
		require.NoError(t, err)
		assert.Empty(t, branches)
	})
	t.Run("rejects an invalid name", func(t *testing.T) {
		t.Parallel()
		c, up := newGitCache(t)
		id := addRepo(t, c, up)
		ws := workspaceClone(t, c, up, id)
		for _, name := range []string{"", "-x", "a..b", "a b", "x.lock", "HEAD", "@", "refs/ws/branches/feat-x", "refs/heads/x", "a@{b", "a:b", "a/", "/a"} {
			_, err := c.Publish(t.Context(), id, name, ws, "ws-1", false)
			require.ErrorContains(t, err, "invalid cache branch name", name)
			require.ErrorIs(t, err, ErrInvalidBranchName, name)
		}
		branches, err := c.Branches(t.Context(), id)
		require.NoError(t, err)
		assert.Empty(t, branches)
	})
	t.Run("accepts valid names", func(t *testing.T) {
		t.Parallel()
		c, up := newGitCache(t)
		id := addRepo(t, c, up)
		ws := workspaceClone(t, c, up, id)
		for _, name := range []string{"feat-x", "feat/x-t1", "a.b"} {
			pub, err := c.Publish(t.Context(), id, name, ws, "ws-1", false)
			require.NoError(t, err, name)
			assert.Equal(t, name, pub.Branch.Name)
		}
	})
	t.Run("checks the name with check-ref-format --branch", func(t *testing.T) {
		t.Parallel()
		g := &gitRunnerMock{RunFunc: func(_ context.Context, _ string, args ...string) ([]byte, error) {
			if args[0] == "check-ref-format" {
				return nil, &git.CommandError{ExitCode: 128, Stderr: "fatal: 'feat' is not a valid branch name"}
			}
			return nil, nil
		}}
		c := newTestCache(t, g)
		fakeEntry(t, c, testID(t, "o", "n"))
		_, err := c.Publish(t.Context(), testID(t, "o", "n"), "feat", t.TempDir(), "ws-1", false)
		require.ErrorIs(t, err, ErrInvalidBranchName)
		require.Len(t, g.RunCalls(), 1)
		assert.Equal(t, []string{"check-ref-format", "--branch", "feat"}, g.RunCalls()[0].Args)
	})
	t.Run("a check-ref-format failure that isn't a verdict is not an invalid name", func(t *testing.T) {
		t.Parallel()
		g := &gitRunnerMock{RunFunc: func(context.Context, string, ...string) ([]byte, error) {
			return nil, errTest
		}}
		c := newTestCache(t, g)
		fakeEntry(t, c, testID(t, "o", "n"))
		_, err := c.Publish(t.Context(), testID(t, "o", "n"), "feat", t.TempDir(), "ws-1", false)
		require.ErrorIs(t, err, errTest)
		assert.NotErrorIs(t, err, ErrInvalidBranchName)
	})
	t.Run("exit 128 that isn't about the name is not an invalid name", func(t *testing.T) {
		t.Parallel()
		g := &gitRunnerMock{RunFunc: func(context.Context, string, ...string) ([]byte, error) {
			return nil, &git.CommandError{ExitCode: 128, Stderr: "fatal: not a git repository: '/cache/o/n.git'"}
		}}
		c := newTestCache(t, g)
		fakeEntry(t, c, testID(t, "o", "n"))
		_, err := c.Publish(t.Context(), testID(t, "o", "n"), "feat", t.TempDir(), "ws-1", false)
		require.Error(t, err)
		assert.NotErrorIs(t, err, ErrInvalidBranchName)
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
	t.Run("a push that leaves no ref is ErrRefNotFound", func(t *testing.T) {
		t.Parallel()
		g := &gitRunnerMock{RunFunc: func(_ context.Context, _ string, args ...string) ([]byte, error) {
			switch args[0] {
			case "rev-parse":
				return nil, &git.CommandError{ExitCode: 1}
			case "config":
				if args[1] == "--get" {
					return nil, &git.CommandError{ExitCode: 1}
				}
			}
			return nil, nil
		}}
		c := newTestCache(t, g)
		fakeEntry(t, c, testID(t, "o", "n"))
		_, err := c.Publish(t.Context(), testID(t, "o", "n"), "feat", t.TempDir(), "ws-1", false)
		require.ErrorIs(t, err, ErrRefNotFound)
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
// doesn't exist yet and has no owner, the owner record is written with cfgErr
// (nil: it works), and the push fails with pushErr.
func publishMock(pushErr, cfgErr error) *gitRunnerMock {
	return &gitRunnerMock{RunFunc: func(_ context.Context, _ string, args ...string) ([]byte, error) {
		switch args[0] {
		case "check-ref-format":
			return nil, nil
		case "rev-parse":
			return nil, &git.CommandError{ExitCode: 1}
		case "push":
			return nil, pushErr
		case "config":
			if args[1] == "--get" {
				return nil, &git.CommandError{ExitCode: 1}
			}
			if pushErr == nil {
				return nil, cfgErr
			}
		}
		return nil, nil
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
	t.Run("rejects a name that reads as a revision", func(t *testing.T) {
		t.Parallel()
		c, up := newGitCache(t)
		id := addRepo(t, c, up)
		ws := workspaceClone(t, c, up, id)
		_, err := c.Publish(t.Context(), id, "x", ws, "ws-1", false)
		require.NoError(t, err)
		for _, name := range []string{"x~3", "x^", "x..y", "x@{0}"} {
			_, err = c.ResolveRef(t.Context(), id, "cache:"+name)
			assert.ErrorIs(t, err, ErrInvalidBranchName, name)
		}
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
	t.Run("waits on the repo's lock and never asks keep", func(t *testing.T) {
		t.Parallel()
		c, up := newGitCache(t)
		id := addRepo(t, c, up)
		ws := workspaceClone(t, c, up, id)
		_, err := c.Publish(t.Context(), id, "feat/x-t1", ws, "ws-1", false)
		require.NoError(t, err)
		unlock, err := c.lock(t.Context(), id)
		require.NoError(t, err)
		defer unlock()
		asked := false
		keep := func(Branch) (bool, error) {
			asked = true
			return false, nil
		}
		ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
		defer cancel()
		_, err = c.PruneBranches(ctx, keep, false)
		require.ErrorIs(t, err, context.DeadlineExceeded)
		assert.False(t, asked)
		branches, err := c.Branches(t.Context(), id)
		require.NoError(t, err)
		assert.Len(t, branches, 1)
	})
	t.Run("ignores an absent owner record", func(t *testing.T) {
		t.Parallel()
		g := &gitRunnerMock{RunFunc: func(_ context.Context, _ string, args ...string) ([]byte, error) {
			if args[0] == "config" {
				return nil, &git.CommandError{ExitCode: 128, Stderr: "fatal: no such section: ws-branch.x"}
			}
			return nil, nil
		}}
		c := newTestCache(t, g)
		_, err := c.deleteBranch(t.Context(), testID(t, "o", "n"), "x")
		assert.NoError(t, err)
	})
	t.Run("reports another owner record failure", func(t *testing.T) {
		t.Parallel()
		for _, cmdErr := range []error{
			&git.CommandError{ExitCode: 128, Stderr: "fatal: unable to write config"},
			&git.CommandError{ExitCode: 1, Stderr: "no such section"},
			errTest,
		} {
			g := &gitRunnerMock{RunFunc: func(_ context.Context, _ string, args ...string) ([]byte, error) {
				if args[0] == "config" {
					return nil, cmdErr
				}
				return nil, nil
			}}
			c := newTestCache(t, g)
			_, err := c.deleteBranch(t.Context(), testID(t, "o", "n"), "x")
			assert.ErrorIs(t, err, cmdErr)
		}
	})
	t.Run("lists a branch as pruned when only its owner record removal fails", func(t *testing.T) {
		t.Parallel()
		errRemove := &git.CommandError{ExitCode: 128, Stderr: "fatal: unable to write config"}
		g := &gitRunnerMock{RunFunc: func(_ context.Context, _ string, args ...string) ([]byte, error) {
			switch args[0] {
			case "for-each-ref":
				return []byte("refs/ws/branches/x\x00abc\n"), nil
			case "config":
				if args[1] == "--remove-section" {
					return nil, errRemove
				}
				return nil, &git.CommandError{ExitCode: 1}
			}
			return nil, nil
		}}
		c := newTestCache(t, g)
		id := testID(t, "o", "n")
		pruned, err := c.pruneBranchesRepo(t.Context(), id, keepNoBranch, false)
		require.ErrorIs(t, err, errRemove)
		assert.Equal(t, []PrunedBranch{{ID: id, Name: "x", Commit: "abc"}}, pruned)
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

// caseMock is a git runner for a cache whose filesystem is case-insensitive:
// rev-parse finds any casing of refs/ws/branches/feat-x, while for-each-ref
// lists only the ref's real name. It records the arguments of every call.
func caseMock() *gitRunnerMock {
	return &gitRunnerMock{RunFunc: func(_ context.Context, _ string, args ...string) ([]byte, error) {
		switch args[0] {
		case "rev-parse":
			return []byte("abc123\n"), nil
		case "for-each-ref":
			return []byte("refs/ws/branches/feat-x\n"), nil
		case "config":
			if args[1] == "--get" {
				return nil, &git.CommandError{ExitCode: 1}
			}
		}
		return nil, nil
	}}
}

func TestCache_Publish_exactName(t *testing.T) {
	t.Parallel()
	t.Run("a differently cased name is a conflict, not an overwrite", func(t *testing.T) {
		t.Parallel()
		g := caseMock()
		c := newTestCache(t, g)
		fakeEntry(t, c, testID(t, "o", "n"))
		_, err := c.Publish(t.Context(), testID(t, "o", "n"), "Feat-X", t.TempDir(), "ws-1", true)
		require.ErrorIs(t, err, ErrNameConflict)
		for _, call := range g.RunCalls() {
			assert.NotContains(t, []string{"push", "config"}, call.Args[0], "nothing is written")
		}
	})
	t.Run("the exact name publishes as an existing branch", func(t *testing.T) {
		t.Parallel()
		g := caseMock()
		c := newTestCache(t, g)
		fakeEntry(t, c, testID(t, "o", "n"))
		pub, err := c.Publish(t.Context(), testID(t, "o", "n"), "feat-x", t.TempDir(), "ws-1", false)
		require.NoError(t, err)
		assert.False(t, pub.Created)
	})
	t.Run("a failed ref listing", func(t *testing.T) {
		t.Parallel()
		g := &gitRunnerMock{RunFunc: func(_ context.Context, _ string, args ...string) ([]byte, error) {
			if args[0] == "for-each-ref" {
				return nil, errTest
			}
			return []byte("abc123\n"), nil
		}}
		c := newTestCache(t, g)
		fakeEntry(t, c, testID(t, "o", "n"))
		_, err := c.Publish(t.Context(), testID(t, "o", "n"), "feat-x", t.TempDir(), "ws-1", false)
		assert.ErrorIs(t, err, errTest)
	})
	t.Run("with real git, a ref that only shares a directory with the name is no match", func(t *testing.T) {
		t.Parallel()
		c, up := newGitCache(t)
		id := addRepo(t, c, up)
		ws := workspaceClone(t, c, up, id)
		_, err := c.Publish(t.Context(), id, "feat/x", ws, "ws-1", false)
		require.NoError(t, err)
		_, ok, err := c.exactPublishedCommit(t.Context(), id, "feat")
		require.NoError(t, err)
		assert.False(t, ok)
	})
}

func TestCache_resolvePublished_exactName(t *testing.T) {
	t.Parallel()
	c := newTestCache(t, caseMock())
	fakeEntry(t, c, testID(t, "o", "n"))
	t.Run("a differently cased name is ErrRefNotFound", func(t *testing.T) {
		_, err := c.ResolveRef(t.Context(), testID(t, "o", "n"), "cache:Feat-X")
		assert.ErrorIs(t, err, ErrRefNotFound)
	})
	t.Run("the exact name resolves", func(t *testing.T) {
		ref, err := c.ResolveRef(t.Context(), testID(t, "o", "n"), "cache:feat-x")
		require.NoError(t, err)
		assert.Equal(t, "abc123", ref.Commit)
	})
}

func TestCache_Publish_nameConflicts(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		existing  string
		requested string
		why       string
	}{
		{"differs only in case", "feat-x", "Feat-X", "differs only in case from Feat-X"},
		{"directory differs only in case", "FEAT/y", "feat/z", "has a directory that differs only in case"},
		{"requested is a path prefix of an existing name", "main/sub", "main", "has as a path prefix"},
		{"an existing name is a path prefix of the requested", "main", "main/sub", "is a path prefix of"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c, up := newGitCache(t)
			id := addRepo(t, c, up)
			ws := workspaceClone(t, c, up, id)
			_, err := c.Publish(t.Context(), id, tt.existing, ws, "ws-1", false)
			require.NoError(t, err)
			refsBefore := up.Git(t, c.Path(id), "for-each-ref", "refs/ws/branches/")
			configBefore := up.Git(t, c.Path(id), "config", "--list")
			up.Git(t, ws, "commit", "-q", "--allow-empty", "-m", "more")
			_, err = c.Publish(t.Context(), id, tt.requested, ws, "ws-2", true)
			require.ErrorIs(t, err, ErrNameConflict)
			assert.Contains(t, err.Error(), tt.existing, "names the existing branch")
			assert.Contains(t, err.Error(), tt.why)
			if tt.name == "differs only in case" {
				assert.NotContains(t, err.Error(), "directory")
			}
			assert.Contains(t, err.Error(), "publish under another name")
			assert.NotContains(t, err.Error(), "remove")
			assert.Equal(t, refsBefore, up.Git(t, c.Path(id), "for-each-ref", "refs/ws/branches/"), "no new ref")
			assert.Equal(t, configBefore, up.Git(t, c.Path(id), "config", "--list"), "no new owner record")
		})
	}
	t.Run("an exact re-publish is no conflict", func(t *testing.T) {
		t.Parallel()
		c, up := newGitCache(t)
		id := addRepo(t, c, up)
		ws := workspaceClone(t, c, up, id)
		_, err := c.Publish(t.Context(), id, "feat/x", ws, "ws-1", false)
		require.NoError(t, err)
		up.Git(t, ws, "commit", "-q", "--allow-empty", "-m", "more")
		got, err := c.Publish(t.Context(), id, "feat/x", ws, "ws-1", false)
		require.NoError(t, err)
		assert.False(t, got.Created)
	})
	t.Run("a sibling with a different name is no conflict", func(t *testing.T) {
		t.Parallel()
		c, up := newGitCache(t)
		id := addRepo(t, c, up)
		ws := workspaceClone(t, c, up, id)
		_, err := c.Publish(t.Context(), id, "feat/x", ws, "ws-1", false)
		require.NoError(t, err)
		_, err = c.Publish(t.Context(), id, "feat/y", ws, "ws-1", false)
		require.NoError(t, err)
		_, err = c.Publish(t.Context(), id, "feature", ws, "ws-1", false)
		require.NoError(t, err)
	})
	t.Run("a failed ref listing", func(t *testing.T) {
		t.Parallel()
		g := &gitRunnerMock{RunFunc: func(_ context.Context, _ string, args ...string) ([]byte, error) {
			if args[0] == "for-each-ref" {
				return nil, errTest
			}
			return nil, nil
		}}
		c := newTestCache(t, g)
		fakeEntry(t, c, testID(t, "o", "n"))
		_, err := c.Publish(t.Context(), testID(t, "o", "n"), "x", t.TempDir(), "ws-1", false)
		assert.ErrorIs(t, err, errTest)
	})
}

func TestCache_Publish_postPushSafety(t *testing.T) {
	t.Parallel()
	// The listing before the push finds nothing, as when the filesystem hid
	// the conflict; after it, the push has created FEAT/z, not feat/z.
	var lists int
	var calls [][]string
	g := &gitRunnerMock{RunFunc: func(_ context.Context, _ string, args ...string) ([]byte, error) {
		calls = append(calls, args)
		switch args[0] {
		case "for-each-ref":
			lists++
			if lists > 1 {
				return []byte("refs/ws/branches/FEAT/z\n"), nil
			}
			return nil, nil
		case "rev-parse":
			return []byte("abc123\n"), nil
		case "config":
			if args[1] == "--get" {
				return nil, &git.CommandError{ExitCode: 1}
			}
		}
		return nil, nil
	}}
	c := newTestCache(t, g)
	fakeEntry(t, c, testID(t, "o", "n"))
	_, err := c.Publish(t.Context(), testID(t, "o", "n"), "feat/z", t.TempDir(), "ws-1", false)
	require.ErrorIs(t, err, ErrNameConflict)
	assert.Contains(t, err.Error(), "FEAT/z")
	assert.Contains(t, calls, []string{"update-ref", "-d", "refs/ws/branches/FEAT/z"})
	assert.Contains(t, calls, []string{"config", "--remove-section", "ws-branch.feat/z"})
}

func TestCache_invalidBranchNameReasons(t *testing.T) {
	t.Parallel()
	tests := []struct{ name, reason string }{
		{"x~3", `contains "~"`},
		{"x^", `contains "^"`},
		{"a..b", `contains ".."`},
		{"a b", `contains " "`},
		{"a?", `contains "?"`},
		{"a/", `ends with "/"`},
		{"a.", `ends with "."`},
		{"a.lock", `".lock"`},
		{"a/.b", `starting with "."`},
		{"a\x01b", "control character"},
		{"-x", `can't start with "-"`},
	}
	c, up := newGitCache(t)
	id := addRepo(t, c, up)
	ws := workspaceClone(t, c, up, id)
	for _, tt := range tests {
		t.Run("resolve "+tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := c.ResolveRef(t.Context(), id, "cache:"+tt.name)
			require.ErrorIs(t, err, ErrInvalidBranchName)
			assert.Contains(t, err.Error(), tt.reason)
		})
		t.Run("publish "+tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := c.Publish(t.Context(), id, tt.name, ws, "ws-1", false)
			require.ErrorIs(t, err, ErrInvalidBranchName)
			assert.Contains(t, err.Error(), tt.reason)
		})
	}
}

// misnamedMock is a git runner for Publish whose successive branch listings
// are lists (the last repeats): the name check, the check after the push, and
// the undo. update-ref fails with deleteErr.
func misnamedMock(lists []string, deleteErr error, calls *[][]string) *gitRunnerMock {
	var n int
	return &gitRunnerMock{RunFunc: func(_ context.Context, _ string, args ...string) ([]byte, error) {
		*calls = append(*calls, args)
		switch args[0] {
		case "for-each-ref":
			out := lists[min(n, len(lists)-1)]
			n++
			return []byte(out), nil
		case "rev-parse":
			return []byte("abc123\n"), nil
		case "update-ref":
			return nil, deleteErr
		case "config":
			if args[1] == "--get" {
				return nil, &git.CommandError{ExitCode: 1}
			}
		}
		return nil, nil
	}}
}

func TestCache_undoMisnamedPublish(t *testing.T) {
	t.Parallel()
	id := testID(t, "o", "n")
	publish := func(t *testing.T, g *gitRunnerMock) error {
		t.Helper()
		c := newTestCache(t, g)
		fakeEntry(t, c, id)
		_, err := c.Publish(t.Context(), id, "feat/z", t.TempDir(), "ws-1", false)
		return err
	}
	deleted := func(calls [][]string) []string {
		var refs []string
		for _, call := range calls {
			if call[0] == "update-ref" {
				refs = append(refs, call[len(call)-1])
			}
		}
		return refs
	}
	t.Run("a name that already existed keeps its ref", func(t *testing.T) {
		t.Parallel()
		var calls [][]string
		err := publish(t, misnamedMock([]string{"refs/ws/branches/feat/z\n", "refs/ws/branches/FEAT/z\n", "refs/ws/branches/feat/z\nrefs/ws/branches/FEAT/z\n"}, nil, &calls))
		require.ErrorIs(t, err, ErrNameConflict)
		assert.Empty(t, deleted(calls))
	})
	t.Run("only a ref differing in case is deleted", func(t *testing.T) {
		t.Parallel()
		var calls [][]string
		err := publish(t, misnamedMock([]string{"", "refs/ws/branches/FEAT/z\n", "refs/ws/branches/other\nrefs/ws/branches/FEAT/z\n"}, nil, &calls))
		require.ErrorIs(t, err, ErrNameConflict)
		assert.Equal(t, []string{"refs/ws/branches/FEAT/z"}, deleted(calls))
	})
	t.Run("a failed delete still restores the owner", func(t *testing.T) {
		t.Parallel()
		var calls [][]string
		err := publish(t, misnamedMock([]string{"", "refs/ws/branches/FEAT/z\n"}, errTest, &calls))
		require.ErrorIs(t, err, ErrNameConflict)
		require.ErrorIs(t, err, errTest)
		assert.Contains(t, calls, []string{"config", "--remove-section", "ws-branch.feat/z"})
	})
}
