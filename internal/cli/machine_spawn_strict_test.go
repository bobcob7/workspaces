package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/runner"
)

func TestWideningArg(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"none", []string{"fix it", "--model", "haiku"}, ""},
		{"permission mode", []string{"p", "--permission-mode", "bypassPermissions"}, "--permission-mode"},
		{"permission mode with =", []string{"p", "--permission-mode=auto"}, "--permission-mode"},
		{"dangerously skip", []string{"p", "--dangerously-skip-permissions"}, "--dangerously-skip-permissions"},
		{"allow dangerously skip", []string{"p", "--allow-dangerously-skip-permissions"}, "--allow-dangerously-skip-permissions"},
		{"prompt tool", []string{"p", "--permission-prompt-tool", "x"}, "--permission-prompt-tool"},
		{"add dir", []string{"p", "--add-dir", "/"}, "--add-dir"},
		{"settings", []string{"p", "--settings=x.json"}, "--settings"},
		{"setting sources", []string{"p", "--setting-sources", "user"}, "--setting-sources"},
		{"allowed tools", []string{"p", "--allowedTools", "Bash"}, "--allowedTools"},
		{"allowed tools kebab", []string{"p", "--allowed-tools=Bash"}, "--allowed-tools"},
		{"mcp config", []string{"p", "--mcp-config", "x"}, "--mcp-config"},
		{"plugin dir", []string{"p", "--plugin-dir", "x"}, "--plugin-dir"},
		{"agents", []string{"p", "--agents={}"}, "--agents"},
		{"after -- is a prompt, not a flag", []string{"p", "--", "--add-dir"}, ""},
		{"a similar flag is not matched", []string{"p", "--model", "--add-directory-x"}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, wideningArg(tt.args))
		})
	}
}

func TestApp_checkStrictSpawn(t *testing.T) {
	wide := []string{"p", "--permission-mode", "bypassPermissions"}
	tests := []struct {
		name    string
		run     *runner.Run
		args    []string
		wantErr bool
	}{
		{"strict headless caller, widening flag", &runner.Run{Kind: runner.KindClaudeHeadless, Claude: &runner.ClaudeRun{Policy: "strict"}}, wide, true},
		{"the default policy is strict", &runner.Run{Kind: runner.KindClaudeHeadless, Claude: &runner.ClaudeRun{}}, wide, true},
		{"strict headless caller, harmless args", &runner.Run{Kind: runner.KindClaudeHeadless, Claude: &runner.ClaudeRun{}}, []string{"p", "--model", "haiku"}, false},
		{"bypass caller may widen", &runner.Run{Kind: runner.KindClaudeHeadless, Claude: &runner.ClaudeRun{Policy: "bypass"}}, wide, false},
		{"a headless caller with no claude block is strict", &runner.Run{Kind: runner.KindClaudeHeadless}, wide, true},
		{"a ws runner caller is not restricted", &runner.Run{}, wide, false},
		{"a caller without a run is not restricted", nil, wide, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newRunnerEnv(t, headlessToml)
			if tt.run != nil {
				require.NoError(t, runner.FilesFor(e.app.paths.State, "plan").WriteRun(tt.run))
			}
			err := e.app.checkStrictSpawn("plan", tt.args)
			if tt.wantErr {
				require.Error(t, err)
				assert.Contains(t, err.Error(), "--permission-mode")
				return
			}
			assert.NoError(t, err)
		})
	}
}

func TestApp_runMachineSpawn_strictCaller(t *testing.T) {
	e := newRunnerEnv(t, headlessToml)
	require.NoError(t, runner.FilesFor(e.app.paths.State, "plan").WriteRun(&runner.Run{Kind: runner.KindClaudeHeadless, Claude: &runner.ClaudeRun{}}))
	code := e.app.execute(t.Context(), e.app.newRootCmd(), []string{"machine", "spawn", "--runner", "claude", "--claude-config-dir", "shared", "--", "fix it", "--permission-mode", "bypassPermissions"})
	assert.Equal(t, exitUsage, code, e.stderr.String())
	assert.Empty(t, e.store.CreateCalls())
}
