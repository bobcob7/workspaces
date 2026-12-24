package cache

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/repo"
)

func TestCache_PullHead(t *testing.T) {
	t.Parallel()
	t.Run("reads a head that no branch holds", func(t *testing.T) {
		t.Parallel()
		c, up := newGitCache(t)
		id := addRepo(t, c, up)
		head := up.Commit(t, "o", "n", "refs/pull/7/head")
		up.Git(t, up.Path("o", "n"), "update-ref", "refs/pull/17/head", "refs/heads/main")
		got, err := c.PullHead(t.Context(), id, 7)
		require.NoError(t, err)
		assert.Equal(t, head, got)
		resolved, err := c.ResolveRef(t.Context(), id, got)
		require.NoError(t, err)
		assert.Equal(t, head, resolved.Commit, "the head can be fetched by its hash")
	})
	t.Run("a pull request upstream doesn't have is ErrPullNotFound", func(t *testing.T) {
		t.Parallel()
		c, up := newGitCache(t)
		id := addRepo(t, c, up)
		_, err := c.PullHead(t.Context(), id, 8)
		require.ErrorIs(t, err, ErrPullNotFound)
		assert.NotErrorIs(t, err, ErrFetchFailed)
	})
	t.Run("a repo that isn't cached is ErrRepoNotFound", func(t *testing.T) {
		_, err := newTestCache(t, failingGit()).PullHead(t.Context(), testID(t, "o", "n"), 7)
		assert.ErrorIs(t, err, ErrRepoNotFound)
	})
	t.Run("any other git failure is ErrFetchFailed", func(t *testing.T) {
		t.Parallel()
		g := &gitRunnerMock{RunFunc: func(context.Context, string, ...string) ([]byte, error) {
			return nil, gitFailure("fatal: unable to access")
		}}
		c := newTestCache(t, g)
		id := testID(t, "o", "n")
		fakeEntry(t, c, id)
		_, err := c.PullHead(t.Context(), id, 7)
		require.ErrorIs(t, err, ErrFetchFailed)
		require.NotErrorIs(t, err, ErrPullNotFound)
		require.Len(t, g.RunCalls(), 1)
		assert.Equal(t, []string{"ls-remote", "-q", "origin", "refs/pull/7/head"}, g.RunCalls()[0].Args)
	})
}

func TestPullHash(t *testing.T) {
	id := repo.ID{Host: "example.test", Owner: "o", Name: "n"}
	full := strings.Repeat("a", fullHashLen)
	const ref = "refs/pull/7/head"
	t.Run("skips a ref that only ends with the pattern", func(t *testing.T) {
		got, err := pullHash(strings.Repeat("b", fullHashLen)+"\trefs/x/"+ref+"\n"+full+"\t"+ref+"\n", id, ref)
		require.NoError(t, err)
		assert.Equal(t, full, got)
	})
	t.Run("refuses what isn't a full hash", func(t *testing.T) {
		for _, hash := range []string{"", "abc", "main", strings.Repeat("g", fullHashLen), "--upload-pack=x"} {
			_, err := pullHash(hash+"\t"+ref+"\n", id, ref)
			assert.ErrorIs(t, err, ErrFetchFailed, hash)
		}
	})
}
