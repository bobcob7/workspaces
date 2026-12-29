package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/agent"
	"github.com/bobcob7/workspaces/internal/claude"
	"github.com/bobcob7/workspaces/internal/config"
	"github.com/bobcob7/workspaces/internal/envproto"
	"github.com/bobcob7/workspaces/internal/lifetime"
	"github.com/bobcob7/workspaces/internal/runner"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// agentWS is the workspace whose Claude Code agent the session tests use.
const agentWS = "fix-login-d8efb24f"

// agentStarted is when the session's process started, in the fixtures.
var agentStarted = time.Date(2026, 11, 22, 9, 30, 0, 0, time.UTC)

// claudeAgent is the Claude Code session of agentWS, as claude agents lists it.
func claudeAgent() claude.Session {
	return claude.Session{
		ID:        "ab12cd34",
		SessionID: "5f1e2d3c-0000-4000-8000-000000000001",
		Name:      "Fix login",
		Cwd:       "/cfg/workspaces/" + agentWS,
		State:     claude.StateWorking,
		Status:    "busy",
		PID:       4321,
		StartedAt: agentStarted,
	}
}

// agentEntries is the workspace agentWS with session, as lifetime lists it.
func agentEntries(session *lifetime.Session) []lifetime.Entry {
	return []lifetime.Entry{{Workspace: listedWorkspace(agentWS), Session: session}}
}

// claudeSession is the lifetime session of a Claude Code agent with id ab12cd34.
func claudeSession() *lifetime.Session {
	return &lifetime.Session{Kind: lifetime.KindAgent, ID: "ab12cd34", Runner: lifetime.RunnerClaude, State: lifetime.StateWorking}
}

// agentTestOps is the agent's operations over a mocked App whose lifetime
// lists entries and whose claude is client.
func agentTestOps(entries []lifetime.Entry, client *claudeClientMock) *agentOperations {
	return agentTestOpsList(func(context.Context) (lifetime.Listing, error) {
		return lifetime.Listing{Workspaces: entries}, nil
	}, client)
}

// sendTestOps is agentTestOps with a state directory for the send lock.
func sendTestOps(t *testing.T, entries []lifetime.Entry, client *claudeClientMock) *agentOperations {
	t.Helper()
	ops := agentTestOps(entries, client)
	ops.app.paths.State = t.TempDir()
	return ops
}

// agentTestOpsList is agentTestOps with lifetime.List answered by list.
func agentTestOpsList(list func(context.Context) (lifetime.Listing, error), client *claudeClientMock) *agentOperations {
	e := newMockedApp()
	e.lifetime.ListFunc = list
	e.store.FindFunc = func(arg string) (workspace.Workspace, error) {
		if arg == agentWS {
			return listedWorkspace(agentWS), nil
		}
		return workspace.Workspace{}, workspace.ErrNotFound
	}
	e.app.claude = client
	return opsFor(e.app)
}

// listingAgents is a claude mock whose agents list is sessions.
func listingAgents(sessions ...claude.Session) *claudeClientMock {
	return &claudeClientMock{
		AgentsFunc: func(context.Context, claude.ListOptions) ([]claude.Session, error) {
			return sessions, nil
		},
		TrustFunc: func(context.Context, string, string, func(string, bool) error) error { return nil },
	}
}

func TestAgentOperations_agentStatus(t *testing.T) {
	t.Run("returns the session and its Claude Code agent", func(t *testing.T) {
		ops := agentTestOps(agentEntries(claudeSession()), listingAgents(claudeAgent()))
		got, err := ops.Run(t.Context(), envproto.OpAgentStatus, &envproto.WorkspaceArgs{Workspace: agentWS})
		require.NoError(t, err)
		assert.JSONEq(t, `{"workspace":"fix-login-d8efb24f","session":"ab12cd34","agent":{"id":"ab12cd34","session_id":"5f1e2d3c-0000-4000-8000-000000000001","name":"Fix login","state":"working","status":"busy","pid":4321,"started_at":"2026-11-22T09:30:00Z"}}`, string(got))
	})
	t.Run("an agent Claude Code doesn't list is null", func(t *testing.T) {
		ops := agentTestOps(agentEntries(claudeSession()), listingAgents())
		got, err := ops.Run(t.Context(), envproto.OpAgentStatus, &envproto.WorkspaceArgs{Workspace: agentWS})
		require.NoError(t, err)
		assert.JSONEq(t, `{"workspace":"fix-login-d8efb24f","session":"ab12cd34","agent":null}`, string(got))
	})
	t.Run("a shell workspace has no Claude Code agent", func(t *testing.T) {
		shell := &lifetime.Session{Kind: lifetime.KindShell}
		ops := agentTestOps(agentEntries(shell), listingAgents(claudeAgent()))
		_, err := ops.Run(t.Context(), envproto.OpAgentStatus, &envproto.WorkspaceArgs{Workspace: agentWS})
		re, ok := errors.AsType[*envproto.ReplyError](err)
		require.True(t, ok)
		assert.Equal(t, "usage", re.Code)
		assert.Equal(t, agentWS+" has no Claude Code agent", re.Message)
	})
	t.Run("a ws runner reports its lifetime state", func(t *testing.T) {
		runnerSession := &lifetime.Session{Kind: lifetime.KindAgent, ID: "rn-1", Runner: lifetime.RunnerWS, State: lifetime.StateStopped}
		got, err := agentTestOps(agentEntries(runnerSession), listingAgents()).Run(t.Context(), envproto.OpAgentStatus, &envproto.WorkspaceArgs{Workspace: agentWS})
		require.NoError(t, err)
		assert.JSONEq(t, `{"workspace":"fix-login-d8efb24f","session":"rn-1","agent":{"id":"rn-1","session_id":"","name":"fix-login-d8efb24f","state":"stopped","status":"","pid":null,"started_at":null}}`, string(got))
	})
	t.Run("a ws runner with a process reports its pid", func(t *testing.T) {
		runnerSession := &lifetime.Session{Kind: lifetime.KindAgent, ID: "rn-1", Runner: lifetime.RunnerWS, State: lifetime.StateWorking, PID: 777}
		got, err := agentTestOps(agentEntries(runnerSession), listingAgents()).Run(t.Context(), envproto.OpAgentStatus, &envproto.WorkspaceArgs{Workspace: agentWS})
		require.NoError(t, err)
		assert.Contains(t, string(got), `"pid":777`)
	})
	t.Run("an unknown workspace is workspace_not_found", func(t *testing.T) {
		_, err := agentTestOps(nil, listingAgents()).Run(t.Context(), envproto.OpAgentStatus, &envproto.WorkspaceArgs{Workspace: "gone"})
		re, ok := errors.AsType[*envproto.ReplyError](err)
		require.True(t, ok)
		assert.Equal(t, "workspace_not_found", re.Code)
	})
}

func TestAgentOperations_agentLogs(t *testing.T) {
	logsOf := func(text string) *claudeClientMock {
		client := listingAgents(claudeAgent())
		client.LogsFunc = func(context.Context, string) (string, error) { return text, nil }
		return client
	}
	numbered := func(n int) string {
		var b strings.Builder
		for i := range n {
			fmt.Fprintf(&b, "line %d\n", i)
		}
		return b.String()
	}
	lineCount := func(t *testing.T, got json.RawMessage) int {
		t.Helper()
		var result envproto.AgentLogsResult
		require.NoError(t, json.Unmarshal(got, &result))
		return len(result.Lines)
	}
	t.Run("tail 0 keeps the default last 200 lines", func(t *testing.T) {
		ops := agentTestOps(agentEntries(claudeSession()), logsOf(numbered(3000)))
		got, err := ops.Run(t.Context(), envproto.OpAgentLogs, &envproto.LogsArgs{Workspace: agentWS, Tail: 0})
		require.NoError(t, err)
		assert.Equal(t, 200, lineCount(t, got))
		assert.Contains(t, string(got), "line 2999")
	})
	t.Run("tail 0 keeps 200 lines and says truncated", func(t *testing.T) {
		ops := agentTestOps(agentEntries(claudeSession()), logsOf(numbered(250)))
		got, err := ops.Run(t.Context(), envproto.OpAgentLogs, &envproto.LogsArgs{Workspace: agentWS, Tail: 0})
		require.NoError(t, err)
		assert.Equal(t, 200, lineCount(t, got))
		var result envproto.AgentLogsResult
		require.NoError(t, json.Unmarshal(got, &result))
		assert.True(t, result.Truncated)
	})
	t.Run("a ws runner returns its transcript events", func(t *testing.T) {
		runnerSession := &lifetime.Session{Kind: lifetime.KindAgent, ID: "rn-1", Runner: lifetime.RunnerWS, State: lifetime.StateStopped}
		ops := agentTestOps(agentEntries(runnerSession), listingAgents())
		ops.app.paths = config.NewPaths(t.TempDir())
		files := runner.FilesFor(ops.app.paths.State, agentWS)
		require.NoError(t, os.MkdirAll(files.Dir, 0o700))
		tr, err := agent.OpenTranscript(files.Transcript(), nil)
		require.NoError(t, err)
		for i := range 2 {
			require.NoError(t, tr.Write(agent.Event{Step: i + 1, Kind: "nudge", Payload: agent.NudgeEvent{Reason: "repeat"}}))
		}
		require.NoError(t, tr.Close())
		got, err := ops.Run(t.Context(), envproto.OpAgentLogs, &envproto.LogsArgs{Workspace: agentWS, Tail: 0})
		require.NoError(t, err)
		var result envproto.AgentLogsResult
		require.NoError(t, json.Unmarshal(got, &result))
		assert.Equal(t, "rn-1", result.Session)
		require.Len(t, result.Lines, 2)
		assert.Contains(t, result.Lines[1], "nudge")
		assert.False(t, result.Truncated)
	})
	t.Run("a ws runner with no transcript yet has no lines and no error", func(t *testing.T) {
		runnerSession := &lifetime.Session{Kind: lifetime.KindAgent, ID: "rn-1", Runner: lifetime.RunnerWS, State: lifetime.StateStopped}
		ops := agentTestOps(agentEntries(runnerSession), listingAgents())
		ops.app.paths = config.NewPaths(t.TempDir())
		got, err := ops.Run(t.Context(), envproto.OpAgentLogs, &envproto.LogsArgs{Workspace: agentWS})
		require.NoError(t, err)
		assert.JSONEq(t, `{"workspace":"fix-login-d8efb24f","session":"rn-1","lines":[],"truncated":false}`, string(got))
	})
	t.Run("a ws runner's tail keeps the last events and says truncated", func(t *testing.T) {
		runnerSession := &lifetime.Session{Kind: lifetime.KindAgent, ID: "rn-1", Runner: lifetime.RunnerWS, State: lifetime.StateStopped}
		ops := agentTestOps(agentEntries(runnerSession), listingAgents())
		ops.app.paths = config.NewPaths(t.TempDir())
		files := runner.FilesFor(ops.app.paths.State, agentWS)
		require.NoError(t, os.MkdirAll(files.Dir, 0o700))
		tr, err := agent.OpenTranscript(files.Transcript(), nil)
		require.NoError(t, err)
		for i := range 250 {
			require.NoError(t, tr.Write(agent.Event{Step: i + 1, Kind: "nudge", Payload: agent.NudgeEvent{Reason: "repeat"}}))
		}
		require.NoError(t, tr.Close())
		got, err := ops.Run(t.Context(), envproto.OpAgentLogs, &envproto.LogsArgs{Workspace: agentWS})
		require.NoError(t, err)
		var result envproto.AgentLogsResult
		require.NoError(t, json.Unmarshal(got, &result))
		assert.Len(t, result.Lines, 200)
		assert.True(t, result.Truncated)
		got, err = ops.Run(t.Context(), envproto.OpAgentLogs, &envproto.LogsArgs{Workspace: agentWS, Tail: 1})
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(got, &result))
		assert.Len(t, result.Lines, 1)
	})
	t.Run("a tail keeps that many lines", func(t *testing.T) {
		ops := agentTestOps(agentEntries(claudeSession()), logsOf(numbered(3000)))
		got, err := ops.Run(t.Context(), envproto.OpAgentLogs, &envproto.LogsArgs{Workspace: agentWS, Tail: 5})
		require.NoError(t, err)
		assert.Equal(t, 5, lineCount(t, got))
	})
	t.Run("a log over MaxLogBytes is cut from the front and marked truncated", func(t *testing.T) {
		long := strings.Repeat("x", 1500)
		text := strings.Repeat(long+"\n", 200)
		ops := agentTestOps(agentEntries(claudeSession()), logsOf(text))
		got, err := ops.Run(t.Context(), envproto.OpAgentLogs, &envproto.LogsArgs{Workspace: agentWS, Tail: 0})
		require.NoError(t, err)
		assert.LessOrEqual(t, len(got), envproto.MaxLogBytes)
		assert.Contains(t, string(got), `"truncated":true`)
	})
	t.Run("CRLF line endings lose their carriage returns", func(t *testing.T) {
		ops := agentTestOps(agentEntries(claudeSession()), logsOf("one\r\ntwo\r\n"))
		got, err := ops.Run(t.Context(), envproto.OpAgentLogs, &envproto.LogsArgs{Workspace: agentWS})
		require.NoError(t, err)
		assert.JSONEq(t, `{"workspace":"fix-login-d8efb24f","session":"ab12cd34","lines":["one","two"],"truncated":false}`, string(got))
	})
	t.Run("an escape-heavy log keeps MaxLogBytes and no line ends in a carriage return", func(t *testing.T) {
		redraw := "\x1b[2K\r\x1b[32m" + strings.Repeat("\x1b[0m\x1b[1m", 300) + "working\r\n"
		ops := agentTestOps(agentEntries(claudeSession()), logsOf(strings.Repeat(redraw, 1000)))
		got, err := ops.Run(t.Context(), envproto.OpAgentLogs, &envproto.LogsArgs{Workspace: agentWS})
		require.NoError(t, err)
		assert.LessOrEqual(t, len(got), envproto.MaxLogBytes)
		assert.Contains(t, string(got), `"truncated":true`)
		var result envproto.AgentLogsResult
		require.NoError(t, json.Unmarshal(got, &result))
		require.NotEmpty(t, result.Lines)
		for _, line := range result.Lines {
			assert.False(t, strings.HasSuffix(line, "\r"), "line %q keeps its carriage return", line)
		}
	})
	t.Run("a short log isn't truncated", func(t *testing.T) {
		ops := agentTestOps(agentEntries(claudeSession()), logsOf("one\ntwo\n"))
		got, err := ops.Run(t.Context(), envproto.OpAgentLogs, &envproto.LogsArgs{Workspace: agentWS})
		require.NoError(t, err)
		assert.JSONEq(t, `{"workspace":"fix-login-d8efb24f","session":"ab12cd34","lines":["one","two"],"truncated":false}`, string(got))
	})
}

func TestAgentOperations_agentSend(t *testing.T) {
	t.Run("the message reaches the session from the agents list", func(t *testing.T) {
		var sent []string
		var sentTo claude.Session
		client := listingAgents(claudeAgent())
		client.SendFunc = func(_ context.Context, s *claude.Session, message string) error {
			sentTo = *s
			sent = append(sent, message)
			return nil
		}
		got, err := sendTestOps(t, agentEntries(claudeSession()), client).Run(t.Context(), envproto.OpAgentSend, &envproto.SendArgs{Workspace: agentWS, Message: "continue"})
		require.NoError(t, err)
		assert.Equal(t, []string{"continue"}, sent)
		assert.Equal(t, "ab12cd34", sentTo.ID)
		assert.JSONEq(t, `{"workspace":"fix-login-d8efb24f","session":"ab12cd34","sent":true}`, string(got))
	})
	t.Run("a message that isn't recorded is claude_failed", func(t *testing.T) {
		client := listingAgents(claudeAgent())
		client.SendFunc = func(context.Context, *claude.Session, string) error {
			return fmt.Errorf("%w: session ab12cd34", claude.ErrNotDelivered)
		}
		_, err := sendTestOps(t, agentEntries(claudeSession()), client).Run(t.Context(), envproto.OpAgentSend, &envproto.SendArgs{Workspace: agentWS, Message: "hi"})
		re, ok := errors.AsType[*envproto.ReplyError](err)
		require.True(t, ok)
		assert.Equal(t, "claude_failed", re.Code)
	})
	t.Run("a session with a dialog is session_dialog_open", func(t *testing.T) {
		client := listingAgents(claudeAgent())
		client.SendFunc = func(context.Context, *claude.Session, string) error {
			return &claude.DialogError{Waiting: "permission prompt"}
		}
		_, err := sendTestOps(t, agentEntries(claudeSession()), client).Run(t.Context(), envproto.OpAgentSend, &envproto.SendArgs{Workspace: agentWS, Message: "hi"})
		re, ok := errors.AsType[*envproto.ReplyError](err)
		require.True(t, ok)
		assert.Equal(t, "session_dialog_open", re.Code)
		assert.Equal(t, "Claude isn't at an empty prompt (permission prompt); nothing was sent. Open the session, or try again", re.Message)
	})
	t.Run("a workspace with no Claude Code agent is never sent to", func(t *testing.T) {
		for _, c := range notAgentCases() {
			t.Run(c.name, func(t *testing.T) {
				client := listingAgents(claudeAgent())
				_, err := sendTestOps(t, agentEntries(c.session), client).Run(t.Context(), envproto.OpAgentSend, &envproto.SendArgs{Workspace: agentWS, Message: "hi"})
				requireNoAgent(t, err)
				assert.Empty(t, client.SendCalls())
			})
		}
	})
	t.Run("a ws runner session is never sent to", func(t *testing.T) {
		runnerSession := &lifetime.Session{Kind: lifetime.KindAgent, ID: "rn-1", Runner: lifetime.RunnerWS}
		client := listingAgents(claudeAgent())
		_, err := sendTestOps(t, agentEntries(runnerSession), client).Run(t.Context(), envproto.OpAgentSend, &envproto.SendArgs{Workspace: agentWS, Message: "hi"})
		requireNoAgent(t, err)
		assert.Empty(t, client.SendCalls())
	})
	t.Run("sends to one session take turns", func(t *testing.T) {
		release := make(chan struct{})
		typed := make(chan string, 2)
		client := listingAgents(claudeAgent())
		client.SendFunc = func(_ context.Context, _ *claude.Session, message string) error {
			typed <- message
			if message == "first" {
				<-release
			}
			return nil
		}
		ops := sendTestOps(t, agentEntries(claudeSession()), client)
		done := make(chan error, 2)
		send := func(message string) {
			_, err := ops.Run(t.Context(), envproto.OpAgentSend, &envproto.SendArgs{Workspace: agentWS, Message: message})
			done <- err
		}
		go send("first")
		require.Equal(t, "first", <-typed)
		go send("second")
		var overlapped bool
		select {
		case <-typed:
			overlapped = true
		case <-time.After(100 * time.Millisecond):
		}
		close(release)
		require.NoError(t, <-done)
		require.NoError(t, <-done)
		assert.False(t, overlapped, "the second message was typed while the first was still being sent")
	})
	t.Run("a send waits while another process types into the session", func(t *testing.T) {
		client := listingAgents(claudeAgent())
		client.SendFunc = func(context.Context, *claude.Session, string) error { return nil }
		ops := sendTestOps(t, agentEntries(claudeSession()), client)
		// ws send and the daemon's notices hold this lock while they type.
		unlock, err := ops.app.lockSend(t.Context(), agentWS)
		require.NoError(t, err)
		ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
		defer cancel()
		_, err = ops.Run(ctx, envproto.OpAgentSend, &envproto.SendArgs{Workspace: agentWS, Message: "hi"})
		require.ErrorIs(t, err, context.DeadlineExceeded)
		assert.Empty(t, client.SendCalls(), "typed while the lock was held")
		unlock()
		_, err = ops.Run(t.Context(), envproto.OpAgentSend, &envproto.SendArgs{Workspace: agentWS, Message: "hi"})
		require.NoError(t, err)
		assert.Len(t, client.SendCalls(), 1)
	})
	t.Run("a claude that isn't installed is claude_missing", func(t *testing.T) {
		client := listingAgents(claudeAgent())
		client.SendFunc = func(context.Context, *claude.Session, string) error { return claude.ErrNotInstalled }
		_, err := sendTestOps(t, agentEntries(claudeSession()), client).Run(t.Context(), envproto.OpAgentSend, &envproto.SendArgs{Workspace: agentWS, Message: "hi"})
		assertReplyCode(t, err, "claude_missing")
	})
	t.Run("a failing claude is claude_failed", func(t *testing.T) {
		client := listingAgents(claudeAgent())
		client.SendFunc = func(context.Context, *claude.Session, string) error {
			return &claude.CommandError{Args: []string{"attach"}, ExitCode: 1}
		}
		_, err := sendTestOps(t, agentEntries(claudeSession()), client).Run(t.Context(), envproto.OpAgentSend, &envproto.SendArgs{Workspace: agentWS, Message: "hi"})
		assertReplyCode(t, err, "claude_failed")
	})
	t.Run("writes the session's trust before typing", func(t *testing.T) {
		var calls []string
		client := listingAgents(claudeAgent())
		client.TrustFunc = func(_ context.Context, dir, _ string, _ func(string, bool) error) error {
			calls = append(calls, "trust "+dir)
			return nil
		}
		client.SendFunc = func(context.Context, *claude.Session, string) error {
			calls = append(calls, "send")
			return nil
		}
		_, err := sendTestOps(t, agentEntries(claudeSession()), client).Run(t.Context(), envproto.OpAgentSend, &envproto.SendArgs{Workspace: agentWS, Message: "hi"})
		require.NoError(t, err)
		ws := listedWorkspace(agentWS)
		assert.Equal(t, []string{"trust " + ws.TrustDir(), "send"}, calls)
	})
	t.Run("a folder Claude Code doesn't trust is claude_untrusted", func(t *testing.T) {
		client := listingAgents(claudeAgent())
		client.SendFunc = func(context.Context, *claude.Session, string) error {
			return fmt.Errorf("%w: /ws/a", claude.ErrUntrusted)
		}
		_, err := sendTestOps(t, agentEntries(claudeSession()), client).Run(t.Context(), envproto.OpAgentSend, &envproto.SendArgs{Workspace: agentWS, Message: "hi"})
		re, ok := errors.AsType[*envproto.ReplyError](err)
		require.True(t, ok, "got %v", err)
		assert.Equal(t, "claude_untrusted", re.Code)
		assert.Contains(t, re.Message, "/ws/a")
	})
	for name, tc := range map[string]struct {
		err  error
		code string
	}{
		"a claude attach that exits is claude_failed": {claude.ErrAttachExited, "claude_failed"},
		"a message with nothing to type is usage":     {claude.ErrBlankMessage, "usage"},
	} {
		t.Run(name, func(t *testing.T) {
			client := listingAgents(claudeAgent())
			client.SendFunc = func(context.Context, *claude.Session, string) error { return tc.err }
			_, err := sendTestOps(t, agentEntries(claudeSession()), client).Run(t.Context(), envproto.OpAgentSend, &envproto.SendArgs{Workspace: agentWS, Message: "hi"})
			assertReplyCode(t, err, tc.code)
		})
	}
	t.Run("a platform without pseudo-terminals is platform_unsupported", func(t *testing.T) {
		client := listingAgents(claudeAgent())
		client.SendFunc = func(context.Context, *claude.Session, string) error {
			return fmt.Errorf("opening a terminal: %w", errors.ErrUnsupported)
		}
		_, err := sendTestOps(t, agentEntries(claudeSession()), client).Run(t.Context(), envproto.OpAgentSend, &envproto.SendArgs{Workspace: agentWS, Message: "hi"})
		assertReplyCode(t, err, "platform_unsupported")
	})
}

// notAgentCases are the sessions a workspace can have that aren't a Claude
// Code agent, and so can't be sent to or stopped.
func notAgentCases() []struct {
	name    string
	session *lifetime.Session
} {
	return []struct {
		name    string
		session *lifetime.Session
	}{
		{name: "no session", session: nil},
		{name: "a shell", session: &lifetime.Session{Kind: lifetime.KindShell}},
	}
}

// requireNoAgent asserts err is usage "<agentWS> has no Claude Code agent".
func requireNoAgent(t *testing.T, err error) {
	t.Helper()
	re, ok := errors.AsType[*envproto.ReplyError](err)
	require.True(t, ok, "got %v", err)
	assert.Equal(t, "usage", re.Code)
	assert.Equal(t, agentWS+" has no Claude Code agent", re.Message)
}

// assertReplyCode asserts err is a ReplyError with code.
func assertReplyCode(t *testing.T, err error, code string) {
	t.Helper()
	re, ok := errors.AsType[*envproto.ReplyError](err)
	require.True(t, ok, "got %v", err)
	assert.Equal(t, code, re.Code)
}

func TestAgentOperations_agentStop(t *testing.T) {
	t.Run("stops the session", func(t *testing.T) {
		var stopped string
		client := listingAgents(claudeAgent())
		client.StopFunc = func(_ context.Context, id string) error {
			stopped = id
			return nil
		}
		got, err := agentTestOps(agentEntries(claudeSession()), client).Run(t.Context(), envproto.OpAgentStop, &envproto.WorkspaceArgs{Workspace: agentWS})
		require.NoError(t, err)
		assert.Equal(t, "ab12cd34", stopped)
		assert.JSONEq(t, `{"workspace":"fix-login-d8efb24f","session":"ab12cd34","stopped":true}`, string(got))
	})
	t.Run("a session that already ended is stopped false", func(t *testing.T) {
		client := listingAgents(claudeAgent())
		client.StopFunc = func(context.Context, string) error { return claude.ErrNoSession }
		got, err := agentTestOps(agentEntries(claudeSession()), client).Run(t.Context(), envproto.OpAgentStop, &envproto.WorkspaceArgs{Workspace: agentWS})
		require.NoError(t, err)
		assert.JSONEq(t, `{"workspace":"fix-login-d8efb24f","session":"ab12cd34","stopped":false}`, string(got))
	})
	t.Run("a ws runner session is never stopped", func(t *testing.T) {
		runnerSession := &lifetime.Session{Kind: lifetime.KindAgent, ID: "rn-1", Runner: lifetime.RunnerWS}
		client := listingAgents(claudeAgent())
		_, err := agentTestOps(agentEntries(runnerSession), client).Run(t.Context(), envproto.OpAgentStop, &envproto.WorkspaceArgs{Workspace: agentWS})
		requireNoAgent(t, err)
		assert.Empty(t, client.StopCalls())
	})
	t.Run("a workspace with no Claude Code agent is never stopped", func(t *testing.T) {
		for _, c := range notAgentCases() {
			t.Run(c.name, func(t *testing.T) {
				client := listingAgents(claudeAgent())
				_, err := agentTestOps(agentEntries(c.session), client).Run(t.Context(), envproto.OpAgentStop, &envproto.WorkspaceArgs{Workspace: agentWS})
				requireNoAgent(t, err)
				assert.Empty(t, client.StopCalls())
			})
		}
	})
	t.Run("a claude that isn't installed is claude_missing", func(t *testing.T) {
		client := listingAgents(claudeAgent())
		client.StopFunc = func(context.Context, string) error { return claude.ErrNotInstalled }
		_, err := agentTestOps(agentEntries(claudeSession()), client).Run(t.Context(), envproto.OpAgentStop, &envproto.WorkspaceArgs{Workspace: agentWS})
		assertReplyCode(t, err, "claude_missing")
	})
	t.Run("a failing claude is claude_failed", func(t *testing.T) {
		client := listingAgents(claudeAgent())
		client.StopFunc = func(context.Context, string) error { return &claude.CommandError{Args: []string{"stop"}, ExitCode: 1} }
		_, err := agentTestOps(agentEntries(claudeSession()), client).Run(t.Context(), envproto.OpAgentStop, &envproto.WorkspaceArgs{Workspace: agentWS})
		assertReplyCode(t, err, "claude_failed")
	})
}

func TestAgentOperations_runAgent(t *testing.T) {
	t.Run("a claude that isn't installed is claude_missing", func(t *testing.T) {
		client := &claudeClientMock{AgentsFunc: func(context.Context, claude.ListOptions) ([]claude.Session, error) {
			return nil, claude.ErrNotInstalled
		}}
		_, err := agentTestOps(agentEntries(claudeSession()), client).Run(t.Context(), envproto.OpAgentStatus, &envproto.WorkspaceArgs{Workspace: agentWS})
		assertReplyCode(t, err, "claude_missing")
	})
	t.Run("a claude too old is claude_failed", func(t *testing.T) {
		client := &claudeClientMock{AgentsFunc: func(context.Context, claude.ListOptions) ([]claude.Session, error) {
			return nil, claude.ErrTooOld
		}}
		_, err := agentTestOps(agentEntries(claudeSession()), client).Run(t.Context(), envproto.OpAgentStatus, &envproto.WorkspaceArgs{Workspace: agentWS})
		assertReplyCode(t, err, "claude_failed")
	})
	t.Run("logs of an unknown session are claude_failed", func(t *testing.T) {
		client := listingAgents(claudeAgent())
		client.LogsFunc = func(context.Context, string) (string, error) { return "", claude.ErrNoSession }
		_, err := agentTestOps(agentEntries(claudeSession()), client).Run(t.Context(), envproto.OpAgentLogs, &envproto.LogsArgs{Workspace: agentWS})
		assertReplyCode(t, err, "claude_failed")
	})
	t.Run("a failing lifetime service is claude_failed", func(t *testing.T) {
		ops := agentTestOpsList(func(context.Context) (lifetime.Listing, error) {
			return lifetime.Listing{}, lifetime.ErrServiceFailed
		}, listingAgents(claudeAgent()))
		_, err := ops.Run(t.Context(), envproto.OpAgentStatus, &envproto.WorkspaceArgs{Workspace: agentWS})
		assertReplyCode(t, err, "claude_failed")
	})
	t.Run("an unknown agent op is usage, not a status", func(t *testing.T) {
		client := listingAgents(claudeAgent())
		_, err := agentTestOps(agentEntries(claudeSession()), client).Run(t.Context(), "agent.bogus", &envproto.WorkspaceArgs{Workspace: agentWS})
		assertReplyCode(t, err, "usage")
		assert.Empty(t, client.AgentsCalls())
	})
}

func TestAgentSnapshots_Agents(t *testing.T) {
	t.Run("maps each Claude Code session", func(t *testing.T) {
		second := claudeAgent()
		second.ID = "ef56ab78"
		second.PID = 0
		second.StartedAt = time.Time{}
		second.Status = ""
		app := newMockedApp().app
		app.claude = listingAgents(claudeAgent(), second)
		agents, err := agentSnapshots{app: app}.Agents(t.Context())
		require.NoError(t, err)
		require.Len(t, agents, 2)
		assert.Equal(t, "ab12cd34", agents[0].ID)
		require.NotNil(t, agents[0].PID)
		assert.Equal(t, 4321, *agents[0].PID)
		assert.Equal(t, "ef56ab78", agents[1].ID)
		assert.Nil(t, agents[1].PID, "a session without a process has a null pid")
		assert.Nil(t, agents[1].StartedAt, "a zero start time is null")
	})
	t.Run("newest started first, a session with no start time last, at most MaxSnapshotAgents", func(t *testing.T) {
		base := time.Date(2026, 11, 22, 9, 0, 0, 0, time.UTC)
		sessions := []claude.Session{{ID: "nostart0"}}
		for i := range envproto.MaxSnapshotAgents + 50 {
			sessions = append(sessions, claude.Session{ID: fmt.Sprintf("s%07d", i), StartedAt: base.Add(time.Duration(i) * time.Minute)})
		}
		app := newMockedApp().app
		app.claude = listingAgents(sessions...)
		agents, err := agentSnapshots{app: app}.Agents(t.Context())
		require.NoError(t, err)
		require.Len(t, agents, envproto.MaxSnapshotAgents)
		assert.Equal(t, fmt.Sprintf("s%07d", envproto.MaxSnapshotAgents+49), agents[0].ID)
		assert.Equal(t, fmt.Sprintf("s%07d", 50), agents[len(agents)-1].ID)
	})
	t.Run("no sessions is an empty list", func(t *testing.T) {
		app := newMockedApp().app
		app.claude = listingAgents()
		agents, err := agentSnapshots{app: app}.Agents(t.Context())
		require.NoError(t, err)
		assert.NotNil(t, agents)
		assert.Empty(t, agents)
	})
	t.Run("a claude failure is an error", func(t *testing.T) {
		app := newMockedApp().app
		app.claude = &claudeClientMock{AgentsFunc: func(context.Context, claude.ListOptions) ([]claude.Session, error) {
			return nil, errors.New("claude is gone")
		}}
		_, err := agentSnapshots{app: app}.Agents(t.Context())
		assert.Error(t, err)
	})
}

func TestFitLogs(t *testing.T) {
	t.Run("a single line over MaxLogBytes keeps its end, at a rune boundary", func(t *testing.T) {
		result := envproto.AgentLogsResult{Workspace: agentWS, Session: "ab12cd34", Lines: []string{strings.Repeat("é", envproto.MaxLogBytes) + "end"}}
		fitLogs(&result)
		require.Len(t, result.Lines, 1)
		assert.True(t, result.Truncated)
		assert.LessOrEqual(t, encodedLen(result), envproto.MaxLogBytes)
		assert.True(t, strings.HasSuffix(result.Lines[0], "end"))
		assert.True(t, utf8.ValidString(result.Lines[0]))
	})
	t.Run("earlier lines are dropped before the last line is cut", func(t *testing.T) {
		result := envproto.AgentLogsResult{Workspace: agentWS, Session: "ab12cd34", Lines: []string{"first", "second"}}
		fitLogs(&result)
		assert.Equal(t, []string{"first", "second"}, result.Lines)
		assert.False(t, result.Truncated)
	})
	t.Run("no lines stay no lines", func(t *testing.T) {
		result := envproto.AgentLogsResult{Workspace: agentWS, Session: "ab12cd34", Lines: []string{}}
		fitLogs(&result)
		assert.Empty(t, result.Lines)
		assert.False(t, result.Truncated)
	})
}
