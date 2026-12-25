package mailsvc

import (
	"context"
	"errors"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
)

func TestServiceCancel(t *testing.T) {
	t.Run("interrupts once, notifies the recipient and stores the cancel", func(t *testing.T) {
		f := newFixture(t)
		got, err := f.svc.Cancel(t.Context(), agent("boss"), mailapi.CancelRequest{To: "kid", Body: "stop that"})
		require.NoError(t, err)
		assert.Equal(t, mail.KindCancel, got.Kind)
		require.Len(t, f.intr.InterruptCalls(), 1)
		assert.Equal(t, "kid", f.intr.InterruptCalls()[0].Workspace)
		require.Len(t, f.notify.NotifyCalls(), 1)
		assert.Equal(t, "kid", f.notify.NotifyCalls()[0].Workspace)
		m := f.mem.appends[len(f.mem.appends)-1]
		assert.Equal(t, mail.KindCancel, m.Kind)
		assert.Equal(t, "stop that", m.Body)
		assert.Equal(t, mail.Party{Kind: mail.PartyAgent, Workspace: "boss"}, m.From)
	})
	t.Run("drops the sender's queued and held messages to the target, and only those", func(t *testing.T) {
		f := newFixture(t)
		boss, kid := mail.Party{Kind: mail.PartyAgent, Workspace: "boss"}, mail.Party{Kind: mail.PartyAgent, Workspace: "kid"}
		queued := f.mem.add(mail.Message{Kind: mail.KindInstruction, From: boss, To: kid, Body: "a"}, mail.StateQueued)
		held := f.mem.add(mail.Message{Kind: mail.KindInstruction, From: boss, To: kid, Body: "b"}, mail.StateHeld)
		written := f.mem.add(mail.Message{Kind: mail.KindInstruction, From: boss, To: kid, Body: "c"}, mail.StateWritten)
		person := f.mem.add(mail.Message{Kind: mail.KindInstruction, From: mail.Party{Kind: mail.PartyPerson}, To: kid, Body: "d"}, mail.StateQueued)
		other := f.mem.add(mail.Message{Kind: mail.KindInstruction, From: boss, To: mail.Party{Kind: mail.PartyAgent, Workspace: "kid2"}, Body: "e"}, mail.StateQueued)
		_, err := f.svc.Cancel(t.Context(), agent("boss"), mailapi.CancelRequest{To: "kid"})
		require.NoError(t, err)
		state := func(id string) mail.State {
			for _, e := range f.mem.entries {
				if e.ID == id {
					return e.State
				}
			}
			return ""
		}
		assert.Equal(t, mail.StateCancelled, state(queued.ID))
		assert.Equal(t, mail.StateCancelled, state(held.ID))
		assert.Equal(t, mail.StateWritten, state(written.ID))
		assert.Equal(t, mail.StateQueued, state(person.ID))
		assert.Equal(t, mail.StateQueued, state(other.ID))
	})
	t.Run("drops only what the sender sent to the target even when the store returns more", func(t *testing.T) {
		f := newFixture(t)
		boss, kid, kid2 := mail.Party{Kind: mail.PartyAgent, Workspace: "boss"}, mail.Party{Kind: mail.PartyAgent, Workspace: "kid"}, mail.Party{Kind: mail.PartyAgent, Workspace: "kid2"}
		mine := f.mem.add(mail.Message{Kind: mail.KindInstruction, From: boss, To: kid, Body: "a"}, mail.StateQueued)
		theirs := f.mem.add(mail.Message{Kind: mail.KindInstruction, From: mail.Party{Kind: mail.PartyPerson}, To: kid, Body: "b"}, mail.StateQueued)
		elsewhere := f.mem.add(mail.Message{Kind: mail.KindInstruction, From: boss, To: kid2, Body: "c"}, mail.StateQueued)
		f.store.QueryFunc = func(context.Context, string, mail.Query) ([]mail.Entry, error) {
			return []mail.Entry{mine, theirs, elsewhere}, nil
		}
		_, err := f.svc.Cancel(t.Context(), agent("boss"), mailapi.CancelRequest{To: "kid"})
		require.NoError(t, err)
		var dropped []string
		for _, c := range f.store.ReceiptCalls() {
			dropped = append(dropped, c.R.ID)
		}
		assert.Equal(t, []string{mine.ID}, dropped)
	})
	t.Run("drops messages before it interrupts and stores the cancel last", func(t *testing.T) {
		f := newFixture(t)
		var order []string
		f.store.ReceiptFunc = func(ctx context.Context, root string, r mail.Receipt) error {
			order = append(order, "drop")
			return f.mem.receipt(ctx, root, r)
		}
		f.intr.InterruptFunc = func(context.Context, string) error { order = append(order, "interrupt"); return nil }
		f.store.AppendFunc = func(ctx context.Context, root string, m mail.Message) (mail.Message, error) {
			order = append(order, "store")
			return f.mem.append(ctx, root, m)
		}
		f.mem.add(mail.Message{Kind: mail.KindInstruction, From: mail.Party{Kind: mail.PartyAgent, Workspace: "boss"}, To: mail.Party{Kind: mail.PartyAgent, Workspace: "kid"}, Body: "a"}, mail.StateQueued)
		order = nil
		_, err := f.svc.Cancel(t.Context(), agent("boss"), mailapi.CancelRequest{To: "kid"})
		require.NoError(t, err)
		assert.Equal(t, []string{"drop", "interrupt", "store"}, order)
	})
	t.Run("a cancel going up is usage", func(t *testing.T) {
		f := newFixture(t)
		_, err := f.svc.Cancel(t.Context(), agent("kid"), mailapi.CancelRequest{To: "parent"})
		assertCode(t, err, mailapi.CodeUsage)
		assert.Empty(t, f.intr.InterruptCalls())
	})
	t.Run("a cancel to a sibling or another tree is not in the tree", func(t *testing.T) {
		for _, to := range []string{"kid2", "other"} {
			f := newFixture(t)
			_, err := f.svc.Cancel(t.Context(), agent("kid"), mailapi.CancelRequest{To: to})
			assertCode(t, err, mailapi.CodeNotInTree)
			assert.Empty(t, f.intr.InterruptCalls(), to)
			assert.Empty(t, f.mem.appends, to)
		}
	})
	t.Run("a person may cancel any workspace", func(t *testing.T) {
		f := newFixture(t)
		_, err := f.svc.Cancel(t.Context(), Identity{Kind: mailapi.KindPerson}, mailapi.CancelRequest{To: "grand"})
		require.NoError(t, err)
		assert.Len(t, f.intr.InterruptCalls(), 1)
	})
	t.Run("a failed interrupt is a warning and the cancel is still stored", func(t *testing.T) {
		f := newFixture(t)
		f.intr.InterruptFunc = func(context.Context, string) error { return errors.New("session_not_running") }
		got, err := f.svc.Cancel(t.Context(), agent("boss"), mailapi.CancelRequest{To: "kid"})
		require.NoError(t, err)
		require.Len(t, got.Warnings, 1)
		assert.Contains(t, got.Warnings[0], "kid")
		assert.Len(t, f.mem.appends, 1)
	})
	t.Run("a refused cancel does not notify", func(t *testing.T) {
		f := newFixture(t)
		f.mem.appendErr = mail.ErrFull
		_, err := f.svc.Cancel(t.Context(), agent("boss"), mailapi.CancelRequest{To: "kid"})
		assertCode(t, err, mailapi.CodeMailboxFull)
		assert.Empty(t, f.notify.NotifyCalls())
	})
}

// TestService_Cancel_races runs a cancel against the reply to a queued question
// it drops: a reply that was accepted must not end up cancelled.
func TestService_Cancel_races(t *testing.T) {
	t.Parallel()
	for range 200 {
		f := newFixture(t)
		q := f.mem.add(mail.Message{
			Kind: mail.KindQuestion, From: mail.Party{Kind: mail.PartyAgent, Workspace: "boss"},
			To: mail.Party{Kind: mail.PartyAgent, Workspace: "kid"}, Body: "v1 or v2?",
		}, mail.StateQueued)
		// Yield between the read and the write, so an unlocked pair overlaps.
		f.store.QueryFunc = func(ctx context.Context, root string, query mail.Query) ([]mail.Entry, error) {
			got, err := f.mem.query(ctx, root, query)
			runtime.Gosched()
			time.Sleep(10 * time.Microsecond)
			return got, err
		}
		var wg sync.WaitGroup
		var cancelErr, replyErr error
		wg.Go(func() {
			_, cancelErr = f.svc.Cancel(t.Context(), agent("boss"), mailapi.CancelRequest{To: "kid"})
		})
		wg.Go(func() {
			_, replyErr = f.svc.Reply(t.Context(), agent("kid"), mailapi.ReplyRequest{ID: q.ID, Body: "v2"})
		})
		wg.Wait()
		require.NoError(t, cancelErr)
		got, err := f.mem.query(t.Context(), "", mail.Query{ID: q.ID})
		require.NoError(t, err)
		require.Len(t, got, 1)
		require.Equal(t, replyErr == nil, got[0].State == mail.StateAnswered, "reply: %v, state %s", replyErr, got[0].State)
	}
}
