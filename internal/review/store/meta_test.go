package store

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/lockfile"
)

// submitAt stores a review by profile, from the review workspace run, at at.
func submitAt(t *testing.T, s *Store, profile, run string, at time.Time) Submitted {
	t.Helper()
	got, err := s.Submit(t.Context(), id(t), commit, &Submission{Profile: profile, Doc: []byte(`{}`), Run: run, At: at})
	require.NoError(t, err)
	return got
}

func TestStore_SubmissionMeta(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	t.Run("records each submission in the order they were made", func(t *testing.T) {
		t.Parallel()
		s := New(t.TempDir())
		submitAt(t, s, "go", "run-1", at)
		submitAt(t, s, "security", "run-2", at.Add(time.Minute))
		submitAt(t, s, "go", "run-3", at.Add(2*time.Minute))
		meta, err := readMeta(s.Dir(id(t), commit))
		require.NoError(t, err)
		assert.Equal(t, []SubmissionMeta{
			{Profile: "go", N: 1, Run: "run-1", At: at},
			{Profile: "security", N: 1, Run: "run-2", At: at.Add(time.Minute)},
			{Profile: "go", N: 2, Run: "run-3", At: at.Add(2 * time.Minute)},
		}, meta.Submissions)
	})
	t.Run("records how many drafts the run had", func(t *testing.T) {
		t.Parallel()
		s := New(t.TempDir())
		_, err := s.Submit(t.Context(), id(t), commit, &Submission{Profile: "go", Doc: []byte(`{}`), Run: "run-1", At: at, Drafts: 3})
		require.NoError(t, err)
		meta, err := readMeta(s.Dir(id(t), commit))
		require.NoError(t, err)
		assert.Equal(t, []SubmissionMeta{{Profile: "go", N: 1, Run: "run-1", At: at, Drafts: 3}}, meta.Submissions)
	})
	t.Run("replaces the entry left by a submission that was never written", func(t *testing.T) {
		t.Parallel()
		s := New(t.TempDir())
		submitAt(t, s, "go", "run-1", at)
		dir := s.Dir(id(t), commit)
		require.NoError(t, os.Remove(filepath.Join(dir, "go.json")))
		submitAt(t, s, "go", "run-2", at.Add(time.Minute))
		meta, err := readMeta(dir)
		require.NoError(t, err)
		assert.Equal(t, []SubmissionMeta{{Profile: "go", N: 1, Run: "run-2", At: at.Add(time.Minute)}}, meta.Submissions)
	})
	t.Run("is written as version 1", func(t *testing.T) {
		t.Parallel()
		s := New(t.TempDir())
		submitAt(t, s, "go", "run-1", at)
		data, err := os.ReadFile(filepath.Join(s.Dir(id(t), commit), metaName))
		require.NoError(t, err)
		assert.JSONEq(t, `{"version": 1, "submissions": [
			{"profile": "go", "n": 1, "run": "run-1", "at": "2026-12-24T10:00:00Z", "drafts": 0}]}`, string(data))
	})
	t.Run("Files and Report ignore the metadata", func(t *testing.T) {
		t.Parallel()
		s := New(t.TempDir())
		submitAt(t, s, "go", "run-1", at)
		files, err := s.Files(t.Context(), id(t), commit)
		require.NoError(t, err)
		require.Len(t, files, 1)
		assert.Equal(t, "go", files[0].Profile)
		result, _, err := s.Report(t.Context(), id(t), commit)
		require.NoError(t, err)
		assert.Len(t, result.Submissions, 1)
	})
	t.Run("a directory with submissions but no metadata takes the right ordinal", func(t *testing.T) {
		t.Parallel()
		s := New(t.TempDir())
		dir := s.Dir(id(t), commit)
		require.NoError(t, os.MkdirAll(dir, 0o750))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "go.json"), []byte(`{}`), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "go.1.json"), []byte(`{}`), 0o600))
		got := submitAt(t, s, "go", "run-1", at)
		assert.Equal(t, filepath.Join(dir, "go.2.json"), got.Superseded)
		meta, err := readMeta(dir)
		require.NoError(t, err)
		require.Len(t, meta.Submissions, 1)
		assert.Equal(t, 3, meta.Submissions[0].N)
	})
	t.Run("metadata that doesn't parse fails before anything is moved", func(t *testing.T) {
		t.Parallel()
		s := New(t.TempDir())
		submitAt(t, s, "go", "run-1", at)
		dir := s.Dir(id(t), commit)
		require.NoError(t, os.WriteFile(filepath.Join(dir, metaName), []byte(`{`), 0o600))
		_, err := s.Submit(t.Context(), id(t), commit, &Submission{Profile: "go", Doc: []byte(`{"n":2}`)})
		require.Error(t, err)
		assert.FileExists(t, filepath.Join(dir, "go.json"))
		assert.NoFileExists(t, filepath.Join(dir, "go.1.json"))
	})
	t.Run("metadata with another version fails before anything is moved", func(t *testing.T) {
		t.Parallel()
		s := New(t.TempDir())
		submitAt(t, s, "go", "run-1", at)
		dir := s.Dir(id(t), commit)
		require.NoError(t, os.WriteFile(filepath.Join(dir, metaName), []byte(`{"version": 2, "submissions": []}`), 0o600))
		_, err := s.Submit(t.Context(), id(t), commit, &Submission{Profile: "go", Doc: []byte(`{"n":2}`)})
		require.ErrorContains(t, err, "version 2 isn't supported")
		assert.FileExists(t, filepath.Join(dir, "go.json"))
		assert.NoFileExists(t, filepath.Join(dir, "go.1.json"))
	})
}

func TestStore_SubmissionMetaUnknownFields(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	s := New(t.TempDir())
	submitAt(t, s, "go", "run-1", at)
	path := filepath.Join(s.Dir(id(t), commit), metaName)
	require.NoError(t, os.WriteFile(path, []byte(`{"version": 1, "submissions": [
		{"profile": "go", "n": 1, "run": "run-1", "at": "2026-12-24T10:00:00Z", "drafts": 2, "priors": [{"finding": "a"}]}]}`), 0o600))
	submitAt(t, s, "security", "run-2", at.Add(time.Minute))
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.JSONEq(t, `{"version": 1, "submissions": [
		{"profile": "go", "n": 1, "run": "run-1", "at": "2026-12-24T10:00:00Z", "drafts": 2, "priors": [{"finding": "a"}]},
		{"profile": "security", "n": 1, "run": "run-2", "at": "2026-12-24T10:01:00Z", "drafts": 0}]}`, string(data))
}

func TestStore_SubmissionMetaConcurrent(t *testing.T) {
	t.Parallel()
	s := New(t.TempDir())
	dir := s.Dir(id(t), commit)
	require.NoError(t, os.MkdirAll(dir, 0o750))
	// Held while the submissions start, so that all of them are waiting at once.
	unlock, err := lockfile.Exclusive(t.Context(), filepath.Join(dir, lockName))
	require.NoError(t, err)
	repoID := id(t)
	profiles := []string{"docs", "go", "rust", "security", "tests"}
	errs := make(chan error, len(profiles))
	for _, profile := range profiles {
		go func() {
			_, submitErr := s.Submit(t.Context(), repoID, commit, &Submission{Profile: profile, Doc: []byte(`{}`)})
			errs <- submitErr
		}()
	}
	time.Sleep(200 * time.Millisecond)
	unlock()
	for range profiles {
		require.NoError(t, <-errs)
	}
	meta, err := readMeta(dir)
	require.NoError(t, err)
	recorded := make([]string, 0, len(meta.Submissions))
	for _, m := range meta.Submissions {
		recorded = append(recorded, m.Profile)
	}
	assert.ElementsMatch(t, profiles, recorded)
}
