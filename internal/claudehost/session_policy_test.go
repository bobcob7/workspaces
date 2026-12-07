package claudehost

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/runner"
)

// settingsOf reads back the settings.json the session wrote.
func (r *rig) settingsOf(t *testing.T) Settings {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(r.files.Dir, settingsFile))
	require.NoError(t, err)
	var s Settings
	require.NoError(t, json.Unmarshal(raw, &s))
	return s
}

func TestSession_policy(t *testing.T) {
	t.Parallel()
	t.Run("the default policy is strict: dontAsk, prompts off, and status.json says so", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "")
		r.open(t)
		st := r.awaitStatus(t, "idle", idleWithTurns(1))
		assert.Equal(t, "strict", st.PermissionPolicy)
		starts := r.starts(t)
		require.Len(t, starts, 1)
		assert.Contains(t, starts[0], "--permission-mode")
		assert.Contains(t, starts[0], "dontAsk")
		assert.Contains(t, starts[0], "--permission-prompts")
		assert.NotContains(t, starts[0], "--permission-prompt-tool")
	})
	t.Run("an unknown policy fails the run, starts nothing and says why", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "yolo")
		s := r.session()
		require.NoError(t, s.Open(t.Context()))
		assert.False(t, s.Live())
		st := r.status(t)
		require.NotNil(t, st.Exit)
		assert.Equal(t, "failed", *st.Exit)
		require.NotNil(t, st.ExitMessage)
		assert.Contains(t, *st.ExitMessage, "policy_invalid")
		assert.Contains(t, *st.ExitMessage, "unknown policy")
		assert.Equal(t, "yolo", st.PermissionPolicy, "status.json names the unknown policy it failed on")
		assert.Empty(t, r.starts(t))
		assert.NoFileExists(t, filepath.Join(r.files.Dir, settingsFile), "no settings, so nothing could run with them")
	})
	t.Run("a policy name is not trimmed or case folded into a looser one", func(t *testing.T) {
		t.Parallel()
		for _, name := range []string{"Auto", " strict", "bypass ", "default", "manual"} {
			r := newRig(t, name)
			require.NoError(t, r.session().Open(t.Context()))
			st := r.status(t)
			require.NotNil(t, st.Exit, name)
			assert.Contains(t, *st.ExitMessage, "policy_invalid", name)
			assert.Empty(t, r.starts(t), name)
		}
	})
	t.Run("an allow rule that allows every command fails the run", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "strict")
		r.cfg.Run.Claude.Allow = []string{"Bash(*)", "Read"}
		require.NoError(t, r.session().Open(t.Context()))
		st := r.status(t)
		require.NotNil(t, st.Exit)
		assert.Contains(t, *st.ExitMessage, "allows every command")
		assert.Empty(t, r.starts(t))
	})
	t.Run("a malformed deny rule fails the run", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "strict")
		r.cfg.Run.Claude.Deny = []string{"Read(/abs/not-the-double-slash-form/**)"}
		require.NoError(t, r.session().Open(t.Context()))
		st := r.status(t)
		require.NotNil(t, st.Exit)
		assert.Contains(t, *st.ExitMessage, "// form")
		assert.Empty(t, r.starts(t))
	})
	t.Run("no config dir means no config deny rule, which fails the run", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "strict")
		r.cfg.ConfigDir = ""
		require.NoError(t, r.session().Open(t.Context()))
		st := r.status(t)
		require.NotNil(t, st.Exit)
		assert.Contains(t, *st.ExitMessage, "no ws config dir")
		assert.Empty(t, r.starts(t))
	})
	t.Run("the settings scope file tools to the workspace and deny the config dir", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "strict")
		r.cfg.Run.Claude.Allow = DefaultAllow
		require.NoError(t, os.WriteFile(filepath.Join(r.cfg.ConfigDir, "config.toml"), []byte("x"), 0o600))
		r.open(t)
		r.awaitStatus(t, "idle", idleWithTurns(1))
		s := r.settingsOf(t)
		ws := resolved(t, r.cfg.Dir)
		for _, tool := range []string{"Read", "Edit", "Write", "Glob", "Grep"} {
			assert.Contains(t, s.Permissions.Allow, tool+"(/"+ws+"/**)")
			assert.NotContains(t, s.Permissions.Allow, tool, "a bare file tool is unscoped")
		}
		cfg := resolved(t, r.cfg.ConfigDir)
		for _, tool := range []string{"Read", "Edit", "Write", "Glob", "Grep"} {
			assert.Contains(t, s.Permissions.Deny, tool+"(/"+filepath.Join(cfg, "config.toml")+")")
			assert.Contains(t, s.Permissions.Deny, tool+"(/"+resolved(t, r.files.Dir)+"/**)", "the run's state dir")
		}
		assert.NotContains(t, string(mustRead(t, filepath.Join(r.files.Dir, settingsFile))), "additionalDirectories")
	})
	t.Run("the token file named by the env is denied too", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "strict")
		tok := filepath.Join(t.TempDir(), "tok")
		require.NoError(t, os.WriteFile(tok, []byte("x"), 0o600))
		r.cfg.RunnerEnv["WS_CLAUDE_TOKEN_FILE"] = tok
		r.open(t)
		r.awaitStatus(t, "idle", idleWithTurns(1))
		assert.Contains(t, r.settingsOf(t).Permissions.Deny, "Read(/"+resolved(t, tok)+")")
	})
	t.Run("a strict child whose claude reports another mode is stopped and the run fails", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "strict")
		r.cfg.RunnerEnv["FAKECLAUDE_MODE"] = "default"
		r.open(t)
		st := r.awaitStatus(t, "failed", func(st *runner.Status) bool { return st.Exit != nil })
		assert.Equal(t, "failed", *st.Exit)
		assert.Contains(t, *st.ExitMessage, "policy_invalid")
		assert.Contains(t, *st.ExitMessage, `"default"`)
	})
	t.Run("a strict child whose claude reports dontAsk keeps running", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "strict")
		r.cfg.RunnerEnv["FAKECLAUDE_MODE"] = "dontAsk"
		r.open(t)
		st := r.awaitStatus(t, "idle", idleWithTurns(1))
		assert.Nil(t, st.Exit)
	})
	t.Run("the status names the loose policies too", func(t *testing.T) {
		t.Parallel()
		for _, name := range []string{"auto", "accept-edits", "bypass", "ask"} {
			r := newRig(t, name)
			r.open(t)
			st := r.awaitStatus(t, "idle", idleWithTurns(1))
			assert.Equal(t, name, st.PermissionPolicy)
		}
	})
}

func mustRead(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	require.NoError(t, err)
	return b
}
