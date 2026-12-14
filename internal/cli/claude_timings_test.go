//go:build unix

package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// stepClock is a clock that advances one second per call, so the marks of
// one run are strictly increasing.
func stepClock() func() time.Time {
	n := 0
	return func() time.Time {
		n++
		return testNow().Add(time.Duration(n) * time.Second)
	}
}

func TestApp_claudeTimings(t *testing.T) {
	t.Parallel()
	t.Run("ws claude records the ws marks of a started session", func(t *testing.T) {
		t.Parallel()
		e := newClaudeE2E(t, `printf 'backgrounded · e8cdf5d8 · notes\n'`)
		e.app.now = stepClock()
		code := e.app.Run(t.Context(), []string{"claude", "--name", "notes", "--", "draft notes"})
		require.Equal(t, 0, code, "stderr: %s", e.stderr.String())
		id := workspaceID(t, e.paths.State, "notes")
		data, err := os.ReadFile(filepath.Join(e.paths.State, id, timingsFileName))
		require.NoError(t, err)
		var doc map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(data, &doc))
		assert.Len(t, doc, 3, "no desktop key: %s", data)
		assert.Equal(t, "1", string(doc["v"]))
		assert.Equal(t, `"`+id+`"`, string(doc["workspace"]))
		var marks claudeTimings
		require.NoError(t, json.Unmarshal(doc["ws"], &marks))
		assert.Positive(t, marks.WSStarted)
		assert.Less(t, marks.WSStarted, marks.WorkspaceReady)
		assert.Less(t, marks.WorkspaceReady, marks.SessionStarted)
		assert.Equal(t, testNow().Add(time.Second).UnixMilli(), marks.WSStarted, "the first mark is the first clock read")
	})
	t.Run("a timings write failure is a warning and ws claude still succeeds", func(t *testing.T) {
		t.Parallel()
		// The fake claude runs in the new workspace after it is created, so
		// its basename is the workspace id. It makes state/<id>/timings.json
		// a directory (state is <scratch>/../cfg/state, see newClaudeE2E),
		// so the write after the session started fails.
		e := newClaudeE2E(t, `d="$(dirname "$0")/../cfg/state/$(basename "$(pwd -P)")/timings.json"; mkdir -p "$d"; printf 'backgrounded · e8cdf5d8 · notes\n'`)
		code := e.app.Run(t.Context(), []string{"--json", "claude", "--name", "notes", "--", "draft notes"})
		require.Equal(t, 0, code, "stderr: %s", e.stderr.String())
		var res claudeResult
		require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &res))
		assert.Equal(t, "e8cdf5d8", res.Session)
		require.Len(t, res.Warnings, 1)
		assert.Regexp(t, `^recording timings: `, res.Warnings[0])
	})
	t.Run("a failed start writes no timings file", func(t *testing.T) {
		t.Parallel()
		e := newClaudeE2E(t, `echo 'no session' >&2; exit 1`)
		code := e.app.Run(t.Context(), []string{"claude", "--name", "broken", "--", "draft"})
		require.NotEqual(t, 0, code)
		matches, err := filepath.Glob(filepath.Join(e.paths.State, "*", timingsFileName))
		require.NoError(t, err)
		assert.Empty(t, matches)
	})
}
