package claudehost

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInbox_Put(t *testing.T) {
	t.Parallel()
	t.Run("writes a private file in a private directory", func(t *testing.T) {
		box := Inbox{Dir: filepath.Join(t.TempDir(), "inbox")}
		require.NoError(t, box.Put(InboxItem{Type: "user", Text: "hello"}))
		dirInfo, err := os.Stat(box.Dir)
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o700), dirInfo.Mode().Perm())
		entries, err := os.ReadDir(box.Dir)
		require.NoError(t, err)
		require.Len(t, entries, 1)
		assert.True(t, strings.HasSuffix(entries[0].Name(), ".json"))
		info, err := entries[0].Info()
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	})
	t.Run("rejects an item over 64 KiB and leaves no file", func(t *testing.T) {
		box := Inbox{Dir: t.TempDir()}
		err := box.Put(InboxItem{Type: "user", Text: strings.Repeat("x", maxInboxFile)})
		require.ErrorIs(t, err, errInboxItemTooBig)
		entries, err := os.ReadDir(box.Dir)
		require.NoError(t, err)
		assert.Empty(t, entries)
	})
	t.Run("fails when the directory can't be created", func(t *testing.T) {
		blocker := filepath.Join(t.TempDir(), "file")
		require.NoError(t, os.WriteFile(blocker, nil, 0o600))
		require.Error(t, Inbox{Dir: filepath.Join(blocker, "inbox")}.Put(InboxItem{Type: "user", Text: "x"}))
	})
}

func TestInbox_Take(t *testing.T) {
	t.Parallel()
	t.Run("returns the items in the order they were put and deletes them", func(t *testing.T) {
		box := Inbox{Dir: t.TempDir()}
		want := []InboxItem{
			{Type: "user", Text: "one"},
			{Type: "approve", RequestID: "r1", Allow: true, Message: "ok"},
			{Type: "user", Text: "three"},
		}
		for _, item := range want {
			require.NoError(t, box.Put(item))
		}
		got, err := box.Take()
		require.NoError(t, err)
		assert.Equal(t, want, got)
		entries, err := os.ReadDir(box.Dir)
		require.NoError(t, err)
		assert.Empty(t, entries)
		again, err := box.Take()
		require.NoError(t, err)
		assert.Empty(t, again)
	})
	t.Run("a missing directory has no items", func(t *testing.T) {
		got, err := Inbox{Dir: filepath.Join(t.TempDir(), "none")}.Take()
		require.NoError(t, err)
		assert.Empty(t, got)
	})
	t.Run("moves a malformed file to bad and keeps the rest", func(t *testing.T) {
		box := Inbox{Dir: t.TempDir()}
		require.NoError(t, box.Put(InboxItem{Type: "user", Text: "a"}))
		require.NoError(t, os.WriteFile(filepath.Join(box.Dir, "0-000000.json"), []byte("{not json"), 0o600))
		got, err := box.Take()
		require.NoError(t, err)
		assert.Equal(t, []InboxItem{{Type: "user", Text: "a"}}, got)
		_, err = os.Stat(filepath.Join(box.Dir, "bad", "0-000000.json"))
		require.NoError(t, err)
	})
	t.Run("moves an oversize file to bad", func(t *testing.T) {
		box := Inbox{Dir: t.TempDir()}
		big := `{"type":"user","text":"` + strings.Repeat("x", maxInboxFile) + `"}`
		require.NoError(t, os.WriteFile(filepath.Join(box.Dir, "0-000000.json"), []byte(big), 0o600))
		got, err := box.Take()
		require.NoError(t, err)
		assert.Empty(t, got)
		_, err = os.Stat(filepath.Join(box.Dir, "bad", "0-000000.json"))
		require.NoError(t, err)
	})
	t.Run("ignores temp files and directories", func(t *testing.T) {
		box := Inbox{Dir: t.TempDir()}
		require.NoError(t, os.WriteFile(filepath.Join(box.Dir, ".tmp-1.json"), []byte(`{"type":"user","text":"x"}`), 0o600))
		require.NoError(t, os.Mkdir(filepath.Join(box.Dir, "sub.json"), 0o700))
		got, err := box.Take()
		require.NoError(t, err)
		assert.Empty(t, got)
		_, err = os.Stat(filepath.Join(box.Dir, ".tmp-1.json"))
		require.NoError(t, err)
	})
}
