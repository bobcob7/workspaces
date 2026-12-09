package claudehost

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/runner"
	"github.com/bobcob7/workspaces/internal/session"
)

// factoryFor builds the rig's session for workspace "ws-1" and counts calls.
func factoryFor(r *rig, calls *int) SessionFactory {
	return func(context.Context, string) (*Session, error) {
		*calls++
		return r.session(), nil
	}
}

func TestManager_Start(t *testing.T) {
	t.Parallel()
	t.Run("opens a session that then runs the first turn", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "auto")
		calls := 0
		m := NewManager(factoryFor(r, &calls), time.Second)
		t.Cleanup(func() { m.Shutdown(context.Background()) })
		require.NoError(t, m.Start(t.Context(), "ws-1"))
		assert.True(t, m.Live("ws-1"))
		r.awaitStatus(t, "first result", idleWithTurns(1))
	})
	t.Run("a live session is left alone", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "auto")
		calls := 0
		m := NewManager(factoryFor(r, &calls), time.Second)
		t.Cleanup(func() { m.Shutdown(context.Background()) })
		require.NoError(t, m.Start(t.Context(), "ws-1"))
		require.NoError(t, m.Resume(t.Context(), "ws-1"))
		assert.Equal(t, 1, calls)
	})
	t.Run("concurrent starts of one id build and open one session", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "auto")
		var calls atomic.Int32
		entered, release := make(chan struct{}, 8), make(chan struct{})
		m := NewManager(func(context.Context, string) (*Session, error) {
			calls.Add(1)
			entered <- struct{}{}
			<-release
			return r.session(), nil
		}, time.Second)
		t.Cleanup(func() { m.Shutdown(context.Background()) })
		var wg sync.WaitGroup
		errs := make([]error, 8)
		wg.Go(func() { errs[0] = m.Start(t.Context(), "ws-1") })
		<-entered // the build is in flight; the others start behind it
		for i := 1; i < len(errs); i++ {
			wg.Go(func() { errs[i] = m.Start(t.Context(), "ws-1") })
		}
		close(release)
		wg.Wait()
		for _, err := range errs {
			require.NoError(t, err)
		}
		assert.Equal(t, int32(1), calls.Load())
		assert.True(t, m.Live("ws-1"))
	})
	t.Run("a start that waits for a failed start tries again", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "auto")
		var calls atomic.Int32
		entered, release := make(chan struct{}), make(chan struct{})
		m := NewManager(func(context.Context, string) (*Session, error) {
			if calls.Add(1) == 1 {
				close(entered)
				<-release
				return nil, errors.New("first fails")
			}
			return r.session(), nil
		}, time.Second)
		t.Cleanup(func() { m.Shutdown(context.Background()) })
		first := make(chan error, 1)
		go func() { first <- m.Start(t.Context(), "ws-1") }()
		<-entered // the failing build is in flight, so the next Start is the second call
		second := make(chan error, 1)
		go func() { second <- m.Start(t.Context(), "ws-1") }()
		close(release)
		require.NoError(t, <-second)
		require.Error(t, <-first)
		assert.True(t, m.Live("ws-1"))
	})
	t.Run("a factory error is returned and nothing is live", func(t *testing.T) {
		t.Parallel()
		m := NewManager(func(context.Context, string) (*Session, error) { return nil, errors.New("no run") }, time.Second)
		err := m.Start(t.Context(), "ws-1")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "no run")
		assert.False(t, m.Live("ws-1"))
	})
	t.Run("a session that fails to open is not live", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "yolo") // a policy ws refuses: the run is recorded as failed, not started
		calls := 0
		m := NewManager(factoryFor(r, &calls), time.Second)
		require.NoError(t, m.Start(t.Context(), "ws-1"))
		assert.False(t, m.Live("ws-1"))
	})
}

func TestManager_Send(t *testing.T) {
	t.Parallel()
	t.Run("reaches the session of that id", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "auto")
		calls := 0
		m := NewManager(factoryFor(r, &calls), time.Second)
		t.Cleanup(func() { m.Shutdown(context.Background()) })
		require.NoError(t, m.Start(t.Context(), "ws-1"))
		r.awaitStatus(t, "first result", idleWithTurns(1))
		_, sendErr := m.Send(t.Context(), "ws-1", "again")
		require.NoError(t, sendErr)
		r.awaitStatus(t, "second result", idleWithTurns(2))
	})
	t.Run("an unknown id is ErrNoSession", func(t *testing.T) {
		t.Parallel()
		m := NewManager(nil, time.Second)
		_, sendErr := m.Send(t.Context(), "nope", "x")
		require.ErrorIs(t, sendErr, session.ErrNoSession)
	})
}

func TestManager_Approve(t *testing.T) {
	t.Parallel()
	t.Run("reaches the session of that id", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "ask")
		r.cfg.Run.Prompt = "ask touch x"
		calls := 0
		m := NewManager(factoryFor(r, &calls), time.Second)
		t.Cleanup(func() { m.Shutdown(context.Background()) })
		require.NoError(t, m.Start(t.Context(), "ws-1"))
		r.awaitStatus(t, "needs approval", needsApproval)
		require.NoError(t, m.Approve(t.Context(), "ws-1", session.Decision{RequestID: "req-1", Allow: true}))
		r.awaitStatus(t, "idle", idleWithTurns(1))
	})
	t.Run("an unknown id is ErrNoSession", func(t *testing.T) {
		t.Parallel()
		m := NewManager(nil, time.Second)
		require.ErrorIs(t, m.Approve(t.Context(), "nope", session.Decision{}), session.ErrNoSession)
	})
}

func TestManager_Stop(t *testing.T) {
	t.Parallel()
	t.Run("ends the session, records exit stopped and forgets it", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "auto")
		calls := 0
		m := NewManager(factoryFor(r, &calls), time.Second)
		require.NoError(t, m.Start(t.Context(), "ws-1"))
		r.awaitStatus(t, "first result", idleWithTurns(1))
		require.NoError(t, m.Stop(t.Context(), "ws-1"))
		assert.False(t, m.Live("ws-1"))
		st := r.status(t)
		require.NotNil(t, st.Exit)
		assert.Equal(t, "stopped", *st.Exit)
		_, sendErr := m.Send(t.Context(), "ws-1", "x")
		require.ErrorIs(t, sendErr, session.ErrNoSession)
	})
	t.Run("a session that fails to stop is returned and stays held", func(t *testing.T) {
		t.Parallel()
		m := NewManager(nil, time.Second)
		m.sessions["ws-1"] = newRig(t, "auto").session() // never opened, so Stop fails
		require.ErrorIs(t, m.Stop(t.Context(), "ws-1"), session.ErrNotRunning)
		_, err := m.get("ws-1")
		assert.NoError(t, err, "a failed stop does not forget the session")
	})
	t.Run("an unknown id is ErrNoSession", func(t *testing.T) {
		t.Parallel()
		m := NewManager(nil, time.Second)
		require.ErrorIs(t, m.Stop(t.Context(), "nope"), session.ErrNoSession)
	})
}

func TestManager_Shutdown(t *testing.T) {
	t.Parallel()
	t.Run("ends every session with the marker kept and exit unset", func(t *testing.T) {
		t.Parallel()
		a, b := newRig(t, "auto"), newRig(t, "auto")
		a.cfg.Run.Prompt, b.cfg.Run.Prompt = "hold", "hold"
		rigs := map[string]*rig{"a": a, "b": b}
		m := NewManager(func(_ context.Context, id string) (*Session, error) { return rigs[id].session(), nil }, 5*time.Second)
		require.NoError(t, m.Start(t.Context(), "a"))
		require.NoError(t, m.Start(t.Context(), "b"))
		for _, r := range rigs {
			r.awaitStatus(t, "working with a child", func(st *runner.Status) bool { return st.State == "working" && st.ChildPID != 0 })
		}
		m.Shutdown(t.Context())
		for id, r := range rigs {
			assert.False(t, m.Live(id))
			assert.Nil(t, r.status(t).Exit)
			assert.NotNil(t, r.marker(t))
		}
	})
}

func TestManager_Shutdown_unfinished(t *testing.T) {
	t.Parallel()
	t.Run("a session that is not live is not reported", func(t *testing.T) {
		t.Parallel()
		m := NewManager(nil, time.Second)
		m.sessions["ws-1"] = newRig(t, "auto").session()
		assert.Empty(t, m.Shutdown(t.Context()))
	})
}

func TestManager_Live(t *testing.T) {
	t.Parallel()
	t.Run("an unknown id is not live", func(t *testing.T) {
		t.Parallel()
		assert.False(t, NewManager(nil, 0).Live("x"))
	})
}

func TestManager_Shutdown_inFlightStart(t *testing.T) {
	t.Parallel()
	t.Run("a start in flight is waited for and its session is shut down", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "auto")
		entered, release := make(chan struct{}), make(chan struct{})
		m := NewManager(func(context.Context, string) (*Session, error) {
			close(entered)
			<-release
			return r.session(), nil
		}, time.Second)
		startErr := make(chan error, 1)
		go func() { startErr <- m.Start(context.Background(), "ws-1") }()
		<-entered
		done := make(chan []string, 1)
		go func() { done <- m.Shutdown(context.Background()) }()
		require.Eventually(t, func() bool {
			m.mu.Lock()
			defer m.mu.Unlock()
			return m.closing
		}, 5*time.Second, time.Millisecond)
		select {
		case <-done:
			t.Fatal("Shutdown returned while a start was in flight")
		case <-time.After(50 * time.Millisecond):
		}
		close(release)
		assert.Empty(t, <-done)
		startResult := <-startErr // nil or a cancelled start: either is fine
		t.Logf("start: %v", startResult)
		assert.False(t, m.Live("ws-1"), "a session started during Shutdown must not outlive it")
	})
	t.Run("a start after Shutdown is rejected without building anything", func(t *testing.T) {
		t.Parallel()
		var calls atomic.Int32
		m := NewManager(func(context.Context, string) (*Session, error) {
			calls.Add(1)
			return nil, errors.New("must not be built")
		}, time.Second)
		m.Shutdown(context.Background())
		err := m.Start(context.Background(), "ws-1")
		require.ErrorIs(t, err, errManagerClosed)
		assert.Zero(t, calls.Load())
		require.ErrorIs(t, m.Resume(context.Background(), "ws-1"), errManagerClosed)
	})
	t.Run("Shutdown cancels the context of a start in flight", func(t *testing.T) {
		t.Parallel()
		entered := make(chan struct{})
		m := NewManager(func(ctx context.Context, _ string) (*Session, error) {
			close(entered)
			<-ctx.Done()
			return nil, ctx.Err()
		}, time.Second)
		startErr := make(chan error, 1)
		go func() { startErr <- m.Start(context.Background(), "ws-1") }()
		<-entered
		assert.Empty(t, m.Shutdown(context.Background()))
		require.ErrorIs(t, <-startErr, context.Canceled)
	})
}

func TestManager_DeliverInterrupt(t *testing.T) {
	t.Parallel()
	t.Run("deliver reaches the session of that id", func(t *testing.T) {
		t.Parallel()
		r := deliverRig(t)
		calls := 0
		m := NewManager(factoryFor(r, &calls), time.Second)
		t.Cleanup(func() { m.Shutdown(context.Background()) })
		require.NoError(t, m.Start(t.Context(), "ws-1"))
		r.awaitStatus(t, "first result", idleWithTurns(1))
		msg := r.put(t, "parent-1", mail.KindNote, "hello")
		got, err := m.Deliver(t.Context(), "ws-1")
		require.NoError(t, err)
		assert.Equal(t, 1, got.Written)
		r.awaitState(t, msg.ID, mail.StateDelivered)
	})
	t.Run("notify wakes the session of that id and ignores an unknown one", func(t *testing.T) {
		t.Parallel()
		r := deliverRig(t)
		r.cfg.Poll = time.Hour
		calls := 0
		m := NewManager(factoryFor(r, &calls), time.Second)
		t.Cleanup(func() { m.Shutdown(context.Background()) })
		require.NoError(t, m.Start(t.Context(), "ws-1"))
		r.awaitStatus(t, "first result", idleWithTurns(1))
		msg := r.put(t, "parent-1", mail.KindNote, "hello")
		m.Notify("nope")
		m.Notify("ws-1")
		require.Eventually(t, func() bool { return strings.Contains(r.wire(t), `<ws-message id="`+msg.ID+`"`) }, 200*time.Millisecond, 5*time.Millisecond, "the message reached claude's stdin")
		r.awaitState(t, msg.ID, mail.StateDelivered)
	})
	t.Run("interrupt reaches the session of that id", func(t *testing.T) {
		t.Parallel()
		r := deliverRig(t)
		r.cfg.RunnerEnv["FAKECLAUDE_HONOR_INTERRUPT"] = "1"
		r.cfg.Run.Prompt = "tool"
		calls := 0
		m := NewManager(factoryFor(r, &calls), time.Second)
		t.Cleanup(func() { m.Shutdown(context.Background()) })
		require.NoError(t, m.Start(t.Context(), "ws-1"))
		r.awaitStatus(t, "working", func(st *runner.Status) bool { return st.State == "working" })
		require.NoError(t, m.Interrupt(t.Context(), "ws-1"))
		require.Eventually(t, func() bool { return strings.Contains(r.wire(t), "INTERRUPT") }, waitFor, 10*time.Millisecond)
	})
	t.Run("an unknown id is ErrNoSession", func(t *testing.T) {
		t.Parallel()
		m := NewManager(nil, time.Second)
		_, err := m.Deliver(t.Context(), "nope")
		require.ErrorIs(t, err, session.ErrNoSession)
		require.ErrorIs(t, m.Interrupt(t.Context(), "nope"), session.ErrNoSession)
	})
}
