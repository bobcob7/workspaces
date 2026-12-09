package cli

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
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
		got, err := r.Inbox(t.Context(), 3)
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
		got, err := (&runnerMail{workspace: "ws-1", dial: dialing(client, nil)}).Inbox(t.Context(), 0)
		require.NoError(t, err)
		require.Len(t, got, 2)
		assert.Equal(t, "m-2", got[1].ID)
	})
	t.Run("a daemon that says more without advancing does not loop forever", func(t *testing.T) {
		client := &mailClientMock{MailInboxFunc: func(context.Context, mailapi.InboxRequest) (mailapi.Inbox, error) {
			return mailapi.Inbox{More: true, NextSeq: 0}, nil
		}}
		_, err := (&runnerMail{workspace: "ws-1", dial: dialing(client, nil)}).Inbox(t.Context(), 0)
		require.NoError(t, err)
		assert.Len(t, client.MailInboxCalls(), 1)
	})
	t.Run("returns a dial or call failure, wrapped", func(t *testing.T) {
		boom := errors.New("no daemon")
		_, err := (&runnerMail{workspace: "ws-1", dial: dialing(nil, boom)}).Inbox(t.Context(), 0)
		require.ErrorIs(t, err, boom)
		client := &mailClientMock{MailInboxFunc: func(context.Context, mailapi.InboxRequest) (mailapi.Inbox, error) {
			return mailapi.Inbox{}, boom
		}}
		_, err = (&runnerMail{workspace: "ws-1", dial: dialing(client, nil)}).Inbox(t.Context(), 0)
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
