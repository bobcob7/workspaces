package mailsvc

import (
	"context"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
)

func withdraw(t *testing.T, f *fixture, ws, id string) (mailapi.Sent, error) {
	t.Helper()
	return f.svc.Withdraw(t.Context(), agent(ws), mailapi.WithdrawRequest{ID: id})
}

func TestService_Withdraw(t *testing.T) {
	t.Run("cancels the sender's open question and approval request", func(t *testing.T) {
		for _, kind := range []mail.Kind{mail.KindQuestion, mail.KindApprovalRequest} {
			f := newFixture(t)
			q := asked(f, kind, mail.StateRead)
			got, err := withdraw(t, f, "kid", q.ID)
			require.NoError(t, err)
			assert.Equal(t, q.ID, got.ID)
			assert.Equal(t, mail.StateCancelled, got.State)
			require.Len(t, f.store.ReceiptCalls(), 1)
			assert.Equal(t, mail.StateCancelled, f.store.ReceiptCalls()[0].R.State)
			assert.Equal(t, "withdrawn", f.store.ReceiptCalls()[0].R.Detail)
		}
	})
	t.Run("cancels a question to the person", func(t *testing.T) {
		f := newPersonFixture(t)
		sent, err := toPerson(t, f, "boss", true)
		require.NoError(t, err)
		_, err = withdraw(t, f, "boss", sent.ID)
		require.NoError(t, err)
		assert.Equal(t, mail.StateCancelled, f.mem.entries[0].State)
	})
	t.Run("an answered one is already_answered", func(t *testing.T) {
		f := newFixture(t)
		q := asked(f, mail.KindQuestion, mail.StateAnswered)
		_, err := withdraw(t, f, "kid", q.ID)
		assertCode(t, err, mailapi.CodeAlreadyAnswered)
		assert.Empty(t, f.store.ReceiptCalls())
	})
	t.Run("a closed one is not_a_question", func(t *testing.T) {
		for _, state := range []mail.State{mail.StateCancelled, mail.StateExpired} {
			f := newFixture(t)
			q := asked(f, mail.KindQuestion, state)
			_, err := withdraw(t, f, "kid", q.ID)
			assertCode(t, err, mailapi.CodeNotAQuestion)
			assert.Empty(t, f.store.ReceiptCalls())
		}
	})
	t.Run("an agent cannot withdraw another's question, one it was asked, or a note", func(t *testing.T) {
		f := newFixture(t)
		q := asked(f, mail.KindQuestion, mail.StateRead)
		for _, ws := range []string{"grand", "boss"} {
			_, err := withdraw(t, f, ws, q.ID)
			assertCode(t, err, mailapi.CodeNoMessage)
		}
		note := asked(f, mail.KindNote, mail.StateRead)
		_, err := withdraw(t, f, "kid", note.ID)
		assertCode(t, err, mailapi.CodeNotAQuestion)
		assert.Empty(t, f.store.ReceiptCalls())
	})
	t.Run("a person, a ghost and an unknown id are refused", func(t *testing.T) {
		f := newFixture(t)
		_, err := f.svc.Withdraw(t.Context(), person, mailapi.WithdrawRequest{ID: "m-1"})
		assertCode(t, err, mailapi.CodeUsage)
		_, err = withdraw(t, f, "ghost", "m-1")
		assertCode(t, err, mailapi.CodeNotInTree)
		_, err = withdraw(t, f, "kid", "m-404")
		assertCode(t, err, mailapi.CodeNoMessage)
	})
}

// TestService_Withdraw_races runs two closers of one question at once: exactly
// one may win.
func TestService_Withdraw_races(t *testing.T) {
	t.Parallel()
	reply := func(ctx context.Context, f *fixture, id string) error {
		_, err := f.svc.Reply(ctx, agent("boss"), mailapi.ReplyRequest{ID: id, Body: "v2"})
		return err
	}
	take := func(ctx context.Context, f *fixture, id string) error {
		_, err := f.svc.Withdraw(ctx, agent("kid"), mailapi.WithdrawRequest{ID: id})
		return err
	}
	send := func(ctx context.Context, f *fixture, id string) error {
		_, err := f.svc.Send(ctx, agent("boss"), mailapi.SendRequest{To: "kid", Kind: string(mail.KindAnswer), ReplyTo: id, Body: "v3"})
		return err
	}
	type closer = func(context.Context, *fixture, string) error
	for name, pair := range map[string][2]closer{
		"reply against reply":    {reply, reply},
		"reply against withdraw": {reply, take},
		"send against withdraw":  {send, take},
		"send against reply":     {send, reply},
		"send against send":      {send, send},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for range 200 {
				f := newFixture(t)
				q := asked(f, mail.KindQuestion, mail.StateRead)
				// Yield between the read and the write, so an unlocked pair overlaps.
				f.store.QueryFunc = func(ctx context.Context, root string, query mail.Query) ([]mail.Entry, error) {
					got, err := f.mem.query(ctx, root, query)
					runtime.Gosched()
					time.Sleep(10 * time.Microsecond)
					return got, err
				}
				var wg sync.WaitGroup
				errs := make([]error, 2)
				for i, fn := range pair {
					wg.Go(func() { errs[i] = fn(t.Context(), f, q.ID) })
				}
				wg.Wait()
				wins := 0
				for _, err := range errs {
					if err == nil {
						wins++
					}
				}
				require.Equal(t, 1, wins, "%v", errs)
			}
		})
	}
}
