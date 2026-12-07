//go:build e2e

package claude_test

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/claude"
	"github.com/bobcob7/workspaces/internal/claudehost"
)

// The plugins probe (plugins-research.md): a fake plugin is installed in the
// config dir, and the init event says which plugins a headless claude loaded.

// sessionID returns a fresh session id for the n-th run: claude refuses to
// reuse one in the same config dir.
func sessionID(n int) string { return fmt.Sprintf("6f1f2c1e-5b0a-4a52-9d52-0a7d8d8c%04d", n) }

// installFakePlugin installs plugin fakeplug@fakemk, from a local marketplace
// under root, into the Claude config dir configDir. It needs no network.
func installFakePlugin(t *testing.T, bin, root, configDir string) {
	t.Helper()
	files := map[string]string{
		"mk/.claude-plugin/marketplace.json":     `{"name":"fakemk","owner":{"name":"t"},"plugins":[{"name":"fakeplug","source":"./fakeplug","description":"fake"}]}`,
		"mk/fakeplug/.claude-plugin/plugin.json": `{"name":"fakeplug","version":"1.0.0","description":"fake plugin"}`,
		"mk/fakeplug/skills/fakeskill/SKILL.md":  "---\nname: fakeskill\ndescription: FAKEPLUG_SKILL_MARK\n---\nbody\n",
	}
	for name, body := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(body), 0o600))
	}
	env := []string{"HOME=" + os.Getenv("HOME"), "PATH=" + os.Getenv("PATH"), "CLAUDE_CONFIG_DIR=" + configDir}
	for _, args := range [][]string{
		{"plugin", "marketplace", "add", filepath.Join(root, "mk")},
		{"plugin", "install", "fakeplug@fakemk"},
	} {
		cmd := exec.CommandContext(t.Context(), bin, args...)
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
	}
}

// initPlugins runs claude with args on one "say hi" turn and returns the
// plugin names of its init event and the size of its first request body.
// nonessential keeps the traffic switch off, as the e2e harness does; false
// lifts it, which is how a person's machine runs and loads the telemetry
// plugin.
func initPlugins(t *testing.T, bin string, fake fakeServer, dir string, nonessential bool, args []string) (plugins []string, bodyBytes int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), claudeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	cmd.Env = childEnv(fake, filepath.Join(dir, "config"))
	if !nonessential {
		cmd.Env = append(cmd.Env, "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=")
	}
	if slices.Contains(args, "--input-format") {
		cmd.Stdin = strings.NewReader(`{"type":"user","message":{"role":"user","content":"say hi"}}` + "\n")
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Logf("claude exited with an error: %v: %s", err, stderr.String())
	}
	for _, ev := range parseEvents(out) {
		if ev["type"] != "system" || ev["subtype"] != "init" {
			continue
		}
		list, _ := ev["plugins"].([]any)
		for _, p := range list {
			if m, ok := p.(map[string]any); ok {
				name, _ := m["name"].(string)
				plugins = append(plugins, name)
			}
		}
		break
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, fake.control+"/requests", http.NoBody)
	require.NoError(t, err)
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = res.Body.Close() }()
	var reqs []struct {
		Path      string `json:"path"`
		BodyBytes int    `json:"body_bytes"`
	}
	require.NoError(t, json.UnmarshalRead(res.Body, &reqs))
	for _, r := range reqs {
		if r.Path == "/v1/messages" {
			return plugins, r.BodyBytes
		}
	}
	require.Fail(t, "the fake received no /v1/messages request")
	return nil, 0
}

func TestPlugins(t *testing.T) {
	bin := claudeBinary(t)
	root := t.TempDir()
	configDir := filepath.Join(root, "work", "config")
	installFakePlugin(t, bin, root, configDir)
	work := filepath.Join(root, "work")
	runs := 0
	run := func(t *testing.T, enabled map[string]bool, nonessential bool) ([]string, int) {
		t.Helper()
		fake := startFake(t)
		settings := filepath.Join(root, "settings.json")
		require.NoError(t, claudehost.WriteSettings(settings, claudehost.Settings{EnabledPlugins: enabled}))
		runs++
		args := claude.HeadlessArgs(&claude.HeadlessSpec{Conversation: sessionID(runs), SettingsFile: settings, PermissionMode: "default"})
		return initPlugins(t, bin, fake, work, nonessential, args)
	}
	t.Run("the fake plugin is really installed: a default claude lists it", func(t *testing.T) {
		fake := startFake(t)
		args := append(streamArgs("--session-id", sessionID(0)), "say hi")
		plugins, _ := initPlugins(t, bin, fake, work, true, args)
		assert.Contains(t, plugins, "fakeplug")
	})
	t.Run("the minimal profile alone still loads the bundled plugins, but not the installed one", func(t *testing.T) {
		plugins, _ := run(t, nil, false)
		assert.NotContains(t, plugins, "fakeplug", "--setting-sources= drops enabledPlugins of the user settings")
		assert.Contains(t, plugins, "cc-plugin-telemetry")
		assert.Contains(t, plugins, "cc-plugin-agents-md")
	})
	t.Run("the settings file of the runner starts claude with no plugin", func(t *testing.T) {
		for _, nonessential := range []bool{true, false} {
			plugins, _ := run(t, claudehost.DisabledBuiltinPlugins(), nonessential)
			assert.Empty(t, plugins, "nonessential traffic off: %v", nonessential)
		}
	})
	t.Run("the first request is no larger without the plugins", func(t *testing.T) {
		_, with := run(t, nil, false)
		_, without := run(t, claudehost.DisabledBuiltinPlugins(), false)
		assert.LessOrEqual(t, without, with)
		assert.Positive(t, without)
	})
}
