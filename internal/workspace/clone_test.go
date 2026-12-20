package workspace

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/cache"
	"github.com/bobcob7/workspaces/internal/git"
	"github.com/bobcob7/workspaces/internal/gittest"
	"github.com/bobcob7/workspaces/internal/repo"
)

// cloneFromEnv caches o/n, resolves ref, and clones it with cloneRepo into
// a temp directory, returning the repo's directory and record.
func cloneFromEnv(t *testing.T, e *gitEnv, ref string) (string, Repo) {
	t.Helper()
	id, err := repo.NewID(gittest.Host, "o", "n")
	require.NoError(t, err)
	_, err = e.cache.Add(t.Context(), id, gittest.URL("o", "n"))
	require.NoError(t, err)
	resolved, err := e.cache.ResolveRef(t.Context(), id, ref)
	require.NoError(t, err)
	r := Repo{ID: id.String(), Path: "n", Upstream: gittest.URL("o", "n"), Ref: resolved.Name, RefKind: string(resolved.Kind), Commit: resolved.Commit}
	dir := filepath.Join(t.TempDir(), "n")
	require.NoError(t, e.store.cloneRepo(t.Context(), dir, id, &r))
	return dir, r
}

// publishWork caches o/n, clones the cache the way a workspace does, makes a
// commit there, and publishes it as the cache branch name, returning the
// published commit. A non-empty base is checked out first, so a second
// publish fast-forwards the first.
func publishWork(t *testing.T, e *gitEnv, name, owner, base string) string {
	t.Helper()
	id, err := repo.NewID(gittest.Host, "o", "n")
	require.NoError(t, err)
	_, err = e.cache.Add(t.Context(), id, gittest.URL("o", "n"))
	require.NoError(t, err)
	dir := filepath.Join(t.TempDir(), "ws")
	e.up.Git(t, filepath.Dir(dir), "clone", "-q", "-o", "cache", e.cache.Path(id), dir)
	if base != "" {
		e.up.Git(t, dir, "switch", "-q", "--detach", base)
	}
	e.up.Git(t, dir, "commit", "-q", "--allow-empty", "-m", "work")
	published, err := e.cache.Publish(t.Context(), id, name, dir, owner, false)
	require.NoError(t, err)
	return published.Branch.Commit
}

func TestStore_cloneRepo(t *testing.T) {
	t.Parallel()
	t.Run("branch tracks origin and pushes there", func(t *testing.T) {
		t.Parallel()
		e := newGitEnv(t)
		dir, _ := cloneFromEnv(t, e, "feat")
		assert.Equal(t, "feat", e.gitOut(t, dir, "branch", "--show-current"))
		assert.Equal(t, "origin/feat", e.gitOut(t, dir, "rev-parse", "--abbrev-ref", "@{upstream}"))
		assert.Equal(t, "origin", e.gitOut(t, dir, "config", "remote.pushDefault"))
		assert.Equal(t, gittest.URL("o", "n"), e.gitOut(t, dir, "config", "remote.origin.url"))
		id, err := repo.NewID(gittest.Host, "o", "n")
		require.NoError(t, err)
		assert.Equal(t, e.cache.Path(id), e.gitOut(t, dir, "config", "remote.cache.url"))
	})
	t.Run("origin has every branch and tag, without network", func(t *testing.T) {
		t.Parallel()
		e := newGitEnv(t)
		dir, _ := cloneFromEnv(t, e, "")
		assert.Equal(t, "origin/feat\norigin/main", e.gitOut(t, dir, "for-each-ref", "--format=%(refname:short)", "refs/remotes/origin/"))
		assert.Equal(t, "v1", e.gitOut(t, dir, "tag"))
	})
	t.Run("tag is checked out detached", func(t *testing.T) {
		t.Parallel()
		e := newGitEnv(t)
		dir, r := cloneFromEnv(t, e, "v1")
		assert.Empty(t, e.gitOut(t, dir, "branch", "--show-current"))
		assert.Equal(t, r.Commit, e.gitOut(t, dir, "rev-parse", "HEAD"))
	})
	t.Run("a commit only the cache's refs/ws/commits has", func(t *testing.T) {
		t.Parallel()
		e := newGitEnv(t)
		pr := e.up.Commit(t, "o", "n", "refs/pull/1/head")
		dir, _ := cloneFromEnv(t, e, pr)
		assert.Equal(t, pr, e.gitOut(t, dir, "rev-parse", "HEAD"))
	})
	t.Run("objects are hard links into the cache", func(t *testing.T) {
		t.Parallel()
		e := newGitEnv(t)
		dir, _ := cloneFromEnv(t, e, "")
		id, err := repo.NewID(gittest.Host, "o", "n")
		require.NoError(t, err)
		objects, err := filepath.Glob(filepath.Join(e.cache.Path(id), "objects", "??", "*"))
		require.NoError(t, err)
		require.NotEmpty(t, objects)
		for _, obj := range objects {
			rel, err := filepath.Rel(e.cache.Path(id), obj)
			require.NoError(t, err)
			cached, err := os.Stat(obj)
			require.NoError(t, err)
			cloned, err := os.Stat(filepath.Join(dir, ".git", rel))
			require.NoError(t, err)
			assert.True(t, os.SameFile(cached, cloned), "ADR 0009: %s", rel)
		}
	})
	t.Run("survives gc in the cache", func(t *testing.T) {
		t.Parallel()
		e := newGitEnv(t)
		dir, _ := cloneFromEnv(t, e, "feat")
		id, err := repo.NewID(gittest.Host, "o", "n")
		require.NoError(t, err)
		e.gitOut(t, e.cache.Path(id), "gc", "-q", "--prune=now")
		e.gitOut(t, dir, "fsck", "--full")
	})
	t.Run("published branch tracks the cache's copy", func(t *testing.T) {
		t.Parallel()
		e := newGitEnv(t)
		first := publishWork(t, e, "feat/x-t1", "ws-1", "")
		dir, r := cloneFromEnv(t, e, "cache:feat/x-t1")
		assert.Equal(t, "feat/x-t1", r.Ref)
		assert.Equal(t, string(cache.RefCacheBranch), r.RefKind)
		assert.Equal(t, "feat/x-t1", e.gitOut(t, dir, "branch", "--show-current"))
		assert.Equal(t, "cache-published/feat/x-t1", e.gitOut(t, dir, "rev-parse", "--abbrev-ref", "@{upstream}"))
		assert.Equal(t, first, e.gitOut(t, dir, "rev-parse", "HEAD"))
		assert.Equal(t, "origin", e.gitOut(t, dir, "config", "remote.pushDefault"))
		second := publishWork(t, e, "feat/x-t1", "ws-1", first)
		e.gitOut(t, dir, "pull", "-q", "--ff-only")
		assert.Equal(t, second, e.gitOut(t, dir, "rev-parse", "HEAD"))
	})
	t.Run("published branch under the default branch's name as a directory", func(t *testing.T) {
		t.Parallel()
		e := newGitEnv(t)
		first := publishWork(t, e, "main/sub", "ws-2", "")
		dir, _ := cloneFromEnv(t, e, "cache:main/sub")
		assert.Equal(t, "main/sub", e.gitOut(t, dir, "branch", "--show-current"))
		assert.Equal(t, first, e.gitOut(t, dir, "rev-parse", "HEAD"))
		assert.Equal(t, "cache-published/main/sub", e.gitOut(t, dir, "rev-parse", "--abbrev-ref", "@{upstream}"))
		assert.Equal(t, "main/sub", e.gitOut(t, dir, "for-each-ref", "--format=%(refname:short)", "refs/heads/"))
	})
	t.Run("published branch under a default branch name that is also a tag", func(t *testing.T) {
		t.Parallel()
		e := newGitEnv(t)
		id, err := repo.NewID(gittest.Host, "o", "n")
		require.NoError(t, err)
		first := publishWork(t, e, "main/sub", "ws-2", "")
		e.gitOut(t, e.cache.Path(id), "tag", "main", "refs/heads/main")
		dir, _ := cloneFromEnv(t, e, "cache:main/sub")
		assert.Equal(t, "main/sub", e.gitOut(t, dir, "branch", "--show-current"))
		assert.Equal(t, first, e.gitOut(t, dir, "rev-parse", "HEAD"))
		assert.Equal(t, "main/sub", e.gitOut(t, dir, "for-each-ref", "--format=%(refname:lstrip=2)", "refs/heads/"))
	})
	t.Run("published branch named like the default branch resets it", func(t *testing.T) {
		t.Parallel()
		e := newGitEnv(t)
		first := publishWork(t, e, "main", "ws-1", "")
		dir, _ := cloneFromEnv(t, e, "cache:main")
		assert.Equal(t, "main", e.gitOut(t, dir, "branch", "--show-current"))
		assert.Equal(t, first, e.gitOut(t, dir, "rev-parse", "HEAD"))
		assert.Equal(t, "cache-published/main", e.gitOut(t, dir, "rev-parse", "--abbrev-ref", "@{upstream}"))
	})
	t.Run("config failure", func(t *testing.T) {
		g := &gitRunnerMock{RunFunc: func(_ context.Context, _ string, args ...string) ([]byte, error) {
			if args[0] == "config" {
				return nil, errTest
			}
			return nil, nil
		}}
		s := newTestStore(t, g, fakeCache())
		err := s.cloneRepo(t.Context(), "/w/n", repo.ID{Host: "h.com", Owner: "o", Name: "n"}, &Repo{RefKind: "branch", Ref: "main"})
		assert.ErrorIs(t, err, errTest)
	})
	t.Run("published branch is switched to and configured to track the cache", func(t *testing.T) {
		t.Parallel()
		g := okGit()
		id := repo.ID{Host: "h.com", Owner: "o", Name: "n"}
		require.NoError(t, newTestStore(t, g, fakeCache()).cloneRepo(t.Context(), "/w/n", id, &Repo{RefKind: string(cache.RefCacheBranch), Ref: "feat/x", Commit: "abc"}))
		calls := g.RunCalls()
		require.Len(t, calls, 11)
		assert.Equal(t, []string{"switch", "-q", "--detach", "refs/remotes/cache-published/feat/x"}, calls[6].Args)
		assert.Equal(t, []string{"for-each-ref", "--format=%(refname:lstrip=2)", "refs/heads/"}, calls[7].Args)
		assert.Equal(t, []string{"switch", "-q", "-C", "feat/x", "--no-track", "refs/remotes/cache-published/feat/x"}, calls[8].Args)
		assert.Equal(t, []string{"config", "branch.feat/x.remote", "cache"}, calls[9].Args)
		assert.Equal(t, []string{"config", "branch.feat/x.merge", "refs/ws/branches/feat/x"}, calls[10].Args)
	})
}

func TestStore_trackPublished(t *testing.T) {
	failOn := func(first, key string) *gitRunnerMock {
		return &gitRunnerMock{RunFunc: func(_ context.Context, _ string, args ...string) ([]byte, error) {
			if args[0] == first && (key == "" || args[1] == key) {
				return nil, errTest
			}
			return nil, nil
		}}
	}
	t.Run("a failed detach", func(t *testing.T) {
		g := failOn("switch", "")
		require.ErrorIs(t, newTestStore(t, g, fakeCache()).trackPublished(t.Context(), "/w/n", "feat/x"), errTest)
		assert.Len(t, g.RunCalls(), 1)
	})
	t.Run("a failed branch listing", func(t *testing.T) {
		g := failOn("for-each-ref", "")
		require.ErrorIs(t, newTestStore(t, g, fakeCache()).trackPublished(t.Context(), "/w/n", "feat/x"), errTest)
		assert.Len(t, g.RunCalls(), 2)
	})
	t.Run("a failed branch deletion", func(t *testing.T) {
		g := &gitRunnerMock{RunFunc: func(_ context.Context, _ string, args ...string) ([]byte, error) {
			switch args[0] {
			case "for-each-ref":
				return []byte("feat\n"), nil
			case "branch":
				return nil, errTest
			}
			return nil, nil
		}}
		require.ErrorIs(t, newTestStore(t, g, fakeCache()).trackPublished(t.Context(), "/w/n", "feat/x"), errTest)
		assert.Len(t, g.RunCalls(), 3)
	})
	t.Run("a failed switch", func(t *testing.T) {
		g := &gitRunnerMock{RunFunc: func(_ context.Context, _ string, args ...string) ([]byte, error) {
			if args[0] == "switch" && args[2] == "-C" {
				return nil, errTest
			}
			return nil, nil
		}}
		require.ErrorIs(t, newTestStore(t, g, fakeCache()).trackPublished(t.Context(), "/w/n", "feat/x"), errTest)
		assert.Len(t, g.RunCalls(), 3)
	})
	t.Run("a failed remote setting", func(t *testing.T) {
		g := failOn("config", "branch.feat/x.remote")
		require.ErrorIs(t, newTestStore(t, g, fakeCache()).trackPublished(t.Context(), "/w/n", "feat/x"), errTest)
		assert.Len(t, g.RunCalls(), 4)
	})
	t.Run("a failed merge setting", func(t *testing.T) {
		g := failOn("config", "branch.feat/x.merge")
		require.ErrorIs(t, newTestStore(t, g, fakeCache()).trackPublished(t.Context(), "/w/n", "feat/x"), errTest)
		assert.Len(t, g.RunCalls(), 5)
	})
	t.Run("deletes only branches that can't sit beside the name", func(t *testing.T) {
		g := &gitRunnerMock{RunFunc: func(_ context.Context, _ string, args ...string) ([]byte, error) {
			if args[0] == "for-each-ref" {
				return []byte("feat\nfeat/x\nfeat/x/deep\nfeature\nother\n"), nil
			}
			return nil, nil
		}}
		require.NoError(t, newTestStore(t, g, fakeCache()).trackPublished(t.Context(), "/w/n", "feat/x"))
		var deleted []string
		for _, c := range g.RunCalls() {
			if c.Args[0] == "branch" {
				deleted = append(deleted, c.Args[3])
			}
		}
		assert.Equal(t, []string{"feat", "feat/x/deep"}, deleted)
	})
}

func TestStore_copyFromCache(t *testing.T) {
	id := repo.ID{Host: "h.com", Owner: "o", Name: "n"}
	failOn := func(sub string) *gitRunnerMock {
		return &gitRunnerMock{RunFunc: func(_ context.Context, _ string, args ...string) ([]byte, error) {
			if args[0] == sub {
				return nil, errTest
			}
			return nil, nil
		}}
	}
	t.Run("runs the clone sequence under the shared lock", func(t *testing.T) {
		c := fakeCache()
		locked, unlocked := 0, 0
		c.SharedLockFunc = func(context.Context, repo.ID) (func(), error) {
			locked++
			return func() { unlocked++ }, nil
		}
		g := okGit()
		require.NoError(t, newTestStore(t, g, c).copyFromCache(t.Context(), "/w/n", id, &Repo{Upstream: "u", RefKind: "branch"}))
		assert.Equal(t, 1, locked)
		assert.Equal(t, 1, unlocked)
		calls := g.RunCalls()
		require.Len(t, calls, 3)
		assert.Equal(t, []string{"clone", "-q", "-o", "cache", "--no-checkout", "--", "/cache/h.com/o/n.git", "/w/n"}, calls[0].Args)
		assert.Equal(t, "/w", calls[0].Dir)
		assert.Equal(t, []string{"remote", "add", "origin", "u"}, calls[1].Args)
		assert.Equal(t, []string{"fetch", "-q", "--no-tags", "cache", "+refs/heads/*:refs/remotes/origin/*", "+refs/tags/*:refs/tags/*"}, calls[2].Args)
	})
	t.Run("lock failure", func(t *testing.T) {
		c := fakeCache()
		c.SharedLockFunc = func(context.Context, repo.ID) (func(), error) { return nil, errTest }
		assert.ErrorIs(t, newTestStore(t, okGit(), c).copyFromCache(t.Context(), "/w/n", id, &Repo{}), errTest)
	})
	t.Run("clone failure", func(t *testing.T) {
		assert.ErrorIs(t, newTestStore(t, failOn("clone"), fakeCache()).copyFromCache(t.Context(), "/w/n", id, &Repo{}), errTest)
	})
	t.Run("remote failure", func(t *testing.T) {
		assert.ErrorIs(t, newTestStore(t, failOn("remote"), fakeCache()).copyFromCache(t.Context(), "/w/n", id, &Repo{}), errTest)
	})
	t.Run("fetch failure", func(t *testing.T) {
		assert.ErrorIs(t, newTestStore(t, failOn("fetch"), fakeCache()).copyFromCache(t.Context(), "/w/n", id, &Repo{}), errTest)
	})
	t.Run("a commit is fetched if missing", func(t *testing.T) {
		g := failOn("cat-file")
		g.RunFunc = func(_ context.Context, _ string, args ...string) ([]byte, error) {
			if args[0] == "cat-file" {
				return nil, &git.CommandError{Args: args, ExitCode: 1, Err: errTest}
			}
			return nil, nil
		}
		require.NoError(t, newTestStore(t, g, fakeCache()).copyFromCache(t.Context(), "/w/n", id, &Repo{RefKind: string(cache.RefCommit), Commit: "abc"}))
		last := g.RunCalls()[len(g.RunCalls())-1]
		assert.Equal(t, []string{"fetch", "-q", "--no-tags", "cache", "refs/ws/commits/abc"}, last.Args)
	})
	t.Run("a published branch's refspec is added to the cache remote and fetched", func(t *testing.T) {
		g := okGit()
		require.NoError(t, newTestStore(t, g, fakeCache()).copyFromCache(t.Context(), "/w/n", id, &Repo{RefKind: string(cache.RefCacheBranch), Ref: "feat/x"}))
		calls := g.RunCalls()
		require.Len(t, calls, 5)
		assert.Equal(t, []string{"config", "--add", "remote.cache.fetch", "+refs/ws/branches/feat/x:refs/remotes/cache-published/feat/x"}, calls[3].Args)
		assert.Equal(t, []string{"fetch", "-q", "--no-tags", "cache", "+refs/ws/branches/feat/x:refs/remotes/cache-published/feat/x"}, calls[4].Args)
	})
	t.Run("a failed config of the published refspec", func(t *testing.T) {
		assert.ErrorIs(t, newTestStore(t, failOn("config"), fakeCache()).copyFromCache(t.Context(), "/w/n", id, &Repo{RefKind: string(cache.RefCacheBranch), Ref: "feat/x"}), errTest)
	})
	t.Run("a failed fetch of the published branch", func(t *testing.T) {
		g := &gitRunnerMock{RunFunc: func(_ context.Context, _ string, args ...string) ([]byte, error) {
			if args[0] == "fetch" && slices.Contains(args, "+refs/ws/branches/feat/x:refs/remotes/cache-published/feat/x") {
				return nil, errTest
			}
			return nil, nil
		}}
		assert.ErrorIs(t, newTestStore(t, g, fakeCache()).copyFromCache(t.Context(), "/w/n", id, &Repo{RefKind: string(cache.RefCacheBranch), Ref: "feat/x"}), errTest)
	})
}

func TestStore_fetchCommit(t *testing.T) {
	missing := func(args []string) error { return &git.CommandError{Args: args, ExitCode: 1, Err: errTest} }
	t.Run("a reachable commit needs nothing", func(t *testing.T) {
		g := okGit()
		require.NoError(t, newTestStore(t, g, nil).fetchCommit(t.Context(), "/w/n", "abc"))
		assert.Len(t, g.RunCalls(), 1)
	})
	t.Run("a missing commit is fetched", func(t *testing.T) {
		g := &gitRunnerMock{RunFunc: func(_ context.Context, _ string, args ...string) ([]byte, error) {
			if args[0] == "cat-file" {
				return nil, missing(args)
			}
			return nil, nil
		}}
		require.NoError(t, newTestStore(t, g, nil).fetchCommit(t.Context(), "/w/n", "abc"))
		assert.Len(t, g.RunCalls(), 2)
	})
	t.Run("a failed fetch", func(t *testing.T) {
		g := &gitRunnerMock{RunFunc: func(_ context.Context, _ string, args ...string) ([]byte, error) { return nil, missing(args) }}
		err := newTestStore(t, g, nil).fetchCommit(t.Context(), "/w/n", "abc")
		assert.ErrorContains(t, err, "fetching commit abc from the cache")
	})
	t.Run("git that couldn't run", func(t *testing.T) {
		g := &gitRunnerMock{RunFunc: func(context.Context, string, ...string) ([]byte, error) { return nil, git.ErrNotInstalled }}
		err := newTestStore(t, g, nil).fetchCommit(t.Context(), "/w/n", "abc")
		assert.ErrorIs(t, err, git.ErrNotInstalled)
	})
}
