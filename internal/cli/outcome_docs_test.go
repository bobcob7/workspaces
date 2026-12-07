package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/lifetime"
)

// blockReasons are the reasons waitOutcome can return for a blocked child
// with no verdict.
var blockReasons = []string{
	lifetime.BlockedApproval, lifetime.BlockedInput, lifetime.BlockedSignedOut,
	lifetime.BlockedLimited, lifetime.BlockedFailed, lifetime.BlockedInterrupted,
}

// TestBlockReasonsAreAllConstants fails when lifetime gains a Blocked*
// constant that blockReasons (and so the guides test) does not name.
func TestBlockReasonsAreAllConstants(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "lifetime", "lifetime.go"))
	require.NoError(t, err)
	var got []string
	for _, m := range regexp.MustCompile(`(?m)^\s+Blocked[A-Za-z]+ = "([a-z_]+)"`).FindAllStringSubmatch(string(src), -1) {
		got = append(got, m[1])
	}
	want := slices.Clone(blockReasons)
	slices.Sort(got)
	slices.Sort(want)
	assert.Equal(t, want, got)
}

// TestOutcomeDocsAgreeWithCode keeps every wait outcome the code can return in
// each guide or tool page that lists them.
func TestOutcomeDocsAgreeWithCode(t *testing.T) {
	outcomes := map[string]string{}
	for _, s := range []*childState{
		{finished: false},
		{finished: true},
	} {
		outcomes[waitOutcome(s)] = ""
	}
	for _, r := range blockReasons {
		outcomes[waitOutcome(&childState{finished: true, blocked: &lifetime.Blocked{Reason: r}})] = ""
	}
	outcomes["pass"], outcomes["fail"] = "", ""
	require.Len(t, outcomes, 4+len(blockReasons), "pass fail missing pending + blocks")

	// Every page names the block reasons; the full list is in these two.
	pages := map[string]bool{ // true: also lists pass, fail, missing, pending
		"guides/ws-machine-wait.md":     true,
		"guides/ws-machine-children.md": false,
		"guides/ws-machine-spawn.md":    false,
		"docs/tools/ws-machine.md":      true,
	}
	for name, full := range pages {
		var data []byte
		var err error
		if filepath.Dir(name) == "guides" {
			data, err = guideFiles.ReadFile(name)
		} else {
			data, err = os.ReadFile(filepath.Join("..", "..", name))
		}
		require.NoError(t, err, name)
		for o := range outcomes {
			if !full && !slices.Contains(blockReasons, o) {
				continue
			}
			assert.Regexp(t, "`"+o+"`", string(data), "%s names outcome %s", name, o)
		}
	}
}
