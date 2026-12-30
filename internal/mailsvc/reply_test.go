package mailsvc

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
	"github.com/bobcob7/workspaces/internal/session"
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
		me := Identity{Kind: mailapi.KindPerson}
		t.Run("without it the request is usage", func(t *testing.T) {
			f := newFixture(t)
			q := askedPerson(f, mail.KindQuestion)
			_, err := f.svc.Reply(t.Context(), me, mailapi.ReplyRequest{ID: q.ID, Body: "v2"})
			assertCode(t, err, mailapi.CodeUsage)
		})
		t.Run("an unknown workspace is workspace_not_found", func(t *testing.T) {
			f := newFixture(t)
			q := askedPerson(f, mail.KindQuestion)
			_, err := f.svc.Reply(t.Context(), me, mailapi.ReplyRequest{ID: q.ID, Body: "v2", Workspace: "nobody"})
			assertCode(t, err, mailapi.CodeWorkspaceNotFound)
		})
		t.Run("answers a question to the person, from the person", func(t *testing.T) {
			f := newFixture(t)
			q := askedPerson(f, mail.KindQuestion)
			got, err := f.svc.Reply(t.Context(), me, mailapi.ReplyRequest{ID: q.ID, Body: "v2", Workspace: "kid"})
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
			_, err := f.svc.Reply(t.Context(), me, mailapi.ReplyRequest{ID: q.ID, Body: "v2", Workspace: "kid"})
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
			_, err := f.svc.Reply(t.Context(), me, mailapi.ReplyRequest{ID: q.ID, Body: "v2", Workspace: "other"})
			assertCode(t, err, mailapi.CodeNoMessage)
			assert.Len(t, f.mem.appends, n)
		})
		t.Run("decides an approval request", func(t *testing.T) {
			f := newFixture(t)
			q := askedPerson(f, mail.KindApprovalRequest)
			got, err := f.svc.Reply(t.Context(), me, mailapi.ReplyRequest{ID: q.ID, Allow: new(true), Workspace: "kid"})
			require.NoError(t, err)
			assert.Equal(t, mail.KindDecision, got.Kind)
			m := f.mem.appends[len(f.mem.appends)-1]
			require.NotNil(t, m.Decision)
			assert.True(t, m.Decision.Allow)
		})
		t.Run("a message addressed to an agent is no_message", func(t *testing.T) {
			f := newFixture(t)
			q := asked(f, mail.KindQuestion, mail.StateRead)
			_, err := f.svc.Reply(t.Context(), me, mailapi.ReplyRequest{ID: q.ID, Body: "v2", Workspace: "kid"})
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
			first, err := f.svc.Reply(t.Context(), me, req)
			require.NoError(t, err)
			again, err := f.svc.Reply(t.Context(), me, req)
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

// approvalAsk stores an approval request from kid to boss that carries claude's request id.
func approvalAsk(f *fixture, data string) mail.Entry {
	return f.mem.add(mail.Message{
		Kind: mail.KindApprovalRequest, From: mail.Party{Kind: mail.PartyAgent, Workspace: "kid"},
		To: mail.Party{Kind: mail.PartyAgent, Workspace: "boss"}, Body: "approve?", Data: jsontext.Value(data),
	}, mail.StateRead)
}

func TestServiceReply_approves(t *testing.T) {
	t.Run("a parent's allow approves the child's session once, in process", func(t *testing.T) {
		f := newFixture(t)
		q := approvalAsk(f, `{"tool":"Bash","request_id":"req-1"}`)
		got, err := f.svc.Reply(t.Context(), agent("boss"), mailapi.ReplyRequest{ID: q.ID, Body: " ok ", Allow: new(true)})
		require.NoError(t, err)
		assert.Empty(t, got.Warnings)
		calls := f.appr.ApproveCalls()
		require.Len(t, calls, 1)
		assert.Equal(t, "kid", calls[0].Workspace)
		assert.Equal(t, session.Decision{RequestID: "req-1", Allow: true, Message: "ok", By: "parent:boss"}, calls[0].D)
	})
	t.Run("the person decides a child's request to its parent, at once", func(t *testing.T) {
		for _, allow := range []bool{true, false} {
			f := newFixture(t)
			q := approvalAsk(f, `{"tool":"Bash","request_id":"req-1"}`)
			_, err := f.svc.Reply(t.Context(), Identity{Kind: mailapi.KindPerson}, mailapi.ReplyRequest{Workspace: "kid", ID: q.ID, Allow: &allow})
			require.NoError(t, err)
			m := f.mem.appends[len(f.mem.appends)-1]
			assert.Equal(t, mail.KindDecision, m.Kind)
			assert.Equal(t, mail.PartyPerson, m.From.Kind)
			calls := f.appr.ApproveCalls()
			require.Len(t, calls, 1)
			assert.Equal(t, "kid", calls[0].Workspace)
			assert.Equal(t, session.Decision{RequestID: "req-1", Allow: allow}, calls[0].D, "an empty By is the person")
		}
	})
	t.Run("nobody but the parent and the person decides a request", func(t *testing.T) {
		f := newFixture(t)
		q := approvalAsk(f, `{"request_id":"req-1"}`)
		for _, ws := range []string{"kid", "kid2", "grand"} {
			_, err := f.svc.Reply(t.Context(), agent(ws), mailapi.ReplyRequest{ID: q.ID, Allow: new(true)})
			assertCode(t, err, mailapi.CodeNoMessage)
		}
		assert.Empty(t, f.appr.ApproveCalls())
	})
	t.Run("nobody allows a request whose input was cut, and it may still be denied", func(t *testing.T) {
		for name, c := range map[string]struct {
			by        Identity
			workspace string
		}{"the parent": {by: agent("boss")}, "the person": {by: Identity{Kind: mailapi.KindPerson}, workspace: "kid"}} {
			f := newFixture(t)
			q := approvalAsk(f, `{"tool":"Bash","input":"echo","input_truncated":true,"request_id":"req-1"}`)
			before := len(f.mem.appends)
			_, err := f.svc.Reply(t.Context(), c.by, mailapi.ReplyRequest{Workspace: c.workspace, ID: q.ID, Allow: new(true)})
			assertCode(t, err, mailapi.CodeUsage)
			require.ErrorContains(t, err, "deny", name)
			assert.Len(t, f.mem.appends, before, "nothing is stored: %s", name)
			assert.Empty(t, f.appr.ApproveCalls(), name)
			_, err = f.svc.Reply(t.Context(), c.by, mailapi.ReplyRequest{Workspace: c.workspace, ID: q.ID, Allow: new(false)})
			require.NoError(t, err, name)
			require.Len(t, f.appr.ApproveCalls(), 1, name)
			assert.False(t, f.appr.ApproveCalls()[0].D.Allow, name)
		}
	})
	t.Run("nobody allows a request whose data can't be read", func(t *testing.T) {
		for name, data := range map[string]string{
			"cut off":                  `{"input":"echo"`,
			"not an object":            `"echo"`,
			"a mark that is no bool":   `{"input_truncated":"yes"}`,
			"a repeated truncated key": `{"input_truncated":true,"input_truncated":false}`,
		} {
			f := newFixture(t)
			q := approvalAsk(f, data)
			before := len(f.mem.appends)
			_, err := f.svc.Reply(t.Context(), agent("boss"), mailapi.ReplyRequest{ID: q.ID, Allow: new(true)})
			assertCode(t, err, mailapi.CodeUsage)
			assert.Len(t, f.mem.appends, before, "nothing is stored: %s", name)
			assert.Empty(t, f.appr.ApproveCalls(), name)
		}
	})
	t.Run("the person decides only a request that went up the tree on this machine", func(t *testing.T) {
		remote := mail.Party{Kind: mail.PartyAgent, Workspace: "kid", Environment: "linux-server"}
		for name, ends := range map[string]struct{ from, to mail.Party }{
			"a child on another environment":  {remote, agentParty("boss")},
			"a parent on another environment": {agentParty("kid"), mail.Party{Kind: mail.PartyAgent, Workspace: "boss", Environment: "linux-server"}},
			"one that went down the tree":     {agentParty("boss"), agentParty("kid")},
			"one between siblings":            {agentParty("kid"), agentParty("kid2")},
		} {
			f := newFixture(t)
			q := f.mem.add(mail.Message{Kind: mail.KindApprovalRequest, From: ends.from, To: ends.to, Data: jsontext.Value(`{"request_id":"req-1"}`)}, mail.StateRead)
			before := len(f.mem.appends)
			_, err := f.svc.Reply(t.Context(), Identity{Kind: mailapi.KindPerson}, mailapi.ReplyRequest{Workspace: "kid", ID: q.ID, Allow: new(true)})
			assertCode(t, err, mailapi.CodeNoMessage)
			assert.Len(t, f.mem.appends, before, name)
			assert.Empty(t, f.appr.ApproveCalls(), name)
		}
	})
	t.Run("a deny is handed over as a deny", func(t *testing.T) {
		f := newFixture(t)
		q := approvalAsk(f, `{"request_id":"req-2"}`)
		_, err := f.svc.Reply(t.Context(), agent("boss"), mailapi.ReplyRequest{ID: q.ID, Allow: new(false)})
		require.NoError(t, err)
		require.Len(t, f.appr.ApproveCalls(), 1)
		assert.False(t, f.appr.ApproveCalls()[0].D.Allow)
	})
	t.Run("a repeat with the same key does not approve again", func(t *testing.T) {
		f := newFixture(t)
		q := approvalAsk(f, `{"request_id":"req-1"}`)
		req := mailapi.ReplyRequest{ID: q.ID, Allow: new(true), IdempotencyKey: "k1"}
		_, err := f.svc.Reply(t.Context(), agent("boss"), req)
		require.NoError(t, err)
		again, err := f.svc.Reply(t.Context(), agent("boss"), req)
		require.NoError(t, err)
		assert.True(t, again.Duplicate)
		assert.Len(t, f.appr.ApproveCalls(), 1)
	})
	t.Run("a decision the store reports as already stored does not approve again", func(t *testing.T) {
		f := newFixture(t)
		q := approvalAsk(f, `{"request_id":"req-1"}`)
		f.store.AppendFunc = func(ctx context.Context, root string, m mail.Message) (mail.Message, error) {
			got, err := f.mem.append(ctx, root, m)
			if err != nil {
				return got, err
			}
			return got, mail.ErrDuplicate
		}
		got, err := f.svc.Reply(t.Context(), agent("boss"), mailapi.ReplyRequest{ID: q.ID, Allow: new(true)})
		require.NoError(t, err)
		assert.True(t, got.Duplicate)
		assert.Empty(t, f.appr.ApproveCalls())
	})
	t.Run("a request without claude's request id, and an answer to a question, approve nothing", func(t *testing.T) {
		f := newFixture(t)
		q := approvalAsk(f, `{"tool":"Bash"}`)
		_, err := f.svc.Reply(t.Context(), agent("boss"), mailapi.ReplyRequest{ID: q.ID, Allow: new(true)})
		require.NoError(t, err)
		qq := asked(f, mail.KindQuestion, mail.StateRead)
		_, err = f.svc.Reply(t.Context(), agent("boss"), mailapi.ReplyRequest{ID: qq.ID, Body: "v2"})
		require.NoError(t, err)
		assert.Empty(t, f.appr.ApproveCalls())
	})
	t.Run("a child on another environment is not approved from here", func(t *testing.T) {
		f := newFixture(t)
		q := f.mem.add(mail.Message{
			Kind: mail.KindApprovalRequest, From: mail.Party{Kind: mail.PartyAgent, Workspace: "kid", Environment: "box"},
			To: mail.Party{Kind: mail.PartyAgent, Workspace: "boss"}, Body: "approve?", Data: jsontext.Value(`{"request_id":"req-1"}`),
		}, mail.StateRead)
		_, err := f.svc.Reply(t.Context(), agent("boss"), mailapi.ReplyRequest{ID: q.ID, Allow: new(true)})
		require.NoError(t, err)
		assert.Empty(t, f.appr.ApproveCalls())
	})
	t.Run("a request that is no longer pending is a warning, and the decision stays stored", func(t *testing.T) {
		for _, gone := range []error{session.ErrNoApproval, session.ErrNoSession, session.ErrNotRunning} {
			f := newFixture(t)
			f.appr.ApproveFunc = func(context.Context, string, session.Decision) error { return gone }
			q := approvalAsk(f, `{"request_id":"req-1"}`)
			got, err := f.svc.Reply(t.Context(), agent("boss"), mailapi.ReplyRequest{ID: q.ID, Allow: new(true)})
			require.NoError(t, err)
			require.Len(t, got.Warnings, 1)
			assert.Contains(t, got.Warnings[0], "kid is no longer waiting on this request")
			assert.Equal(t, mail.KindDecision, f.mem.appends[len(f.mem.appends)-1].Kind)
		}
	})
	t.Run("any other failure is a warning that names it", func(t *testing.T) {
		f := newFixture(t)
		f.appr.ApproveFunc = func(context.Context, string, session.Decision) error { return errors.New("boom") }
		q := approvalAsk(f, `{"request_id":"req-1"}`)
		got, err := f.svc.Reply(t.Context(), agent("boss"), mailapi.ReplyRequest{ID: q.ID, Allow: new(true)})
		require.NoError(t, err)
		require.Len(t, got.Warnings, 1)
		assert.Contains(t, got.Warnings[0], "the decision is stored but kid could not be told: boom")
	})
	t.Run("a service with no approver only stores the decision", func(t *testing.T) {
		f := newFixture(t)
		svc := New(f.store, f.tree, f.notify, func() time.Time { return testNow })
		q := approvalAsk(f, `{"request_id":"req-1"}`)
		got, err := svc.Reply(t.Context(), agent("boss"), mailapi.ReplyRequest{ID: q.ID, Allow: new(true)})
		require.NoError(t, err)
		assert.Equal(t, mail.KindDecision, got.Kind)
	})
}

func TestService_lateForPerson(t *testing.T) {
	f := newFixture(t)
	party := func(ws string) mail.Party { return mail.Party{Kind: mail.PartyAgent, Workspace: ws} }
	q := func(from, to string, kind mail.Kind) *mail.Entry {
		return &mail.Entry{Kind: kind, From: party(from), To: party(to), CreatedAt: testNow}
	}
	late := testNow.Add(personAfter)
	assert.True(t, f.svc.lateForPerson(q("kid", "boss", mail.KindQuestion), late))
	assert.True(t, f.svc.lateForPerson(q("grand", "boss", mail.KindQuestion), late))
	assert.False(t, f.svc.lateForPerson(q("kid", "boss", mail.KindQuestion), late.Add(-time.Nanosecond)))
	assert.False(t, f.svc.lateForPerson(q("boss", "kid", mail.KindQuestion), late), "a question down the tree")
	assert.False(t, f.svc.lateForPerson(q("kid", "boss", mail.KindApprovalRequest), late))
	remote := q("kid", "boss", mail.KindQuestion)
	remote.To.Environment = "box"
	assert.False(t, f.svc.lateForPerson(remote, late))
}

func TestService_Reply_lateQuestionIsNotAnyAgents(t *testing.T) {
	f := newFeedFixture(t)
	q := f.childAsks()
	f.now = testNow.Add(time.Hour)
	for _, other := range []string{"kid2", "cousin", "grand"} {
		_, err := f.svc.Reply(t.Context(), agent(other), mailapi.ReplyRequest{ID: q.ID, Body: "v2"})
		assertCode(t, err, mailapi.CodeNoMessage)
	}
	assert.Len(t, f.mem.appends, 1)
}
