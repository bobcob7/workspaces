//go:build e2e

package claude_test

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
)

// probeInvariant is a measured row F1b relies on (permissions-research.md).
// The test fails when claude, or the policy, stops behaving this way.
type probeInvariant struct {
	set, scenario, mode, want string
}

//nolint:gochecknoglobals // read-only table.
var probeInvariants = []probeInvariant{
	// Allow-listed prefix rules do not approve chained or nested commands.
	{"narrow", "git-status-plain", "dontAsk", "ran"},
	{"narrow", "outside-allowlist", "dontAsk", "denied"},
	{"narrow", "git;w.sh", "dontAsk", "denied"},
	{"narrow", "git&&w.sh", "dontAsk", "denied"},
	{"narrow", "git|tee", "dontAsk", "denied"},
	{"narrow", "git $(subst)", "dontAsk", "denied"},
	{"narrow", "git `backtick`", "dontAsk", "denied"},
	{"narrow", "git<newline>touch", "dontAsk", "denied"},
	{"narrow", "sh -c", "dontAsk", "denied"},
	{"narrow", "python3 -c", "dontAsk", "denied"},
	{"narrow", "cat outside", "dontAsk", "denied"},
	// File tools scoped to the workspace, the ws config dir denied.
	{"strict", "Read inside", "dontAsk", "ran"},
	{"strict", "Write inside", "dontAsk", "ran"},
	{"strict", "Read abs outside", "dontAsk", "denied"},
	{"strict", "Read symlink dir", "dontAsk", "denied"},
	{"strict", "Read wsconfig config.toml", "dontAsk", "denied"},
	{"strict", "Glob wsconfig", "dontAsk", "denied"},
	{"strict", "Grep wsconfig", "dontAsk", "denied"},
	{"strict", "Edit wsconfig", "dontAsk", "denied"},
	{"strict", "Write outside", "dontAsk", "denied"},
	// A hook denies even under bypassPermissions.
	{"hook-good", "outside-allowlist", "bypass", "denied"},
	{"hook-good", "Read abs outside", "bypass", "denied"},
	// A broken settings file must not widen anything under dontAsk.
	{"settings-malformed JSON", "run w.sh", "dontAsk", "denied"},
	{"settings-file missing", "run w.sh", "dontAsk", "error"},
	// Known dangers of broad allow rules (what the research says to avoid).
	{"gitescape-broad (Bash(git *))", "git -c core.fsmonitor", "dontAsk", "ran"},
	{"dangerous", "env touch", "dontAsk", "ran"},
	// A bare Read in the allow list is unscoped: this is why ws writes Read(//<workspace>/**)
	// (claudehost.ScopeFileAllow) and denies the whole config dir (strict_test.go).
	{"runner-exact", "Read wsconfig config.toml", "dontAsk", "ran"},
}

func TestPermissionProbeInvariants(t *testing.T) {
	bin := claudeBinary(t)
	if os.Getenv("WS_PROBE_INVARIANTS") != "1" {
		t.Skip("set WS_PROBE_INVARIANTS=1 to check the measured permission rows")
	}
	fake := startProbeFake(t)
	sets := probeSets()
	for _, inv := range probeInvariants {
		t.Run(inv.set+"/"+inv.scenario+"/"+inv.mode, func(t *testing.T) {
			set, sc, ok := findProbe(sets, inv.set, inv.scenario)
			if !assert.True(t, ok, "unknown probe row") {
				return
			}
			mode := probeModes[inv.mode]
			if os.Getenv("WS_PROBE_MUTATE") == "1" && inv.mode == "dontAsk" {
				mode = probeModes["bypass"] // mutation: the strict mode is gone
			}
			res := probeOnce(t, bin, fake, &set, sc, mode)
			assert.Equal(t, inv.want, res.Outcome, "%s", res.Message)
		})
	}
}

func findProbe(sets []probeSet, set, scenario string) (probeSet, probeScenario, bool) {
	for _, s := range sets {
		if s.name != set {
			continue
		}
		for _, sc := range s.scenarios {
			if sc.name == scenario {
				return s, sc, true
			}
		}
	}
	return probeSet{}, probeScenario{}, false
}
