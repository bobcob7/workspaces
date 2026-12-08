package claudehost

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// ChildEnv builds the environment of one headless claude from the daemon's
// env, sorted as KEY=value. Secrets the daemon listed in WS_RUNNER_SECRET_NAMES
// are dropped except the two auth names, and so are WS_RUNNER_SECRET_NAMES
// and WS_CLAUDE_TOKEN_FILE. The token from a file is added under its name.
func ChildEnv(host map[string]string, r Resolved, configDir, workspace string) []string {
	env := map[string]string{}
	maps.Copy(env, host)
	for name := range strings.SplitSeq(host["WS_RUNNER_SECRET_NAMES"], ",") {
		name = strings.TrimSpace(name)
		if name != "" && name != "ANTHROPIC_API_KEY" && name != tokenEnvName {
			delete(env, name)
		}
	}
	delete(env, "WS_RUNNER_SECRET_NAMES")
	delete(env, "WS_CLAUDE_TOKEN_FILE")
	env["WS_RUNNER"] = "claude-headless"
	env["WS_WORKSPACE"] = workspace
	// An id only: the child names itself to ws machine, never a path or a token (security check 5).
	env["WS_AGENT_WORKSPACE"] = workspace
	if configDir != "" {
		env["CLAUDE_CONFIG_DIR"] = configDir
	}
	if r.Name != "" {
		env[r.Name] = r.Value
	}
	out := make([]string, 0, len(env))
	for _, name := range slices.Sorted(maps.Keys(env)) {
		out = append(out, fmt.Sprintf("%s=%s", name, env[name]))
	}
	return out
}
