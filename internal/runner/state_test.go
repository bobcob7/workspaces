package runner

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionapi "github.com/bobcob7/workspaces/internal/session"
)

func TestFiles_State(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 13, 18, 0, 0, 0, time.UTC)
	started := now.Add(-time.Hour)
	live := func(pid int) (time.Time, error) {
		if pid == 51234 {
			return started, nil
		}
		return time.Time{}, fmt.Errorf("reading process %d: %w", pid, fs.ErrNotExist)
	}
	t.Run("no status recorded 3 s ago is starting", func(t *testing.T) {
		files := FilesFor(t.TempDir(), "ws-1")
		state, pid, st := files.State(now, now.Add(-3*time.Second), &processReaderMock{StartTimeFunc: live})
		assert.Equal(t, "starting", state)
		assert.Zero(t, pid)
		assert.Nil(t, st)
	})
	t.Run("no status recorded 20 s ago is stopped", func(t *testing.T) {
		files := FilesFor(t.TempDir(), "ws-1")
		state, _, _ := files.State(now, now.Add(-20*time.Second), &processReaderMock{StartTimeFunc: live})
		assert.Equal(t, "stopped", state)
	})
	t.Run("a live pid with a matching start time is working", func(t *testing.T) {
		files := writeStatusFile(t, &Status{PID: 51234, ProcessStartedAt: started, State: "working", UpdatedAt: now})
		state, pid, st := files.State(now, now, &processReaderMock{StartTimeFunc: live})
		assert.Equal(t, "working", state)
		assert.Equal(t, 51234, pid)
		require.NotNil(t, st)
	})
	t.Run("a live pid with another start time is stopped", func(t *testing.T) {
		files := writeStatusFile(t, &Status{PID: 51234, ProcessStartedAt: started.Add(time.Minute), UpdatedAt: now})
		state, pid, _ := files.State(now, now, &processReaderMock{StartTimeFunc: live})
		assert.Equal(t, "stopped", state)
		assert.Zero(t, pid)
	})
	t.Run("an exit makes the run idle", func(t *testing.T) {
		exit := "done"
		files := writeStatusFile(t, &Status{PID: 51234, ProcessStartedAt: started, Exit: &exit, UpdatedAt: now})
		state, pid, st := files.State(now, now, &processReaderMock{StartTimeFunc: live})
		assert.Equal(t, "idle", state)
		assert.Zero(t, pid)
		assert.NotNil(t, st)
	})
	t.Run("a dead pid after a restart within 3 min is starting", func(t *testing.T) {
		files := writeStatusFile(t, &Status{PID: 999, Restarts: 1, UpdatedAt: now.Add(-time.Minute)})
		state, _, _ := files.State(now, now, &processReaderMock{StartTimeFunc: live})
		assert.Equal(t, "starting", state)
	})
	t.Run("a dead pid without a recent restart is stopped", func(t *testing.T) {
		files := writeStatusFile(t, &Status{PID: 999, Restarts: 1, UpdatedAt: now.Add(-10 * time.Minute)})
		state, _, _ := files.State(now, now, &processReaderMock{StartTimeFunc: live})
		assert.Equal(t, "stopped", state)
	})
	t.Run("a process that ESRCH says is gone is not working", func(t *testing.T) {
		files := writeStatusFile(t, &Status{PID: 999, UpdatedAt: now.Add(-10 * time.Minute)})
		gone := &processReaderMock{StartTimeFunc: func(int) (time.Time, error) { return time.Time{}, syscall.ESRCH }}
		state, pid, _ := files.State(now, now, gone)
		assert.Equal(t, "stopped", state)
		assert.Zero(t, pid)
	})
	t.Run("a start time that can't be read is unknown, not stopped", func(t *testing.T) {
		for name, cause := range map[string]error{
			"permission":  fs.ErrPermission,
			"descriptors": syscall.EMFILE,
			"parse":       errors.New("parsing /proc/999/stat"),
		} {
			t.Run(name, func(t *testing.T) {
				files := writeStatusFile(t, &Status{PID: 999, Restarts: 1, UpdatedAt: now.Add(-10 * time.Minute)})
				unreadable := &processReaderMock{StartTimeFunc: func(int) (time.Time, error) { return time.Time{}, cause }}
				state, pid, st := files.State(now, now, unreadable)
				assert.Equal(t, "unknown", state)
				assert.Zero(t, pid)
				assert.NotNil(t, st)
			})
		}
	})
	t.Run("invalid status JSON is unknown", func(t *testing.T) {
		files := FilesFor(t.TempDir(), "ws-1")
		require.NoError(t, os.MkdirAll(files.Dir, dirMode))
		require.NoError(t, os.WriteFile(filepath.Join(files.Dir, statusFile), []byte("{"), fileMode))
		state, _, st := files.State(now, now, &processReaderMock{StartTimeFunc: live})
		assert.Equal(t, "unknown", state)
		assert.Nil(t, st)
	})
}

// writeStatusFile writes st as the run's status.json and returns its files.
func writeStatusFile(t *testing.T, st *Status) Files {
	t.Helper()
	files := FilesFor(t.TempDir(), "ws-1")
	require.NoError(t, files.WriteStatus(st))
	return files
}

func TestStatus_JSON(t *testing.T) {
	t.Parallel()
	t.Run("a ws runner's status has none of the headless keys", func(t *testing.T) {
		t.Parallel()
		data, err := json.Marshal(Status{})
		require.NoError(t, err)
		for _, key := range []string{"child_pid", "child_started_at", "interrupted"} {
			assert.NotContains(t, string(data), key)
		}
	})
	t.Run("a headless status round-trips child and interrupted", func(t *testing.T) {
		t.Parallel()
		since := time.Date(2026, 12, 6, 1, 2, 3, 0, time.UTC)
		in := Status{ChildPID: 42, ChildStartedAt: since, Interrupted: &sessionapi.Interrupted{Step: 1, Since: since, Reason: "daemon_restart"}}
		data, err := json.Marshal(in)
		require.NoError(t, err)
		assert.Contains(t, string(data), `"child_pid":42`)
		var out Status
		require.NoError(t, json.Unmarshal(data, &out))
		assert.Equal(t, 42, out.ChildPID)
		assert.True(t, since.Equal(out.ChildStartedAt))
		assert.Equal(t, in.Interrupted, out.Interrupted)
	})
}
