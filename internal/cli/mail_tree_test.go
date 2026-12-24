package cli

import (
	"log/slog"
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
			}, nil
		},
	}}
	data := loop.NewDataStore(state)
	require.NoError(t, data.WriteRunMark("run", loop.RunMark{Loop: "deps"}))
	require.NoError(t, data.WriteRunMark("kid", loop.RunMark{Loop: "deps"}))
	t.Run("Roots are the roots on this machine", func(t *testing.T) {
		assert.Equal(t, []string{"boss", "run"}, tree.Roots())
	})
	t.Run("LoopRun is a root with a run mark", func(t *testing.T) {
		assert.True(t, tree.LoopRun("run"))
		assert.False(t, tree.LoopRun("boss"), "no mark")
		assert.False(t, tree.LoopRun("kid"), "not a root")
		assert.False(t, tree.LoopRun("nobody"))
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
