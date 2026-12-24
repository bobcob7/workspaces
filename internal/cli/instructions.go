package cli

import (
	"fmt"
	"path/filepath"

	"github.com/bobcob7/workspaces/internal/workspace"
)

// sessionInstructions is what ws appends to an agent's system prompt for ws:
// where the repo is, when the session starts above it (ADR 0100), else "".
func sessionInstructions(ws *workspace.Workspace) string {
	if ws.OneRepoDir() == "" {
		return ""
	}
	dir := "./" + filepath.ToSlash(filepath.Clean(ws.Repos[0].Path))
	return fmt.Sprintf("Your repo is in %[1]s, not in the working directory. Read %[1]s/CLAUDE.md if it exists, and run git and build commands there.", dir)
}
