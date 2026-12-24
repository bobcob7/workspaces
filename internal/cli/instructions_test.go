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
		{"two repos", workspace.Workspace{Path: "/w/x", Repos: two}, ""},
		{"no repo", workspace.Workspace{Path: "/w/x"}, ""},
		{"an ADR 0091 workspace", workspace.Workspace{Path: "/w/x", Repos: []workspace.Repo{{ID: "github.com/bobcob7/buff-bear", Path: "."}}}, ""},
		{"an ADR 0028 workspace", workspace.Workspace{Path: "/w/x", Repos: one}, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, sessionInstructions(&tt.ws))
		})
	}
	t.Run("a repo name can't hold a quote or a newline", func(t *testing.T) {
		for _, name := range []string{`a"b`, "a'b", "a\nb", "a b", "a`b"} {
			_, err := repo.NewID("github.com", "o", name)
			require.ErrorIs(t, err, repo.ErrInvalidSpec, "%q", name)
		}
	})
}
