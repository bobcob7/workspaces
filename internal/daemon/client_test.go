package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/envproto"
	"github.com/bobcob7/workspaces/internal/session"
)

func TestClient_Status(t *testing.T) {
	t.Parallel()
	t.Run("nothing listening is ErrNotRunning", func(t *testing.T) {
		_, err := Dial(testPaths(t)).Status(t.Context())
		require.ErrorIs(t, err, ErrNotRunning)
	})
	t.Run("a running daemon answers its runners", func(t *testing.T) {
		p := testPaths(t)
		sup := &RunnerSupervisorMock{
			ReconcileFunc: noopReconcile, WatchFunc: noopWatch, WarningsFunc: noWarnings,
			IdleFunc: func() bool { return true },
			RunnersFunc: func() []RunnerStatus {
				return []RunnerStatus{{Workspace: "w", Session: "rn-1", PID: 5, State: "working"}}
			},
		}
		startDaemon(t, p, daemonRun{origin: OriginManaged, sup: sup, opts: fastOptions()})
		st, err := Dial(p).Status(t.Context())
		require.NoError(t, err)
		require.Len(t, st.Runners, 1)
		assert.Equal(t, "rn-1", st.Runners[0].Session)
	})
}

func TestClient_StartRunner(t *testing.T) {
	t.Parallel()
	t.Run("returns the pid the supervisor started", func(t *testing.T) {
		p := testPaths(t)
		sup := &RunnerSupervisorMock{
			ReconcileFunc: noopReconcile, WatchFunc: noopWatch, WarningsFunc: noWarnings,
			IdleFunc:    func() bool { return true },
			RunnersFunc: func() []RunnerStatus { return nil },
			StartFunc:   func(context.Context, string, bool) (int, error) { return 99, nil },
		}
		startDaemon(t, p, daemonRun{origin: OriginManaged, sup: sup, opts: fastOptions()})
		pid, err := Dial(p).StartRunner(t.Context(), "ws-1", true)
		require.NoError(t, err)
		assert.Equal(t, 99, pid)
		calls := sup.StartCalls()
		require.Len(t, calls, 1)
		assert.Equal(t, "ws-1", calls[0].ID)
		assert.True(t, calls[0].Resume)
	})
	t.Run("a daemon that doesn't supervise answers not_supervising", func(t *testing.T) {
		p := testPaths(t)
		startDaemon(t, p, daemonRun{origin: OriginManaged, sup: NopSupervisor{}, opts: fastOptions()})
		_, err := Dial(p).StartRunner(t.Context(), "ws-1", false)
		assertRemoteCode(t, err, "not_supervising")
	})
}

func TestClient_StopRunner(t *testing.T) {
	t.Parallel()
	t.Run("stops the runner through the supervisor", func(t *testing.T) {
		p := testPaths(t)
		sup := &RunnerSupervisorMock{
			ReconcileFunc: noopReconcile, WatchFunc: noopWatch, WarningsFunc: noWarnings,
			IdleFunc:    func() bool { return true },
			RunnersFunc: func() []RunnerStatus { return nil },
			StopFunc:    func(context.Context, string) (bool, error) { return true, nil },
		}
		startDaemon(t, p, daemonRun{origin: OriginManaged, sup: sup, opts: fastOptions()})
		stopped, err := Dial(p).StopRunner(t.Context(), "ws-1")
		require.NoError(t, err)
		assert.True(t, stopped)
		require.Len(t, sup.StopCalls(), 1)
	})
	t.Run("a runner that had exited reports false", func(t *testing.T) {
		p := testPaths(t)
		sup := &RunnerSupervisorMock{
			ReconcileFunc: noopReconcile, WatchFunc: noopWatch, WarningsFunc: noWarnings,
			IdleFunc:    func() bool { return true },
			RunnersFunc: func() []RunnerStatus { return nil },
			StopFunc:    func(context.Context, string) (bool, error) { return false, nil },
		}
		startDaemon(t, p, daemonRun{origin: OriginManaged, sup: sup, opts: fastOptions()})
		stopped, err := Dial(p).StopRunner(t.Context(), "ws-1")
		require.NoError(t, err)
		assert.False(t, stopped)
	})
	t.Run("a supervisor error is an internal remote error", func(t *testing.T) {
		p := testPaths(t)
		sup := &RunnerSupervisorMock{
			ReconcileFunc: noopReconcile, WatchFunc: noopWatch, WarningsFunc: noWarnings,
			IdleFunc:    func() bool { return true },
			RunnersFunc: func() []RunnerStatus { return nil },
			StopFunc:    func(context.Context, string) (bool, error) { return false, errors.New("boom") },
		}
		startDaemon(t, p, daemonRun{origin: OriginManaged, sup: sup, opts: fastOptions()})
		_, err := Dial(p).StopRunner(t.Context(), "ws-1")
		assertRemoteCode(t, err, "internal")
		assert.Contains(t, err.Error(), "boom")
	})
}

func TestClient_Preflight(t *testing.T) {
	t.Parallel()
	t.Run("a daemon that doesn't supervise answers not_supervising", func(t *testing.T) {
		p := testPaths(t)
		startDaemon(t, p, daemonRun{origin: OriginManaged, sup: NopSupervisor{}, opts: fastOptions()})
		_, err := Dial(p).Preflight(t.Context(), PreflightRequest{Role: "implementer"})
		assertRemoteCode(t, err, "not_supervising")
	})
	t.Run("a body that isn't an object is a usage error", func(t *testing.T) {
		p := testPaths(t)
		startDaemon(t, p, daemonRun{origin: OriginManaged, sup: NopSupervisor{}, opts: fastOptions()})
		err := Dial(p).do(t.Context(), http.MethodPost, "/v1/preflight", "not an object", nil)
		assertRemoteCode(t, err, "usage")
	})
}

func TestClient_Shutdown(t *testing.T) {
	t.Parallel()
	t.Run("a shutdown of a daemon that isn't running is ErrNotRunning", func(t *testing.T) {
		_, err := Dial(testPaths(t)).Shutdown(t.Context(), false)
		require.ErrorIs(t, err, ErrNotRunning)
	})
}

func assertRemoteCode(t *testing.T, err error, code string) {
	t.Helper()
	require.Error(t, err)
	remote, ok := errors.AsType[*RemoteError](err)
	require.True(t, ok, "want a RemoteError, got %v", err)
	assert.Equal(t, code, remote.Code)
}

func TestClient_ReloadEnvironments(t *testing.T) {
	t.Parallel()
	t.Run("nothing listening is ErrNotRunning", func(t *testing.T) {
		err := Dial(testPaths(t)).ReloadEnvironments(t.Context())
		require.ErrorIs(t, err, ErrNotRunning)
	})
}

func TestClient_Scope(t *testing.T) {
	t.Parallel()
	t.Run("a refusal decodes into the reply's error", func(t *testing.T) {
		p := scopeDaemon(t, func(context.Context, string, string, json.RawMessage) envproto.Reply {
			return envproto.Reply{Error: &envproto.ReplyError{Code: "not_descendant", Details: map[string]any{"workspace": "c"}}}
		})
		reply, err := Dial(p).Scope(t.Context(), "child", map[string]any{"child": "c"})
		require.NoError(t, err)
		assert.False(t, reply.OK)
		require.NotNil(t, reply.Error)
		assert.Equal(t, "not_descendant", reply.Error.Code)
		assert.Equal(t, "c", reply.Error.Details["workspace"])
	})
}

func TestClient_CallEnvironment(t *testing.T) {
	t.Parallel()
	t.Run("a 200 answer decodes the reply", func(t *testing.T) {
		p := callDaemon(t, func(context.Context, string, CallRequest) (CallReply, error) {
			return CallReply{Reply: []byte(`{"ok":true,"result":null,"error":null}`)}, nil
		})
		res, err := Dial(p).CallEnvironment(t.Context(), "linux", callRequest("workspace.list"))
		require.NoError(t, err)
		assert.JSONEq(t, `{"ok":true,"result":null,"error":null}`, string(res.Reply))
	})
	t.Run("a 503 is a RemoteError with environment_offline and its details", func(t *testing.T) {
		p := callDaemon(t, func(context.Context, string, CallRequest) (CallReply, error) {
			return CallReply{}, &HostError{Err: ErrEnvironmentOffline, Details: map[string]any{"reason": "timeout"}}
		})
		_, err := Dial(p).CallEnvironment(t.Context(), "linux", callRequest("workspace.list"))
		assertRemoteCode(t, err, "environment_offline")
		remote, ok := errors.AsType[*RemoteError](err)
		require.True(t, ok)
		assert.Equal(t, "timeout", remote.Details["reason"])
	})
}

func deliverSupervisor(send func(string, string) error, approve func(string, session.Decision) error) *RunnerSupervisorMock {
	return &RunnerSupervisorMock{
		ReconcileFunc: noopReconcile, WatchFunc: noopWatch, WarningsFunc: noWarnings,
		IdleFunc:    func() bool { return true },
		RunnersFunc: func() []RunnerStatus { return nil },
		SendFunc: func(_ context.Context, id, text string) (session.Sent, error) {
			return session.Sent{ID: "m-1", State: "written"}, send(id, text)
		},
		ApproveFunc: func(_ context.Context, id string, d session.Decision) error { return approve(id, d) },
		DeliverFunc: func(context.Context, string) (session.Delivery, error) {
			return session.Delivery{Written: 2, Queued: 1}, nil
		},
		InterruptFunc: func(context.Context, string) error { return nil },
	}
}

// sendErr is the error of a SendRunner call.
func sendErr(_ session.Sent, err error) error { return err }

func sendOK(string, string) error              { return nil }
func approveOK(string, session.Decision) error { return nil }

func TestClient_SendRunner(t *testing.T) {
	t.Parallel()
	t.Run("delivers the text", func(t *testing.T) {
		p := testPaths(t)
		sup := deliverSupervisor(sendOK, approveOK)
		startDaemon(t, p, daemonRun{origin: OriginManaged, sup: sup, opts: fastOptions()})
		_, err := Dial(p).SendRunner(t.Context(), "ws-1", "hello")
		require.NoError(t, err)
		calls := sup.SendCalls()
		require.Len(t, calls, 1)
		assert.Equal(t, "ws-1", calls[0].ID)
		assert.Equal(t, "hello", calls[0].Text)
	})
	t.Run("a session that has not echoed answers written, not delivered", func(t *testing.T) {
		p := testPaths(t)
		sup := deliverSupervisor(sendOK, approveOK)
		startDaemon(t, p, daemonRun{origin: OriginManaged, sup: sup, opts: fastOptions()})
		sent, err := Dial(p).SendRunner(t.Context(), "ws-1", "hello")
		require.NoError(t, err)
		assert.Equal(t, session.Sent{ID: "m-1", State: "written"}, sent)
	})
	t.Run("empty text is usage and delivers nothing", func(t *testing.T) {
		p := testPaths(t)
		sup := deliverSupervisor(sendOK, approveOK)
		startDaemon(t, p, daemonRun{origin: OriginManaged, sup: sup, opts: fastOptions()})
		assertRemoteCode(t, sendErr(Dial(p).SendRunner(t.Context(), "ws-1", "")), "usage")
		assert.Empty(t, sup.SendCalls())
	})
	t.Run("a body over 64 KiB is usage", func(t *testing.T) {
		p := testPaths(t)
		sup := deliverSupervisor(sendOK, approveOK)
		startDaemon(t, p, daemonRun{origin: OriginManaged, sup: sup, opts: fastOptions()})
		assertRemoteCode(t, sendErr(Dial(p).SendRunner(t.Context(), "ws-1", strings.Repeat("a", 65<<10))), "usage")
		assert.Empty(t, sup.SendCalls())
	})
	t.Run("session_not_running passes through", func(t *testing.T) {
		p := testPaths(t)
		sup := deliverSupervisor(func(string, string) error {
			return &RemoteError{Code: "session_not_running", Message: "no"}
		}, approveOK)
		startDaemon(t, p, daemonRun{origin: OriginManaged, sup: sup, opts: fastOptions()})
		assertRemoteCode(t, sendErr(Dial(p).SendRunner(t.Context(), "ws-1", "hi")), "session_not_running")
	})
	t.Run("a daemon that doesn't supervise answers not_supervising", func(t *testing.T) {
		p := testPaths(t)
		startDaemon(t, p, daemonRun{origin: OriginManaged, sup: NopSupervisor{}, opts: fastOptions()})
		assertRemoteCode(t, sendErr(Dial(p).SendRunner(t.Context(), "ws-1", "hi")), "not_supervising")
	})
}

func TestClient_ApproveRunner(t *testing.T) {
	t.Parallel()
	t.Run("delivers the decision", func(t *testing.T) {
		p := testPaths(t)
		sup := deliverSupervisor(sendOK, approveOK)
		startDaemon(t, p, daemonRun{origin: OriginManaged, sup: sup, opts: fastOptions()})
		require.NoError(t, Dial(p).ApproveRunner(t.Context(), "ws-1", session.Decision{RequestID: "r1", Allow: true, Message: "ok"}))
		calls := sup.ApproveCalls()
		require.Len(t, calls, 1)
		assert.Equal(t, "ws-1", calls[0].ID)
		assert.Equal(t, session.Decision{RequestID: "r1", Allow: true, Message: "ok"}, calls[0].D)
	})
	t.Run("an empty request id is usage", func(t *testing.T) {
		p := testPaths(t)
		sup := deliverSupervisor(sendOK, approveOK)
		startDaemon(t, p, daemonRun{origin: OriginManaged, sup: sup, opts: fastOptions()})
		assertRemoteCode(t, Dial(p).ApproveRunner(t.Context(), "ws-1", session.Decision{Allow: true}), "usage")
		assert.Empty(t, sup.ApproveCalls())
	})
}

func TestClient_DeliverRunner(t *testing.T) {
	t.Parallel()
	t.Run("asks for a delivery and returns the counts", func(t *testing.T) {
		p := testPaths(t)
		sup := deliverSupervisor(sendOK, approveOK)
		startDaemon(t, p, daemonRun{origin: OriginManaged, sup: sup, opts: fastOptions()})
		got, err := Dial(p).DeliverRunner(t.Context(), "ws-1")
		require.NoError(t, err)
		assert.Equal(t, session.Delivery{Written: 2, Queued: 1}, got)
		require.Len(t, sup.DeliverCalls(), 1)
		assert.Equal(t, "ws-1", sup.DeliverCalls()[0].ID)
	})
	t.Run("the route answers queued and written", func(t *testing.T) {
		p := testPaths(t)
		startDaemon(t, p, daemonRun{origin: OriginManaged, sup: deliverSupervisor(sendOK, approveOK), opts: fastOptions()})
		resp := dialRaw(t, p.Socket).send(t, "POST /v1/runners/ws-1/deliver HTTP/1.1\r\nHost: ws-daemon\r\nContent-Type: application/json\r\nContent-Length: 2\r\n\r\n{}")
		defer func() { _ = resp.Body.Close() }()
		raw, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.JSONEq(t, `{"queued": 1, "written": 2}`, string(raw))
	})
	t.Run("session_not_running passes through", func(t *testing.T) {
		p := testPaths(t)
		sup := deliverSupervisor(sendOK, approveOK)
		sup.DeliverFunc = func(context.Context, string) (session.Delivery, error) {
			return session.Delivery{}, &RemoteError{Code: "session_not_running", Message: "no"}
		}
		startDaemon(t, p, daemonRun{origin: OriginManaged, sup: sup, opts: fastOptions()})
		_, err := Dial(p).DeliverRunner(t.Context(), "ws-1")
		assertRemoteCode(t, err, "session_not_running")
	})
	t.Run("a daemon that doesn't supervise answers not_supervising", func(t *testing.T) {
		p := testPaths(t)
		startDaemon(t, p, daemonRun{origin: OriginManaged, sup: NopSupervisor{}, opts: fastOptions()})
		_, err := Dial(p).DeliverRunner(t.Context(), "ws-1")
		assertRemoteCode(t, err, "not_supervising")
	})
}

func TestClient_InterruptRunner(t *testing.T) {
	t.Parallel()
	t.Run("asks for an interrupt and the route answers interrupted true", func(t *testing.T) {
		p := testPaths(t)
		sup := deliverSupervisor(sendOK, approveOK)
		startDaemon(t, p, daemonRun{origin: OriginManaged, sup: sup, opts: fastOptions()})
		require.NoError(t, Dial(p).InterruptRunner(t.Context(), "ws-1"))
		require.Len(t, sup.InterruptCalls(), 1)
		resp := dialRaw(t, p.Socket).send(t, "POST /v1/runners/ws-1/interrupt HTTP/1.1\r\nHost: ws-daemon\r\nContent-Type: application/json\r\nContent-Length: 2\r\n\r\n{}")
		defer func() { _ = resp.Body.Close() }()
		raw, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.JSONEq(t, `{"interrupted": true}`, string(raw))
	})
	t.Run("session_not_running passes through", func(t *testing.T) {
		p := testPaths(t)
		sup := deliverSupervisor(sendOK, approveOK)
		sup.InterruptFunc = func(context.Context, string) error {
			return &RemoteError{Code: "session_not_running", Message: "no"}
		}
		startDaemon(t, p, daemonRun{origin: OriginManaged, sup: sup, opts: fastOptions()})
		assertRemoteCode(t, Dial(p).InterruptRunner(t.Context(), "ws-1"), "session_not_running")
	})
	t.Run("a daemon that doesn't supervise answers not_supervising", func(t *testing.T) {
		p := testPaths(t)
		startDaemon(t, p, daemonRun{origin: OriginManaged, sup: NopSupervisor{}, opts: fastOptions()})
		assertRemoteCode(t, Dial(p).InterruptRunner(t.Context(), "ws-1"), "not_supervising")
	})
}
