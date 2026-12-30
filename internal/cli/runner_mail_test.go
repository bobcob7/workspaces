package cli

import (
	"cmp"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/daemon"
	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
	"github.com/bobcob7/workspaces/internal/runner"
)

func dialing(c mailClient, err error) func(context.Context, bool) (mailClient, error) {
	return func(context.Context, bool) (mailClient, error) { return c, err }
}

func TestRunnerMail_Inbox(t *testing.T) {
	t.Run("asks for the down kinds as the workspace and converts what it gets", func(t *testing.T) {
		reply := "m-0"
		now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
		client := &mailClientMock{MailInboxFunc: func(context.Context, mailapi.InboxRequest) (mailapi.Inbox, error) {
			return mailapi.Inbox{Messages: []mailapi.Entry{{
				ID: "m-1", Seq: 7, Thread: "m-0", ReplyTo: &reply, Kind: mail.KindInstruction,
				From:    mailapi.Party{Kind: "agent", Workspace: "boss-1", Relation: "parent"},
				To:      mailapi.Party{Kind: "agent", Workspace: "ws-1"},
				Subject: "s", Body: "b", State: mail.StateDelivered, CreatedAt: now,
			}}, NextSeq: 7}, nil
		}}
		r := &runnerMail{workspace: "ws-1", dial: dialing(client, nil)}
		got, err := r.Inbox(t.Context(), 3, 0)
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, "m-1", got[0].ID)
		assert.Equal(t, int64(7), got[0].Seq)
		assert.Equal(t, "m-0", got[0].ReplyTo)
		assert.Equal(t, mail.Party{Kind: "agent", Workspace: "boss-1"}, got[0].From)
		assert.Equal(t, mail.StateDelivered, got[0].State)
		calls := client.MailInboxCalls()
		require.Len(t, calls, 1)
		assert.Equal(t, mailapi.Caller{Kind: mailapi.KindAgent, Workspace: "ws-1"}, calls[0].R.Caller)
		assert.Equal(t, int64(3), calls[0].R.SinceSeq)
		assert.False(t, calls[0].R.MarkRead)
		assert.Len(t, calls[0].R.Kinds, len(mail.DownKinds()))
		assert.NotContains(t, calls[0].R.Kinds, string(mail.KindResult))
	})
	t.Run("follows more pages from next_seq", func(t *testing.T) {
		client := &mailClientMock{MailInboxFunc: func(_ context.Context, req mailapi.InboxRequest) (mailapi.Inbox, error) {
			if req.SinceSeq == 0 {
				return mailapi.Inbox{Messages: []mailapi.Entry{{ID: "m-1", Seq: 1}}, More: true, NextSeq: 1}, nil
			}
			return mailapi.Inbox{Messages: []mailapi.Entry{{ID: "m-2", Seq: 2}}, NextSeq: 2}, nil
		}}
		got, err := (&runnerMail{workspace: "ws-1", dial: dialing(client, nil)}).Inbox(t.Context(), 0, 0)
		require.NoError(t, err)
		require.Len(t, got, 2)
		assert.Equal(t, "m-2", got[1].ID)
	})
	t.Run("a daemon that says more without advancing does not loop forever", func(t *testing.T) {
		client := &mailClientMock{MailInboxFunc: func(context.Context, mailapi.InboxRequest) (mailapi.Inbox, error) {
			return mailapi.Inbox{More: true, NextSeq: 0}, nil
		}}
		_, err := (&runnerMail{workspace: "ws-1", dial: dialing(client, nil)}).Inbox(t.Context(), 0, 0)
		require.NoError(t, err)
		assert.Len(t, client.MailInboxCalls(), 1)
	})
	t.Run("returns a dial or call failure, wrapped", func(t *testing.T) {
		boom := errors.New("no daemon")
		_, err := (&runnerMail{workspace: "ws-1", dial: dialing(nil, boom)}).Inbox(t.Context(), 0, 0)
		require.ErrorIs(t, err, boom)
		client := &mailClientMock{MailInboxFunc: func(context.Context, mailapi.InboxRequest) (mailapi.Inbox, error) {
			return mailapi.Inbox{}, boom
		}}
		_, err = (&runnerMail{workspace: "ws-1", dial: dialing(client, nil)}).Inbox(t.Context(), 0, 0)
		require.ErrorIs(t, err, boom)
		require.ErrorContains(t, err, "asking the daemon for the inbox")
	})
}

func TestRunnerMail_Delivered(t *testing.T) {
	t.Run("records a delivered receipt for the id as the workspace", func(t *testing.T) {
		client := &mailClientMock{MailReceiptFunc: func(context.Context, mailapi.ReceiptRequest) (int, error) { return 1, nil }}
		require.NoError(t, (&runnerMail{workspace: "ws-1", dial: dialing(client, nil)}).Delivered(t.Context(), "m-1"))
		calls := client.MailReceiptCalls()
		require.Len(t, calls, 1)
		assert.Equal(t, mailapi.ReceiptRequest{
			Caller: mailapi.Caller{Kind: mailapi.KindAgent, Workspace: "ws-1"}, IDs: []string{"m-1"}, State: "delivered",
		}, calls[0].R)
	})
	t.Run("returns a failure, wrapped with the id", func(t *testing.T) {
		boom := errors.New("refused")
		client := &mailClientMock{MailReceiptFunc: func(context.Context, mailapi.ReceiptRequest) (int, error) { return 0, boom }}
		err := (&runnerMail{workspace: "ws-1", dial: dialing(client, nil)}).Delivered(t.Context(), "m-1")
		require.ErrorIs(t, err, boom)
		require.ErrorContains(t, err, "m-1")
		require.ErrorIs(t, (&runnerMail{workspace: "ws-1", dial: dialing(nil, boom)}).Delivered(t.Context(), "m-1"), boom)
	})
}

func TestRunnerMail_InboxWait(t *testing.T) {
	client := &mailClientMock{MailInboxFunc: func(_ context.Context, req mailapi.InboxRequest) (mailapi.Inbox, error) {
		if req.SinceSeq == 0 {
			return mailapi.Inbox{Messages: []mailapi.Entry{{ID: "m-1", Seq: 1}}, More: true, NextSeq: 1}, nil
		}
		return mailapi.Inbox{}, nil
	}}
	_, err := (&runnerMail{workspace: "ws-1", dial: dialing(client, nil)}).Inbox(t.Context(), 0, time.Minute)
	require.NoError(t, err)
	calls := client.MailInboxCalls()
	require.Len(t, calls, 2)
	assert.Equal(t, int64(60000), calls[0].R.WaitMS)
	assert.Zero(t, calls[1].R.WaitMS, "only the first page is waited for")
}

func TestRunnerMail_Inbox_away(t *testing.T) {
	for name, tc := range map[string]struct {
		dial, call error
		away       bool
	}{
		"no daemon":                {dial: newError(codeDaemonUnavailable, errors.New("not running")), away: true},
		"a dropped connection":     {call: errors.New("connection reset"), away: true},
		"every long-poll is taken": {call: &daemon.RemoteError{Code: "rate_limited", Message: "busy"}, away: true},
		"a refusal":                {call: &daemon.RemoteError{Code: "not_in_tree", Message: "who?"}},
		"a failure in the daemon":  {call: &daemon.RemoteError{Code: "internal", Message: "broken"}},
		"a dial that can't work":   {dial: newError(codeInternal, errors.New("no executable"))},
	} {
		t.Run(name, func(t *testing.T) {
			client := &mailClientMock{MailInboxFunc: func(context.Context, mailapi.InboxRequest) (mailapi.Inbox, error) {
				return mailapi.Inbox{}, tc.call
			}}
			_, err := (&runnerMail{workspace: "ws-1", dial: dialing(client, tc.dial)}).Inbox(t.Context(), 0, time.Minute)
			require.ErrorIs(t, err, cmp.Or(tc.dial, tc.call))
			assert.Equal(t, tc.away, errors.Is(err, runner.ErrMailAway))
		})
	}
}

func TestApp_newRunnerMail(t *testing.T) {
	// The retry tests build runnerMail by hand, so this is what checks the
	// seams a real runner gets.
	app := &App{dialMail: dialing(nil, nil), pause: pauseFor, now: time.Now}
	r := app.newRunnerMail("ws-1")
	assert.Equal(t, "ws-1", r.workspace)
	assert.NotNil(t, r.dial)
	assert.NotNil(t, r.pause)
	assert.NotNil(t, r.now)
}

// retryingMail is a runnerMail on a clock that only its pauses move, whose
// daemon can't be reached for the first away dials.
func retryingMail(client mailClient, away int, pauses *[]time.Duration, autostarts *[]bool) *runnerMail {
	now := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	dials := 0
	return &runnerMail{
		workspace: "ws-1",
		dial: func(_ context.Context, autostart bool) (mailClient, error) {
			*autostarts = append(*autostarts, autostart)
			dials++
			if dials <= away {
				return nil, newError(codeDaemonUnavailable, errors.New("not running"))
			}
			return client, nil
		},
		pause: func(_ context.Context, d time.Duration) {
			*pauses = append(*pauses, d)
			now = now.Add(d)
		},
		now: func() time.Time { return now },
	}
}

func TestRunnerMail_Ask(t *testing.T) {
	answering := func(sent mailapi.Sent, err error) *mailClientMock {
		return &mailClientMock{MailAskFunc: func(context.Context, mailapi.AskRequest) (mailapi.Sent, error) { return sent, err }}
	}
	t.Run("stores the question as the workspace", func(t *testing.T) {
		client := answering(mailapi.Sent{State: mail.StateQueued}, nil)
		var pauses []time.Duration
		var autostarts []bool
		open, err := retryingMail(client, 0, &pauses, &autostarts).Ask(t.Context(), "person", "which?", "k1", []string{"a"})
		require.NoError(t, err)
		assert.True(t, open)
		require.Len(t, client.MailAskCalls(), 1)
		assert.Equal(t, mailapi.AskRequest{
			Caller: mailapi.Caller{Kind: mailapi.KindAgent, Workspace: "ws-1"},
			To:     "person", Body: "which?", Options: []string{"a"}, IdempotencyKey: "k1",
		}, client.MailAskCalls()[0].R)
	})
	t.Run("open is false only for a duplicate of a closed question", func(t *testing.T) {
		for _, tc := range []struct {
			state     mail.State
			duplicate bool
			open      bool
		}{
			{mail.StateAnswered, true, false},
			{mail.StateExpired, true, false},
			{mail.StateCancelled, true, false},
			{mail.StateRead, true, true},
			{mail.StateQueued, true, true},
			{mail.StateAnswered, false, true},
		} {
			var pauses []time.Duration
			var autostarts []bool
			client := answering(mailapi.Sent{State: tc.state, Duplicate: tc.duplicate}, nil)
			open, err := retryingMail(client, 0, &pauses, &autostarts).Ask(t.Context(), "person", "q", "k", nil)
			require.NoError(t, err)
			assert.Equal(t, tc.open, open, "state %s, duplicate %v", tc.state, tc.duplicate)
		}
	})
	t.Run("tries again while the daemon can't be reached, never starting one", func(t *testing.T) {
		client := answering(mailapi.Sent{}, nil)
		var pauses []time.Duration
		var autostarts []bool
		_, err := retryingMail(client, 6, &pauses, &autostarts).Ask(t.Context(), "person", "q", "k", nil)
		require.NoError(t, err)
		sec := time.Second
		assert.Equal(t, []time.Duration{sec, 2 * sec, 4 * sec, 8 * sec, 10 * sec, 10 * sec}, pauses)
		assert.NotContains(t, autostarts, true)
		assert.Len(t, client.MailAskCalls(), 1)
	})
	t.Run("tries again when the connection drops", func(t *testing.T) {
		calls := 0
		client := &mailClientMock{MailAskFunc: func(context.Context, mailapi.AskRequest) (mailapi.Sent, error) {
			calls++
			if calls == 1 {
				return mailapi.Sent{}, errors.New("connection reset")
			}
			return mailapi.Sent{}, nil
		}}
		var pauses []time.Duration
		var autostarts []bool
		_, err := retryingMail(client, 0, &pauses, &autostarts).Ask(t.Context(), "person", "q", "k", nil)
		require.NoError(t, err)
		assert.Equal(t, 2, calls)
	})
	t.Run("gives up after 10 minutes", func(t *testing.T) {
		var pauses []time.Duration
		var autostarts []bool
		_, err := retryingMail(nil, 1000, &pauses, &autostarts).Ask(t.Context(), "person", "q", "k", nil)
		require.ErrorContains(t, err, "not running")
		var total time.Duration
		for _, d := range pauses {
			total += d
		}
		assert.GreaterOrEqual(t, total, 10*time.Minute)
		assert.Less(t, total, 10*time.Minute+10*time.Second)
	})
	t.Run("a stop ends the tries while the daemon is away", func(t *testing.T) {
		ctx, stop := context.WithCancel(t.Context())
		var pauses []time.Duration
		var autostarts []bool
		r := retryingMail(nil, 1000, &pauses, &autostarts)
		pause := r.pause
		r.pause = func(ctx context.Context, d time.Duration) {
			stop()
			pause(ctx, d)
		}
		_, err := r.Ask(ctx, "person", "q", "k", nil)
		require.ErrorIs(t, err, context.Canceled)
		assert.Len(t, autostarts, 1, "one dial")
	})
	t.Run("a refusal is an error at once", func(t *testing.T) {
		refused := &daemon.RemoteError{Code: "use_parent", Message: "ask your parent"}
		client := answering(mailapi.Sent{}, refused)
		var pauses []time.Duration
		var autostarts []bool
		_, err := retryingMail(client, 0, &pauses, &autostarts).Ask(t.Context(), "person", "q", "k", nil)
		require.ErrorIs(t, err, refused)
		assert.Empty(t, pauses)
	})
}

func TestRunnerMail_Send(t *testing.T) {
	client := &mailClientMock{MailSendFunc: func(context.Context, mailapi.SendRequest) (mailapi.Sent, error) {
		return mailapi.Sent{}, nil
	}}
	var pauses []time.Duration
	var autostarts []bool
	require.NoError(t, retryingMail(client, 1, &pauses, &autostarts).Send(t.Context(), "parent", "hi", "k2"))
	assert.Len(t, pauses, 1)
	assert.Equal(t, []bool{false, false}, autostarts)
	require.Len(t, client.MailSendCalls(), 1)
	assert.Equal(t, mailapi.SendRequest{
		Caller: mailapi.Caller{Kind: mailapi.KindAgent, Workspace: "ws-1"}, To: "parent", Body: "hi", IdempotencyKey: "k2",
	}, client.MailSendCalls()[0].R)
}

func TestRunnerMail_ReportBlocked(t *testing.T) {
	t.Run("reports loop_blocked as the workspace, the question cut to the body limit, without starting a daemon", func(t *testing.T) {
		client := &mailClientMock{MailReportFunc: func(context.Context, mailapi.ReportRequest) (mailapi.Sent, error) { return mailapi.Sent{}, nil }}
		var pauses []time.Duration
		var autostarts []bool
		question := strings.Repeat("a", mail.MaxBodyBytes-1) + "é and more"
		require.NoError(t, retryingMail(client, 1, &pauses, &autostarts).ReportBlocked(t.Context(), "deps", question))
		require.Len(t, client.MailReportCalls(), 1)
		assert.Equal(t, mailapi.ReportRequest{
			Caller: mailapi.Caller{Kind: mailapi.KindAgent, Workspace: "ws-1"},
			Type:   mailapi.ItemLoopBlocked, Title: "Loop deps is blocked",
			Body: strings.Repeat("a", mail.MaxBodyBytes-1), Loop: "deps",
		}, client.MailReportCalls()[0].R)
		assert.Equal(t, []bool{false, false}, autostarts)
	})
	t.Run("gives up after 1 minute", func(t *testing.T) {
		var pauses []time.Duration
		var autostarts []bool
		err := retryingMail(nil, 1000, &pauses, &autostarts).ReportBlocked(t.Context(), "deps", "q")
		require.ErrorContains(t, err, "not running")
		var total time.Duration
		for _, d := range pauses {
			total += d
		}
		assert.GreaterOrEqual(t, total, time.Minute)
		assert.Less(t, total, time.Minute+10*time.Second)
	})
}
