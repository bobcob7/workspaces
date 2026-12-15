package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/claude"
	"github.com/bobcob7/workspaces/internal/config"
	"github.com/bobcob7/workspaces/internal/lifetime"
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
