package claudehost

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/claude"
	"github.com/bobcob7/workspaces/internal/session"
)

// fixture parses testdata/stream/<name>.jsonl into stream events.
func fixture(t *testing.T, name string) []claude.StreamEvent {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", "stream", name+".jsonl"))
	require.NoError(t, err)
	defer f.Close()
	var events []claude.StreamEvent
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if strings.TrimSpace(sc.Text()) == "" {
			continue
		}
		ev, err := claude.ParseStreamEvent([]byte(sc.Text()))
		require.NoError(t, err)
		events = append(events, ev)
	}
	require.NoError(t, sc.Err())
	return events
}

// parseLine parses one inline stream-json line.
func parseLine(t *testing.T, line string) claude.StreamEvent {
	t.Helper()
	ev, err := claude.ParseStreamEvent([]byte(line))
	require.NoError(t, err)
	return ev
}

// observeAll feeds events to tr in order.
func observeAll(tr *Tracker, events []claude.StreamEvent) {
	for _, ev := range events {
		tr.Observe(ev)
	}
}

func fixedClock() func() time.Time {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	return func() time.Time { return now }
}

func TestTracker_Observe(t *testing.T) {
	t.Parallel()
	t.Run("success turn ends idle", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		require.Equal(t, session.StateStarting, tr.Status().State)
		observeAll(tr, fixture(t, "init"))
		require.Equal(t, session.StateWorking, tr.Status().State)
		observeAll(tr, fixture(t, "assistant_text"))
		require.Equal(t, session.StateWorking, tr.Status().State)
		observeAll(tr, fixture(t, "result_success"))
		st := tr.Status()
		assert.Equal(t, session.StateIdle, st.State)
		assert.Equal(t, 1, st.Turns)
	})
	t.Run("401 retry is signed_out and closes the retry loop", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		observeAll(tr, fixture(t, "init"))
		changed := tr.Observe(fixture(t, "api_retry_401")[0])
		assert.True(t, changed)
		assert.Equal(t, session.StateSignedOut, tr.Status().State)
	})
	t.Run("403 retry is signed_out too", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		tr.Observe(parseLine(t, `{"type":"system","subtype":"api_retry","attempt":1,"max_retries":10,"retry_delay_ms":500,"error_status":403,"error":"forbidden"}`))
		assert.Equal(t, session.StateSignedOut, tr.Status().State)
	})
	t.Run("a 529 retry changes nothing", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		observeAll(tr, fixture(t, "init"))
		changed := tr.Observe(parseLine(t, `{"type":"system","subtype":"api_retry","attempt":1,"max_retries":10,"retry_delay_ms":500,"error_status":529,"error":"overloaded"}`))
		assert.False(t, changed)
		assert.Equal(t, session.StateWorking, tr.Status().State)
	})
	t.Run("not logged in assistant and result are signed_out", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		events := fixture(t, "not_logged_in")
		tr.Observe(events[0])
		assert.Equal(t, session.StateSignedOut, tr.Status().State)
		tr.Observe(events[1])
		assert.Equal(t, session.StateSignedOut, tr.Status().State)
	})
	t.Run("invalid API key result is signed_out", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		observeAll(tr, fixture(t, "result_401"))
		assert.Equal(t, session.StateSignedOut, tr.Status().State)
	})
	t.Run("429 is limited, then a success is idle", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		observeAll(tr, fixture(t, "result_429"))
		st := tr.Status()
		assert.Equal(t, session.StateLimited, st.State)
		assert.Nil(t, st.ResetsAt)
		observeAll(tr, fixture(t, "result_success"))
		assert.Equal(t, session.StateIdle, tr.Status().State)
		assert.Nil(t, tr.Status().ResetsAt)
	})
	t.Run("usage limit result sets resetsAt from the raw line", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		tr.Observe(parseLine(t, `{"type":"result","subtype":"success","is_error":true,"result":"Claude AI usage limit reached","api_error_status":429,"api_error_type":"rate_limit_error","resetsAt":1799000000}`))
		st := tr.Status()
		assert.Equal(t, session.StateLimited, st.State)
		require.NotNil(t, st.ResetsAt)
		assert.True(t, st.ResetsAt.Equal(time.Unix(1799000000, 0)))
	})
	t.Run("usage limit resets_at nested in rate_limit_info is read", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		tr.Observe(parseLine(t, `{"type":"result","subtype":"success","is_error":true,"result":"usage_limit_reached","api_error_status":429,"rate_limit_info":{"resets_at":1799000100}}`))
		require.NotNil(t, tr.Status().ResetsAt)
		assert.True(t, tr.Status().ResetsAt.Equal(time.Unix(1799000100, 0)))
	})
	t.Run("control request needs approval until answered", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		observeAll(tr, fixture(t, "init"))
		changed := tr.Observe(fixture(t, "control_request")[0])
		assert.True(t, changed)
		st := tr.Status()
		assert.Equal(t, session.StateNeedsApproval, st.State)
		require.NotNil(t, st.Pending)
		assert.Equal(t, "req-fake-0001", st.Pending.RequestID)
		assert.Equal(t, "Bash", st.Pending.Tool)
		assert.Equal(t, "touch q.txt", st.Pending.Input["command"])
		tr.Answered("req-fake-0001")
		st = tr.Status()
		assert.Equal(t, session.StateWorking, st.State)
		assert.Nil(t, st.Pending)
	})
	t.Run("Answered with another id keeps the approval", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		tr.Observe(fixture(t, "control_request")[0])
		tr.Answered("req-other")
		st := tr.Status()
		assert.Equal(t, session.StateNeedsApproval, st.State)
		require.NotNil(t, st.Pending)
	})
	t.Run("permission denial changes nothing", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		observeAll(tr, fixture(t, "init"))
		changed := tr.Observe(fixture(t, "permission_denied")[0])
		assert.False(t, changed)
		assert.Equal(t, session.StateWorking, tr.Status().State)
	})
	t.Run("a user turn written makes an idle session working", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		observeAll(tr, fixture(t, "result_success"))
		require.Equal(t, session.StateIdle, tr.Status().State)
		tr.Wrote()
		assert.Equal(t, session.StateWorking, tr.Status().State)
	})
	t.Run("a user turn written does not clear signed_out", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		observeAll(tr, fixture(t, "api_retry_401"))
		tr.Wrote()
		assert.Equal(t, session.StateSignedOut, tr.Status().State)
	})
	t.Run("a successful result clears signed_out", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		observeAll(tr, fixture(t, "result_401"))
		observeAll(tr, fixture(t, "result_success"))
		assert.Equal(t, session.StateIdle, tr.Status().State)
	})
	t.Run("an error result that is neither signed_out nor limited ends idle", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		tr.Observe(parseLine(t, `{"type":"result","subtype":"success","is_error":true,"num_turns":1,"result":"something else","terminal_reason":"api_error","api_error_status":500}`))
		assert.Equal(t, session.StateIdle, tr.Status().State)
	})
	t.Run("an idle session resumes working on a new turn", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		observeAll(tr, fixture(t, "result_success"))
		require.Equal(t, session.StateIdle, tr.Status().State)
		observeAll(tr, fixture(t, "assistant_text"))
		assert.Equal(t, session.StateWorking, tr.Status().State)
	})
	t.Run("a successful result clears a usage limit's resetsAt", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		tr.Observe(parseLine(t, `{"type":"result","subtype":"success","is_error":true,"result":"usage_limit_reached","api_error_status":429,"resetsAt":1799000000}`))
		require.NotNil(t, tr.Status().ResetsAt)
		observeAll(tr, fixture(t, "result_success"))
		assert.Nil(t, tr.Status().ResetsAt)
	})
	t.Run("usage_limit_reached text limits without a 429 status", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		tr.Observe(parseLine(t, `{"type":"result","subtype":"success","is_error":true,"result":"usage_limit_reached","terminal_reason":"api_error"}`))
		assert.Equal(t, session.StateLimited, tr.Status().State)
	})
	t.Run("the status carries the time of the last change", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
		tr := NewTracker(func() time.Time { return now })
		tr.Observe(fixture(t, "init")[0])
		assert.True(t, tr.Status().UpdatedAt.Equal(now))
	})
}

func TestTracker_Usage(t *testing.T) {
	t.Parallel()
	t.Run("profile tokens come from the first result only", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		observeAll(tr, fixture(t, "result_success"))
		require.Equal(t, 20, tr.Status().ProfileTokens)
		observeAll(tr, fixture(t, "result_denied"))
		assert.Equal(t, 20, tr.Status().ProfileTokens)
	})
	t.Run("profile tokens sum input and cache tokens", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		tr.Observe(parseLine(t, `{"type":"result","subtype":"success","is_error":false,"num_turns":1,"result":"ok","usage":{"input_tokens":5,"cache_creation_input_tokens":7,"cache_read_input_tokens":11,"output_tokens":2}}`))
		assert.Equal(t, 23, tr.Status().ProfileTokens)
	})
	t.Run("a first result with no tokens does not fix the profile", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		observeAll(tr, fixture(t, "result_401"))
		require.Equal(t, 0, tr.Status().ProfileTokens)
		observeAll(tr, fixture(t, "result_success"))
		assert.Equal(t, 20, tr.Status().ProfileTokens)
	})
	t.Run("usage and cost add up over results", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		observeAll(tr, fixture(t, "result_success"))
		observeAll(tr, fixture(t, "result_denied"))
		st := tr.Status()
		assert.Equal(t, 60, st.Usage.InputTokens)
		assert.Equal(t, 22, st.Usage.OutputTokens)
		assert.InDelta(t, 0.001, st.Usage.CostUSD, 1e-9)
		assert.Equal(t, 2, st.Turns)
	})
}
