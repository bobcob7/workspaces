package cli

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/claudehost"
	"github.com/bobcob7/workspaces/internal/daemon"
	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
	"github.com/bobcob7/workspaces/internal/mailsvc"
	"github.com/bobcob7/workspaces/internal/proc"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// mailTreeApp is an app whose workspaces are boss > kid, plus a stranger.
func mailTreeApp(t *testing.T) *App {
	t.Helper()
	app, _, _ := newDaemonTestApp(t)
	app.workspaces = &workspaceStoreMock{
		ListFunc: func() ([]workspace.Workspace, error) {
			return []workspace.Workspace{{ID: "boss"}, {ID: "kid", Parent: "boss"}, {ID: "stranger"}}, nil
		},
		SessionFunc: func(string) (workspace.Session, error) { return workspace.Session{}, workspace.ErrNoSession },
	}
	return app
}

func TestMailTree(t *testing.T) {
	t.Parallel()
	app := mailTreeApp(t)
	tree := mailTree{workspaces: app.workspaces, state: app.paths.State, log: slog.New(slog.DiscardHandler), self: localRef}
	t.Run("root, ancestors and relations come from the workspace records", func(t *testing.T) {
		root, ok := tree.Root("kid")
		assert.True(t, ok)
		assert.Equal(t, "boss", root)
		_, ok = tree.Root("nobody")
		assert.False(t, ok)
		assert.Equal(t, []string{"boss"}, tree.Ancestors("kid"))
		assert.Empty(t, tree.Ancestors("boss"))
		rel, ok := tree.Relation("kid", "boss")
		assert.True(t, ok)
		assert.Equal(t, "parent", rel)
		rel, ok = tree.Relation("boss", "kid")
		assert.True(t, ok)
		assert.Equal(t, "child", rel)
		_, ok = tree.Relation("kid", "stranger")
		assert.False(t, ok)
		_, ok = tree.Relation("nobody", "boss")
		assert.False(t, ok)
	})
	t.Run("a tree with no scope file has no granter", func(t *testing.T) {
		_, _, ok := tree.Granter("boss")
		assert.False(t, ok)
	})
}

func TestApp_mailService(t *testing.T) {
	t.Parallel()
	t.Run("the daemon serves mail between a parent and a child, and the log has one writer's lines", func(t *testing.T) {
		app := mailTreeApp(t)
		log := slog.New(slog.NewJSONHandler(io.Discard, nil))
		store := mailsvc.NewNotifyingStore(mail.NewFileStore(app.paths.State, nil))
		sessions := claudehost.NewManager(nil, 0)
		svc := app.mailService(store, daemon.NewSupervisor(app.supervisorConfig("ws"), proc.Reader{}, daemon.OSStarter{}, sessions, log), sessions, log)
		ctx, cancel := context.WithCancel(t.Context())
		t.Cleanup(cancel)
		go func() {
			_ = daemon.Serve(ctx, app.daemonPaths(), daemon.OriginManaged, daemon.NopSupervisor{}, daemon.NopEnvironments{}, log, daemon.WithMail(svc))
		}()
		c := daemon.Dial(app.daemonPaths())
		require.Eventually(t, func() bool { _, err := c.Status(ctx); return err == nil }, 5*time.Second, 10*time.Millisecond)
		kid := mailapi.Caller{Kind: mailapi.KindAgent, Workspace: "kid"}
		sent, err := c.MailSend(ctx, mailapi.SendRequest{Caller: kid, To: "parent", Kind: "note", Body: "done"})
		require.NoError(t, err)
		assert.Equal(t, "boss", sent.To.Workspace)
		inbox, err := c.MailInbox(ctx, mailapi.InboxRequest{Caller: mailapi.Caller{Kind: mailapi.KindAgent, Workspace: "boss"}, MarkRead: true})
		require.NoError(t, err)
		require.Len(t, inbox.Messages, 1)
		assert.Equal(t, "done", inbox.Messages[0].Body)
		_, err = c.MailSend(ctx, mailapi.SendRequest{Caller: kid, To: "stranger", Body: "x"})
		require.Error(t, err)
		_, statErr := os.Stat(filepath.Join(app.paths.State, "boss", "mail", "log.jsonl"))
		require.NoError(t, statErr)
		// The single writer takes no lock file.
		_, lockErr := os.Stat(filepath.Join(app.paths.State, "boss", "mail", "lock"))
		require.ErrorIs(t, lockErr, os.ErrNotExist)
		// A cancel reaches the sessions: this child has none, so the cancel is
		// stored with a warning that it could not be interrupted.
		cancelled, err := c.MailCancel(ctx, mailapi.CancelRequest{Caller: mailapi.Caller{Kind: mailapi.KindAgent, Workspace: "boss"}, To: "kid"})
		require.NoError(t, err)
		require.Len(t, cancelled.Warnings, 1)
		assert.Contains(t, cancelled.Warnings[0], "could not interrupt kid")
	})
}

func TestApp_mailService_person(t *testing.T) {
	t.Parallel()
	t.Run("a root agent asks the person, the feed lists the question, and the reply ends the wait", func(t *testing.T) {
		app := mailTreeApp(t)
		log := slog.New(slog.NewJSONHandler(io.Discard, nil))
		store := mailsvc.NewNotifyingStore(mail.NewFileStore(app.paths.State, nil))
		sessions := claudehost.NewManager(nil, 0)
		svc := app.mailService(store, daemon.NewSupervisor(app.supervisorConfig("ws"), proc.Reader{}, daemon.OSStarter{}, sessions, log), sessions, log)
		ctx, cancel := context.WithCancel(t.Context())
		t.Cleanup(cancel)
		go func() {
			_ = daemon.Serve(ctx, app.daemonPaths(), daemon.OriginManaged, daemon.NopSupervisor{}, daemon.NopEnvironments{}, log, daemon.WithMail(svc))
		}()
		c := daemon.Dial(app.daemonPaths())
		require.Eventually(t, func() bool { _, err := c.Status(ctx); return err == nil }, 5*time.Second, 10*time.Millisecond)
		boss := mailapi.Caller{Kind: mailapi.KindAgent, Workspace: "boss"}
		person := mailapi.Caller{Kind: mailapi.KindPerson}
		asked, err := c.MailAsk(ctx, mailapi.AskRequest{Caller: boss, To: mailapi.TargetPerson, Body: "Merge now?", Options: []string{"Yes", "Wait"}})
		require.NoError(t, err)
		feed, err := c.MailFeed(ctx, mailapi.FeedRequest{Caller: person})
		require.NoError(t, err)
		require.Len(t, feed.Items, 1)
		assert.Equal(t, asked.ID, feed.Items[0].ID)
		assert.Equal(t, []string{"Yes", "Wait"}, feed.Items[0].Options)
		_, err = c.MailReply(ctx, mailapi.ReplyRequest{Caller: person, ID: asked.ID, Body: "Yes", Workspace: "boss"})
		require.NoError(t, err)
		waited, err := c.MailWait(ctx, mailapi.WaitRequest{Caller: boss, ID: asked.ID, WaitMS: 5000})
		require.NoError(t, err)
		require.NotNil(t, waited.Entry)
		assert.Equal(t, "Yes", waited.Entry.Body)
		assert.Equal(t, mailapi.KindPerson, waited.Entry.From.Kind)
	})
}
