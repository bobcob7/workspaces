package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/claude"
	"github.com/bobcob7/workspaces/internal/config"
	"github.com/bobcob7/workspaces/internal/lifetime"
	"github.com/bobcob7/workspaces/internal/lockfile"
	"github.com/bobcob7/workspaces/internal/workspace"
)

func runSendCmd(t *testing.T, e *mockedApp, args ...string) int {
	t.Helper()
	e.stdout.Reset()
	e.stderr.Reset()
	return e.app.execute(t.Context(), e.app.newRootCmd(), append([]string{"send"}, args...))
}

// sendApp is a test App outside any workspace, where workspace "a" has the
// Claude Code session s1 and the client lists it; sent collects what Send got.
func sendApp(t *testing.T) (e *mockedApp, sent *[]string) {
	t.Helper()
	e = newMailApp(t)
	e.outside()
	e.app.paths = config.NewPaths(t.TempDir())
	agentIn(e, "a")
	base := e.lifetime.ListFunc
	e.lifetime.ListFunc = func(ctx context.Context) (lifetime.Listing, error) {
		l, err := base(ctx)
		for i := range l.Workspaces {
			if s := l.Workspaces[i].Session; s != nil {
				s.ID = "s1"
			}
		}
		return l, err
	}
	sent = new([]string)
	e.app.claude = &claudeClientMock{
		AgentsFunc: func(context.Context, claude.ListOptions) ([]claude.Session, error) {
			return []claude.Session{{ID: "s1"}}, nil
		},
		SendFunc: func(_ context.Context, _ *claude.Session, m string) error {
			*sent = append(*sent, m)
			return nil
		},
		TrustFunc: func(context.Context, string, string, func(string, bool) error) error { return nil },
		RouteFunc: func(string, string) {},
	}
	return e, sent
}

func TestSend(t *testing.T) {
	t.Run("types the text and prints the JSON shape", func(t *testing.T) {
		e, sent := sendApp(t)
		require.Equal(t, exitOK, runSendCmd(t, e, "--json", "a", "hello"), e.stderr.String())
		assert.Equal(t, []string{"hello"}, *sent)
		out := jsonObjectOf(t, e.stdout.String())
		assert.Equal(t, map[string]any{"workspace": "a", "session": "s1", "sent": true}, out)
	})
	t.Run("text mode prints a line", func(t *testing.T) {
		e, _ := sendApp(t)
		require.Equal(t, exitOK, runSendCmd(t, e, "a", "hello"), e.stderr.String())
		assert.Equal(t, "sent to a\n", e.stdout.String())
	})
	t.Run("reads --file", func(t *testing.T) {
		e, sent := sendApp(t)
		path := filepath.Join(t.TempDir(), "m.txt")
		require.NoError(t, os.WriteFile(path, []byte("from a file\nline 2"), 0o600))
		require.Equal(t, exitOK, runSendCmd(t, e, "a", "--file", path), e.stderr.String())
		assert.Equal(t, []string{"from a file\nline 2"}, *sent)
	})
	t.Run("reads stdin with --file -", func(t *testing.T) {
		e, sent := sendApp(t)
		e.app.stdin = strings.NewReader("piped")
		require.Equal(t, exitOK, runSendCmd(t, e, "a", "--file", "-"), e.stderr.String())
		assert.Equal(t, []string{"piped"}, *sent)
	})
	t.Run("blank text is a usage error", func(t *testing.T) {
		e, sent := sendApp(t)
		require.Equal(t, exitUsage, runSendCmd(t, e, "--json", "a", "  \n"))
		assert.Empty(t, *sent)
	})
	t.Run("text over 64 KiB is a usage error", func(t *testing.T) {
		e, sent := sendApp(t)
		require.Equal(t, exitUsage, runSendCmd(t, e, "--json", "a", strings.Repeat("x", maxSendBytes+1)))
		assert.Empty(t, *sent)
	})
	t.Run("text exactly 64 KiB is sent", func(t *testing.T) {
		e, sent := sendApp(t)
		text := strings.Repeat("x", maxSendBytes)
		require.Equal(t, exitOK, runSendCmd(t, e, "--json", "a", text), e.stderr.String())
		assert.Equal(t, []string{text}, *sent)
	})
	t.Run("TEXT together with --file is a usage error", func(t *testing.T) {
		e, sent := sendApp(t)
		path := filepath.Join(t.TempDir(), "m.txt")
		require.NoError(t, os.WriteFile(path, []byte("from a file"), 0o600))
		require.Equal(t, exitUsage, runSendCmd(t, e, "--json", "a", "text", "--file", path))
		assert.Contains(t, e.stderr.String(), "not both")
		assert.Empty(t, *sent)
	})
	t.Run("a --file over 64 KiB is a usage error", func(t *testing.T) {
		e, sent := sendApp(t)
		path := filepath.Join(t.TempDir(), "big.txt")
		require.NoError(t, os.WriteFile(path, []byte(strings.Repeat("x", maxSendBytes+1)), 0o600))
		require.Equal(t, exitUsage, runSendCmd(t, e, "--json", "a", "--file", path))
		assert.Contains(t, e.stderr.String(), "over")
		assert.Empty(t, *sent)
	})
	t.Run("a --file of exactly 64 KiB is sent", func(t *testing.T) {
		e, sent := sendApp(t)
		text := strings.Repeat("x", maxSendBytes)
		path := filepath.Join(t.TempDir(), "max.txt")
		require.NoError(t, os.WriteFile(path, []byte(text), 0o600))
		require.Equal(t, exitOK, runSendCmd(t, e, "--json", "a", "--file", path), e.stderr.String())
		assert.Equal(t, []string{text}, *sent)
	})
	t.Run("a missing --file is a usage error", func(t *testing.T) {
		e, sent := sendApp(t)
		require.Equal(t, exitUsage, runSendCmd(t, e, "--json", "a", "--file", filepath.Join(t.TempDir(), "nope")))
		assert.Empty(t, *sent)
	})
	for name, sess := range map[string]*lifetime.Session{
		"a ws-runner agent session": {Kind: lifetime.KindAgent, Runner: lifetime.RunnerWS, ID: "s1"},
		"a non-agent session":       {Kind: lifetime.KindShell, ID: "s1"},
		"an empty session id":       {Kind: lifetime.KindAgent, Runner: lifetime.RunnerClaude, ID: ""},
	} {
		t.Run(name+" is a usage error with nothing sent", func(t *testing.T) {
			e, sent := sendApp(t)
			e.lifetime.ListFunc = func(context.Context) (lifetime.Listing, error) {
				tree := machineTree()
				entries := make([]lifetime.Entry, 0, len(tree))
				for i := range tree {
					entry := lifetime.Entry{Workspace: tree[i]}
					if tree[i].ID == "a" {
						cp := *sess
						entry.Session = &cp
					}
					entries = append(entries, entry)
				}
				return lifetime.Listing{Workspaces: entries}, nil
			}
			require.Equal(t, exitUsage, runSendCmd(t, e, "--json", "a", "hi"))
			assert.Contains(t, e.stderr.String(), "a has no Claude Code session to send to")
			assert.Empty(t, *sent)
		})
	}
	t.Run("a workspace without a session is a usage error", func(t *testing.T) {
		e, sent := sendApp(t)
		require.Equal(t, exitUsage, runSendCmd(t, e, "--json", "b", "hi"))
		assert.Contains(t, e.stderr.String(), "b has no Claude Code session to send to")
		assert.Empty(t, *sent)
	})
	t.Run("a session Claude Code doesn't list is claude_failed", func(t *testing.T) {
		e, sent := sendApp(t)
		e.app.claude = &claudeClientMock{AgentsFunc: func(context.Context, claude.ListOptions) ([]claude.Session, error) { return nil, nil }}
		runSendCmd(t, e, "--json", "a", "hi")
		assert.Equal(t, "claude_failed", mailErrCode(t, e))
		assert.Empty(t, *sent)
	})
	t.Run("a message that isn't recorded is claude_failed", func(t *testing.T) {
		e, _ := sendApp(t)
		cl, ok := e.app.claude.(*claudeClientMock)
		require.True(t, ok)
		cl.SendFunc = func(context.Context, *claude.Session, string) error { return claude.ErrNotDelivered }
		runSendCmd(t, e, "--json", "a", "hi")
		assert.Equal(t, "claude_failed", mailErrCode(t, e))
	})
	t.Run("a session with a dialog is session_dialog_open", func(t *testing.T) {
		e, _ := sendApp(t)
		cl, ok := e.app.claude.(*claudeClientMock)
		require.True(t, ok)
		cl.SendFunc = func(context.Context, *claude.Session, string) error {
			return &claude.DialogError{Waiting: "permission prompt"}
		}
		require.Equal(t, exitFailed, runSendCmd(t, e, "--json", "a", "hi"))
		assert.Equal(t, "session_dialog_open", mailErrCode(t, e))
		assert.Contains(t, e.stderr.String(), "Claude isn't at an empty prompt (permission prompt); nothing was sent. Open the session, or try again")
		assert.Empty(t, e.stdout.String())
	})
	t.Run("writes the session's trust and routes it before typing", func(t *testing.T) {
		e, _ := sendApp(t)
		cl, ok := e.app.claude.(*claudeClientMock)
		require.True(t, ok)
		e.store.SessionFunc = func(string) (workspace.Session, error) { return workspace.Session{ConfigDir: "/overlay"}, nil }
		var calls []string
		cl.TrustFunc = func(_ context.Context, dir, _ string, _ func(string, bool) error) error {
			calls = append(calls, "trust "+dir)
			return nil
		}
		cl.RouteFunc = func(id, dir string) { calls = append(calls, "route "+id+" "+dir) }
		cl.SendFunc = func(context.Context, *claude.Session, string) error {
			calls = append(calls, "send")
			return nil
		}
		require.Equal(t, exitOK, runSendCmd(t, e, "a", "hi"), e.stderr.String())
		ws, err := e.store.Find("a")
		require.NoError(t, err)
		assert.Equal(t, []string{"trust " + ws.TrustDir(), "route s1 /overlay", "send"}, calls)
	})
	t.Run("a folder Claude Code doesn't trust is claude_untrusted", func(t *testing.T) {
		e, _ := sendApp(t)
		cl, ok := e.app.claude.(*claudeClientMock)
		require.True(t, ok)
		cl.SendFunc = func(context.Context, *claude.Session, string) error {
			return fmt.Errorf("%w: /ws/a", claude.ErrUntrusted)
		}
		require.Equal(t, exitFailed, runSendCmd(t, e, "--json", "a", "hi"))
		assert.Equal(t, "claude_untrusted", mailErrCode(t, e))
		assert.Contains(t, e.stderr.String(), "/ws/a")
	})
	t.Run("a trust that can't be written is a warning, and the message is still sent", func(t *testing.T) {
		e, sent := sendApp(t)
		cl, ok := e.app.claude.(*claudeClientMock)
		require.True(t, ok)
		cl.TrustFunc = func(context.Context, string, string, func(string, bool) error) error { return errTest }
		require.Equal(t, exitOK, runSendCmd(t, e, "a", "hi"), e.stderr.String())
		assert.Equal(t, []string{"hi"}, *sent)
		assert.Contains(t, e.stderr.String(), "ws: warning: couldn't re-trust")
	})
	t.Run("an untrusted folder says why ws couldn't trust it", func(t *testing.T) {
		e, _ := sendApp(t)
		cl, ok := e.app.claude.(*claudeClientMock)
		require.True(t, ok)
		cl.TrustFunc = func(context.Context, string, string, func(string, bool) error) error { return errTest }
		cl.SendFunc = func(context.Context, *claude.Session, string) error { return claude.ErrUntrusted }
		require.Equal(t, exitFailed, runSendCmd(t, e, "--json", "a", "hi"))
		assert.Equal(t, "claude_untrusted", mailErrCode(t, e))
		assert.Contains(t, e.stderr.String(), errTest.Error())
	})
	t.Run("a dialog after the paste says the text may be left in the box", func(t *testing.T) {
		e, _ := sendApp(t)
		cl, ok := e.app.claude.(*claudeClientMock)
		require.True(t, ok)
		cl.SendFunc = func(context.Context, *claude.Session, string) error {
			return &claude.DialogError{Waiting: "permission prompt", Pasted: true}
		}
		require.Equal(t, exitFailed, runSendCmd(t, e, "--json", "a", "hi"))
		assert.Equal(t, "session_dialog_open", mailErrCode(t, e))
		assert.Contains(t, e.stderr.String(), "Claude isn't at an empty prompt (permission prompt); the message wasn't sent, but the text may be left in the input box. Open the session and send or clear it")
		assert.NotContains(t, e.stderr.String(), "try again")
	})
	for name, tc := range map[string]struct {
		err  error
		code string
		exit int
	}{
		"a claude attach that exits is claude_failed":     {claude.ErrAttachExited, "claude_failed", exitFailed},
		"a message with nothing to type is a usage error": {claude.ErrBlankMessage, "usage", exitUsage},
	} {
		t.Run(name, func(t *testing.T) {
			e, _ := sendApp(t)
			cl, ok := e.app.claude.(*claudeClientMock)
			require.True(t, ok)
			cl.SendFunc = func(context.Context, *claude.Session, string) error { return tc.err }
			require.Equal(t, tc.exit, runSendCmd(t, e, "--json", "a", "hi"))
			assert.Equal(t, tc.code, mailErrCode(t, e))
		})
	}
	t.Run("an agent's shell is refused", func(t *testing.T) {
		e, sent := sendApp(t)
		e.app.environ = []string{"WS_AGENT_WORKSPACE=plan"}
		require.Equal(t, exitRefused, runSendCmd(t, e, "--json", "a", "hi"))
		assert.Equal(t, "person_only", mailErrCode(t, e))
		assert.Empty(t, *sent)
	})
	t.Run("an unknown workspace is not found", func(t *testing.T) {
		e, _ := sendApp(t)
		require.Equal(t, exitNotFound, runSendCmd(t, e, "--json", "nowhere", "hi"))
	})
}

func TestSend_lock(t *testing.T) {
	lockPath := func(e *mockedApp) string { return filepath.Join(e.app.paths.State, "a", "send.lock") }
	t.Run("a send waits while send.lock is held, then proceeds", func(t *testing.T) {
		e, sent := sendApp(t)
		held, err := lockfile.Exclusive(t.Context(), lockPath(e))
		require.NoError(t, err)
		ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
		defer cancel()
		code := e.app.execute(ctx, e.app.newRootCmd(), []string{"send", "--json", "a", "hi"})
		assert.NotEqual(t, exitOK, code)
		assert.Contains(t, e.stderr.String(), "waiting for lock", "send did not wait on send.lock")
		assert.Empty(t, *sent, "Send ran while the lock was held")
		held()
		require.Equal(t, exitOK, runSendCmd(t, e, "--json", "a", "hi"), e.stderr.String())
		assert.Equal(t, []string{"hi"}, *sent)
	})
	t.Run("the lock is released after a send, delivered or not", func(t *testing.T) {
		e, _ := sendApp(t)
		require.Equal(t, exitOK, runSendCmd(t, e, "--json", "a", "hi"), e.stderr.String())
		unlock, ok, err := lockfile.TryExclusive(lockPath(e))
		require.NoError(t, err)
		require.True(t, ok, "send.lock still held after a send")
		unlock()
		cl, isMock := e.app.claude.(*claudeClientMock)
		require.True(t, isMock)
		cl.SendFunc = func(context.Context, *claude.Session, string) error { return claude.ErrNotDelivered }
		runSendCmd(t, e, "--json", "a", "hi")
		unlock, ok, err = lockfile.TryExclusive(lockPath(e))
		require.NoError(t, err)
		require.True(t, ok, "send.lock still held after a failed send")
		unlock()
	})
}
