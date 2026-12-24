package store

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// draftsOf is the drafts directory of run-1 for id at commit.
func draftsOf(t *testing.T, s *Store, run string) string {
	t.Helper()
	return filepath.Join(s.Dir(id(t), commit), draftsDir, run)
}

func TestStore_SaveDraft(t *testing.T) {
	t.Parallel()
	t.Run("keeps each run's drafts apart", func(t *testing.T) {
		t.Parallel()
		s := New(t.TempDir())
		_, err := s.SaveDraft(t.Context(), id(t), commit, "run-1", "go", []byte(`{"a":1}`))
		require.NoError(t, err)
		_, err = s.SaveDraft(t.Context(), id(t), commit, "run-2", "go", []byte(`{"a":2}`))
		require.NoError(t, err)
		all, err := s.Drafts(t.Context(), id(t), commit, "")
		require.NoError(t, err)
		assert.Len(t, all, 2)
		one, err := s.Drafts(t.Context(), id(t), commit, "run-2")
		require.NoError(t, err)
		require.Len(t, one, 1)
		assert.Equal(t, "run-2", one[0].Run)
		assert.Equal(t, filepath.Join(draftsOf(t, s, "run-2"), "go.1.json"), one[0].Path)
		data, err := os.ReadFile(one[0].Path)
		require.NoError(t, err)
		assert.JSONEq(t, `{"a":2}`, string(data))
	})
	t.Run("numbers each profile's drafts from 1", func(t *testing.T) {
		t.Parallel()
		s := New(t.TempDir())
		for _, p := range []string{"go", "go", "security"} {
			_, err := s.SaveDraft(t.Context(), id(t), commit, "run-1", p, []byte(`{}`))
			require.NoError(t, err)
		}
		got, err := s.Drafts(t.Context(), id(t), commit, "run-1")
		require.NoError(t, err)
		var numbers []string
		for _, d := range got {
			numbers = append(numbers, fmt.Sprintf("%s.%d", d.Profile, d.N))
		}
		assert.ElementsMatch(t, []string{"go.1", "go.2", "security.1"}, numbers)
	})
	t.Run("the 21st draft replaces number 20, and number 1 is unchanged", func(t *testing.T) {
		t.Parallel()
		s := New(t.TempDir())
		for i := 1; i <= MaxDrafts+1; i++ {
			_, err := s.SaveDraft(t.Context(), id(t), commit, "run-1", "go", fmt.Appendf(nil, `{"n":%d}`, i))
			require.NoError(t, err)
		}
		got, err := s.Drafts(t.Context(), id(t), commit, "run-1")
		require.NoError(t, err)
		require.Len(t, got, MaxDrafts)
		contents := map[int]string{}
		for _, d := range got {
			data, err := os.ReadFile(d.Path)
			require.NoError(t, err)
			contents[d.N] = string(data)
		}
		assert.JSONEq(t, `{"n":1}`, contents[1])
		assert.JSONEq(t, `{"n":21}`, contents[MaxDrafts])
		assert.Len(t, contents, MaxDrafts)
	})
	t.Run("the draft it returns is the one stored", func(t *testing.T) {
		t.Parallel()
		s := New(t.TempDir())
		d, err := s.SaveDraft(t.Context(), id(t), commit, "run-1", "go", []byte(`{}`))
		require.NoError(t, err)
		assert.Equal(t, "run-1", d.Run)
		assert.Equal(t, "go", d.Profile)
		assert.Equal(t, 1, d.N)
		assert.Equal(t, filepath.Join(draftsOf(t, s, "run-1"), "go.1.json"), d.Path)
		assert.False(t, d.At.IsZero())
	})
	t.Run("refuses a run that isn't a directory name", func(t *testing.T) {
		t.Parallel()
		s := New(t.TempDir())
		for _, run := range []string{"", "../x", "a/b", ".", "..", ".hidden", `a\b`} {
			_, err := s.SaveDraft(t.Context(), id(t), commit, run, "go", []byte(`{}`))
			require.Error(t, err, run)
		}
		_, err := os.Stat(filepath.Join(s.Dir(id(t), commit), draftsDir))
		assert.ErrorIs(t, err, os.ErrNotExist)
	})
	t.Run("refuses a bad commit or profile", func(t *testing.T) {
		t.Parallel()
		s := New(t.TempDir())
		_, err := s.SaveDraft(t.Context(), id(t), "abc", "run-1", "go", []byte(`{}`))
		require.Error(t, err)
		_, err = s.SaveDraft(t.Context(), id(t), commit, "run-1", "Go", []byte(`{}`))
		require.Error(t, err)
		_, err = s.SaveDraft(t.Context(), id(t), commit, "run-1", "decisions", []byte(`{}`))
		require.Error(t, err)
	})
}

func TestStore_Drafts(t *testing.T) {
	t.Parallel()
	t.Run("a commit with none is an empty list", func(t *testing.T) {
		t.Parallel()
		got, err := New(t.TempDir()).Drafts(t.Context(), id(t), commit, "")
		require.NoError(t, err)
		assert.Equal(t, []Draft{}, got)
	})
	t.Run("skips names that don't match, and symbolic links", func(t *testing.T) {
		t.Parallel()
		s := New(t.TempDir())
		_, err := s.SaveDraft(t.Context(), id(t), commit, "run-1", "go", []byte(`{}`))
		require.NoError(t, err)
		dir := draftsOf(t, s, "run-1")
		require.NoError(t, os.WriteFile(filepath.Join(dir, "notes.txt"), []byte(`x`), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "go.0.json"), []byte(`x`), 0o600))
		outside := filepath.Join(t.TempDir(), "outside.json")
		require.NoError(t, os.WriteFile(outside, []byte(`x`), 0o600))
		require.NoError(t, os.Symlink(outside, filepath.Join(dir, "go.2.json")))
		got, err := s.Drafts(t.Context(), id(t), commit, "")
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, 1, got[0].N)
	})
	t.Run("refuses a run that isn't a directory name", func(t *testing.T) {
		t.Parallel()
		_, err := New(t.TempDir()).Drafts(t.Context(), id(t), commit, "../x")
		require.Error(t, err)
	})
	t.Run("refuses a commit that isn't full", func(t *testing.T) {
		t.Parallel()
		_, err := New(t.TempDir()).Drafts(t.Context(), id(t), "abc", "")
		require.Error(t, err)
	})
}

func TestStore_RunsIgnoresDrafts(t *testing.T) {
	t.Parallel()
	s := New(t.TempDir())
	rec := run(1, "go")
	require.NoError(t, s.SaveRun("review-1", &rec))
	data, err := os.ReadFile(s.RunPath(id(t), commit, "review-1"))
	require.NoError(t, err)
	dir := filepath.Join(s.Dir(id(t), commit), draftsDir)
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "run-x", "runs"), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "run-x", "runs", "copy.toml"), data, 0o600))
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "runs"), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "runs", "copy.toml"), data, 0o600))
	runs, err := s.Runs(nil)
	require.NoError(t, err)
	require.Len(t, runs, 1)
	assert.Equal(t, "review-1", runs[0].ID)
}
