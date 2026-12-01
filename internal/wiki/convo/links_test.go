package convo

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/lockfile"
	"github.com/bobcob7/workspaces/internal/wiki"
)

const testPageID = "wp-0123456789ab"

// testPage is the page the link tests record on.
func testPage(id string) PageInfo {
	return PageInfo{ID: id, Scope: "local", Path: "notes/deploy", Title: "Deploy"}
}

// readBack is the links recorded for testPageID in dir, failing the test on a
// warning.
func readBack(t *testing.T, dir string) []Link {
	t.Helper()
	links, warnings, err := ForPage(dir, testPageID)
	require.NoError(t, err)
	require.Empty(t, warnings)
	return links
}

func TestRecord(t *testing.T) {
	t.Run("one entry per workspace and action, with a count", func(t *testing.T) {
		dir := t.TempDir()
		at := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
		read := NewLink{Workspace: "orch-1a2b3c4d", Name: "orch", Root: "orch-1a2b3c4d", Action: ActionRead, At: at}
		require.NoError(t, Record(t.Context(), dir, testPage(testPageID), read))
		require.NoError(t, Record(t.Context(), dir, testPage(testPageID), read, NewLink{Workspace: "orch-1a2b3c4d", Action: ActionCited, At: at.Add(time.Minute)}))
		links := readBack(t, dir)
		require.Len(t, links, 2)
		assert.Equal(t, ActionRead, links[0].Action)
		assert.Equal(t, 2, links[0].Count)
		assert.Equal(t, ActionCited, links[1].Action)
		assert.Equal(t, 1, links[1].Count)
	})
	t.Run("the latest name and root win, an empty one keeps the last, and environment stays null", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, Record(t.Context(), dir, testPage(testPageID), NewLink{Workspace: "w", Name: "first", Action: ActionRead}))
		require.NoError(t, Record(t.Context(), dir, testPage(testPageID), NewLink{Workspace: "w", Name: "later", Root: "r", Action: ActionRead}))
		require.NoError(t, Record(t.Context(), dir, testPage(testPageID), NewLink{Workspace: "w", Action: ActionRead}))
		links := readBack(t, dir)
		require.Len(t, links, 1)
		assert.Equal(t, "later", *links[0].Name)
		assert.Equal(t, "r", *links[0].Root)
		assert.Nil(t, links[0].Environment)
	})
	t.Run("a zero time is now and a time after now is now", func(t *testing.T) {
		dir := t.TempDir()
		before := time.Now().UTC().Add(-time.Second)
		require.NoError(t, Record(t.Context(), dir, testPage(testPageID), NewLink{Workspace: "w", Action: ActionRead}, NewLink{Workspace: "x", Action: ActionRead, At: time.Now().Add(time.Hour)}))
		for _, l := range readBack(t, dir) {
			assert.True(t, l.LastAt.After(before), "%s last_at %v", l.Workspace, l.LastAt)
			assert.False(t, l.LastAt.After(time.Now().Add(time.Second)), "%s last_at %v", l.Workspace, l.LastAt)
		}
	})
	t.Run("the page details are refreshed on every record", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, Record(t.Context(), dir, testPage(testPageID)))
		moved := testPage(testPageID)
		moved.Path, moved.Title = "notes/moved", "Moved"
		require.NoError(t, Record(t.Context(), dir, moved))
		doc, err := readDocument(dir, testPageID)
		require.NoError(t, err)
		assert.Equal(t, moved, doc.Page)
	})
	t.Run("caps the links at MaxLinks, dropping the oldest last_at", func(t *testing.T) {
		dir := t.TempDir()
		base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		for i := range MaxLinks + 1 {
			l := NewLink{Workspace: fmt.Sprintf("w%04d", i), Action: ActionRead, At: base.Add(time.Duration(i) * time.Second)}
			require.NoError(t, Record(t.Context(), dir, testPage(testPageID), l))
		}
		links := readBack(t, dir)
		require.Len(t, links, MaxLinks)
		for _, l := range links {
			assert.NotEqual(t, "w0000", l.Workspace, "the oldest entry is dropped")
		}
	})
	t.Run("a corrupt record is moved aside and a fresh one starts", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, testPageID+".json"), []byte("{not json"), 0o600))
		require.NoError(t, Record(t.Context(), dir, testPage(testPageID), NewLink{Workspace: "w", Action: ActionRead}))
		_, err := os.Stat(filepath.Join(dir, testPageID+corruptSuffix))
		require.NoError(t, err, "the corrupt file is kept beside the new one")
		require.Len(t, readBack(t, dir), 1)
	})
	t.Run("a record from a newer ws is refused and left alone", func(t *testing.T) {
		dir := t.TempDir()
		newer := []byte(`{"version":2,"page":{},"links":[]}`)
		path := filepath.Join(dir, testPageID+".json")
		require.NoError(t, os.WriteFile(path, newer, 0o600))
		err := Record(t.Context(), dir, testPage(testPageID), NewLink{Workspace: "w", Action: ActionRead})
		require.ErrorIs(t, err, ErrNewer)
		data, readErr := os.ReadFile(path)
		require.NoError(t, readErr)
		assert.Equal(t, newer, data)
	})
	t.Run("the lock wait is bounded", func(t *testing.T) {
		dir := t.TempDir()
		unlock, err := lockfile.Exclusive(t.Context(), filepath.Join(dir, lockName))
		require.NoError(t, err)
		defer unlock()
		start := time.Now()
		err = Record(t.Context(), dir, testPage(testPageID), NewLink{Workspace: "w", Action: ActionRead})
		require.Error(t, err)
		assert.Less(t, time.Since(start), LockWait+time.Second)
	})
	t.Run("an invalid page id or action writes nothing", func(t *testing.T) {
		dir := t.TempDir()
		err := Record(t.Context(), dir, testPage("notes"), NewLink{Workspace: "w", Action: ActionRead})
		require.ErrorIs(t, err, wiki.ErrInvalid)
		err = Record(t.Context(), dir, testPage(testPageID), NewLink{Workspace: "w", Action: "created"})
		require.ErrorIs(t, err, wiki.ErrInvalid)
		entries, readErr := os.ReadDir(dir)
		require.NoError(t, readErr)
		assert.Empty(t, entries)
	})
}

func TestForPage(t *testing.T) {
	t.Run("a page nobody touched has no links and no warning", func(t *testing.T) {
		links, warnings, err := ForPage(t.TempDir(), testPageID)
		require.NoError(t, err)
		assert.Nil(t, links)
		assert.Nil(t, warnings)
	})
	t.Run("a record that can't be read is a warning, not an error", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, testPageID+".json"), []byte("{"), 0o600))
		links, warnings, err := ForPage(dir, testPageID)
		require.NoError(t, err)
		assert.Nil(t, links)
		assert.Len(t, warnings, 1)
	})
	t.Run("an id that isn't a page id is invalid", func(t *testing.T) {
		_, _, err := ForPage(t.TempDir(), "../etc")
		require.ErrorIs(t, err, wiki.ErrInvalid)
	})
}

func TestForWorkspace(t *testing.T) {
	t.Run("lists only the pages the workspace touched, latest first", func(t *testing.T) {
		dir := t.TempDir()
		older := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
		newer := older.Add(time.Hour)
		require.NoError(t, Record(t.Context(), dir, testPage("wp-000000000001"), NewLink{Workspace: "a", Action: ActionRead, At: older}))
		require.NoError(t, Record(t.Context(), dir, testPage("wp-000000000002"), NewLink{Workspace: "a", Action: ActionCited, At: newer}))
		require.NoError(t, Record(t.Context(), dir, testPage("wp-000000000003"), NewLink{Workspace: "b", Action: ActionRead, At: newer}))
		pages, warnings, err := ForWorkspace(dir, "a")
		require.NoError(t, err)
		assert.Empty(t, warnings)
		require.Len(t, pages, 2)
		assert.Equal(t, "wp-000000000002", pages[0].Page.ID)
		assert.Equal(t, "wp-000000000001", pages[1].Page.ID)
		assert.Equal(t, []Link{pages[1].Links[0]}, pages[1].Links)
	})
	t.Run("a missing directory is no pages", func(t *testing.T) {
		pages, warnings, err := ForWorkspace(filepath.Join(t.TempDir(), "links"), "a")
		require.NoError(t, err)
		assert.Nil(t, pages)
		assert.Nil(t, warnings)
	})
	t.Run("a record that can't be read is a warning and the others are listed", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, Record(t.Context(), dir, testPage(testPageID), NewLink{Workspace: "a", Action: ActionRead}))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "wp-000000000009.json"), []byte("{"), 0o600))
		pages, warnings, err := ForWorkspace(dir, "a")
		require.NoError(t, err)
		assert.Len(t, pages, 1)
		assert.Len(t, warnings, 1)
	})
	t.Run("past MaxLinkFiles files the rest are not read and that is a warning", func(t *testing.T) {
		dir := t.TempDir()
		writeEmptyRecords(t, dir, MaxLinkFiles+1)
		_, warnings, err := ForWorkspace(dir, "a")
		require.NoError(t, err)
		assert.Len(t, warnings, 1)
	})
	t.Run("at MaxLinkFiles files there is no warning", func(t *testing.T) {
		dir := t.TempDir()
		writeEmptyRecords(t, dir, MaxLinkFiles)
		_, warnings, err := ForWorkspace(dir, "a")
		require.NoError(t, err)
		assert.Empty(t, warnings)
	})
}

// writeEmptyRecords writes n page records with no links into dir.
func writeEmptyRecords(t *testing.T, dir string, n int) {
	t.Helper()
	data := []byte(`{"version":1,"page":{},"links":[]}`)
	for i := range n {
		name := fmt.Sprintf("wp-%012x.json", i)
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), data, 0o600))
	}
}

func TestConversations(t *testing.T) {
	t.Run("merges a workspace's links into one row with ordered actions", func(t *testing.T) {
		name := "orch"
		early := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
		late := early.Add(time.Hour)
		rows := Conversations([]Link{
			{Workspace: "a", Name: &name, Action: ActionCited, FirstAt: late, LastAt: late},
			{Workspace: "a", Action: ActionRead, FirstAt: early, LastAt: early},
			{Workspace: "b", Action: ActionRead, FirstAt: early, LastAt: early},
		})
		require.Len(t, rows, 2)
		assert.Equal(t, "a", rows[0].Workspace)
		assert.Equal(t, []string{ActionRead, ActionCited}, rows[0].Actions)
		assert.Equal(t, early, rows[0].FirstAt)
		assert.Equal(t, late, rows[0].LastAt)
		assert.Equal(t, &name, rows[0].Name)
	})
}
