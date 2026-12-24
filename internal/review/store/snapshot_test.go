package store

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStore_Snapshot(t *testing.T) {
	t.Parallel()
	t.Run("a commit with nothing stored is empty, not an error", func(t *testing.T) {
		t.Parallel()
		snap, err := New(t.TempDir()).Snapshot(t.Context(), id(t), commit)
		require.NoError(t, err)
		assert.Equal(t, &Snapshot{Files: []File{}, Decisions: Decisions{}, Superseded: Decisions{}, Meta: []SubmissionMeta{}}, snap)
	})
	t.Run("holds the submissions, decisions and metadata", func(t *testing.T) {
		t.Parallel()
		s := New(t.TempDir())
		at := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
		submitAt(t, s, "go", "run-1", at)
		require.NoError(t, s.Decide(t.Context(), id(t), commit, set("go:ctx-1", skipped)))
		snap, err := s.Snapshot(t.Context(), id(t), commit)
		require.NoError(t, err)
		require.Len(t, snap.Files, 1)
		assert.Equal(t, Decisions{"go:ctx-1": skipped}, snap.Decisions)
		assert.Equal(t, Decisions{}, snap.Superseded)
		assert.Equal(t, []SubmissionMeta{{Profile: "go", N: 1, Run: "run-1", At: at, Priors: []PriorMeta{}}}, snap.Meta)
	})
	t.Run("a resubmission moves the decisions to superseded", func(t *testing.T) {
		t.Parallel()
		s := New(t.TempDir())
		submitReview(t, s, "go", "ctx-1")
		require.NoError(t, s.Decide(t.Context(), id(t), commit, set("go:ctx-1", skipped)))
		submitReview(t, s, "go", "ctx-1")
		snap, err := s.Snapshot(t.Context(), id(t), commit)
		require.NoError(t, err)
		assert.Len(t, snap.Files, 2)
		assert.Equal(t, Decisions{}, snap.Decisions)
		assert.Equal(t, Decisions{"go.1:ctx-1": skipped}, snap.Superseded)
		assert.Len(t, snap.Meta, 2)
	})
	t.Run("a metadata file that doesn't parse is an error", func(t *testing.T) {
		t.Parallel()
		s := New(t.TempDir())
		submitAt(t, s, "go", "run-1", time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC))
		require.NoError(t, os.WriteFile(filepath.Join(s.Dir(id(t), commit), metaName), []byte(`{`), 0o600))
		_, err := s.Snapshot(t.Context(), id(t), commit)
		require.Error(t, err)
	})
	t.Run("rejects a short commit", func(t *testing.T) {
		t.Parallel()
		_, err := New(t.TempDir()).Snapshot(t.Context(), id(t), "abc")
		require.Error(t, err)
	})
}

func TestStore_DraftsDoNotChangeTheReport(t *testing.T) {
	t.Parallel()
	s := New(t.TempDir())
	submitReview(t, s, "go", "ctx-1")
	submitReview(t, s, "security", "tok-1")
	ctx := t.Context()
	filesBefore, err := s.Files(ctx, id(t), commit)
	require.NoError(t, err)
	resultBefore, decisionsBefore, err := s.Report(ctx, id(t), commit)
	require.NoError(t, err)
	completeBefore, err := s.Complete(ctx, id(t), commit, []string{"go", "security"})
	require.NoError(t, err)
	require.True(t, completeBefore)
	for _, p := range []string{"go", "go", "security"} {
		_, err = s.SaveDraft(ctx, id(t), commit, "run-1", p, []byte(`{}`))
		require.NoError(t, err)
	}
	_, err = s.SaveDraft(ctx, id(t), commit, "run-2", "docs", []byte(`{}`))
	require.NoError(t, err)
	filesAfter, err := s.Files(ctx, id(t), commit)
	require.NoError(t, err)
	resultAfter, decisionsAfter, err := s.Report(ctx, id(t), commit)
	require.NoError(t, err)
	assert.Equal(t, filesBefore, filesAfter)
	assert.Equal(t, resultBefore, resultAfter)
	assert.Equal(t, decisionsBefore, decisionsAfter)
	completeAfter, err := s.Complete(ctx, id(t), commit, []string{"go", "security"})
	require.NoError(t, err)
	assert.True(t, completeAfter)
}

func TestStore_CompleteWithOnlyADraft(t *testing.T) {
	t.Parallel()
	s := New(t.TempDir())
	submitReview(t, s, "go", "ctx-1")
	_, err := s.SaveDraft(t.Context(), id(t), commit, "run-1", "security", []byte(`{}`))
	require.NoError(t, err)
	ok, err := s.Complete(t.Context(), id(t), commit, []string{"go", "security"})
	require.NoError(t, err)
	assert.False(t, ok)
}
