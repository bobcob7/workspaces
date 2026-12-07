package lifetime

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/agent"
	"github.com/bobcob7/workspaces/internal/claude"
	"github.com/bobcob7/workspaces/internal/runner"
	"github.com/bobcob7/workspaces/internal/session"
	"github.com/bobcob7/workspaces/internal/workspace"
)

func TestReader_judge(t *testing.T) {
	t.Run("no session record goes by abandonment", func(t *testing.T) {
		f := newFixture(t)
		f.abandoned["x"] = true
		sess, v := newReader(f.m, false).judge(t.Context(), "x", &record{err: workspace.ErrNoSession})
		assert.Nil(t, sess)
		assert.Equal(t, abandoned, v)
	})
	t.Run("an unreadable record is kept with a warning", func(t *testing.T) {
		f := newFixture(t)
		sess, v := newReader(f.m, false).judge(t.Context(), "x", &record{err: errTest})
		assert.Nil(t, sess)
		assert.Equal(t, keep, v)
		assert.Equal(t, []string{"kept workspace x: boom"}, f.m.Warnings())
	})
	t.Run("a shell", func(t *testing.T) {
		f := newFixture(t)
		f.locked["x"] = true
		sess, v := newReader(f.m, false).judge(t.Context(), "x", &record{sess: workspace.Session{Kind: workspace.SessionShell}})
		assert.Equal(t, &Session{Kind: KindShell, State: StateRunning}, sess)
		assert.Equal(t, keep, v)
	})
	t.Run("an agent", func(t *testing.T) {
		f := newFixture(t)
		_, v := newReader(f.m, false).judge(t.Context(), "x", &record{sess: workspace.Session{Kind: workspace.SessionClaude, ClaudeSessionID: "e8cdf5d8"}})
		assert.Equal(t, gone, v)
		require.Len(t, f.claude.JobExistsCalls(), 1)
		assert.Equal(t, "e8cdf5d8", f.claude.JobExistsCalls()[0].ID)
	})
}

func TestReader_runner(t *testing.T) {
	recordedAt := testNow()
	rec := &record{sess: workspace.Session{Kind: workspace.SessionRunner, RunnerSessionID: "rn-3f2a9c1e", StartedAt: recordedAt}}
	t.Run("unknown and kept without a runner reader", func(t *testing.T) {
		f := newFixture(t)
		sess, v := newReader(f.m, false).judge(t.Context(), "x", rec)
		assert.Equal(t, &Session{Kind: KindAgent, ID: "rn-3f2a9c1e", State: StateUnknown, Runner: RunnerWS}, sess)
		assert.Equal(t, keep, v)
	})
	t.Run("gone only when its directory doesn't exist", func(t *testing.T) {
		f := newFixture(t)
		f.m.UseRunners(&runnerReaderMock{ExistsFunc: func(string) bool { return false }})
		_, v := newReader(f.m, false).judge(t.Context(), "x", rec)
		assert.Equal(t, gone, v)
	})
	t.Run("reads the state, model and endpoint the status gives", func(t *testing.T) {
		f := newFixture(t)
		exit := "done"
		st := &runner.Status{Model: "qwen3.5:9b", Endpoint: "fake-b", Step: 4, MaxSteps: 80, Restarts: 1, Usage: agent.Usage{Requests: 3}, Exit: &exit, EndpointChanges: 1}
		run := &runner.Run{ModelAlias: "qwen9b", Model: "qwen/qwen3.5-9b", Endpoint: "fake"}
		runners := &runnerReaderMock{
			ExistsFunc: func(string) bool { return true },
			StateFunc:  func(string, time.Time) (string, int, *runner.Status, *runner.Run) { return "idle", 0, st, run },
		}
		f.m.UseRunners(runners)
		sess, v := newReader(f.m, false).judge(t.Context(), "x", rec)
		assert.Equal(t, keep, v)
		assert.Equal(t, &Session{
			Kind: KindAgent, ID: "rn-3f2a9c1e", State: StateIdle, Runner: RunnerWS, Model: "qwen3.5:9b",
			WSRunner: &RunnerInfo{Alias: "qwen9b", Endpoint: "fake-b", Step: 4, MaxSteps: 80, Restarts: 1, Usage: agent.Usage{Requests: 3}, Exit: &exit, EndpointChanges: 1},
		}, sess)
		require.Len(t, runners.StateCalls(), 1)
		assert.Equal(t, recordedAt, runners.StateCalls()[0].RecordedAt)
	})
	t.Run("falls back to the run's current endpoint and model", func(t *testing.T) {
		run := &runner.Run{Model: "qwen/qwen3.5-9b", Endpoint: "fake", EndpointHistory: []runner.EndpointEntry{{Endpoint: "fake", Model: "qwen/qwen3.5-9b"}, {Endpoint: "fake-b", Model: "qwen/qwen3.5-9b"}}}
		model, endpoint := currentRunner(nil, run)
		assert.Equal(t, "qwen/qwen3.5-9b", model)
		assert.Equal(t, "fake-b", endpoint)
	})
	t.Run("unknown state with no status or run", func(t *testing.T) {
		f := newFixture(t)
		f.m.UseRunners(&runnerReaderMock{
			ExistsFunc: func(string) bool { return true },
			StateFunc:  func(string, time.Time) (string, int, *runner.Status, *runner.Run) { return "unknown", 0, nil, nil },
		})
		sess, _ := newReader(f.m, false).judge(t.Context(), "x", rec)
		assert.Equal(t, &Session{Kind: KindAgent, ID: "rn-3f2a9c1e", State: StateUnknown, Runner: RunnerWS}, sess)
	})
}

func TestReader_unrecorded(t *testing.T) {
	t.Run("abandoned", func(t *testing.T) {
		f := newFixture(t)
		f.abandoned["x"] = true
		assert.Equal(t, abandoned, newReader(f.m, false).unrecorded("x"))
	})
	t.Run("still being handed over", func(t *testing.T) {
		f := newFixture(t)
		assert.Equal(t, keep, newReader(f.m, false).unrecorded("x"))
	})
	t.Run("can't tell", func(t *testing.T) {
		f := newFixture(t)
		f.store.AbandonedFunc = func(string) (bool, error) { return true, errTest }
		assert.Equal(t, keep, newReader(f.m, false).unrecorded("x"))
		assert.Len(t, f.m.Warnings(), 1)
	})
}

func TestReader_shell(t *testing.T) {
	t.Run("running while locked", func(t *testing.T) {
		f := newFixture(t)
		f.locked["x"] = true
		sess, v := newReader(f.m, false).shell("x")
		assert.Equal(t, &Session{Kind: KindShell, State: StateRunning}, sess)
		assert.Equal(t, keep, v)
	})
	t.Run("gone once unlocked", func(t *testing.T) {
		f := newFixture(t)
		_, v := newReader(f.m, false).shell("x")
		assert.Equal(t, gone, v)
	})
	t.Run("kept when the lock can't be checked", func(t *testing.T) {
		f := newFixture(t)
		f.store.LockedFunc = func(string) (bool, error) { return false, errTest }
		sess, v := newReader(f.m, false).shell("x")
		assert.Equal(t, &Session{Kind: KindShell, State: StateUnknown}, sess)
		assert.Equal(t, keep, v)
		assert.Len(t, f.m.Warnings(), 1)
	})
}

func TestReader_agent(t *testing.T) {
	t.Run("listed, in any state", func(t *testing.T) {
		f := newFixture(t)
		f.sessions = []claude.Session{{ID: "e8cdf5d8", State: claude.StateStopped}}
		sess, v := newReader(f.m, false).agent(t.Context(), "e8cdf5d8")
		assert.Equal(t, &Session{Kind: KindAgent, ID: "e8cdf5d8", State: StateStopped, Runner: RunnerClaude}, sess)
		assert.Equal(t, keep, v)
		assert.Empty(t, f.claude.JobExistsCalls())
	})
	t.Run("not listed but its jobs directory exists", func(t *testing.T) {
		f := newFixture(t)
		f.jobs["e8cdf5d8"] = true
		sess, v := newReader(f.m, false).agent(t.Context(), "e8cdf5d8")
		assert.Equal(t, &Session{Kind: KindAgent, ID: "e8cdf5d8", State: StateUnknown, Runner: RunnerClaude}, sess)
		assert.Equal(t, keep, v)
	})
	t.Run("neither listed nor in the jobs directory is gone", func(t *testing.T) {
		f := newFixture(t)
		f.listed("5d8d652c", "/cfg/workspaces/y")
		_, v := newReader(f.m, false).agent(t.Context(), "e8cdf5d8")
		assert.Equal(t, gone, v)
	})
	t.Run("kept when sessions can't be listed", func(t *testing.T) {
		f := newFixture(t)
		f.claude.AgentsFunc = func(context.Context, claude.ListOptions) ([]claude.Session, error) { return nil, errTest }
		sess, v := newReader(f.m, false).agent(t.Context(), "e8cdf5d8")
		assert.Equal(t, StateUnknown, sess.State)
		assert.Equal(t, keep, v)
		assert.Empty(t, f.claude.JobExistsCalls())
	})
	t.Run("kept when the jobs directory can't be checked", func(t *testing.T) {
		f := newFixture(t)
		f.claude.JobExistsFunc = func(string) (bool, error) { return false, errTest }
		sess, v := newReader(f.m, false).agent(t.Context(), "e8cdf5d8")
		assert.Equal(t, StateUnknown, sess.State)
		assert.Equal(t, keep, v)
		assert.Equal(t, []string{"kept the workspace of Claude Code session e8cdf5d8: boom"}, f.m.Warnings())
	})
}

func TestReader_describe(t *testing.T) {
	describe := func(t *testing.T, s claude.Session) *Session {
		t.Helper()
		return newReader(newFixture(t).m, false).describe(t.Context(), &s)
	}
	t.Run("working: a process, busy", func(t *testing.T) {
		got := describe(t, claude.Session{ID: "x", PID: 7, Status: "busy", State: claude.StateBlocked})
		assert.Equal(t, &Session{Kind: KindAgent, ID: "x", State: StateWorking, PID: 7, Runner: RunnerClaude}, got)
	})
	t.Run("idle: a process, not busy, whatever its state", func(t *testing.T) {
		got := describe(t, claude.Session{ID: "x", PID: 7, Status: "idle", State: claude.StateWorking})
		assert.Equal(t, StateIdle, got.State)
	})
	t.Run("starting: no process, started less than 10 s ago", func(t *testing.T) {
		got := describe(t, claude.Session{ID: "x", StartedAt: testNow().Add(-5 * time.Second)})
		assert.Equal(t, StateStarting, got.State)
	})
	t.Run("stopped: no process for longer", func(t *testing.T) {
		got := describe(t, claude.Session{ID: "x", StartedAt: testNow().Add(-time.Minute)})
		assert.Equal(t, StateStopped, got.State)
		assert.Zero(t, got.PID)
	})
	t.Run("the model that answered last", func(t *testing.T) {
		f := newFixture(t)
		f.claude.ModelFunc = func(*claude.Session) (string, error) { return "claude-sonnet-5-5", nil }
		s := claude.Session{ID: "x", PID: 7, Status: "idle"}
		got := newReader(f.m, false).describe(t.Context(), &s)
		assert.Equal(t, "claude-sonnet-5-5", got.Model)
		assert.Equal(t, RunnerClaude, got.Runner)
	})
	t.Run("a failed model read leaves it empty", func(t *testing.T) {
		f := newFixture(t)
		f.claude.ModelFunc = func(*claude.Session) (string, error) { return "claude-sonnet-5-5", errTest }
		s := claude.Session{ID: "x", PID: 7, Status: "idle"}
		got := newReader(f.m, false).describe(t.Context(), &s)
		assert.Empty(t, got.Model)
		assert.Empty(t, f.m.Warnings())
	})
	t.Run("stale only when asked", func(t *testing.T) {
		f := newFixture(t)
		f.starts[7] = testNow().Add(-2 * time.Hour)
		s := claude.Session{ID: "x", PID: 7, Status: "idle", StartedAt: testNow()}
		assert.Nil(t, newReader(f.m, false).describe(t.Context(), &s).Stale)
		got := newReader(f.m, true).describe(t.Context(), &s)
		require.NotNil(t, got.Stale)
		assert.True(t, *got.Stale)
	})
}

func TestBlockedOf(t *testing.T) {
	blocked := func(state claude.State, waitingFor string) *Blocked {
		return blockedOf(&claude.Session{ID: "x", State: state, WaitingFor: waitingFor})
	}
	t.Run("login required is signed out", func(t *testing.T) {
		assert.Equal(t, &Blocked{Reason: BlockedSignedOut, Detail: "login required"}, blocked(claude.StateBlocked, "login required"))
	})
	t.Run("Sign in to continue is signed out", func(t *testing.T) {
		assert.Equal(t, &Blocked{Reason: BlockedSignedOut, Detail: "Sign in to continue"}, blocked(claude.StateBlocked, "Sign in to continue"))
	})
	t.Run("log in, sign-in and signed out are signed out", func(t *testing.T) {
		for _, w := range []string{"Log in to continue", "sign-in required", "Signed out, run it again"} {
			assert.Equal(t, &Blocked{Reason: BlockedSignedOut, Detail: w}, blocked(claude.StateBlocked, w), w)
		}
	})
	t.Run("design, assignment and signal are not signed out", func(t *testing.T) {
		for _, w := range []string{"design review", "assignment", "signal", "redesign in progress", "dialog in progress"} {
			assert.Equal(t, &Blocked{Reason: BlockedInput, Detail: w}, blocked(claude.StateBlocked, w), w)
		}
	})
	t.Run("dialog open is input, not a log in", func(t *testing.T) {
		assert.Equal(t, &Blocked{Reason: BlockedInput, Detail: "dialog open"}, blocked(claude.StateBlocked, "dialog open"))
	})
	t.Run("a permission prompt is an approval", func(t *testing.T) {
		assert.Equal(t, &Blocked{Reason: BlockedApproval, Detail: "permission prompt"}, blocked(claude.StateBlocked, "permission prompt"))
	})
	t.Run("a sandbox request is an approval", func(t *testing.T) {
		assert.Equal(t, &Blocked{Reason: BlockedApproval, Detail: "sandbox request"}, blocked(claude.StateBlocked, "sandbox request"))
	})
	t.Run("input needed is input", func(t *testing.T) {
		assert.Equal(t, &Blocked{Reason: BlockedInput, Detail: "input needed"}, blocked(claude.StateBlocked, "input needed"))
	})
	t.Run("an unknown waitingFor is input", func(t *testing.T) {
		assert.Equal(t, &Blocked{Reason: BlockedInput, Detail: "something new"}, blocked(claude.StateBlocked, "something new"))
	})
	t.Run("a failed session is failed", func(t *testing.T) {
		assert.Equal(t, &Blocked{Reason: BlockedFailed}, blocked(claude.StateFailed, ""))
	})
	t.Run("blocked with no waitingFor is not blocked", func(t *testing.T) {
		assert.Nil(t, blocked(claude.StateBlocked, ""))
	})
	t.Run("a done session is not blocked", func(t *testing.T) {
		assert.Nil(t, blocked(claude.StateDone, ""))
	})
}

func TestReader_describe_blocked(t *testing.T) {
	f := newFixture(t)
	s := claude.Session{ID: "x", PID: 7, Status: "waiting", State: claude.StateBlocked, WaitingFor: "permission prompt"}
	got := newReader(f.m, false).describe(t.Context(), &s)
	assert.Equal(t, &Blocked{Reason: BlockedApproval, Detail: "permission prompt"}, got.Blocked)
	assert.Equal(t, StateIdle, got.State)
}

func TestStateOf(t *testing.T) {
	t.Run("working", func(t *testing.T) {
		assert.Equal(t, StateWorking, stateOf(&claude.Session{PID: 1, Status: "busy"}, testNow()))
	})
	t.Run("idle", func(t *testing.T) {
		assert.Equal(t, StateIdle, stateOf(&claude.Session{PID: 1, Status: "idle"}, testNow()))
	})
	t.Run("starting", func(t *testing.T) {
		assert.Equal(t, StateStarting, stateOf(&claude.Session{StartedAt: testNow().Add(-time.Second)}, testNow()))
	})
	t.Run("stopped", func(t *testing.T) {
		assert.Equal(t, StateStopped, stateOf(&claude.Session{StartedAt: testNow().Add(-time.Minute)}, testNow()))
	})
	t.Run("state isn't consulted", func(t *testing.T) {
		assert.Equal(t, StateStopped, stateOf(&claude.Session{State: claude.StateWorking, StartedAt: testNow().Add(-time.Minute)}, testNow()))
	})
}

func TestReader_staleness(t *testing.T) {
	staleness := func(t *testing.T, f *fixture, s claude.Session) *bool {
		t.Helper()
		return newReader(f.m, true).staleness(t.Context(), &s)
	}
	// running is a session whose process 7 started at started, and which
	// Claude Code says started just now, as a pre-spawned process does.
	running := func(f *fixture, started time.Time) claude.Session {
		f.starts[7] = started
		return claude.Session{ID: "x", PID: 7, Status: "idle", StartedAt: testNow()}
	}
	t.Run("a process started before the service's", func(t *testing.T) {
		f := newFixture(t)
		got := staleness(t, f, running(f, testNow().Add(-time.Hour-time.Millisecond)))
		require.NotNil(t, got)
		assert.True(t, *got)
	})
	t.Run("a process started after the service's", func(t *testing.T) {
		f := newFixture(t)
		got := staleness(t, f, running(f, testNow().Add(-time.Minute)))
		require.NotNil(t, got)
		assert.False(t, *got)
	})
	t.Run("a process started with the service's isn't stale", func(t *testing.T) {
		f := newFixture(t)
		got := staleness(t, f, running(f, testNow().Add(-time.Hour)))
		require.NotNil(t, got)
		assert.False(t, *got)
	})
	t.Run("no process isn't stale", func(t *testing.T) {
		f := newFixture(t)
		got := staleness(t, f, claude.Session{ID: "x"})
		require.NotNil(t, got)
		assert.False(t, *got)
		assert.Empty(t, f.claude.DaemonStatusCalls())
		assert.Empty(t, f.procs.StartTimeCalls())
	})
	t.Run("the process's start can't be read", func(t *testing.T) {
		f := newFixture(t)
		assert.Nil(t, staleness(t, f, claude.Session{ID: "x", PID: 7, Status: "idle"}))
		assert.Empty(t, f.m.Warnings())
	})
	t.Run("no service running", func(t *testing.T) {
		f := newFixture(t)
		f.claude.DaemonStatusFunc = func(context.Context) (claude.DaemonStatus, error) { return claude.DaemonStatus{}, nil }
		assert.Nil(t, staleness(t, f, running(f, testNow().Add(-2*time.Hour))))
	})
	t.Run("the service can't be read", func(t *testing.T) {
		f := newFixture(t)
		f.claude.DaemonStatusFunc = func(context.Context) (claude.DaemonStatus, error) { return claude.DaemonStatus{}, errTest }
		assert.Nil(t, staleness(t, f, running(f, testNow().Add(-2*time.Hour))))
		assert.Len(t, f.m.Warnings(), 1)
	})
}

func TestReader_staleness_overlay(t *testing.T) {
	const overlayDir = "/state/x/claude"
	const overlayPID = 9
	// overlayAgent is a session of the overlay whose process 7 started at
	// started, under an overlay service that started at serviceStarted.
	overlayAgent := func(f *fixture, started, serviceStarted time.Time) claude.Session {
		f.starts[7] = started
		f.starts[overlayPID] = serviceStarted
		f.claude.DaemonStatusInFunc = func(_ context.Context, dir string) (claude.DaemonStatus, error) {
			require.Equal(t, overlayDir, dir)
			return claude.DaemonStatus{Running: true, PID: overlayPID}, nil
		}
		return claude.Session{ID: "x", PID: 7, Status: "idle", StartedAt: testNow(), ConfigDir: overlayDir}
	}
	staleness := func(f *fixture, s claude.Session) *bool {
		return newReader(f.m, true).staleness(t.Context(), &s)
	}
	t.Run("an agent that started before its own service is stale, though after the base's", func(t *testing.T) {
		f := newFixture(t)
		s := overlayAgent(f, testNow().Add(-30*time.Minute), testNow().Add(-10*time.Minute))
		got := staleness(f, s)
		require.NotNil(t, got)
		assert.True(t, *got)
	})
	t.Run("an agent that started after its own service isn't stale, though before the base's", func(t *testing.T) {
		f := newFixture(t)
		s := overlayAgent(f, testNow().Add(-90*time.Minute), testNow().Add(-2*time.Hour))
		got := staleness(f, s)
		require.NotNil(t, got)
		assert.False(t, *got)
	})
	t.Run("the base's service isn't read for an overlay agent", func(t *testing.T) {
		f := newFixture(t)
		s := overlayAgent(f, testNow().Add(-90*time.Minute), testNow().Add(-2*time.Hour))
		_ = staleness(f, s)
		assert.Empty(t, f.claude.DaemonStatusCalls())
	})
	t.Run("an overlay service that can't be read isn't known, however the base's is", func(t *testing.T) {
		f := newFixture(t)
		s := overlayAgent(f, testNow().Add(-90*time.Minute), testNow().Add(-2*time.Hour))
		f.claude.DaemonStatusInFunc = func(context.Context, string) (claude.DaemonStatus, error) {
			return claude.DaemonStatus{}, errTest
		}
		assert.Nil(t, staleness(f, s))
		assert.Len(t, f.m.Warnings(), 1)
	})
	t.Run("an overlay with no service running isn't known", func(t *testing.T) {
		f := newFixture(t)
		s := overlayAgent(f, testNow().Add(-90*time.Minute), testNow().Add(-2*time.Hour))
		f.claude.DaemonStatusInFunc = func(context.Context, string) (claude.DaemonStatus, error) {
			return claude.DaemonStatus{}, nil
		}
		assert.Nil(t, staleness(f, s))
	})
	t.Run("each config directory's service is read once per pass", func(t *testing.T) {
		f := newFixture(t)
		s := overlayAgent(f, testNow().Add(-90*time.Minute), testNow().Add(-2*time.Hour))
		r := newReader(f.m, true)
		_ = r.staleness(t.Context(), &s)
		_ = r.staleness(t.Context(), &s)
		assert.Len(t, f.claude.DaemonStatusInCalls(), 1)
	})
}

func TestReader_staleness_base(t *testing.T) {
	const overlayDir = "/state/x/claude"
	t.Run("a base session reads the base's service, not an overlay's", func(t *testing.T) {
		f := newFixture(t)
		f.starts[7] = testNow().Add(-30 * time.Minute)
		f.starts[8] = testNow().Add(-10 * time.Minute)
		f.claude.DaemonStatusFunc = func(context.Context) (claude.DaemonStatus, error) {
			return claude.DaemonStatus{Running: true, PID: 8}, nil
		}
		s := claude.Session{ID: "b", PID: 7, Status: "idle", StartedAt: testNow()}
		got := newReader(f.m, true).staleness(t.Context(), &s)
		require.NotNil(t, got)
		assert.True(t, *got)
		assert.Empty(t, f.claude.DaemonStatusInCalls())
	})
	t.Run("an overlay and the base in one pass each get their own read", func(t *testing.T) {
		f := newFixture(t)
		f.starts[7], f.starts[8] = testNow().Add(-30*time.Minute), testNow().Add(-30*time.Minute)
		f.starts[100], f.starts[200] = testNow().Add(-60*time.Minute), testNow().Add(-10*time.Minute)
		f.claude.DaemonStatusFunc = func(context.Context) (claude.DaemonStatus, error) {
			return claude.DaemonStatus{Running: true, PID: 100}, nil
		}
		f.claude.DaemonStatusInFunc = func(_ context.Context, dir string) (claude.DaemonStatus, error) {
			require.Equal(t, overlayDir, dir)
			return claude.DaemonStatus{Running: true, PID: 200}, nil
		}
		r := newReader(f.m, true)
		baseAgent := claude.Session{ID: "b", PID: 7, Status: "idle", StartedAt: testNow()}
		overlayAgent := claude.Session{ID: "o", PID: 8, Status: "idle", StartedAt: testNow(), ConfigDir: overlayDir}
		// The base agent started after the base's service (fresh); the overlay
		// agent started before its own (stale), though after the base's.
		gotBase, gotOverlay := r.staleness(t.Context(), &baseAgent), r.staleness(t.Context(), &overlayAgent)
		require.NotNil(t, gotBase)
		require.NotNil(t, gotOverlay)
		assert.False(t, *gotBase)
		assert.True(t, *gotOverlay)
		assert.Len(t, f.claude.DaemonStatusCalls(), 1)
		assert.Len(t, f.claude.DaemonStatusInCalls(), 1)
	})
}

func TestReader_serviceStarted(t *testing.T) {
	t.Run("its process's start, read once", func(t *testing.T) {
		f := newFixture(t)
		r := newReader(f.m, true)
		started, ok := r.serviceStarted(t.Context(), "")
		require.True(t, ok)
		assert.Equal(t, testNow().Add(-time.Hour), started)
		_, _ = r.serviceStarted(t.Context(), "")
		assert.Len(t, f.claude.DaemonStatusCalls(), 1)
		require.Len(t, f.procs.StartTimeCalls(), 1)
		assert.Equal(t, servicePID, f.procs.StartTimeCalls()[0].Pid)
	})
	t.Run("no service", func(t *testing.T) {
		f := newFixture(t)
		f.claude.DaemonStatusFunc = func(context.Context) (claude.DaemonStatus, error) { return claude.DaemonStatus{}, nil }
		_, ok := newReader(f.m, true).serviceStarted(t.Context(), "")
		assert.False(t, ok)
		assert.Empty(t, f.m.Warnings())
		assert.Empty(t, f.procs.StartTimeCalls())
	})
	t.Run("its process's start can't be read", func(t *testing.T) {
		f := newFixture(t)
		delete(f.starts, servicePID)
		_, ok := newReader(f.m, true).serviceStarted(t.Context(), "")
		assert.False(t, ok)
		require.Len(t, f.m.Warnings(), 1)
		assert.Contains(t, f.m.Warnings()[0], "49096")
	})
	t.Run("a failure is reported once", func(t *testing.T) {
		f := newFixture(t)
		f.claude.DaemonStatusFunc = func(context.Context) (claude.DaemonStatus, error) { return claude.DaemonStatus{}, errTest }
		r := newReader(f.m, true)
		_, ok := r.serviceStarted(t.Context(), "")
		assert.False(t, ok)
		_, _ = r.serviceStarted(t.Context(), "")
		assert.Len(t, f.m.Warnings(), 1)
	})
}

func TestReader_agents(t *testing.T) {
	t.Run("lists every background session once", func(t *testing.T) {
		f := newFixture(t)
		f.listed("e8cdf5d8", "/cfg/workspaces/x")
		r := newReader(f.m, false)
		got, err := r.agents(t.Context())
		require.NoError(t, err)
		assert.Equal(t, f.sessions, got)
		_, _ = r.agents(t.Context())
		require.Len(t, f.claude.AgentsCalls(), 1)
		assert.Equal(t, claude.ListOptions{All: true}, f.claude.AgentsCalls()[0].Opts)
	})
	t.Run("a failure is reported once", func(t *testing.T) {
		f := newFixture(t)
		f.claude.AgentsFunc = func(context.Context, claude.ListOptions) ([]claude.Session, error) { return nil, errTest }
		r := newReader(f.m, false)
		_, err := r.agents(t.Context())
		require.ErrorIs(t, err, errTest)
		_, err = r.agents(t.Context())
		require.ErrorIs(t, err, errTest)
		assert.Equal(t, []string{"couldn't list Claude Code sessions, so no agent or abandoned workspace was removed: boom"}, f.m.Warnings())
	})
}

func TestReader_runner_claudeHeadless(t *testing.T) {
	recordedAt := testNow()
	rec := &record{sess: workspace.Session{Kind: workspace.SessionRunner, RunnerSessionID: "rn-3f2a9c1e", Runner: workspace.RunnerClaudeHeadless, StartedAt: recordedAt}}
	judgedRun := func(t *testing.T, st *runner.Status, run *runner.Run, state string) *Session {
		t.Helper()
		f := newFixture(t)
		f.m.UseRunners(&runnerReaderMock{
			ExistsFunc: func(string) bool { return true },
			StateFunc:  func(string, time.Time) (string, int, *runner.Status, *runner.Run) { return state, 42, st, run },
		})
		sess, v := newReader(f.m, false).judge(t.Context(), "x", rec)
		require.Equal(t, keep, v)
		return sess
	}
	judged := func(t *testing.T, st *runner.Status, state string) *Session {
		t.Helper()
		return judgedRun(t, st, nil, state)
	}
	t.Run("a record without a runner reader is unknown, as claude-headless", func(t *testing.T) {
		f := newFixture(t)
		sess, v := newReader(f.m, false).judge(t.Context(), "x", rec)
		assert.Equal(t, keep, v)
		assert.Equal(t, &Session{Kind: KindAgent, ID: "rn-3f2a9c1e", State: StateUnknown, Runner: RunnerClaudeHeadless}, sess)
	})
	cases := []struct {
		state  string
		reason string
		want   State
	}{
		{"needs_approval", BlockedApproval, StateIdle},
		{"signed_out", BlockedSignedOut, StateIdle},
		{"limited", BlockedLimited, StateIdle},
		{"failed", BlockedFailed, StateStopped},
	}
	for _, tc := range cases {
		t.Run(tc.state+" is blocked "+tc.reason, func(t *testing.T) {
			sess := judged(t, &runner.Status{State: tc.state, Detail: "why " + tc.state}, "working")
			assert.Equal(t, RunnerClaudeHeadless, sess.Runner)
			assert.Equal(t, tc.want, sess.State)
			assert.Equal(t, 42, sess.PID)
			assert.Equal(t, &Blocked{Reason: tc.reason, Detail: "why " + tc.state}, sess.Blocked)
		})
	}
	t.Run("it has its own details and no ws runner", func(t *testing.T) {
		st := &runner.Status{
			State: "idle", Turns: 3, ClaudeVersion: "2.1.337", CostUSD: 0.5, ProfileTokens: 6100,
			Usage: agent.Usage{Requests: 3, PromptTokens: 90, CompletionTokens: 12},
		}
		sess := judged(t, st, "working")
		assert.Nil(t, sess.WSRunner, "a headless child has no ws_runner")
		assert.Equal(t, &HeadlessInfo{
			ClaudeVersion: "2.1.337", Turns: 3, CostUSD: 0.5, ProfileTokens: 6100,
			Usage: agent.Usage{Requests: 3, PromptTokens: 90, CompletionTokens: 12},
		}, sess.Headless)
	})
	t.Run("the run's model and config dir win over the status model", func(t *testing.T) {
		run := &runner.Run{Claude: &runner.ClaudeRun{Model: "haiku", ConfigDir: "/cfg/shared"}}
		sess := judgedRun(t, &runner.Status{State: "idle", Model: "sonnet"}, run, "working")
		require.NotNil(t, sess.Headless)
		assert.Equal(t, "haiku", sess.Headless.Model)
		assert.Equal(t, "/cfg/shared", sess.Headless.ConfigDir)
	})
	t.Run("the config dir comes from the run alone, without a status", func(t *testing.T) {
		run := &runner.Run{Claude: &runner.ClaudeRun{Model: "haiku", ConfigDir: "/cfg/shared"}}
		sess := judgedRun(t, nil, run, "working")
		require.NotNil(t, sess.Headless)
		assert.Equal(t, &HeadlessInfo{Model: "haiku", ConfigDir: "/cfg/shared", ConfigDirMode: ConfigDirWorkspace}, sess.Headless)
	})
	t.Run("an empty run config dir is the shared dir, and the conversation is the run's", func(t *testing.T) {
		run := &runner.Run{Session: "rn-3f2a9c1e", Claude: &runner.ClaudeRun{Model: "haiku", Conversation: "0b6c5e8a-1c0f-4d57-9a6e-6b0e4d2f7a11"}}
		sess := judgedRun(t, &runner.Status{State: "idle"}, run, "working")
		require.NotNil(t, sess.Headless)
		assert.Equal(t, "rn-3f2a9c1e", sess.ID, "the id is the ws-owned one")
		assert.Equal(t, ConfigDirShared, sess.Headless.ConfigDirMode)
		assert.Empty(t, sess.Headless.ConfigDir)
		assert.Equal(t, "0b6c5e8a-1c0f-4d57-9a6e-6b0e4d2f7a11", sess.Headless.Conversation)
	})
	t.Run("without a run the config dir mode is unknown, not guessed", func(t *testing.T) {
		sess := judged(t, &runner.Status{State: "idle"}, "working")
		require.NotNil(t, sess.Headless)
		assert.Empty(t, sess.Headless.ConfigDirMode)
	})
	t.Run("the status model is the fallback without a run model", func(t *testing.T) {
		sess := judgedRun(t, &runner.Status{State: "idle", Model: "sonnet"}, &runner.Run{Claude: &runner.ClaudeRun{ConfigDir: "/cfg/shared"}}, "working")
		require.NotNil(t, sess.Headless)
		assert.Equal(t, "sonnet", sess.Headless.Model)
		assert.Equal(t, "/cfg/shared", sess.Headless.ConfigDir)
	})
	for _, state := range []string{"working", "idle", "starting", ""} {
		t.Run(state+" is not blocked", func(t *testing.T) {
			sess := judged(t, &runner.Status{State: state}, "working")
			assert.Nil(t, sess.Blocked)
		})
	}
	t.Run("the permission policy is status.json's, else run.toml's with strict for an empty one", func(t *testing.T) {
		assert.Equal(t, "auto", judged(t, &runner.Status{State: "idle", PermissionPolicy: "auto"}, "working").PermissionPolicy)
		f := newFixture(t)
		f.m.UseRunners(&runnerReaderMock{
			ExistsFunc: func(string) bool { return true },
			StateFunc: func(string, time.Time) (string, int, *runner.Status, *runner.Run) {
				return "working", 42, nil, &runner.Run{Claude: &runner.ClaudeRun{Policy: "bypass"}}
			},
		})
		sess, _ := newReader(f.m, false).judge(t.Context(), "x", rec)
		assert.Equal(t, "bypass", sess.PermissionPolicy, "no status yet: the run's own policy")
		f.m.UseRunners(&runnerReaderMock{
			ExistsFunc: func(string) bool { return true },
			StateFunc: func(string, time.Time) (string, int, *runner.Status, *runner.Run) {
				return "working", 42, nil, &runner.Run{Claude: &runner.ClaudeRun{}}
			},
		})
		sess, _ = newReader(f.m, false).judge(t.Context(), "x", rec)
		assert.Equal(t, "strict", sess.PermissionPolicy, "an empty policy is the default")
	})
	t.Run("a ws runner child has no permission policy", func(t *testing.T) {
		f := newFixture(t)
		wsRec := &record{sess: workspace.Session{Kind: workspace.SessionRunner, RunnerSessionID: "rn-1", Runner: workspace.RunnerWS, StartedAt: recordedAt}}
		f.m.UseRunners(&runnerReaderMock{
			ExistsFunc: func(string) bool { return true },
			StateFunc: func(string, time.Time) (string, int, *runner.Status, *runner.Run) {
				return "working", 42, &runner.Status{}, &runner.Run{}
			},
		})
		sess, _ := newReader(f.m, false).judge(t.Context(), "x", wsRec)
		assert.Empty(t, sess.PermissionPolicy)
	})
	t.Run("an interrupted turn is blocked interrupted, with what cut it off", func(t *testing.T) {
		for reason, detail := range map[string]string{
			session.InterruptedDaemonRestart: "the ws daemon restarted during turn 3; the message was not resent",
			session.InterruptedClaudeExited:  "claude exited during turn 3; the message was not resent",
		} {
			st := &runner.Status{State: "idle", Interrupted: &session.Interrupted{Step: 3, Reason: reason}}
			sess := judged(t, st, "working")
			assert.Equal(t, StateIdle, sess.State)
			assert.Equal(t, &Blocked{Reason: BlockedInterrupted, Detail: detail}, sess.Blocked)
		}
	})
	t.Run("a resumed or stopped host is no longer interrupted", func(t *testing.T) {
		// The host clears Interrupted when the next message is written and on
		// an explicit stop, so status.json then carries none.
		for _, hostState := range []string{"working", "idle", "stopped"} {
			assert.Nil(t, judged(t, &runner.Status{State: hostState}, "working").Blocked, hostState)
		}
	})
	t.Run("a ws runner with interrupted set is never blocked", func(t *testing.T) {
		f := newFixture(t)
		f.m.UseRunners(&runnerReaderMock{
			ExistsFunc: func(string) bool { return true },
			StateFunc: func(string, time.Time) (string, int, *runner.Status, *runner.Run) {
				return "working", 1, &runner.Status{State: "idle", Interrupted: &session.Interrupted{Step: 1}}, nil
			},
		})
		wsRec := &record{sess: workspace.Session{Kind: workspace.SessionRunner, RunnerSessionID: "rn-3f2a9c1e", Runner: workspace.RunnerWS, StartedAt: recordedAt}}
		sess, _ := newReader(f.m, false).judge(t.Context(), "x", wsRec)
		assert.Nil(t, sess.Blocked)
	})
	t.Run("a live host's state comes from status.json", func(t *testing.T) {
		for hostState, want := range map[string]State{"starting": StateStarting, "working": StateWorking, "idle": StateIdle, "stopped": StateStopped, "": StateWorking} {
			assert.Equal(t, want, judged(t, &runner.Status{State: hostState}, "working").State, hostState)
		}
	})
	t.Run("a host that exited reads stopped, not idle", func(t *testing.T) {
		assert.Equal(t, StateStopped, judged(t, &runner.Status{State: "failed"}, "idle").State)
		assert.Equal(t, StateStopped, judged(t, &runner.Status{State: "stopped"}, "idle").State)
	})
	t.Run("a dead or unknown host keeps the reader's state", func(t *testing.T) {
		assert.Equal(t, StateStopped, judged(t, &runner.Status{State: "idle"}, "stopped").State)
		assert.Equal(t, StateUnknown, judged(t, &runner.Status{State: "idle"}, "unknown").State)
	})
	t.Run("a ws runner's state is the reader's", func(t *testing.T) {
		f := newFixture(t)
		f.m.UseRunners(&runnerReaderMock{
			ExistsFunc: func(string) bool { return true },
			StateFunc: func(string, time.Time) (string, int, *runner.Status, *runner.Run) {
				return "working", 1, &runner.Status{State: "idle"}, nil
			},
		})
		wsRec := &record{sess: workspace.Session{Kind: workspace.SessionRunner, RunnerSessionID: "rn-3f2a9c1e", Runner: workspace.RunnerWS, StartedAt: recordedAt}}
		sess, _ := newReader(f.m, false).judge(t.Context(), "x", wsRec)
		assert.Equal(t, StateWorking, sess.State)
	})
	t.Run("no status is not blocked", func(t *testing.T) {
		assert.Nil(t, judged(t, nil, "unknown").Blocked)
	})
	t.Run("a ws runner with a failed state is never blocked", func(t *testing.T) {
		f := newFixture(t)
		f.m.UseRunners(&runnerReaderMock{
			ExistsFunc: func(string) bool { return true },
			StateFunc: func(string, time.Time) (string, int, *runner.Status, *runner.Run) {
				return "working", 1, &runner.Status{State: "failed"}, nil
			},
		})
		wsRec := &record{sess: workspace.Session{Kind: workspace.SessionRunner, RunnerSessionID: "rn-3f2a9c1e", Runner: workspace.RunnerWS, StartedAt: recordedAt}}
		sess, _ := newReader(f.m, false).judge(t.Context(), "x", wsRec)
		assert.Nil(t, sess.Blocked)
		assert.Equal(t, RunnerWS, sess.Runner)
	})
}

// Every session state maps through the one table: a Blocked state is a
// Blocked child, whatever else is not, and the neutral state stays idle.
func TestHeadlessStatesFollowSessionStates(t *testing.T) {
	t.Parallel()
	states := []session.State{
		session.StateStarting, session.StateWorking, session.StateIdle, session.StateNeedsApproval,
		session.StateSignedOut, session.StateLimited, session.StateStopped, session.StateFailed,
	}
	for _, s := range states {
		t.Run(string(s), func(t *testing.T) {
			t.Parallel()
			st := &runner.Status{State: string(s), Detail: "d"}
			blocked := headlessBlocked(RunnerClaudeHeadless, st)
			assert.Equal(t, s.Blocked(), blocked != nil)
			if blocked != nil {
				assert.NotEmpty(t, blocked.Reason)
				assert.Equal(t, "d", blocked.Detail)
			}
			if s.Blocked() && s != session.StateFailed {
				assert.Equal(t, string(StateIdle), headlessState(RunnerClaudeHeadless, string(StateWorking), st))
			}
		})
	}
}
