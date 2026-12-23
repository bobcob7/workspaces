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

// ask has caller ask to a question and returns its id.
func (f *fixture) ask(t *testing.T, from string) string {
	t.Helper()
	got, err := f.svc.Ask(t.Context(), agent(from), mailapi.AskRequest{To: "parent", Body: "q from " + from})
	require.NoError(t, err)
	return got.ID
}

// note sends a note from one agent to another.
func (f *fixture) note(t *testing.T, from, to, body string) string {
	t.Helper()
	got, err := f.svc.Send(t.Context(), agent(from), mailapi.SendRequest{To: to, Kind: "note", Body: body})
	require.NoError(t, err)
	return got.ID
}

func ids(in mailapi.Inbox) []string {
	out := make([]string, 0, len(in.Messages))
	for i := range in.Messages {
		out = append(out, in.Messages[i].ID)
	}
	return out
}

// wakeLimit bounds how long a long-poll takes to return once news is written.
// It is well under the 10 s wait, and loose because the time includes the
// write's sync to disk, which is slow on the macOS runners.
const wakeLimit = 5 * time.Second

func TestServiceInbox(t *testing.T) {
	t.Run("lists the unread mail to the caller and marks it delivered then read", func(t *testing.T) {
		f := newFixture(t)
		a := f.note(t, "kid", "parent", "one")
		got, err := f.svc.Inbox(t.Context(), agent("boss"), mailapi.InboxRequest{MarkRead: true})
		require.NoError(t, err)
		assert.Equal(t, []string{a}, ids(got))
		assert.Equal(t, mail.StateRead, got.Messages[0].State)
		assert.Equal(t, int64(1), got.NextSeq)
		assert.False(t, got.More)
		stored := f.mem.entries[0]
		assert.Equal(t, mail.StateRead, stored.State)
		again, err := f.svc.Inbox(t.Context(), agent("boss"), mailapi.InboxRequest{MarkRead: true})
		require.NoError(t, err)
		assert.Empty(t, again.Messages, "a read message is not unread any more")
		assert.NotNil(t, again.Messages, "an empty list is [], not null")
	})
	t.Run("without mark_read the mail is delivered, still unread and listed again", func(t *testing.T) {
		f := newFixture(t)
		f.note(t, "kid", "parent", "one")
		got, err := f.svc.Inbox(t.Context(), agent("boss"), mailapi.InboxRequest{})
		require.NoError(t, err)
		require.Len(t, got.Messages, 1)
		assert.Equal(t, mail.StateDelivered, got.Messages[0].State)
		again, err := f.svc.Inbox(t.Context(), agent("boss"), mailapi.InboxRequest{})
		require.NoError(t, err)
		assert.Len(t, again.Messages, 1)
	})
	t.Run("a message to someone else is never listed or marked", func(t *testing.T) {
		f := newFixture(t)
		f.note(t, "boss", "grand", "for grand")
		got, err := f.svc.Inbox(t.Context(), agent("kid"), mailapi.InboxRequest{MarkRead: true, All: true})
		require.NoError(t, err)
		assert.Empty(t, got.Messages)
		got, err = f.svc.Inbox(t.Context(), agent("kid"), mailapi.InboxRequest{MarkRead: true, From: "boss"})
		require.NoError(t, err)
		assert.Empty(t, got.Messages, "from filters the caller's mail; it does not reach the parent's other mail")
		assert.Equal(t, mail.StateQueued, f.mem.entries[0].State)
	})
	t.Run("all lists read mail and the caller's own sent mail", func(t *testing.T) {
		f := newFixture(t)
		in := f.note(t, "kid", "parent", "in")
		out := f.note(t, "boss", "kid", "out")
		_, err := f.svc.Inbox(t.Context(), agent("boss"), mailapi.InboxRequest{MarkRead: true})
		require.NoError(t, err)
		got, err := f.svc.Inbox(t.Context(), agent("boss"), mailapi.InboxRequest{All: true})
		require.NoError(t, err)
		assert.Equal(t, []string{in, out}, ids(got))
	})
	t.Run("child lists a descendant's mail to and from it and marks nothing", func(t *testing.T) {
		f := newFixture(t)
		up := f.note(t, "grand", "boss", "up to the caller")
		down := f.note(t, "kid", "grand", "down")
		f.note(t, "kid2", "parent", "other")
		got, err := f.svc.Inbox(t.Context(), agent("boss"), mailapi.InboxRequest{Child: "grand", MarkRead: true})
		require.NoError(t, err)
		assert.Equal(t, []string{up, down}, ids(got))
		for i := range f.mem.entries {
			assert.Equal(t, mail.StateQueued, f.mem.entries[i].State, "child must not change a state, not even of mail to the caller")
		}
	})
	t.Run("child lists a descendant's read mail too, not only the unread", func(t *testing.T) {
		f := newFixture(t)
		up := f.note(t, "grand", "boss", "up")
		_, err := f.svc.Inbox(t.Context(), agent("boss"), mailapi.InboxRequest{MarkRead: true})
		require.NoError(t, err)
		down := f.note(t, "kid", "grand", "down")
		_, err = f.svc.Receipt(t.Context(), agent("grand"), mailapi.ReceiptRequest{IDs: []string{down}, State: "read"})
		require.NoError(t, err)
		got, err := f.svc.Inbox(t.Context(), agent("boss"), mailapi.InboxRequest{Child: "grand"})
		require.NoError(t, err)
		assert.Equal(t, []string{up, down}, ids(got))
		assert.Equal(t, mail.StateRead, got.Messages[0].State)
		assert.Equal(t, mail.StateRead, got.Messages[1].State)
	})
	t.Run("all with from lists only that sender's mail to the caller, and open leaves out what the caller sent", func(t *testing.T) {
		f := newFixture(t)
		in := f.note(t, "kid", "parent", "in")
		f.note(t, "kid2", "parent", "from kid2")
		f.note(t, "boss", "kid", "out")
		f.ask(t, "kid")
		_, err := f.svc.Ask(t.Context(), agent("boss"), mailapi.AskRequest{To: "kid", Body: "boss asks"})
		require.NoError(t, err)
		got, err := f.svc.Inbox(t.Context(), agent("boss"), mailapi.InboxRequest{All: true, From: "kid", Kinds: []string{"note"}})
		require.NoError(t, err)
		assert.Equal(t, []string{in}, ids(got), "from kid must not list boss's own note to kid")
		got, err = f.svc.Inbox(t.Context(), agent("boss"), mailapi.InboxRequest{All: true, Open: true})
		require.NoError(t, err)
		require.Len(t, got.Messages, 1, "the question boss asked is not one boss must answer")
		assert.Equal(t, "kid", got.Messages[0].From.Workspace)
	})
	t.Run("child naming a sibling, the parent, the caller or another tree is not in the tree", func(t *testing.T) {
		for _, child := range []string{"kid2", "boss", "kid", "other", "ghost", "cousin"} {
			f := newFixture(t)
			_, err := f.svc.Inbox(t.Context(), agent("kid"), mailapi.InboxRequest{Child: child})
			assertCode(t, err, mailapi.CodeNotInTree)
		}
	})
	t.Run("from naming a sibling, a cousin or another tree is not in the tree", func(t *testing.T) {
		for _, from := range []string{"kid2", "other", "ghost", "cousin"} {
			f := newFixture(t)
			_, err := f.svc.Inbox(t.Context(), agent("kid"), mailapi.InboxRequest{From: from})
			assertCode(t, err, mailapi.CodeNotInTree)
		}
	})
	t.Run("from naming the parent or the caller is a filter", func(t *testing.T) {
		f := newFixture(t)
		_, err := f.svc.Inbox(t.Context(), agent("kid"), mailapi.InboxRequest{From: "boss"})
		require.NoError(t, err)
		_, err = f.svc.Inbox(t.Context(), agent("kid"), mailapi.InboxRequest{From: "kid"})
		require.NoError(t, err)
	})
	t.Run("open lists only the open questions and approval requests to the caller", func(t *testing.T) {
		f := newFixture(t)
		open := f.ask(t, "kid")
		answered := f.ask(t, "kid2")
		f.note(t, "kid", "parent", "a note")
		_, err := f.svc.Reply(t.Context(), agent("boss"), mailapi.ReplyRequest{ID: answered, Body: "yes"})
		require.NoError(t, err)
		got, err := f.svc.Inbox(t.Context(), agent("boss"), mailapi.InboxRequest{Open: true})
		require.NoError(t, err)
		assert.Equal(t, []string{open}, ids(got))
		for i := range f.mem.entries {
			if f.mem.entries[i].ID == open {
				assert.Equal(t, mail.StateDelivered, f.mem.entries[i].State, "listing delivers, and without mark_read stops there")
			}
		}
	})
	t.Run("an expired question is not open", func(t *testing.T) {
		f := newFixture(t)
		past := testNow.Add(-time.Minute)
		f.mem.add(mail.Message{Kind: mail.KindQuestion, From: mail.Party{Kind: mail.PartyAgent, Workspace: "kid"}, To: mail.Party{Kind: mail.PartyAgent, Workspace: "boss"}, Body: "old", ExpiresAt: &past}, mail.StateQueued)
		got, err := f.svc.Inbox(t.Context(), agent("boss"), mailapi.InboxRequest{Open: true})
		require.NoError(t, err)
		assert.Empty(t, got.Messages)
	})
	t.Run("kinds, id, thread and since_seq filter", func(t *testing.T) {
		f := newFixture(t)
		n1 := f.note(t, "kid", "parent", "n1")
		q := f.ask(t, "kid")
		n2 := f.note(t, "kid", "parent", "n2")
		got, err := f.svc.Inbox(t.Context(), agent("boss"), mailapi.InboxRequest{Kinds: []string{"question"}})
		require.NoError(t, err)
		assert.Equal(t, []string{q}, ids(got))
		got, err = f.svc.Inbox(t.Context(), agent("boss"), mailapi.InboxRequest{ID: n1})
		require.NoError(t, err)
		assert.Equal(t, []string{n1}, ids(got))
		got, err = f.svc.Inbox(t.Context(), agent("boss"), mailapi.InboxRequest{Thread: q})
		require.NoError(t, err)
		assert.Equal(t, []string{q}, ids(got))
		got, err = f.svc.Inbox(t.Context(), agent("boss"), mailapi.InboxRequest{SinceSeq: 2})
		require.NoError(t, err)
		assert.Equal(t, []string{n2}, ids(got))
		assert.Equal(t, int64(3), got.NextSeq)
	})
	t.Run("an id or thread request lists read mail too", func(t *testing.T) {
		f := newFixture(t)
		n1 := f.note(t, "kid", "parent", "n1")
		_, err := f.svc.Inbox(t.Context(), agent("boss"), mailapi.InboxRequest{MarkRead: true})
		require.NoError(t, err)
		got, err := f.svc.Inbox(t.Context(), agent("boss"), mailapi.InboxRequest{ID: n1})
		require.NoError(t, err)
		assert.Equal(t, []string{n1}, ids(got))
	})
	t.Run("limit cuts the list and says there is more; next_seq continues", func(t *testing.T) {
		f := newFixture(t)
		for range 5 {
			f.note(t, "kid", "parent", "n")
		}
		got, err := f.svc.Inbox(t.Context(), agent("boss"), mailapi.InboxRequest{Limit: 2, MarkRead: true})
		require.NoError(t, err)
		assert.Len(t, got.Messages, 2)
		assert.True(t, got.More)
		assert.Equal(t, int64(2), got.NextSeq)
		assert.Equal(t, mail.StateQueued, f.mem.entries[2].State, "what was cut off is not marked")
		rest, err := f.svc.Inbox(t.Context(), agent("boss"), mailapi.InboxRequest{SinceSeq: got.NextSeq})
		require.NoError(t, err)
		assert.Len(t, rest.Messages, 3)
		assert.False(t, rest.More)
	})
	t.Run("exactly limit plus one messages says there is more", func(t *testing.T) {
		f := newFixture(t)
		for range 3 {
			f.note(t, "kid", "parent", "n")
		}
		got, err := f.svc.Inbox(t.Context(), agent("boss"), mailapi.InboxRequest{Limit: 2})
		require.NoError(t, err)
		assert.Len(t, got.Messages, 2)
		assert.True(t, got.More)
	})
	t.Run("mail to a workspace of another environment with the caller's id is not the caller's", func(t *testing.T) {
		f := newFixture(t)
		f.mem.add(mail.Message{Kind: mail.KindQuestion, From: mail.Party{Kind: mail.PartyAgent, Workspace: "kid"}, To: mail.Party{Kind: mail.PartyAgent, Workspace: "boss", Environment: "remote"}, Body: "q"}, mail.StateQueued)
		got, err := f.svc.Inbox(t.Context(), agent("boss"), mailapi.InboxRequest{MarkRead: true})
		require.NoError(t, err)
		assert.Equal(t, mail.StateQueued, f.mem.entries[0].State, "a message to the remote boss is not marked by the local one")
		_ = got
		counts, err := f.svc.Count(t.Context(), agent("boss"), mailapi.InboxRequest{})
		require.NoError(t, err)
		assert.Zero(t, counts.Unread)
	})
	t.Run("the default limit is 50", func(t *testing.T) {
		f := newFixture(t)
		for range 52 {
			f.mem.add(mail.Message{Kind: mail.KindNote, From: mail.Party{Kind: mail.PartyAgent, Workspace: "kid"}, To: mail.Party{Kind: mail.PartyAgent, Workspace: "boss"}, Body: "n"}, mail.StateQueued)
		}
		got, err := f.svc.Inbox(t.Context(), agent("boss"), mailapi.InboxRequest{})
		require.NoError(t, err)
		assert.Len(t, got.Messages, 50)
		assert.True(t, got.More)
	})
	t.Run("a limit over 1000 is cut to 1000", func(t *testing.T) {
		f := newFixture(t)
		for range 1002 {
			f.mem.add(mail.Message{Kind: mail.KindNote, From: mail.Party{Kind: mail.PartyAgent, Workspace: "kid"}, To: mail.Party{Kind: mail.PartyAgent, Workspace: "boss"}, Body: "n"}, mail.StateQueued)
		}
		got, err := f.svc.Inbox(t.Context(), agent("boss"), mailapi.InboxRequest{Limit: 5000})
		require.NoError(t, err)
		assert.Len(t, got.Messages, 1000)
		assert.True(t, got.More)
	})
	t.Run("bad requests are usage errors", func(t *testing.T) {
		for name, r := range map[string]mailapi.InboxRequest{
			"negative limit":    {Limit: -1},
			"negative since":    {SinceSeq: -1},
			"negative wait":     {WaitMS: -1},
			"wait over an hour": {WaitMS: (time.Hour + time.Millisecond).Milliseconds()},
			"unknown kind":      {Kinds: []string{"shout"}},
			"count_only":        {CountOnly: true},
		} {
			t.Run(name, func(t *testing.T) {
				f := newFixture(t)
				_, err := f.svc.Inbox(t.Context(), agent("boss"), r)
				assertCode(t, err, mailapi.CodeUsage)
			})
		}
	})
	t.Run("a person has no inbox, an unknown workspace is not in the tree", func(t *testing.T) {
		f := newFixture(t)
		_, err := f.svc.Inbox(t.Context(), Identity{Kind: mailapi.KindPerson}, mailapi.InboxRequest{})
		assertCode(t, err, mailapi.CodeUsage)
		_, err = f.svc.Inbox(t.Context(), agent("ghost"), mailapi.InboxRequest{})
		assertCode(t, err, mailapi.CodeNotInTree)
	})
	t.Run("wait_ms returns at once when there is news, and without news after the time, empty", func(t *testing.T) {
		f := newFixture(t)
		f.note(t, "kid", "parent", "n")
		start := time.Now()
		got, err := f.svc.Inbox(t.Context(), agent("boss"), mailapi.InboxRequest{WaitMS: 5000})
		require.NoError(t, err)
		assert.Len(t, got.Messages, 1)
		assert.Less(t, time.Since(start), 500*time.Millisecond)
		start = time.Now()
		got, err = f.svc.Inbox(t.Context(), agent("boss"), mailapi.InboxRequest{WaitMS: 60, SinceSeq: 1})
		require.NoError(t, err)
		assert.Empty(t, got.Messages)
		assert.NotNil(t, got.Messages)
		assert.Equal(t, int64(1), got.NextSeq, "a timeout keeps since_seq")
		assert.GreaterOrEqual(t, time.Since(start), 55*time.Millisecond)
	})
	t.Run("wait_ms returns as soon as a message arrives", func(t *testing.T) {
		f := newFixture(t)
		type res struct {
			in  mailapi.Inbox
			err error
			at  time.Time
		}
		done := make(chan res, 1)
		go func() {
			in, err := f.svc.Inbox(t.Context(), agent("boss"), mailapi.InboxRequest{WaitMS: 10000})
			done <- res{in, err, time.Now()}
		}()
		time.Sleep(100 * time.Millisecond)
		sent := time.Now()
		f.note(t, "kid", "parent", "wake")
		r := <-done
		require.NoError(t, r.err)
		assert.Len(t, r.in.Messages, 1)
		assert.Less(t, r.at.Sub(sent), wakeLimit)
	})
	t.Run("a cancelled context unblocks a waiting inbox", func(t *testing.T) {
		f := newFixture(t)
		ctx, cancel := context.WithCancel(t.Context())
		errc := make(chan error, 1)
		go func() {
			_, err := f.svc.Inbox(ctx, agent("boss"), mailapi.InboxRequest{WaitMS: 60000})
			errc <- err
		}()
		time.Sleep(50 * time.Millisecond)
		cancel()
		select {
		case err := <-errc:
			require.ErrorIs(t, err, ctx.Err())
		case <-time.After(time.Second):
			t.Fatal("a cancelled context did not unblock the inbox")
		}
	})
}

func TestServiceCount(t *testing.T) {
	t.Run("a message past its expiry is not unread work", func(t *testing.T) {
		f := newFixture(t)
		f.ask(t, "kid")
		past := testNow.Add(-time.Second)
		f.mem.entries[0].ExpiresAt = &past
		f.note(t, "kid", "parent", "still unread")
		counts, err := f.svc.Count(t.Context(), agent("boss"), mailapi.InboxRequest{CountOnly: true})
		require.NoError(t, err)
		assert.Equal(t, 1, counts.Unread)
		assert.Zero(t, counts.Questions)
	})
	t.Run("count equals the length of the unread list and counts open questions", func(t *testing.T) {
		f := newFixture(t)
		f.note(t, "kid", "parent", "a")
		f.ask(t, "kid")
		f.ask(t, "kid2")
		f.note(t, "boss", "kid", "to someone else")
		counts, err := f.svc.Count(t.Context(), agent("boss"), mailapi.InboxRequest{CountOnly: true})
		require.NoError(t, err)
		list, err := f.svc.Inbox(t.Context(), agent("boss"), mailapi.InboxRequest{})
		require.NoError(t, err)
		assert.Equal(t, len(list.Messages), counts.Unread)
		assert.Equal(t, 3, counts.Unread)
		assert.Equal(t, 2, counts.Questions)
	})
	t.Run("counting marks nothing and read mail is not counted", func(t *testing.T) {
		f := newFixture(t)
		f.note(t, "kid", "parent", "a")
		f.note(t, "kid", "parent", "b")
		_, err := f.svc.Count(t.Context(), agent("boss"), mailapi.InboxRequest{CountOnly: true})
		require.NoError(t, err)
		assert.Equal(t, mail.StateQueued, f.mem.entries[0].State)
		_, err = f.svc.Inbox(t.Context(), agent("boss"), mailapi.InboxRequest{MarkRead: true, ID: "m-1"})
		require.NoError(t, err)
		counts, err := f.svc.Count(t.Context(), agent("boss"), mailapi.InboxRequest{CountOnly: true})
		require.NoError(t, err)
		assert.Equal(t, 1, counts.Unread)
	})
	t.Run("an answered or expired question is not an open question", func(t *testing.T) {
		f := newFixture(t)
		q := f.ask(t, "kid")
		_, err := f.svc.Reply(t.Context(), agent("boss"), mailapi.ReplyRequest{ID: q, Body: "yes"})
		require.NoError(t, err)
		counts, err := f.svc.Count(t.Context(), agent("boss"), mailapi.InboxRequest{CountOnly: true})
		require.NoError(t, err)
		assert.Zero(t, counts.Questions)
	})
	t.Run("a person and an unknown workspace are refused", func(t *testing.T) {
		f := newFixture(t)
		_, err := f.svc.Count(t.Context(), Identity{Kind: mailapi.KindPerson}, mailapi.InboxRequest{})
		assertCode(t, err, mailapi.CodeUsage)
		_, err = f.svc.Count(t.Context(), agent("ghost"), mailapi.InboxRequest{})
		assertCode(t, err, mailapi.CodeNotInTree)
	})
}

func TestLongPollCap(t *testing.T) {
	t.Run("a fifth concurrent long-poll by one identity is rate limited, another identity is not", func(t *testing.T) {
		f := newFixture(t)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		for range 4 {
			go func() { _, _ = f.svc.Inbox(ctx, agent("boss"), mailapi.InboxRequest{WaitMS: 60000}) }()
		}
		require.Eventually(t, func() bool { return f.svc.polls.active("agent:boss") == 4 }, 2*time.Second, 5*time.Millisecond)
		_, err := f.svc.Inbox(ctx, agent("boss"), mailapi.InboxRequest{WaitMS: 60000})
		assertCode(t, err, mailapi.CodeRateLimited)
		other := make(chan error, 1)
		go func() {
			_, err := f.svc.Inbox(ctx, agent("kid"), mailapi.InboxRequest{WaitMS: 30})
			other <- err
		}()
		require.NoError(t, <-other)
	})
	t.Run("a finished long-poll gives its slot back", func(t *testing.T) {
		f := newFixture(t)
		for range 6 {
			_, err := f.svc.Inbox(t.Context(), agent("boss"), mailapi.InboxRequest{WaitMS: 5})
			require.NoError(t, err)
		}
		assert.Zero(t, f.svc.polls.active("agent:boss"))
		assert.Empty(t, f.svc.polls.slots, "an idle identity leaves no entry behind")
	})
	t.Run("a poll that finds news at once takes no slot", func(t *testing.T) {
		f := newFixture(t)
		f.note(t, "kid", "parent", "n")
		for range 6 {
			_, err := f.svc.Inbox(t.Context(), agent("boss"), mailapi.InboxRequest{WaitMS: 60000, All: true})
			require.NoError(t, err)
		}
	})
}
