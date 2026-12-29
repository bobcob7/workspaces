package fakeanthropic

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseConfig(t *testing.T) {
	t.Run("keeps the default models when the file names none", func(t *testing.T) {
		cfg, err := ParseConfig([]byte("rules: []\n"))
		require.NoError(t, err)
		assert.Equal(t, defaultModels(), cfg.Models)
	})
	t.Run("reads models, rules and faults", func(t *testing.T) {
		data := `
models: [claude-haiku-5-5]
rules:
  - name: echo
    match: "TOOL:(.+)"
    tool: Bash
    input:
      command: "{{ index .Match 1 }}"
  - name: after
    match: "(?s).*"
    after_tool: true
    text: "done: {{ .ToolResult }}"
faults:
  - model: claude-haiku-5-5
    count: 2
    effect: status
    status: 429
    type: rate_limit_error
    message: slow down
    headers:
      retry-after: "3"
    delay_ms: 5
    events: 4
`
		cfg, err := ParseConfig([]byte(data))
		require.NoError(t, err)
		assert.Equal(t, []string{"claude-haiku-5-5"}, cfg.Models)
		require.Len(t, cfg.Rules, 2)
		assert.Equal(t, Rule{Name: "echo", Match: "TOOL:(.+)", Tool: "Bash", Input: map[string]string{"command": "{{ index .Match 1 }}"}}, cfg.Rules[0])
		assert.Equal(t, Rule{Name: "after", Match: "(?s).*", AfterTool: true, Text: "done: {{ .ToolResult }}"}, cfg.Rules[1])
		assert.Equal(t, []Fault{{
			Model:   "claude-haiku-5-5",
			Count:   2,
			Effect:  "status",
			Status:  429,
			Type:    "rate_limit_error",
			Message: "slow down",
			Headers: map[string]string{"retry-after": "3"},
			DelayMS: 5,
			Events:  4,
		}}, cfg.Faults)
	})
	t.Run("rejects unknown fields", func(t *testing.T) {
		_, err := ParseConfig([]byte("models: [a]\nbogus: 1\n"))
		require.Error(t, err)
		assert.ErrorContains(t, err, "bogus")
	})
	t.Run("rejects malformed yaml", func(t *testing.T) {
		_, err := ParseConfig([]byte("models: [a\n"))
		require.Error(t, err)
	})
}

func TestDefaultConfig(t *testing.T) {
	t.Run("serves the default models with the design rules", func(t *testing.T) {
		cfg, err := DefaultConfig()
		require.NoError(t, err)
		assert.Equal(t, defaultModels(), cfg.Models)
		names := make([]string, 0, len(cfg.Rules))
		for _, r := range cfg.Rules {
			names = append(names, r.Name)
		}
		assert.Equal(t, []string{"chain-3", "chain-2", "tool-result", "tool", "write", "result", "ask", "ask-person", "reply", "default"}, names)
	})
}

func TestValidateModels(t *testing.T) {
	t.Run("requires at least one model", func(t *testing.T) {
		err := validateModels(nil)
		require.ErrorIs(t, err, errInvalidConfig)
	})
	t.Run("rejects an empty name", func(t *testing.T) {
		err := validateModels([]string{"claude-haiku-5-5", ""})
		require.ErrorIs(t, err, errInvalidConfig)
	})
	t.Run("rejects a duplicate name", func(t *testing.T) {
		err := validateModels([]string{"a", "a"})
		require.ErrorIs(t, err, errInvalidConfig)
	})
	t.Run("accepts distinct names", func(t *testing.T) {
		require.NoError(t, validateModels([]string{"a", "b"}))
	})
}
