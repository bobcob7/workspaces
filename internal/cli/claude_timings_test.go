//go:build unix

package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/config"
	"github.com/bobcob7/workspaces/internal/lockfile"
	"github.com/bobcob7/workspaces/internal/workspace"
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

// createTakesOneStep is a workspace store whose Create advances the fake
// clock once after the real Create returns, so Create takes a step of the
// clock. That makes the position of workspace_ready's read observable: a
// read taken before Create gets an earlier value than one taken after it.
type createTakesOneStep struct {
	workspaceStore
	step func() time.Time
}

func (s createTakesOneStep) Create(ctx context.Context, opts workspace.CreateOptions) (workspace.Workspace, *lockfile.Lock, error) { //nolint:gocritic // hugeParam: workspaceStore.Create takes CreateOptions by value.
	ws, lock, err := s.workspaceStore.Create(ctx, opts)
	s.step()
	return ws, lock, err
}

func TestApp_claudeTimings(t *testing.T) {
	t.Parallel()
	t.Run("ws claude records the ws marks of a started session", func(t *testing.T) {
		t.Parallel()
		e := newClaudeE2E(t, `printf 'backgrounded · e8cdf5d8 · notes\n'`)
		clock := stepClock()
		e.app.now = clock
		newStores := e.app.newStores
		e.app.newStores = func(paths config.Paths, cfg config.Config) stores {
			st := newStores(paths, cfg)
			st.workspaces = createTakesOneStep{workspaceStore: st.workspaces, step: clock}
			return st
		}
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
		// The clock reads, in order: ws_started (runClaude's first line,
		// +1s); then the step inside createTakesOneStep.Create (+2s); then
		// workspace_ready (+3s, right after Create); then session_started
		// (+4s, after handOff, which reads no clock of its own). If another
		// a.now call is added on this path, these offsets must move with it.
		assert.Equal(t, testNow().Add(1*time.Second).UnixMilli(), marks.WSStarted)
		assert.Equal(t, testNow().Add(3*time.Second).UnixMilli(), marks.WorkspaceReady)
		assert.Equal(t, testNow().Add(4*time.Second).UnixMilli(), marks.SessionStarted)
		info, err := os.Stat(filepath.Join(e.paths.State, id, timingsFileName))
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm(), "timings.json mode")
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

func TestApp_writeTimings(t *testing.T) {
	t.Parallel()
	t.Run("creates state/<id> with 0o700 and timings.json with 0o600", func(t *testing.T) {
		t.Parallel()
		state := t.TempDir()
		a := &App{paths: config.Paths{State: state}}
		a.writeTimings("notes-id", claudeTimings{WSStarted: 1, WorkspaceReady: 2, SessionStarted: 3})
		require.Empty(t, a.warned)
		dir, err := os.Stat(filepath.Join(state, "notes-id"))
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o700), dir.Mode().Perm(), "state/<id> mode")
		file, err := os.Stat(filepath.Join(state, "notes-id", timingsFileName))
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), file.Mode().Perm(), "timings.json mode")
	})
}
