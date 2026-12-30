package cli

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/agent"
	"github.com/bobcob7/workspaces/internal/daemon"
	"github.com/bobcob7/workspaces/internal/lifetime"
	"github.com/bobcob7/workspaces/internal/machine"
	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
	"github.com/bobcob7/workspaces/internal/runner"
)

// logsApp is a machine test App whose listed workspaces carry the sessions
// in sessions, and whose Claude client is claude.
func logsApp(t *testing.T, sessions map[string]*lifetime.Session, claude *claudeClientMock) *mockedApp {
	t.Helper()
	e := newMachineApp(t)
	e.app.global.json = true
	e.app.claude = claude
	e.app.dialMail = quietMail()
	tree := machineTree()
	e.lifetime.ListFunc = func(context.Context) (lifetime.Listing, error) {
		entries := make([]lifetime.Entry, 0, len(tree))
		for i := range tree {
			entries = append(entries, lifetime.Entry{Workspace: tree[i], Session: sessions[tree[i].ID]})
		}
		return lifetime.Listing{Workspaces: entries}, nil
	}
	return e
}

// writeTranscript writes n nudge events to child's runner transcript.
func writeTranscript(t *testing.T, e *mockedApp, child string, n int) {
	t.Helper()
	files := runner.FilesFor(e.app.paths.State, child)
	require.NoError(t, os.MkdirAll(files.Dir, 0o700))
	tr, err := agent.OpenTranscript(files.Transcript(), nil)
	require.NoError(t, err)
	for i := range n {
		require.NoError(t, tr.Write(agent.Event{Step: i + 1, Kind: "nudge", Payload: agent.NudgeEvent{Reason: "repeat"}}))
	}
	require.NoError(t, tr.Close())
}

// logsOutput is ws machine logs' output, as the tests read it.
type logsOutput struct {
	ID        string           `json:"id"`
	Session   *string          `json:"session"`
	Runner    *string          `json:"runner"`
	Model     *string          `json:"model"`
	Events    []map[string]any `json:"events"`
	Text      *string          `json:"text"`
	Truncated bool             `json:"truncated"`
	Blocked   *listBlockedJSON `json:"blocked"`
	Warnings  []string         `json:"warnings"`
}

func parseLogs(t *testing.T, out string) logsOutput {
	t.Helper()
	var got logsOutput
	require.NoError(t, json.Unmarshal([]byte(out), &got))
	return got
}

func runnerSession() *lifetime.Session {
	return &lifetime.Session{Kind: lifetime.KindAgent, ID: "rn-3f2a9c1e", State: lifetime.StateIdle, Runner: lifetime.RunnerWS, Model: "qwen/qwen3.5-9b"}
}

func TestApp_runMachineLogs(t *testing.T) {
	t.Run("a ws child prints the last events of its transcript", func(t *testing.T) {
		e := logsApp(t, map[string]*lifetime.Session{"a": runnerSession()}, &claudeClientMock{})
		writeTranscript(t, e, "a", 3)
		require.NoError(t, e.app.runMachineLogs(t.Context(), "a", &machineLogsOptions{tail: 2}))
		got := parseLogs(t, e.stdout.String())
		assert.Equal(t, "a", got.ID)
		assert.Equal(t, "rn-3f2a9c1e", *got.Session)
		assert.Equal(t, "ws", *got.Runner)
		assert.Equal(t, "qwen/qwen3.5-9b", *got.Model)
		require.Len(t, got.Events, 2)
		assert.Equal(t, "nudge", got.Events[0]["kind"])
		assert.InDelta(t, 2, got.Events[0]["step"], 0)
		assert.Equal(t, "repeat", got.Events[1]["reason"])
		assert.True(t, got.Truncated)
		assert.Nil(t, got.Text)
	})
	t.Run("a blocked child's log says why", func(t *testing.T) {
		s := runnerSession()
		s.Blocked = &lifetime.Blocked{Reason: lifetime.BlockedInput, Detail: "input needed"}
		e := logsApp(t, map[string]*lifetime.Session{"a": s}, &claudeClientMock{})
		require.NoError(t, e.app.runMachineLogs(t.Context(), "a", &machineLogsOptions{tail: 200}))
		got := parseLogs(t, e.stdout.String())
		assert.Equal(t, &listBlockedJSON{Reason: "input", Detail: "input needed"}, got.Blocked)
	})
	t.Run("a Claude child not listed by Claude Code warns instead of failing", func(t *testing.T) {
		s := &lifetime.Session{Kind: lifetime.KindAgent, ID: "e8cdf5d8", State: lifetime.StateUnknown, Runner: lifetime.RunnerClaude}
		client := &claudeClientMock{LogsFunc: func(context.Context, string) (string, error) { return "", errors.New("no such session") }}
		e := logsApp(t, map[string]*lifetime.Session{"a": s}, client)
		require.NoError(t, e.app.runMachineLogs(t.Context(), "a", &machineLogsOptions{tail: 200}))
		got := parseLogs(t, e.stdout.String())
		assert.Nil(t, got.Text)
		assert.Equal(t, []string{"session not listed by Claude Code"}, got.Warnings)
	})
	t.Run("a Claude log error for a listed session is an error", func(t *testing.T) {
		for _, state := range []lifetime.State{lifetime.StateIdle, lifetime.StateWorking, lifetime.StateStopped} {
			s := &lifetime.Session{Kind: lifetime.KindAgent, ID: "e8cdf5d8", State: state, Runner: lifetime.RunnerClaude}
			client := &claudeClientMock{LogsFunc: func(context.Context, string) (string, error) { return "", errors.New("no such session") }}
			e := logsApp(t, map[string]*lifetime.Session{"a": s}, client)
			err := e.app.runMachineLogs(t.Context(), "a", &machineLogsOptions{tail: 200})
			require.ErrorContains(t, err, "no such session", string(state))
			assert.Empty(t, e.stdout.String(), string(state))
		}
	})
	t.Run("a context cancelled while reading a Claude log is an error, even for an unlisted session", func(t *testing.T) {
		s := &lifetime.Session{Kind: lifetime.KindAgent, ID: "e8cdf5d8", State: lifetime.StateUnknown, Runner: lifetime.RunnerClaude}
		client := &claudeClientMock{LogsFunc: func(context.Context, string) (string, error) { return "", context.Canceled }}
		e := logsApp(t, map[string]*lifetime.Session{"a": s}, client)
		err := e.app.runMachineLogs(t.Context(), "a", &machineLogsOptions{tail: 200})
		require.ErrorIs(t, err, context.Canceled)
	})
	t.Run("a failed Claude log with a cancelled context is an error, even for an unlisted session", func(t *testing.T) {
		s := &lifetime.Session{Kind: lifetime.KindAgent, ID: "e8cdf5d8", State: lifetime.StateUnknown, Runner: lifetime.RunnerClaude}
		client := &claudeClientMock{LogsFunc: func(context.Context, string) (string, error) { return "", errors.New("no such session") }}
		e := logsApp(t, map[string]*lifetime.Session{"a": s}, client)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		require.Error(t, e.app.runMachineLogs(ctx, "a", &machineLogsOptions{tail: 200}))
	})
	t.Run("a tail of 0 is every event", func(t *testing.T) {
		e := logsApp(t, map[string]*lifetime.Session{"a": runnerSession()}, &claudeClientMock{})
		writeTranscript(t, e, "a", 3)
		require.NoError(t, e.app.runMachineLogs(t.Context(), "a", &machineLogsOptions{tail: 0}))
		got := parseLogs(t, e.stdout.String())
		assert.Len(t, got.Events, 3)
		assert.False(t, got.Truncated)
	})
	t.Run("a ws child without a transcript has no events", func(t *testing.T) {
		e := logsApp(t, map[string]*lifetime.Session{"a": runnerSession()}, &claudeClientMock{})
		require.NoError(t, e.app.runMachineLogs(t.Context(), "a", &machineLogsOptions{tail: 200}))
		assert.Contains(t, e.stdout.String(), `"events":[]`)
	})
	t.Run("a session id finds the same child", func(t *testing.T) {
		e := logsApp(t, map[string]*lifetime.Session{"a": runnerSession()}, &claudeClientMock{})
		writeTranscript(t, e, "a", 1)
		require.NoError(t, e.app.runMachineLogs(t.Context(), "rn-3f2a9c1e", &machineLogsOptions{tail: 200}))
		assert.Equal(t, "a", parseLogs(t, e.stdout.String()).ID)
	})
	t.Run("a Claude child prints claude logs", func(t *testing.T) {
		claude := &claudeClientMock{LogsFunc: func(_ context.Context, id string) (string, error) {
			assert.Equal(t, "e8cdf5d8", id)
			return "the log\n", nil
		}}
		sess := &lifetime.Session{Kind: lifetime.KindAgent, ID: "e8cdf5d8", State: lifetime.StateIdle, Runner: lifetime.RunnerClaude}
		e := logsApp(t, map[string]*lifetime.Session{"a": sess}, claude)
		require.NoError(t, e.app.runMachineLogs(t.Context(), "a", &machineLogsOptions{tail: 200}))
		got := parseLogs(t, e.stdout.String())
		require.NotNil(t, got.Text)
		assert.Equal(t, "the log\n", *got.Text)
		assert.Equal(t, "claude", *got.Runner)
		assert.Empty(t, got.Events)
	})
	t.Run("a Claude failure is claude_failed", func(t *testing.T) {
		claude := &claudeClientMock{LogsFunc: func(context.Context, string) (string, error) { return "", errTest }}
		sess := &lifetime.Session{Kind: lifetime.KindAgent, ID: "e8cdf5d8", State: lifetime.StateIdle, Runner: lifetime.RunnerClaude}
		e := logsApp(t, map[string]*lifetime.Session{"a": sess}, claude)
		err := e.app.runMachineLogs(t.Context(), "a", &machineLogsOptions{tail: 200})
		assertCliCode(t, err, codeClaudeFailed)
	})
	t.Run("a sibling is not_descendant", func(t *testing.T) {
		e := logsApp(t, nil, &claudeClientMock{})
		err := e.app.runMachineLogs(t.Context(), "other", &machineLogsOptions{tail: 200})
		assertCliCode(t, err, codeNotDescendant)
	})
	t.Run("an unknown id is workspace_not_found", func(t *testing.T) {
		e := logsApp(t, nil, &claudeClientMock{})
		err := e.app.runMachineLogs(t.Context(), "nope", &machineLogsOptions{tail: 200})
		assertCliCode(t, err, codeWorkspaceNotFound)
	})
	t.Run("a removed ws child is read from its runner state", func(t *testing.T) {
		e := logsApp(t, nil, &claudeClientMock{})
		files := runner.FilesFor(e.app.paths.State, "gone1")
		require.NoError(t, os.MkdirAll(files.Dir, 0o700))
		require.NoError(t, files.WriteRun(&runner.Run{Session: "rn-3f2a9c1e", Model: "qwen/qwen3.5-9b", Endpoint: "fake"}))
		writeTranscript(t, e, "gone1", 2)
		require.NoError(t, machine.NewStore(e.app.paths.State).WriteResult("boss", "gone1", &machine.Result{
			Verdict:    "FAIL",
			Ancestors:  []string{"plan", "boss"},
			RecordedAt: testNow(),
		}, nil))
		require.NoError(t, e.app.runMachineLogs(t.Context(), "gone1", &machineLogsOptions{tail: 200}))
		got := parseLogs(t, e.stdout.String())
		assert.Equal(t, "gone1", got.ID)
		assert.Equal(t, "rn-3f2a9c1e", *got.Session)
		assert.Equal(t, "qwen/qwen3.5-9b", *got.Model)
		assert.Len(t, got.Events, 2)
	})
	t.Run("a removed child whose state is gone is workspace_not_found", func(t *testing.T) {
		e := logsApp(t, nil, &claudeClientMock{})
		require.NoError(t, machine.NewStore(e.app.paths.State).WriteResult("boss", "gone2", &machine.Result{
			Verdict:    "FAIL",
			Ancestors:  []string{"plan", "boss"},
			RecordedAt: testNow(),
		}, nil))
		err := e.app.runMachineLogs(t.Context(), "gone2", &machineLogsOptions{tail: 200})
		assertCliCode(t, err, codeWorkspaceNotFound)
	})
	t.Run("a negative tail is a usage error", func(t *testing.T) {
		e := logsApp(t, nil, &claudeClientMock{})
		err := e.app.runMachineLogs(t.Context(), "a", &machineLogsOptions{tail: -1})
		assertCliCode(t, err, codeUsage)
	})
}

// assertCliCode asserts err is a cliError with code.
func assertCliCode(t *testing.T, err error, code errorCode) {
	t.Helper()
	var ce *cliError
	require.ErrorAs(t, err, &ce)
	assert.Equal(t, code, ce.code)
}

// appendEvents appends events to child's runner transcript.
func appendEvents(t *testing.T, e *mockedApp, events ...agent.Event) {
	t.Helper()
	const child = "a"
	files := runner.FilesFor(e.app.paths.State, child)
	require.NoError(t, os.MkdirAll(files.Dir, 0o700))
	tr, err := agent.OpenTranscript(files.Transcript(), nil)
	require.NoError(t, err)
	for _, ev := range events {
		require.NoError(t, tr.Write(ev))
	}
	require.NoError(t, tr.Close())
}

// mixedEvents is a nudge, a truncated, a nudge and an exit event, seq 1 to 4.
func mixedEvents() []agent.Event {
	return []agent.Event{
		{Step: 1, Kind: agent.KindNudge, Payload: agent.NudgeEvent{Reason: "first"}},
		{Step: 1, Kind: agent.KindTruncated, Payload: agent.TruncatedEvent{EstimatedTokens: 5, PromptTokens: 1}},
		{Step: 2, Kind: agent.KindNudge, Payload: agent.NudgeEvent{Reason: "second"}},
		{Step: 2, Kind: agent.KindExit, Payload: agent.ExitEvent{Reason: "done"}},
	}
}

// followSessions is an idle ws child a, whose own child a1 is idle too, so
// a is not waiting on a busy descendant.
func followSessions() map[string]*lifetime.Session {
	return map[string]*lifetime.Session{"a": runnerSession(), "a1": runnerSession()}
}

func recordResult(t *testing.T, e *mockedApp) {
	t.Helper()
	const child = "a"
	require.NoError(t, machine.NewStore(e.app.paths.State).WriteResult("boss", child, &machine.Result{
		Verdict:    "PASS",
		Ancestors:  []string{"plan", "boss"},
		RecordedAt: testNow(),
	}, nil))
}

// followLines splits follow output into its JSON objects.
func followLines(t *testing.T, out string) []map[string]any {
	t.Helper()
	var lines []map[string]any
	for l := range strings.SplitSeq(strings.TrimSpace(out), "\n") {
		var m map[string]any
		require.NoError(t, json.Unmarshal([]byte(l), &m), l)
		lines = append(lines, m)
	}
	return lines
}

func TestApp_runMachineLogs_flags(t *testing.T) {
	t.Run("the default output carries v and seq on each event", func(t *testing.T) {
		e := logsApp(t, followSessions(), &claudeClientMock{})
		appendEvents(t, e, mixedEvents()...)
		require.NoError(t, e.app.runMachineLogs(t.Context(), "a", &machineLogsOptions{tail: 200}))
		got := parseLogs(t, e.stdout.String())
		require.Len(t, got.Events, 4)
		assert.InDelta(t, 1, got.Events[0]["v"], 0)
		assert.InDelta(t, 3, got.Events[2]["seq"], 0)
	})
	t.Run("a headless child prints its transcript", func(t *testing.T) {
		sess := &lifetime.Session{Kind: lifetime.KindAgent, ID: "h1", State: lifetime.StateIdle, Runner: lifetime.RunnerClaudeHeadless}
		e := logsApp(t, map[string]*lifetime.Session{"a": sess}, &claudeClientMock{})
		appendEvents(t, e, mixedEvents()...)
		require.NoError(t, e.app.runMachineLogs(t.Context(), "a", &machineLogsOptions{tail: 200}))
		assert.Len(t, parseLogs(t, e.stdout.String()).Events, 4)
	})
	t.Run("kinds keeps only the named kinds", func(t *testing.T) {
		e := logsApp(t, followSessions(), &claudeClientMock{})
		appendEvents(t, e, mixedEvents()...)
		require.NoError(t, e.app.runMachineLogs(t.Context(), "a", &machineLogsOptions{tail: 200, kinds: "nudge,exit"}))
		got := parseLogs(t, e.stdout.String())
		require.Len(t, got.Events, 3)
		for _, ev := range got.Events {
			assert.NotEqual(t, "truncated", ev["kind"])
		}
	})
	t.Run("since skips the events up to that seq", func(t *testing.T) {
		e := logsApp(t, followSessions(), &claudeClientMock{})
		appendEvents(t, e, mixedEvents()...)
		require.NoError(t, e.app.runMachineLogs(t.Context(), "a", &machineLogsOptions{tail: 200, since: 2}))
		got := parseLogs(t, e.stdout.String())
		require.Len(t, got.Events, 2)
		assert.InDelta(t, 3, got.Events[0]["seq"], 0)
	})
	t.Run("tail applies after the filters", func(t *testing.T) {
		e := logsApp(t, followSessions(), &claudeClientMock{})
		appendEvents(t, e, mixedEvents()...)
		require.NoError(t, e.app.runMachineLogs(t.Context(), "a", &machineLogsOptions{tail: 1, kinds: "nudge"}))
		got := parseLogs(t, e.stdout.String())
		require.Len(t, got.Events, 1)
		assert.Equal(t, "second", got.Events[0]["reason"])
		assert.True(t, got.Truncated)
	})
	t.Run("text puts the rendering in text and leaves events empty", func(t *testing.T) {
		e := logsApp(t, followSessions(), &claudeClientMock{})
		appendEvents(t, e, mixedEvents()...)
		require.NoError(t, e.app.runMachineLogs(t.Context(), "a", &machineLogsOptions{tail: 200, format: "text"}))
		var raw map[string]any
		require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &raw))
		assert.Equal(t, "text", raw["format"])
		assert.Empty(t, raw["events"])
		var want strings.Builder
		require.NoError(t, agent.Render(&want, mustTail(t, e, "a"), agent.FormatText))
		assert.Equal(t, want.String(), raw["text"])
		assert.Contains(t, raw["text"], "nudge")
	})
	t.Run("markdown puts the markdown rendering in text", func(t *testing.T) {
		e := logsApp(t, followSessions(), &claudeClientMock{})
		appendEvents(t, e, mixedEvents()...)
		require.NoError(t, e.app.runMachineLogs(t.Context(), "a", &machineLogsOptions{tail: 200, format: "markdown"}))
		var raw map[string]any
		require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &raw))
		assert.Equal(t, "markdown", raw["format"])
		var want strings.Builder
		require.NoError(t, agent.Render(&want, mustTail(t, e, "a"), agent.FormatMarkdown))
		assert.Equal(t, want.String(), raw["text"])
	})
	t.Run("an unknown format, a negative since and an empty kind are usage errors", func(t *testing.T) {
		for _, opts := range []*machineLogsOptions{
			{tail: 200, format: "yaml"},
			{tail: 200, since: -1},
			{tail: 200, kinds: "nudge,"},
		} {
			e := logsApp(t, followSessions(), &claudeClientMock{})
			assertCliCode(t, e.app.runMachineLogs(t.Context(), "a", opts), codeUsage)
		}
	})
	t.Run("follow-timeout outside 0..60m is a usage error", func(t *testing.T) {
		for _, d := range []time.Duration{0, -time.Second, 61 * time.Minute} {
			e := logsApp(t, followSessions(), &claudeClientMock{})
			err := e.app.runMachineLogs(t.Context(), "a", &machineLogsOptions{tail: 200, follow: true, followTimeout: d})
			assertCliCode(t, err, codeUsage)
		}
	})
	t.Run("follow on a Claude --bg child is a usage error", func(t *testing.T) {
		sess := &lifetime.Session{Kind: lifetime.KindAgent, ID: "e8cdf5d8", State: lifetime.StateIdle, Runner: lifetime.RunnerClaude}
		e := logsApp(t, map[string]*lifetime.Session{"a": sess}, &claudeClientMock{})
		err := e.app.runMachineLogs(t.Context(), "a", &machineLogsOptions{tail: 200, follow: true, followTimeout: time.Minute})
		assertCliCode(t, err, codeUsage)
		assert.Empty(t, e.stdout.String())
	})
}

// eventOf is the event object of a follow line.
func eventOf(t *testing.T, line map[string]any) map[string]any {
	t.Helper()
	ev, ok := line["event"].(map[string]any)
	require.True(t, ok, "%v", line)
	return ev
}

func mustTail(t *testing.T, e *mockedApp, child string) []agent.Event {
	t.Helper()
	events, _, err := agent.Tail(runner.FilesFor(e.app.paths.State, child).Transcript(), 1000)
	require.NoError(t, err)
	return events
}

func TestApp_runMachineLogs_follow(t *testing.T) {
	t.Run("it prints the events, then ends finished when the child records a result", func(t *testing.T) {
		e := logsApp(t, followSessions(), &claudeClientMock{})
		e.app.machinePoll, e.app.followPoll = time.Millisecond, time.Millisecond
		appendEvents(t, e, mixedEvents()...)
		recordResult(t, e)
		require.NoError(t, e.app.runMachineLogs(t.Context(), "a", &machineLogsOptions{tail: 200, follow: true, followTimeout: time.Minute}))
		lines := followLines(t, e.stdout.String())
		require.Len(t, lines, 5)
		for _, l := range lines[:4] {
			ev, ok := l["event"].(map[string]any)
			require.True(t, ok)
			assert.NotEmpty(t, ev["kind"])
		}
		assert.Equal(t, map[string]any{"end": "finished"}, lines[4])
	})
	t.Run("it ends timeout when nothing finishes it", func(t *testing.T) {
		e := logsApp(t, followSessions(), &claudeClientMock{})
		e.app.machinePoll, e.app.followPoll = time.Millisecond, time.Millisecond
		appendEvents(t, e, mixedEvents()[:1]...)
		require.NoError(t, e.app.runMachineLogs(t.Context(), "a", &machineLogsOptions{tail: 200, follow: true, followTimeout: 50 * time.Millisecond}))
		lines := followLines(t, e.stdout.String())
		require.Len(t, lines, 2)
		assert.Equal(t, map[string]any{"end": "timeout"}, lines[1])
	})
	t.Run("events appended while it follows are printed once each", func(t *testing.T) {
		e := logsApp(t, followSessions(), &claudeClientMock{})
		e.app.machinePoll, e.app.followPoll = time.Millisecond, time.Millisecond
		appendEvents(t, e, mixedEvents()[:1]...)
		done := make(chan error, 1)
		go func() {
			done <- e.app.runMachineLogs(t.Context(), "a", &machineLogsOptions{tail: 200, follow: true, followTimeout: 30 * time.Second})
		}()
		time.Sleep(30 * time.Millisecond)
		appendEvents(t, e, mixedEvents()[2:]...)
		time.Sleep(30 * time.Millisecond)
		recordResult(t, e)
		require.NoError(t, <-done)
		lines := followLines(t, e.stdout.String())
		require.Len(t, lines, 4)
		var seqs []float64
		for _, l := range lines[:3] {
			seqs = append(seqs, eventOf(t, l)["seq"].(float64)) //nolint:errcheck // a JSON number
		}
		assert.Equal(t, []float64{1, 2, 3}, seqs)
		assert.Equal(t, map[string]any{"end": "finished"}, lines[3])
	})
	t.Run("since and kinds apply to what it prints", func(t *testing.T) {
		e := logsApp(t, followSessions(), &claudeClientMock{})
		e.app.machinePoll, e.app.followPoll = time.Millisecond, time.Millisecond
		appendEvents(t, e, mixedEvents()...)
		recordResult(t, e)
		require.NoError(t, e.app.runMachineLogs(t.Context(), "a", &machineLogsOptions{tail: 200, since: 1, kinds: "nudge", follow: true, followTimeout: time.Minute}))
		lines := followLines(t, e.stdout.String())
		require.Len(t, lines, 2)
		assert.InDelta(t, 3, eventOf(t, lines[0])["seq"], 0)
	})
	t.Run("tail limits the events it starts with", func(t *testing.T) {
		e := logsApp(t, followSessions(), &claudeClientMock{})
		e.app.machinePoll, e.app.followPoll = time.Millisecond, time.Millisecond
		appendEvents(t, e, mixedEvents()...)
		recordResult(t, e)
		require.NoError(t, e.app.runMachineLogs(t.Context(), "a", &machineLogsOptions{tail: 2, follow: true, followTimeout: time.Minute}))
		lines := followLines(t, e.stdout.String())
		require.Len(t, lines, 3)
		assert.InDelta(t, 3, eventOf(t, lines[0])["seq"], 0)
	})
	t.Run("text format prints text objects", func(t *testing.T) {
		e := logsApp(t, followSessions(), &claudeClientMock{})
		e.app.machinePoll, e.app.followPoll = time.Millisecond, time.Millisecond
		appendEvents(t, e, mixedEvents()...)
		recordResult(t, e)
		require.NoError(t, e.app.runMachineLogs(t.Context(), "a", &machineLogsOptions{tail: 200, format: "text", follow: true, followTimeout: time.Minute}))
		lines := followLines(t, e.stdout.String())
		require.Len(t, lines, 2)
		assert.Contains(t, lines[0]["text"], "nudge")
		assert.NotContains(t, lines[0], "event")
		assert.Equal(t, map[string]any{"end": "finished"}, lines[1])
	})
	t.Run("a cancelled context stops it with an error", func(t *testing.T) {
		e := logsApp(t, followSessions(), &claudeClientMock{})
		e.app.machinePoll, e.app.followPoll = time.Millisecond, time.Millisecond
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		err := e.app.runMachineLogs(ctx, "a", &machineLogsOptions{tail: 200, follow: true, followTimeout: time.Minute})
		require.ErrorIs(t, err, context.Canceled)
	})
	t.Run("a transcript that keeps failing to read is an error", func(t *testing.T) {
		e := logsApp(t, followSessions(), &claudeClientMock{})
		e.app.machinePoll, e.app.followPoll = time.Millisecond, time.Millisecond
		require.NoError(t, os.MkdirAll(runner.FilesFor(e.app.paths.State, "a").Transcript(), 0o750))
		err := e.app.runMachineLogs(t.Context(), "a", &machineLogsOptions{tail: 200, follow: true, followTimeout: time.Minute})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "transcript")
	})
}

func TestFollower_step_readFailures(t *testing.T) {
	newFollower := func(t *testing.T) (*follower, string) {
		t.Helper()
		e := logsApp(t, followSessions(), &claudeClientMock{})
		files := runner.FilesFor(e.app.paths.State, "a")
		return &follower{app: e.app, files: files, filter: &logFilter{format: agent.FormatJSON}}, files.Transcript()
	}
	t.Run("it errors on the failure that reaches the limit", func(t *testing.T) {
		fl, path := newFollower(t)
		require.NoError(t, os.MkdirAll(path, 0o750))
		for range maxFollowReadFailures - 1 {
			require.NoError(t, fl.step())
		}
		require.Error(t, fl.step())
	})
	t.Run("a good read resets the count", func(t *testing.T) {
		fl, path := newFollower(t)
		require.NoError(t, os.MkdirAll(path, 0o750))
		for range maxFollowReadFailures - 1 {
			require.NoError(t, fl.step())
		}
		require.NoError(t, os.Remove(path))
		require.NoError(t, fl.step())
		assert.Zero(t, fl.failures)
		require.NoError(t, os.MkdirAll(path, 0o750))
		for range maxFollowReadFailures - 1 {
			require.NoError(t, fl.step())
		}
	})
}

// quietMail is a daemon client with no mail: Mail.Watch never has a message,
// and no message is waiting for the mail hint.
func quietMail() func(context.Context, bool) (mailClient, error) {
	return func(context.Context, bool) (mailClient, error) {
		return &mailClientMock{
			MailWatchFunc: func(context.Context, mailapi.WatchRequest) (mailapi.Watched, error) {
				return mailapi.Watched{}, nil
			},
			MailCountFunc: func(context.Context, mailapi.InboxRequest) (mailapi.Counts, error) {
				return mailapi.Counts{}, nil
			},
		}, nil
	}
}

// watchedMail is a daemon client whose every Mail.Watch lists msgs, as a
// daemon does for a message it lists again.
func watchedMail(t *testing.T, msgs ...mailapi.Entry) func(context.Context, bool) (mailClient, error) {
	t.Helper()
	return func(context.Context, bool) (mailClient, error) {
		return &mailClientMock{MailWatchFunc: func(_ context.Context, r mailapi.WatchRequest) (mailapi.Watched, error) {
			assert.Equal(t, "a", r.Workspace)
			assert.Zero(t, r.WaitMS, "--follow polls; it never blocks in the daemon")
			return mailapi.Watched{Messages: msgs, NextSeq: 1}, nil
		}}, nil
	}
}

// mailEntry is a message to child a from the person, in state.
func mailEntry(id string, state mail.State) mailapi.Entry {
	return mailapi.Entry{
		ID: id, Seq: 1, Kind: mail.KindInstruction, State: state,
		From: mailapi.Party{Kind: string(mail.PartyPerson)},
		To:   mailapi.Party{Kind: string(mail.PartyAgent), Workspace: "a"},
	}
}

// deliveredEvent is the message_in event the runner writes when it takes mail
// message id.
func deliveredEvent(id string) agent.Event {
	return agent.Event{Step: 2, Kind: agent.KindMessageIn, Payload: &map[string]any{"id": id, "msg_kind": "instruction", "body": "do it"}}
}

// mailLines are the {"mail": …} lines of a follow's output.
func mailLines(lines []map[string]any) []map[string]any {
	var out []map[string]any
	for _, l := range lines {
		if _, ok := l["mail"]; ok {
			out = append(out, l)
		}
	}
	return out
}

func TestApp_runMachineLogs_followMail(t *testing.T) {
	t.Run("a queued message is a mail line before its event exists, and is not printed again once the event does", func(t *testing.T) {
		e := logsApp(t, followSessions(), &claudeClientMock{})
		e.app.machinePoll, e.app.followPoll = time.Millisecond, time.Millisecond
		calls := 0
		e.app.dialMail = func(context.Context, bool) (mailClient, error) {
			return &mailClientMock{MailWatchFunc: func(_ context.Context, r mailapi.WatchRequest) (mailapi.Watched, error) {
				calls++
				switch {
				case calls == 2:
					appendEvents(t, e, deliveredEvent("m1"))
				case calls >= 6:
					recordResult(t, e)
				}
				assert.Equal(t, "a", r.Workspace)
				// The daemon lists m1 again, as if its state had moved on: the follower must not print it twice.
				return mailapi.Watched{Messages: []mailapi.Entry{mailEntry("m1", mail.StateQueued)}, NextSeq: 1}, nil
			}}, nil
		}
		require.NoError(t, e.app.runMachineLogs(t.Context(), "a", &machineLogsOptions{tail: 200, follow: true, followTimeout: 10 * time.Second}))
		lines := followLines(t, e.stdout.String())
		require.Len(t, lines, 3, e.stdout.String())
		mails := mailLines(lines)
		require.Len(t, mails, 1)
		assert.Equal(t, map[string]any{
			"id": "m1", "kind": "instruction", "state": "queued",
			"from": map[string]any{"kind": "person", "workspace": "", "environment": ""},
			"to":   map[string]any{"kind": "agent", "workspace": "a", "environment": ""},
		}, mails[0]["mail"])
		assert.Contains(t, lines[1], "event", "the message_in event follows the mail line")
		assert.Equal(t, map[string]any{"end": "finished"}, lines[2])
	})
	t.Run("a message whose message_in event is already in the transcript is not a mail row, even while the daemon still says queued", func(t *testing.T) {
		e := logsApp(t, followSessions(), &claudeClientMock{})
		e.app.machinePoll, e.app.followPoll = time.Millisecond, time.Millisecond
		appendEvents(t, e, deliveredEvent("m1"))
		e.app.dialMail = watchedMail(t, mailEntry("m1", mail.StateQueued))
		recordResult(t, e)
		require.NoError(t, e.app.runMachineLogs(t.Context(), "a", &machineLogsOptions{tail: 200, follow: true, followTimeout: 10 * time.Second}))
		lines := followLines(t, e.stdout.String())
		assert.Empty(t, mailLines(lines))
		assert.Len(t, lines, 2, "the message_in event, then the end")
	})
	t.Run("a message that is already delivered, read or answered is not a mail line", func(t *testing.T) {
		e := logsApp(t, followSessions(), &claudeClientMock{})
		e.app.machinePoll, e.app.followPoll = time.Millisecond, time.Millisecond
		e.app.dialMail = watchedMail(t, mailEntry("m1", mail.StateDelivered), mailEntry("m2", mail.StateRead))
		recordResult(t, e)
		require.NoError(t, e.app.runMachineLogs(t.Context(), "a", &machineLogsOptions{tail: 200, follow: true, followTimeout: 10 * time.Second}))
		assert.Empty(t, mailLines(followLines(t, e.stdout.String())))
	})
	t.Run("held and cancelled messages are mail lines too", func(t *testing.T) {
		e := logsApp(t, followSessions(), &claudeClientMock{})
		e.app.machinePoll, e.app.followPoll = time.Millisecond, time.Millisecond
		e.app.dialMail = watchedMail(t, mailEntry("m1", mail.StateHeld), mailEntry("m2", mail.StateCancelled))
		recordResult(t, e)
		require.NoError(t, e.app.runMachineLogs(t.Context(), "a", &machineLogsOptions{tail: 200, follow: true, followTimeout: 10 * time.Second}))
		var states []any
		for _, l := range mailLines(followLines(t, e.stdout.String())) {
			states = append(states, l["mail"].(map[string]any)["state"]) //nolint:errcheck // a JSON object
		}
		assert.Equal(t, []any{"held", "cancelled"}, states)
	})
	t.Run("with the daemon down it keeps following the events and adds one warning, not an error", func(t *testing.T) {
		e := logsApp(t, followSessions(), &claudeClientMock{})
		e.app.machinePoll, e.app.followPoll = time.Millisecond, time.Millisecond
		e.app.dialMail = func(context.Context, bool) (mailClient, error) {
			return nil, newError(codeDaemonUnavailable, errors.New("the ws daemon is not running"))
		}
		appendEvents(t, e, mixedEvents()...)
		recordResult(t, e)
		require.NoError(t, e.app.runMachineLogs(t.Context(), "a", &machineLogsOptions{tail: 200, follow: true, followTimeout: 10 * time.Second}))
		lines := followLines(t, e.stdout.String())
		require.Len(t, lines, 6, e.stdout.String())
		var warnings []map[string]any
		for _, l := range lines {
			if _, ok := l["warning"]; ok {
				warnings = append(warnings, l)
			}
		}
		require.Len(t, warnings, 1)
		assert.NotEmpty(t, warnings[0]["warning"])
		assert.Equal(t, map[string]any{"end": "finished"}, lines[5])
	})
	t.Run("a daemon that stays down warns once over many polls, and again after it came back and went away", func(t *testing.T) {
		e := logsApp(t, followSessions(), &claudeClientMock{})
		up := false
		e.app.dialMail = func(context.Context, bool) (mailClient, error) {
			if !up {
				return nil, newError(codeDaemonUnavailable, errors.New("the ws daemon is not running"))
			}
			return &mailClientMock{MailWatchFunc: func(context.Context, mailapi.WatchRequest) (mailapi.Watched, error) {
				if !up {
					return mailapi.Watched{}, errors.New("connection reset")
				}
				return mailapi.Watched{}, nil
			}}, nil
		}
		m := &followMail{app: e.app, child: "a", printed: map[string]bool{}}
		warnings := func() int {
			n := 0
			for _, l := range followLines(t, e.stdout.String()) {
				if _, ok := l["warning"]; ok {
					n++
				}
			}
			return n
		}
		for range 5 {
			require.NoError(t, m.poll(t.Context(), nil))
		}
		assert.Equal(t, 1, warnings(), "five polls with the daemon down are one warning")
		up = true
		require.NoError(t, m.poll(t.Context(), nil))
		assert.Equal(t, 1, warnings(), "a poll that works adds no warning")
		up = false
		for range 3 {
			require.NoError(t, m.poll(t.Context(), nil))
		}
		assert.Equal(t, 2, warnings(), "a new outage after a recovery warns again, once")
	})
}

// blockingMail is a daemon client whose Mail.Watch accepts the call and never
// answers, until its context ends.
func blockingMail() func(context.Context, bool) (mailClient, error) {
	return func(context.Context, bool) (mailClient, error) {
		return &mailClientMock{MailWatchFunc: func(ctx context.Context, _ mailapi.WatchRequest) (mailapi.Watched, error) {
			<-ctx.Done()
			return mailapi.Watched{}, ctx.Err()
		}}, nil
	}
}

func TestFollowMail_poll_bounded(t *testing.T) {
	t.Run("a watch the daemon never answers is a warning after the call timeout, not a hang", func(t *testing.T) {
		e := logsApp(t, followSessions(), &claudeClientMock{})
		e.app.dialMail = blockingMail()
		m := &followMail{app: e.app, child: "a", printed: map[string]bool{}, callTimeout: 20 * time.Millisecond}
		done := make(chan error, 1)
		go func() { done <- m.poll(t.Context(), nil) }()
		select {
		case err := <-done:
			require.NoError(t, err)
		case <-time.After(5 * time.Second):
			t.Fatal("poll is blocked in Mail.Watch")
		}
		lines := followLines(t, e.stdout.String())
		require.Len(t, lines, 1)
		assert.NotEmpty(t, lines[0]["warning"])
		assert.Nil(t, m.client, "the connection that did not answer is dialled again")
	})
	t.Run("--follow-timeout ends a follow whose daemon never answers", func(t *testing.T) {
		e := logsApp(t, followSessions(), &claudeClientMock{})
		e.app.machinePoll, e.app.followPoll = time.Millisecond, time.Millisecond
		e.app.dialMail = blockingMail()
		appendEvents(t, e, mixedEvents()[:1]...)
		done := make(chan error, 1)
		go func() {
			done <- e.app.runMachineLogs(t.Context(), "a", &machineLogsOptions{tail: 200, follow: true, followTimeout: 100 * time.Millisecond})
		}()
		select {
		case err := <-done:
			require.NoError(t, err)
		case <-time.After(5 * time.Second):
			t.Fatal("the follow hangs in Mail.Watch past --follow-timeout")
		}
		lines := followLines(t, e.stdout.String())
		assert.Equal(t, map[string]any{"end": "timeout"}, lines[len(lines)-1])
	})
	t.Run("a cancelled follow stops polling", func(t *testing.T) {
		e := logsApp(t, followSessions(), &claudeClientMock{})
		e.app.dialMail = blockingMail()
		m := &followMail{app: e.app, child: "a", printed: map[string]bool{}}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		require.Error(t, m.poll(ctx, nil))
	})
}

func TestFollowMail_poll(t *testing.T) {
	t.Run("a refusal from the daemon is an error with its code, not a warning", func(t *testing.T) {
		e := logsApp(t, followSessions(), &claudeClientMock{})
		e.app.dialMail = func(context.Context, bool) (mailClient, error) {
			return &mailClientMock{MailWatchFunc: func(context.Context, mailapi.WatchRequest) (mailapi.Watched, error) {
				return mailapi.Watched{}, &daemon.RemoteError{Code: "permission_denied", Message: "not yours"}
			}}, nil
		}
		m := &followMail{app: e.app, child: "a", printed: map[string]bool{}}
		err := m.poll(t.Context(), nil)
		require.Error(t, err)
		var ce *cliError
		require.ErrorAs(t, err, &ce)
		assert.Equal(t, errorCode("permission_denied"), ce.code)
		assert.NotContains(t, e.stdout.String(), "warning")
	})
	t.Run("a dropped connection is a warning, and the client is dialled again", func(t *testing.T) {
		e := logsApp(t, followSessions(), &claudeClientMock{})
		dials := 0
		e.app.dialMail = func(context.Context, bool) (mailClient, error) {
			dials++
			return &mailClientMock{MailWatchFunc: func(context.Context, mailapi.WatchRequest) (mailapi.Watched, error) {
				return mailapi.Watched{}, errors.New("connection reset")
			}}, nil
		}
		m := &followMail{app: e.app, child: "a", printed: map[string]bool{}}
		require.NoError(t, m.poll(t.Context(), nil))
		require.NoError(t, m.poll(t.Context(), nil))
		assert.Equal(t, 2, dials)
		assert.Contains(t, e.stdout.String(), "warning")
	})
	t.Run("the client is dialled once over many polls", func(t *testing.T) {
		e := logsApp(t, followSessions(), &claudeClientMock{})
		dials := 0
		quiet := quietMail()
		e.app.dialMail = func(ctx context.Context, b bool) (mailClient, error) {
			dials++
			return quiet(ctx, b)
		}
		m := &followMail{app: e.app, child: "a", printed: map[string]bool{}}
		for range 4 {
			require.NoError(t, m.poll(t.Context(), nil))
		}
		assert.Equal(t, 1, dials)
	})
	t.Run("it reads page after page, each from the previous page's next_seq", func(t *testing.T) {
		e := logsApp(t, followSessions(), &claudeClientMock{})
		var afters []int64
		e.app.dialMail = func(context.Context, bool) (mailClient, error) {
			return &mailClientMock{MailWatchFunc: func(_ context.Context, r mailapi.WatchRequest) (mailapi.Watched, error) {
				afters = append(afters, r.AfterSeq)
				switch r.AfterSeq {
				case 0:
					return mailapi.Watched{Messages: []mailapi.Entry{mailEntry("m1", mail.StateQueued)}, NextSeq: 3}, nil
				case 3:
					return mailapi.Watched{Messages: []mailapi.Entry{mailEntry("m2", mail.StateHeld)}, NextSeq: 7}, nil
				default:
					return mailapi.Watched{NextSeq: 7}, nil
				}
			}}, nil
		}
		m := &followMail{app: e.app, child: "a", printed: map[string]bool{}}
		require.NoError(t, m.poll(t.Context(), nil))
		assert.Equal(t, []int64{0, 3, 7}, afters)
		assert.Len(t, mailLines(followLines(t, e.stdout.String())), 2)
		require.NoError(t, m.poll(t.Context(), nil))
		assert.Equal(t, int64(7), afters[len(afters)-1], "the next poll continues from 7, not 0")
	})
	t.Run("a next_seq that advanced with no messages is remembered", func(t *testing.T) {
		e := logsApp(t, followSessions(), &claudeClientMock{})
		e.app.dialMail = func(context.Context, bool) (mailClient, error) {
			return &mailClientMock{MailWatchFunc: func(context.Context, mailapi.WatchRequest) (mailapi.Watched, error) {
				return mailapi.Watched{NextSeq: 5}, nil
			}}, nil
		}
		m := &followMail{app: e.app, child: "a", printed: map[string]bool{}}
		require.NoError(t, m.poll(t.Context(), nil))
		assert.Equal(t, int64(5), m.after)
	})
	t.Run("a decision the watch carries for a request to the child is not a mail row of it", func(t *testing.T) {
		e := logsApp(t, followSessions(), &claudeClientMock{})
		// The person decided the request of a's own child: neither to nor from a.
		decision := mailEntry("m9", mail.StateQueued)
		decision.Kind, decision.To.Workspace = mail.KindDecision, "grandchild"
		e.app.dialMail = watchedMail(t, decision, mailEntry("m1", mail.StateQueued))
		m := &followMail{app: e.app, child: "a", printed: map[string]bool{}}
		require.NoError(t, m.poll(t.Context(), nil))
		assert.Contains(t, e.stdout.String(), `"m1"`)
		assert.NotContains(t, e.stdout.String(), `"m9"`)
	})
}

func TestStripTerminalControls(t *testing.T) {
	tests := []struct{ name, in, want string }{
		{"plain text, newline and tab stay", "a\tb\nc", "a\tb\nc"},
		{"a colour sequence goes", "\x1b[31mred\x1b[0m", "red"},
		{"a title sequence ended by BEL goes", "x\x1b]0;owned\ay", "xy"},
		{"a clipboard sequence ended by ST goes", "x\x1b]52;c;ZXZpbA==\x1b\\y", "xy"},
		{"a lone escape and its next byte go", "a\x1bMb", "ab"},
		{"other C0 characters and DEL go", "a\x00\x07\x08\r\x7fb", "ab"},
		{"C1 characters go", "a\u009b31mb\u009d", "a31mb"},
		{"non-ASCII text stays", "héllo ✓", "héllo ✓"},
		{"an unterminated sequence at the end goes", "a\x1b[31", "a"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, stripTerminalControls(tt.in))
		})
	}
}

func TestApp_writeFollow_textStripsControls(t *testing.T) {
	e := logsApp(t, followSessions(), &claudeClientMock{})
	events := []agent.Event{{Step: 1, Kind: agent.KindMessageIn, Payload: &map[string]any{"id": "m", "msg_kind": "note", "body": "hi\x1b]0;pwned\a there\x1b[2J"}}}
	require.NoError(t, e.app.writeFollow(events, agent.FormatText))
	assert.NotContains(t, e.stdout.String(), `\u001b`)
	assert.NotContains(t, e.stdout.String(), "pwned")
	assert.Contains(t, e.stdout.String(), "hi there")
}
