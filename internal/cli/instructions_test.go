package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/repo"
	"github.com/bobcob7/workspaces/internal/workspace"
)

func TestLayoutSentence(t *testing.T) {
	one := []workspace.Repo{{ID: "github.com/bobcob7/buff-bear", Path: "buff-bear"}}
	two := append([]workspace.Repo{{ID: "github.com/bobcob7/api", Path: "api"}}, one...)
	for _, tt := range []struct {
		name string
		ws   workspace.Workspace
		want string
	}{
		{"one repo in a subfolder", workspace.Workspace{Path: "/w/x", SessionDir: ".", Repos: one}, "Your repo is in ./buff-bear, not in the working directory. Read ./buff-bear/CLAUDE.md if it exists, and run git and build commands there."},
		{"two repos", workspace.Workspace{Path: "/w/x", SessionDir: ".", Repos: two}, ""},
		{"no repo", workspace.Workspace{Path: "/w/x", SessionDir: "."}, ""},
		{"an ADR 0091 workspace", workspace.Workspace{Path: "/w/x", Repos: []workspace.Repo{{ID: "github.com/bobcob7/buff-bear", Path: "."}}}, ""},
		{"an ADR 0028 workspace", workspace.Workspace{Path: "/w/x", Repos: one}, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, layoutSentence(&tt.ws, false))
		})
	}
	t.Run("an isolated agent is told only where the repo is", func(t *testing.T) {
		ws := workspace.Workspace{Path: "/w/x", SessionDir: ".", Repos: one}
		assert.Equal(t, "Your repo is in ./buff-bear, not in the working directory.", layoutSentence(&ws, true))
	})
	t.Run("a repo name can't hold a quote or a newline", func(t *testing.T) {
		for _, name := range []string{`a"b`, "a'b", "a\nb", "a b", "a`b"} {
			_, err := repo.NewID("github.com", "o", name)
			require.ErrorIs(t, err, repo.ErrInvalidSpec, "%q", name)
		}
	})
}

func TestSessionInstructions(t *testing.T) {
	const (
		ask = "To ask the user something, run this in the background, then end your turn; the command prints the answer:\n" +
			"ws machine ask person --option '<answer>' --wait --file - <<'EOF'\n<question>\nEOF\n" +
			"Never put the question in quotes on the command line. One question at a time. To tell them something without waiting, use ws machine send person --file - with the same heredoc."
		child = "To ask your parent agent something, run this in the background, then end your turn; the command prints the answer:\n" +
			"ws machine ask parent --option '<answer>' --wait --file - <<'EOF'\n<question>\nEOF\n" +
			"Never put the question in quotes on the command line. One question at a time. The answer is your parent's, not the user's, unless its from.kind is person."
		loop   = "Nobody answers during a scheduled run. If you need an answer, end with ws machine result BLOCKED --file <your question>."
		denied = "If Claude Code denies an action, don't retry it or work around it. Say what was denied and stop."
	)
	bare := workspace.Workspace{Path: "/w/x", SessionDir: "."}
	one := workspace.Workspace{Path: "/w/x", SessionDir: ".", Repos: []workspace.Repo{{ID: "github.com/bobcob7/buff-bear", Path: "buff-bear"}}}
	remote := one
	remote.Environment = "vega"
	kid, oneKid, remoteKid := bare, one, remote
	kid.Parent, oneKid.Parent, remoteKid.Parent = "plan", "plan", "plan"
	for _, tt := range []struct {
		name                string
		ws                  workspace.Workspace
		isolated, isLoopRun bool
		want                string
	}{
		{name: "a top-level agent", ws: bare, want: ask + "\n" + denied},
		{name: "a child", ws: kid, want: child + "\n" + denied},
		{name: "a loop run", ws: bare, isLoopRun: true, want: loop + "\n" + denied},
		{name: "the layout sentence comes first", ws: one, want: layoutSentence(&one, false) + "\n" + ask + "\n" + denied},
		{name: "an isolated child", ws: oneKid, isolated: true, want: layoutSentence(&oneKid, true) + "\n" + child + "\n" + denied},
		{name: "a workspace of another machine", ws: remote, want: layoutSentence(&remote, false)},
		{name: "a child on another machine", ws: remoteKid, want: layoutSentence(&remoteKid, false)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, sessionInstructions(&tt.ws, tt.isolated, tt.isLoopRun))
		})
	}
}

// assertNoSessionRows fails when text has a row that only a claude --bg
// session may be told: its tools and denials aren't true of other agents.
func assertNoSessionRows(t *testing.T, text string) {
	t.Helper()
	for _, row := range []string{"ws machine ask", "Nobody answers during", "If Claude Code denies"} {
		assert.NotContains(t, text, row)
	}
}

func TestExcludesRepoSettings(t *testing.T) {
	for _, args := range [][]string{{isolationFlag}, {"--setting-sources", "user", "x"}, {"--setting-sources="}, {"--setting-sources=user,local"}} {
		assert.True(t, excludesRepoSettings(args), "%q", args)
	}
	for _, args := range [][]string{nil, {"fix it"}, {"--setting-sources=user,project"}, {"--setting-sources", "project"}} {
		assert.False(t, excludesRepoSettings(args), "%q", args)
	}
}
