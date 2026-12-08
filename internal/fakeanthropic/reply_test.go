package fakeanthropic

import (
	"encoding/json/v2"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func turnOf(t *testing.T, messages string) turn {
	t.Helper()
	var msgs []message
	require.NoError(t, json.Unmarshal([]byte(messages), &msgs))
	return lastTurn(msgs)
}

func respondTo(t *testing.T, rules []Rule, messages string) reply {
	t.Helper()
	compiled, err := compileRules(rules)
	require.NoError(t, err)
	rep, err := respond(compiled, turnOf(t, messages))
	require.NoError(t, err)
	return rep
}

func defaultRules(t *testing.T) []Rule {
	t.Helper()
	cfg, err := DefaultConfig()
	require.NoError(t, err)
	return cfg.Rules
}

func TestLastTurn(t *testing.T) {
	t.Run("skips a trailing system message", func(t *testing.T) {
		got := turnOf(t, `[{"role":"user","content":"TOOL:echo hi"},{"role":"system","content":"environment"}]`)
		assert.Equal(t, turn{last: "TOOL:echo hi"}, got)
	})
	t.Run("reads the tool_result of the last user message", func(t *testing.T) {
		got := turnOf(t, `[
			{"role":"user","content":"TOOL:echo hi"},
			{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"echo hi"}}]},
			{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"hi"}]},
			{"role":"system","content":"environment"}]`)
		assert.Equal(t, turn{last: "hi", toolResult: "hi", hasToolResult: true}, got)
	})
	t.Run("joins text blocks of a tool_result", func(t *testing.T) {
		got := turnOf(t, `[{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":[{"type":"text","text":"a"},{"type":"text","text":"b"}]}]}]`)
		assert.Equal(t, turn{last: "a\nb", toolResult: "a\nb", hasToolResult: true}, got)
	})
	t.Run("reads text blocks and ignores other blocks", func(t *testing.T) {
		got := turnOf(t, `[{"role":"user","content":[{"type":"text","text":"one"},{"type":"image","source":{}}]}]`)
		assert.Equal(t, turn{last: "one"}, got)
	})
	t.Run("is empty without a user message", func(t *testing.T) {
		got := turnOf(t, `[{"role":"system","content":"environment"}]`)
		assert.Equal(t, turn{}, got)
	})
}

func TestRespond(t *testing.T) {
	t.Run("calls Bash for a TOOL: prompt", func(t *testing.T) {
		rep := respondTo(t, defaultRules(t), `[{"role":"user","content":"TOOL:echo hi"}]`)
		assert.Equal(t, reply{tool: "Bash", input: map[string]string{"command": "echo hi"}}, rep)
	})
	t.Run("writes a file for a WRITE: prompt", func(t *testing.T) {
		rep := respondTo(t, defaultRules(t), `[{"role":"user","content":"WRITE:out.txt"}]`)
		assert.Equal(t, reply{tool: "Write", input: map[string]string{"file_path": "out.txt", "content": "x\n"}}, rep)
	})
	t.Run("runs a RESULT: verdict through ws machine result", func(t *testing.T) {
		rep := respondTo(t, defaultRules(t), `[{"role":"user","content":"RESULT:PASS"}]`)
		assert.Equal(t, reply{tool: "Bash", input: map[string]string{"command": "printf done | ws machine result PASS --file -"}}, rep)
	})
	t.Run("asks the parent for an ASK: prompt", func(t *testing.T) {
		rep := respondTo(t, defaultRules(t), `[{"role":"user","content":"ASK:may I use sqlite?"}]`)
		assert.Equal(t, reply{tool: "Bash", input: map[string]string{"command": `ws machine ask parent --wait 30s "may I use sqlite?"`}}, rep)
	})
	t.Run("replies to a message for a REPLY: prompt", func(t *testing.T) {
		rep := respondTo(t, defaultRules(t), `[{"role":"user","content":"REPLY:m-01JF8Z yes, go on"}]`)
		assert.Equal(t, reply{tool: "Bash", input: map[string]string{"command": `ws machine reply m-01JF8Z "yes, go on"`}}, rep)
	})
	t.Run("answers done with the tool result after a tool call", func(t *testing.T) {
		rep := respondTo(t, defaultRules(t), `[
			{"role":"user","content":"TOOL:echo hi"},
			{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"hi"}]}]`)
		assert.Equal(t, reply{text: "done: hi"}, rep)
	})
	t.Run("truncates the tool result to 200 characters", func(t *testing.T) {
		long := strings.Repeat("a", 300)
		rep := respondTo(t, defaultRules(t), `[{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"`+long+`"}]}]`)
		assert.Equal(t, reply{text: "done: " + strings.Repeat("a", 200)}, rep)
	})
	t.Run("does not apply an after_tool rule to a plain prompt", func(t *testing.T) {
		rep := respondTo(t, defaultRules(t), `[{"role":"user","content":"hello"}]`)
		assert.Equal(t, reply{text: "ok"}, rep)
	})
	t.Run("uses the first matching rule", func(t *testing.T) {
		rules := []Rule{{Name: "a", Match: "a", Text: "first"}, {Name: "b", Match: "a", Text: "second"}}
		rep := respondTo(t, rules, `[{"role":"user","content":"a"}]`)
		assert.Equal(t, reply{text: "first"}, rep)
	})
	t.Run("fills templates from the submatches", func(t *testing.T) {
		rules := []Rule{{Name: "say", Match: `say (\w+)`, Text: "{{ index .Match 1 }}!"}}
		rep := respondTo(t, rules, `[{"role":"user","content":"say hi"}]`)
		assert.Equal(t, reply{text: "hi!"}, rep)
	})
	t.Run("falls back to ok when no rule matches", func(t *testing.T) {
		rules := []Rule{{Name: "zzz", Match: "zzz", Text: "x"}}
		rep := respondTo(t, rules, `[{"role":"user","content":"hello"}]`)
		assert.Equal(t, reply{text: "ok"}, rep)
	})
	t.Run("uses the last user message, not a trailing system one", func(t *testing.T) {
		rep := respondTo(t, defaultRules(t), `[{"role":"user","content":"TOOL:ls"},{"role":"system","content":"hello"}]`)
		assert.Equal(t, reply{tool: "Bash", input: map[string]string{"command": "ls"}}, rep)
	})
	t.Run("fails when a template uses a missing field", func(t *testing.T) {
		compiled, err := compileRules([]Rule{{Name: "bad", Match: "", Text: "{{ .Nope }}"}})
		require.NoError(t, err)
		_, err = respond(compiled, turn{last: "x"})
		require.Error(t, err)
	})
}

func TestCompileRules(t *testing.T) {
	t.Run("rejects an invalid pattern", func(t *testing.T) {
		_, err := compileRules([]Rule{{Name: "r", Match: "(", Text: "x"}})
		require.Error(t, err)
	})
	t.Run("rejects a rule with both text and tool", func(t *testing.T) {
		_, err := compileRules([]Rule{{Name: "r", Match: "", Text: "x", Tool: "Bash"}})
		require.ErrorIs(t, err, errInvalidConfig)
	})
	t.Run("rejects a rule with neither text nor tool", func(t *testing.T) {
		_, err := compileRules([]Rule{{Name: "r", Match: ""}})
		require.ErrorIs(t, err, errInvalidConfig)
	})
	t.Run("rejects input without a tool", func(t *testing.T) {
		_, err := compileRules([]Rule{{Name: "r", Match: "", Text: "x", Input: map[string]string{"a": "b"}}})
		require.ErrorIs(t, err, errInvalidConfig)
	})
	t.Run("rejects an unparsable template", func(t *testing.T) {
		_, err := compileRules([]Rule{{Name: "r", Match: "", Text: "{{ .x"}})
		require.Error(t, err)
	})
	t.Run("rejects an unparsable input template", func(t *testing.T) {
		_, err := compileRules([]Rule{{Name: "r", Match: "", Tool: "Bash", Input: map[string]string{"command": "{{"}}})
		require.Error(t, err)
	})
}

func TestPrefaceRule(t *testing.T) {
	t.Run("a rule's preface renders with the tool_use", func(t *testing.T) {
		rules, err := compileRules([]Rule{{Name: "p", Match: "GO:(.+)", Preface: "about to {{ index .Match 1 }}", Tool: "Bash", Input: map[string]string{"command": "{{ index .Match 1 }}"}}})
		require.NoError(t, err)
		rep, err := respond(rules, turn{last: "GO:ls"})
		require.NoError(t, err)
		assert.Equal(t, reply{preface: "about to ls", tool: "Bash", input: map[string]string{"command": "ls"}}, rep)
	})
	t.Run("a preface without a tool is invalid", func(t *testing.T) {
		_, err := compileRules([]Rule{{Name: "p", Match: ".", Text: "x", Preface: "y"}})
		require.ErrorIs(t, err, errInvalidConfig)
	})
}
