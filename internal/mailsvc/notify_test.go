package mailsvc

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
)

func closed(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

func TestNotifyingStore(t *testing.T) {
	msg := mail.Message{Kind: mail.KindNote, From: mail.Party{Kind: mail.PartyAgent, Workspace: "kid"}, To: mail.Party{Kind: mail.PartyAgent, Workspace: "boss"}, Body: "x"}
	t.Run("an append wakes the waiters of its root only", func(t *testing.T) {
		f := newFixture(t)
		n := NewNotifyingStore(f.store)
		mine, other := n.Changed("boss"), n.Changed("other")
		_, err := n.Append(t.Context(), "boss", msg)
		require.NoError(t, err)
		assert.True(t, closed(mine), "the root's waiter must wake")
		assert.False(t, closed(other), "another root's waiter must sleep")
	})
	t.Run("a receipt wakes the waiters of its root", func(t *testing.T) {
		f := newFixture(t)
		n := NewNotifyingStore(f.store)
		got, err := n.Append(t.Context(), "boss", msg)
		require.NoError(t, err)
		ch := n.Changed("boss")
		require.NoError(t, n.Receipt(t.Context(), "boss", mail.Receipt{ID: got.ID, State: mail.StateRead}))
		assert.True(t, closed(ch))
	})
	t.Run("a refused write wakes nobody", func(t *testing.T) {
		f := newFixture(t)
		f.mem.appendErr = mail.ErrFull
		n := NewNotifyingStore(f.store)
		ch := n.Changed("boss")
		_, err := n.Append(t.Context(), "boss", msg)
		require.ErrorIs(t, err, mail.ErrFull)
		assert.False(t, closed(ch))
		require.ErrorIs(t, n.Receipt(t.Context(), "boss", mail.Receipt{ID: "nope", State: mail.StateRead}), mail.ErrNoMessage)
		assert.False(t, closed(ch))
	})
	t.Run("a channel is used once: the next Changed is a new one", func(t *testing.T) {
		f := newFixture(t)
		n := NewNotifyingStore(f.store)
		first := n.Changed("boss")
		_, err := n.Append(t.Context(), "boss", msg)
		require.NoError(t, err)
		second := n.Changed("boss")
		assert.True(t, closed(first))
		assert.False(t, closed(second))
	})
	t.Run("a service over a plain store wakes its own waiters through the real single-writer store", func(t *testing.T) {
		fs := mail.NewFileStore(t.TempDir(), func() time.Time { return testNow })
		svc := New(fs, newTree(), &NotifierMock{NotifyFunc: func(string) {}}, func() time.Time { return testNow })
		done := make(chan mailapi.Inbox, 1)
		go func() {
			in, err := svc.Inbox(t.Context(), agent("boss"), mailapi.InboxRequest{MarkRead: true, WaitMS: 5000})
			if err != nil {
				t.Error(err)
			}
			done <- in
		}()
		time.Sleep(50 * time.Millisecond)
		_, err := svc.Send(t.Context(), agent("kid"), mailapi.SendRequest{To: "parent", Kind: "note", Body: "hello"})
		require.NoError(t, err)
		select {
		case in := <-done:
			require.Len(t, in.Messages, 1)
			assert.Equal(t, "hello", in.Messages[0].Body)
		case <-time.After(time.Second):
			t.Fatal("the inbox long-poll did not wake")
		}
	})
	t.Run("the notifying store is not wrapped twice", func(t *testing.T) {
		f := newFixture(t)
		n := NewNotifyingStore(f.store)
		svc := New(n, f.tree, f.notify, func() time.Time { return testNow })
		assert.Same(t, n, svc.store)
	})
	_ = errors.New
}

func TestNotifyingStore_ChangedAny(t *testing.T) {
	f := newFixture(t)
	n := NewNotifyingStore(f.store)
	ch := n.ChangedAny()
	got, err := n.Append(t.Context(), "boss", mail.Message{Kind: mail.KindNote, Body: "x"})
	require.NoError(t, err)
	assert.True(t, closed(ch), "an append to any root wakes")
	ch = n.ChangedAny()
	assert.False(t, closed(ch))
	require.NoError(t, n.Receipt(t.Context(), "other", mail.Receipt{ID: got.ID, State: mail.StateRead}))
	assert.True(t, closed(ch), "a receipt on any root wakes")
}
