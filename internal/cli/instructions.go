package cli

import (
	"fmt"
	"strings"

	"github.com/bobcob7/workspaces/internal/workspace"
)

// sessionInstructions is the text every launch path (claude --bg, the ws
// runner and claude-headless) appends to the system prompt of an agent in
// workspace ws: where the repo is, when the session starts above it (ADR 0100),
// else "". With isolated, the repo is someone else's, so the text doesn't send
// the agent to the repo's instructions or commands (ADR 0098).
func sessionInstructions(ws *workspace.Workspace, isolated bool) string {
	if ws.OneRepoDir() == "" {
		return ""
	}
	dir := workspace.PromptPath(ws.Repos[0].Path)
	where := fmt.Sprintf("Your repo is in %s, not in the working directory.", dir)
	if isolated {
		return where
	}
	return fmt.Sprintf("%s Read %[2]s/CLAUDE.md if it exists, and run git and build commands there.", where, dir)
}

// excludesRepoSettings reports whether args, the arguments for claude, have a
// --setting-sources that leaves out the project's, as an isolated review's do
// (ADR 0098).
func excludesRepoSettings(args []string) bool {
	for i, arg := range args {
		name, value, joined := strings.Cut(arg, "=")
		if name != "--setting-sources" {
			continue
		}
		if !joined && i+1 < len(args) {
			value = args[i+1]
		}
		if !strings.Contains(value, "project") {
			return true
		}
	}
	return false
}
