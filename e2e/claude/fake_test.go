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
	t.Run("a CHAIN:3 turn streams one assistant line per content block, with the request's usage", func(t *testing.T) {
		bin := claudeBinary(t)
		fake := startFake(t)
		events := runClaude(t, bin, fake, t.TempDir(), append(streamArgs("--allowedTools", "Bash"), "CHAIN:3")...)
		type request struct {
			lines int
			usage map[string]any
		}
		var order []string
		requests := map[string]*request{}
		for _, ev := range events {
			if ev["type"] != "assistant" {
				continue
			}
			msg, _ := ev["message"].(map[string]any)
			id, _ := msg["id"].(string)
			require.NotEmpty(t, id)
			usage, _ := msg["usage"].(map[string]any)
			if requests[id] == nil {
				requests[id] = &request{}
				order = append(order, id)
			}
			requests[id].lines++
			requests[id].usage = usage
		}
		require.Len(t, order, 3, "three requests in the turn")
		assert.Equal(t, 2, requests[order[0]].lines, "a text block and a tool_use block share one message id")
		assert.Equal(t, 2, requests[order[1]].lines)
		assert.Equal(t, 1, requests[order[2]].lines)
		sum := func(u map[string]any) float64 {
			total := 0.0
			for _, k := range []string{"input_tokens", "cache_creation_input_tokens", "cache_read_input_tokens"} {
				v, _ := u[k].(float64)
				total += v
			}
			return total
		}
		var requestTotals float64
		for _, id := range order {
			requestTotals += sum(requests[id].usage)
		}
		result, _ := resultEvent(t, events)["usage"].(map[string]any)
		assert.InDelta(t, requestTotals, sum(result), 0, "the result sums every request of the turn")
	})
}
