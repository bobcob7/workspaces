package mailsvc

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
)

func TestServiceWait(t *testing.T) {
	t.Run("a blocked wait returns the answer when it is stored", func(t *testing.T) {
		f := newFixture(t)
		q := f.ask(t, "kid")
		type res struct {
			w   mailapi.Waited
			err error
		}
		done := make(chan res, 1)
		go func() {
			w, err := f.svc.Wait(t.Context(), agent("kid"), mailapi.WaitRequest{ID: q, WaitMS: 10000})
			done <- res{w, err}
		}()
		require.Eventually(t, func() bool { return f.svc.changes.Awaited("boss", q) }, 5*time.Second, time.Millisecond, "the wait must be blocked before the reply")
		_, err := f.svc.Reply(t.Context(), agent("boss"), mailapi.ReplyRequest{ID: q, Body: "v2"})
		require.NoError(t, err)
		r := <-done
		require.NoError(t, r.err)
		require.NotNil(t, r.w.Entry)
		assert.False(t, r.w.TimedOut)
		assert.Equal(t, "v2", r.w.Entry.Body)
		assert.Equal(t, mail.KindAnswer, r.w.Entry.Kind)
	})
	t.Run("a blocked wait marks its question awaited until it returns", func(t *testing.T) {
		f := newFixture(t)
		q := f.ask(t, "kid")
		root := "boss"
		done := make(chan struct{})
		go func() {
			defer close(done)
			_, _ = f.svc.Wait(t.Context(), agent("kid"), mailapi.WaitRequest{ID: q, WaitMS: 200})
		}()
		require.Eventually(t, func() bool { return f.svc.changes.Awaited(root, q) }, 5*time.Second, time.Millisecond, "the waiting ask must be visible to delivery")
		<-done
		assert.False(t, f.svc.changes.Awaited(root, q), "a finished wait must release the question")
	})
	t.Run("an answer that is already there returns at once and is marked read", func(t *testing.T) {
		f := newFixture(t)
		q := f.ask(t, "kid")
		_, err := f.svc.Reply(t.Context(), agent("boss"), mailapi.ReplyRequest{ID: q, Body: "v2"})
		require.NoError(t, err)
		w, err := f.svc.Wait(t.Context(), agent("kid"), mailapi.WaitRequest{ID: q, WaitMS: 0})
		require.NoError(t, err)
		require.NotNil(t, w.Entry)
		assert.Equal(t, mail.StateRead, w.Entry.State)
		assert.Equal(t, mail.StateRead, f.mem.entries[len(f.mem.entries)-1].State)
	})
	t.Run("an unanswered question times out with no entry", func(t *testing.T) {
		f := newFixture(t)
		q := f.ask(t, "kid")
		w, err := f.svc.Wait(t.Context(), agent("kid"), mailapi.WaitRequest{ID: q, WaitMS: 20})
		require.NoError(t, err)
		assert.Nil(t, w.Entry)
		assert.True(t, w.TimedOut)
	})
	t.Run("a question that can no longer be answered times out at once", func(t *testing.T) {
		f := newFixture(t)
		q := f.mem.add(mail.Message{Kind: mail.KindQuestion, From: mail.Party{Kind: mail.PartyAgent, Workspace: "kid"}, To: mail.Party{Kind: mail.PartyAgent, Workspace: "boss"}, Body: "q"}, mail.StateCancelled)
		// A 30 s wait that returns at all (the test would hit its deadline
		// otherwise) did not block on the closed question.
		w, err := f.svc.Wait(t.Context(), agent("kid"), mailapi.WaitRequest{ID: q.ID, WaitMS: 30000})
		require.NoError(t, err)
		assert.True(t, w.TimedOut)
	})
	t.Run("a cancelled context unblocks a waiter", func(t *testing.T) {
		f := newFixture(t)
		q := f.ask(t, "kid")
		ctx, cancel := context.WithCancel(t.Context())
		errc := make(chan error, 1)
		go func() {
			_, err := f.svc.Wait(ctx, agent("kid"), mailapi.WaitRequest{ID: q, WaitMS: 500000})
			errc <- err
		}()
		require.Eventually(t, func() bool { return f.svc.changes.Awaited("boss", q) }, 5*time.Second, time.Millisecond, "the wait must be blocked before the cancel")
		cancel()
		select {
		case err := <-errc:
			require.ErrorIs(t, err, context.Canceled)
		case <-time.After(30 * time.Second):
			t.Fatal("a cancelled context did not unblock Wait")
		}
	})
	t.Run("only the asker may wait for the answer", func(t *testing.T) {
		f := newFixture(t)
		q := f.ask(t, "kid")
		for _, who := range []string{"boss", "kid2", "grand"} {
			_, err := f.svc.Wait(t.Context(), agent(who), mailapi.WaitRequest{ID: q, WaitMS: 10})
			assertCode(t, err, mailapi.CodeNoMessage)
		}
		_, err := f.svc.Wait(t.Context(), agent("other"), mailapi.WaitRequest{ID: q, WaitMS: 10})
		assertCode(t, err, mailapi.CodeNoMessage)
	})
	t.Run("an unknown id, a note and a person are refused", func(t *testing.T) {
		f := newFixture(t)
		_, err := f.svc.Wait(t.Context(), agent("kid"), mailapi.WaitRequest{ID: "m-404", WaitMS: 10})
		assertCode(t, err, mailapi.CodeNoMessage)
		n := f.note(t, "kid", "parent", "n")
		_, err = f.svc.Wait(t.Context(), agent("kid"), mailapi.WaitRequest{ID: n, WaitMS: 10})
		assertCode(t, err, mailapi.CodeNotAQuestion)
		_, err = f.svc.Wait(t.Context(), Identity{Kind: mailapi.KindPerson}, mailapi.WaitRequest{ID: n, WaitMS: 10})
		assertCode(t, err, mailapi.CodeUsage)
		_, err = f.svc.Wait(t.Context(), agent("ghost"), mailapi.WaitRequest{ID: n, WaitMS: 10})
		assertCode(t, err, mailapi.CodeNotInTree)
	})
	t.Run("wait_ms is from 0 to 570000", func(t *testing.T) {
		f := newFixture(t)
		q := f.ask(t, "kid")
		for _, ms := range []int64{-1, 570001} {
			_, err := f.svc.Wait(t.Context(), agent("kid"), mailapi.WaitRequest{ID: q, WaitMS: ms})
			assertCode(t, err, mailapi.CodeUsage)
		}
		_, err := f.svc.Reply(t.Context(), agent("boss"), mailapi.ReplyRequest{ID: q, Body: "x"})
		require.NoError(t, err)
		_, err = f.svc.Wait(t.Context(), agent("kid"), mailapi.WaitRequest{ID: q, WaitMS: 570000})
		require.NoError(t, err, "the cap is inclusive")
	})
}

func TestService_Wait_closed(t *testing.T) {
	past := testNow.Add(-time.Minute)
	cases := []struct {
		name   string
		state  mail.State
		expiry *time.Time
		closed string
	}{
		{name: "open", state: mail.StateRead},
		{name: "withdrawn", state: mail.StateCancelled, closed: "withdrawn"},
		{name: "expired", state: mail.StateExpired, closed: "expired"},
		{name: "past its expiry", state: mail.StateRead, expiry: &past, closed: "expired"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			q := f.mem.add(mail.Message{
				Kind: mail.KindQuestion, From: mail.Party{Kind: mail.PartyAgent, Workspace: "kid"},
				To: mail.Party{Kind: mail.PartyAgent, Workspace: "boss"}, Body: "?", ExpiresAt: c.expiry,
			}, c.state)
			got, err := f.svc.Wait(t.Context(), agent("kid"), mailapi.WaitRequest{ID: q.ID})
			require.NoError(t, err)
			assert.True(t, got.TimedOut)
			assert.Equal(t, c.closed, got.Closed)
		})
	}
	t.Run("a blocked wait ends when the question is withdrawn", func(t *testing.T) {
		f := newFixture(t)
		q := f.ask(t, "kid")
		done := make(chan mailapi.Waited, 1)
		go func() {
			w, err := f.svc.Wait(t.Context(), agent("kid"), mailapi.WaitRequest{ID: q, WaitMS: 10000})
			assert.NoError(t, err)
			done <- w
		}()
		require.Eventually(t, func() bool { return f.svc.changes.Awaited("boss", q) }, 5*time.Second, time.Millisecond)
		_, err := f.svc.Withdraw(t.Context(), agent("kid"), mailapi.WithdrawRequest{ID: q})
		require.NoError(t, err)
		got := <-done
		assert.True(t, got.TimedOut)
		assert.Equal(t, "withdrawn", got.Closed)
	})
}
