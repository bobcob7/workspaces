package mailsvc

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
)

// asked stores a question (or kind) from kid to boss.
func asked(f *fixture, kind mail.Kind, state mail.State) mail.Entry {
	return f.mem.add(mail.Message{
		Kind: kind, From: mail.Party{Kind: mail.PartyAgent, Workspace: "kid"},
		To: mail.Party{Kind: mail.PartyAgent, Workspace: "boss"}, Body: "v1 or v2?",
	}, state)
}

func TestServiceReply(t *testing.T) {
	t.Run("answers a question to its asker in its thread", func(t *testing.T) {
		f := newFixture(t)
		q := asked(f, mail.KindQuestion, mail.StateRead)
		got, err := f.svc.Reply(t.Context(), agent("boss"), mailapi.ReplyRequest{ID: q.ID, Body: "v2"})
		require.NoError(t, err)
		assert.Equal(t, mail.KindAnswer, got.Kind)
		assert.Equal(t, q.Thread, got.Thread)
		assert.Equal(t, "child", got.To.Relation)
		m := f.mem.appends[len(f.mem.appends)-1]
		assert.Equal(t, q.ID, m.ReplyTo)
		assert.Equal(t, "boss", m.From.Workspace)
		assert.Equal(t, q.From, m.To)
		require.NotEmpty(t, f.notify.NotifyCalls())
		assert.Equal(t, "kid", f.notify.NotifyCalls()[0].Workspace)
	})
	t.Run("a second reply to the same question is already_answered", func(t *testing.T) {
		f := newFixture(t)
		q := asked(f, mail.KindQuestion, mail.StateRead)
		_, err := f.svc.Reply(t.Context(), agent("boss"), mailapi.ReplyRequest{ID: q.ID, Body: "v2"})
		require.NoError(t, err)
		f.mem.entries[0].State, f.mem.entries[0].Answer = mail.StateAnswered, "m-2"
		_, err = f.svc.Reply(t.Context(), agent("boss"), mailapi.ReplyRequest{ID: q.ID, Body: "v3"})
		assertCode(t, err, mailapi.CodeAlreadyAnswered)
		assert.Len(t, f.mem.appends, 2)
	})
	t.Run("the same idempotency key returns the stored reply with duplicate, even after the answer", func(t *testing.T) {
		f := newFixture(t)
		q := asked(f, mail.KindQuestion, mail.StateRead)
		req := mailapi.ReplyRequest{ID: q.ID, Body: "v2", IdempotencyKey: "r1"}
		first, err := f.svc.Reply(t.Context(), agent("boss"), req)
		require.NoError(t, err)
		f.mem.entries[0].State, f.mem.entries[0].Answer = mail.StateAnswered, first.ID
		again, err := f.svc.Reply(t.Context(), agent("boss"), req)
		require.NoError(t, err)
		assert.True(t, again.Duplicate)
		assert.Equal(t, first.ID, again.ID)
		assert.Len(t, f.mem.appends, 2)
		assert.Len(t, f.notify.NotifyCalls(), 1)
	})
	t.Run("a reply to a message not addressed to the caller is no_message", func(t *testing.T) {
		f := newFixture(t)
		q := asked(f, mail.KindQuestion, mail.StateRead)
		_, err := f.svc.Reply(t.Context(), agent("kid"), mailapi.ReplyRequest{ID: q.ID, Body: "v2"})
		assertCode(t, err, mailapi.CodeNoMessage)
		_, err = f.svc.Reply(t.Context(), agent("grand"), mailapi.ReplyRequest{ID: q.ID, Body: "v2"})
		assertCode(t, err, mailapi.CodeNoMessage)
		_, err = f.svc.Reply(t.Context(), agent("boss"), mailapi.ReplyRequest{ID: "m-nope", Body: "v2"})
		assertCode(t, err, mailapi.CodeNoMessage)
	})
	t.Run("a question addressed to a workspace of the same name on another environment is no_message", func(t *testing.T) {
		f := newFixture(t)
		q := f.mem.add(mail.Message{
			Kind: mail.KindQuestion, From: mail.Party{Kind: mail.PartyAgent, Workspace: "kid"},
			To: mail.Party{Kind: mail.PartyAgent, Workspace: "boss", Environment: "box"}, Body: "?",
		}, mail.StateRead)
		_, err := f.svc.Reply(t.Context(), agent("boss"), mailapi.ReplyRequest{ID: q.ID, Body: "v2"})
		assertCode(t, err, mailapi.CodeNoMessage)
	})
	t.Run("a reply to a note is not_a_question", func(t *testing.T) {
		f := newFixture(t)
		n := asked(f, mail.KindNote, mail.StateRead)
		_, err := f.svc.Reply(t.Context(), agent("boss"), mailapi.ReplyRequest{ID: n.ID, Body: "ok"})
		assertCode(t, err, mailapi.CodeNotAQuestion)
	})
	t.Run("a reply to a note addressed to someone else is no_message, not not_a_question", func(t *testing.T) {
		f := newFixture(t)
		n := f.mem.add(mail.Message{
			Kind: mail.KindNote, From: mail.Party{Kind: mail.PartyAgent, Workspace: "kid"},
			To: mail.Party{Kind: mail.PartyAgent, Workspace: "kid2"}, Body: "fyi",
		}, mail.StateRead)
		_, err := f.svc.Reply(t.Context(), agent("boss"), mailapi.ReplyRequest{ID: n.ID, Body: "ok"})
		assertCode(t, err, mailapi.CodeNoMessage)
	})
	t.Run("a reply to an expired, cancelled or past-expiry question is not_a_question", func(t *testing.T) {
		for _, state := range []mail.State{mail.StateExpired, mail.StateCancelled} {
			f := newFixture(t)
			q := asked(f, mail.KindQuestion, state)
			_, err := f.svc.Reply(t.Context(), agent("boss"), mailapi.ReplyRequest{ID: q.ID, Body: "v2"})
			assertCode(t, err, mailapi.CodeNotAQuestion)
		}
		f := newFixture(t)
		q := asked(f, mail.KindQuestion, mail.StateRead)
		past := testNow.Add(-time.Second)
		f.mem.entries[0].ExpiresAt = &past
		_, err := f.svc.Reply(t.Context(), agent("boss"), mailapi.ReplyRequest{ID: q.ID, Body: "v2"})
		assertCode(t, err, mailapi.CodeNotAQuestion)
	})
	t.Run("an answer needs text", func(t *testing.T) {
		f := newFixture(t)
		q := asked(f, mail.KindQuestion, mail.StateRead)
		_, err := f.svc.Reply(t.Context(), agent("boss"), mailapi.ReplyRequest{ID: q.ID, Body: "  "})
		assertCode(t, err, mailapi.CodeUsage)
	})
	t.Run("allow or deny on a question is not_a_question", func(t *testing.T) {
		f := newFixture(t)
		q := asked(f, mail.KindQuestion, mail.StateRead)
		_, err := f.svc.Reply(t.Context(), agent("boss"), mailapi.ReplyRequest{ID: q.ID, Body: "v2", Allow: new(true)})
		assertCode(t, err, mailapi.CodeNotAQuestion)
	})
	t.Run("an approval request needs allow or deny", func(t *testing.T) {
		f := newFixture(t)
		q := asked(f, mail.KindApprovalRequest, mail.StateRead)
		_, err := f.svc.Reply(t.Context(), agent("boss"), mailapi.ReplyRequest{ID: q.ID, Body: "fine"})
		assertCode(t, err, mailapi.CodeUsage)
	})
	t.Run("a decision carries the request id, the verdict and the trimmed message", func(t *testing.T) {
		for _, allow := range []bool{true, false} {
			f := newFixture(t)
			q := asked(f, mail.KindApprovalRequest, mail.StateRead)
			got, err := f.svc.Reply(t.Context(), agent("boss"), mailapi.ReplyRequest{ID: q.ID, Body: " not now \n", Allow: new(allow)})
			require.NoError(t, err)
			assert.Equal(t, mail.KindDecision, got.Kind)
			m := f.mem.appends[len(f.mem.appends)-1]
			require.NotNil(t, m.Decision)
			assert.Equal(t, mail.Decision{RequestID: q.ID, Allow: allow, Message: "not now"}, *m.Decision)
			assert.Equal(t, q.ID, m.ReplyTo)
		}
	})
	t.Run("a person's reply names the workspace that holds the message", func(t *testing.T) {
		person := Identity{Kind: mailapi.KindPerson}
		t.Run("without it the request is usage", func(t *testing.T) {
			f := newFixture(t)
			q := askedPerson(f, mail.KindQuestion)
			_, err := f.svc.Reply(t.Context(), person, mailapi.ReplyRequest{ID: q.ID, Body: "v2"})
			assertCode(t, err, mailapi.CodeUsage)
		})
		t.Run("an unknown workspace is workspace_not_found", func(t *testing.T) {
			f := newFixture(t)
			q := askedPerson(f, mail.KindQuestion)
			_, err := f.svc.Reply(t.Context(), person, mailapi.ReplyRequest{ID: q.ID, Body: "v2", Workspace: "nobody"})
			assertCode(t, err, mailapi.CodeWorkspaceNotFound)
		})
		t.Run("answers a question to the person, from the person", func(t *testing.T) {
			f := newFixture(t)
			q := askedPerson(f, mail.KindQuestion)
			got, err := f.svc.Reply(t.Context(), person, mailapi.ReplyRequest{ID: q.ID, Body: "v2", Workspace: "kid"})
			require.NoError(t, err)
			assert.Equal(t, mail.KindAnswer, got.Kind)
			m := f.mem.appends[len(f.mem.appends)-1]
			assert.Equal(t, mail.Party{Kind: mail.PartyPerson}, m.From)
			assert.Equal(t, "kid", m.To.Workspace)
			assert.Equal(t, q.ID, m.ReplyTo)
			require.NotEmpty(t, f.notify.NotifyCalls())
			assert.Equal(t, "kid", f.notify.NotifyCalls()[0].Workspace)
		})
		t.Run("reads and writes the mailbox of the tree that holds the named workspace", func(t *testing.T) {
			f := newFixture(t)
			q := askedPerson(f, mail.KindQuestion)
			root, ok := f.tree.Root("kid")
			require.True(t, ok)
			require.Equal(t, "boss", root)
			f.mem.appendRoots, f.mem.queryRoots = nil, nil
			_, err := f.svc.Reply(t.Context(), person, mailapi.ReplyRequest{ID: q.ID, Body: "v2", Workspace: "kid"})
			require.NoError(t, err)
			require.NotEmpty(t, f.mem.queryRoots)
			for _, r := range f.mem.queryRoots {
				assert.Equal(t, root, r)
			}
			assert.Equal(t, []string{root}, f.mem.appendRoots)
			assert.Equal(t, root, f.mem.rootOf[f.mem.appends[len(f.mem.appends)-1].ID])
		})
		t.Run("a workspace of another tree does not find the message", func(t *testing.T) {
			f := newFixture(t)
			q := askedPerson(f, mail.KindQuestion)
			n := len(f.mem.appends)
			_, err := f.svc.Reply(t.Context(), person, mailapi.ReplyRequest{ID: q.ID, Body: "v2", Workspace: "other"})
			assertCode(t, err, mailapi.CodeNoMessage)
			assert.Len(t, f.mem.appends, n)
		})
		t.Run("decides an approval request", func(t *testing.T) {
			f := newFixture(t)
			q := askedPerson(f, mail.KindApprovalRequest)
			got, err := f.svc.Reply(t.Context(), person, mailapi.ReplyRequest{ID: q.ID, Allow: new(true), Workspace: "kid"})
			require.NoError(t, err)
			assert.Equal(t, mail.KindDecision, got.Kind)
			m := f.mem.appends[len(f.mem.appends)-1]
			require.NotNil(t, m.Decision)
			assert.True(t, m.Decision.Allow)
		})
		t.Run("a message addressed to an agent is no_message", func(t *testing.T) {
			f := newFixture(t)
			q := asked(f, mail.KindQuestion, mail.StateRead)
			_, err := f.svc.Reply(t.Context(), person, mailapi.ReplyRequest{ID: q.ID, Body: "v2", Workspace: "kid"})
			assertCode(t, err, mailapi.CodeNoMessage)
		})
		t.Run("a connection bound to an agent session is person_only", func(t *testing.T) {
			f := newFixture(t)
			q := askedPerson(f, mail.KindQuestion)
			_, err := f.svc.Reply(t.Context(), Identity{Kind: mailapi.KindPerson, Bound: true}, mailapi.ReplyRequest{ID: q.ID, Body: "v2", Workspace: "kid"})
			assertCode(t, err, mailapi.CodePersonOnly)
		})
		t.Run("the same idempotency key is the stored reply", func(t *testing.T) {
			f := newFixture(t)
			q := askedPerson(f, mail.KindQuestion)
			req := mailapi.ReplyRequest{ID: q.ID, Body: "v2", Workspace: "kid", IdempotencyKey: "p1"}
			first, err := f.svc.Reply(t.Context(), person, req)
			require.NoError(t, err)
			again, err := f.svc.Reply(t.Context(), person, req)
			require.NoError(t, err)
			assert.True(t, again.Duplicate)
			assert.Equal(t, first.ID, again.ID)
		})
	})
}

// askedPerson stores a question (or kind) from kid to the person.
// The message is in the mailbox of the root of kid's tree.
func askedPerson(f *fixture, kind mail.Kind) mail.Entry {
	return f.mem.addIn("boss", mail.Message{
		Kind: kind, From: mail.Party{Kind: mail.PartyAgent, Workspace: "kid"},
		To: mail.Party{Kind: mail.PartyPerson}, Body: "ok?",
	}, mail.StateQueued)
}
