package cli

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/claude"
	"github.com/bobcob7/workspaces/internal/config"
	"github.com/bobcob7/workspaces/internal/mailapi"
	"github.com/bobcob7/workspaces/internal/workspace"
)

func TestTrustKeeper_EnsureTrust(t *testing.T) {
	newKeeper := func(t *testing.T) (trustKeeper, *claudeClientMock, string) {
		t.Helper()
		state := t.TempDir()
		store := workspace.New(slog.New(slog.NewJSONHandler(io.Discard, nil)), nil, nil, nil, "/cfg/workspaces", state)
		cl := &claudeClientMock{}
		app, _, _ := newTestApp()
		app.claude, app.workspaces = cl, store
		app.paths = config.NewPaths("/cfg")
		return trustKeeper{app: app}, cl, state
	}
	t.Run("trusts the workspace directory below the workspaces root", func(t *testing.T) {
		k, cl, _ := newKeeper(t)
		cl.TrustFunc = func(context.Context, string, string, func(string, bool) error) error { return nil }
		ws := &workspace.Workspace{ID: "x", Path: "/cfg/workspaces/x"}
		require.NoError(t, k.EnsureTrust(t.Context(), ws))
		require.Len(t, cl.TrustCalls(), 1)
		assert.Equal(t, "/cfg/workspaces/x", cl.TrustCalls()[0].Dir)
		assert.Equal(t, "/cfg/workspaces", cl.TrustCalls()[0].Parent)
	})
	t.Run("a legacy workspace is trusted at its repo's directory", func(t *testing.T) {
		k, cl, _ := newKeeper(t)
		cl.TrustFunc = func(context.Context, string, string, func(string, bool) error) error { return nil }
		ws := &workspace.Workspace{ID: "x", Path: "/cfg/workspaces/x", Repos: []workspace.Repo{{Path: "buff-bear"}}}
		require.NoError(t, k.EnsureTrust(t.Context(), ws))
		assert.Equal(t, "/cfg/workspaces/x/buff-bear", cl.TrustCalls()[0].Dir)
	})
	t.Run("a new one-repo workspace is trusted at the workspace directory", func(t *testing.T) {
		k, cl, _ := newKeeper(t)
		cl.TrustFunc = func(context.Context, string, string, func(string, bool) error) error { return nil }
		ws := &workspace.Workspace{ID: "x", Path: "/cfg/workspaces/x", SessionDir: ".", Repos: []workspace.Repo{{Path: "buff-bear"}}}
		require.NoError(t, k.EnsureTrust(t.Context(), ws))
		assert.Equal(t, "/cfg/workspaces/x", cl.TrustCalls()[0].Dir)
	})
	t.Run("records the trust it adds in state/<id>/trust", func(t *testing.T) {
		k, cl, state := newKeeper(t)
		require.NoError(t, os.MkdirAll(filepath.Join(state, "x"), 0o700))
		cl.TrustFunc = func(_ context.Context, dir, _ string, record func(string, bool) error) error {
			return record(dir, true)
		}
		ws := &workspace.Workspace{ID: "x", Path: "/cfg/workspaces/x"}
		require.NoError(t, k.EnsureTrust(t.Context(), ws))
		data, err := os.ReadFile(filepath.Join(state, "x", "trust"))
		require.NoError(t, err)
		assert.Contains(t, string(data), `dir = "/cfg/workspaces/x"`)
		assert.Contains(t, string(data), "created_entry = true")
	})
	t.Run("keeps created_entry when the old record names the same directory", func(t *testing.T) {
		cases := map[string]struct {
			old  string
			want string
		}{
			"same directory":  {old: "/cfg/workspaces/x", want: "created_entry = true"},
			"other directory": {old: "/cfg/workspaces/x/buff-bear", want: "created_entry = false"},
		}
		for name, tc := range cases {
			t.Run(name, func(t *testing.T) {
				k, cl, state := newKeeper(t)
				require.NoError(t, os.MkdirAll(filepath.Join(state, "x"), 0o700))
				require.NoError(t, k.app.workspaces.RecordTrust("x", tc.old, true))
				cl.TrustFunc = func(_ context.Context, dir, _ string, record func(string, bool) error) error {
					return record(dir, false)
				}
				require.NoError(t, k.EnsureTrust(t.Context(), &workspace.Workspace{ID: "x", Path: "/cfg/workspaces/x"}))
				data, err := os.ReadFile(filepath.Join(state, "x", "trust"))
				require.NoError(t, err)
				assert.Contains(t, string(data), tc.want)
			})
		}
	})
	t.Run("returns a refused directory as is", func(t *testing.T) {
		k, cl, _ := newKeeper(t)
		cl.TrustFunc = func(context.Context, string, string, func(string, bool) error) error {
			return claude.ErrNotWorkspace
		}
		err := k.EnsureTrust(t.Context(), &workspace.Workspace{ID: "x", Path: "/cfg/workspaces/x"})
		assert.ErrorIs(t, err, claude.ErrNotWorkspace)
	})
	t.Run("reports a failure, and resolves it on the next success", func(t *testing.T) {
		k, cl, state := newKeeper(t)
		k.app.paths.State = state
		require.NoError(t, os.MkdirAll(filepath.Join(state, "x"), 0o700))
		mc := &mailClientMock{MailReportFunc: func(context.Context, mailapi.ReportRequest) (mailapi.Sent, error) { return mailapi.Sent{}, nil }}
		k.app.dialMail = func(context.Context, bool) (mailClient, error) { return mc, nil }
		ws := &workspace.Workspace{ID: "x", Path: "/cfg/workspaces/x"}
		cl.TrustFunc = func(context.Context, string, string, func(string, bool) error) error { return claude.ErrNotWorkspace }
		require.ErrorIs(t, k.EnsureTrust(t.Context(), ws), claude.ErrNotWorkspace)
		cl.TrustFunc = func(context.Context, string, string, func(string, bool) error) error { return nil }
		require.NoError(t, k.EnsureTrust(t.Context(), ws))
		require.NoError(t, k.EnsureTrust(t.Context(), ws))
		require.Len(t, mc.MailReportCalls(), 2)
		assert.False(t, mc.MailReportCalls()[0].R.Untrusted.Resolved)
		assert.True(t, mc.MailReportCalls()[1].R.Untrusted.Resolved)
	})
}
