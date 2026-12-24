package store

import (
	"encoding/json"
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
			{"profile": "go", "n": 1, "run": "run-1", "at": "2026-12-24T10:00:00Z", "drafts": 0, "priors": null}]}`, string(data))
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
		{"profile": "go", "n": 1, "run": "run-1", "at": "2026-12-24T10:00:00Z", "drafts": 2, "later": [{"finding": "a"}]}]}`), 0o600))
	submitAt(t, s, "security", "run-2", at.Add(time.Minute))
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.JSONEq(t, `{"version": 1, "submissions": [
		{"profile": "go", "n": 1, "run": "run-1", "at": "2026-12-24T10:00:00Z", "drafts": 2, "later": [{"finding": "a"}], "priors": null},
		{"profile": "security", "n": 1, "run": "run-2", "at": "2026-12-24T10:01:00Z", "drafts": 0, "priors": null}]}`, string(data))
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

func TestStore_SubmissionMeta_priors(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	t.Run("keeps the priors of a submission", func(t *testing.T) {
		t.Parallel()
		s := New(t.TempDir())
		priors := []PriorMeta{{
			Finding: "a-1", Ref: "1111111/go:b-1", Commit: commit, Profile: "go", N: 1, ID: "b-1", Relation: "repeats",
			Decision: &Decision{Decision: DecisionSkip, Note: "by design"},
		}}
		_, err := s.Submit(t.Context(), id(t), commit, &Submission{Profile: "go", Doc: []byte(`{}`), Run: "run-1", At: at, Priors: priors})
		require.NoError(t, err)
		meta, err := readMeta(s.Dir(id(t), commit))
		require.NoError(t, err)
		require.Len(t, meta.Submissions, 1)
		assert.Equal(t, priors, meta.Submissions[0].Priors)
	})
	t.Run("tells no links from links that weren't checked", func(t *testing.T) {
		t.Parallel()
		s := New(t.TempDir())
		_, err := s.Submit(t.Context(), id(t), commit, &Submission{Profile: "go", Doc: []byte(`{}`), Run: "run-1", At: at, Priors: []PriorMeta{}})
		require.NoError(t, err)
		_, err = s.Submit(t.Context(), id(t), commit, &Submission{Profile: "tests", Doc: []byte(`{}`), Run: "run-1", At: at})
		require.NoError(t, err)
		data, err := os.ReadFile(filepath.Join(s.Dir(id(t), commit), metaName))
		require.NoError(t, err)
		assert.JSONEq(t, `{"version": 1, "submissions": [
			{"profile": "go", "n": 1, "run": "run-1", "at": "2026-12-24T10:00:00Z", "drafts": 0, "priors": []},
			{"profile": "tests", "n": 1, "run": "run-1", "at": "2026-12-24T10:00:00Z", "drafts": 0, "priors": null}]}`, string(data))
	})
	t.Run("keeps a prior's fields it doesn't know", func(t *testing.T) {
		t.Parallel()
		s := New(t.TempDir())
		dir := s.Dir(id(t), commit)
		submitAt(t, s, "go", "run-1", at)
		require.NoError(t, os.WriteFile(filepath.Join(dir, metaName), []byte(`{"version": 1, "submissions": [
			{"profile": "go", "n": 1, "run": "run-1", "at": "2026-12-24T10:00:00Z", "priors": [{"finding": "a-1", "later": {"x": 1}}]}]}`), 0o600))
		submitAt(t, s, "security", "run-2", at)
		data, err := os.ReadFile(filepath.Join(dir, metaName))
		require.NoError(t, err)
		var got struct {
			Submissions []struct {
				Priors []map[string]any `json:"priors"`
			} `json:"submissions"`
		}
		require.NoError(t, json.Unmarshal(data, &got))
		require.Len(t, got.Submissions, 2)
		require.Len(t, got.Submissions[0].Priors, 1)
		assert.Equal(t, map[string]any{"x": 1.0}, got.Submissions[0].Priors[0]["later"])
	})
	t.Run("reads an entry written without priors", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		old := `{"version": 1, "submissions": [{"profile": "go", "n": 1, "run": "run-1", "at": "2026-12-24T10:00:00Z", "drafts": 1}]}`
		require.NoError(t, os.WriteFile(filepath.Join(dir, metaName), []byte(old), 0o600))
		meta, err := readMeta(dir)
		require.NoError(t, err)
		require.Len(t, meta.Submissions, 1)
		assert.Empty(t, meta.Submissions[0].Priors)
		data, err := json.Marshal(meta.Submissions[0])
		require.NoError(t, err)
		assert.Contains(t, string(data), `"priors":null`)
	})
}

func TestPriorMeta_Unjustified(t *testing.T) {
	skip, fix := &Decision{Decision: DecisionSkip}, &Decision{Decision: DecisionFix}
	tests := []struct {
		relation, why string
		decision      *Decision
		want          bool
	}{
		{relation: "reverses", want: true},
		{relation: "reverses", why: " \n", decision: fix, want: true},
		{relation: "reverses", why: "the caller changed"},
		{relation: "repeats", decision: skip, want: true},
		{relation: "repeats", decision: fix},
		{relation: "repeats"},
		{relation: "unfixed", decision: skip, want: true},
		{relation: "unfixed", decision: fix},
		{relation: "unfixed", why: "still there", decision: skip},
		{relation: "follows", decision: skip},
	}
	for _, test := range tests {
		p := PriorMeta{Relation: test.relation, WhyNow: test.why, Decision: test.decision}
		assert.Equal(t, test.want, p.Unjustified(), "%+v", test)
	}
}

func TestPriorMeta_ReopensSkip(t *testing.T) {
	skip := &Decision{Decision: DecisionSkip}
	for relation, want := range map[string]bool{RelationRepeats: true, RelationUnfixed: true, RelationReverses: false, "follows": false} {
		p := PriorMeta{Relation: relation, Decision: skip}
		assert.Equal(t, want, p.ReopensSkip(), relation)
		p.Decision = &Decision{Decision: DecisionFix}
		assert.False(t, p.ReopensSkip(), relation)
		p.Decision = nil
		assert.False(t, p.ReopensSkip(), relation)
	}
}
