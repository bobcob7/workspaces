//go:build e2e

// What a real claude loads from a repo below the folder its session starts in
// (ADR 0100). Claude Code doesn't document it, so this is what notices if an
// update stops loading the repo's CLAUDE.md.
package claude_test

import (
	"context"
	"encoding/json/v2"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/claude"
	"github.com/bobcob7/workspaces/internal/git"
)

func TestLayout(t *testing.T) {
	const marker, told = "MARKER-7f3a91-from-the-repo", "Your repo is in ./repo, not in the working directory."
	t.Run("the repo's CLAUDE.md loads once the agent reads a file there, with only the folder above trusted", func(t *testing.T) {
		e := newTypingEnv(t)
		repo := filepath.Join(e.work, "repo")
		require.NoError(t, os.Mkdir(repo, 0o700))
		runner := git.NewRunner(slog.New(slog.NewJSONHandler(io.Discard, nil)), "git", e.environ)
		_, err := runner.Run(context.Background(), repo, "init", "--quiet")
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(repo, "CLAUDE.md"), []byte(marker+"\n"), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(repo, "notes.txt"), []byte("nothing to see\n"), 0o600))
		started, err := e.client.Start(t.Context(), claude.StartOptions{Dir: e.work, Instructions: told, Args: []string{"--model", "claude-sonnet-5-5", "--permission-mode", "default", "--", "hello"}})
		require.NoError(t, err)
		require.Eventually(t, func() bool { return e.gateway.saw("hello") }, typingWait, 100*time.Millisecond)
		e.waitFor(t, "idle", "")
		assert.True(t, e.gateway.saw(told), "the appended instructions didn't reach the model")
		require.False(t, e.gateway.saw(marker), "the repo's CLAUDE.md was loaded before any file in the repo was read")
		sessions, err := e.client.Agents(t.Context(), claude.ListOptions{All: true})
		require.NoError(t, err)
		require.Len(t, sessions, 1)
		require.Equal(t, started.ID, sessions[0].ID)
		require.NoError(t, e.client.Send(t.Context(), &sessions[0], "TOOL:cat repo/notes.txt"))
		require.Eventually(t, func() bool { return e.gateway.saw(marker) }, typingWait, 100*time.Millisecond, "the repo's CLAUDE.md wasn't loaded after a file in the repo was read")
		data, err := os.ReadFile(filepath.Join(e.config, ".claude.json"))
		require.NoError(t, err)
		var config struct {
			Projects map[string]struct {
				Trusted bool `json:"hasTrustDialogAccepted"` //nolint:tagliatelle // Claude Code's key.
			} `json:"projects"`
		}
		require.NoError(t, json.Unmarshal(data, &config))
		var trusted []string
		for dir, project := range config.Projects {
			if project.Trusted {
				trusted = append(trusted, dir)
			}
		}
		assert.Equal(t, []string{e.work}, trusted)
	})
}
