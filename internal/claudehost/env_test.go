package claudehost

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestChildEnv(t *testing.T) {
	t.Run("drops secrets and the token file but keeps the two auth names", func(t *testing.T) {
		host := map[string]string{
			"PATH":                    "/bin",
			"OTHER":                   "1",
			"WS_RUNNER_SECRET_NAMES":  "DB_PASSWORD, ANTHROPIC_API_KEY ,CLAUDE_CODE_OAUTH_TOKEN,",
			"DB_PASSWORD":             "s3cret",
			"ANTHROPIC_API_KEY":       "k",
			"CLAUDE_CODE_OAUTH_TOKEN": "t",
			"WS_CLAUDE_TOKEN_FILE":    "/cfg/tok",
		}
		got := ChildEnv(host, Resolved{Source: SourceEnv}, "/cfg/claude", "ws1")
		assert.Equal(t, []string{
			"ANTHROPIC_API_KEY=k",
			"CLAUDE_CODE_OAUTH_TOKEN=t",
			"CLAUDE_CONFIG_DIR=/cfg/claude",
			"OTHER=1",
			"PATH=/bin",
			"WS_AGENT_WORKSPACE=ws1",
			"WS_RUNNER=claude-headless",
			"WS_WORKSPACE=ws1",
		}, got)
	})
	t.Run("a token read from a file is added under its name", func(t *testing.T) {
		got := ChildEnv(map[string]string{"PATH": "/bin"}, Resolved{Source: SourceFile, Name: "CLAUDE_CODE_OAUTH_TOKEN", Value: "tok"}, "", "ws2")
		assert.Equal(t, []string{
			"CLAUDE_CODE_OAUTH_TOKEN=tok",
			"PATH=/bin",
			"WS_AGENT_WORKSPACE=ws2",
			"WS_RUNNER=claude-headless",
			"WS_WORKSPACE=ws2",
		}, got)
	})
	t.Run("CLAUDE_CONFIG_DIR is set only when non-empty", func(t *testing.T) {
		got := ChildEnv(map[string]string{}, Resolved{Source: SourceCLILogin}, "", "ws3")
		assert.NotContains(t, got, "CLAUDE_CONFIG_DIR=")
		assert.Contains(t, got, "WS_WORKSPACE=ws3")
	})
	t.Run("WS_AGENT_WORKSPACE is the id only, whatever the daemon's env held", func(t *testing.T) {
		got := ChildEnv(map[string]string{"WS_AGENT_WORKSPACE": "forged", "WS_WORKSPACE": "/some/path"}, Resolved{Source: SourceCLILogin}, "", "ws4")
		assert.Contains(t, got, "WS_AGENT_WORKSPACE=ws4")
		assert.NotContains(t, got, "WS_AGENT_WORKSPACE=forged")
	})
}
