//go:build e2e

package claude_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// putFault sets the faults of the control API at url to body.
func putFault(t *testing.T, url, body string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPut, url+"/faults", strings.NewReader(body))
	require.NoError(t, err)
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	t.Cleanup(func() { _ = res.Body.Close() })
	return res
}

// deleteFaults clears the faults of the control API at url.
func deleteFaults(t *testing.T, url string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodDelete, url+"/faults", http.NoBody)
	require.NoError(t, err)
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	_ = res.Body.Close()
	return res
}

// streamArgs are the flags of a headless turn on the fake. The prompt follows
// "--" so claude never reads it as the value of an option.
func streamArgs(extra ...string) []string {
	args := []string{"-p", "--model", "haiku", "--output-format", "stream-json", "--verbose"}
	return append(append(args, extra...), "--")
}

func TestFakeAnthropic(t *testing.T) {
	t.Run("answers say hi with a result of ok", func(t *testing.T) {
		bin := claudeBinary(t)
		fake := startFake(t)
		events := runClaude(t, bin, fake, t.TempDir(), append(streamArgs(), "say hi")...)
		result := resultEvent(t, events)
		assert.Equal(t, "ok", result["result"])
		assert.Equal(t, false, result["is_error"])
	})
	t.Run("runs a TOOL: turn round trip", func(t *testing.T) {
		bin := claudeBinary(t)
		fake := startFake(t)
		events := runClaude(t, bin, fake, t.TempDir(), append(streamArgs("--allowedTools", "Bash"), "TOOL:echo hi")...)
		result := resultEvent(t, events)
		text, _ := result["result"].(string)
		assert.Equal(t, "done: hi", strings.TrimSpace(text))
	})
	t.Run("reports a 401 fault as api_retry within 5 s", func(t *testing.T) {
		bin := claudeBinary(t)
		fake := startFake(t)
		body := `{"effect":"status","status":401}`
		res := putFault(t, fake.control, body)
		require.Equal(t, http.StatusOK, res.StatusCode)
		events := startClaude(t, bin, fake, t.TempDir(), append(streamArgs(), "say hi")...)
		deadline := time.After(5 * time.Second)
		for {
			select {
			case ev, ok := <-events:
				require.True(t, ok, "claude ended without an api_retry event")
				if ev["subtype"] == "api_retry" {
					assert.InDelta(t, 401, ev["error_status"], 0)
					return
				}
			case <-deadline:
				require.Fail(t, "no api_retry event within 5 s")
			}
		}
	})
}
