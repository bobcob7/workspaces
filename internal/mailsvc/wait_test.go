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
	t.Run("returns within 50 ms of the answer being stored", func(t *testing.T) {
		f := newFixture(t)
		q := f.ask(t, "kid")
		type res struct {
			w   mailapi.Waited
			err error
			at  time.Time
		}
		done := make(chan res, 1)
		go func() {
			w, err := f.svc.Wait(t.Context(), agent("kid"), mailapi.WaitRequest{ID: q, WaitMS: 10000})
			done <- res{w, err, time.Now()}
		}()
		time.Sleep(100 * time.Millisecond)
		sent := time.Now()
		_, err := f.svc.Reply(t.Context(), agent("boss"), mailapi.ReplyRequest{ID: q, Body: "v2"})
		require.NoError(t, err)
		r := <-done
		require.NoError(t, r.err)
		require.NotNil(t, r.w.Entry)
		assert.False(t, r.w.TimedOut)
		assert.Equal(t, "v2", r.w.Entry.Body)
		assert.Equal(t, mail.KindAnswer, r.w.Entry.Kind)
		assert.Less(t, r.at.Sub(sent), 50*time.Millisecond)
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
		require.Eventually(t, func() bool { return f.svc.changes.Awaited(root, q) }, time.Second, 5*time.Millisecond, "the waiting ask must be visible to delivery")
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
		start := time.Now()
		w, err := f.svc.Wait(t.Context(), agent("kid"), mailapi.WaitRequest{ID: q, WaitMS: 60})
		require.NoError(t, err)
		assert.Nil(t, w.Entry)
		assert.True(t, w.TimedOut)
		assert.GreaterOrEqual(t, time.Since(start), 55*time.Millisecond)
	})
	t.Run("a question that can no longer be answered times out at once", func(t *testing.T) {
		f := newFixture(t)
		q := f.mem.add(mail.Message{Kind: mail.KindQuestion, From: mail.Party{Kind: mail.PartyAgent, Workspace: "kid"}, To: mail.Party{Kind: mail.PartyAgent, Workspace: "boss"}, Body: "q"}, mail.StateCancelled)
		start := time.Now()
		w, err := f.svc.Wait(t.Context(), agent("kid"), mailapi.WaitRequest{ID: q.ID, WaitMS: 30000})
		require.NoError(t, err)
		assert.True(t, w.TimedOut)
		assert.Less(t, time.Since(start), time.Second)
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
		time.Sleep(50 * time.Millisecond)
		cancel()
		select {
		case err := <-errc:
			require.ErrorIs(t, err, context.Canceled)
		case <-time.After(time.Second):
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
