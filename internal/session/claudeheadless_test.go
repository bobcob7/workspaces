package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testConversation = "0b9f2c1e-5d7a-4c3b-8e21-9a6f4d2b7c10"

// headlessFixture is a provider over a state directory holding workspace
// "fix-login-d8efb24f" with the given status.json text.
func headlessFixture(t *testing.T, status string) (*ClaudeHeadless, *runnerDaemonMock, string) {
	t.Helper()
	state := t.TempDir()
	dir := filepath.Join(state, "fix-login-d8efb24f", runnerDir)
	require.NoError(t, os.MkdirAll(dir, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, statusFile), []byte(status), 0o600))
	d := &runnerDaemonMock{
		StartRunnerFunc:   func(context.Context, string, bool) (int, error) { return 7, nil },
		StopRunnerFunc:    func(context.Context, string) (bool, error) { return true, nil },
		SendRunnerFunc:    func(context.Context, string, string) (Sent, error) { return Sent{}, nil },
		ApproveRunnerFunc: func(context.Context, string, Decision) error { return nil },
	}
	return NewClaudeHeadless(d, state), d, dir
}

var testRef = Ref{Provider: ProviderClaude, ID: testConversation}

const workingStatus = `{"pid":42,"state":"working","conversation":"` + testConversation + `","turns":3,"detail":"","usage":{"prompt_tokens":10,"completion_tokens":4},"profile_tokens":6100,"token_source":"file","updated_at":"2026-12-06T10:00:00Z"}`

func TestClaudeHeadless_Name(t *testing.T) {
	assert.Equal(t, "claude-headless", NewClaudeHeadless(nil, "").Name())
}

func TestClaudeHeadless_Start(t *testing.T) {
	_, err := NewClaudeHeadless(nil, "").Start(t.Context(), Spec{})
	assert.ErrorIs(t, err, ErrUnsupported)
}

func TestClaudeHeadless_Resume(t *testing.T) {
	t.Run("restarts the workspace's runner with resume", func(t *testing.T) {
		p, d, _ := headlessFixture(t, workingStatus)
		require.NoError(t, p.Resume(t.Context(), testRef))
		require.Len(t, d.StartRunnerCalls(), 1)
		assert.Equal(t, "fix-login-d8efb24f", d.StartRunnerCalls()[0].ID)
		assert.True(t, d.StartRunnerCalls()[0].Resume)
	})
	t.Run("a daemon error is wrapped", func(t *testing.T) {
		p, d, _ := headlessFixture(t, workingStatus)
		boom := errors.New("boom")
		d.StartRunnerFunc = func(context.Context, string, bool) (int, error) { return 0, boom }
		assert.ErrorIs(t, p.Resume(t.Context(), testRef), boom)
	})
}

func TestClaudeHeadless_Send(t *testing.T) {
	t.Run("calls SendRunner with the text", func(t *testing.T) {
		p, d, _ := headlessFixture(t, workingStatus)
		require.NoError(t, p.Send(t.Context(), testRef, Message{Text: "carry on"}))
		require.Len(t, d.SendRunnerCalls(), 1)
		assert.Equal(t, "fix-login-d8efb24f", d.SendRunnerCalls()[0].ID)
		assert.Equal(t, "carry on", d.SendRunnerCalls()[0].Text)
	})
	t.Run("a daemon error is wrapped", func(t *testing.T) {
		p, d, _ := headlessFixture(t, workingStatus)
		boom := errors.New("boom")
		d.SendRunnerFunc = func(context.Context, string, string) (Sent, error) { return Sent{}, boom }
		assert.ErrorIs(t, p.Send(t.Context(), testRef, Message{Text: "x"}), boom)
	})
	t.Run("an unknown conversation is ErrNoSession", func(t *testing.T) {
		p, d, _ := headlessFixture(t, workingStatus)
		err := p.Send(t.Context(), Ref{Provider: ProviderClaude, ID: "other"}, Message{Text: "x"})
		require.ErrorIs(t, err, ErrNoSession)
		assert.Empty(t, d.SendRunnerCalls())
	})
	t.Run("another provider's ref is ErrNoSession", func(t *testing.T) {
		p, _, _ := headlessFixture(t, workingStatus)
		assert.ErrorIs(t, p.Send(t.Context(), Ref{Provider: "ws", ID: testConversation}, Message{}), ErrNoSession)
	})
}

func TestClaudeHeadless_Approve(t *testing.T) {
	pending := `{"state":"needs_approval","conversation":"` + testConversation + `","pending":{"request_id":"req-1","tool":"Bash"}}`
	t.Run("answers the pending request", func(t *testing.T) {
		p, d, _ := headlessFixture(t, pending)
		dec := Decision{RequestID: "req-1", Allow: true}
		require.NoError(t, p.Approve(t.Context(), testRef, dec))
		require.Len(t, d.ApproveRunnerCalls(), 1)
		assert.Equal(t, dec, d.ApproveRunnerCalls()[0].D)
	})
	t.Run("another request id is ErrNoApproval", func(t *testing.T) {
		p, d, _ := headlessFixture(t, pending)
		require.ErrorIs(t, p.Approve(t.Context(), testRef, Decision{RequestID: "req-2"}), ErrNoApproval)
		assert.Empty(t, d.ApproveRunnerCalls())
	})
	t.Run("nothing pending is ErrNoApproval", func(t *testing.T) {
		p, _, _ := headlessFixture(t, workingStatus)
		assert.ErrorIs(t, p.Approve(t.Context(), testRef, Decision{RequestID: "req-1"}), ErrNoApproval)
	})
}

func TestClaudeHeadless_Stop(t *testing.T) {
	p, d, _ := headlessFixture(t, workingStatus)
	require.NoError(t, p.Stop(t.Context(), testRef, StopOptions{}))
	require.Len(t, d.StopRunnerCalls(), 1)
	assert.Equal(t, "fix-login-d8efb24f", d.StopRunnerCalls()[0].ID)
	boom := errors.New("boom")
	d.StopRunnerFunc = func(context.Context, string) (bool, error) { return false, boom }
	assert.ErrorIs(t, p.Stop(t.Context(), testRef, StopOptions{}), boom)
}

func TestClaudeHeadless_Status(t *testing.T) {
	t.Run("reads status.json", func(t *testing.T) {
		p, _, _ := headlessFixture(t, workingStatus)
		got, err := p.Status(t.Context(), testRef)
		require.NoError(t, err)
		assert.Equal(t, Status{
			Ref: testRef, State: StateWorking, PID: 42, Turns: 3, ProfileTokens: 6100, TokenSource: "file",
			Usage:     Usage{InputTokens: 10, OutputTokens: 4},
			UpdatedAt: time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC),
		}, got)
	})
	t.Run("carries a blocked state, its detail, the pending approval and the reset time", func(t *testing.T) {
		p, _, _ := headlessFixture(t, `{"state":"limited","detail":"usage limit","conversation":"`+testConversation+`","resets_at":"2026-12-06T15:00:00Z","pending":{"request_id":"r","tool":"Bash","input":{"command":"ls"}}}`)
		got, err := p.Status(t.Context(), testRef)
		require.NoError(t, err)
		assert.Equal(t, StateLimited, got.State)
		assert.True(t, got.State.Blocked())
		assert.Equal(t, "usage limit", got.Detail)
		require.NotNil(t, got.ResetsAt)
		assert.Equal(t, 15, got.ResetsAt.Hour())
		require.NotNil(t, got.Pending)
		assert.Equal(t, "Bash", got.Pending.Tool)
	})
	t.Run("a broken status.json is an error", func(t *testing.T) {
		p, _, dir := headlessFixture(t, workingStatus)
		_, err := p.Status(t.Context(), testRef)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(dir, statusFile), []byte("{nope"), 0o600))
		_, err = p.Status(t.Context(), testRef)
		require.Error(t, err)
		assert.NotErrorIs(t, err, ErrNoSession)
	})
}

func TestDecodeNeutral(t *testing.T) {
	t.Run("v and seq are read like time and step and leave the payload", func(t *testing.T) {
		ev, err := decodeNeutral([]byte(`{"v":1,"seq":41,"time":"2026-12-06T10:00:02Z","step":3,"kind":"usage","input_tokens":7}`))
		require.NoError(t, err)
		assert.Equal(t, 1, ev.V)
		assert.EqualValues(t, 41, ev.Seq)
		assert.Equal(t, 3, ev.Step)
		assert.Equal(t, "usage", ev.Kind)
		assert.Equal(t, map[string]any{"input_tokens": float64(7)}, ev.Payload)
	})
	t.Run("a v0 line has v and seq zero", func(t *testing.T) {
		ev, err := decodeNeutral([]byte(`{"time":"2026-12-06T10:00:02Z","step":3,"kind":"exit"}`))
		require.NoError(t, err)
		assert.Zero(t, ev.V)
		assert.Zero(t, ev.Seq)
	})
}

func TestClaudeHeadless_Events(t *testing.T) {
	lines := `{"time":"2026-12-06T10:00:00Z","step":0,"kind":"start","provider":"claude"}` + "\n" +
		`{"time":"2026-12-06T10:00:01Z","step":1,"kind":"response","content":"hi"}` + "\n" +
		`{"time":"2026-12-06T10:00:02Z","step":2,"kind":"result","subtype":"success"}` + "\n"
	write := func(t *testing.T, dir, text string) {
		t.Helper()
		require.NoError(t, os.WriteFile(filepath.Join(dir, transcriptFile), []byte(text), 0o600))
	}
	t.Run("reads from the start and returns the cursor after the last line", func(t *testing.T) {
		p, _, dir := headlessFixture(t, workingStatus)
		write(t, dir, lines)
		events, cursor, err := p.Events(t.Context(), testRef, 0, 0)
		require.NoError(t, err)
		require.Len(t, events, 3)
		assert.Equal(t, int64(len(lines)), cursor)
		assert.Equal(t, "start", events[0].Kind)
		assert.Equal(t, 1, events[1].Step)
		assert.Equal(t, time.Date(2026, 12, 6, 10, 0, 2, 0, time.UTC), events[2].Time)
		assert.Equal(t, map[string]any{"content": "hi"}, events[1].Payload)
	})
	t.Run("returns only the events after the cursor", func(t *testing.T) {
		p, _, dir := headlessFixture(t, workingStatus)
		write(t, dir, lines)
		first, cursor, err := p.Events(t.Context(), testRef, 0, 1)
		require.NoError(t, err)
		require.Len(t, first, 1)
		rest, end, err := p.Events(t.Context(), testRef, cursor, 0)
		require.NoError(t, err)
		require.Len(t, rest, 2)
		assert.Equal(t, "response", rest[0].Kind)
		assert.Equal(t, int64(len(lines)), end)
		none, again, err := p.Events(t.Context(), testRef, end, 0)
		require.NoError(t, err)
		assert.Empty(t, none)
		assert.Equal(t, end, again)
	})
	t.Run("leaves a line still being written for the next call", func(t *testing.T) {
		p, _, dir := headlessFixture(t, workingStatus)
		whole := `{"time":"2026-12-06T10:00:00Z","step":0,"kind":"start"}` + "\n"
		write(t, dir, whole+`{"time":"2026-12-06T10:00:01Z","st`)
		events, cursor, err := p.Events(t.Context(), testRef, 0, 0)
		require.NoError(t, err)
		assert.Len(t, events, 1)
		assert.Equal(t, int64(len(whole)), cursor)
	})
	t.Run("no transcript yet has no events", func(t *testing.T) {
		p, _, _ := headlessFixture(t, workingStatus)
		events, cursor, err := p.Events(t.Context(), testRef, 0, 0)
		require.NoError(t, err)
		assert.Empty(t, events)
		assert.Zero(t, cursor)
	})
	t.Run("a corrupt line is an error that keeps the cursor before it", func(t *testing.T) {
		p, _, dir := headlessFixture(t, workingStatus)
		good := `{"time":"2026-12-06T10:00:00Z","step":0,"kind":"start"}` + "\n"
		write(t, dir, good+"not json\n")
		events, cursor, err := p.Events(t.Context(), testRef, 0, 0)
		require.Error(t, err)
		assert.Len(t, events, 1)
		assert.Equal(t, int64(len(good)), cursor)
	})
	t.Run("reads a bounded amount of a large transcript per call", func(t *testing.T) {
		p, _, dir := headlessFixture(t, workingStatus)
		line := `{"time":"2026-12-06T10:00:01Z","step":1,"kind":"response","content":"` + strings.Repeat("x", 1000) + `"}` + "\n"
		total := 3 * maxEventsBytes / len(line)
		write(t, dir, strings.Repeat(line, total))
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		one, cursor, err := p.Events(t.Context(), testRef, 0, 1)
		runtime.ReadMemStats(&after)
		require.NoError(t, err)
		require.Len(t, one, 1)
		assert.Equal(t, int64(len(line)), cursor)
		assert.Less(t, after.TotalAlloc-before.TotalAlloc, uint64(maxEventsBytes/2), "limit 1 must not read the whole transcript")
		some, end, err := p.Events(t.Context(), testRef, 0, 0)
		require.NoError(t, err)
		assert.Less(t, len(some), total, "a call stops at the byte cap")
		assert.NotEmpty(t, some)
		assert.Equal(t, int64(len(some)*len(line)), end)
		more, _, err := p.Events(t.Context(), testRef, end, 0)
		require.NoError(t, err)
		assert.NotEmpty(t, more, "the cursor continues where the capped call stopped")
	})
	t.Run("a single line over the cap is an error with the cursor unchanged", func(t *testing.T) {
		p, _, dir := headlessFixture(t, workingStatus)
		write(t, dir, `{"content":"`+strings.Repeat("x", maxEventsBytes)+`"}`+"\n")
		events, cursor, err := p.Events(t.Context(), testRef, 0, 0)
		require.Error(t, err)
		assert.Empty(t, events)
		assert.Zero(t, cursor)
	})
	t.Run("events before an over-cap line are returned, and the next call at the line is an error", func(t *testing.T) {
		p, _, dir := headlessFixture(t, workingStatus)
		good := `{"time":"2026-12-06T10:00:00Z","step":0,"kind":"start"}` + "\n"
		write(t, dir, good+`{"content":"`+strings.Repeat("x", maxEventsBytes)+`"}`+"\n")
		events, cursor, err := p.Events(t.Context(), testRef, 0, 0)
		require.NoError(t, err)
		require.Len(t, events, 1)
		assert.Equal(t, "start", events[0].Kind)
		assert.Equal(t, int64(len(good)), cursor)
		events, again, err := p.Events(t.Context(), testRef, cursor, 0)
		require.Error(t, err)
		assert.Empty(t, events)
		assert.Equal(t, cursor, again)
	})
	t.Run("a line just under the cap with no newline is left for the next call", func(t *testing.T) {
		p, _, dir := headlessFixture(t, workingStatus)
		prefix := `{"content":"`
		write(t, dir, prefix+strings.Repeat("x", maxEventsBytes-1-len(prefix)))
		events, cursor, err := p.Events(t.Context(), testRef, 0, 0)
		require.NoError(t, err)
		assert.Empty(t, events)
		assert.Zero(t, cursor)
	})
}

// codedError is a daemon RemoteError: an error with a code.
type codedError struct{ code string }

func (e *codedError) Error() string     { return "remote: " + e.code }
func (e *codedError) ErrorCode() string { return e.code }

func TestClaudeHeadless_daemonErrorCodes(t *testing.T) {
	tests := []struct {
		code string
		want error
	}{
		{"session_not_running", ErrNotRunning},
		{"workspace_not_found", ErrNoSession},
		{"no_approval", ErrNoApproval},
	}
	pending := `{"pid":42,"state":"needs_approval","conversation":"` + testConversation + `","pending":{"request_id":"r1"}}`
	for _, tt := range tests {
		coded := &codedError{tt.code}
		t.Run("send "+tt.code, func(t *testing.T) {
			p, d, _ := headlessFixture(t, workingStatus)
			d.SendRunnerFunc = func(context.Context, string, string) (Sent, error) { return Sent{}, coded }
			err := p.Send(t.Context(), testRef, Message{Text: "x"})
			require.ErrorIs(t, err, tt.want)
			assert.ErrorIs(t, err, coded, "the daemon's error stays in the chain")
		})
		t.Run("approve "+tt.code, func(t *testing.T) {
			p, d, _ := headlessFixture(t, pending)
			d.ApproveRunnerFunc = func(context.Context, string, Decision) error { return coded }
			assert.ErrorIs(t, p.Approve(t.Context(), testRef, Decision{RequestID: "r1"}), tt.want)
		})
		t.Run("stop "+tt.code, func(t *testing.T) {
			p, d, _ := headlessFixture(t, workingStatus)
			d.StopRunnerFunc = func(context.Context, string) (bool, error) { return false, coded }
			assert.ErrorIs(t, p.Stop(t.Context(), testRef, StopOptions{}), tt.want)
		})
	}
	t.Run("an unrelated code maps to no sentinel", func(t *testing.T) {
		p, d, _ := headlessFixture(t, workingStatus)
		d.SendRunnerFunc = func(context.Context, string, string) (Sent, error) { return Sent{}, &codedError{"internal"} }
		err := p.Send(t.Context(), testRef, Message{Text: "x"})
		require.Error(t, err)
		require.NotErrorIs(t, err, ErrNotRunning)
		require.NotErrorIs(t, err, ErrNoSession)
	})
}

func TestClaudeHeadless_workspaceCache(t *testing.T) {
	t.Run("a removed workspace is dropped and found again elsewhere", func(t *testing.T) {
		p, d, dir := headlessFixture(t, workingStatus)
		require.NoError(t, p.Send(t.Context(), testRef, Message{Text: "x"}))
		// The workspace is removed and the conversation moves to another.
		state := filepath.Dir(filepath.Dir(dir))
		require.NoError(t, os.RemoveAll(filepath.Join(state, "fix-login-d8efb24f")))
		err := p.Send(t.Context(), testRef, Message{Text: "y"})
		require.ErrorIs(t, err, ErrNoSession)
		assert.Len(t, d.SendRunnerCalls(), 1, "no call for the gone workspace")
		other := filepath.Join(state, "other-1234", runnerDir)
		require.NoError(t, os.MkdirAll(other, 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(other, statusFile), []byte(workingStatus), 0o600))
		require.NoError(t, p.Send(t.Context(), testRef, Message{Text: "z"}))
		require.Len(t, d.SendRunnerCalls(), 2)
		assert.Equal(t, "other-1234", d.SendRunnerCalls()[1].ID)
	})
	t.Run("a workspace_not_found answer drops the entry", func(t *testing.T) {
		p, d, _ := headlessFixture(t, workingStatus)
		d.SendRunnerFunc = func(context.Context, string, string) (Sent, error) { return Sent{}, &codedError{"workspace_not_found"} }
		require.ErrorIs(t, p.Send(t.Context(), testRef, Message{Text: "x"}), ErrNoSession)
		p.mu.Lock()
		defer p.mu.Unlock()
		assert.Empty(t, p.workspaces)
	})
}

func TestClaudeHeadless_Interrupt(t *testing.T) {
	t.Run("asks the daemon to interrupt the workspace's turn", func(t *testing.T) {
		p, d, _ := headlessFixture(t, workingStatus)
		d.InterruptRunnerFunc = func(context.Context, string) error { return nil }
		var _ Interrupter = p
		require.NoError(t, p.Interrupt(t.Context(), testRef))
		require.Len(t, d.InterruptRunnerCalls(), 1)
		assert.Equal(t, "fix-login-d8efb24f", d.InterruptRunnerCalls()[0].ID)
	})
	t.Run("a daemon error is wrapped", func(t *testing.T) {
		p, d, _ := headlessFixture(t, workingStatus)
		boom := errors.New("boom")
		d.InterruptRunnerFunc = func(context.Context, string) error { return boom }
		assert.ErrorIs(t, p.Interrupt(t.Context(), testRef), boom)
	})
	t.Run("another conversation is not this provider's", func(t *testing.T) {
		p, d, _ := headlessFixture(t, workingStatus)
		require.Error(t, p.Interrupt(t.Context(), Ref{Provider: ProviderClaude, ID: "other"}))
		assert.Empty(t, d.InterruptRunnerCalls())
	})
}

func TestClaudeHeadless_Deliver(t *testing.T) {
	t.Run("asks the daemon to deliver and returns its counts", func(t *testing.T) {
		p, d, _ := headlessFixture(t, workingStatus)
		d.DeliverRunnerFunc = func(context.Context, string) (Delivery, error) { return Delivery{Written: 2, Queued: 1}, nil }
		got, err := p.Deliver(t.Context(), testRef)
		require.NoError(t, err)
		assert.Equal(t, Delivery{Written: 2, Queued: 1}, got)
		require.Len(t, d.DeliverRunnerCalls(), 1)
		assert.Equal(t, "fix-login-d8efb24f", d.DeliverRunnerCalls()[0].ID)
	})
	t.Run("a daemon error is wrapped", func(t *testing.T) {
		p, d, _ := headlessFixture(t, workingStatus)
		boom := errors.New("boom")
		d.DeliverRunnerFunc = func(context.Context, string) (Delivery, error) { return Delivery{}, boom }
		_, err := p.Deliver(t.Context(), testRef)
		assert.ErrorIs(t, err, boom)
	})
}
