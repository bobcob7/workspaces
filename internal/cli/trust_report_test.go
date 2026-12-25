package cli

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/claude"
	"github.com/bobcob7/workspaces/internal/mailapi"
	"github.com/bobcob7/workspaces/internal/mailsvc"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// reportFixture is an app whose daemon client is a mock that records reports.
type reportFixture struct {
	app    *App
	mail   *mailClientMock
	ws     *workspace.Workspace
	marker string
	dials  int
}

func newReportFixture(t *testing.T) *reportFixture {
	t.Helper()
	app, _, _ := newTestApp()
	app.paths = testPaths()
	app.paths.State = t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(app.paths.State, "x"), 0o700))
	f := &reportFixture{app: app, ws: &workspace.Workspace{ID: "x", Path: "/cfg/workspaces/x"}, marker: filepath.Join(app.paths.State, "x", "untrusted")}
	f.mail = &mailClientMock{MailReportFunc: func(context.Context, mailapi.ReportRequest) (mailapi.Sent, error) { return mailapi.Sent{}, nil }}
	app.dialMail = func(context.Context, bool) (mailClient, error) {
		f.dials++
		return f.mail, nil
	}
	return f
}

func TestApp_reportTrust(t *testing.T) {
	t.Run("a failure leaves an empty 0600 marker and reports as the person", func(t *testing.T) {
		t.Parallel()
		f := newReportFixture(t)
		f.app.reportTrust(t.Context(), f.ws, errTest, f.app.warnConcurrently)
		info, err := os.Stat(f.marker)
		require.NoError(t, err)
		assert.Equal(t, fs.FileMode(0o600), info.Mode().Perm())
		assert.Zero(t, info.Size())
		require.Len(t, f.mail.MailReportCalls(), 1)
		assert.Equal(t, mailapi.ReportRequest{
			Caller:    mailapi.Caller{Kind: mailapi.KindPerson},
			Type:      mailapi.ItemUntrusted,
			Untrusted: &mailapi.Untrusted{Workspace: "x", Directory: "/cfg/workspaces/x", Reason: errTest.Error()},
		}, f.mail.MailReportCalls()[0].R)
		assert.Empty(t, f.app.warned)
	})
	t.Run("a success with no marker makes no call to the daemon", func(t *testing.T) {
		t.Parallel()
		f := newReportFixture(t)
		f.app.reportTrust(t.Context(), f.ws, nil, f.app.warnConcurrently)
		assert.Zero(t, f.dials)
		assert.Empty(t, f.app.warned)
	})
	t.Run("a success with the marker reports resolved and removes it", func(t *testing.T) {
		t.Parallel()
		f := newReportFixture(t)
		require.NoError(t, os.WriteFile(f.marker, nil, 0o600))
		f.app.reportTrust(t.Context(), f.ws, nil, f.app.warnConcurrently)
		require.Len(t, f.mail.MailReportCalls(), 1)
		assert.Equal(t, &mailapi.Untrusted{Workspace: "x", Resolved: true}, f.mail.MailReportCalls()[0].R.Untrusted)
		assert.NoFileExists(t, f.marker)
	})
	t.Run("a resolve that fails is a warning and keeps the marker for the next time", func(t *testing.T) {
		t.Parallel()
		f := newReportFixture(t)
		require.NoError(t, os.WriteFile(f.marker, nil, 0o600))
		f.mail.MailReportFunc = func(context.Context, mailapi.ReportRequest) (mailapi.Sent, error) { return mailapi.Sent{}, errTest }
		f.app.reportTrust(t.Context(), f.ws, nil, f.app.warnConcurrently)
		assert.FileExists(t, f.marker)
		require.Len(t, f.app.warned, 1)
		assert.Contains(t, f.app.warned[0], errTest.Error())
	})
	t.Run("a daemon that can't be reached is a warning", func(t *testing.T) {
		t.Parallel()
		f := newReportFixture(t)
		f.app.dialMail = func(_ context.Context, autostart bool) (mailClient, error) {
			assert.False(t, autostart)
			return nil, errTest
		}
		f.app.reportTrust(t.Context(), f.ws, errTest, f.app.warnConcurrently)
		require.Len(t, f.app.warned, 1)
		assert.Contains(t, f.app.warned[0], "couldn't report")
	})
	t.Run("a marker that can't be written is a warning, and the report is still sent", func(t *testing.T) {
		t.Parallel()
		f := newReportFixture(t)
		f.ws.ID = "gone"
		f.app.reportTrust(t.Context(), f.ws, errTest, f.app.warnConcurrently)
		assert.Len(t, f.mail.MailReportCalls(), 1)
		require.Len(t, f.app.warned, 1)
	})
	t.Run("the call has at most 3 seconds, even when the command was interrupted", func(t *testing.T) {
		t.Parallel()
		f := newReportFixture(t)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		f.mail.MailReportFunc = func(ctx context.Context, _ mailapi.ReportRequest) (mailapi.Sent, error) {
			require.NoError(t, ctx.Err())
			deadline, ok := ctx.Deadline()
			assert.True(t, ok)
			assert.LessOrEqual(t, time.Until(deadline), 3*time.Second)
			return mailapi.Sent{}, nil
		}
		f.app.reportTrust(ctx, f.ws, errTest, f.app.warnConcurrently)
		assert.Len(t, f.mail.MailReportCalls(), 1)
	})
}

func TestApp_reportTrust_interrupted(t *testing.T) {
	for name, cause := range map[string]error{
		"an interrupted write":   context.Canceled,
		"a write that ran out":   context.DeadlineExceeded,
		"a config that's locked": claude.ErrConfigBusy,
	} {
		t.Run(name+" says nothing about the folder", func(t *testing.T) {
			t.Parallel()
			f := newReportFixture(t)
			f.app.reportTrust(t.Context(), f.ws, fmt.Errorf("trusting: %w", cause), f.app.warnConcurrently)
			assert.Zero(t, f.dials)
			assert.NoFileExists(t, f.marker)
		})
	}
	t.Run("warnings go to the caller's func", func(t *testing.T) {
		t.Parallel()
		f := newReportFixture(t)
		f.mail.MailReportFunc = func(context.Context, mailapi.ReportRequest) (mailapi.Sent, error) { return mailapi.Sent{}, errTest }
		var got []string
		f.app.reportTrust(t.Context(), f.ws, errTest, func(msgs ...string) { got = append(got, msgs...) })
		assert.Len(t, got, 1)
		assert.Empty(t, f.app.warned)
	})
}

func TestApp_reportTrust_mailbox(t *testing.T) {
	e := newMailApp(t)
	e.outside()
	ws := &workspace.Workspace{ID: "a", Path: filepath.Join(e.app.paths.Workspaces, "a")}
	require.NoError(t, os.MkdirAll(filepath.Join(e.app.paths.State, ws.ID), 0o700))
	svc := testMailService(e, e.mail)
	items := func() []mailapi.FeedItem {
		feed, err := svc.Feed(t.Context(), mailsvc.Identity{Kind: mailapi.KindPerson}, mailapi.FeedRequest{})
		require.NoError(t, err)
		return feed.Items
	}
	for range 3 {
		e.app.reportTrust(t.Context(), ws, errTest, e.app.warnConcurrently)
	}
	require.Empty(t, e.app.warned)
	require.Len(t, items(), 1)
	assert.Equal(t, mailapi.ItemUntrusted, items()[0].Type)
	assert.True(t, items()[0].Open)
	e.app.reportTrust(t.Context(), ws, nil, e.app.warnConcurrently)
	require.Empty(t, e.app.warned)
	require.Len(t, items(), 1)
	assert.False(t, items()[0].Open)
}
