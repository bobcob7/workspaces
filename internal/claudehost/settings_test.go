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
		s := Settings{Permissions: Permissions{Allow: DefaultAllow, Deny: DefaultDeny}, EnabledPlugins: DisabledBuiltinPlugins()}
		require.NoError(t, WriteSettings(path, s))
		got, err := os.ReadFile(path)
		require.NoError(t, err)
		want, err := os.ReadFile(filepath.Join("testdata", "settings-defaults.golden.json"))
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

func TestDefaultLists(t *testing.T) {
	t.Run("are the design's section 5.5 lists", func(t *testing.T) {
		assert.Equal(t, []string{"Bash(git *)", "Bash(go *)", "Bash(make *)", "Bash(ws machine *)", "Bash(gh *)", "Bash(jq *)", "Read", "Edit", "Write", "Glob", "Grep"}, DefaultAllow)
		assert.Equal(t, []string{"Bash(ws restart*)", "Bash(claude daemon*)", "Bash(pkill -f*)", "Bash(git push --force*)"}, DefaultDeny)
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
		got["cc-plugin-tips@builtin"] = true
		assert.False(t, DisabledBuiltinPlugins()["cc-plugin-tips@builtin"])
	})
}
