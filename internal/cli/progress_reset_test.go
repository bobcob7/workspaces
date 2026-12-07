package cli

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/machine"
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
	t.Run("reset deletes the caller's own forgotten.toml", func(t *testing.T) {
		e := newProgressApp(t)
		store := machine.NewStore(e.app.paths.State)
		require.NoError(t, store.WriteForgotten("boss", "plan", &machine.Forgotten{ForgottenAt: testNow(), By: "boss"}))
		require.Equal(t, exitOK, runMachine(t, e, "machine", "progress", "reset"), e.stderr.String())
		_, err := os.Stat(filepath.Join(store.Dir("boss", "plan"), "forgotten.toml"))
		assert.ErrorIs(t, err, os.ErrNotExist)
	})
}
