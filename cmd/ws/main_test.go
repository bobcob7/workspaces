package main

import (
	"io"
	"os"
	"os/exec"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDropSecretsKeepsThemFromChildren(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs the env command")
	}
	const role = "WS_TEST_SECRET_CHILD"
	// Written out, so that a name lost from secretVars fails the test.
	names := []string{"WS_ONLINE_PASSWORD", "WS_ONLINE_PASSWORD_HASH"}
	if os.Getenv(role) != "" {
		for _, name := range names {
			t.Setenv(name, "not-a-real-secret")
		}
		// Through main's own path, so that ws must still drop them.
		require.Zero(t, start(t.Context(), []string{"--version"}, io.Discard, io.Discard))
		out, err := exec.CommandContext(t.Context(), "env").Output()
		require.NoError(t, err)
		for _, name := range names {
			assert.False(t, hasVar(string(out), name), "%s reached a grandchild process", name)
		}
		return
	}
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestDropSecretsKeepsThemFromChildren$", "-test.v")
	cmd.Env = append(os.Environ(), role+"=1")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "child test failed: %s", out)
	// A stale -test.run pattern runs no test and still exits 0.
	assert.Contains(t, string(out), "--- PASS: TestDropSecretsKeepsThemFromChildren", "child test did not run")
}

// hasVar reports whether an environment listing, one NAME=value per line, sets name.
func hasVar(listing, name string) bool {
	for line := range strings.SplitSeq(listing, "\n") {
		if strings.HasPrefix(line, name+"=") {
			return true
		}
	}
	return false
}

func TestBuildVersion(t *testing.T) {
	t.Parallel()
	info := func(version string, settings ...debug.BuildSetting) func() (*debug.BuildInfo, bool) {
		return func() (*debug.BuildInfo, bool) {
			return &debug.BuildInfo{Main: debug.Module{Version: version}, Settings: settings}, true
		}
	}
	rev := debug.BuildSetting{Key: "vcs.revision", Value: "f513b70aa6af6e60c47201d34fcf8c89b2328d89"}
	tests := []struct {
		name string
		set  string
		read func() (*debug.BuildInfo, bool)
		want string
	}{
		{name: "ldflags win", set: "v0.3.0-4-gdc313a2", read: info("v9"), want: "v0.3.0-4-gdc313a2"},
		{name: "go install's module version", set: "dev", read: info("v0.0.0-20261028-f513b70aa6af"), want: "v0.0.0-20261028-f513b70aa6af"},
		{name: "a local build's commit", set: "dev", read: info("(devel)", rev), want: "dev-f513b70"},
		{name: "a modified local build", set: "dev", read: info("(devel)", rev, debug.BuildSetting{Key: "vcs.modified", Value: "true"}), want: "dev-f513b70-dirty"},
		{name: "nothing recorded", set: "dev", read: info("(devel)"), want: "dev"},
		{name: "no build info", set: "dev", read: func() (*debug.BuildInfo, bool) { return nil, false }, want: "dev"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, buildVersion(tt.set, tt.read))
		})
	}
}
