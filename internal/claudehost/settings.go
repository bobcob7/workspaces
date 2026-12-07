package claudehost

import (
	"encoding/json/jsontext"
	"fmt"
	"os"
	"path/filepath"

	json "encoding/json/v2"

	"github.com/bobcob7/workspaces/internal/atomicfile"
)

// Settings is the --settings file ws writes for each headless claude.
type Settings struct {
	AutoMemoryEnabled bool              `json:"autoMemoryEnabled"` //nolint:tagliatelle // Claude Code's settings file format
	Permissions       Permissions       `json:"permissions"`
	Hooks             map[string]any    `json:"hooks"`
	Env               map[string]string `json:"env"`
	EnabledPlugins    map[string]bool   `json:"enabledPlugins"` //nolint:tagliatelle // Claude Code's settings file format
}

// Permissions are the allow and deny rules Claude Code applies itself.
type Permissions struct {
	Allow []string `json:"allow"`
	Deny  []string `json:"deny"`
}

// DefaultAllow and DefaultDeny are design section 5.5's lists for unattended
// roles.
//
//nolint:gochecknoglobals // read-only rule lists, copied into every settings file
var (
	DefaultAllow = []string{"Bash(git *)", "Bash(go *)", "Bash(make *)", "Bash(ws machine *)", "Bash(gh *)", "Bash(jq *)", "Read", "Edit", "Write", "Glob", "Grep"}
	DefaultDeny  = []string{"Bash(ws restart*)", "Bash(claude daemon*)", "Bash(pkill -f*)", "Bash(git push --force*)"}
)

// optionalBuiltinPlugins are Claude Code 2.1.337's bundled plugins, minus the
// security ones (sec-default, hipaa-default) that an organization's managed
// settings rely on. Which of them load depends on the entrypoint, the traffic
// setting and the platform, so the list names them all. The list is fixed to
// 2.1.337 on purpose: a name another release lacks is harmless in the
// settings file, and a newer release's new plugin is added here.
//
//nolint:gochecknoglobals // a read-only list, copied by DisabledBuiltinPlugins
var optionalBuiltinPlugins = []string{
	"agents-md", "telemetry", "privacy", "plugin-authoring", "mods-guide", "tips", "mermaid",
	"responsive-mode", "diff", "promos", "title-mark", "terminal-progress", "keep-awake",
	"example-prompts", "verbs", "you-should-know", "easel", "claude-test",
}

// DisabledBuiltinPlugins is the enabledPlugins map that starts claude with no
// bundled plugin but the security ones. --setting-sources= does not remove
// them; a "<name>@builtin": false entry in --settings does (plugins-research.md).
func DisabledBuiltinPlugins() map[string]bool {
	m := make(map[string]bool, len(optionalBuiltinPlugins))
	for _, name := range optionalBuiltinPlugins {
		m["cc-plugin-"+name+"@builtin"] = false
	}
	return m
}

// WriteSettings writes s to path atomically, with mode 0600 in a 0700
// directory. v2 encodes nil hooks and env as {}, which the golden test pins.
func WriteSettings(path string, s Settings) error {
	data, err := json.Marshal(s, json.Deterministic(true), jsontext.Multiline(true), jsontext.WithIndent("  "))
	if err != nil {
		return fmt.Errorf("encoding settings: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("creating the settings directory: %w", err)
	}
	if err := atomicfile.Write(path, append(data, '\n'), 0o600); err != nil {
		return fmt.Errorf("writing settings: %w", err)
	}
	return nil
}
