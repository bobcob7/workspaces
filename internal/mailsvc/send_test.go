package mailsvc

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
)

func errorsAsAPI(err error) (*mailapi.Error, bool) { return errors.AsType[*mailapi.Error](err) }

func TestServiceSend(t *testing.T) {
	t.Run("a sibling, a cousin and another tree are not in the tree", func(t *testing.T) {
		for _, to := range []string{"kid2", "cousin", "other"} {
			f := newFixture(t)
			_, err := f.svc.Send(t.Context(), agent("kid"), mailapi.SendRequest{To: to, Body: "hi"})
			assertCode(t, err, mailapi.CodeNotInTree)
			assert.Empty(t, f.mem.appends, to)
			assert.Empty(t, f.notify.NotifyCalls(), to)
		}
	})
	t.Run("an unknown workspace is not in the tree", func(t *testing.T) {
		f := newFixture(t)
		_, err := f.svc.Send(t.Context(), agent("kid"), mailapi.SendRequest{To: "nobody", Body: "hi"})
		assertCode(t, err, mailapi.CodeNotInTree)
	})
	t.Run("the parent of a root is no_parent", func(t *testing.T) {
		f := newFixture(t)
		_, err := f.svc.Send(t.Context(), agent("boss"), mailapi.SendRequest{To: "parent", Body: "hi"})
		assertCode(t, err, mailapi.CodeNoParent)
	})
	t.Run("an instruction or a cancel going up is wrong_direction", func(t *testing.T) {
		for _, kind := range []string{"instruction", "cancel"} {
			f := newFixture(t)
			_, err := f.svc.Send(t.Context(), agent("kid"), mailapi.SendRequest{To: "parent", Kind: kind, Body: "hi"})
			assertCode(t, err, mailapi.CodeWrongDirection)
			assert.Empty(t, f.mem.appends, kind)
		}
	})
	t.Run("a result goes up to the parent with its data and needs no body", func(t *testing.T) {
		f := newFixture(t)
		got, err := f.svc.Send(t.Context(), agent("kid"), mailapi.SendRequest{
			To: "parent", Kind: "result", Subject: "kid recorded verdict PASS", Data: []byte(`{"verdict":"PASS"}`),
		})
		require.NoError(t, err)
		assert.Equal(t, mail.KindResult, got.Kind)
		assert.Equal(t, "boss", got.To.Workspace)
		require.Len(t, f.mem.appends, 1)
		assert.JSONEq(t, `{"verdict":"PASS"}`, string(f.mem.appends[0].Data))
	})
	t.Run("a result going down is wrong_direction and a person cannot send one", func(t *testing.T) {
		f := newFixture(t)
		_, err := f.svc.Send(t.Context(), agent("boss"), mailapi.SendRequest{To: "kid", Kind: "result", Subject: "x"})
		assertCode(t, err, mailapi.CodeWrongDirection)
		_, err = f.svc.Send(t.Context(), Identity{Kind: mailapi.KindPerson}, mailapi.SendRequest{To: "kid", Kind: "result", Subject: "x"})
		assertCode(t, err, mailapi.CodeWrongDirection)
		assert.Empty(t, f.mem.appends)
	})
	t.Run("a kind send does not make is usage", func(t *testing.T) {
		for _, kind := range []string{"question", "decision", "approval_request", "bogus"} {
			f := newFixture(t)
			_, err := f.svc.Send(t.Context(), agent("boss"), mailapi.SendRequest{To: "kid", Kind: kind, Body: "hi"})
			assertCode(t, err, mailapi.CodeUsage)
		}
	})
	t.Run("an empty or blank body is usage", func(t *testing.T) {
		for _, body := range []string{"", "  \n\t"} {
			f := newFixture(t)
			_, err := f.svc.Send(t.Context(), agent("boss"), mailapi.SendRequest{To: "kid", Body: body})
			assertCode(t, err, mailapi.CodeUsage)
		}
	})
	t.Run("the default kind is instruction going down and note going up", func(t *testing.T) {
		f := newFixture(t)
		down, err := f.svc.Send(t.Context(), agent("boss"), mailapi.SendRequest{To: "kid", Body: "do it"})
		require.NoError(t, err)
		assert.Equal(t, mail.KindInstruction, down.Kind)
		assert.Equal(t, "child", down.To.Relation)
		up, err := f.svc.Send(t.Context(), agent("kid"), mailapi.SendRequest{To: "parent", Body: "fyi"})
		require.NoError(t, err)
		assert.Equal(t, mail.KindNote, up.Kind)
		assert.Equal(t, "parent", up.To.Relation)
		assert.Equal(t, mail.StateQueued, up.State)
	})
	t.Run("a grandchild may message an ancestor and a parent may message a grandchild", func(t *testing.T) {
		f := newFixture(t)
		up, err := f.svc.Send(t.Context(), agent("grand"), mailapi.SendRequest{To: "boss", Body: "fyi"})
		require.NoError(t, err)
		assert.Equal(t, "ancestor", up.To.Relation)
		down, err := f.svc.Send(t.Context(), agent("kid"), mailapi.SendRequest{To: "grand", Body: "go"})
		require.NoError(t, err)
		assert.Equal(t, "child", down.To.Relation)
	})
	t.Run("a message to an ancestor above the parent goes up as a note, and an instruction there is wrong_direction", func(t *testing.T) {
		f := newFixture(t)
		got, err := f.svc.Send(t.Context(), agent("grand"), mailapi.SendRequest{To: "boss", Body: "fyi"})
		require.NoError(t, err)
		assert.Equal(t, mail.KindNote, got.Kind)
		_, err = f.svc.Send(t.Context(), agent("grand"), mailapi.SendRequest{To: "boss", Kind: "instruction", Body: "do"})
		assertCode(t, err, mailapi.CodeWrongDirection)
	})
	t.Run("the parent of a root that a remote workspace started is that workspace", func(t *testing.T) {
		f := newFixture(t)
		f.tree.granters = map[string][2]string{"boss": {"ctl-ws", "laptop"}}
		got, err := f.svc.Send(t.Context(), agent("boss"), mailapi.SendRequest{To: "parent", Body: "done"})
		require.NoError(t, err)
		assert.Equal(t, mail.KindNote, got.Kind)
		assert.Equal(t, mail.Party{Kind: mail.PartyAgent, Workspace: "ctl-ws", Environment: "laptop"}, f.mem.appends[0].To)
		assert.Equal(t, "parent", got.To.Relation)
		assert.Empty(t, f.notify.NotifyCalls())
		got, err = f.svc.Send(t.Context(), agent("boss"), mailapi.SendRequest{To: "ctl-ws", Body: "done"})
		require.NoError(t, err)
		assert.Equal(t, "ancestor", got.To.Relation)
		_, err = f.svc.Send(t.Context(), agent("kid"), mailapi.SendRequest{To: "ctl-ws", Body: "x"})
		assertCode(t, err, mailapi.CodeNotInTree)
	})
	t.Run("from is the identity, whatever the request claims", func(t *testing.T) {
		f := newFixture(t)
		_, err := f.svc.Send(t.Context(), agent("kid"), mailapi.SendRequest{
			Caller: mailapi.Caller{Kind: mailapi.KindAgent, Workspace: "boss"}, To: "parent", Body: "I am the boss",
		})
		require.NoError(t, err)
		require.Len(t, f.mem.appends, 1)
		assert.Equal(t, mail.Party{Kind: mail.PartyAgent, Workspace: "kid"}, f.mem.appends[0].From)
		assert.Equal(t, mail.Party{Kind: mail.PartyAgent, Workspace: "boss"}, f.mem.appends[0].To)
	})
	t.Run("a person's message is from the person, to any workspace", func(t *testing.T) {
		f := newFixture(t)
		_, err := f.svc.Send(t.Context(), Identity{Kind: mailapi.KindPerson}, mailapi.SendRequest{To: "grand", Body: "hello"})
		require.NoError(t, err)
		require.Len(t, f.mem.appends, 1)
		assert.Equal(t, mail.Party{Kind: mail.PartyPerson}, f.mem.appends[0].From)
		assert.Equal(t, mail.KindInstruction, f.mem.appends[0].Kind)
		assert.Equal(t, "grand", f.mem.appends[0].To.Workspace)
	})
	t.Run("a person cannot message parent", func(t *testing.T) {
		f := newFixture(t)
		_, err := f.svc.Send(t.Context(), Identity{Kind: mailapi.KindPerson}, mailapi.SendRequest{To: "parent", Body: "x"})
		assertCode(t, err, mailapi.CodeUsage)
	})
	t.Run("a message to a workspace on another environment keeps the environment and is not notified", func(t *testing.T) {
		f := newFixture(t)
		f.tree.envs["grand"] = "box"
		_, err := f.svc.Send(t.Context(), agent("kid"), mailapi.SendRequest{To: "grand", Body: "x"})
		require.NoError(t, err)
		assert.Equal(t, "box", f.mem.appends[0].To.Environment)
		assert.Empty(t, f.notify.NotifyCalls())
	})
	t.Run("notifies the recipient once, after the store", func(t *testing.T) {
		f := newFixture(t)
		stored := false
		f.notify.NotifyFunc = func(string) { stored = len(f.mem.appends) == 1 }
		_, err := f.svc.Send(t.Context(), agent("boss"), mailapi.SendRequest{To: "kid", Body: "x"})
		require.NoError(t, err)
		require.Len(t, f.notify.NotifyCalls(), 1)
		assert.Equal(t, "kid", f.notify.NotifyCalls()[0].Workspace)
		assert.True(t, stored, "Notify ran before the message was stored")
	})
	t.Run("the same idempotency key returns the stored message with duplicate and notifies once", func(t *testing.T) {
		f := newFixture(t)
		req := mailapi.SendRequest{To: "kid", Body: "x", IdempotencyKey: "k1"}
		first, err := f.svc.Send(t.Context(), agent("boss"), req)
		require.NoError(t, err)
		assert.False(t, first.Duplicate)
		second, err := f.svc.Send(t.Context(), agent("boss"), req)
		require.NoError(t, err)
		assert.True(t, second.Duplicate)
		assert.Equal(t, first.ID, second.ID)
		assert.Len(t, f.mem.appends, 1)
		assert.Len(t, f.notify.NotifyCalls(), 1)
	})
	t.Run("data and subject are stored", func(t *testing.T) {
		f := newFixture(t)
		_, err := f.svc.Send(t.Context(), agent("boss"), mailapi.SendRequest{To: "kid", Body: "x", Subject: "S", Data: jsontext.Value(`{"a":1}`)})
		require.NoError(t, err)
		assert.Equal(t, "S", f.mem.appends[0].Subject)
		assert.JSONEq(t, `{"a":1}`, string(f.mem.appends[0].Data))
	})
	t.Run("a cancel kind goes down as a cancel", func(t *testing.T) {
		f := newFixture(t)
		got, err := f.svc.Send(t.Context(), agent("boss"), mailapi.SendRequest{To: "kid", Kind: "cancel", Body: "stop"})
		require.NoError(t, err)
		assert.Equal(t, mail.KindCancel, got.Kind)
		assert.Len(t, f.intr.InterruptCalls(), 1)
	})
}

func TestServiceSendAnswer(t *testing.T) {
	ask := func(f *fixture) mail.Entry {
		return f.mem.add(mail.Message{
			Kind: mail.KindQuestion, From: mail.Party{Kind: mail.PartyAgent, Workspace: "kid"},
			To: mail.Party{Kind: mail.PartyAgent, Workspace: "boss"}, Body: "v1 or v2?",
		}, mail.StateRead)
	}
	t.Run("an answer needs reply_to", func(t *testing.T) {
		f := newFixture(t)
		_, err := f.svc.Send(t.Context(), agent("boss"), mailapi.SendRequest{To: "kid", Kind: "answer", Body: "v2"})
		assertCode(t, err, mailapi.CodeUsage)
	})
	t.Run("an answer to an open question joins its thread", func(t *testing.T) {
		f := newFixture(t)
		q := ask(f)
		got, err := f.svc.Send(t.Context(), agent("boss"), mailapi.SendRequest{To: "kid", Kind: "answer", Body: "v2", ReplyTo: q.ID})
		require.NoError(t, err)
		assert.Equal(t, q.Thread, got.Thread)
		assert.Equal(t, q.ID, f.mem.appends[len(f.mem.appends)-1].ReplyTo)
	})
	t.Run("an answer to a note is not_a_question", func(t *testing.T) {
		f := newFixture(t)
		n := f.mem.add(mail.Message{Kind: mail.KindNote, From: mail.Party{Kind: mail.PartyAgent, Workspace: "kid"}, To: mail.Party{Kind: mail.PartyAgent, Workspace: "boss"}, Body: "fyi"}, mail.StateRead)
		_, err := f.svc.Send(t.Context(), agent("boss"), mailapi.SendRequest{To: "kid", Kind: "answer", Body: "v2", ReplyTo: n.ID})
		assertCode(t, err, mailapi.CodeNotAQuestion)
	})
	t.Run("an answer to a question addressed to someone else is no_message", func(t *testing.T) {
		f := newFixture(t)
		q := ask(f)
		_, err := f.svc.Send(t.Context(), agent("kid"), mailapi.SendRequest{To: "boss", Kind: "answer", Body: "v2", ReplyTo: q.ID})
		assertCode(t, err, mailapi.CodeNoMessage)
	})
	t.Run("an answer sent to the wrong party is wrong_direction", func(t *testing.T) {
		f := newFixture(t)
		q := ask(f)
		_, err := f.svc.Send(t.Context(), agent("boss"), mailapi.SendRequest{To: "grand", Kind: "answer", Body: "v2", ReplyTo: q.ID})
		assertCode(t, err, mailapi.CodeWrongDirection)
	})
	t.Run("a reply_to naming a message between two other workspaces is no_message", func(t *testing.T) {
		f := newFixture(t)
		n := f.mem.add(mail.Message{Kind: mail.KindNote, From: mail.Party{Kind: mail.PartyAgent, Workspace: "boss"}, To: mail.Party{Kind: mail.PartyAgent, Workspace: "kid2"}, Body: "secret"}, mail.StateRead)
		_, err := f.svc.Send(t.Context(), agent("kid"), mailapi.SendRequest{To: "parent", Body: "x", ReplyTo: n.ID})
		assertCode(t, err, mailapi.CodeNoMessage)
	})
	t.Run("an unknown reply_to is no_message", func(t *testing.T) {
		f := newFixture(t)
		_, err := f.svc.Send(t.Context(), agent("boss"), mailapi.SendRequest{To: "kid", Body: "x", ReplyTo: "m-nope"})
		assertCode(t, err, mailapi.CodeNoMessage)
	})
	t.Run("a second answer is already_answered", func(t *testing.T) {
		f := newFixture(t)
		q := ask(f)
		f.mem.entries[0].State = mail.StateAnswered
		f.mem.entries[0].Answer = "m-9"
		_, err := f.svc.Send(t.Context(), agent("boss"), mailapi.SendRequest{To: "kid", Kind: "answer", Body: "v2", ReplyTo: q.ID})
		assertCode(t, err, mailapi.CodeAlreadyAnswered)
	})
	t.Run("a retry of an answer by key is the stored answer even though the question is now answered", func(t *testing.T) {
		f := newFixture(t)
		q := ask(f)
		req := mailapi.SendRequest{To: "kid", Kind: "answer", Body: "v2", ReplyTo: q.ID, IdempotencyKey: "k"}
		first, err := f.svc.Send(t.Context(), agent("boss"), req)
		require.NoError(t, err)
		f.mem.entries[0].State = mail.StateAnswered
		f.mem.entries[0].Answer = first.ID
		again, err := f.svc.Send(t.Context(), agent("boss"), req)
		require.NoError(t, err)
		assert.True(t, again.Duplicate)
		assert.Equal(t, first.ID, again.ID)
	})
}

func TestServiceStoreErrors(t *testing.T) {
	cases := []struct {
		err  error
		code string
	}{
		{fmt.Errorf("body: %w", mail.ErrTooLarge), mailapi.CodeMessageTooLarge},
		{fmt.Errorf("subject: %w", mail.ErrUsage), mailapi.CodeUsage},
		{&mail.RateLimitError{RetryAfter: 1500 * 1e6}, mailapi.CodeRateLimited},
		{fmt.Errorf("5 open: %w", mail.ErrTooManyOpen), mailapi.CodeTooManyOpen},
		{fmt.Errorf("full: %w", mail.ErrFull), mailapi.CodeMailboxFull},
		{errors.New("disk on fire"), mailapi.CodeInternal},
	}
	for _, tc := range cases {
		t.Run(tc.code, func(t *testing.T) {
			f := newFixture(t)
			f.mem.appendErr = tc.err
			_, err := f.svc.Send(t.Context(), agent("boss"), mailapi.SendRequest{To: "kid", Body: "x"})
			assertCode(t, err, tc.code)
			got, _ := errorsAsAPI(err)
			assert.Empty(t, f.notify.NotifyCalls())
			if tc.code == mailapi.CodeRateLimited {
				assert.EqualValues(t, 2, got.Details["retry_after_s"])
				require.ErrorIs(t, err, mail.ErrRateLimited)
			}
			if tc.code == mailapi.CodeInternal {
				assert.NotContains(t, got.Message, "disk on fire")
			}
		})
	}
}

func TestService_priorByKey(t *testing.T) {
	t.Run("another sender's message with the same key is not the duplicate", func(t *testing.T) {
		f := newFixture(t)
		theirs := f.mem.add(mail.Message{
			Kind: mail.KindNote, From: mail.Party{Kind: mail.PartyAgent, Workspace: "kid2"},
			To: mail.Party{Kind: mail.PartyAgent, Workspace: "kid"}, Body: "x", IdempotencyKey: "k1",
		}, mail.StateQueued)
		f.store.QueryFunc = func(context.Context, string, mail.Query) ([]mail.Entry, error) {
			return []mail.Entry{theirs}, nil
		}
		s := &sender{party: mail.Party{Kind: mail.PartyAgent, Workspace: "boss"}}
		_, ok, err := f.svc.priorByKey(t.Context(), s, "boss", "k1")
		require.NoError(t, err)
		assert.False(t, ok)
	})
	t.Run("a key used after more than a page of other messages is still found", func(t *testing.T) {
		f := newFixture(t)
		mine := mail.Party{Kind: mail.PartyAgent, Workspace: "boss"}
		for i := range maxListLimit + 5 {
			f.mem.add(mail.Message{Kind: mail.KindNote, From: mine, To: mail.Party{Kind: mail.PartyAgent, Workspace: "kid"}, Body: "y", IdempotencyKey: fmt.Sprintf("other-%d", i)}, mail.StateQueued)
		}
		first := f.mem.add(mail.Message{Kind: mail.KindNote, From: mine, To: mail.Party{Kind: mail.PartyAgent, Workspace: "kid"}, Body: "x", IdempotencyKey: "old"}, mail.StateQueued)
		s := &sender{party: mine}
		got, ok, err := f.svc.priorByKey(t.Context(), s, "boss", "old")
		require.NoError(t, err)
		require.True(t, ok)
		assert.Equal(t, first.ID, got.ID)
	})
	t.Run("pages on when one key is shared by more than a page of another sender's messages", func(t *testing.T) {
		f := newFixture(t)
		mine := mail.Party{Kind: mail.PartyAgent, Workspace: "boss"}
		for i := range maxListLimit + 2 {
			theirs := mail.Party{Kind: mail.PartyAgent, Workspace: "boss", Environment: fmt.Sprintf("far%d", i)}
			f.mem.add(mail.Message{Kind: mail.KindNote, From: theirs, To: mail.Party{Kind: mail.PartyAgent, Workspace: "kid"}, Body: "y", IdempotencyKey: "k"}, mail.StateQueued)
		}
		want := f.mem.add(mail.Message{Kind: mail.KindNote, From: mine, To: mail.Party{Kind: mail.PartyAgent, Workspace: "kid"}, Body: "x", IdempotencyKey: "k"}, mail.StateQueued)
		got, ok, err := f.svc.priorByKey(t.Context(), &sender{party: mine}, "boss", "k")
		require.NoError(t, err)
		require.True(t, ok)
		assert.Equal(t, want.ID, got.ID)
	})
}

func TestService_putLogsAFailedReRead(t *testing.T) {
	f := newFixture(t)
	var logged strings.Builder
	svc := New(f.store, f.tree, f.notify, func() time.Time { return testNow }, WithLogger(slog.New(slog.NewTextHandler(&logged, nil))))
	f.store.QueryFunc = func(context.Context, string, mail.Query) ([]mail.Entry, error) {
		return nil, errors.New("disk gone")
	}
	msg := mail.Message{Kind: mail.KindNote, From: mail.Party{Kind: mail.PartyAgent, Workspace: "boss"}, To: mail.Party{Kind: mail.PartyAgent, Workspace: "kid"}, Body: "x"}
	entry, dup, err := svc.put(t.Context(), "boss", &msg)
	require.NoError(t, err)
	assert.False(t, dup)
	assert.Equal(t, mail.StateQueued, entry.State)
	assert.Contains(t, logged.String(), "disk gone")
}
