package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/config"
	"github.com/bobcob7/workspaces/internal/loop"
)

// runnerCandidates are every runner name any surface may accept.
var runnerCandidates = []string{config.RunnerClaude, config.RunnerWS, config.RunnerClaudeHeadless}

// acceptedRunners is the candidates accept does not reject, sorted.
func acceptedRunners(accept func(runner string) error) []string {
	var got []string
	for _, r := range runnerCandidates {
		if accept(r) == nil {
			got = append(got, r)
		}
	}
	slices.Sort(got)
	return got
}

// runnerLists are the lists after "--runner " in text, such as claude|ws, each
// sorted. A table cell escapes the bar.
var runnerListPattern = regexp.MustCompile(`--runner ((?:[a-z][a-z-]*\\?\|)+[a-z][a-z-]*)`)

func runnerLists(text string) [][]string {
	var lists [][]string
	for _, m := range runnerListPattern.FindAllStringSubmatch(text, -1) {
		names := strings.Split(strings.ReplaceAll(m[1], `\`, ""), "|")
		slices.Sort(names)
		lists = append(lists, names)
	}
	return lists
}

// TestRunnerDocsAgreeWithCode keeps every runner list in a guide or tool page
// equal to the set its command accepts, and every usage error naming them.
func TestRunnerDocsAgreeWithCode(t *testing.T) {
	spawn := func(r string) error {
		_, err := (&App{}).spawnRunner(&machineSpawnOptions{runner: r})
		return err
	}
	claude := func(r string) error { return checkClaudeRunner(r, "", []string{"a prompt"}) }
	loopRun := func(r string) error {
		l := loop.Loop{Name: "x", Every: "1h", Prompt: "p", Keep: 1, Runner: r, Version: loop.Version1}
		err := l.Validate()
		if err != nil && strings.Contains(err.Error(), "runner") {
			return err
		}
		return nil
	}
	tests := []struct {
		name   string
		accept func(string) error
		guides []string // under internal/cli/guides
		pages  []string // relative to the repo root
	}{
		{
			"ws machine spawn", spawn,
			[]string{"ws-machine.md", "ws-machine-spawn.md"},
			[]string{"docs/tools/ws-machine.md"},
		},
		{
			"ws claude", claude,
			[]string{"ws-claude.md"},
			[]string{"docs/tools/ws-claude.md"},
		},
		{
			"ws loop", loopRun,
			[]string{"ws-loop-add.md", "ws-loop-edit.md"},
			[]string{"docs/tools/ws-loop.md"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			want := acceptedRunners(tc.accept)
			require.NotEmpty(t, want)
			texts := map[string]string{}
			for _, g := range tc.guides {
				data, err := guideFiles.ReadFile("guides/" + g)
				require.NoError(t, err)
				texts[g] = string(data)
			}
			for _, p := range tc.pages {
				data, err := os.ReadFile(filepath.Join("..", "..", p))
				require.NoError(t, err)
				texts[p] = string(data)
			}
			for name, text := range texts {
				lists := runnerLists(text)
				require.NotEmpty(t, lists, "%s lists no --runner values", name)
				for _, got := range lists {
					assert.Equal(t, want, got, "%s: runner list", name)
				}
			}
			err := tc.accept("bogus")
			require.Error(t, err)
			for _, r := range want {
				assert.Contains(t, err.Error(), r, "usage error names %s", r)
			}
		})
	}
}

// TestGuidesNameNoFixedConfigDir keeps a guide from hard-coding where ws keeps
// its config: it depends on WS_CONFIG_DIR and the platform (on macOS the
// desktop uses ~/Library/Application Support/workspaces).
func TestGuidesNameNoFixedConfigDir(t *testing.T) {
	entries, err := guideFiles.ReadDir("guides")
	require.NoError(t, err)
	for _, e := range entries {
		data, err := guideFiles.ReadFile("guides/" + e.Name())
		require.NoError(t, err)
		assert.NotContains(t, string(data), ".config/ws", e.Name())
	}
}
