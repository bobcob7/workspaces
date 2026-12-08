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

// DefaultAllow and DefaultDeny are the strict policy's lists (design section
// 5.5, permissions-research.md section 3.2). The Bash entries are named
// subcommands with exact argument forms: no git without a subcommand (that
// would free -c and -C; the push deny rules name +refspec, :refspec, -d,
// --delete, --mirror, --prune and any clustered -f, since a "[a-z]" class is
// not a glob in Claude Code and ":*" ends a rule in its legacy prefix form,
// hence ":**"; --repo swaps the remote, so it is denied too), the go deny
// rules name the flags that run a program or write or read outside the
// workspace (-exec, -toolexec, -vettool, -overlay, -o, -C, -modfile and the
// profile and trace outputs), no go run, make with a free target, env, xargs,
// find, sed, awk, tar, timeout, curl, gh or jq. The bare file tool names are
// scoped to the workspace by ScopeFileAllow when the settings are written,
// and the deny list adds the ws config dir (ConfigDenyRules).
//
//nolint:gochecknoglobals // read-only rule lists, copied into every settings file
var (
	DefaultAllow = []string{
		"Bash(git status *)", "Bash(git diff *)", "Bash(git log *)", "Bash(git add *)",
		"Bash(git commit -m *)", "Bash(git commit --allow-empty -m *)", "Bash(git commit -am *)",
		"Bash(git switch *)", "Bash(git checkout *)", "Bash(git fetch origin *)", "Bash(git push origin *)",
		"Bash(ws machine *)", "Bash(go test *)", "Bash(go vet *)", "Bash(go build *)", "Bash(make test)", "Bash(make lint)",
		"Read", "Edit", "Write", "Glob", "Grep",
	}
	DefaultDeny = []string{
		"Bash(ws restart*)", "Bash(claude daemon*)", "Bash(pkill *)",
		"Bash(git push --force*)", "Bash(git push * --force*)", "Bash(git push * -f*)",
		"Bash(git push * +*)", "Bash(git push * -*f*)", "Bash(git push * --delete*)", "Bash(git push * -d *)",
		"Bash(git push * --mirror*)", "Bash(git push * --prune*)", "Bash(git push * :**)",
		"Bash(ws machine spawn * --permission-mode*)", "Bash(ws machine spawn * --dangerously*)",
		"Bash(ws machine spawn * --allow-dangerously*)", "Bash(ws machine spawn * --permission-prompt-tool*)",
		"Bash(ws machine spawn * --add-dir*)",
		"Bash(git * --output*)", "Bash(git * --upload-pack*)", "Bash(git * --receive-pack*)", "Bash(git * --exec*)",
		"Bash(git commit * -F*)", "Bash(git commit * --file*)", "Bash(git commit * --template*)", "Bash(git commit * -t *)",
		"Bash(go * -exec*)", "Bash(go * -toolexec*)", "Bash(go * -overlay*)", "Bash(go * -o*)", "Bash(go * --o=*)",
		"Bash(go * --exec*)", "Bash(go * --toolexec*)", "Bash(go * --overlay*)", "Bash(go * -vettool*)", "Bash(go * --vettool*)",
		"Bash(git push * --repo*)",
		"Bash(ws machine spawn * --plugin-dir*)", "Bash(ws machine spawn * --agents*)",
		"Bash(go * -C*)", "Bash(go * --C*)",
		"Bash(go * -coverprofile*)", "Bash(go * --coverprofile*)", "Bash(go * -cpuprofile*)", "Bash(go * --cpuprofile*)",
		"Bash(go * -memprofile*)", "Bash(go * --memprofile*)", "Bash(go * -blockprofile*)", "Bash(go * --blockprofile*)",
		"Bash(go * -mutexprofile*)", "Bash(go * --mutexprofile*)", "Bash(go * -trace*)", "Bash(go * --trace*)",
		"Bash(go * -modfile*)", "Bash(go * --modfile*)",
		"Bash(ws message *)",
	}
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
//
//nolint:gocritic // hugeParam: written once per start.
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
