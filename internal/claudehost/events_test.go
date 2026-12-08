package claudehost

import (
	"encoding/json/v2"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/agent"
	"github.com/bobcob7/workspaces/internal/session"
)

// canaryRedact replaces the canary wherever it appears.
func canaryRedact(s string) string {
	return strings.ReplaceAll(s, "CANARY", "[redacted]")
}

// asString returns v as a string, failing the test when it is not one.
func asString(t *testing.T, v any) string {
	t.Helper()
	s, ok := v.(string)
	require.True(t, ok, "value is %T, not a string", v)
	return s
}

// payloadMap returns ev's payload as a map.
func payloadMap(t *testing.T, ev agent.Event) map[string]any { //nolint:gocritic // hugeParam: Event is passed by value, as design section 3.4 states.
	t.Helper()
	p, ok := ev.Payload.(map[string]any)
	require.True(t, ok, "payload of %s is %T", ev.Kind, ev.Payload)
	return p
}

func TestEvents(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	t.Run("fixtures map to their kinds and fields", func(t *testing.T) {
		t.Parallel()
		cases := []struct {
			fixture string
			kinds   []string
			check   func(t *testing.T, p map[string]any)
		}{
			{"init", []string{"start"}, func(t *testing.T, p map[string]any) {
				t.Helper()
				assert.Equal(t, "claude", p["provider"])
				assert.Equal(t, false, p["resume"])
				assert.Equal(t, "claude-haiku-5-5", p["model"])
				assert.Equal(t, "11111111-2222-4333-8444-555555555555", p["conversation"])
				assert.Equal(t, []string{"Bash", "Read", "Edit", "Write", "Glob", "Grep"}, p["tools"])
				assert.Empty(t, p["mcp_servers"])
				assert.Equal(t, "default", p["permission_mode"])
				assert.Equal(t, "2.1.337", p["claude_version"])
			}},
			{"assistant_text", []string{"response"}, func(t *testing.T, p map[string]any) {
				t.Helper()
				assert.Equal(t, "ok", p["content"])
				assert.Empty(t, p["tool_calls"])
			}},
			{"assistant_tool_use", []string{"response"}, func(t *testing.T, p map[string]any) {
				t.Helper()
				assert.Equal(t, "Running it.", p["content"])
				calls, ok := p["tool_calls"].([]map[string]any)
				require.True(t, ok, "tool_calls is %T", p["tool_calls"])
				require.Len(t, calls, 1)
				assert.Equal(t, "toolu_fake01", calls[0]["id"])
				assert.Equal(t, "Bash", calls[0]["name"])
				assert.JSONEq(t, `{"command":"echo first-run-one"}`, asString(t, calls[0]["arguments"]))
			}},
			{"user_tool_result", []string{"tool_result"}, func(t *testing.T, p map[string]any) {
				t.Helper()
				assert.Equal(t, "toolu_fake01", p["id"])
				assert.Equal(t, true, p["ok"])
				assert.Equal(t, len("first-run-one\nsecond line"), p["bytes"])
				assert.Equal(t, "first-run-one\nsecond line", p["text"])
			}},
			{"permission_denied", []string{"permission_denied"}, func(t *testing.T, p map[string]any) {
				t.Helper()
				assert.Equal(t, "Bash", p["tool"])
				assert.Equal(t, "toolu_fake02", p["id"])
				assert.Contains(t, p["message"], "needs approval")
			}},
			{"control_request", []string{"approval_request"}, func(t *testing.T, p map[string]any) {
				t.Helper()
				assert.Equal(t, "req-fake-0001", p["request_id"])
				assert.Equal(t, "Bash", p["tool"])
				assert.Equal(t, "/work/ws/p1/q.txt", p["blocked_path"])
				assert.JSONEq(t, `{"command":"touch q.txt","description":"probe"}`, asString(t, p["input"]))
			}},
			{"api_retry_401", []string{"retry"}, func(t *testing.T, p map[string]any) {
				t.Helper()
				assert.Equal(t, 1, p["attempt"])
				assert.Equal(t, 10, p["max"])
				assert.Equal(t, 401, p["status"])
				assert.Equal(t, "authentication_failed", p["error"])
				assert.Equal(t, 604, p["wait_ms"])
			}},
			{"result_success", []string{"result"}, func(t *testing.T, p map[string]any) {
				t.Helper()
				assert.Equal(t, "success", p["subtype"])
				assert.Equal(t, false, p["is_error"])
				assert.Equal(t, 2, p["num_turns"])
				assert.Equal(t, "end_turn", p["stop_reason"])
				assert.Equal(t, "completed", p["terminal_reason"])
				assert.Equal(t, 0, p["denials"])
				assert.Equal(t, "done: hello-e1", p["text"])
				assert.InDelta(t, 0.0004, p["cost_usd"], 1e-12)
				assert.Equal(t, map[string]any{
					"input_tokens": 20, "output_tokens": 10,
					"cache_creation_input_tokens": 0, "cache_read_input_tokens": 0,
				}, p["usage"])
			}},
			{"result_denied", []string{"result"}, func(t *testing.T, p map[string]any) {
				t.Helper()
				assert.Equal(t, 2, p["denials"])
			}},
			{"result_429", []string{"result"}, func(t *testing.T, p map[string]any) {
				t.Helper()
				assert.Equal(t, true, p["is_error"])
				assert.Equal(t, 429, p["api_error_status"])
				assert.Equal(t, "rate_limit_error", p["api_error_type"])
			}},
			{"not_logged_in", []string{"response", "result"}, func(t *testing.T, p map[string]any) {
				t.Helper()
				assert.Equal(t, "Not logged in · Please run /login", p["text"])
				assert.Equal(t, true, p["is_error"])
			}},
		}
		for _, tc := range cases {
			t.Run(tc.fixture, func(t *testing.T) {
				t.Parallel()
				var got []agent.Event
				for _, ev := range fixture(t, tc.fixture) {
					got = append(got, Events(ev, 7, now, canaryRedact)...)
				}
				var kinds []string
				for _, ev := range got {
					kinds = append(kinds, ev.Kind)
					assert.True(t, ev.Time.Equal(now))
					assert.Equal(t, 7, ev.Step)
				}
				require.Equal(t, tc.kinds, kinds)
				tc.check(t, payloadMap(t, got[len(got)-1]))
			})
		}
	})
	t.Run("an unknown line maps to no event", func(t *testing.T) {
		t.Parallel()
		ev := parseLine(t, `{"type":"rate_limit_event","session_id":"x"}`)
		assert.Empty(t, Events(ev, 0, now, canaryRedact))
	})
	t.Run("redaction", func(t *testing.T) {
		t.Parallel()
		lines := []string{
			`{"type":"system","subtype":"init","session_id":"CANARY-sess","cwd":"/CANARY","model":"m","tools":["CANARY"],"mcp_servers":[],"permissionMode":"default","claude_code_version":"CANARY"}`,
			`{"type":"assistant","session_id":"s","message":{"role":"assistant","content":[{"type":"text","text":"CANARY text"},{"type":"tool_use","id":"CANARY-id","name":"Bash","input":{"command":"CANARY"}}]}}`,
			`{"type":"user","session_id":"s","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"CANARY-tu","is_error":false,"content":"CANARY out"}]}}`,
			`{"type":"system","subtype":"permission_denied","session_id":"s","tool_name":"Bash","tool_use_id":"CANARY-d","message":"CANARY msg"}`,
			`{"type":"control_request","request_id":"CANARY-req","request":{"subtype":"can_use_tool","tool_name":"Bash","input":{"command":"CANARY"},"blocked_path":"/CANARY","tool_use_id":"t"}}`,
			`{"type":"system","subtype":"api_retry","session_id":"s","attempt":1,"max_retries":10,"retry_delay_ms":1,"error_status":401,"error":"CANARY"}`,
			`{"type":"result","subtype":"success","is_error":true,"num_turns":1,"result":"CANARY result","session_id":"s","stop_reason":"CANARY","terminal_reason":"api_error","api_error_status":429,"api_error_type":"CANARY","usage":{},"total_cost_usd":0,"permission_denials":[]}`,
		}
		var got []agent.Event
		for i, line := range lines {
			got = append(got, Events(parseLine(t, line), i, now, canaryRedact)...)
		}
		got = append(got,
			UserEvent("CANARY prompt", 0, now, canaryRedact),
			ExitEvent("failed", 1, "CANARY message", 0, now, canaryRedact),
		)
		require.NotEmpty(t, got)
		for _, ev := range got {
			raw, err := json.Marshal(ev.Payload)
			require.NoError(t, err)
			assert.NotContains(t, string(raw), "CANARY", "kind %s", ev.Kind)
		}
	})
	t.Run("truncation", func(t *testing.T) {
		t.Parallel()
		t.Run("a long result text is cut at 2 KiB", func(t *testing.T) {
			t.Parallel()
			long := strings.Repeat("a", 3000)
			ev := parseLine(t, `{"type":"result","subtype":"success","is_error":false,"result":"`+long+`","usage":{}}`)
			got := Events(ev, 1, now, canaryRedact)
			require.Len(t, got, 1)
			text := asString(t, payloadMap(t, got[0])["text"])
			assert.Len(t, text, 2048)
		})
		t.Run("a long assistant content is cut at 8 KiB", func(t *testing.T) {
			t.Parallel()
			long := strings.Repeat("b", 9000)
			ev := parseLine(t, `{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"`+long+`"}]}}`)
			got := Events(ev, 0, now, canaryRedact)
			require.Len(t, got, 1)
			assert.Len(t, asString(t, payloadMap(t, got[0])["content"]), 8192)
		})
		t.Run("a cut never splits a rune", func(t *testing.T) {
			t.Parallel()
			long := "a" + strings.Repeat("é", 2000)
			got := UserEvent(long, 0, now, canaryRedact)
			text := asString(t, payloadMap(t, got)["text"])
			assert.True(t, utf8.ValidString(text))
			assert.LessOrEqual(t, len(text), 2048)
		})
		t.Run("a short text is kept whole", func(t *testing.T) {
			t.Parallel()
			got := UserEvent("hello", 3, now, canaryRedact)
			assert.Equal(t, "user", got.Kind)
			assert.Equal(t, 3, got.Step)
			assert.Equal(t, "hello", payloadMap(t, got)["text"])
		})
	})
}

func TestUserEvent(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	t.Run("a user turn carries its text, step and time", func(t *testing.T) {
		t.Parallel()
		ev := UserEvent("hello", 3, now, canaryRedact)
		assert.Equal(t, "user", ev.Kind)
		assert.Equal(t, 3, ev.Step)
		assert.True(t, ev.Time.Equal(now))
		assert.Equal(t, map[string]any{"text": "hello"}, payloadMap(t, ev))
	})
	t.Run("the text is redacted", func(t *testing.T) {
		t.Parallel()
		ev := UserEvent("say CANARY", 0, now, canaryRedact)
		assert.Equal(t, map[string]any{"text": "say [redacted]"}, payloadMap(t, ev))
	})
	t.Run("a nil redactor keeps the text as it is", func(t *testing.T) {
		t.Parallel()
		ev := UserEvent("say CANARY", 0, now, nil)
		assert.Equal(t, map[string]any{"text": "say CANARY"}, payloadMap(t, ev))
	})
}

func TestApprovalEvent(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	t.Run("a policy answer records by policy", func(t *testing.T) {
		t.Parallel()
		ev := ApprovalEvent("req-1", true, "policy", 2, now)
		assert.Equal(t, "approval", ev.Kind)
		assert.Equal(t, 2, ev.Step)
		assert.Equal(t, map[string]any{"request_id": "req-1", "allow": true, "by": "policy"}, payloadMap(t, ev))
	})
	t.Run("a person's answer records by person", func(t *testing.T) {
		t.Parallel()
		ev := ApprovalEvent("req-2", false, "person", 2, now)
		assert.Equal(t, map[string]any{"request_id": "req-2", "allow": false, "by": "person"}, payloadMap(t, ev))
	})
	t.Run("a timeout records by timeout", func(t *testing.T) {
		t.Parallel()
		ev := ApprovalEvent("req-3", false, "timeout", 2, now)
		assert.Equal(t, map[string]any{"request_id": "req-3", "allow": false, "by": "timeout"}, payloadMap(t, ev))
	})
}

func TestExitEvent(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	t.Run("the reason, code and message are kept", func(t *testing.T) {
		t.Parallel()
		ev := ExitEvent("crashed", -9, "killed", 4, now, canaryRedact)
		assert.Equal(t, "exit", ev.Kind)
		assert.Equal(t, 4, ev.Step)
		assert.Equal(t, map[string]any{"reason": "crashed", "code": -9, "message": "killed"}, payloadMap(t, ev))
	})
	t.Run("the message is redacted", func(t *testing.T) {
		t.Parallel()
		ev := ExitEvent("failed", 1, "CANARY", 0, now, canaryRedact)
		assert.Equal(t, "[redacted]", payloadMap(t, ev)["message"])
	})
}

func TestRestartEvent(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	t.Run("the restart count and reason are kept", func(t *testing.T) {
		t.Parallel()
		ev := RestartEvent(2, "supervisor", 5, now)
		assert.Equal(t, "restart", ev.Kind)
		assert.Equal(t, 5, ev.Step)
		assert.True(t, ev.Time.Equal(now))
		assert.Equal(t, map[string]any{"restarts": 2, "reason": "supervisor"}, payloadMap(t, ev))
	})
}

func TestBlockedEvent(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	t.Run("the state and detail are kept", func(t *testing.T) {
		t.Parallel()
		ev := BlockedEvent(session.StateSignedOut, "authentication_failed", 1, now)
		assert.Equal(t, "blocked", ev.Kind)
		assert.Equal(t, 1, ev.Step)
		assert.Equal(t, map[string]any{"state": "signed_out", "detail": "authentication_failed"}, payloadMap(t, ev))
	})
}

func TestInterruptedEvent(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	since := time.Date(2026, 12, 6, 11, 0, 0, 0, time.UTC)
	t.Run("the step, since and reason are kept", func(t *testing.T) {
		t.Parallel()
		ev := InterruptedEvent(3, since, "daemon_restart", now)
		assert.Equal(t, "interrupted", ev.Kind)
		assert.Equal(t, 3, ev.Step)
		assert.True(t, ev.Time.Equal(now))
		assert.Equal(t, map[string]any{"since": "2026-12-06T11:00:00Z", "reason": "daemon_restart"}, payloadMap(t, ev))
	})
}

func TestMapper_usage(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	usages := func(events []agent.Event) []map[string]any {
		var out []map[string]any
		for _, e := range events {
			if e.Kind == agent.KindUsage {
				out = append(out, payloadMap(t, e))
			}
		}
		return out
	}
	t.Run("a four-request turn yields exactly four usage events", func(t *testing.T) {
		t.Parallel()
		var m Mapper
		var got []agent.Event
		for _, ev := range fixture(t, "multi_request_turn") {
			got = append(got, m.Events(ev, 0, now, nil)...)
		}
		u := usages(got)
		require.Len(t, u, 4)
		var sums []int
		for _, p := range u {
			sums = append(sums, tokens(t, p, "input_tokens")+tokens(t, p, "cache_creation_input_tokens")+tokens(t, p, "cache_read_input_tokens"))
			assert.Equal(t, "claude-haiku-5-5", p["model"])
		}
		assert.Equal(t, []int{7590, 7719, 8374, 8626}, sums)
	})
	t.Run("lines that repeat a message id do not repeat the usage", func(t *testing.T) {
		t.Parallel()
		var m Mapper
		var got []agent.Event
		for _, ev := range fixture(t, "real_chain_turn") {
			got = append(got, m.Events(ev, 0, now, nil)...)
		}
		u := usages(got)
		require.Len(t, u, 3)
		assert.Equal(t, "msg_fake_1", u[0]["request"])
		assert.Equal(t, "msg_fake_2", u[1]["request"])
		assert.Equal(t, "msg_fake_3", u[2]["request"])
		assert.Equal(t, 13198, u[0]["cache_creation_input_tokens"])
		assert.Equal(t, 13201, u[1]["cache_read_input_tokens"])
	})
	t.Run("the same id after a result is a new request", func(t *testing.T) {
		t.Parallel()
		var m Mapper
		line := `{"type":"assistant","message":{"id":"msg_a","role":"assistant","model":"m","content":[],"usage":{"input_tokens":3,"output_tokens":1}}}`
		res := `{"type":"result","subtype":"success","is_error":false,"result":"ok","usage":{}}`
		var got []agent.Event
		for _, l := range []string{line, line, res, line} {
			got = append(got, m.Events(parseLine(t, l), 0, now, nil)...)
		}
		assert.Len(t, usages(got), 2)
	})
	t.Run("a line with no tokens has no usage event", func(t *testing.T) {
		t.Parallel()
		var m Mapper
		got := m.Events(parseLine(t, `{"type":"assistant","message":{"id":"msg_a","role":"assistant","content":[{"type":"text","text":"x"}]}}`), 0, now, nil)
		assert.Empty(t, usages(got))
		got = m.Events(parseLine(t, `{"type":"assistant","message":{"id":"msg_a","role":"assistant","content":[],"usage":{}}}`), 0, now, nil)
		assert.Empty(t, usages(got))
	})
	t.Run("a non-assistant line carrying usage has no usage event", func(t *testing.T) {
		t.Parallel()
		var m Mapper
		got := m.Events(parseLine(t, `{"type":"user","message":{"id":"msg_u","role":"user","content":[{"type":"text","text":"x"}],"usage":{"input_tokens":5,"output_tokens":2}}}`), 0, now, nil)
		assert.Empty(t, usages(got))
	})
	t.Run("the request id is redacted", func(t *testing.T) {
		t.Parallel()
		var m Mapper
		got := m.Events(parseLine(t, `{"type":"assistant","message":{"id":"CANARY-id","role":"assistant","model":"CANARY","content":[],"usage":{"input_tokens":3}}}`), 0, now, canaryRedact)
		u := usages(got)
		require.Len(t, u, 1)
		assert.Equal(t, "[redacted]-id", u[0]["request"])
		assert.Equal(t, "[redacted]", u[0]["model"])
	})
	t.Run("the package function maps one line on its own", func(t *testing.T) {
		t.Parallel()
		got := Events(parseLine(t, `{"type":"assistant","message":{"id":"msg_a","role":"assistant","content":[],"usage":{"input_tokens":3}}}`), 0, now, nil)
		assert.Len(t, usages(got), 1)
	})
}

// tokens returns p[key] as an int, failing the test when it is not one.
func tokens(t *testing.T, p map[string]any, key string) int {
	t.Helper()
	n, ok := p[key].(int)
	require.True(t, ok, "%s is %T, not an int", key, p[key])
	return n
}
