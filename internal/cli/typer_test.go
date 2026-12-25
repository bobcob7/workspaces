package cli

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/claude"
	"github.com/bobcob7/workspaces/internal/mailsvc"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// typerApp is sendApp with workspace "a" recording the background session s1,
// live and idle; sendErr is what Send returns.
func typerApp(t *testing.T, edit func(*workspace.Session, *claude.Session), sendErr error) (sessionTyper, *[]string) {
	t.Helper()
	typer, sent, _ := typerMockedApp(t, edit, sendErr)
	return typer, sent
}

func typerMockedApp(t *testing.T, edit func(*workspace.Session, *claude.Session), sendErr error) (sessionTyper, *[]string, *mockedApp) {
	t.Helper()
	e, _ := sendApp(t)
	record := workspace.Session{Kind: workspace.SessionClaude, ClaudeSessionID: "s1"}
	live := claude.Session{ID: "s1", PID: 42, Status: "idle"}
	if edit != nil {
		edit(&record, &live)
	}
	sent := new([]string)
	e.app.claude = &claudeClientMock{
		AgentsFunc: func(context.Context, claude.ListOptions) ([]claude.Session, error) {
			return []claude.Session{live}, nil
		},
		TrustFunc: func(context.Context, string, string, func(string, bool) error) error { return nil },
		RouteFunc: func(string, string) {},
		SendFunc: func(_ context.Context, _ *claude.Session, m string) error {
			*sent = append(*sent, m)
			return sendErr
		},
	}
	e.store.FindFunc = func(arg string) (workspace.Workspace, error) {
		if arg != "a" {
			return workspace.Workspace{}, workspace.ErrNotFound
		}
		return workspace.Workspace{ID: "a"}, nil
	}
	e.store.SessionFunc = func(string) (workspace.Session, error) { return record, nil }
	return sessionTyper{app: e.app}, sent, e
}

func TestSessionTyper(t *testing.T) {
	t.Run("types into the live idle session", func(t *testing.T) {
		typer, sent := typerApp(t, nil, nil)
		require.NoError(t, typer.Type(t.Context(), "a", "notice"))
		assert.Equal(t, []string{"notice"}, *sent)
	})
	for name, c := range map[string]struct {
		edit   func(*workspace.Session, *claude.Session)
		reason string
	}{
		"a session with no process is stopped": {func(_ *workspace.Session, s *claude.Session) { s.PID = 0 }, reasonStopped},
		"a session not listed is stopped":      {func(s *workspace.Session, _ *claude.Session) { s.ClaudeSessionID = "s2" }, reasonStopped},
		"a shell is stopped":                   {func(s *workspace.Session, _ *claude.Session) { s.Kind = workspace.SessionShell }, reasonStopped},
		"a busy session isn't typed into":      {func(_ *workspace.Session, s *claude.Session) { s.Status = "busy" }, reasonBusy},
	} {
		t.Run(name, func(t *testing.T) {
			typer, sent := typerApp(t, c.edit, nil)
			refused, ok := errors.AsType[mailsvc.NotTyped](typer.Type(t.Context(), "a", "notice"))
			require.True(t, ok)
			assert.Equal(t, c.reason, refused.Reason())
			assert.True(t, refused.Retry())
			assert.Empty(t, *sent)
		})
	}
	t.Run("headless Claude and the ws runner are never typed to", func(t *testing.T) {
		typer, sent := typerApp(t, func(s *workspace.Session, _ *claude.Session) { s.Kind = workspace.SessionRunner }, nil)
		require.ErrorIs(t, typer.Type(t.Context(), "a", "notice"), mailsvc.ErrNoTyping)
		assert.Empty(t, *sent)
	})
	t.Run("a workspace that is gone is never typed to", func(t *testing.T) {
		typer, _ := typerApp(t, nil, nil)
		require.ErrorIs(t, typer.Type(t.Context(), "gone", "notice"), mailsvc.ErrNoTyping)
	})
	for name, c := range map[string]struct {
		err    error
		reason string
		retry  bool
	}{
		"not recorded":  {claude.ErrNotDelivered, reasonUnread, false},
		"pasted text":   {&claude.DialogError{Waiting: "x", Pasted: true}, reasonDialog, false},
		"early failure": {fmt.Errorf("x: %w", claude.ErrNothingTyped), reasonUnreached, true},
		"a dialog":      {&claude.DialogError{Waiting: "permission prompt"}, reasonDialog, true},
		"untrusted":     {claude.ErrUntrusted, reasonUntrusted, true},
		"no session":    {claude.ErrNoSession, reasonStopped, true},
	} {
		t.Run("Send's "+name+" has a reason", func(t *testing.T) {
			typer, _ := typerApp(t, nil, c.err)
			err := typer.Type(t.Context(), "a", "notice")
			require.ErrorIs(t, err, c.err)
			refused, ok := errors.AsType[mailsvc.NotTyped](err)
			require.True(t, ok)
			assert.Equal(t, c.reason, refused.Reason())
			assert.Equal(t, c.retry, refused.Retry())
		})
	}
	t.Run("an unexplained failure of Send may have typed the text", func(t *testing.T) {
		typer, _ := typerApp(t, nil, errTest)
		err := typer.Type(t.Context(), "a", "notice")
		require.ErrorIs(t, err, errTest)
		_, ok := errors.AsType[mailsvc.NotTyped](err)
		assert.False(t, ok)
	})
	for name, breakIt := range map[string]func(*mockedApp){
		"the lookup of the workspace": func(e *mockedApp) {
			e.store.FindFunc = func(string) (workspace.Workspace, error) { return workspace.Workspace{}, errTest }
		},
		"the session record": func(e *mockedApp) {
			e.store.SessionFunc = func(string) (workspace.Session, error) { return workspace.Session{}, errTest }
		},
		"claude agents": func(e *mockedApp) {
			client, ok := e.app.claude.(*claudeClientMock)
			require.True(t, ok)
			client.AgentsFunc = func(context.Context, claude.ListOptions) ([]claude.Session, error) { return nil, errTest }
		},
		"the send lock": func(e *mockedApp) { e.app.paths.State = "/dev/null" },
	} {
		t.Run(name+" failing is before anything is typed, and retried", func(t *testing.T) {
			typer, sent, e := typerMockedApp(t, nil, nil)
			breakIt(e)
			refused, ok := errors.AsType[mailsvc.NotTyped](typer.Type(t.Context(), "a", "notice"))
			require.True(t, ok)
			assert.True(t, refused.Retry())
			assert.Equal(t, reasonUnreached, refused.Reason())
			assert.Empty(t, *sent)
		})
	}
}
