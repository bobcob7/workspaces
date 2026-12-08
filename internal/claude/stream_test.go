package claude

import (
	"bytes"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const fixtureSession = "11111111-2222-4333-8444-555555555555"

// fixtureLines returns the lines of testdata/stream/<name>.jsonl.
func fixtureLines(t *testing.T, name string) [][]byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "stream", name+".jsonl"))
	require.NoError(t, err)
	return bytes.Split(bytes.TrimSuffix(data, []byte("\n")), []byte("\n"))
}

// parseFixture parses every line of a fixture.
func parseFixture(t *testing.T, name string) []StreamEvent {
	t.Helper()
	var events []StreamEvent
	for _, line := range fixtureLines(t, name) {
		ev, err := ParseStreamEvent(line)
		require.NoError(t, err)
		events = append(events, ev)
	}
	return events
}

func TestParseStreamEvent(t *testing.T) {
	t.Parallel()
	t.Run("system init", func(t *testing.T) {
		t.Parallel()
		ev := parseFixture(t, "init")[0]
		assert.Equal(t, "system", ev.Type)
		assert.Equal(t, "init", ev.Subtype)
		assert.Equal(t, fixtureSession, ev.SessionID)
		require.NotNil(t, ev.Init)
		assert.Equal(t, "claude-haiku-5-5", ev.Init.Model)
		assert.Equal(t, "/work/ws/p1", ev.Init.CWD)
		assert.Equal(t, "default", ev.Init.PermissionMode)
		assert.Equal(t, "2.1.337", ev.Init.Version)
		assert.Equal(t, []string{"Bash", "Read", "Edit", "Write", "Glob", "Grep"}, ev.Init.Tools)
		assert.Empty(t, ev.Init.MCPServers)
		assert.Nil(t, ev.Message)
		assert.Nil(t, ev.Result)
	})
	t.Run("assistant text", func(t *testing.T) {
		t.Parallel()
		ev := parseFixture(t, "assistant_text")[0]
		assert.Equal(t, "assistant", ev.Type)
		assert.Equal(t, fixtureSession, ev.SessionID)
		assert.Equal(t, &StreamMessage{Role: "assistant", Model: "claude-haiku-5-5", Blocks: []StreamBlock{{Type: "text", Text: "ok"}}}, ev.Message)
	})
	t.Run("an assistant message keeps its request's usage", func(t *testing.T) {
		t.Parallel()
		msg := parseFixture(t, "multi_request_turn")[1].Message
		require.NotNil(t, msg)
		require.NotNil(t, msg.Usage)
		assert.Equal(t, StreamUsage{InputTokens: 3, OutputTokens: 40, CacheCreationInputTokens: 7587}, *msg.Usage)
	})
	t.Run("a message without usage has none", func(t *testing.T) {
		t.Parallel()
		assert.Nil(t, parseFixture(t, "assistant_text")[0].Message.Usage)
	})
	t.Run("assistant tool use", func(t *testing.T) {
		t.Parallel()
		ev := parseFixture(t, "assistant_tool_use")[0]
		require.NotNil(t, ev.Message)
		require.Len(t, ev.Message.Blocks, 2)
		assert.Equal(t, StreamBlock{Type: "text", Text: "Running it."}, ev.Message.Blocks[0])
		tool := ev.Message.Blocks[1]
		assert.Equal(t, "tool_use", tool.Type)
		assert.Equal(t, "toolu_fake01", tool.ID)
		assert.Equal(t, "Bash", tool.Name)
		assert.JSONEq(t, `{"command":"echo first-run-one"}`, string(tool.Input))
	})
	t.Run("user tool result joins a list of text blocks", func(t *testing.T) {
		t.Parallel()
		ev := parseFixture(t, "user_tool_result")[0]
		assert.Equal(t, "user", ev.Type)
		assert.Equal(t, &StreamMessage{Role: "user", Blocks: []StreamBlock{{
			Type:      "tool_result",
			ToolUseID: "toolu_fake01",
			Content:   "first-run-one\nsecond line",
		}}}, ev.Message)
	})
	t.Run("a tool result keeps only its text parts", func(t *testing.T) {
		t.Parallel()
		line := []byte(`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t","content":[{"type":"text","text":"kept"},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"iVBORw0KGgo="}},{"type":"text","text":"also kept"}]}]}}`)
		ev, err := ParseStreamEvent(line)
		require.NoError(t, err)
		require.NotNil(t, ev.Message)
		require.Len(t, ev.Message.Blocks, 1)
		assert.Equal(t, "kept\nalso kept", ev.Message.Blocks[0].Content)
	})
	t.Run("result success", func(t *testing.T) {
		t.Parallel()
		ev := parseFixture(t, "result_success")[0]
		assert.Equal(t, "result", ev.Type)
		assert.Equal(t, "success", ev.Subtype)
		assert.Equal(t, &StreamResult{
			Subtype:        "success",
			NumTurns:       2,
			Text:           "done: hello-e1",
			StopReason:     "end_turn",
			TerminalReason: "completed",
			Usage:          StreamUsage{InputTokens: 20, OutputTokens: 10},
			CostUSD:        0.0004,
		}, ev.Result)
	})
	t.Run("result counts the permission denials", func(t *testing.T) {
		t.Parallel()
		ev := parseFixture(t, "result_denied")[0]
		require.NotNil(t, ev.Result)
		assert.Equal(t, 2, ev.Result.Denials)
		assert.Equal(t, "could not run them", ev.Result.Text)
	})
	t.Run("result 429 is a rate limit", func(t *testing.T) {
		t.Parallel()
		ev := parseFixture(t, "result_429")[0]
		require.NotNil(t, ev.Result)
		assert.True(t, ev.Result.IsError)
		assert.Equal(t, 429, ev.Result.APIErrorStatus)
		assert.Equal(t, "rate_limit_error", ev.Result.APIErrorType)
		assert.Equal(t, "api_error", ev.Result.TerminalReason)
		assert.Equal(t, "API Error: Request rejected (429) · fake", ev.Result.Text)
	})
	t.Run("result 401 after retries", func(t *testing.T) {
		t.Parallel()
		ev := parseFixture(t, "result_401")[0]
		require.NotNil(t, ev.Result)
		assert.True(t, ev.Result.IsError)
		assert.Equal(t, 401, ev.Result.APIErrorStatus)
		assert.Equal(t, "authentication_error", ev.Result.APIErrorType)
	})
	t.Run("api retry", func(t *testing.T) {
		t.Parallel()
		ev := parseFixture(t, "api_retry_401")[0]
		assert.Equal(t, "system", ev.Type)
		assert.Equal(t, "api_retry", ev.Subtype)
		assert.Equal(t, &StreamRetry{Attempt: 1, MaxRetries: 10, DelayMS: 604, Status: 401, Error: "authentication_failed"}, ev.Retry)
	})
	t.Run("permission denied", func(t *testing.T) {
		t.Parallel()
		ev := parseFixture(t, "permission_denied")[0]
		assert.Equal(t, "permission_denied", ev.Subtype)
		assert.Equal(t, &StreamDenied{
			Tool:      "Bash",
			ToolUseID: "toolu_fake02",
			Message:   "touch in '/work/ws/p1/p2.txt' needs approval. Permission was not granted.",
		}, ev.Denied)
	})
	t.Run("control request for a tool", func(t *testing.T) {
		t.Parallel()
		ev := parseFixture(t, "control_request")[0]
		assert.Equal(t, "control_request", ev.Type)
		require.NotNil(t, ev.Control)
		assert.Equal(t, "req-fake-0001", ev.Control.RequestID)
		assert.Equal(t, "can_use_tool", ev.Control.Subtype)
		assert.Equal(t, "Bash", ev.Control.Tool)
		assert.Equal(t, "/work/ws/p1/q.txt", ev.Control.BlockedPath)
		assert.Equal(t, "toolu_fake03", ev.Control.ToolUseID)
		assert.JSONEq(t, `{"command":"touch q.txt","description":"probe"}`, string(ev.Control.Input))
	})
	t.Run("not logged in", func(t *testing.T) {
		t.Parallel()
		events := parseFixture(t, "not_logged_in")
		require.Len(t, events, 2)
		require.NotNil(t, events[0].Message)
		assert.Equal(t, "authentication_failed", events[0].Message.Error)
		assert.Equal(t, "Not logged in · Please run /login", events[0].Message.Blocks[0].Text)
		require.NotNil(t, events[1].Result)
		assert.True(t, events[1].Result.IsError)
		assert.Equal(t, "Not logged in · Please run /login", events[1].Result.Text)
	})
	t.Run("keeps the line as read", func(t *testing.T) {
		t.Parallel()
		for _, name := range []string{"init", "result_success", "control_request"} {
			for _, line := range fixtureLines(t, name) {
				ev, err := ParseStreamEvent(line)
				require.NoError(t, err)
				assert.Equal(t, line, ev.Raw)
			}
		}
	})
	t.Run("Raw is a copy, not the caller's buffer", func(t *testing.T) {
		t.Parallel()
		line := []byte(`{"type":"stream_event","subtype":"x"}`)
		ev, err := ParseStreamEvent(line)
		require.NoError(t, err)
		line[2] = 'X'
		assert.JSONEq(t, `{"type":"stream_event","subtype":"x"}`, string(ev.Raw))
	})
	t.Run("an unknown type keeps only Type, Subtype and Raw", func(t *testing.T) {
		t.Parallel()
		line := []byte(`{"type":"stream_event","subtype":"x","session_id":"s","event":{}}`)
		ev, err := ParseStreamEvent(line)
		require.NoError(t, err)
		assert.Equal(t, StreamEvent{Type: "stream_event", Subtype: "x", Raw: line}, ev)
	})
	t.Run("an unknown system subtype keeps only Type, Subtype and Raw", func(t *testing.T) {
		t.Parallel()
		line := []byte(`{"type":"system","subtype":"hook_started","session_id":"s"}`)
		ev, err := ParseStreamEvent(line)
		require.NoError(t, err)
		assert.Equal(t, StreamEvent{Type: "system", Subtype: "hook_started", Raw: line}, ev)
	})
	t.Run("a tool result with a string content", func(t *testing.T) {
		t.Parallel()
		line := []byte(`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t","content":"a plain string"}]}}`)
		ev, err := ParseStreamEvent(line)
		require.NoError(t, err)
		assert.Equal(t, "a plain string", ev.Message.Blocks[0].Content)
	})
	t.Run("a user turn with string content", func(t *testing.T) {
		t.Parallel()
		line := []byte(`{"type":"user","message":{"role":"user","content":"hi"}}`)
		ev, err := ParseStreamEvent(line)
		require.NoError(t, err)
		assert.Equal(t, &StreamMessage{Role: "user", Blocks: []StreamBlock{{Type: "text", Text: "hi"}}}, ev.Message)
	})
	t.Run("a line of 7 MiB parses", func(t *testing.T) {
		t.Parallel()
		text := strings.Repeat("a", 7<<20)
		line := []byte(`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"` + text + `"}]}}`)
		ev, err := ParseStreamEvent(line)
		require.NoError(t, err)
		assert.Len(t, ev.Message.Blocks[0].Text, 7<<20)
	})
}

func TestParseStreamEvent_MessageID(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name          string
		line          string
		wantID        string
		wantSidechain bool
	}{
		{"an assistant line carries its API message id", `{"type":"assistant","message":{"id":"msg_01","role":"assistant","content":[]}}`, "msg_01", false},
		{"a line with no id has an empty one", `{"type":"assistant","message":{"role":"assistant","content":[]}}`, "", false},
		{"a null parent is the main thread", `{"type":"assistant","parent_tool_use_id":null,"message":{"id":"msg_01","role":"assistant","content":[]}}`, "msg_01", false},
		{"a parent tool use makes a subagent's message a sidechain", `{"type":"assistant","parent_tool_use_id":"toolu_9","message":{"id":"msg_02","role":"assistant","content":[]}}`, "msg_02", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ev, err := ParseStreamEvent([]byte(tt.line))
			require.NoError(t, err)
			require.NotNil(t, ev.Message)
			assert.Equal(t, tt.wantID, ev.Message.ID)
			assert.Equal(t, tt.wantSidechain, ev.Message.Sidechain)
		})
	}
}

func TestParseStreamEvent_Replay(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		line       string
		wantUUID   string
		wantReplay bool
	}{
		{"an echoed user line has its uuid and isReplay", `{"type":"user","message":{"role":"user","content":"hi"},"uuid":"aaaaaaaa-0000-4000-8000-000000000001","isReplay":true}`, "aaaaaaaa-0000-4000-8000-000000000001", true},
		{"a user line that is not an echo has no replay flag", `{"type":"user","message":{"role":"user","content":[]},"uuid":"u-2"}`, "u-2", false},
		{"a user line with neither has neither", `{"type":"user","message":{"role":"user","content":"x"}}`, "", false},
		{"an assistant line has its uuid too", `{"type":"assistant","uuid":"u-3","message":{"role":"assistant","content":[]}}`, "u-3", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ev, err := ParseStreamEvent([]byte(tt.line))
			require.NoError(t, err)
			require.NotNil(t, ev.Message)
			assert.Equal(t, tt.wantUUID, ev.Message.UUID)
			assert.Equal(t, tt.wantReplay, ev.Message.Replay)
		})
	}
}

func TestParseStreamEvent_Malformed(t *testing.T) {
	t.Parallel()
	for name, line := range map[string]string{
		"truncated":  `{"type":`,
		"not json":   `not json`,
		"empty":      ``,
		"an array":   `[1,2]`,
		"a bad type": `{"type":5}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := ParseStreamEvent([]byte(line))
			assert.Error(t, err)
		})
	}
}

func TestUserTurn(t *testing.T) {
	t.Parallel()
	t.Run("a plain message", func(t *testing.T) {
		t.Parallel()
		line := UserTurn("hi")
		assert.JSONEq(t, `{"type":"user","message":{"role":"user","content":"hi"}}`, string(line))
		assert.Equal(t, byte('\n'), line[len(line)-1])
	})
	t.Run("quotes and newlines stay one line of valid JSON", func(t *testing.T) {
		t.Parallel()
		text := "say \"hi\"\nnow \\ done"
		line := UserTurn(text)
		assert.Equal(t, byte('\n'), line[len(line)-1])
		assert.Equal(t, 1, bytes.Count(line, []byte("\n")))
		var got struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		}
		require.NoError(t, json.Unmarshal(bytes.TrimSuffix(line, []byte("\n")), &got))
		assert.Equal(t, text, got.Message.Content)
	})
}

func TestControlResponse(t *testing.T) {
	t.Parallel()
	t.Run("allow runs the tool with the input it asked for", func(t *testing.T) {
		t.Parallel()
		line := ControlResponse("req-fake-0001", true, []byte(`{"command":"touch q.txt"}`), "")
		assert.JSONEq(t, `{"type":"control_response","response":{"subtype":"success","request_id":"req-fake-0001","response":{"behavior":"allow","updatedInput":{"command":"touch q.txt"}}}}`, string(line))
		assert.Equal(t, byte('\n'), line[len(line)-1])
	})
	t.Run("allow without input sends an empty object", func(t *testing.T) {
		t.Parallel()
		line := ControlResponse("req-fake-0001", true, nil, "")
		assert.JSONEq(t, `{"type":"control_response","response":{"subtype":"success","request_id":"req-fake-0001","response":{"behavior":"allow","updatedInput":{}}}}`, string(line))
		assert.Equal(t, byte('\n'), line[len(line)-1])
	})
	t.Run("deny tells the agent why", func(t *testing.T) {
		t.Parallel()
		line := ControlResponse("req-fake-0001", false, nil, "denied by ws policy")
		assert.JSONEq(t, `{"type":"control_response","response":{"subtype":"success","request_id":"req-fake-0001","response":{"behavior":"deny","message":"denied by ws policy"}}}`, string(line))
		assert.Equal(t, byte('\n'), line[len(line)-1])
	})
}

func TestInterruptRequest(t *testing.T) {
	t.Parallel()
	line := InterruptRequest("ws-stop-1")
	assert.JSONEq(t, `{"type":"control_request","request_id":"ws-stop-1","request":{"subtype":"interrupt"}}`, string(line))
	assert.Equal(t, byte('\n'), line[len(line)-1])
	assert.Equal(t, 1, bytes.Count(line, []byte("\n")))
}
