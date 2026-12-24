package cli

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/config"
	"github.com/bobcob7/workspaces/internal/review/record"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// callerWorkspace is the workspace the working directory is in, for the cases
// that have one.
const callerWorkspace = "fix-login-d8efb24f"

func TestReviewCaller(t *testing.T) {
	rows := []struct {
		name        string
		environment string
		environ     []string
		// enclosing is whether the working directory is in callerWorkspace.
		enclosing bool
		// session is the kind of session callerWorkspace records, or "" for none.
		session workspace.SessionKind
		// unreadable is whether callerWorkspace's session record can't be read.
		unreadable bool
		want      reviewCaller
		// lists is how many times findReviewCaller reads a session record.
		reads int
	}{
		{name: "no marker and no workspace is a person", want: reviewCaller{}},
		{name: "a marker and no workspace is an agent with no workspace", environ: []string{"CLAUDECODE=1"}, want: reviewCaller{agent: true, reason: "CLAUDECODE is set"}},
		{name: "WS_AGENT_WORKSPACE alone is an agent in that workspace", environ: []string{"WS_AGENT_WORKSPACE=agent-ws"}, want: reviewCaller{agent: true, workspace: "agent-ws", reason: "WS_AGENT_WORKSPACE is set"}},
		{name: "both variables use WS_AGENT_WORKSPACE", environ: []string{"CLAUDECODE=1", "WS_AGENT_WORKSPACE=agent-ws"}, want: reviewCaller{agent: true, workspace: "agent-ws", reason: "WS_AGENT_WORKSPACE is set"}},
		{name: "an empty WS_AGENT_WORKSPACE counts as not set", environ: []string{"WS_AGENT_WORKSPACE="}, want: reviewCaller{}},
		{name: "an empty CLAUDECODE counts as not set", environ: []string{"CLAUDECODE="}, want: reviewCaller{}},
		{name: "CLAUDECODE with an enclosing workspace is an agent in it", environ: []string{"CLAUDECODE=1"}, enclosing: true, want: reviewCaller{agent: true, workspace: callerWorkspace, reason: "CLAUDECODE is set"}},
		{name: "CLAUDECODE with an enclosing workspace and a shell is still an agent", environ: []string{"CLAUDECODE=1"}, enclosing: true, session: workspace.SessionShell, want: reviewCaller{agent: true, workspace: callerWorkspace, reason: "CLAUDECODE is set"}},
		{name: "an enclosing workspace with an agent session is an agent", enclosing: true, session: workspace.SessionClaude, want: reviewCaller{agent: true, workspace: callerWorkspace, reason: "the working directory is in an agent's workspace"}, reads: 1},
		{name: "an enclosing workspace with a shell session is a person", enclosing: true, session: workspace.SessionShell, reads: 1},
		{name: "an enclosing workspace with no session is a person", enclosing: true, reads: 1},
		{name: "an enclosing workspace with an unreadable session record is an agent", enclosing: true, unreadable: true, want: reviewCaller{agent: true, workspace: callerWorkspace, reason: "the workspace's session record can't be read"}, reads: 1},
		{name: "an enclosing workspace with a runner session is an agent", enclosing: true, session: workspace.SessionRunner, want: reviewCaller{agent: true, workspace: callerWorkspace, reason: "the working directory is in an agent's workspace"}, reads: 1},
		{name: "a marker settles it, so no record is read", environ: []string{"WS_AGENT_WORKSPACE=agent-ws"}, enclosing: true, session: workspace.SessionClaude, want: reviewCaller{agent: true, workspace: "agent-ws", reason: "WS_AGENT_WORKSPACE is set"}},
		{name: "an environment name is a person even with CLAUDECODE", environment: "vega", environ: []string{"CLAUDECODE=1"}, want: reviewCaller{}},
		{name: "an environment name is a person even with WS_AGENT_WORKSPACE", environment: "vega", environ: []string{"WS_AGENT_WORKSPACE=agent-ws"}, want: reviewCaller{}},
	}
	for _, tc := range rows {
		t.Run(tc.name, func(t *testing.T) {
			e := newMockedApp()
			e.app.environment = tc.environment
			e.app.environ = tc.environ
			e.app.getwd = func() (string, error) { return "/cfg/workspaces/" + callerWorkspace + "/repo", nil }
			e.store.ContainingFunc = func(string) (workspace.Workspace, error) {
				if !tc.enclosing {
					return workspace.Workspace{}, workspace.ErrNotFound
				}
				return workspace.Workspace{ID: callerWorkspace}, nil
			}
			e.store.SessionFunc = func(id string) (workspace.Session, error) {
				assert.Equal(t, callerWorkspace, id)
				switch {
				case tc.unreadable:
					return workspace.Session{}, errors.New("unknown session record version")
				case tc.session == "":
					return workspace.Session{}, workspace.ErrNoSession
				}
				return workspace.Session{Kind: tc.session}, nil
			}
			got, err := e.app.findReviewCaller()
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
			assert.Len(t, e.store.SessionCalls(), tc.reads)
			assert.Empty(t, e.lifetime.ListCalls())
		})
	}
}

func TestReviewCallerStoreError(t *testing.T) {
	e := newMockedApp()
	boom := errors.New("store is down")
	e.store.ContainingFunc = func(string) (workspace.Workspace, error) { return workspace.Workspace{}, boom }
	got, err := e.app.findReviewCaller()
	require.ErrorIs(t, err, boom)
	assert.Equal(t, reviewCaller{}, got)
}

func TestReviewCallerInReviewWorkspace(t *testing.T) {
	t.Run("outside any workspace is empty", func(t *testing.T) {
		e := newMockedApp()
		e.app.getwd = func() (string, error) { return "/elsewhere", nil }
		id, err := e.app.inReviewWorkspace()
		require.NoError(t, err)
		assert.Empty(t, id)
	})
	t.Run("a workspace with no review record is empty", func(t *testing.T) {
		e := newMockedApp()
		e.app.paths = config.NewPaths(t.TempDir())
		insideWorkspace(e)
		id, err := e.app.inReviewWorkspace()
		require.NoError(t, err)
		assert.Empty(t, id)
	})
	t.Run("a workspace with a review record is that workspace", func(t *testing.T) {
		e := newMockedApp()
		e.app.paths = config.NewPaths(t.TempDir())
		insideWorkspace(e)
		require.NoError(t, os.MkdirAll(filepath.Join(e.app.paths.State, callerWorkspace), 0o750))
		rec := record.Record{Repo: "buff-bear", Ref: "3f2a9c1e3f2a9c1e3f2a9c1e3f2a9c1e3f2a9c1e", Profiles: []record.Profile{{Name: "go", Auto: true}}}
		require.NoError(t, record.Write(record.Path(e.app.paths.State, callerWorkspace), &rec))
		id, err := e.app.inReviewWorkspace()
		require.NoError(t, err)
		assert.Equal(t, callerWorkspace, id)
	})
	t.Run("an unreadable review record is an error", func(t *testing.T) {
		e := newMockedApp()
		e.app.paths = config.NewPaths(t.TempDir())
		insideWorkspace(e)
		require.NoError(t, os.MkdirAll(filepath.Join(e.app.paths.State, callerWorkspace), 0o750))
		require.NoError(t, os.WriteFile(record.Path(e.app.paths.State, callerWorkspace), []byte("version = 99\n"), 0o600))
		_, err := e.app.inReviewWorkspace()
		require.Error(t, err)
	})
	t.Run("a store error other than not found is returned", func(t *testing.T) {
		e := newMockedApp()
		boom := errors.New("store is down")
		e.store.ContainingFunc = func(string) (workspace.Workspace, error) { return workspace.Workspace{}, boom }
		_, err := e.app.inReviewWorkspace()
		require.ErrorIs(t, err, boom)
	})
}

func TestReviewCallerRemovesNothing(t *testing.T) {
	app := New("test", nil, io.Discard, io.Discard, &configLoaderMock{}, nil)
	stores := app.newStores(config.NewPaths(t.TempDir()), testConfig())
	app.workspaces, app.lifetime = stores.workspaces, stores.lifetime
	ws, lock, err := stores.workspaces.Create(t.Context(), workspace.CreateOptions{Offline: true})
	require.NoError(t, err)
	require.NoError(t, stores.workspaces.RecordSession(ws.ID, workspace.SessionShell, ""))
	// The shell is gone, so a removal pass would remove its workspace.
	lock.Unlock()
	app.getwd = func() (string, error) { return ws.Path, nil }
	got, err := app.findReviewCaller()
	require.NoError(t, err)
	assert.Equal(t, reviewCaller{}, got)
	assert.DirExists(t, ws.Path)
}
