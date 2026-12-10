//go:build e2e

// Package claude_test runs the real claude binary against fake-anthropic
// (design section 4) on loopback. The child gets only the fake's base URL and
// a fake key, so it never reaches Anthropic. The tests skip unless
// WS_E2E_CLAUDE=1 and claude is on PATH (make e2e-claude sets the first).
package claude_test

import (
	"bufio"
	"context"
	"encoding/json/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const (
	readyTimeout   = 10 * time.Second
	claudeTimeout  = 90 * time.Second
	eventsCapacity = 1024
)

// fakeServer is a running fake-anthropic.
type fakeServer struct {
	api     string
	control string
}

// claudeBinary returns the path of claude, or skips the test.
func claudeBinary(t *testing.T) string {
	t.Helper()
	if os.Getenv("WS_E2E_CLAUDE") != "1" {
		t.Skip("set WS_E2E_CLAUDE=1 and put claude on PATH to run the real binary (make e2e-claude)")
	}
	bin, err := exec.LookPath("claude")
	if err != nil {
		t.Skipf("claude is not on PATH: %v", err)
	}
	return bin
}

// startFake runs bin/fake-anthropic with the default config. It returns once
// the ready file shows both APIs listening, and stops the process when the
// test ends.
func startFake(t *testing.T) fakeServer {
	t.Helper()
	bin := filepath.Join("..", "..", "bin", "fake-anthropic")
	_, err := os.Stat(bin)
	require.NoError(t, err, "build it first: make fakes")
	ready := filepath.Join(t.TempDir(), "ready.json")
	cmd := exec.CommandContext(t.Context(), bin, "--addr", "127.0.0.1:0", "--control", "127.0.0.1:0", "--ready-file", ready)
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	require.NoError(t, cmd.Start())
	t.Cleanup(func() { _ = cmd.Wait() })
	require.Eventually(t, func() bool {
		_, statErr := os.Stat(ready)
		return statErr == nil
	}, readyTimeout, 10*time.Millisecond, "fake-anthropic did not write its ready file")
	data, err := os.ReadFile(ready)
	require.NoError(t, err)
	var urls struct {
		API     string `json:"api"`
		Control string `json:"control"`
	}
	require.NoError(t, json.Unmarshal(data, &urls))
	return fakeServer{api: urls.API, control: urls.Control}
}

// childEnv is the whole environment of a claude child: nothing is inherited
// except what it needs to run, so no real credential reaches it.
func childEnv(fake fakeServer, configDir string) []string {
	return []string{
		"HOME=" + os.Getenv("HOME"),
		"PATH=" + os.Getenv("PATH"),
		"TERM=dumb",
		"LANG=C.UTF-8",
		"CLAUDE_CONFIG_DIR=" + configDir,
		"ANTHROPIC_BASE_URL=" + fake.api,
		"ANTHROPIC_API_KEY=fake",
		"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1",
		"DISABLE_AUTOUPDATER=1",
	}
}

// runClaude runs claude in dir to completion and returns its stream-json
// events. A non-zero exit is logged, not failed: some scenarios end in one.
func runClaude(t *testing.T, bin string, fake fakeServer, dir string, args ...string) []map[string]any {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), claudeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	cmd.Env = childEnv(fake, filepath.Join(dir, "config"))
	out, err := cmd.Output()
	if err != nil {
		t.Logf("claude exited with an error: %v", err)
	}
	return parseEvents(out)
}

// startClaude starts claude in dir and streams its stream-json events on the
// returned channel. The channel closes when the process's stdout ends. The
// process is killed when the test ends.
func startClaude(t *testing.T, bin string, fake fakeServer, dir string, args ...string) <-chan map[string]any {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), bin, args...)
	cmd.Dir = dir
	cmd.Env = childEnv(fake, filepath.Join(dir, "config"))
	stdout, err := cmd.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	events := make(chan map[string]any, eventsCapacity)
	go func() {
		defer close(events)
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
		for sc.Scan() {
			var ev map[string]any
			if json.Unmarshal(sc.Bytes(), &ev) == nil {
				events <- ev
			}
		}
	}()
	return events
}

// parseEvents decodes each JSON line of a stream-json output.
func parseEvents(out []byte) []map[string]any {
	var events []map[string]any
	for line := range strings.SplitSeq(string(out), "\n") {
		var ev map[string]any
		if json.Unmarshal([]byte(line), &ev) == nil {
			events = append(events, ev)
		}
	}
	return events
}

// resultEvent returns the final result event of a run.
func resultEvent(t *testing.T, events []map[string]any) map[string]any {
	t.Helper()
	for _, ev := range slices.Backward(events) {
		if ev["type"] == "result" {
			return ev
		}
	}
	require.Fail(t, "no result event in the stream")
	return nil
}
