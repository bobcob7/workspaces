package wikihttp

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFileChangeLog_Append(t *testing.T) {
	t.Parallel()
	t.Run("appends and reads the changes back", func(t *testing.T) {
		t.Parallel()
		log := NewFileChangeLog(t.TempDir(), fixedClock(testTime))
		require.NoError(t, log.Append(Change{ID: "wp-a", Path: "a", ETag: "sha256:1", UpdatedAt: testTime}))
		changes, more, next, err := log.Since(time.Time{}, 10)
		require.NoError(t, err)
		assert.False(t, more)
		assert.Equal(t, testTime, next)
		require.Len(t, changes, 1)
		assert.Equal(t, "wp-a", changes[0].ID)
	})
	t.Run("creates the directory and writes the file private", func(t *testing.T) {
		t.Parallel()
		dir := filepath.Join(t.TempDir(), "state")
		log := NewFileChangeLog(dir, fixedClock(testTime))
		require.NoError(t, log.Append(Change{ID: "wp-a", UpdatedAt: testTime}))
		info, err := os.Stat(filepath.Join(dir, changesFile))
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	})
	t.Run("drops changes older than 30 days when it appends", func(t *testing.T) {
		t.Parallel()
		log := NewFileChangeLog(t.TempDir(), fixedClock(testTime))
		require.NoError(t, log.Append(Change{ID: "wp-old", UpdatedAt: testTime.Add(-31 * 24 * time.Hour)}))
		require.NoError(t, log.Append(Change{ID: "wp-new", UpdatedAt: testTime.Add(-29 * 24 * time.Hour)}))
		changes, _, _, err := log.Since(time.Time{}, 10)
		require.NoError(t, err)
		require.Len(t, changes, 1)
		assert.Equal(t, "wp-new", changes[0].ID)
	})
	t.Run("refuses a log file it cannot decode", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, changesFile), []byte("{not json"), 0o600))
		err := NewFileChangeLog(dir, fixedClock(testTime)).Append(Change{ID: "wp-a", UpdatedAt: testTime})
		assert.ErrorContains(t, err, "decoding")
	})
}

func TestFileChangeLog_Since(t *testing.T) {
	t.Parallel()
	t.Run("pages changes after since with more and next", func(t *testing.T) {
		t.Parallel()
		log := appendAll(t, Change{ID: "wp-1", UpdatedAt: testTime}, Change{ID: "wp-2", UpdatedAt: testTime.Add(time.Second)}, Change{ID: "wp-3", UpdatedAt: testTime.Add(2 * time.Second)})
		page, more, next, err := log.Since(time.Time{}, 2)
		require.NoError(t, err)
		assert.True(t, more)
		require.Len(t, page, 2)
		assert.Equal(t, testTime.Add(time.Second), next)
		rest, more, _, err := log.Since(next, 2)
		require.NoError(t, err)
		assert.False(t, more)
		require.Len(t, rest, 1)
		assert.Equal(t, "wp-3", rest[0].ID)
	})
	t.Run("never splits a timestamp across pages", func(t *testing.T) {
		t.Parallel()
		log := appendAll(t,
			Change{ID: "wp-1", UpdatedAt: testTime},
			Change{ID: "wp-2", UpdatedAt: testTime.Add(time.Second)},
			Change{ID: "wp-3", UpdatedAt: testTime.Add(time.Second)},
			Change{ID: "wp-4", UpdatedAt: testTime.Add(2 * time.Second)},
		)
		page, more, next, err := log.Since(time.Time{}, 2)
		require.NoError(t, err)
		assert.True(t, more)
		require.Len(t, page, 3)
		assert.Equal(t, testTime.Add(time.Second), next)
		rest, _, _, err := log.Since(next, 2)
		require.NoError(t, err)
		require.Len(t, rest, 1)
		assert.Equal(t, "wp-4", rest[0].ID)
	})
	t.Run("an empty or missing log has no changes", func(t *testing.T) {
		t.Parallel()
		since := testTime
		changes, more, next, err := NewFileChangeLog(t.TempDir(), nil).Since(since, 10)
		require.NoError(t, err)
		assert.Empty(t, changes)
		assert.False(t, more)
		assert.Equal(t, since, next)
	})
}

func TestPrune(t *testing.T) {
	t.Run("keeps the newest maxChanges entries", func(t *testing.T) {
		entries := make([]Change, 0, maxChanges+1)
		for i := range maxChanges + 1 {
			entries = append(entries, Change{ID: "wp-" + time.Duration(i).String(), UpdatedAt: testTime.Add(time.Duration(i) * time.Second)})
		}
		kept := prune(entries, testTime.Add(time.Duration(maxChanges)*time.Second))
		require.Len(t, kept, maxChanges)
		assert.Equal(t, entries[1].ID, kept[0].ID)
	})
	t.Run("keeps an entry exactly 30 days old", func(t *testing.T) {
		now := testTime
		kept := prune([]Change{{ID: "wp-edge", UpdatedAt: now.Add(-changeRetention)}}, now)
		assert.Len(t, kept, 1)
	})
}

// fixedClock is a clock that always reads t.
func fixedClock(t time.Time) func() time.Time {
	return func() time.Time { return t }
}

// appendAll is a change log in a fresh directory holding changes, in order.
func appendAll(t *testing.T, changes ...Change) *FileChangeLog {
	t.Helper()
	log := NewFileChangeLog(t.TempDir(), fixedClock(testTime.Add(time.Hour)))
	for _, c := range changes {
		require.NoError(t, log.Append(c))
	}
	return log
}
