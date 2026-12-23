package claudehost

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWriteSettings(t *testing.T) {
	t.Run("writes the default profile exactly as the golden file, mode 0600", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "state", "w1", "runner", "settings.json")
		ws, cfg := "/golden/cfg/workspaces/ws-1", "/golden/cfg"
		s := Settings{Permissions: Permissions{
			Allow: ScopeFileAllow(DefaultAllow, ws),
			Deny:  slicesConcat(DefaultDeny, ConfigDenyRules(ws, cfg, cfg+"/config.toml", cfg+"/secrets.env", cfg+"/state")),
		}, EnabledPlugins: DisabledBuiltinPlugins()}
		require.NoError(t, WriteSettings(path, s))
		got, err := os.ReadFile(path)
		require.NoError(t, err)
		want, err := os.ReadFile(filepath.Join("testdata", "settings-strict.golden.json"))
		require.NoError(t, err)
		assert.Equal(t, string(want), string(got))
		info, err := os.Stat(path)
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	})
	t.Run("creates the directory with mode 0700", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "new", "settings.json")
		require.NoError(t, WriteSettings(path, Settings{}))
		info, err := os.Stat(filepath.Dir(path))
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o700), info.Mode().Perm())
	})
	t.Run("replaces an existing file", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "settings.json")
		require.NoError(t, WriteSettings(path, Settings{AutoMemoryEnabled: true}))
		require.NoError(t, WriteSettings(path, Settings{AutoMemoryEnabled: false}))
		got, err := os.ReadFile(path)
		require.NoError(t, err)
		assert.Contains(t, string(got), `"autoMemoryEnabled": false`)
	})
	t.Run("a directory that cannot be created is an error", func(t *testing.T) {
		t.Parallel()
		blocker := filepath.Join(t.TempDir(), "file")
		require.NoError(t, os.WriteFile(blocker, nil, 0o600))
		err := WriteSettings(filepath.Join(blocker, "settings.json"), Settings{})
		assert.Error(t, err)
	})
}

func TestDisabledBuiltinPlugins(t *testing.T) {
	t.Parallel()
	got := DisabledBuiltinPlugins()
	t.Run("turns every optional built-in plugin off by its @builtin name", func(t *testing.T) {
		t.Parallel()
		for _, name := range []string{"cc-plugin-agents-md", "cc-plugin-telemetry", "cc-plugin-privacy", "cc-plugin-plugin-authoring", "cc-plugin-easel", "cc-plugin-verbs"} {
			enabled, ok := got[name+"@builtin"]
			assert.True(t, ok, name)
			assert.False(t, enabled, name)
		}
	})
	t.Run("leaves the organization's security plugins alone", func(t *testing.T) {
		t.Parallel()
		assert.NotContains(t, got, "cc-plugin-sec-default@builtin")
		assert.NotContains(t, got, "cc-plugin-hipaa-default@builtin")
	})
	t.Run("returns a copy the caller may change", func(t *testing.T) {
		t.Parallel()
		mine := DisabledBuiltinPlugins() // got is shared with the parallel subtests
		mine["cc-plugin-tips@builtin"] = true
		assert.False(t, DisabledBuiltinPlugins()["cc-plugin-tips@builtin"])
	})
}

// TestDefaultDeny_person pins the rule that keeps a headless child from
// speaking as the person: ws message refuses inside an agent's workspace, and
// the strict policy denies it too (design §4.5).
func TestDefaultDeny_person(t *testing.T) {
	t.Parallel()
	assert.Contains(t, DefaultDeny, "Bash(ws message *)")
}

func TestDefaultDeny_spawnAndPush(t *testing.T) {
	t.Parallel()
	for _, rule := range []string{
		"Bash(ws machine spawn * --permission-mode*)", "Bash(ws machine spawn * --dangerously*)",
		"Bash(ws machine spawn * --allow-dangerously*)", "Bash(ws machine spawn * --permission-prompt-tool*)",
		"Bash(ws machine spawn * --add-dir*)",
		"Bash(git push * +*)", "Bash(git push * -*f*)", "Bash(git push * --delete*)", "Bash(git push * -d *)",
		"Bash(git push * --mirror*)", "Bash(git push * --prune*)", "Bash(git push * :**)",
		"Bash(go * --exec*)", "Bash(go * --toolexec*)", "Bash(go * --overlay*)", "Bash(go * -vettool*)",
		"Bash(go * --vettool*)", "Bash(go * -o*)", "Bash(go * --o=*)",
		"Bash(git push * --repo*)", "Bash(ws machine spawn * --plugin-dir*)", "Bash(ws machine spawn * --agents*)",
		"Bash(go * -C*)", "Bash(go * --C*)",
	} {
		assert.Contains(t, DefaultDeny, rule)
	}
	for _, name := range []string{"coverprofile", "cpuprofile", "memprofile", "blockprofile", "mutexprofile", "trace", "modfile"} {
		rule := "Bash(go * -" + name + "*)"
		assert.Contains(t, DefaultDeny, rule)
		rule = "Bash(go * --" + name + "*)"
		assert.Contains(t, DefaultDeny, rule)
	}
	for _, rule := range []string{} {
		assert.Contains(t, DefaultDeny, rule)
	}
}
