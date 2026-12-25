package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/repo"
	"github.com/bobcob7/workspaces/internal/workspace"
)

func TestSessionInstructions(t *testing.T) {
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
			assert.Equal(t, tt.want, sessionInstructions(&tt.ws, false))
		})
	}
	t.Run("an isolated agent is told only where the repo is", func(t *testing.T) {
		ws := workspace.Workspace{Path: "/w/x", SessionDir: ".", Repos: one}
		assert.Equal(t, "Your repo is in ./buff-bear, not in the working directory.", sessionInstructions(&ws, true))
	})
	t.Run("a repo name can't hold a quote or a newline", func(t *testing.T) {
		for _, name := range []string{`a"b`, "a'b", "a\nb", "a b", "a`b"} {
			_, err := repo.NewID("github.com", "o", name)
			require.ErrorIs(t, err, repo.ErrInvalidSpec, "%q", name)
		}
	})
}

func TestExcludesRepoSettings(t *testing.T) {
	for _, args := range [][]string{{isolationFlag}, {"--setting-sources", "user", "x"}, {"--setting-sources="}, {"--setting-sources=user,local"}} {
		assert.True(t, excludesRepoSettings(args), "%q", args)
	}
	for _, args := range [][]string{nil, {"fix it"}, {"--setting-sources=user,project"}, {"--setting-sources", "project"}} {
		assert.False(t, excludesRepoSettings(args), "%q", args)
	}
}
