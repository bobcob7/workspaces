package cli

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/config"
	"github.com/bobcob7/workspaces/internal/envproto"
	"github.com/bobcob7/workspaces/internal/lifetime"
	"github.com/bobcob7/workspaces/internal/machine"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// newProgressApp is newMachineApp, with the config loader handing out the
// temp state dir, since the commands load config themselves.
func newProgressApp(t *testing.T) *mockedApp {
	t.Helper()
	e := newMachineApp(t)
	e.app.configs = &configLoaderMock{
		LoadFunc: func(string) (config.Paths, config.Config, error) { return e.app.paths, config.Config{}, nil },
	}
	return e
}

// assertStoredProgress checks the caller's stored record, ignoring its
// version and time.
func assertStoredProgress(t *testing.T, e *mockedApp, want *machine.Progress) {
	t.Helper()
	got, err := machine.NewStore(e.app.paths.State).ReadProgress("boss", "plan")
	require.NoError(t, err)
	require.NotNil(t, got)
	got.Version, got.UpdatedAt = 0, time.Time{}
	assert.Equal(t, *want, *got)
}

func TestApp_machineProgress(t *testing.T) {
	t.Run("set records the caller's task and prints the tree", func(t *testing.T) {
		e := newProgressApp(t)
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "set", "--name", "build", "--total", "4"), e.stderr.String())
		out := jsonObjectOf(t, e.stdout.String())
		assert.Equal(t, "plan", out["id"])
		own := jsonObject(t, out["progress"])
		assert.Equal(t, "build", own["name"])
		assert.InDelta(t, 4, own["total"], 0)
		assert.InDelta(t, 0, own["done"], 0)
	})
	t.Run("set and step print the caller's progress and rollup, not the tree", func(t *testing.T) {
		e := newProgressApp(t)
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "set", "--name", "build", "--total", "4"), e.stderr.String())
		for _, args := range [][]string{{"step"}, {"set", "--note", "n"}} {
			e.stdout.Reset()
			require.Equal(t, exitOK, runMachine(t, e, append([]string{"machine", "progress"}, args...)...), e.stderr.String())
			out := jsonObjectOf(t, e.stdout.String())
			assert.NotContains(t, out, "tree")
			assert.ElementsMatch(t, []string{"id", "progress", "rollup", "warnings"}, mapKeys(out))
			assert.InDelta(t, 4, jsonObject(t, out["rollup"])["total"], 0)
		}
	})
	t.Run("step counts remote children in the rollup", func(t *testing.T) {
		e := newProgressApp(t)
		writeCallerScope(t, e.app.paths.State, linuxRef)
		child := remoteHelperChild(t)
		child.Rollup = &envproto.ScopeRollup{Total: 2, Done: 1}
		serveChildHost(t, e, []envproto.ScopeChild{child}, helperAnswer(t, remoteHelperRecord(t)))
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "set", "--name", "build", "--total", "4"), e.stderr.String())
		e.stdout.Reset()
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "step"), e.stderr.String())
		rollup := jsonObject(t, jsonObjectOf(t, e.stdout.String())["rollup"])
		assert.InDelta(t, 6, rollup["total"], 0)
		assert.InDelta(t, 2, rollup["done"], 0)
	})
	t.Run("set --total leaves done alone, and --done leaves total alone", func(t *testing.T) {
		e := newProgressApp(t)
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "set", "--total", "5", "--done", "2"))
		e.stdout.Reset()
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "set", "--total", "8"), e.stderr.String())
		own := jsonObject(t, jsonObjectOf(t, e.stdout.String())["progress"])
		assert.InDelta(t, 2, own["done"], 0)
		assert.InDelta(t, 8, own["total"], 0)
		e.stdout.Reset()
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "set", "--done", "3"), e.stderr.String())
		own = jsonObject(t, jsonObjectOf(t, e.stdout.String())["progress"])
		assert.InDelta(t, 8, own["total"], 0)
	})
	t.Run("step adds to done and keeps the name", func(t *testing.T) {
		e := newProgressApp(t)
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "set", "--name", "build", "--total", "4"))
		e.stdout.Reset()
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "step", "--by", "2", "--note", "tests"), e.stderr.String())
		own := jsonObject(t, jsonObjectOf(t, e.stdout.String())["progress"])
		assert.InDelta(t, 2, own["done"], 0)
		assert.Equal(t, "build", own["name"])
		assert.Equal(t, "tests", own["note"])
	})
	t.Run("step past total is progress_invalid", func(t *testing.T) {
		e := newProgressApp(t)
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "set", "--total", "1"))
		assert.Equal(t, exitUsage, runMachine(t, e, "machine", "progress", "step", "--by", "2"))
		assert.Contains(t, e.stderr.String(), "progress_invalid")
	})
	t.Run("set replaces a record that is invalid, so an agent can recover", func(t *testing.T) {
		e := newProgressApp(t)
		store := machine.NewStore(e.app.paths.State)
		require.NoError(t, store.WriteProgress("boss", "plan", &machine.Progress{Total: 1}))
		path := filepath.Join(store.Dir("boss", "plan"), "progress.toml")
		require.NoError(t, os.WriteFile(path, []byte("version = 1\ntotal = -3\n"), 0o600))
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "set", "--total", "2"), e.stderr.String())
		p, err := store.ReadProgress("boss", "plan")
		require.NoError(t, err)
		require.NotNil(t, p)
		assert.Equal(t, 2, p.Total)
	})
	t.Run("set --total below done is progress_invalid and leaves the record alone", func(t *testing.T) {
		e := newProgressApp(t)
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "set", "--name", "build", "--total", "4", "--done", "3"))
		assert.Equal(t, exitUsage, runMachine(t, e, "machine", "progress", "set", "--total", "2"))
		assert.Contains(t, e.stderr.String(), "progress_invalid")
		assertStoredProgress(t, e, &machine.Progress{Name: "build", Total: 4, Done: 3, Ancestors: []string{"boss"}})
	})
	t.Run("set --done above total is progress_invalid and leaves the record alone", func(t *testing.T) {
		e := newProgressApp(t)
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "set", "--name", "build", "--total", "4", "--done", "3"))
		assert.Equal(t, exitUsage, runMachine(t, e, "machine", "progress", "set", "--done", "5"))
		assert.Contains(t, e.stderr.String(), "progress_invalid")
		assertStoredProgress(t, e, &machine.Progress{Name: "build", Total: 4, Done: 3, Ancestors: []string{"boss"}})
	})
	t.Run("set --name empty clears the name and keeps the other fields", func(t *testing.T) {
		e := newProgressApp(t)
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "set", "--name", "build", "--total", "4", "--done", "1", "--note", "tests"))
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "set", "--name", ""), e.stderr.String())
		assertStoredProgress(t, e, &machine.Progress{Total: 4, Done: 1, Note: "tests", Ancestors: []string{"boss"}})
	})
	t.Run("set --note empty clears the note and keeps the other fields", func(t *testing.T) {
		e := newProgressApp(t)
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "set", "--name", "build", "--total", "4", "--done", "1", "--note", "tests"))
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "set", "--note", ""), e.stderr.String())
		assertStoredProgress(t, e, &machine.Progress{Name: "build", Total: 4, Done: 1, Ancestors: []string{"boss"}})
	})
	t.Run("set with no flag is usage", func(t *testing.T) {
		e := newProgressApp(t)
		assert.Equal(t, exitUsage, runMachine(t, e, "machine", "progress", "set"))
	})
	t.Run("step by zero is usage", func(t *testing.T) {
		e := newProgressApp(t)
		assert.Equal(t, exitUsage, runMachine(t, e, "machine", "progress", "step", "--by", "0"))
	})
	t.Run("show nests a child's progress under the caller's", func(t *testing.T) {
		e := newProgressApp(t)
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "set", "--name", "build", "--total", "2", "--done", "1"))
		tree := machineTree()
		e.store.ContainingFunc = func(string) (workspace.Workspace, error) { return tree[2], nil }
		e.app.getwd = func() (string, error) { return "/cfg/workspaces/a/x", nil }
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "set", "--name", "impl", "--total", "3", "--done", "3"))
		e.store.ContainingFunc = func(string) (workspace.Workspace, error) { return tree[1], nil }
		e.app.getwd = func() (string, error) { return "/cfg/workspaces/plan/x", nil }
		e.stdout.Reset()
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "show"), e.stderr.String())
		shown := jsonObjectOf(t, e.stdout.String())
		assert.Contains(t, shown, "rollup")
		root := jsonObject(t, shown["tree"])
		rollup := jsonObject(t, root["rollup"])
		assert.InDelta(t, 5, rollup["total"], 0)
		assert.InDelta(t, 4, rollup["done"], 0)
		assert.InDelta(t, 0.8, rollup["fraction"], 0.0001)
		children, ok := root["children"].([]any)
		require.True(t, ok)
		require.NotEmpty(t, children)
		child := jsonObject(t, children[0])
		assert.Equal(t, "a", child["id"])
		assert.Equal(t, "impl", jsonObject(t, child["progress"])["name"])
	})
	t.Run("show with nothing reported has a null fraction", func(t *testing.T) {
		e := newProgressApp(t)
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "show"), e.stderr.String())
		root := jsonObject(t, jsonObjectOf(t, e.stdout.String())["tree"])
		assert.Nil(t, jsonObject(t, root["rollup"])["fraction"])
	})
}

func TestApp_machineProgressWithResults(t *testing.T) {
	t.Run("a passing result finishes the declared steps", func(t *testing.T) {
		e := newProgressApp(t)
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "set", "--total", "4", "--done", "1"))
		require.NoError(t, e.app.runMachineResult("pass", "", ""))
		p, err := machine.NewStore(e.app.paths.State).ReadProgress("boss", "plan")
		require.NoError(t, err)
		require.NotNil(t, p)
		assert.Equal(t, 4, p.Done)
	})
	t.Run("a failing result leaves the steps where they were", func(t *testing.T) {
		e := newProgressApp(t)
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "set", "--total", "4", "--done", "1"))
		require.NoError(t, e.app.runMachineResult("fail", "", ""))
		p, err := machine.NewStore(e.app.paths.State).ReadProgress("boss", "plan")
		require.NoError(t, err)
		require.NotNil(t, p)
		assert.Equal(t, 1, p.Done)
	})
	t.Run("a passing result with no progress records none", func(t *testing.T) {
		e := newProgressApp(t)
		require.NoError(t, e.app.runMachineResult("pass", "", ""))
		p, err := machine.NewStore(e.app.paths.State).ReadProgress("boss", "plan")
		require.NoError(t, err)
		assert.Nil(t, p)
	})
	t.Run("an unreadable progress file is a warning, and the result is still recorded", func(t *testing.T) {
		e := newProgressApp(t)
		store := machine.NewStore(e.app.paths.State)
		require.NoError(t, store.WriteProgress("boss", "plan", &machine.Progress{Total: 1}))
		path := filepath.Join(store.Dir("boss", "plan"), "progress.toml")
		require.NoError(t, os.WriteFile(path, []byte("version = 1\ntotal = -3\n"), 0o600))
		require.Equal(t, exitOK, runMachine(t, e, "machine", "result", "pass"), e.stderr.String())
		out := jsonObjectOf(t, e.stdout.String())
		warnings, ok := out["warnings"].([]any)
		require.True(t, ok)
		require.Len(t, warnings, 1)
		assert.Contains(t, warnings[0], "couldn't finish plan's progress")
		rec, err := store.Read("boss", "plan")
		require.NoError(t, err)
		assert.NotNil(t, rec.Result)
	})
	t.Run("show counts a finished child that never reported as one step", func(t *testing.T) {
		e := newProgressApp(t)
		store := machine.NewStore(e.app.paths.State)
		require.NoError(t, store.WriteResult("boss", "a", &machine.Result{Verdict: "PASS", RecordedAt: testNow()}, nil))
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "show"), e.stderr.String())
		rollup := jsonObject(t, jsonObject(t, jsonObjectOf(t, e.stdout.String())["tree"])["rollup"])
		assert.InDelta(t, 1, rollup["total"], 0)
		assert.InDelta(t, 1, rollup["done"], 0)
	})
}

func mapKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

// writeRemovedChild writes the progress of gone, a child of plan that is no
// longer listed, with 4 of 4 steps done, under root boss, with ancestors plan
// and boss (ADR 0092).
func writeRemovedChild(t *testing.T, e *mockedApp, updated time.Time) {
	t.Helper()
	p := &machine.Progress{Total: 4, Done: 4, UpdatedAt: updated, Ancestors: []string{"plan", "boss"}}
	require.NoError(t, machine.NewStore(e.app.paths.State).WriteProgress("boss", "gone", p))
}

// childNamed is the child with id among the JSON children list.
func childNamed(t *testing.T, children any, id string) map[string]any {
	t.Helper()
	list, ok := children.([]any)
	require.True(t, ok)
	for _, c := range list {
		if node := jsonObject(t, c); node["id"] == id {
			return node
		}
	}
	require.Failf(t, "missing child", "no child %s", id)
	return nil
}

func TestApp_machineProgressRemoved(t *testing.T) {
	t.Run("show keeps a removed child's done steps in the rollup and marks the child removed", func(t *testing.T) {
		e := newProgressApp(t)
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "set", "--total", "2", "--done", "1"))
		writeRemovedChild(t, e, testNow())
		e.stdout.Reset()
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "show"), e.stderr.String())
		tree := jsonObject(t, jsonObjectOf(t, e.stdout.String())["tree"])
		rollup := jsonObject(t, tree["rollup"])
		assert.InDelta(t, 6, rollup["total"], 0)
		assert.InDelta(t, 5, rollup["done"], 0)
		assert.InDelta(t, 4, rollup["retained"], 0)
		gone := childNamed(t, tree["children"], "gone")
		assert.Equal(t, true, gone["removed"])
		assert.InDelta(t, 4, jsonObject(t, gone["rollup"])["retained"], 0)
		assert.Equal(t, false, childNamed(t, tree["children"], "a")["removed"])
	})
	t.Run("ws list rolls a removed child's done steps into its parent", func(t *testing.T) {
		e := newProgressApp(t)
		writeRemovedChild(t, e, testNow())
		var entries []lifetime.Entry
		for _, w := range machineTree() {
			entries = append(entries, lifetime.Entry{Workspace: w})
		}
		out, err := e.app.listedWorkspaces(entries, nil, nil)
		require.NoError(t, err)
		var plan *listWorkspaceJSON
		for i := range out {
			if out[i].ID != nil && *out[i].ID == "plan" {
				plan = &out[i]
			}
		}
		require.NotNil(t, plan)
		require.NotNil(t, plan.Rollup)
		assert.InDelta(t, 4, plan.Rollup.Retained, 0)
		assert.InDelta(t, 4, plan.Rollup.Done, 0)
	})
	t.Run("set records the caller's ancestors, nearest first", func(t *testing.T) {
		e := newProgressApp(t)
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "set", "--total", "2"), e.stderr.String())
		p, err := machine.NewStore(e.app.paths.State).ReadProgress("boss", "plan")
		require.NoError(t, err)
		require.NotNil(t, p)
		assert.Equal(t, []string{"boss"}, p.Ancestors)
	})
	t.Run("set prints the rollup's retained steps", func(t *testing.T) {
		e := newProgressApp(t)
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "set", "--total", "2"), e.stderr.String())
		rollup := jsonObject(t, jsonObjectOf(t, e.stdout.String())["rollup"])
		assert.InDelta(t, 0, rollup["retained"], 0)
	})
	t.Run("set deletes the caller's own forgotten.toml", func(t *testing.T) {
		e := newProgressApp(t)
		store := machine.NewStore(e.app.paths.State)
		require.NoError(t, store.WriteForgotten("boss", "plan", &machine.Forgotten{ForgottenAt: testNow(), By: "boss"}))
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "set", "--total", "2"), e.stderr.String())
		_, err := os.Stat(filepath.Join(store.Dir("boss", "plan"), "forgotten.toml"))
		assert.ErrorIs(t, err, os.ErrNotExist)
	})
}

func TestApp_childProgressRemoved(t *testing.T) {
	t.Run("a child's rollup keeps the steps of its removed children", func(t *testing.T) {
		e := newProgressApp(t)
		writeRemovedChild(t, e, testNow())
		progress, rollup := e.app.childProgress(machine.NewStore(e.app.paths.State), "boss", machineTree(), "plan", nil)
		assert.Nil(t, progress)
		require.NotNil(t, rollup)
		assert.InDelta(t, 4, rollup.Total, 0)
		assert.InDelta(t, 4, rollup.Done, 0)
		assert.InDelta(t, 4, rollup.Retained, 0)
	})
}

func TestAddRollup(t *testing.T) {
	t.Run("sums retained steps with done", func(t *testing.T) {
		got := addRollup(rollupJSON{Total: 4, Done: 4, Retained: 4}, rollupJSON{Total: 2, Done: 1})
		assert.Equal(t, 6, got.Total)
		assert.Equal(t, 5, got.Done)
		assert.Equal(t, 4, got.Retained)
	})
	t.Run("caps retained at done", func(t *testing.T) {
		got := addRollup(rollupJSON{Total: 1, Done: 1, Retained: 1}, rollupJSON{Total: 1, Done: 0, Retained: 5})
		assert.Equal(t, 2, got.Total)
		assert.Equal(t, 1, got.Done)
		assert.Equal(t, 1, got.Retained)
	})
}
