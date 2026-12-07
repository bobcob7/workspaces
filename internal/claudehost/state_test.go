package claudehost

import (
	"bufio"
	"encoding/json/v2"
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
	t.Run("a result ends a pending approval with the turn", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		observeAll(tr, fixture(t, "control_request"))
		require.NotNil(t, tr.Status().Pending)
		observeAll(tr, fixture(t, "result_success"))
		st := tr.Status()
		assert.Equal(t, session.StateIdle, st.State)
		assert.Nil(t, st.Pending)
	})
	t.Run("permission denial changes nothing", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		observeAll(tr, fixture(t, "init"))
		changed := tr.Observe(fixture(t, "permission_denied")[0])
		assert.False(t, changed)
		assert.Equal(t, session.StateWorking, tr.Status().State)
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
	t.Run("a successful result clears signed_out", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		observeAll(tr, fixture(t, "result_401"))
		observeAll(tr, fixture(t, "result_success"))
		assert.Equal(t, session.StateIdle, tr.Status().State)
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
	t.Run("profile tokens come from the first request of a multi-request turn", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		observeAll(tr, fixture(t, "multi_request_turn"))
		assert.Equal(t, 7590, tr.Status().ProfileTokens)
		assert.Equal(t, 8623+12+23674, tr.Status().Usage.CacheCreationTokens+tr.Status().Usage.InputTokens+tr.Status().Usage.CacheReadTokens)
	})
	t.Run("a later turn's first request does not move the profile", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		observeAll(tr, fixture(t, "multi_request_turn"))
		observeAll(tr, fixture(t, "multi_request_turn")[2:4])
		tr.Observe(parseLine(t, `{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"x"}],"usage":{"input_tokens":1,"cache_creation_input_tokens":2,"cache_read_input_tokens":3}}}`))
		assert.Equal(t, 7590, tr.Status().ProfileTokens)
	})
	t.Run("a real multi-block, multi-request stream profiles its first request", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		observeAll(tr, fixture(t, "real_chain_turn"))
		// Request 1 is msg_fake_1: 3 input + 13198 cache creation + 0 cache read, on
		// two lines (text block, tool_use block). The result sums all three requests.
		assert.Equal(t, 13201, tr.Status().ProfileTokens)
		assert.Equal(t, 9+13369+26490, tr.Status().Usage.InputTokens+tr.Status().Usage.CacheCreationTokens+tr.Status().Usage.CacheReadTokens)
	})
	t.Run("the profile is not the sum of an id's lines", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		for _, ev := range fixture(t, "real_chain_turn")[:3] {
			tr.Observe(ev)
		}
		assert.Equal(t, 13201, tr.Status().ProfileTokens)
	})
	t.Run("the last line of the first message id wins when its usage grows", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		tr.Observe(parseLine(t, `{"type":"assistant","message":{"id":"msg_a","role":"assistant","content":[{"type":"text","text":"x"}],"usage":{"input_tokens":3,"cache_creation_input_tokens":100,"cache_read_input_tokens":0,"output_tokens":1}}}`))
		tr.Observe(parseLine(t, `{"type":"assistant","message":{"id":"msg_a","role":"assistant","content":[{"type":"tool_use","id":"t1","name":"Bash","input":{}}],"usage":{"input_tokens":3,"cache_creation_input_tokens":100,"cache_read_input_tokens":900,"output_tokens":5}}}`))
		tr.Observe(parseLine(t, `{"type":"assistant","message":{"id":"msg_b","role":"assistant","content":[{"type":"text","text":"y"}],"usage":{"input_tokens":3,"cache_creation_input_tokens":50,"cache_read_input_tokens":1000,"output_tokens":5}}}`))
		assert.Equal(t, 1003, tr.Status().ProfileTokens)
	})
	t.Run("a streamed first line with partial usage: the id's fuller later line is the profile", func(t *testing.T) {
		t.Parallel()
		// message_start-like first line: a few input tokens, no cache yet;
		// the block lines after it carry the whole request's usage.
		tr := NewTracker(fixedClock())
		tr.Observe(parseLine(t, `{"type":"assistant","message":{"id":"msg_a","role":"assistant","content":[{"type":"thinking","thinking":"x"}],"usage":{"input_tokens":3,"cache_creation_input_tokens":0,"cache_read_input_tokens":0,"output_tokens":1}}}`))
		require.Equal(t, 3, tr.Status().ProfileTokens)
		tr.Observe(parseLine(t, `{"type":"assistant","message":{"id":"msg_a","role":"assistant","content":[{"type":"text","text":"x"}],"usage":{"input_tokens":3,"cache_creation_input_tokens":13198,"cache_read_input_tokens":0,"output_tokens":9}}}`))
		tr.Observe(parseLine(t, `{"type":"assistant","message":{"id":"msg_b","role":"assistant","content":[{"type":"text","text":"y"}],"usage":{"input_tokens":3,"cache_creation_input_tokens":50,"cache_read_input_tokens":13198,"output_tokens":9}}}`))
		tr.Observe(parseLine(t, `{"type":"result","subtype":"success","is_error":false,"num_turns":2,"result":"ok","usage":{"input_tokens":6,"cache_creation_input_tokens":13248,"cache_read_input_tokens":13198,"output_tokens":18}}`))
		assert.Equal(t, 13201, tr.Status().ProfileTokens)
	})
	t.Run("a result's summed usage does not overwrite an open profile", func(t *testing.T) {
		t.Parallel()
		// One request seen, then the result (a retry or a subagent request
		// made the sum larger): the profile stays the assistant line's.
		tr := NewTracker(fixedClock())
		tr.Observe(parseLine(t, `{"type":"assistant","message":{"id":"msg_a","role":"assistant","content":[{"type":"text","text":"x"}],"usage":{"input_tokens":3,"cache_creation_input_tokens":100,"cache_read_input_tokens":0}}}`))
		tr.Observe(parseLine(t, `{"type":"result","subtype":"success","is_error":false,"num_turns":1,"result":"ok","usage":{"input_tokens":9,"cache_creation_input_tokens":300,"cache_read_input_tokens":400,"output_tokens":2}}`))
		assert.Equal(t, 103, tr.Status().ProfileTokens)
	})
	t.Run("a subagent's tool result does not close the profile", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		tr.Observe(parseLine(t, `{"type":"assistant","message":{"id":"msg_a","role":"assistant","content":[],"usage":{"input_tokens":3,"cache_read_input_tokens":60}}}`))
		tr.Observe(parseLine(t, `{"type":"user","parent_tool_use_id":"toolu_9","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"x"}]}}`))
		tr.Observe(parseLine(t, `{"type":"assistant","message":{"id":"msg_a","role":"assistant","content":[],"usage":{"input_tokens":3,"cache_read_input_tokens":90}}}`))
		assert.Equal(t, 93, tr.Status().ProfileTokens)
	})
	t.Run("lines with no message id: the first one is the profile", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		tr.Observe(parseLine(t, `{"type":"assistant","message":{"role":"assistant","content":[],"usage":{"input_tokens":5}}}`))
		tr.Observe(parseLine(t, `{"type":"assistant","message":{"role":"assistant","content":[],"usage":{"input_tokens":50}}}`))
		assert.Equal(t, 5, tr.Status().ProfileTokens)
	})
	t.Run("a second message id does not move the profile", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		tr.Observe(parseLine(t, `{"type":"assistant","message":{"id":"msg_a","role":"assistant","content":[],"usage":{"input_tokens":3,"cache_creation_input_tokens":100}}}`))
		tr.Observe(parseLine(t, `{"type":"assistant","message":{"id":"msg_b","role":"assistant","content":[],"usage":{"input_tokens":3,"cache_creation_input_tokens":150}}}`))
		tr.Observe(parseLine(t, `{"type":"assistant","message":{"id":"msg_a","role":"assistant","content":[],"usage":{"input_tokens":3,"cache_creation_input_tokens":999}}}`))
		assert.Equal(t, 103, tr.Status().ProfileTokens)
	})
	t.Run("a subagent's message is not the profile", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		tr.Observe(parseLine(t, `{"type":"assistant","parent_tool_use_id":"toolu_9","message":{"id":"msg_s","role":"assistant","content":[],"usage":{"input_tokens":40}}}`))
		require.Equal(t, 0, tr.Status().ProfileTokens)
		tr.Observe(parseLine(t, `{"type":"assistant","parent_tool_use_id":null,"message":{"id":"msg_a","role":"assistant","content":[],"usage":{"input_tokens":3,"cache_read_input_tokens":60}}}`))
		assert.Equal(t, 63, tr.Status().ProfileTokens)
	})
	t.Run("a line with no tokens is not the profile", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		tr.Observe(parseLine(t, `{"type":"assistant","message":{"id":"msg_syn","model":"<synthetic>","role":"assistant","content":[],"usage":{"input_tokens":0,"output_tokens":0}}}`))
		tr.Observe(parseLine(t, `{"type":"assistant","message":{"id":"msg_a","role":"assistant","content":[],"usage":{"input_tokens":3,"cache_read_input_tokens":60}}}`))
		assert.Equal(t, 63, tr.Status().ProfileTokens)
	})
	t.Run("the first request's tokens are final once a tool result is back", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		tr.Observe(parseLine(t, `{"type":"assistant","message":{"id":"msg_a","role":"assistant","content":[],"usage":{"input_tokens":3,"cache_read_input_tokens":60}}}`))
		tr.Observe(parseLine(t, `{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"x"}]}}`))
		tr.Observe(parseLine(t, `{"type":"assistant","message":{"id":"msg_a","role":"assistant","content":[],"usage":{"input_tokens":3,"cache_read_input_tokens":999}}}`))
		assert.Equal(t, 63, tr.Status().ProfileTokens)
	})
	t.Run("a resumed session keeps its profile", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		tr.Resume(2, 7590, session.Usage{})
		tr.Observe(parseLine(t, `{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"x"}],"usage":{"input_tokens":1,"cache_creation_input_tokens":2,"cache_read_input_tokens":3}}}`))
		assert.Equal(t, 7590, tr.Status().ProfileTokens)
	})
	t.Run("the first request's three token kinds are summed", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		tr.Observe(parseLine(t, `{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"x"}],"usage":{"input_tokens":5,"cache_creation_input_tokens":7,"cache_read_input_tokens":11,"output_tokens":2}}}`))
		assert.Equal(t, 23, tr.Status().ProfileTokens)
	})
	t.Run("a user message's usage is not a profile", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		tr.Observe(parseLine(t, `{"type":"user","message":{"role":"user","content":"x","usage":{"input_tokens":99}}}`))
		tr.Observe(parseLine(t, `{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"x"}],"usage":{"input_tokens":4}}}`))
		assert.Equal(t, 4, tr.Status().ProfileTokens)
	})
	t.Run("a session resumed before any turn fixes its profile from the first request", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		tr.Resume(0, 0, session.Usage{})
		tr.Observe(parseLine(t, `{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"x"}],"usage":{"input_tokens":4}}}`))
		assert.Equal(t, 4, tr.Status().ProfileTokens)
	})
	t.Run("a first result with no tokens fixes the profile at zero", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		observeAll(tr, fixture(t, "result_401"))
		require.Equal(t, 0, tr.Status().ProfileTokens)
		observeAll(tr, fixture(t, "result_success"))
		assert.Equal(t, 0, tr.Status().ProfileTokens)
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

func TestNewTracker(t *testing.T) {
	t.Parallel()
	t.Run("starts starting, stamped with the clock", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
		st := NewTracker(func() time.Time { return now }).Status()
		assert.Equal(t, session.StateStarting, st.State)
		assert.True(t, st.UpdatedAt.Equal(now))
		assert.Zero(t, st.Turns)
		assert.Zero(t, st.ProfileTokens)
		assert.Nil(t, st.Pending)
	})
	t.Run("a nil clock uses the wall clock", func(t *testing.T) {
		t.Parallel()
		before := time.Now()
		st := NewTracker(nil).Status()
		assert.False(t, st.UpdatedAt.Before(before))
	})
}

func TestTracker_SetRedactor(t *testing.T) {
	t.Parallel()
	t.Run("the redactor applies to the detail", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		tr.SetRedactor(canaryRedact)
		tr.Observe(parseLine(t, `{"type":"result","subtype":"success","is_error":true,"result":"Not logged in CANARY","usage":{}}`))
		assert.NotContains(t, tr.Status().Detail, "CANARY")
	})
	t.Run("nil restores the identity redactor", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		tr.SetRedactor(canaryRedact)
		tr.SetRedactor(nil)
		tr.Observe(parseLine(t, `{"type":"result","subtype":"success","is_error":true,"result":"Not logged in CANARY","usage":{}}`))
		assert.Equal(t, "Not logged in CANARY", tr.Status().Detail)
	})
}

func TestTracker_Wrote(t *testing.T) {
	t.Parallel()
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
	t.Run("a user turn written updates UpdatedAt", func(t *testing.T) {
		t.Parallel()
		first := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
		later := first.Add(time.Hour)
		now := first
		tr := NewTracker(func() time.Time { return now })
		observeAll(tr, fixture(t, "result_success"))
		require.True(t, tr.Status().UpdatedAt.Equal(first))
		now = later
		tr.Wrote()
		st := tr.Status()
		require.Equal(t, session.StateWorking, st.State)
		assert.True(t, st.UpdatedAt.Equal(later), "UpdatedAt is %v, want %v", st.UpdatedAt, later)
	})
}

func TestTracker_Waiting(t *testing.T) {
	t.Parallel()
	t.Run("a starting session becomes idle", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		tr.Waiting()
		assert.Equal(t, session.StateIdle, tr.Status().State)
	})
	t.Run("a working session is left alone", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		observeAll(tr, fixture(t, "api_retry_401"))
		tr.Waiting()
		assert.Equal(t, session.StateSignedOut, tr.Status().State)
	})
}

func TestTracker_Answered(t *testing.T) {
	t.Parallel()
	t.Run("an answer to the pending request clears the approval", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		tr.Observe(fixture(t, "control_request")[0])
		require.NotNil(t, tr.Status().Pending)
		tr.Answered("req-fake-0001")
		st := tr.Status()
		assert.Equal(t, session.StateWorking, st.State)
		assert.Nil(t, st.Pending)
	})
	t.Run("an answer to another request keeps the approval", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		tr.Observe(fixture(t, "control_request")[0])
		tr.Answered("req-other")
		st := tr.Status()
		assert.Equal(t, session.StateNeedsApproval, st.State)
		require.NotNil(t, st.Pending)
	})
}

func TestTracker_Status(t *testing.T) {
	t.Parallel()
	t.Run("the status carries the time of the last change", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
		tr := NewTracker(func() time.Time { return now })
		tr.Observe(fixture(t, "init")[0])
		assert.True(t, tr.Status().UpdatedAt.Equal(now))
	})
	t.Run("a new approval request stamps UpdatedAt", func(t *testing.T) {
		t.Parallel()
		first := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
		later := first.Add(time.Minute)
		now := first
		tr := NewTracker(func() time.Time { return now })
		tr.Observe(fixture(t, "control_request")[0])
		require.Equal(t, session.StateNeedsApproval, tr.Status().State)
		now = later
		tr.Observe(parseLine(t, `{"type":"control_request","request_id":"req-second","request":{"subtype":"can_use_tool","tool_name":"Bash","input":{"command":"ls"},"blocked_path":"/x","tool_use_id":"t"}}`))
		st := tr.Status()
		require.NotNil(t, st.Pending)
		assert.Equal(t, "req-second", st.Pending.RequestID)
		assert.True(t, st.UpdatedAt.Equal(later), "UpdatedAt is %v, want %v", st.UpdatedAt, later)
	})
	t.Run("pending input is redacted", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		tr.SetRedactor(canaryRedact)
		tr.Observe(parseLine(t, `{"type":"control_request","request_id":"req-c","request":{"subtype":"can_use_tool","tool_name":"CANARY-tool","input":{"command":"echo CANARY","env":["CANARY"],"opts":{"cmd":"CANARY"},"n":3},"blocked_path":"/x","tool_use_id":"t"}}`))
		st := tr.Status()
		require.NotNil(t, st.Pending)
		assert.Equal(t, "[redacted]-tool", st.Pending.Tool)
		assert.Equal(t, "echo [redacted]", st.Pending.Input["command"])
		assert.Equal(t, []any{"[redacted]"}, st.Pending.Input["env"])
		assert.Equal(t, map[string]any{"cmd": "[redacted]"}, st.Pending.Input["opts"])
		assert.InDelta(t, 3, st.Pending.Input["n"], 1e-9)
		raw, err := json.Marshal(st)
		require.NoError(t, err)
		assert.NotContains(t, string(raw), "CANARY")
	})
	t.Run("the detail is redacted", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		tr.SetRedactor(canaryRedact)
		tr.Observe(parseLine(t, `{"type":"result","subtype":"success","is_error":true,"result":"Not logged in CANARY","usage":{}}`))
		st := tr.Status()
		assert.Equal(t, session.StateSignedOut, st.State)
		assert.NotContains(t, st.Detail, "CANARY")
	})
}

func TestTracker_Resume(t *testing.T) {
	t.Parallel()
	t.Run("restores the turns and profile size and waits idle", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		tr.Resume(4, 21552, session.Usage{})
		st := tr.Status()
		assert.Equal(t, session.StateIdle, st.State)
		assert.Equal(t, 4, st.Turns)
		assert.Equal(t, 21552, st.ProfileTokens)
	})
}

func TestTracker_ResumeKeepsUsage(t *testing.T) {
	t.Parallel()
	tr := NewTracker(fixedClock())
	tr.Resume(2, 7590, session.Usage{InputTokens: 100, OutputTokens: 40, CostUSD: 0.5})
	tr.Observe(parseLine(t, `{"type":"result","subtype":"success","is_error":false,"result":"ok","usage":{"input_tokens":10,"output_tokens":5,"cache_read_input_tokens":3},"total_cost_usd":0.25}`))
	st := tr.Status()
	assert.Equal(t, 3, st.Turns)
	assert.Equal(t, 7590, st.ProfileTokens, "the profile stays the session's first request")
	assert.Equal(t, 113, st.Usage.InputTokens+st.Usage.CacheReadTokens)
	assert.Equal(t, 45, st.Usage.OutputTokens)
	assert.InDelta(t, 0.75, st.Usage.CostUSD, 1e-9)
}

func TestTracker_Halted(t *testing.T) {
	t.Parallel()
	t.Run("a working session becomes idle", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		tr.Resume(0, 0, session.Usage{})
		tr.Wrote()
		require.Equal(t, session.StateWorking, tr.Status().State)
		tr.Halted()
		assert.Equal(t, session.StateIdle, tr.Status().State)
	})
	t.Run("a signed-out session keeps its state", func(t *testing.T) {
		t.Parallel()
		tr := NewTracker(fixedClock())
		observeAll(tr, fixture(t, "api_retry_401"))
		tr.Halted()
		assert.Equal(t, session.StateSignedOut, tr.Status().State)
	})
}
