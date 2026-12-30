package daemon

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/config"
	"github.com/bobcob7/workspaces/internal/machine"
	"github.com/bobcob7/workspaces/internal/runner"
	"github.com/bobcob7/workspaces/internal/session"
)

var (
	testNow       = time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC)
	testStartedAt = testNow.Add(-time.Hour)
)

// fakeClock is the supervisor's clock, moved by the test.
type fakeClock struct{ now time.Time }

func (c *fakeClock) Now() time.Time { return c.now }

// procTable is the operating system's process table as a test sees it:
// which pids are alive, all of them started at testStartedAt.
type procTable struct {
	alive   map[int]bool
	nextPID int
}

func newProcTable() *procTable {
	return &procTable{alive: map[int]bool{}, nextPID: 100}
}

func (p *procTable) reader() *processReaderMock {
	return &processReaderMock{StartTimeFunc: func(pid int) (time.Time, error) {
		if p.alive[pid] {
			return testStartedAt, nil
		}
		return time.Time{}, fmt.Errorf("reading process %d: %w", pid, fs.ErrNotExist)
	}}
}

// spawn is a new live pid.
func (p *procTable) spawn() int {
	p.nextPID++
	p.alive[p.nextPID] = true
	return p.nextPID
}

// sessionFixture is one workspace's runner session under a temporary state
// directory, with the clock and process table its supervisor uses.
type sessionFixture struct {
	t     *testing.T
	id    string
	files runner.Files
	clock *fakeClock
	procs *procTable
}

func newSessionFixture(t *testing.T) *sessionFixture {
	t.Helper()
	state := t.TempDir()
	files := runner.FilesFor(state, "ws-1")
	run := runner.Run{Version: 1, Session: "rn-1", Role: "implementer", MaxSteps: 80, CreatedAt: testNow.Add(-2 * time.Hour)}
	require.NoError(t, files.WriteRun(&run))
	return &sessionFixture{t: t, id: "ws-1", files: files, clock: &fakeClock{now: testNow}, procs: newProcTable()}
}

func (f *sessionFixture) stateDir() string {
	return filepath.Dir(filepath.Dir(f.files.Dir))
}

// writeStatus writes status.json for a runner at pid, started at testStartedAt.
func (f *sessionFixture) writeStatus(pid int, mutate func(*runner.Status)) {
	f.t.Helper()
	// UpdatedAt is old, so a dead runner isn't held in the restart window.
	st := runner.Status{Session: "rn-1", PID: pid, ProcessStartedAt: testStartedAt, State: "working", UpdatedAt: testStartedAt}
	if mutate != nil {
		mutate(&st)
	}
	require.NoError(f.t, f.files.WriteStatus(&st))
}

// starter starts a runner the way the real one does: a new pid, and a
// status.json that names it, keeping the restarts already counted.
func (f *sessionFixture) starter() *processStarterMock {
	return &processStarterMock{
		StartFunc: func(_ string, _ []string, _, _ string, _ []string) (int, error) {
			pid := f.procs.spawn()
			f.writeStatus(pid, func(st *runner.Status) {
				if prev, err := f.files.ReadStatus(); err == nil {
					st.Restarts = prev.Restarts
				}
			})
			return pid, nil
		},
		SignalFunc: func(int, syscall.Signal) error { return nil },
	}
}

func (f *sessionFixture) supervisor(starter processStarter, opts func(*SupervisorConfig)) *Supervisor {
	return f.supervisorWith(starter, nil, opts)
}

func (f *sessionFixture) supervisorWith(starter processStarter, headless headlessSessions, opts func(*SupervisorConfig)) *Supervisor {
	cfg := SupervisorConfig{
		StateDir:      f.stateDir(),
		ConfigDir:     f.t.TempDir(),
		Exe:           "ws",
		BaseEnv:       []string{"PATH=/usr/bin"},
		LoadConfig:    func() (config.Config, error) { return config.Config{}, nil },
		Poll:          time.Second,
		Backoff:       []time.Duration{5 * time.Second, 30 * time.Second, 2 * time.Minute},
		ResumeOnStart: true,
		StartWait:     100 * time.Millisecond,
		StopWait:      50 * time.Millisecond,
		Now:           f.clock.Now,
		Store:         &RunnerRecordsMock{},
	}
	if opts != nil {
		opts(&cfg)
	}
	return NewSupervisor(cfg, f.procs.reader(), starter, headless, discardLog())
}

func (f *sessionFixture) readStatus() runner.Status {
	f.t.Helper()
	st, err := f.files.ReadStatus()
	require.NoError(f.t, err)
	return st
}

// expectWaiters reports each Start or Stop that holds an in-flight start and is
// about to wait on it, and returns a func that blocks until n have.
func expectWaiters(t *testing.T, sup *Supervisor, n int) func() {
	t.Helper()
	waiting := make(chan struct{}, n+4)
	sup.onWait = func() { waiting <- struct{}{} }
	return func() {
		t.Helper()
		for range n {
			select {
			case <-waiting:
			case <-time.After(5 * time.Second):
				t.Fatal("a waiter never reached the in-flight start")
			}
		}
	}
}

func TestSupervisor_Reconcile(t *testing.T) {
	t.Parallel()
	t.Run("adopts a live runner", func(t *testing.T) {
		f := newSessionFixture(t)
		f.procs.alive[7] = true
		f.writeStatus(7, nil)
		sup := f.supervisor(&processStarterMock{}, nil)
		require.NoError(t, sup.Reconcile(t.Context()))
		runners := sup.Runners()
		require.Len(t, runners, 1)
		assert.Equal(t, RunnerStatus{Workspace: "ws-1", Session: "rn-1", PID: 7, State: "working", Adopted: true}, runners[0])
		assert.False(t, sup.Idle())
	})
	t.Run("resumes a stopped runner with --resume", func(t *testing.T) {
		f := newSessionFixture(t)
		f.writeStatus(7, nil)
		starter := f.starter()
		sup := f.supervisor(starter, nil)
		require.NoError(t, sup.Reconcile(t.Context()))
		require.Len(t, starter.StartCalls(), 1)
		assert.Contains(t, starter.StartCalls()[0].Args, "--resume")
		assert.Equal(t, 1, f.readStatus().Restarts)
		assert.Equal(t, "working", sup.Runners()[0].State)
	})
	t.Run("leaves a stopped runner when resume_on_start is off", func(t *testing.T) {
		f := newSessionFixture(t)
		f.writeStatus(7, nil)
		starter := f.starter()
		sup := f.supervisor(starter, func(c *SupervisorConfig) { c.ResumeOnStart = false })
		require.NoError(t, sup.Reconcile(t.Context()))
		assert.Empty(t, starter.StartCalls())
		assert.Empty(t, sup.Runners())
	})
	t.Run("a runner still starting is held as starting with no pid, not as working", func(t *testing.T) {
		f := newSessionFixture(t)
		run, err := f.files.ReadRun()
		require.NoError(t, err)
		run.CreatedAt = testNow.Add(-time.Second)
		require.NoError(t, f.files.WriteRun(&run))
		starter := f.starter()
		sup := f.supervisor(starter, nil)
		require.NoError(t, sup.Reconcile(t.Context()))
		require.Len(t, sup.Runners(), 1)
		assert.Equal(t, RunnerStatus{Workspace: "ws-1", Session: "rn-1", State: "starting"}, sup.Runners()[0])
		kept, _ := sup.StopAll(t.Context(), true)
		assert.Empty(t, kept)
		assert.Empty(t, starter.StartCalls())
	})
	t.Run("leaves a finished runner", func(t *testing.T) {
		f := newSessionFixture(t)
		exit := "stopped"
		f.writeStatus(7, func(st *runner.Status) { st.Exit = &exit })
		starter := f.starter()
		sup := f.supervisor(starter, nil)
		require.NoError(t, sup.Reconcile(t.Context()))
		assert.Empty(t, starter.StartCalls())
		assert.True(t, sup.Idle())
	})
	t.Run("a state directory that doesn't exist is fine", func(t *testing.T) {
		sup := NewSupervisor(SupervisorConfig{StateDir: filepath.Join(t.TempDir(), "missing")}, &processReaderMock{}, &processStarterMock{}, nil, discardLog())
		require.NoError(t, sup.Reconcile(t.Context()))
		assert.True(t, sup.Idle())
	})
}

func TestSupervisor_Start(t *testing.T) {
	t.Parallel()
	t.Run("a workspace without a runner session is workspace_not_found", func(t *testing.T) {
		f := newSessionFixture(t)
		sup := f.supervisor(&processStarterMock{}, nil)
		_, err := sup.Start(t.Context(), "ws-missing", false)
		assertRemoteCode(t, err, "workspace_not_found")
	})
	t.Run("a runner that writes no status is runner_failed with its log", func(t *testing.T) {
		f := newSessionFixture(t)
		starter := &processStarterMock{
			StartFunc:  func(string, []string, string, string, []string) (int, error) { return 5, nil },
			SignalFunc: func(int, syscall.Signal) error { return nil },
		}
		sup := f.supervisor(starter, nil)
		_, err := sup.Start(t.Context(), "ws-1", false)
		assertRemoteCode(t, err, "runner_failed")
		remote, ok := errors.AsType[*RemoteError](err)
		require.True(t, ok)
		assert.Equal(t, f.files.Log(), remote.Details["log"])
		require.Len(t, starter.SignalCalls(), 1)
		assert.Equal(t, syscall.SIGTERM, starter.SignalCalls()[0].Sig)
		assert.Empty(t, sup.Runners())
	})
	t.Run("builds the environment and passes the secret names", func(t *testing.T) {
		f := newSessionFixture(t)
		configDir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(configDir, config.SecretsFile), []byte("WS_ENDPOINT_TOKEN_GPU=s3cret\n"), 0o600))
		starter := f.starter()
		sup := f.supervisor(starter, func(c *SupervisorConfig) { c.ConfigDir = configDir })
		pid, err := sup.Start(t.Context(), "ws-1", false)
		require.NoError(t, err)
		assert.Equal(t, 101, pid)
		call := starter.StartCalls()[0]
		assert.Equal(t, []string{"runner", "run", "ws-1"}, call.Args)
		assert.Equal(t, f.files.Dir, call.Dir)
		assert.Equal(t, f.files.Log(), call.LogPath)
		assert.Contains(t, call.Env, "WS_ENDPOINT_TOKEN_GPU=s3cret")
		assert.Contains(t, call.Env, "WS_RUNNER=ws")
		assert.Contains(t, call.Env, "WS_WORKSPACE=ws-1")
		assert.Contains(t, call.Env, "WS_CONFIG_DIR="+configDir)
		assert.Contains(t, call.Env, "WS_RUNNER_SECRET_NAMES=WS_ENDPOINT_TOKEN_GPU")
		assert.Contains(t, call.Env, "PATH=/usr/bin")
	})
	t.Run("a working runner is returned rather than started again", func(t *testing.T) {
		f := newSessionFixture(t)
		starter := f.starter()
		sup := f.supervisor(starter, nil)
		first, err := sup.Start(t.Context(), "ws-1", false)
		require.NoError(t, err)
		second, err := sup.Start(t.Context(), "ws-1", false)
		require.NoError(t, err)
		assert.Equal(t, first, second)
		assert.Len(t, starter.StartCalls(), 1)
	})
	t.Run("a start after a stop clears the stop file before the runner starts", func(t *testing.T) {
		f := newSessionFixture(t)
		starter := f.starter()
		sup := f.supervisor(starter, nil)
		_, err := sup.Start(t.Context(), "ws-1", false)
		require.NoError(t, err)
		stopped, err := sup.Stop(t.Context(), "ws-1")
		require.NoError(t, err)
		require.True(t, stopped)
		require.FileExists(t, filepath.Join(f.files.Dir, "stop"))
		startProcess := starter.StartFunc
		starter.StartFunc = func(exe string, args []string, dir, logPath string, env []string) (int, error) {
			assert.NoFileExists(t, filepath.Join(f.files.Dir, "stop"))
			return startProcess(exe, args, dir, logPath, env)
		}
		_, err = sup.Start(t.Context(), "ws-1", true)
		require.NoError(t, err)
		assert.Contains(t, starter.StartCalls()[1].Args, "--resume")
	})
	t.Run("a cancelled context ends the wait for status promptly and stops the new process", func(t *testing.T) {
		f := newSessionFixture(t)
		starter := &processStarterMock{
			StartFunc:  func(string, []string, string, string, []string) (int, error) { return 5, nil },
			SignalFunc: func(int, syscall.Signal) error { return nil },
		}
		sup := f.supervisor(starter, func(c *SupervisorConfig) { c.StartWait = time.Minute })
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() {
			_, err := sup.Start(ctx, "ws-1", false)
			done <- err
		}()
		require.Eventually(t, func() bool { return len(starter.StartCalls()) == 1 }, 5*time.Second, time.Millisecond)
		cancel()
		select {
		case err := <-done:
			require.ErrorIs(t, err, context.Canceled)
		case <-time.After(5 * time.Second):
			t.Fatal("Start kept waiting after its context ended")
		}
		require.Len(t, starter.SignalCalls(), 1)
		assert.Equal(t, syscall.SIGTERM, starter.SignalCalls()[0].Sig)
		assert.Empty(t, sup.Runners())
	})
	t.Run("Runners, Idle and poll are not blocked during a slow start", func(t *testing.T) {
		f := newSessionFixture(t)
		starter := &processStarterMock{
			StartFunc:  func(string, []string, string, string, []string) (int, error) { return 5, nil },
			SignalFunc: func(int, syscall.Signal) error { return nil },
		}
		sup := f.supervisor(starter, func(c *SupervisorConfig) { c.StartWait = time.Minute })
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() {
			_, err := sup.Start(ctx, "ws-1", false)
			done <- err
		}()
		require.Eventually(t, func() bool { return len(starter.StartCalls()) == 1 }, 5*time.Second, time.Millisecond)
		free := make(chan struct{})
		go func() {
			sup.Runners()
			sup.Idle()
			sup.poll(t.Context())
			close(free)
		}()
		select {
		case <-free:
		case <-time.After(5 * time.Second):
			t.Fatal("the supervisor's lock was held while a start waited")
		}
		cancel()
		require.ErrorIs(t, <-done, context.Canceled)
	})
	t.Run("a second start for a workspace already starting returns the first's runner", func(t *testing.T) {
		f := newSessionFixture(t)
		release := make(chan struct{})
		starter := f.starter()
		startProcess := starter.StartFunc
		starter.StartFunc = func(exe string, args []string, dir, logPath string, env []string) (int, error) {
			<-release
			return startProcess(exe, args, dir, logPath, env)
		}
		sup := f.supervisor(starter, nil)
		secondWaiting := expectWaiters(t, sup, 1)
		pids := make(chan int, 2)
		start := func() {
			pid, err := sup.Start(t.Context(), "ws-1", false)
			assert.NoError(t, err)
			pids <- pid
		}
		go start()
		require.Eventually(t, func() bool { return len(starter.StartCalls()) == 1 }, 5*time.Second, time.Millisecond)
		go start()
		secondWaiting()
		close(release)
		first, second := <-pids, <-pids
		assert.Equal(t, first, second)
		assert.Len(t, starter.StartCalls(), 1)
	})
	t.Run("a runner already working after a daemon restart is returned, not started again", func(t *testing.T) {
		f := newSessionFixture(t)
		f.procs.alive[7] = true
		f.writeStatus(7, nil)
		starter := f.starter()
		sup := f.supervisor(starter, nil)
		pid, err := sup.Start(t.Context(), "ws-1", false)
		require.NoError(t, err)
		assert.Equal(t, 7, pid)
		assert.Empty(t, starter.StartCalls())
		require.Len(t, sup.Runners(), 1)
		assert.Equal(t, 7, sup.Runners()[0].PID)
	})
	t.Run("a runner left working by a stop that timed out is returned, not started again", func(t *testing.T) {
		f := newSessionFixture(t)
		starter := f.starter()
		sup := f.supervisor(starter, func(c *SupervisorConfig) { c.StopWait = time.Minute })
		first, err := sup.Start(t.Context(), "ws-1", false)
		require.NoError(t, err)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, err = sup.Stop(ctx, "ws-1")
		require.ErrorIs(t, err, context.Canceled)
		second, err := sup.Start(t.Context(), "ws-1", false)
		require.NoError(t, err)
		assert.Equal(t, first, second)
		assert.Len(t, starter.StartCalls(), 1)
	})
	t.Run("a runner still starting is runner_starting, not a second runner", func(t *testing.T) {
		f := newSessionFixture(t)
		run, err := f.files.ReadRun()
		require.NoError(t, err)
		run.CreatedAt = testNow.Add(-time.Second)
		require.NoError(t, f.files.WriteRun(&run))
		starter := f.starter()
		sup := f.supervisor(starter, nil)
		require.NoError(t, sup.Reconcile(t.Context()))
		_, err = sup.Start(t.Context(), "ws-1", false)
		assertRemoteCode(t, err, "runner_starting")
		assert.Empty(t, starter.StartCalls())
	})
	t.Run("a new run no one has launched is started", func(t *testing.T) {
		f := newSessionFixture(t)
		run, err := f.files.ReadRun()
		require.NoError(t, err)
		run.CreatedAt = testNow.Add(-time.Second)
		require.NoError(t, f.files.WriteRun(&run))
		starter := f.starter()
		sup := f.supervisor(starter, nil)
		_, err = sup.Start(t.Context(), "ws-1", false)
		require.NoError(t, err)
		assert.Len(t, starter.StartCalls(), 1)
	})
	t.Run("a runner whose process can't be read is runner_state_unknown", func(t *testing.T) {
		f := newSessionFixture(t)
		f.procs.alive[7] = true
		f.writeStatus(7, nil)
		starter := f.starter()
		sup := f.supervisor(starter, nil)
		sup.procs = &processReaderMock{StartTimeFunc: func(int) (time.Time, error) { return time.Time{}, fs.ErrPermission }}
		_, err := sup.Start(t.Context(), "ws-1", false)
		assertRemoteCode(t, err, "runner_state_unknown")
		assert.Empty(t, starter.StartCalls())
	})
	t.Run("a runner that died inside the restart window starts again", func(t *testing.T) {
		f := newSessionFixture(t)
		f.writeStatus(7, func(st *runner.Status) {
			st.Restarts = 1
			st.UpdatedAt = testNow.Add(-time.Minute)
		})
		starter := f.starter()
		sup := f.supervisor(starter, nil)
		_, err := sup.Start(t.Context(), "ws-1", false)
		require.NoError(t, err)
		assert.Len(t, starter.StartCalls(), 1)
	})
	t.Run("a waiter whose context is alive starts the runner when the first caller's ends", func(t *testing.T) {
		f := newSessionFixture(t)
		starter := f.starter()
		startProcess := starter.StartFunc
		starter.StartFunc = func(exe string, args []string, dir, logPath string, env []string) (int, error) {
			if len(starter.StartCalls()) == 1 {
				return 5, nil // the first start never writes status.json
			}
			return startProcess(exe, args, dir, logPath, env)
		}
		sup := f.supervisor(starter, func(c *SupervisorConfig) { c.StartWait = time.Minute })
		waiterWaiting := expectWaiters(t, sup, 1)
		firstCtx, cancelFirst := context.WithCancel(t.Context())
		firstDone := make(chan error, 1)
		go func() {
			_, err := sup.Start(firstCtx, "ws-1", false)
			firstDone <- err
		}()
		require.Eventually(t, func() bool { return len(starter.StartCalls()) == 1 }, 5*time.Second, time.Millisecond)
		type answer struct {
			pid int
			err error
		}
		waiter := make(chan answer, 1)
		go func() {
			pid, err := sup.Start(t.Context(), "ws-1", false)
			waiter <- answer{pid, err}
		}()
		waiterWaiting()
		cancelFirst()
		require.ErrorIs(t, <-firstDone, context.Canceled)
		select {
		case got := <-waiter:
			require.NoError(t, got.err)
			assert.Equal(t, 101, got.pid)
		case <-time.After(5 * time.Second):
			t.Fatal("the waiter never got an answer")
		}
		assert.Len(t, starter.StartCalls(), 2)
	})
	t.Run("a shared start that keeps ending with a context error is retried once, not forever", func(t *testing.T) {
		f := newSessionFixture(t)
		starter := f.starter()
		sup := f.supervisor(starter, nil)
		call := &startCall{done: make(chan struct{}), err: fmt.Errorf("waiting for runner: %w", context.DeadlineExceeded)}
		close(call.done)
		sup.mu.Lock()
		sup.starting["ws-1"] = call
		sup.mu.Unlock()
		t.Cleanup(func() {
			sup.mu.Lock()
			delete(sup.starting, "ws-1")
			sup.mu.Unlock()
		})
		done := make(chan error, 1)
		go func() {
			_, err := sup.Start(t.Context(), "ws-1", false)
			done <- err
		}()
		select {
		case err := <-done:
			require.ErrorIs(t, err, context.DeadlineExceeded)
		case <-time.After(2 * time.Second):
			t.Fatal("Start kept retrying a start that ended with a context error")
		}
		assert.Empty(t, starter.StartCalls())
	})
}

func TestSupervisor_Stop(t *testing.T) {
	t.Parallel()
	t.Run("a workspace without a runner session is workspace_not_found", func(t *testing.T) {
		f := newSessionFixture(t)
		sup := f.supervisor(&processStarterMock{}, nil)
		_, err := sup.Stop(t.Context(), "ws-missing")
		assertRemoteCode(t, err, "workspace_not_found")
	})
	t.Run("a finished runner is left alone and reports false", func(t *testing.T) {
		f := newSessionFixture(t)
		exit := "crashed"
		f.writeStatus(7, func(st *runner.Status) { st.Exit = &exit })
		starter := &processStarterMock{SignalFunc: func(int, syscall.Signal) error { return nil }}
		sup := f.supervisor(starter, nil)
		stopped, err := sup.Stop(t.Context(), "ws-1")
		require.NoError(t, err)
		assert.False(t, stopped)
		assert.Empty(t, starter.SignalCalls())
		assert.NoFileExists(t, filepath.Join(f.files.Dir, "stop"))
	})
	t.Run("a working runner gets the stop file and SIGTERM, and exits", func(t *testing.T) {
		f := newSessionFixture(t)
		f.procs.alive[7] = true
		f.writeStatus(7, nil)
		exit := "stopped"
		starter := &processStarterMock{SignalFunc: func(int, syscall.Signal) error {
			f.procs.alive[7] = false
			f.writeStatus(7, func(st *runner.Status) { st.Exit = &exit })
			return nil
		}}
		sup := f.supervisor(starter, nil)
		require.NoError(t, sup.Reconcile(t.Context()))
		stopped, err := sup.Stop(t.Context(), "ws-1")
		require.NoError(t, err)
		assert.True(t, stopped)
		assert.FileExists(t, filepath.Join(f.files.Dir, "stop"))
		require.Len(t, starter.SignalCalls(), 1)
		assert.Equal(t, syscall.SIGTERM, starter.SignalCalls()[0].Sig)
		assert.Equal(t, 7, starter.SignalCalls()[0].Pgid)
		assert.True(t, sup.Idle())
	})
	t.Run("a runner still alive after the stop wait is killed and finalized as stopped", func(t *testing.T) {
		f := newSessionFixture(t)
		f.procs.alive[7] = true
		f.writeStatus(7, nil)
		starter := &processStarterMock{SignalFunc: func(int, syscall.Signal) error { return nil }}
		sup := f.supervisor(starter, nil)
		require.NoError(t, sup.Reconcile(t.Context()))
		stopped, err := sup.Stop(t.Context(), "ws-1")
		require.NoError(t, err)
		assert.True(t, stopped)
		require.Len(t, starter.SignalCalls(), 2)
		assert.Equal(t, syscall.SIGKILL, starter.SignalCalls()[1].Sig)
		st := f.readStatus()
		require.NotNil(t, st.Exit)
		assert.Equal(t, "stopped", *st.Exit)
		assert.FileExists(t, filepath.Join(f.files.Dir, "usage.json"))
	})
	t.Run("a runner that died without an exit is finalized as stopped", func(t *testing.T) {
		f := newSessionFixture(t)
		f.writeStatus(7, nil)
		starter := &processStarterMock{SignalFunc: func(int, syscall.Signal) error { return nil }}
		sup := f.supervisor(starter, nil)
		stopped, err := sup.Stop(t.Context(), "ws-1")
		require.NoError(t, err)
		assert.True(t, stopped)
		assert.Empty(t, starter.SignalCalls())
		st := f.readStatus()
		require.NotNil(t, st.Exit)
		assert.Equal(t, "stopped", *st.Exit)
	})
	t.Run("a cancelled context ends the wait for the exit without killing the runner", func(t *testing.T) {
		f := newSessionFixture(t)
		f.procs.alive[7] = true
		f.writeStatus(7, nil)
		starter := &processStarterMock{SignalFunc: func(int, syscall.Signal) error { return nil }}
		sup := f.supervisor(starter, func(c *SupervisorConfig) { c.StopWait = time.Minute })
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() {
			_, err := sup.Stop(ctx, "ws-1")
			done <- err
		}()
		require.Eventually(t, func() bool { return len(starter.SignalCalls()) == 1 }, 5*time.Second, time.Millisecond)
		cancel()
		select {
		case err := <-done:
			require.ErrorIs(t, err, context.Canceled)
		case <-time.After(5 * time.Second):
			t.Fatal("Stop kept waiting after its context ended")
		}
		require.Len(t, starter.SignalCalls(), 1)
		assert.Equal(t, syscall.SIGTERM, starter.SignalCalls()[0].Sig)
		assert.FileExists(t, filepath.Join(f.files.Dir, "stop"))
	})
	t.Run("a stop that only wrote the stop file leaves the runner tracked", func(t *testing.T) {
		f := newSessionFixture(t)
		f.procs.alive[7] = true
		f.writeStatus(7, nil)
		sup := f.supervisor(&processStarterMock{SignalFunc: func(int, syscall.Signal) error { return nil }}, func(c *SupervisorConfig) { c.StopWait = time.Minute })
		require.NoError(t, sup.Reconcile(t.Context()))
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, err := sup.Stop(ctx, "ws-1")
		require.ErrorIs(t, err, context.Canceled)
		require.Len(t, sup.Runners(), 1)
		assert.Equal(t, 7, sup.Runners()[0].PID)
		assert.False(t, sup.Idle())
	})
	t.Run("a stop whose context ends while a start is in flight returns the context's error and touches nothing", func(t *testing.T) {
		f := newSessionFixture(t)
		f.procs.alive[7] = true
		f.writeStatus(7, nil)
		starter := &processStarterMock{SignalFunc: func(int, syscall.Signal) error { return nil }}
		sup := f.supervisor(starter, nil)
		require.NoError(t, sup.Reconcile(t.Context()))
		sup.mu.Lock()
		sup.starting["ws-1"] = &startCall{done: make(chan struct{})}
		sup.mu.Unlock()
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		stopped, err := sup.Stop(ctx, "ws-1")
		require.ErrorIs(t, err, context.Canceled)
		assert.False(t, stopped)
		assert.Empty(t, starter.SignalCalls())
		assert.NoFileExists(t, filepath.Join(f.files.Dir, "stop"))
		sup.mu.Lock()
		defer sup.mu.Unlock()
		assert.False(t, sup.runners["ws-1"].stopping)
	})
	t.Run("a stop waits for a start that began while it waited for the one before", func(t *testing.T) {
		f := newSessionFixture(t)
		f.procs.alive[7] = true
		f.writeStatus(7, nil)
		second := &startCall{done: make(chan struct{})}
		first := &startCall{done: make(chan struct{})}
		secondDoneAtSignal := make(chan bool, 4)
		starter := &processStarterMock{SignalFunc: func(int, syscall.Signal) error {
			select {
			case <-second.done:
				secondDoneAtSignal <- true
			default:
				secondDoneAtSignal <- false
			}
			return nil
		}}
		sup := f.supervisor(starter, nil)
		require.NoError(t, sup.Reconcile(t.Context()))
		wakes := make(chan struct{}, 4)
		sup.afterInFlightWait = func() {
			wakes <- struct{}{}
			sup.mu.Lock()
			defer sup.mu.Unlock()
			if sup.starting["ws-1"] == first {
				sup.starting["ws-1"] = second // a start slips in as the first one ends
			}
		}
		sup.mu.Lock()
		sup.starting["ws-1"] = first
		sup.mu.Unlock()
		done := make(chan error, 1)
		go func() {
			_, err := sup.Stop(t.Context(), "ws-1")
			done <- err
		}()
		close(first.done)
		select {
		case <-wakes: // the stop woke from the first start and must look again
		case <-time.After(5 * time.Second):
			t.Fatal("the stop never waited on the first start")
		}
		close(second.done)
		sup.mu.Lock()
		delete(sup.starting, "ws-1")
		sup.mu.Unlock()
		select {
		case err := <-done:
			require.NoError(t, err)
		case <-time.After(5 * time.Second):
			t.Fatal("the stop never finished")
		}
		assert.True(t, <-secondDoneAtSignal, "the stop acted before the second start finished")
	})
	t.Run("a runner that dies after an unfinished stop is finalized as stopped, not resumed", func(t *testing.T) {
		f := newSessionFixture(t)
		f.procs.alive[7] = true
		f.writeStatus(7, nil)
		starter := f.starter()
		sup := f.supervisor(starter, func(c *SupervisorConfig) { c.StopWait = time.Minute })
		require.NoError(t, sup.Reconcile(t.Context()))
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, err := sup.Stop(ctx, "ws-1")
		require.ErrorIs(t, err, context.Canceled)
		delete(f.procs.alive, 7)
		for range 3 {
			sup.poll(t.Context())
			f.clock.now = f.clock.now.Add(time.Minute)
		}
		assert.Empty(t, starter.StartCalls(), "a stopped runner was resumed")
		st := f.readStatus()
		require.NotNil(t, st.Exit)
		assert.Equal(t, "stopped", *st.Exit)
		assert.True(t, sup.Idle())
	})
}

func TestSupervisor_StopAll(t *testing.T) {
	t.Parallel()
	t.Run("keep lists the live runners and signals nothing", func(t *testing.T) {
		f := newSessionFixture(t)
		f.procs.alive[7] = true
		f.writeStatus(7, nil)
		starter := &processStarterMock{SignalFunc: func(int, syscall.Signal) error { return nil }}
		sup := f.supervisor(starter, nil)
		require.NoError(t, sup.Reconcile(t.Context()))
		stopped, kept := sup.StopAll(t.Context(), true)
		assert.Empty(t, stopped)
		assert.Equal(t, []string{"rn-1"}, kept)
		assert.Empty(t, starter.SignalCalls())
		assert.False(t, sup.Idle())
	})
	t.Run("interrupts the live runners without a stop file", func(t *testing.T) {
		f := newSessionFixture(t)
		f.procs.alive[7] = true
		f.writeStatus(7, nil)
		starter := &processStarterMock{SignalFunc: func(int, syscall.Signal) error { return nil }}
		sup := f.supervisor(starter, nil)
		require.NoError(t, sup.Reconcile(t.Context()))
		stopped, kept := sup.StopAll(t.Context(), false)
		assert.Equal(t, []string{"rn-1"}, stopped)
		assert.Empty(t, kept)
		require.Len(t, starter.SignalCalls(), 1)
		assert.Equal(t, syscall.SIGTERM, starter.SignalCalls()[0].Sig)
		assert.NoFileExists(t, filepath.Join(f.files.Dir, "stop"))
		assert.True(t, sup.Idle())
	})
}

func TestSupervisor_Watch(t *testing.T) {
	t.Parallel()
	t.Run("a dead runner resumes after each backoff, and the fourth death finalizes it as crashed", func(t *testing.T) {
		f := newSessionFixture(t)
		f.procs.alive[7] = true
		f.writeStatus(7, nil)
		starter := f.starter()
		sup := f.supervisor(starter, nil)
		require.NoError(t, sup.Reconcile(t.Context()))
		// Each death is observed, then the clock moves past its backoff: 5 s,
		// 30 s, then 2 min. The fourth death has no backoff left.
		waits := []time.Duration{5 * time.Second, 30 * time.Second, 2 * time.Minute}
		for i, wait := range waits {
			delete(f.procs.alive, sup.Runners()[0].PID)
			sup.poll(t.Context())
			before := len(starter.StartCalls())
			f.clock.now = f.clock.now.Add(wait - time.Second)
			sup.poll(t.Context())
			assert.Len(t, starter.StartCalls(), before, "resumed before %s", wait)
			f.clock.now = f.clock.now.Add(time.Second)
			sup.poll(t.Context())
			assert.Len(t, starter.StartCalls(), before+1, "resumed after %s", wait)
			assert.Equal(t, i+1, f.readStatus().Restarts)
		}
		delete(f.procs.alive, sup.Runners()[0].PID)
		sup.poll(t.Context())
		assert.True(t, sup.Idle())
		st := f.readStatus()
		require.NotNil(t, st.Exit)
		assert.Equal(t, "crashed", *st.Exit)
		require.NotNil(t, st.Verdict)
		assert.Equal(t, "FAIL", *st.Verdict)
		assert.FileExists(t, filepath.Join(f.files.Dir, "usage.json"))
		assert.FileExists(t, filepath.Join(f.files.Dir, "report.md"))
	})
	t.Run("a crashed loop run keeps the verdict it recorded in the result store", func(t *testing.T) {
		f := newSessionFixture(t)
		run, err := f.files.ReadRun()
		require.NoError(t, err)
		run.Loop = "nightly"
		require.NoError(t, f.files.WriteRun(&run))
		f.procs.alive[7] = true
		f.writeStatus(7, nil)
		store := &RunnerRecordsMock{
			LineageFunc: func(string) (string, []string, error) { return "ws-1", nil, nil },
			ReadFunc: func(string, string) (machine.Record, error) {
				return machine.Record{Result: &machine.Result{Verdict: "BLOCKED"}}, nil
			},
			DirFunc:         func(string, string) string { return t.TempDir() },
			WriteResultFunc: func(string, string, *machine.Result, []byte) error { return nil },
		}
		sup := f.supervisor(f.starter(), func(c *SupervisorConfig) {
			c.Store = store
			c.Backoff = []time.Duration{}
		})
		require.NoError(t, sup.Reconcile(t.Context()))
		delete(f.procs.alive, 7)
		sup.poll(t.Context())
		require.True(t, sup.Idle())
		assert.Empty(t, store.WriteResultCalls(), "the recorded verdict was overwritten")
		st := f.readStatus()
		require.NotNil(t, st.Exit)
		assert.Equal(t, "crashed", *st.Exit)
		require.NotNil(t, st.Verdict)
		assert.Equal(t, "BLOCKED", *st.Verdict)
	})
	t.Run("a resume that fails waits a full backoff before the next attempt", func(t *testing.T) {
		f := newSessionFixture(t)
		f.procs.alive[7] = true
		f.writeStatus(7, nil)
		starter := f.starter()
		sup := f.supervisor(starter, nil)
		require.NoError(t, sup.Reconcile(t.Context()))
		delete(f.procs.alive, 7)
		sup.poll(t.Context())
		starter.StartFunc = func(string, []string, string, string, []string) (int, error) {
			return 0, errors.New("exec failed")
		}
		f.clock.now = f.clock.now.Add(5 * time.Second)
		sup.poll(t.Context())
		require.Len(t, starter.StartCalls(), 1)
		// The failed attempt counted a restart, so the next wait is 30 s,
		// measured from the failure and not from the first death.
		f.clock.now = f.clock.now.Add(29 * time.Second)
		sup.poll(t.Context())
		assert.Len(t, starter.StartCalls(), 1, "retried before a full backoff since the failure")
		f.clock.now = f.clock.now.Add(time.Second)
		sup.poll(t.Context())
		assert.Len(t, starter.StartCalls(), 2)
	})
	t.Run("a failed resume clears the in-flight start, restarts the backoff clock and tells its waiters", func(t *testing.T) {
		f := newSessionFixture(t)
		f.procs.alive[7] = true
		f.writeStatus(7, nil)
		starter := f.starter()
		sup := f.supervisor(starter, nil)
		require.NoError(t, sup.Reconcile(t.Context()))
		delete(f.procs.alive, 7)
		sup.poll(t.Context())
		f.clock.now = f.clock.now.Add(5 * time.Second)
		var inFlight *startCall // what a Start arriving mid-resume waits on
		starter.StartFunc = func(string, []string, string, string, []string) (int, error) {
			sup.mu.Lock()
			defer sup.mu.Unlock()
			inFlight = sup.starting["ws-1"]
			return 0, errors.New("exec failed")
		}
		sup.poll(t.Context())
		require.Len(t, starter.StartCalls(), 1)
		require.NotNil(t, inFlight, "the resume was not marked in flight")
		select {
		case <-inFlight.done:
		default:
			t.Fatal("the failed resume never answered its waiters")
		}
		assertRemoteCode(t, inFlight.err, "runner_failed")
		assert.Zero(t, inFlight.pid)
		sup.mu.Lock()
		defer sup.mu.Unlock()
		assert.Nil(t, sup.starting["ws-1"], "the failed resume is still in flight")
		assert.Equal(t, f.clock.now, sup.runners["ws-1"].deadSince)
	})
	t.Run("a resume cut short by the daemon's shutdown doesn't count as a restart", func(t *testing.T) {
		f := newSessionFixture(t)
		f.procs.alive[7] = true
		f.writeStatus(7, nil)
		starter := f.starter()
		sup := f.supervisor(starter, func(c *SupervisorConfig) { c.StartWait = time.Minute })
		require.NoError(t, sup.Reconcile(t.Context()))
		delete(f.procs.alive, 7)
		sup.poll(t.Context())
		deadSince := sup.runners["ws-1"].deadSince
		f.clock.now = f.clock.now.Add(5 * time.Second)
		starter.StartFunc = func(string, []string, string, string, []string) (int, error) {
			return 5, nil // the resumed runner never writes status.json
		}
		ctx, cancel := context.WithCancel(t.Context())
		polled := make(chan struct{})
		go func() {
			sup.poll(ctx)
			close(polled)
		}()
		require.Eventually(t, func() bool { return len(starter.StartCalls()) == 1 }, 5*time.Second, time.Millisecond)
		cancel()
		select {
		case <-polled:
		case <-time.After(5 * time.Second):
			t.Fatal("poll kept waiting after its context ended")
		}
		assert.Equal(t, 0, f.readStatus().Restarts, "the cancelled resume was counted in status.json")
		sup.mu.Lock()
		defer sup.mu.Unlock()
		w := sup.runners["ws-1"]
		assert.Equal(t, 0, w.restarts)
		assert.Equal(t, deadSince, w.deadSince, "the backoff clock was reset")
		assert.Nil(t, sup.starting["ws-1"])
	})
	t.Run("a resumed runner that dies within the restart window is resumed again", func(t *testing.T) {
		f := newSessionFixture(t)
		f.procs.alive[7] = true
		f.writeStatus(7, nil)
		starter := f.starter()
		sup := f.supervisor(starter, nil)
		require.NoError(t, sup.Reconcile(t.Context()))
		// The runner writes status.json as it works, so its UpdatedAt is
		// recent when it dies, as the starter's fixed one is not.
		touch := func() {
			st := f.readStatus()
			st.UpdatedAt = f.clock.now
			require.NoError(t, f.files.WriteStatus(&st))
		}
		delete(f.procs.alive, 7)
		sup.poll(t.Context())
		f.clock.now = f.clock.now.Add(5 * time.Second)
		sup.poll(t.Context())
		require.Len(t, starter.StartCalls(), 1)
		touch()
		delete(f.procs.alive, sup.Runners()[0].PID)
		f.clock.now = f.clock.now.Add(time.Second)
		sup.poll(t.Context())
		f.clock.now = f.clock.now.Add(30 * time.Second)
		sup.poll(t.Context())
		assert.Len(t, starter.StartCalls(), 2, "the second death was not noticed")
		assert.Equal(t, 2, f.readStatus().Restarts)
	})
	t.Run("a slow resume doesn't hold the lock, and a Start and a Stop meanwhile wait for it", func(t *testing.T) {
		f := newSessionFixture(t)
		f.procs.alive[7] = true
		f.writeStatus(7, nil)
		starter := f.starter()
		sup := f.supervisor(starter, func(c *SupervisorConfig) { c.StartWait = time.Minute })
		bothWaiting := expectWaiters(t, sup, 2)
		require.NoError(t, sup.Reconcile(t.Context()))
		delete(f.procs.alive, 7)
		sup.poll(t.Context())
		f.clock.now = f.clock.now.Add(5 * time.Second)
		release := make(chan struct{})
		var once sync.Once
		releaseAll := func() { once.Do(func() { close(release) }) }
		t.Cleanup(releaseAll)
		startProcess := starter.StartFunc
		starter.StartFunc = func(exe string, args []string, dir, logPath string, env []string) (int, error) {
			<-release
			return startProcess(exe, args, dir, logPath, env)
		}
		polled := make(chan struct{})
		go func() {
			sup.poll(t.Context())
			close(polled)
		}()
		require.Eventually(t, func() bool { return len(starter.StartCalls()) == 1 }, 5*time.Second, time.Millisecond)
		free := make(chan struct{})
		go func() {
			sup.Runners()
			sup.Idle()
			sup.Warnings()
			close(free)
		}()
		select {
		case <-free:
		case <-time.After(5 * time.Second):
			t.Fatal("the supervisor's lock was held while a runner resumed")
		}
		startPID := make(chan int, 1)
		go func() {
			pid, err := sup.Start(t.Context(), "ws-1", false)
			assert.NoError(t, err)
			startPID <- pid
		}()
		type stopped struct {
			ok  bool
			err error
		}
		stopDone := make(chan stopped, 1)
		go func() {
			ok, err := sup.Stop(t.Context(), "ws-1")
			stopDone <- stopped{ok, err}
		}()
		bothWaiting()
		releaseAll()
		<-polled
		pid := <-startPID
		assert.Equal(t, 101, pid)
		got := <-stopDone
		require.NoError(t, got.err)
		assert.True(t, got.ok)
		assert.Len(t, starter.StartCalls(), 1, "a second runner was started")
		require.NotEmpty(t, starter.SignalCalls())
		assert.Equal(t, 101, starter.SignalCalls()[0].Pgid)
	})
	t.Run("a dead runner still reading starting is finalized as stopped when its stop was asked for", func(t *testing.T) {
		f := newSessionFixture(t)
		f.procs.alive[7] = true
		f.writeStatus(7, nil)
		starter := f.starter()
		sup := f.supervisor(starter, nil)
		require.NoError(t, sup.Reconcile(t.Context()))
		// A resumed runner that died inside the restart window reads starting.
		delete(f.procs.alive, 7)
		f.writeStatus(7, func(st *runner.Status) {
			st.Restarts = 1
			st.UpdatedAt = f.clock.now.Add(-time.Minute)
		})
		require.NoError(t, f.files.RequestStop())
		sup.poll(t.Context())
		assert.Empty(t, starter.StartCalls(), "a stopped runner was resumed")
		assert.True(t, sup.Idle())
		st := f.readStatus()
		require.NotNil(t, st.Exit)
		assert.Equal(t, "stopped", *st.Exit)
	})
	t.Run("a dead runner whose stop can't be finalized stays tracked and is not resumed", func(t *testing.T) {
		f := newSessionFixture(t)
		run, err := f.files.ReadRun()
		require.NoError(t, err)
		run.Parent = "rn-0"
		require.NoError(t, f.files.WriteRun(&run))
		f.procs.alive[7] = true
		f.writeStatus(7, nil)
		starter := f.starter()
		store := &RunnerRecordsMock{LineageFunc: func(string) (string, []string, error) {
			return "", nil, errors.New("store down")
		}}
		sup := f.supervisor(starter, func(c *SupervisorConfig) { c.Store = store })
		require.NoError(t, sup.Reconcile(t.Context()))
		delete(f.procs.alive, 7)
		require.NoError(t, f.files.RequestStop())
		f.clock.now = f.clock.now.Add(time.Hour)
		sup.poll(t.Context())
		assert.Empty(t, starter.StartCalls(), "a stopped runner was resumed")
		assert.False(t, sup.Idle())
		assert.Nil(t, f.readStatus().Exit)
		store.LineageFunc = func(string) (string, []string, error) { return "", nil, errors.New("store still down") }
		sup.poll(t.Context())
		assert.Len(t, store.LineageCalls(), 2, "the finalize wasn't retried")
	})
	t.Run("a runner a Stop is acting on is not resumed by poll", func(t *testing.T) {
		f := newSessionFixture(t)
		f.procs.alive[7] = true
		f.writeStatus(7, nil)
		starter := f.starter()
		sup := f.supervisor(starter, nil)
		require.NoError(t, sup.Reconcile(t.Context()))
		delete(f.procs.alive, 7)
		sup.poll(t.Context())
		f.clock.now = f.clock.now.Add(time.Minute)
		require.NoError(t, sup.beginStop(t.Context(), "ws-1"))
		sup.poll(t.Context())
		assert.Empty(t, starter.StartCalls())
		sup.endStop("ws-1", false)
		sup.poll(t.Context())
		assert.Len(t, starter.StartCalls(), 1)
	})
	t.Run("a runner whose process can't be read is not resumed", func(t *testing.T) {
		f := newSessionFixture(t)
		f.procs.alive[7] = true
		f.writeStatus(7, nil)
		starter := f.starter()
		sup := f.supervisor(starter, nil)
		require.NoError(t, sup.Reconcile(t.Context()))
		sup.procs = &processReaderMock{StartTimeFunc: func(int) (time.Time, error) {
			return time.Time{}, syscall.EACCES
		}}
		for range 3 {
			sup.poll(t.Context())
			f.clock.now = f.clock.now.Add(time.Minute)
		}
		assert.Empty(t, starter.StartCalls())
		assert.Equal(t, "unknown", sup.Runners()[0].State)
	})
	t.Run("returns when its context ends", func(t *testing.T) {
		sup := NewSupervisor(SupervisorConfig{Poll: time.Millisecond}, &processReaderMock{}, &processStarterMock{}, nil, discardLog())
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() {
			sup.Watch(ctx)
			close(done)
		}()
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("Watch kept running after its context ended")
		}
	})
}

func TestSupervisor_Warnings(t *testing.T) {
	t.Parallel()
	t.Run("secrets.env with a loose mode is named", func(t *testing.T) {
		f := newSessionFixture(t)
		configDir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(configDir, config.SecretsFile), []byte("A=b\n"), 0o644))
		sup := f.supervisor(&processStarterMock{}, func(c *SupervisorConfig) { c.ConfigDir = configDir })
		warnings := sup.Warnings()
		require.Len(t, warnings, 1)
		assert.Contains(t, warnings[0], "secrets.env ignored")
	})
	t.Run("a config.toml the last start couldn't use is named", func(t *testing.T) {
		f := newSessionFixture(t)
		starter := f.starter()
		sup := f.supervisor(starter, func(c *SupervisorConfig) {
			c.LoadConfig = func() (config.Config, error) { return config.Config{}, errors.New("bad table") }
		})
		_, err := sup.Start(t.Context(), "ws-1", false)
		require.NoError(t, err)
		assert.Equal(t, []string{"config.toml: bad table"}, sup.Warnings())
	})
	t.Run("a start races Warnings without a data race", func(t *testing.T) {
		f := newSessionFixture(t)
		sup := f.supervisor(f.starter(), func(c *SupervisorConfig) {
			c.LoadConfig = func() (config.Config, error) { return config.Config{}, errors.New("bad table") }
		})
		stop := make(chan struct{})
		done := make(chan struct{})
		go func() {
			defer close(done)
			for {
				select {
				case <-stop:
					return
				default:
					sup.Warnings()
				}
			}
		}()
		for range 20 {
			_, err := sup.Start(t.Context(), "ws-1", false)
			require.NoError(t, err)
			_, err = sup.Stop(t.Context(), "ws-1")
			require.NoError(t, err)
		}
		close(stop)
		<-done
		assert.Equal(t, []string{"config.toml: bad table"}, sup.Warnings())
	})
	t.Run("a resume races Warnings without a data race", func(t *testing.T) {
		f := newSessionFixture(t)
		f.procs.alive[7] = true
		f.writeStatus(7, nil)
		sup := f.supervisor(f.starter(), func(c *SupervisorConfig) {
			c.LoadConfig = func() (config.Config, error) { return config.Config{}, errors.New("bad table") }
		})
		require.NoError(t, sup.Reconcile(t.Context()))
		stop := make(chan struct{})
		done := make(chan struct{})
		go func() {
			defer close(done)
			for {
				select {
				case <-stop:
					return
				default:
					sup.Warnings()
				}
			}
		}()
		for _, wait := range []time.Duration{5 * time.Second, 30 * time.Second} {
			delete(f.procs.alive, sup.Runners()[0].PID)
			sup.poll(t.Context())
			f.clock.now = f.clock.now.Add(wait)
			sup.poll(t.Context())
		}
		close(stop)
		<-done
		assert.Equal(t, 2, f.readStatus().Restarts)
		assert.Equal(t, []string{"config.toml: bad table"}, sup.Warnings())
	})
}

func TestSupervisor_readStatusOrNew(t *testing.T) {
	t.Parallel()
	t.Run("a missing status.json is a new one for the run", func(t *testing.T) {
		f := newSessionFixture(t)
		run := runner.Run{Session: "rn-1", MaxSteps: 80}
		st, err := readStatusOrNew(f.files, &run)
		require.NoError(t, err)
		assert.Equal(t, "rn-1", st.Session)
		assert.Equal(t, 80, st.MaxSteps)
	})
	t.Run("an unreadable status.json is an error", func(t *testing.T) {
		f := newSessionFixture(t)
		require.NoError(t, os.WriteFile(f.files.Dir+"/status.json", []byte("{"), 0o600))
		run := runner.Run{Session: "rn-1"}
		_, err := readStatusOrNew(f.files, &run)
		require.Error(t, err)
	})
}

func TestSupervisor_diedWithoutExit(t *testing.T) {
	t.Parallel()
	exit := "ok"
	gone := fmt.Errorf("reading process 7: %w", fs.ErrNotExist)
	tests := []struct {
		name string
		st   *runner.Status
		err  error
		want bool
	}{
		{"a process that doesn't exist is gone", &runner.Status{PID: 7}, gone, true},
		{"ESRCH is gone", &runner.Status{PID: 7}, syscall.ESRCH, true},
		{"a live process is not gone", &runner.Status{PID: 7}, nil, false},
		{"a permission error is unknown, not gone", &runner.Status{PID: 7}, fs.ErrPermission, false},
		{"an unreadable /proc is unknown, not gone", &runner.Status{PID: 7}, errors.New("reading /proc/stat: input/output error"), false},
		{"no status is not a death", nil, gone, false},
		{"a recorded exit is not a death", &runner.Status{PID: 7, Exit: &exit}, gone, false},
		{"no pid is not a death", &runner.Status{}, gone, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			procs := &processReaderMock{StartTimeFunc: func(int) (time.Time, error) { return testStartedAt, tc.err }}
			sup := NewSupervisor(SupervisorConfig{}, procs, &processStarterMock{}, nil, discardLog())
			assert.Equal(t, tc.want, sup.diedWithoutExit(t.Context(), tc.st))
		})
	}
}

func TestRunnerArgs(t *testing.T) {
	t.Parallel()
	assert.Equal(t, []string{"runner", "run", "ws-1"}, runnerArgs("ws-1", false))
	assert.Equal(t, []string{"runner", "run", "--resume", "ws-1"}, runnerArgs("ws-1", true))
}

func TestLogTail(t *testing.T) {
	t.Parallel()
	t.Run("a long log keeps its last bytes", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "runner.log")
		data := make([]byte, logTailBytes+10)
		copy(data[len(data)-3:], "end")
		require.NoError(t, os.WriteFile(path, data, 0o600))
		tail := logTail(path)
		assert.Len(t, tail, logTailBytes)
		assert.Equal(t, "end", tail[len(tail)-3:])
	})
	t.Run("a missing log is empty", func(t *testing.T) {
		assert.Empty(t, logTail(filepath.Join(t.TempDir(), "missing")))
	})
}

func (f *sessionFixture) makeHeadless() {
	f.t.Helper()
	run, err := f.files.ReadRun()
	require.NoError(f.t, err)
	run.Kind = runner.KindClaudeHeadless
	require.NoError(f.t, f.files.WriteRun(&run))
}

// headlessMock is a headlessSessions that answers every call as live says.
func headlessMock(live bool) *headlessSessionsMock {
	return &headlessSessionsMock{
		StartFunc:     func(context.Context, string) error { return nil },
		ResumeFunc:    func(context.Context, string) error { return nil },
		SendFunc:      func(context.Context, string, string) (session.Sent, error) { return session.Sent{}, nil },
		ApproveFunc:   func(context.Context, string, session.Decision) error { return nil },
		NotifyFunc:    func(string) {},
		InterruptFunc: func(context.Context, string) error { return nil },
		StopFunc:      func(context.Context, string) error { return nil },
		ShutdownFunc:  func(context.Context) []string { return nil },
		LiveFunc:      func(string) bool { return live },
	}
}

func TestSupervisor_Runners_headless(t *testing.T) {
	t.Parallel()
	start := func(t *testing.T, state session.State) RunnerStatus {
		t.Helper()
		f := newSessionFixture(t)
		f.makeHeadless()
		sup := f.supervisorWith(f.starter(), headlessMock(false), nil)
		_, err := sup.Start(t.Context(), "ws-1", false)
		require.NoError(t, err)
		f.writeStatus(os.Getpid(), func(st *runner.Status) { st.State = string(state) })
		require.Len(t, sup.Runners(), 1)
		return sup.Runners()[0]
	}
	t.Run("a session waiting for a message is idle, not working", func(t *testing.T) {
		assert.Equal(t, "idle", start(t, session.StateIdle).State)
	})
	t.Run("a session waiting on a person or the network is idle", func(t *testing.T) {
		for _, s := range []session.State{session.StateNeedsApproval, session.StateSignedOut, session.StateLimited} {
			assert.Equal(t, "idle", start(t, s).State, s)
		}
	})
	t.Run("a session in a turn is working", func(t *testing.T) {
		assert.Equal(t, "working", start(t, session.StateWorking).State)
	})
	t.Run("a session still starting is starting", func(t *testing.T) {
		assert.Equal(t, "starting", start(t, session.StateStarting).State)
	})
	t.Run("a session with no status.json yet stays working", func(t *testing.T) {
		f := newSessionFixture(t)
		f.makeHeadless()
		sup := f.supervisorWith(f.starter(), headlessMock(false), nil)
		_, err := sup.Start(t.Context(), "ws-1", false)
		require.NoError(t, err)
		_, err = f.files.ReadStatus()
		require.ErrorIs(t, err, fs.ErrNotExist)
		assert.Equal(t, "working", sup.Runners()[0].State)
	})
	t.Run("a ws runner's status.json state does not change its process state", func(t *testing.T) {
		f := newSessionFixture(t)
		f.writeStatus(7, func(st *runner.Status) { st.State = string(session.StateIdle) })
		f.procs.alive[7] = true
		sup := f.supervisor(&processStarterMock{}, nil)
		require.NoError(t, sup.Reconcile(t.Context()))
		assert.Equal(t, "working", sup.Runners()[0].State)
	})
}

func TestSupervisor_StartHeadless(t *testing.T) {
	t.Parallel()
	t.Run("starts the session in the manager and no process", func(t *testing.T) {
		f := newSessionFixture(t)
		f.makeHeadless()
		starter := f.starter()
		hs := headlessMock(false)
		sup := f.supervisorWith(starter, hs, nil)
		pid, err := sup.Start(t.Context(), "ws-1", false)
		require.NoError(t, err)
		assert.Equal(t, os.Getpid(), pid)
		require.Len(t, hs.StartCalls(), 1)
		assert.Equal(t, "ws-1", hs.StartCalls()[0].ID)
		assert.Empty(t, hs.ResumeCalls())
		assert.Empty(t, starter.StartCalls())
	})
	t.Run("a start the manager refuses is runner_failed", func(t *testing.T) {
		f := newSessionFixture(t)
		f.makeHeadless()
		hs := headlessMock(false)
		hs.StartFunc = func(context.Context, string) error { return errors.New("no token") }
		sup := f.supervisorWith(f.starter(), hs, nil)
		_, err := sup.Start(t.Context(), "ws-1", false)
		assertRemoteCode(t, err, "runner_failed")
	})
	t.Run("a daemon with no manager refuses a headless run", func(t *testing.T) {
		f := newSessionFixture(t)
		f.makeHeadless()
		sup := f.supervisor(f.starter(), nil)
		_, err := sup.Start(t.Context(), "ws-1", false)
		assertRemoteCode(t, err, "runner_failed")
	})
}

func TestSupervisor_ReconcileHeadless(t *testing.T) {
	t.Parallel()
	t.Run("resumes an unfinished run and starts no process", func(t *testing.T) {
		f := newSessionFixture(t)
		f.makeHeadless()
		f.writeStatus(7, nil)
		starter := f.starter()
		hs := headlessMock(true)
		sup := f.supervisorWith(starter, hs, nil)
		require.NoError(t, sup.Reconcile(t.Context()))
		require.Len(t, hs.ResumeCalls(), 1)
		assert.Equal(t, "ws-1", hs.ResumeCalls()[0].ID)
		assert.Empty(t, starter.StartCalls())
		assert.Equal(t, 0, f.readStatus().Restarts)
	})
	t.Run("leaves a finished run alone", func(t *testing.T) {
		f := newSessionFixture(t)
		f.makeHeadless()
		f.writeStatus(7, func(st *runner.Status) { exit := "done"; st.Exit = &exit })
		hs := headlessMock(true)
		sup := f.supervisorWith(f.starter(), hs, nil)
		require.NoError(t, sup.Reconcile(t.Context()))
		assert.Empty(t, hs.ResumeCalls())
	})
	t.Run("resumes nothing when the config says not to", func(t *testing.T) {
		f := newSessionFixture(t)
		f.makeHeadless()
		f.writeStatus(7, nil)
		hs := headlessMock(true)
		sup := f.supervisorWith(f.starter(), hs, func(c *SupervisorConfig) { c.ResumeOnStart = false })
		require.NoError(t, sup.Reconcile(t.Context()))
		assert.Empty(t, hs.ResumeCalls())
	})
	t.Run("a watch pass doesn't resume a headless run, and forgets it once the session ends", func(t *testing.T) {
		f := newSessionFixture(t)
		f.makeHeadless()
		f.writeStatus(7, nil)
		starter := f.starter()
		hs := headlessMock(true)
		sup := f.supervisorWith(starter, hs, nil)
		require.NoError(t, sup.Reconcile(t.Context()))
		f.clock.now = f.clock.now.Add(time.Hour)
		sup.poll(t.Context())
		assert.Len(t, hs.ResumeCalls(), 1)
		assert.Empty(t, starter.StartCalls())
		assert.False(t, sup.Idle())
		hs.LiveFunc = func(string) bool { return false }
		sup.poll(t.Context())
		assert.True(t, sup.Idle())
	})
}

func TestSupervisor_StopHeadless(t *testing.T) {
	t.Parallel()
	t.Run("stops the live session through the manager", func(t *testing.T) {
		f := newSessionFixture(t)
		f.makeHeadless()
		starter := f.starter()
		hs := headlessMock(false)
		sup := f.supervisorWith(starter, hs, nil)
		_, err := sup.Start(t.Context(), "ws-1", false)
		require.NoError(t, err)
		f.writeStatus(os.Getpid(), nil)
		f.procs.alive[os.Getpid()] = true
		hs.LiveFunc = func(string) bool { return true }
		stopped, err := sup.Stop(t.Context(), "ws-1")
		require.NoError(t, err)
		assert.True(t, stopped)
		require.Len(t, hs.StopCalls(), 1)
		assert.Empty(t, starter.SignalCalls())
	})
	t.Run("a finished run reports false and is left alone", func(t *testing.T) {
		f := newSessionFixture(t)
		f.makeHeadless()
		f.writeStatus(7, func(st *runner.Status) { exit := "done"; st.Exit = &exit })
		hs := headlessMock(true)
		sup := f.supervisorWith(f.starter(), hs, nil)
		stopped, err := sup.Stop(t.Context(), "ws-1")
		require.NoError(t, err)
		assert.False(t, stopped)
		assert.Empty(t, hs.StopCalls())
		st := f.readStatus()
		require.NotNil(t, st.Exit)
		assert.Equal(t, "done", *st.Exit)
	})
	t.Run("a manager that fails to stop the session is an error and not stopped", func(t *testing.T) {
		f := newSessionFixture(t)
		f.makeHeadless()
		f.writeStatus(7, nil)
		f.procs.alive[7] = true
		hs := headlessMock(true)
		hs.StopFunc = func(context.Context, string) error { return errors.New("stuck") }
		sup := f.supervisorWith(f.starter(), hs, nil)
		stopped, err := sup.Stop(t.Context(), "ws-1")
		require.ErrorContains(t, err, "stuck")
		assert.False(t, stopped)
	})
	t.Run("a run with no session is finalized as stopped", func(t *testing.T) {
		f := newSessionFixture(t)
		f.makeHeadless()
		f.writeStatus(7, nil)
		hs := headlessMock(false)
		store := &RunnerRecordsMock{}
		sup := f.supervisorWith(f.starter(), hs, func(c *SupervisorConfig) { c.Store = store })
		stopped, err := sup.Stop(t.Context(), "ws-1")
		require.NoError(t, err)
		assert.True(t, stopped)
		assert.Empty(t, hs.StopCalls())
		st := f.readStatus()
		require.NotNil(t, st.Exit)
		assert.Equal(t, exitStopped, *st.Exit)
	})
}

func TestSupervisor_StopAllHeadless(t *testing.T) {
	t.Parallel()
	track := func(t *testing.T, hs *headlessSessionsMock) (*Supervisor, *processStarterMock) {
		t.Helper()
		f := newSessionFixture(t)
		f.makeHeadless()
		f.writeStatus(7, nil)
		f.procs.alive[7] = true
		starter := f.starter()
		sup := f.supervisorWith(starter, hs, nil)
		require.NoError(t, sup.Reconcile(t.Context()))
		require.False(t, sup.Idle(), "the headless run is tracked")
		return sup, starter
	}
	for _, keep := range []bool{false, true} {
		t.Run(fmt.Sprintf("keep=%t stops the session and forgets the run", keep), func(t *testing.T) {
			hs := headlessMock(true)
			sup, starter := track(t, hs)
			stopped, kept := sup.StopAll(t.Context(), keep)
			assert.Equal(t, []string{"rn-1"}, stopped)
			assert.Empty(t, kept)
			assert.Len(t, hs.ShutdownCalls(), 1)
			assert.Empty(t, starter.SignalCalls(), "no process to signal")
			assert.True(t, sup.Idle(), "the runner is forgotten")
		})
		t.Run(fmt.Sprintf("keep=%t keeps a session that did not end", keep), func(t *testing.T) {
			hs := headlessMock(true)
			hs.ShutdownFunc = func(context.Context) []string { return []string{"ws-1"} }
			sup, _ := track(t, hs)
			stopped, kept := sup.StopAll(t.Context(), keep)
			assert.Empty(t, stopped)
			assert.Equal(t, []string{"rn-1"}, kept)
			assert.False(t, sup.Idle(), "the runner stays tracked")
		})
	}
	t.Run("does not hold the lock while the sessions shut down", func(t *testing.T) {
		hs := headlessMock(true)
		var sup *Supervisor
		reached := make(chan bool, 1)
		hs.ShutdownFunc = func(context.Context) []string {
			done := make(chan struct{})
			go func() { sup.Idle(); close(done) }()
			select {
			case <-done:
				reached <- true
			case <-time.After(2 * time.Second):
				reached <- false
			}
			return nil
		}
		sup, _ = track(t, hs)
		sup.StopAll(t.Context(), false)
		assert.True(t, <-reached, "Idle took the supervisor's lock during Shutdown")
	})
}

func TestSupervisor_SendApprove(t *testing.T) {
	t.Parallel()
	t.Run("send reaches the manager with the text", func(t *testing.T) {
		f := newSessionFixture(t)
		f.makeHeadless()
		hs := headlessMock(true)
		sup := f.supervisorWith(f.starter(), hs, nil)
		_, err := sup.Send(t.Context(), "ws-1", "hello")
		require.NoError(t, err)
		require.Len(t, hs.SendCalls(), 1)
		assert.Equal(t, "hello", hs.SendCalls()[0].Text)
	})
	t.Run("approve reaches the manager", func(t *testing.T) {
		f := newSessionFixture(t)
		f.makeHeadless()
		hs := headlessMock(true)
		sup := f.supervisorWith(f.starter(), hs, nil)
		d := session.Decision{RequestID: "r1", Allow: true}
		require.NoError(t, sup.Approve(t.Context(), "ws-1", d))
		require.Len(t, hs.ApproveCalls(), 1)
		assert.Equal(t, d, hs.ApproveCalls()[0].D)
	})
	t.Run("a session that isn't live is session_not_running", func(t *testing.T) {
		f := newSessionFixture(t)
		f.makeHeadless()
		hs := headlessMock(false)
		sup := f.supervisorWith(f.starter(), hs, nil)
		assertRemoteCode(t, sendErr(sup.Send(t.Context(), "ws-1", "hi")), "session_not_running")
		assert.Empty(t, hs.SendCalls())
	})
	t.Run("an approval that is not pending is no_approval", func(t *testing.T) {
		f := newSessionFixture(t)
		f.makeHeadless()
		hs := headlessMock(true)
		hs.ApproveFunc = func(context.Context, string, session.Decision) error { return session.ErrNoApproval }
		sup := f.supervisorWith(f.starter(), hs, nil)
		assertRemoteCode(t, sup.Approve(t.Context(), "ws-1", session.Decision{RequestID: "r"}), "no_approval")
	})
	t.Run("an allow of an input that was not shown is input_not_shown", func(t *testing.T) {
		f := newSessionFixture(t)
		f.makeHeadless()
		hs := headlessMock(true)
		hs.ApproveFunc = func(context.Context, string, session.Decision) error { return session.ErrInputNotShown }
		sup := f.supervisorWith(f.starter(), hs, nil)
		assertRemoteCode(t, sup.Approve(t.Context(), "ws-1", session.Decision{RequestID: "r", Allow: true}), "input_not_shown")
	})
	t.Run("a remote error exposes its code to the session package", func(t *testing.T) {
		var coded interface{ ErrorCode() string } = &RemoteError{Code: "x"}
		assert.Equal(t, "x", coded.ErrorCode())
	})
	t.Run("a session that ends on the way is session_not_running", func(t *testing.T) {
		f := newSessionFixture(t)
		f.makeHeadless()
		hs := headlessMock(true)
		hs.SendFunc = func(context.Context, string, string) (session.Sent, error) {
			return session.Sent{}, session.ErrNotRunning
		}
		sup := f.supervisorWith(f.starter(), hs, nil)
		assertRemoteCode(t, sendErr(sup.Send(t.Context(), "ws-1", "hi")), "session_not_running")
	})
	t.Run("a ws run is workspace_not_found", func(t *testing.T) {
		f := newSessionFixture(t)
		sup := f.supervisorWith(f.starter(), headlessMock(true), nil)
		assertRemoteCode(t, sendErr(sup.Send(t.Context(), "ws-1", "hi")), "workspace_not_found")
	})
	t.Run("a missing run is workspace_not_found", func(t *testing.T) {
		f := newSessionFixture(t)
		sup := f.supervisorWith(f.starter(), headlessMock(true), nil)
		assertRemoteCode(t, sendErr(sup.Send(t.Context(), "ws-nope", "hi")), "workspace_not_found")
	})
}

func TestSupervisor_DeliverInterrupt(t *testing.T) {
	t.Parallel()
	t.Run("notify wakes the session of that workspace", func(t *testing.T) {
		f := newSessionFixture(t)
		f.makeHeadless()
		hs := headlessMock(true)
		sup := f.supervisorWith(f.starter(), hs, nil)
		sup.Notify("ws-1")
		require.Len(t, hs.NotifyCalls(), 1)
		assert.Equal(t, "ws-1", hs.NotifyCalls()[0].ID)
	})
	t.Run("a supervisor with no headless sessions notifies nothing", func(t *testing.T) {
		f := newSessionFixture(t)
		assert.NotPanics(t, func() { f.supervisorWith(f.starter(), nil, nil).Notify("ws-1") })
	})
	t.Run("interrupt reaches the manager", func(t *testing.T) {
		f := newSessionFixture(t)
		f.makeHeadless()
		hs := headlessMock(true)
		sup := f.supervisorWith(f.starter(), hs, nil)
		require.NoError(t, sup.Interrupt(t.Context(), "ws-1"))
		require.Len(t, hs.InterruptCalls(), 1)
	})
	t.Run("a session that isn't live is session_not_running", func(t *testing.T) {
		f := newSessionFixture(t)
		f.makeHeadless()
		hs := headlessMock(false)
		sup := f.supervisorWith(f.starter(), hs, nil)
		assertRemoteCode(t, sup.Interrupt(t.Context(), "ws-1"), "session_not_running")
		assert.Empty(t, hs.InterruptCalls())
	})
	t.Run("a session that ends on the way is session_not_running", func(t *testing.T) {
		f := newSessionFixture(t)
		f.makeHeadless()
		hs := headlessMock(true)
		hs.InterruptFunc = func(context.Context, string) error { return session.ErrNotRunning }
		sup := f.supervisorWith(f.starter(), hs, nil)
		assertRemoteCode(t, sup.Interrupt(t.Context(), "ws-1"), "session_not_running")
	})
	t.Run("a ws run is workspace_not_found", func(t *testing.T) {
		f := newSessionFixture(t)
		sup := f.supervisorWith(f.starter(), headlessMock(true), nil)
		assertRemoteCode(t, sup.Interrupt(t.Context(), "ws-1"), "workspace_not_found")
	})
}

func TestSupervisor_Sessions(t *testing.T) {
	t.Parallel()
	t.Run("a headless session is its claude's pid and group, not the daemon's", func(t *testing.T) {
		f := newSessionFixture(t)
		f.makeHeadless()
		sup := f.supervisorWith(f.starter(), headlessMock(false), nil)
		_, err := sup.Start(t.Context(), "ws-1", false)
		require.NoError(t, err)
		f.writeStatus(os.Getpid(), func(st *runner.Status) { st.ChildPID = os.Getpid() })
		got := sup.Sessions()
		require.Len(t, got, 1)
		assert.Equal(t, "ws-1", got[0].Workspace)
		assert.Equal(t, os.Getpid(), got[0].PID)
		assert.Positive(t, got[0].PGID)
	})
	t.Run("a headless session whose claude has not started is left out", func(t *testing.T) {
		f := newSessionFixture(t)
		f.makeHeadless()
		sup := f.supervisorWith(f.starter(), headlessMock(false), nil)
		_, err := sup.Start(t.Context(), "ws-1", false)
		require.NoError(t, err)
		f.writeStatus(os.Getpid(), func(st *runner.Status) { st.ChildPID = 0 })
		assert.Empty(t, sup.Sessions(), "the daemon's own pid must never bind a caller")
	})
	t.Run("a ws runner is its process", func(t *testing.T) {
		f := newSessionFixture(t)
		f.writeStatus(7, func(st *runner.Status) { st.State = string(session.StateIdle) })
		f.procs.alive[7] = true
		sup := f.supervisor(&processStarterMock{}, nil)
		require.NoError(t, sup.Reconcile(t.Context()))
		got := sup.Sessions()
		require.Len(t, got, 1)
		assert.Equal(t, 7, got[0].PID)
	})
}
