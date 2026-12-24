package cli

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/claude"
	"github.com/bobcob7/workspaces/internal/daemon"
	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// typistDaemon is an app whose workspace "a" has a background session, with a
// question of it answered an hour ago. status is what Claude says the session
// does.
type typistDaemon struct {
	*mockedApp
	mu     sync.Mutex
	status string
	sent   []string
}

func newTypistDaemon(t *testing.T) *typistDaemon {
	t.Helper()
	e, _ := newDaemonlessMailApp(t)
	e.outside()
	d := &typistDaemon{mockedApp: e, status: "idle"}
	e.app.claude = &claudeClientMock{
		AgentsFunc: func(context.Context, claude.ListOptions) ([]claude.Session, error) {
			d.mu.Lock()
			defer d.mu.Unlock()
			return []claude.Session{{ID: "s1", PID: 42, Status: d.status}}, nil
		},
		TrustFunc: func(context.Context, string, string, func(string, bool) error) error { return nil },
		RouteFunc: func(string, string) {},
		SendFunc: func(_ context.Context, _ *claude.Session, m string) error {
			d.mu.Lock()
			defer d.mu.Unlock()
			d.sent = append(d.sent, m)
			return nil
		},
	}
	e.store.SessionFunc = func(string) (workspace.Session, error) {
		return workspace.Session{Kind: workspace.SessionClaude, ClaudeSessionID: "s1"}, nil
	}
	old := mail.NewFileStore(e.app.paths.State, func() time.Time { return time.Now().Add(-time.Hour) })
	q, err := old.Append(t.Context(), mailRoot, mail.Message{Kind: mail.KindQuestion, From: agentParty("a"), To: personParty(), Body: "which?"})
	require.NoError(t, err)
	_, err = old.Append(t.Context(), mailRoot, mail.Message{Kind: mail.KindAnswer, From: personParty(), To: agentParty("a"), ReplyTo: q.ID, Thread: q.Thread, Body: "v2"})
	require.NoError(t, err)
	return d
}

func (d *typistDaemon) typed() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.sent)
}

// run serves ws daemon run until the test ends; done gets its result.
func (d *typistDaemon) run(t *testing.T, origin string) <-chan error {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done, ended := make(chan error, 1), make(chan struct{})
	go func() {
		defer close(ended)
		done <- d.app.runDaemonRun(ctx, origin)
	}()
	t.Cleanup(func() {
		cancel()
		<-ended
	})
	return done
}

func TestApp_runDaemonRunTypist(t *testing.T) {
	t.Run("the daemon types late answers, over the store its service writes", func(t *testing.T) {
		d := newTypistDaemon(t)
		q := seed(t, d.mockedApp, &mail.Message{Kind: mail.KindQuestion, From: agentParty("a"), To: personParty(), Body: "and now?"})
		d.run(t, daemon.OriginManaged)
		require.Eventually(t, func() bool { return d.typed() == 1 }, 10*time.Second, 10*time.Millisecond)
		// A typist over a store of its own would not see this write.
		client := daemon.Dial(d.app.daemonPaths())
		_, err := client.MailReply(t.Context(), mailapi.ReplyRequest{Caller: personCaller(), ID: q.ID, Body: "go", Workspace: "a"})
		require.NoError(t, err)
		require.Eventually(t, func() bool { return d.typed() == 2 }, 20*time.Second, 50*time.Millisecond)
	})
	t.Run("a transient daemon doesn't exit idle with a notice owed", func(t *testing.T) {
		d := newTypistDaemon(t)
		d.status = "busy"
		d.app.daemonIdle = 100 * time.Millisecond
		done := d.run(t, daemon.OriginTransient)
		select {
		case err := <-done:
			t.Fatalf("the daemon exited with a notice owed: %v", err)
		case <-time.After(time.Second):
		}
		assert.Zero(t, d.typed())
	})
	t.Run("and does exit idle with none", func(t *testing.T) {
		d := newTypistDaemon(t)
		d.app.daemonIdle = 100 * time.Millisecond
		done := d.run(t, daemon.OriginTransient)
		select {
		case err := <-done:
			require.NoError(t, err)
		case <-time.After(10 * time.Second):
			t.Fatal("the daemon didn't exit")
		}
		assert.Equal(t, 1, d.typed())
	})
}
