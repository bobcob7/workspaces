package cli

import (
	"fmt"
	"strings"

	"github.com/bobcob7/workspaces/internal/workspace"
)

// The rows of ws's instructions for how to reach the person (design.md,
// section 6). They name tools and denials of a claude --bg session, so no
// other agent is given them. A question goes on stdin from a quoted heredoc:
// inside quotes on the command line, the shell would run any backticks or $()
// it took from a branch name, a log or a file.
const (
	askPersonRow = "To ask the user something, run this in the background, then end your turn; the command prints the answer:\n" +
		"ws machine ask person --option '<answer>' --wait --file - <<'EOF'\n<question>\nEOF\n" +
		"Never put the question in quotes on the command line. One question at a time. To tell them something without waiting, use ws machine send person --file - with the same heredoc."
	askParentRow = "To ask your parent agent something, run this in the background, then end your turn; the command prints the answer:\n" +
		"ws machine ask parent --option '<answer>' --wait --file - <<'EOF'\n<question>\nEOF\n" +
		"Never put the question in quotes on the command line. One question at a time. The answer is your parent's, not the user's, unless its from.kind is person."
	loopRunRow = "Nobody answers during a scheduled run. If you need an answer, end with ws machine result BLOCKED --file <your question>."
	deniedRow  = "If Claude Code denies an action, don't retry it or work around it. Say what was denied and stop."
)

// asksThroughWS is whether the claude --bg agent of ws asks with ws machine
// ask in place of Claude's own question dialog. A workspace made for another
// machine, whose person isn't here, keeps the dialog.
func asksThroughWS(ws *workspace.Workspace) bool {
	return ws.Environment == ""
}

// sessionInstructions is the text appended to the system prompt of a claude
// --bg agent in workspace ws: the layout sentence, when it has one, then, when
// it asks through ws, how to ask and what to do when denied.
func sessionInstructions(ws *workspace.Workspace, isolated, isLoopRun bool) string {
	layout := layoutSentence(ws, isolated)
	if !asksThroughWS(ws) {
		return layout
	}
	ask := askPersonRow
	switch {
	case ws.Parent != "":
		ask = askParentRow
	case isLoopRun:
		ask = loopRunRow
	}
	rows := []string{ask, deniedRow}
	if layout != "" {
		rows = append([]string{layout}, rows...)
	}
	return strings.Join(rows, "\n")
}

// layoutSentence is what every launch path (claude --bg, the ws runner and
// claude-headless) appends to the system prompt of an agent in workspace ws:
// where the repo is, when the session starts above it (ADR 0100),
// else "". With isolated, the repo is someone else's, so the text doesn't send
// the agent to the repo's instructions or commands (ADR 0098).
func layoutSentence(ws *workspace.Workspace, isolated bool) string {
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
