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

// clockStepStore is a workspace store whose Create and RecordAgentSession
// each advance the fake clock once after the real call returns, so each is
// a step of the clock. That makes the position of a mark read around them
// observable: a read taken before the call gets an earlier value than one
// taken after it.
type clockStepStore struct {
	workspaceStore
	step func() time.Time
}

func (s clockStepStore) Create(ctx context.Context, opts workspace.CreateOptions) (workspace.Workspace, *lockfile.Lock, error) { //nolint:gocritic // hugeParam: workspaceStore.Create takes CreateOptions by value.
	ws, lock, err := s.workspaceStore.Create(ctx, opts)
	s.step()
	return ws, lock, err
}

func (s clockStepStore) RecordAgentSession(id string, a workspace.AgentSession) error { //nolint:gocritic // hugeParam: workspaceStore.RecordAgentSession takes AgentSession by value.
	err := s.workspaceStore.RecordAgentSession(id, a)
	s.step()
	return err
}

// checkTakesOneStep is a claude client whose Check advances the fake clock
// once after the real Check returns, so a mark read before Check gets an
// earlier value than one read after it.
type checkTakesOneStep struct {
	claudeClient
	step func() time.Time
}

func (s checkTakesOneStep) Check(ctx context.Context) error {
	err := s.claudeClient.Check(ctx)
	s.step()
	return err
}

// attachStub is a claude client whose Attach calls attach instead of the
// real Attach, which replaces the test process.
type attachStub struct {
	claudeClient
	attach func(ctx context.Context, id string) error
}

func (s attachStub) Attach(ctx context.Context, id string) error { return s.attach(ctx, id) }

// useStepClock runs e's app on a stepClock whose steps are the Check, the
// Create and the RecordAgentSession of a started session.
func useStepClock(e *claudeE2E) {
	clock := stepClock()
	e.app.now = clock
	e.app.claude = checkTakesOneStep{claudeClient: e.app.claude, step: clock}
	newStores := e.app.newStores
	e.app.newStores = func(paths config.Paths, cfg config.Config) stores {
		st := newStores(paths, cfg)
		st.workspaces = clockStepStore{workspaceStore: st.workspaces, step: clock}
		return st
	}
}

func TestApp_claudeTimings(t *testing.T) {
	t.Parallel()
	t.Run("ws claude records the ws marks of a started session", func(t *testing.T) {
		t.Parallel()
		e := newClaudeE2E(t, `printf 'backgrounded · e8cdf5d8 · notes\n'`)
		useStepClock(e)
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
		// The clock reads, in order, one step for each call of stepClock:
		// ws_started (runClaude's first line, +1s); the step inside
		// checkTakesOneStep.Check (+2s); the step inside clockStepStore.Create
		// (+3s); workspace_ready (+4s, right after Create); the step inside
		// clockStepStore.RecordAgentSession (+5s); session_started (+6s, after
		// handOff, which reads no clock of its own and includes
		// RecordAgentSession). If another a.now call or step is added on this
		// path, these offsets must move with it.
		assert.Equal(t, testNow().Add(1*time.Second).UnixMilli(), marks.WSStarted)
		assert.Equal(t, testNow().Add(4*time.Second).UnixMilli(), marks.WorkspaceReady)
		assert.Equal(t, testNow().Add(6*time.Second).UnixMilli(), marks.SessionStarted)
		info, err := os.Stat(filepath.Join(e.paths.State, id, timingsFileName))
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm(), "timings.json mode")
	})
	t.Run("an attached session on a terminal records the ws marks before attaching", func(t *testing.T) {
		t.Parallel()
		// No prompt, so the session is idle: ws attaches to it on a terminal.
		// The fake claude names it after its workspace, as ws passes the name.
		e := newClaudeE2E(t, `printf "backgrounded · e8cdf5d8 · %s (idle)\\n" "$(basename "$(pwd -P)")"`)
		useStepClock(e)
		e.app.interactive = true
		attached := false
		e.app.claude = attachStub{claudeClient: e.app.claude, attach: func(context.Context, string) error {
			attached = true
			return nil
		}}
		code := e.app.Run(t.Context(), []string{"claude", "--name", "notes"})
		require.Equal(t, 0, code, "stderr: %s", e.stderr.String())
		require.True(t, attached, "ws attaches to the idle session")
		id := workspaceID(t, e.paths.State, "notes")
		data, err := os.ReadFile(filepath.Join(e.paths.State, id, timingsFileName))
		require.NoError(t, err, "timings.json must exist before ws attaches")
		var doc timingsDoc
		require.NoError(t, json.Unmarshal(data, &doc))
		assert.Equal(t, 1, doc.V)
		assert.Equal(t, id, doc.Workspace)
		assert.Equal(t, testNow().Add(1*time.Second).UnixMilli(), doc.WS.WSStarted)
		assert.Equal(t, testNow().Add(4*time.Second).UnixMilli(), doc.WS.WorkspaceReady)
		assert.Equal(t, testNow().Add(6*time.Second).UnixMilli(), doc.WS.SessionStarted)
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
	t.Run("a failure warns with the step that failed", func(t *testing.T) {
		t.Parallel()
		t.Run("creating the state directory", func(t *testing.T) {
			t.Parallel()
			state := t.TempDir()
			// A file where state/<id> should be makes MkdirAll fail.
			require.NoError(t, os.WriteFile(filepath.Join(state, "notes-id"), nil, 0o600))
			a := &App{paths: config.Paths{State: state}}
			a.writeTimings("notes-id", claudeTimings{WSStarted: 1, WorkspaceReady: 2, SessionStarted: 3})
			require.Len(t, a.warned, 1)
			assert.Regexp(t, `^recording timings: creating state dir: `, a.warned[0])
		})
		t.Run("writing timings.json", func(t *testing.T) {
			t.Parallel()
			state := t.TempDir()
			// A directory where timings.json should be makes the write fail.
			require.NoError(t, os.MkdirAll(filepath.Join(state, "notes-id", timingsFileName), 0o700))
			a := &App{paths: config.Paths{State: state}}
			a.writeTimings("notes-id", claudeTimings{WSStarted: 1, WorkspaceReady: 2, SessionStarted: 3})
			require.Len(t, a.warned, 1)
			assert.Regexp(t, `^recording timings: writing timings.json: `, a.warned[0])
		})
	})
}
