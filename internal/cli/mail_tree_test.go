package cli

import (
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/loop"
	"github.com/bobcob7/workspaces/internal/mailsvc"
	"github.com/bobcob7/workspaces/internal/workspace"
)

func TestMailTree_person(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	tree := mailTree{state: state, log: slog.New(slog.DiscardHandler), self: localRef, workspaces: &workspaceStoreMock{
		ListFunc: func() ([]workspace.Workspace, error) {
			return []workspace.Workspace{
				{ID: "boss", Name: "Fix login", Hidden: true},
				{ID: "kid", Parent: "boss"},
				{ID: "far", Environment: "box"},
				{ID: "run"},
				{ID: "bad"},
			}, nil
		},
	}}
	data := loop.NewDataStore(state)
	require.NoError(t, data.WriteRunMark("run", loop.RunMark{Loop: "deps"}))
	require.NoError(t, data.WriteRunMark("kid", loop.RunMark{Loop: "deps"}))
	require.NoError(t, os.MkdirAll(filepath.Join(state, "bad"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(state, "bad", "loop.toml"), []byte("version = 99\n"), 0o600))
	t.Run("Roots are the roots on this machine", func(t *testing.T) {
		assert.Equal(t, []string{"boss", "run", "bad"}, tree.Roots())
	})
	t.Run("LoopRun is a root with a run mark", func(t *testing.T) {
		assert.True(t, tree.LoopRun("run"))
		assert.False(t, tree.LoopRun("boss"), "no mark")
		assert.False(t, tree.LoopRun("kid"), "not a root")
		assert.False(t, tree.LoopRun("nobody"))
	})
	t.Run("LoopRun takes a root with an unreadable mark for a loop run", func(t *testing.T) {
		assert.True(t, tree.LoopRun("bad"))
	})
	t.Run("Describe reads the record", func(t *testing.T) {
		got, ok := tree.Describe("boss")
		assert.True(t, ok)
		assert.Equal(t, mailsvc.WorkspaceInfo{Name: "Fix login", Hidden: true}, got)
		got, ok = tree.Describe("kid")
		assert.True(t, ok)
		assert.Equal(t, mailsvc.WorkspaceInfo{Parent: "boss"}, got)
		_, ok = tree.Describe("nobody")
		assert.False(t, ok)
	})
}
