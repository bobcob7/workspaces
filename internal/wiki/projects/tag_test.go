package projects

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/wiki"
)

var tagTime = time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)

// newStateDir makes a state directory holding a state directory for each id.
func newStateDir(t *testing.T, ids ...string) string {
	t.Helper()
	stateDir := t.TempDir()
	for _, id := range ids {
		require.NoError(t, os.MkdirAll(filepath.Join(stateDir, id), 0o700))
	}
	return stateDir
}

// writeRawTag writes text as id's project.toml, bypassing WriteTag's checks.
func writeRawTag(t *testing.T, stateDir, id, text string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(stateDir, id, tagFileName), []byte(text), 0o600))
}

// chain is a parentOf over a map of child to parent.
func chain(parents map[string]string) func(string) string {
	return func(id string) string {
		return parents[id]
	}
}

func TestReadTag(t *testing.T) {
	t.Parallel()
	t.Run("reports no file as not found", func(t *testing.T) {
		stateDir := newStateDir(t, "orch-1")
		_, ok, err := ReadTag(stateDir, "orch-1")
		require.NoError(t, err)
		assert.False(t, ok)
	})
	t.Run("reports a missing state directory as not found", func(t *testing.T) {
		_, ok, err := ReadTag(t.TempDir(), "orch-1")
		require.NoError(t, err)
		assert.False(t, ok)
	})
	t.Run("rejects an id that names a path", func(t *testing.T) {
		_, _, err := ReadTag(t.TempDir(), "../orch-1")
		assert.ErrorIs(t, err, wiki.ErrInvalid)
	})
	t.Run("round trips a written tag", func(t *testing.T) {
		stateDir := newStateDir(t, "orch-1")
		want := Tag{Project: "infra", Source: sourceInherited, From: "orch-0", SetAt: tagTime}
		require.NoError(t, WriteTag(stateDir, "orch-1", want))
		got, ok, err := ReadTag(stateDir, "orch-1")
		require.NoError(t, err)
		require.True(t, ok)
		assert.Equal(t, want, got)
	})
	t.Run("rejects an unknown key", func(t *testing.T) {
		stateDir := newStateDir(t, "orch-1")
		writeRawTag(t, stateDir, "orch-1", "version = 1\nproject = \"infra\"\nsource = \"set\"\nextra = 1\n")
		_, _, err := ReadTag(stateDir, "orch-1")
		assert.ErrorIs(t, err, wiki.ErrInvalid)
	})
	t.Run("rejects a newer version", func(t *testing.T) {
		stateDir := newStateDir(t, "orch-1")
		writeRawTag(t, stateDir, "orch-1", "version = 2\nproject = \"infra\"\nsource = \"set\"\n")
		_, _, err := ReadTag(stateDir, "orch-1")
		assert.ErrorIs(t, err, wiki.ErrInvalid)
	})
	t.Run("rejects a bad project name", func(t *testing.T) {
		stateDir := newStateDir(t, "orch-1")
		writeRawTag(t, stateDir, "orch-1", "version = 1\nproject = \"Bad Name\"\nsource = \"set\"\n")
		_, _, err := ReadTag(stateDir, "orch-1")
		assert.ErrorIs(t, err, wiki.ErrInvalid)
	})
	t.Run("rejects an unknown source", func(t *testing.T) {
		stateDir := newStateDir(t, "orch-1")
		writeRawTag(t, stateDir, "orch-1", "version = 1\nproject = \"infra\"\nsource = \"guessed\"\n")
		_, _, err := ReadTag(stateDir, "orch-1")
		assert.ErrorIs(t, err, wiki.ErrInvalid)
	})
	t.Run("rejects a cleared tag that names a project", func(t *testing.T) {
		stateDir := newStateDir(t, "orch-1")
		writeRawTag(t, stateDir, "orch-1", "version = 1\nproject = \"infra\"\nsource = \"cleared\"\n")
		_, _, err := ReadTag(stateDir, "orch-1")
		assert.ErrorIs(t, err, wiki.ErrInvalid)
	})
}

func TestWriteTag(t *testing.T) {
	t.Parallel()
	t.Run("refuses a missing state directory", func(t *testing.T) {
		err := WriteTag(t.TempDir(), "orch-1", Tag{Project: "infra", Source: sourceSet})
		assert.ErrorIs(t, err, wiki.ErrNotFound)
	})
	t.Run("refuses an invalid tag", func(t *testing.T) {
		stateDir := newStateDir(t, "orch-1")
		err := WriteTag(stateDir, "orch-1", Tag{Project: "Bad Name", Source: sourceSet})
		assert.ErrorIs(t, err, wiki.ErrInvalid)
	})
	t.Run("writes a cleared tag with no project", func(t *testing.T) {
		stateDir := newStateDir(t, "orch-1")
		require.NoError(t, WriteTag(stateDir, "orch-1", Tag{Source: sourceCleared, SetAt: tagTime}))
		got, ok, err := ReadTag(stateDir, "orch-1")
		require.NoError(t, err)
		require.True(t, ok)
		assert.Equal(t, sourceCleared, got.Source)
		assert.Empty(t, got.Project)
	})
	t.Run("writes the file 0600", func(t *testing.T) {
		stateDir := newStateDir(t, "orch-1")
		require.NoError(t, WriteTag(stateDir, "orch-1", Tag{Project: "infra", Source: sourceSet, SetAt: tagTime}))
		info, err := os.Stat(filepath.Join(stateDir, "orch-1", tagFileName))
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	})
}

func TestRemoveTag(t *testing.T) {
	t.Parallel()
	t.Run("removes the file", func(t *testing.T) {
		stateDir := newStateDir(t, "orch-1")
		require.NoError(t, WriteTag(stateDir, "orch-1", Tag{Project: "infra", Source: sourceSet, SetAt: tagTime}))
		require.NoError(t, RemoveTag(stateDir, "orch-1"))
		_, ok, err := ReadTag(stateDir, "orch-1")
		require.NoError(t, err)
		assert.False(t, ok)
	})
	t.Run("rejects an id that names a path", func(t *testing.T) {
		err := RemoveTag(t.TempDir(), "../orch-1")
		assert.ErrorIs(t, err, wiki.ErrInvalid)
	})
	t.Run("a missing file is no error", func(t *testing.T) {
		stateDir := newStateDir(t, "orch-1")
		assert.NoError(t, RemoveTag(stateDir, "orch-1"))
	})
}

func TestEffective(t *testing.T) {
	t.Parallel()
	t.Run("own set tag decides", func(t *testing.T) {
		stateDir := newStateDir(t, "c")
		require.NoError(t, WriteTag(stateDir, "c", Tag{Project: "infra", Source: sourceSet, SetAt: tagTime}))
		got, err := Effective(stateDir, "c", chain(nil))
		require.NoError(t, err)
		assert.Equal(t, Resolved{Project: "infra", Source: sourceSet}, got)
	})
	t.Run("own cleared tag stops the walk", func(t *testing.T) {
		stateDir := newStateDir(t, "b", "c")
		require.NoError(t, WriteTag(stateDir, "b", Tag{Project: "infra", Source: sourceSet, SetAt: tagTime}))
		require.NoError(t, WriteTag(stateDir, "c", Tag{Source: sourceCleared, SetAt: tagTime}))
		got, err := Effective(stateDir, "c", chain(map[string]string{"c": "b"}))
		require.NoError(t, err)
		assert.Equal(t, Resolved{Source: sourceCleared}, got)
	})
	t.Run("no file takes the parent's tag", func(t *testing.T) {
		stateDir := newStateDir(t, "b", "c")
		require.NoError(t, WriteTag(stateDir, "b", Tag{Project: "infra", Source: sourceSet, SetAt: tagTime}))
		got, err := Effective(stateDir, "c", chain(map[string]string{"c": "b"}))
		require.NoError(t, err)
		assert.Equal(t, Resolved{Project: "infra", Source: sourceAncestor, From: "b"}, got)
	})
	t.Run("no file takes the grandparent's tag", func(t *testing.T) {
		stateDir := newStateDir(t, "a", "b", "c")
		require.NoError(t, WriteTag(stateDir, "a", Tag{Project: "infra", Source: sourceSet, SetAt: tagTime}))
		got, err := Effective(stateDir, "c", chain(map[string]string{"c": "b", "b": "a"}))
		require.NoError(t, err)
		assert.Equal(t, Resolved{Project: "infra", Source: sourceAncestor, From: "a"}, got)
	})
	t.Run("an ancestor's cleared tag stops the walk", func(t *testing.T) {
		stateDir := newStateDir(t, "a", "b", "c")
		require.NoError(t, WriteTag(stateDir, "a", Tag{Project: "infra", Source: sourceSet, SetAt: tagTime}))
		require.NoError(t, WriteTag(stateDir, "b", Tag{Source: sourceCleared, SetAt: tagTime}))
		got, err := Effective(stateDir, "c", chain(map[string]string{"c": "b", "b": "a"}))
		require.NoError(t, err)
		assert.Equal(t, Resolved{Source: sourceCleared, From: "b"}, got)
	})
	t.Run("a cycle stops with none", func(t *testing.T) {
		stateDir := newStateDir(t, "a", "b")
		calls := 0
		parentOf := func(id string) string {
			calls++
			require.Less(t, calls, 1000, "the walk has no hop limit")
			return map[string]string{"a": "b", "b": "a"}[id]
		}
		got, err := Effective(stateDir, "a", parentOf)
		require.NoError(t, err)
		assert.Equal(t, Resolved{Source: sourceNone}, got)
	})
	t.Run("a tag 65 hops up is out of reach", func(t *testing.T) {
		ids, parents := hopChain(65)
		stateDir := newStateDir(t, ids...)
		require.NoError(t, WriteTag(stateDir, "h65", Tag{Project: "far", Source: sourceSet, SetAt: tagTime}))
		calls := 0
		parentOf := func(id string) string {
			calls++
			require.Less(t, calls, 1000, "the walk has no hop limit")
			return parents[id]
		}
		got, err := Effective(stateDir, "h0", parentOf)
		require.NoError(t, err)
		assert.Equal(t, Resolved{Source: sourceNone}, got)
	})
	t.Run("a tag 64 hops up is found", func(t *testing.T) {
		ids, parents := hopChain(64)
		stateDir := newStateDir(t, ids...)
		require.NoError(t, WriteTag(stateDir, "h64", Tag{Project: "near", Source: sourceSet, SetAt: tagTime}))
		got, err := Effective(stateDir, "h0", chain(parents))
		require.NoError(t, err)
		assert.Equal(t, Resolved{Project: "near", Source: sourceAncestor, From: "h64"}, got)
	})
	t.Run("a parent without a state directory stops with none", func(t *testing.T) {
		stateDir := newStateDir(t, "a", "c")
		require.NoError(t, WriteTag(stateDir, "a", Tag{Project: "infra", Source: sourceSet, SetAt: tagTime}))
		got, err := Effective(stateDir, "c", chain(map[string]string{"c": "b", "b": "a"}))
		require.NoError(t, err)
		assert.Equal(t, Resolved{Source: sourceNone}, got)
	})
	t.Run("a bad file is an error and no project", func(t *testing.T) {
		stateDir := newStateDir(t, "c")
		writeRawTag(t, stateDir, "c", "version = 1\nproject = \"infra\"\nsource = \"set\"\nextra = 1\n")
		got, err := Effective(stateDir, "c", chain(nil))
		require.ErrorIs(t, err, wiki.ErrInvalid)
		assert.Empty(t, got.Project)
	})
}

// hopChain makes ids h0..hN where each hK's parent is h(K+1).
func hopChain(n int) ([]string, map[string]string) {
	ids := make([]string, 0, n+1)
	parents := make(map[string]string, n)
	for i := range n + 1 {
		id := fmt.Sprintf("h%d", i)
		ids = append(ids, id)
		if i < n {
			parents[id] = fmt.Sprintf("h%d", i+1)
		}
	}
	return ids, parents
}
