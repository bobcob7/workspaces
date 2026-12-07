package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/envscope"
	"github.com/bobcob7/workspaces/internal/machine"
	"github.com/bobcob7/workspaces/internal/workspace"
)

func TestApp_machineProgressReset(t *testing.T) {
	t.Run("reset with no flags zeroes your done steps and forgets removed children", func(t *testing.T) {
		e := newProgressApp(t)
		e.app.now = testNow
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "set", "--total", "2", "--done", "1", "--note", "tests"))
		writeRemovedChild(t, e, testNow().Add(-time.Hour))
		e.stdout.Reset()
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "reset"), e.stderr.String())
		out := jsonObjectOf(t, e.stdout.String())
		reset := jsonObject(t, out["reset"])
		assert.Equal(t, true, reset["own"])
		assert.InDelta(t, 1, reset["forgotten"], 0)
		assert.InDelta(t, 0, jsonObject(t, out["progress"])["done"], 0)
		rollup := jsonObject(t, out["rollup"])
		assert.InDelta(t, 2, rollup["total"], 0)
		assert.InDelta(t, 0, rollup["done"], 0)
		assert.InDelta(t, 0, rollup["retained"], 0)
	})
	t.Run("reset --own zeroes your done steps and keeps removed children's steps", func(t *testing.T) {
		e := newProgressApp(t)
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "set", "--total", "2", "--done", "1"))
		writeRemovedChild(t, e, testNow().Add(-time.Hour))
		e.stdout.Reset()
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "reset", "--own"), e.stderr.String())
		out := jsonObjectOf(t, e.stdout.String())
		assert.InDelta(t, 0, jsonObject(t, out["reset"])["forgotten"], 0)
		rollup := jsonObject(t, out["rollup"])
		assert.InDelta(t, 6, rollup["total"], 0)
		assert.InDelta(t, 4, rollup["done"], 0)
		assert.InDelta(t, 4, rollup["retained"], 0)
	})
	t.Run("reset --own clears the note, keeps name and total, refreshes updated_at and ancestors", func(t *testing.T) {
		e := newProgressApp(t)
		e.app.now = testNow
		store := machine.NewStore(e.app.paths.State)
		require.NoError(t, store.WriteProgress("boss", "plan", &machine.Progress{Name: "build", Total: 4, Done: 1, Note: "tests", UpdatedAt: testNow().Add(-time.Hour)}))
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "reset", "--own"), e.stderr.String())
		got, err := store.ReadProgress("boss", "plan")
		require.NoError(t, err)
		require.NotNil(t, got)
		assert.Equal(t, "build", got.Name)
		assert.Equal(t, 4, got.Total)
		assert.Equal(t, 0, got.Done)
		assert.Empty(t, got.Note)
		assert.True(t, got.UpdatedAt.Equal(testNow()), "updated_at is %v, want %v", got.UpdatedAt, testNow())
		assert.Equal(t, []string{"boss"}, got.Ancestors)
	})
	t.Run("reset --removed forgets removed children and keeps your own done steps", func(t *testing.T) {
		e := newProgressApp(t)
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "set", "--total", "2", "--done", "1"))
		writeRemovedChild(t, e, testNow().Add(-time.Hour))
		e.stdout.Reset()
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "reset", "--removed"), e.stderr.String())
		out := jsonObjectOf(t, e.stdout.String())
		reset := jsonObject(t, out["reset"])
		assert.Equal(t, false, reset["own"])
		assert.InDelta(t, 1, reset["forgotten"], 0)
		assert.InDelta(t, 1, jsonObject(t, out["progress"])["done"], 0)
		rollup := jsonObject(t, out["rollup"])
		assert.InDelta(t, 2, rollup["total"], 0)
		assert.InDelta(t, 1, rollup["done"], 0)
		assert.InDelta(t, 0, rollup["retained"], 0)
	})
	t.Run("reset --own with no record of your own does nothing", func(t *testing.T) {
		e := newProgressApp(t)
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "reset", "--own"), e.stderr.String())
		out := jsonObjectOf(t, e.stdout.String())
		assert.Equal(t, false, jsonObject(t, out["reset"])["own"])
		assert.InDelta(t, 0, jsonObject(t, out["rollup"])["total"], 0)
	})
	t.Run("reset leaves a live child's progress.toml byte for byte as it was", func(t *testing.T) {
		e := newProgressApp(t)
		store := machine.NewStore(e.app.paths.State)
		require.NoError(t, store.WriteProgress("boss", "a", &machine.Progress{Total: 3, Done: 2, UpdatedAt: testNow().Add(-time.Hour)}))
		path := filepath.Join(store.Dir("boss", "a"), "progress.toml")
		before, err := os.ReadFile(path)
		require.NoError(t, err)
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "set", "--total", "2", "--done", "1"))
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "reset"), e.stderr.String())
		after, err := os.ReadFile(path)
		require.NoError(t, err)
		assert.Equal(t, before, after)
	})
	t.Run("a second reset forgets nothing more", func(t *testing.T) {
		e := newProgressApp(t)
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "set", "--total", "2", "--done", "1"))
		writeRemovedChild(t, e, testNow().Add(-time.Hour))
		e.stdout.Reset()
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "reset"), e.stderr.String())
		assert.InDelta(t, 1, jsonObject(t, jsonObjectOf(t, e.stdout.String())["reset"])["forgotten"], 0)
		e.stdout.Reset()
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "reset"), e.stderr.String())
		assert.InDelta(t, 0, jsonObject(t, jsonObjectOf(t, e.stdout.String())["reset"])["forgotten"], 0)
	})
	t.Run("a forgotten child that writes a newer record counts again", func(t *testing.T) {
		e := newProgressApp(t)
		e.app.now = testNow
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "set", "--total", "2", "--done", "1"))
		writeRemovedChild(t, e, testNow().Add(-time.Hour))
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "reset"), e.stderr.String())
		writeRemovedChild(t, e, testNow().Add(time.Hour))
		e.stdout.Reset()
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "show"), e.stderr.String())
		rollup := jsonObject(t, jsonObject(t, jsonObjectOf(t, e.stdout.String())["tree"])["rollup"])
		assert.InDelta(t, 6, rollup["total"], 0)
		assert.InDelta(t, 4, rollup["done"], 0)
		assert.InDelta(t, 4, rollup["retained"], 0)
	})
}

func TestApp_progressReset(t *testing.T) {
	t.Run("an unknown workspace is workspace_not_found", func(t *testing.T) {
		e := newProgressApp(t)
		assert.Equal(t, exitNotFound, runMachine(t, e, "progress", "reset", "nope", "--json"))
		assert.Contains(t, e.stderr.String(), "workspace_not_found")
	})
	t.Run("acts on the named workspace, not on the caller", func(t *testing.T) {
		e := newProgressApp(t)
		store := machine.NewStore(e.app.paths.State)
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "set", "--total", "2", "--done", "1"))
		require.NoError(t, store.WriteProgress("boss", "a", &machine.Progress{Total: 3, Done: 2, UpdatedAt: testNow().Add(-time.Hour)}))
		e.stdout.Reset()
		require.Equal(t, exitOK, runMachine(t, e, "progress", "reset", "a", "--own"), e.stderr.String())
		out := jsonObjectOf(t, e.stdout.String())
		assert.Equal(t, "a", out["id"])
		assert.InDelta(t, 0, jsonObject(t, out["progress"])["done"], 0)
		own, err := store.ReadProgress("boss", "plan")
		require.NoError(t, err)
		require.NotNil(t, own)
		assert.Equal(t, 1, own.Done)
	})
}

func TestAncestorsOf(t *testing.T) {
	// chain is n0 under n1 under … under n<last>, so n0 has last ancestors.
	chain := func(last int) []workspace.Workspace {
		list := make([]workspace.Workspace, 0, last+1)
		for i := range last + 1 {
			w := workspace.Workspace{ID: fmt.Sprintf("n%d", i)}
			if i < last {
				w.Parent = fmt.Sprintf("n%d", i+1)
			}
			list = append(list, w)
		}
		return list
	}
	t.Run("keeps every ancestor when there are fewer than MaxAncestors", func(t *testing.T) {
		got := ancestorsOf(chain(3), "n0")
		assert.Equal(t, []string{"n1", "n2", "n3"}, got)
	})
	t.Run("cuts the chain at MaxAncestors, nearest first", func(t *testing.T) {
		got := ancestorsOf(chain(machine.MaxAncestors+1), "n0")
		require.Len(t, got, machine.MaxAncestors)
		assert.Equal(t, "n1", got[0])
		assert.Equal(t, fmt.Sprintf("n%d", machine.MaxAncestors), got[len(got)-1])
	})
}

func TestApp_machineProgressResetScope(t *testing.T) {
	t.Run("reset --removed leaves removed workspaces outside your tree alone", func(t *testing.T) {
		e := newProgressApp(t)
		store := machine.NewStore(e.app.paths.State)
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "set", "--total", "2", "--done", "1"))
		writeRemovedChild(t, e, testNow().Add(-time.Hour))
		require.NoError(t, store.WriteProgress("boss", "elsewhere", &machine.Progress{Total: 4, Done: 4, UpdatedAt: testNow().Add(-time.Hour), Ancestors: []string{"other", "boss"}}))
		e.stdout.Reset()
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "reset", "--removed"), e.stderr.String())
		assert.InDelta(t, 1, jsonObject(t, jsonObjectOf(t, e.stdout.String())["reset"])["forgotten"], 0)
		_, err := os.Stat(filepath.Join(store.Dir("boss", "elsewhere"), "forgotten.toml"))
		assert.ErrorIs(t, err, os.ErrNotExist)
	})
	t.Run("reset --removed records who forgot each child, and when", func(t *testing.T) {
		e := newProgressApp(t)
		e.app.now = testNow
		store := machine.NewStore(e.app.paths.State)
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "set", "--total", "2", "--done", "1"))
		writeRemovedChild(t, e, testNow().Add(-time.Hour))
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "reset", "--removed"), e.stderr.String())
		var f struct {
			By          string    `toml:"by"`
			ForgottenAt time.Time `toml:"forgotten_at"`
		}
		_, err := toml.DecodeFile(filepath.Join(store.Dir("boss", "gone"), "forgotten.toml"), &f)
		require.NoError(t, err)
		assert.Equal(t, "plan", f.By)
		assert.True(t, f.ForgottenAt.Equal(testNow()), "forgotten_at is %v, want %v", f.ForgottenAt, testNow())
	})
	t.Run("reset deletes the caller's own forgotten.toml", func(t *testing.T) {
		e := newProgressApp(t)
		store := machine.NewStore(e.app.paths.State)
		require.NoError(t, store.WriteForgotten("boss", "plan", &machine.Forgotten{ForgottenAt: testNow(), By: "boss"}))
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "reset"), e.stderr.String())
		_, err := os.Stat(filepath.Join(store.Dir("boss", "plan"), "forgotten.toml"))
		assert.ErrorIs(t, err, os.ErrNotExist)
	})
}

// retainLinuxChild keeps 2 done steps of remote child ip-N on linux, under
// the local workspace parent, as the controller does when the child is gone.
func retainLinuxChild(t *testing.T, e *mockedApp, child, parent string) {
	t.Helper()
	store := envscope.NewRetainedStore(e.app.paths.Environments)
	require.NoError(t, store.See(t.Context(), linuxRef.ID, child, 2, testNow()))
	require.NoError(t, store.Drop(t.Context(), linuxRef.ID, child, &envscope.Parent{Environment: envscope.Local, Workspace: parent}, true, testNow()))
}

func TestApp_progressResetRetained(t *testing.T) {
	t.Run("reset --removed on the controller forgets the retained steps under the caller", func(t *testing.T) {
		e := newProgressApp(t)
		require.NoError(t, envscope.NewLedger(e.app.paths.Environments).Put(t.Context(), &envscope.Entry{
			Environment: linuxRef.ID, Workspace: "ip-9", Scope: []string{linuxRef.ID}, CreatedAt: testNow(),
			Parent: &envscope.Parent{Environment: envscope.Local, Workspace: "plan"},
		}))
		retainLinuxChild(t, e, "ip-1", "plan")
		retainLinuxChild(t, e, "ip-2", "elsewhere")
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "reset", "--removed"), e.stderr.String())
		assert.InDelta(t, 1, jsonObject(t, jsonObjectOf(t, e.stdout.String())["reset"])["forgotten"], 0)
		_, retained, err := envscope.NewRetainedStore(e.app.paths.Environments).Load(t.Context())
		require.NoError(t, err)
		require.Len(t, retained, 1)
		assert.Equal(t, "ip-2", retained[0].Workspace)
	})
	t.Run("reset --own leaves the retained steps alone", func(t *testing.T) {
		e := newProgressApp(t)
		require.NoError(t, envscope.NewLedger(e.app.paths.Environments).Put(t.Context(), &envscope.Entry{
			Environment: linuxRef.ID, Workspace: "ip-9", Scope: []string{linuxRef.ID}, CreatedAt: testNow(),
			Parent: &envscope.Parent{Environment: envscope.Local, Workspace: "plan"},
		}))
		retainLinuxChild(t, e, "ip-1", "plan")
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "reset", "--own"), e.stderr.String())
		_, retained, err := envscope.NewRetainedStore(e.app.paths.Environments).Load(t.Context())
		require.NoError(t, err)
		assert.Len(t, retained, 1)
	})
	t.Run("reset --removed on another environment warns that only the controller can forget", func(t *testing.T) {
		e := newProgressApp(t)
		enrollThisMachine(t, e.app, addLinuxServer(t, e.app))
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "reset", "--removed"), e.stderr.String())
		assert.Contains(t, e.stdout.String(), "retained steps of removed children on other environments are kept: only the controller can forget them")
	})
}

func TestApp_progressResetRetainedBelow(t *testing.T) {
	t.Run("reset --removed also forgets retained steps under removed workspaces below the caller", func(t *testing.T) {
		e := newProgressApp(t)
		require.NoError(t, envscope.NewLedger(e.app.paths.Environments).Put(t.Context(), &envscope.Entry{
			Environment: linuxRef.ID, Workspace: "ip-9", Scope: []string{linuxRef.ID}, CreatedAt: testNow(),
			Parent: &envscope.Parent{Environment: envscope.Local, Workspace: "plan"},
		}))
		writeRemovedChild(t, e, testNow().Add(-time.Hour))
		retainLinuxChild(t, e, "ip-1", "gone")
		retainLinuxChild(t, e, "ip-2", "elsewhere")
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "reset", "--removed"), e.stderr.String())
		assert.InDelta(t, 2, jsonObject(t, jsonObjectOf(t, e.stdout.String())["reset"])["forgotten"], 0)
		_, retained, err := envscope.NewRetainedStore(e.app.paths.Environments).Load(t.Context())
		require.NoError(t, err)
		require.Len(t, retained, 1)
		assert.Equal(t, "ip-2", retained[0].Workspace)
	})
}

// atomicFixture is a reset's whole state: the caller's own record and
// forgotten.toml, two removed children, and a retained remote child under the
// caller.
type atomicFixture struct {
	e     *mockedApp
	store *machine.Store
}

func newAtomicFixture(t *testing.T) atomicFixture {
	t.Helper()
	e := newProgressApp(t)
	e.app.now = testNow
	require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "set", "--total", "4", "--done", "2", "--note", "tests"), e.stderr.String())
	store := machine.NewStore(e.app.paths.State)
	require.NoError(t, store.WriteForgotten("boss", "plan", &machine.Forgotten{ForgottenAt: testNow().Add(-time.Hour), By: "plan"}))
	require.NoError(t, envscope.NewLedger(e.app.paths.Environments).Put(t.Context(), &envscope.Entry{
		Environment: linuxRef.ID, Workspace: "ip-9", Scope: []string{linuxRef.ID}, CreatedAt: testNow(),
		Parent: &envscope.Parent{Environment: envscope.Local, Workspace: "plan"},
	}))
	writeRemovedChild(t, e, testNow().Add(-time.Hour))
	require.NoError(t, store.WriteProgress("boss", "gone2", &machine.Progress{Total: 2, Done: 2, UpdatedAt: testNow().Add(-time.Hour), Ancestors: []string{"plan", "boss"}}))
	retainLinuxChild(t, e, "ip-1", "plan")
	e.stdout.Reset()
	e.stderr.Reset()
	return atomicFixture{e: e, store: store}
}

// files is every regular file under the state and environments directories,
// by path, with its content.
func (f atomicFixture) files(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, root := range []string{f.e.app.paths.State, f.e.app.paths.Environments} {
		require.NoError(t, filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			data, err := os.ReadFile(path)
			out[path] = string(data)
			return err
		}))
	}
	return out
}

// lock makes dir refuse new files and removals until the test ends.
func lock(t *testing.T, dir string) {
	t.Helper()
	require.NoError(t, os.Chmod(dir, 0o500))
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
}

// failsUntouched runs ws machine progress reset with args and checks that it
// failed and left every file as it was.
func (f atomicFixture) failsUntouched(t *testing.T, want string, args ...string) {
	t.Helper()
	before := f.files(t)
	require.NotEqual(t, exitOK, runMachine(t, f.e, append([]string{"machine", "progress", "reset"}, args...)...))
	assert.Contains(t, f.e.stderr.String(), want)
	assert.Equal(t, before, f.files(t))
}

func TestApp_progressResetAtomic(t *testing.T) {
	t.Run("a failing retained step undoes your own reset and the forgotten markers, by default", func(t *testing.T) {
		f := newAtomicFixture(t)
		require.NoError(t, os.WriteFile(filepath.Join(f.e.app.paths.Environments, "retained.json"), []byte(`{"version":2}`), 0o600))
		f.failsUntouched(t, "retained steps")
		p, err := f.store.ReadProgress("boss", "plan")
		require.NoError(t, err)
		assert.Equal(t, 2, p.Done)
		assert.Equal(t, "tests", p.Note)
		assert.FileExists(t, filepath.Join(f.store.Dir("boss", "plan"), "forgotten.toml"))
		assert.NoFileExists(t, filepath.Join(f.store.Dir("boss", "gone"), "forgotten.toml"))
	})
	t.Run("a failing retained step undoes the forgotten markers with --removed", func(t *testing.T) {
		f := newAtomicFixture(t)
		require.NoError(t, os.WriteFile(filepath.Join(f.e.app.paths.Environments, "retained.json"), []byte(`{"version":2}`), 0o600))
		f.failsUntouched(t, "retained steps", "--removed")
	})
	t.Run("a failing first forgotten marker leaves the retained steps and your record alone", func(t *testing.T) {
		f := newAtomicFixture(t)
		lock(t, f.store.Dir("boss", "gone"))
		f.failsUntouched(t, "forgetting gone")
		_, retained, err := envscope.NewRetainedStore(f.e.app.paths.Environments).Load(t.Context())
		require.NoError(t, err)
		assert.Len(t, retained, 1)
	})
	t.Run("a failing later forgotten marker undoes the earlier one", func(t *testing.T) {
		f := newAtomicFixture(t)
		lock(t, f.store.Dir("boss", "gone2"))
		f.failsUntouched(t, "forgetting gone2", "--removed")
		assert.NoFileExists(t, filepath.Join(f.store.Dir("boss", "gone"), "forgotten.toml"))
	})
	t.Run("a failing reset of your own record undoes the forgotten markers", func(t *testing.T) {
		f := newAtomicFixture(t)
		lock(t, f.store.Dir("boss", "plan"))
		f.failsUntouched(t, "recording plan's progress")
		assert.NoFileExists(t, filepath.Join(f.store.Dir("boss", "gone"), "forgotten.toml"))
	})
	t.Run("a failing removal of your forgotten.toml undoes the other steps", func(t *testing.T) {
		f := newAtomicFixture(t)
		lock(t, f.store.Dir("boss", "plan"))
		f.failsUntouched(t, "forgotten.toml", "--removed")
		assert.NoFileExists(t, filepath.Join(f.store.Dir("boss", "gone"), "forgotten.toml"))
		assert.FileExists(t, filepath.Join(f.store.Dir("boss", "plan"), "forgotten.toml"))
	})
	t.Run("a reset stops waiting for retained.json when its context ends, and undoes the rest", func(t *testing.T) {
		f := newAtomicFixture(t)
		holdRetainedLock(t, f.e)
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()
		before := f.files(t)
		root := f.e.app.newRootCmd()
		var code int
		returnsWithin(t, "ws machine progress reset", func() {
			code = f.e.app.execute(ctx, root, []string{"machine", "progress", "reset"})
		})
		assert.NotEqual(t, exitOK, code)
		assert.Contains(t, f.e.stderr.String(), "locking retained steps")
		assert.Equal(t, before, f.files(t))
	})
	t.Run("a reset that succeeds changes every step", func(t *testing.T) {
		f := newAtomicFixture(t)
		require.Equal(t, exitOK, runMachine(t, f.e, "machine", "progress", "reset"), f.e.stderr.String())
		assert.InDelta(t, 3, jsonObject(t, jsonObjectOf(t, f.e.stdout.String())["reset"])["forgotten"], 0)
		p, err := f.store.ReadProgress("boss", "plan")
		require.NoError(t, err)
		assert.Equal(t, 0, p.Done)
		assert.NoFileExists(t, filepath.Join(f.store.Dir("boss", "plan"), "forgotten.toml"))
		_, retained, err := envscope.NewRetainedStore(f.e.app.paths.Environments).Load(t.Context())
		require.NoError(t, err)
		assert.Empty(t, retained)
	})
}

func TestResetUndo_rollback(t *testing.T) {
	t.Run("undoes newest first and returns the cause", func(t *testing.T) {
		var order []int
		var u resetUndo
		for i := range 3 {
			u.add(func() error { order = append(order, i); return nil })
		}
		cause := errors.New("boom")
		assert.Equal(t, cause, u.rollback(cause))
		assert.Equal(t, []int{2, 1, 0}, order)
	})
	t.Run("says the reset is partly applied when an undo fails, and still runs the rest", func(t *testing.T) {
		undone := false
		var u resetUndo
		u.add(func() error { undone = true; return nil })
		u.add(func() error { return errors.New("stuck") })
		cause := errors.New("boom")
		err := u.rollback(cause)
		require.ErrorIs(t, err, cause)
		require.ErrorContains(t, err, "partly applied")
		require.ErrorContains(t, err, "stuck")
		assert.True(t, undone)
	})
}
