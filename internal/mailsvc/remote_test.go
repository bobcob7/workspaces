package mailsvc

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
)

func remoteMsg(t *testing.T, m *mail.Message) jsontext.Value {
	t.Helper()
	raw, err := json.Marshal(m)
	require.NoError(t, err)
	return raw
}

func downMsg(from, to string, kind mail.Kind) *mail.Message {
	return &mail.Message{
		Kind: kind, From: mail.Party{Kind: mail.PartyAgent, Workspace: from}, To: mail.Party{Kind: mail.PartyAgent, Workspace: to},
		Body: "go",
	}
}

func remoteFixture(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t)
	f.tree.granters = map[string][2]string{"boss": {"ctl-ws", "laptop"}}
	return f
}

func TestServiceAppendRemoteDown(t *testing.T) {
	remote := Identity{Kind: mailapi.KindPerson}
	t.Run("stores a message from the granting workspace, with its environment, and notifies", func(t *testing.T) {
		f := remoteFixture(t)
		got, err := f.svc.AppendRemote(t.Context(), remote, mailapi.RemoteRequest{Root: "boss", Message: remoteMsg(t, downMsg("ctl-ws", "kid", mail.KindInstruction))})
		require.NoError(t, err)
		assert.NotEmpty(t, got.ID)
		assert.False(t, got.Duplicate)
		m := f.mem.appends[0]
		assert.Equal(t, mail.Party{Kind: mail.PartyAgent, Workspace: "ctl-ws", Environment: "laptop"}, m.From)
		assert.Empty(t, m.To.Environment)
		require.Len(t, f.notify.NotifyCalls(), 1)
		assert.Equal(t, "kid", f.notify.NotifyCalls()[0].Workspace)
	})
	t.Run("a granter recorded with no environment is refused: it would read as local", func(t *testing.T) {
		f := remoteFixture(t)
		f.tree.granters["boss"] = [2]string{"ctl-ws", ""}
		_, err := f.svc.AppendRemote(t.Context(), remote, mailapi.RemoteRequest{Root: "boss", Message: remoteMsg(t, downMsg("ctl-ws", "kid", mail.KindInstruction))})
		assertCode(t, err, mailapi.CodeNotInTree)
		assert.Empty(t, f.mem.appends)
	})
	t.Run("a sender other than the granting workspace is not in the tree", func(t *testing.T) {
		f := remoteFixture(t)
		_, err := f.svc.AppendRemote(t.Context(), remote, mailapi.RemoteRequest{Root: "boss", Message: remoteMsg(t, downMsg("somebody", "kid", mail.KindInstruction))})
		assertCode(t, err, mailapi.CodeNotInTree)
		assert.Empty(t, f.mem.appends)
	})
	t.Run("a tree that no remote workspace granted is not in the tree", func(t *testing.T) {
		f := remoteFixture(t)
		_, err := f.svc.AppendRemote(t.Context(), remote, mailapi.RemoteRequest{Root: "other", Message: remoteMsg(t, downMsg("ctl-ws", "other", mail.KindInstruction))})
		assertCode(t, err, mailapi.CodeNotInTree)
	})
	t.Run("a target outside the named root is not in the tree", func(t *testing.T) {
		f := remoteFixture(t)
		f.tree.granters["other"] = [2]string{"ctl-ws", "laptop"}
		_, err := f.svc.AppendRemote(t.Context(), remote, mailapi.RemoteRequest{Root: "boss", Message: remoteMsg(t, downMsg("ctl-ws", "other", mail.KindInstruction))})
		assertCode(t, err, mailapi.CodeNotInTree)
		assert.Empty(t, f.mem.appends)
	})
	t.Run("an unknown target is workspace_not_found", func(t *testing.T) {
		f := remoteFixture(t)
		_, err := f.svc.AppendRemote(t.Context(), remote, mailapi.RemoteRequest{Root: "boss", Message: remoteMsg(t, downMsg("ctl-ws", "ghost", mail.KindInstruction))})
		assertCode(t, err, mailapi.CodeWorkspaceNotFound)
	})
	t.Run("a workspace id that is not a plain token is usage", func(t *testing.T) {
		for _, bad := range []string{"a b", "x\"y", "<ws>", "", "a\nb"} {
			f := remoteFixture(t)
			_, err := f.svc.AppendRemote(t.Context(), remote, mailapi.RemoteRequest{Root: "boss", Message: remoteMsg(t, downMsg(bad, "kid", mail.KindInstruction))})
			assertCode(t, err, mailapi.CodeUsage)
			_, err = f.svc.AppendRemote(t.Context(), remote, mailapi.RemoteRequest{Root: "boss", Message: remoteMsg(t, downMsg("ctl-ws", bad, mail.KindInstruction))})
			assertCode(t, err, mailapi.CodeUsage)
		}
	})
	t.Run("a message that is not from one agent to another is usage", func(t *testing.T) {
		f := remoteFixture(t)
		m := downMsg("ctl-ws", "kid", mail.KindInstruction)
		m.From = mail.Party{Kind: mail.PartyPerson}
		_, err := f.svc.AppendRemote(t.Context(), remote, mailapi.RemoteRequest{Root: "boss", Message: remoteMsg(t, m)})
		assertCode(t, err, mailapi.CodeUsage)
	})
	t.Run("a connection bound to an agent session may not append", func(t *testing.T) {
		f := remoteFixture(t)
		_, err := f.svc.AppendRemote(t.Context(), Identity{Kind: mailapi.KindAgent, Workspace: "kid", Bound: true}, mailapi.RemoteRequest{Root: "boss", Message: remoteMsg(t, downMsg("ctl-ws", "kid", mail.KindInstruction))})
		assertCode(t, err, mailapi.CodeCallerMismatch)
		assert.Empty(t, f.mem.appends)
	})
	t.Run("a message that is not a message, or has an unknown field, is usage", func(t *testing.T) {
		f := remoteFixture(t)
		for _, raw := range []string{`[1]`, `"x"`, `{"kind":"instruction","nonsense":1}`} {
			_, err := f.svc.AppendRemote(t.Context(), remote, mailapi.RemoteRequest{Root: "boss", Message: jsontext.Value(raw)})
			assertCode(t, err, mailapi.CodeUsage)
		}
	})
	t.Run("a kind that cannot go down between environments is wrong_direction", func(t *testing.T) {
		for _, kind := range []mail.Kind{mail.KindResult, mail.KindApprovalRequest} {
			f := remoteFixture(t)
			_, err := f.svc.AppendRemote(t.Context(), remote, mailapi.RemoteRequest{Root: "boss", Message: remoteMsg(t, downMsg("ctl-ws", "kid", kind))})
			assertCode(t, err, mailapi.CodeWrongDirection)
		}
	})
	t.Run("a bad message id is usage", func(t *testing.T) {
		f := remoteFixture(t)
		m := downMsg("ctl-ws", "kid", mail.KindInstruction)
		m.ID = "bad id\n"
		_, err := f.svc.AppendRemote(t.Context(), remote, mailapi.RemoteRequest{Root: "boss", Message: remoteMsg(t, m)})
		assertCode(t, err, mailapi.CodeUsage)
	})
	t.Run("a retry of a stored message is a duplicate and notifies once", func(t *testing.T) {
		f := remoteFixture(t)
		m := downMsg("ctl-ws", "kid", mail.KindInstruction)
		m.ID = "m-remote-1"
		req := mailapi.RemoteRequest{Root: "boss", Message: remoteMsg(t, m)}
		first, err := f.svc.AppendRemote(t.Context(), remote, req)
		require.NoError(t, err)
		f.store.AppendFunc = func(_ context.Context, _ string, msg mail.Message) (mail.Message, error) {
			return msg, mail.ErrDuplicate
		}
		again, err := f.svc.AppendRemote(t.Context(), remote, req)
		require.NoError(t, err)
		assert.True(t, again.Duplicate)
		assert.Equal(t, first.ID, again.ID)
		assert.Len(t, f.notify.NotifyCalls(), 1)
	})
	t.Run("an answer must close an open question the remote workspace was asked", func(t *testing.T) {
		f := remoteFixture(t)
		q := f.mem.add(mail.Message{
			Kind: mail.KindQuestion, From: mail.Party{Kind: mail.PartyAgent, Workspace: "kid"},
			To: mail.Party{Kind: mail.PartyAgent, Workspace: "ctl-ws", Environment: "laptop"}, Body: "?",
		}, mail.StateRead)
		ans := downMsg("ctl-ws", "kid", mail.KindAnswer)
		ans.ReplyTo = q.ID
		_, err := f.svc.AppendRemote(t.Context(), remote, mailapi.RemoteRequest{Root: "boss", Message: remoteMsg(t, ans)})
		require.NoError(t, err)
		assert.Equal(t, q.Thread, f.mem.appends[len(f.mem.appends)-1].Thread)
		f.mem.entries[0].State, f.mem.entries[0].Answer = mail.StateAnswered, "m-9"
		_, err = f.svc.AppendRemote(t.Context(), remote, mailapi.RemoteRequest{Root: "boss", Message: remoteMsg(t, ans)})
		assertCode(t, err, mailapi.CodeAlreadyAnswered)
	})
	t.Run("an answer with no reply_to, or to an unknown message, is refused", func(t *testing.T) {
		f := remoteFixture(t)
		ans := downMsg("ctl-ws", "kid", mail.KindAnswer)
		_, err := f.svc.AppendRemote(t.Context(), remote, mailapi.RemoteRequest{Root: "boss", Message: remoteMsg(t, ans)})
		assertCode(t, err, mailapi.CodeUsage)
		ans.ReplyTo = "m-nope"
		_, err = f.svc.AppendRemote(t.Context(), remote, mailapi.RemoteRequest{Root: "boss", Message: remoteMsg(t, ans)})
		assertCode(t, err, mailapi.CodeNoMessage)
	})
	t.Run("an answer to a message between two other workspaces is usage", func(t *testing.T) {
		f := remoteFixture(t)
		q := f.mem.add(mail.Message{Kind: mail.KindQuestion, From: mail.Party{Kind: mail.PartyAgent, Workspace: "kid2"}, To: mail.Party{Kind: mail.PartyAgent, Workspace: "boss"}, Body: "?"}, mail.StateRead)
		ans := downMsg("ctl-ws", "kid", mail.KindAnswer)
		ans.ReplyTo = q.ID
		_, err := f.svc.AppendRemote(t.Context(), remote, mailapi.RemoteRequest{Root: "boss", Message: remoteMsg(t, ans)})
		assertCode(t, err, mailapi.CodeUsage)
	})
	t.Run("a decision with no decision body, or naming another request, is usage", func(t *testing.T) {
		f := remoteFixture(t)
		req := f.mem.add(mail.Message{
			Kind: mail.KindApprovalRequest, From: mail.Party{Kind: mail.PartyAgent, Workspace: "kid"},
			To: mail.Party{Kind: mail.PartyAgent, Workspace: "ctl-ws", Environment: "laptop"}, Body: "may I?",
		}, mail.StateRead)
		dec := downMsg("ctl-ws", "kid", mail.KindDecision)
		dec.ReplyTo = req.ID
		_, err := f.svc.AppendRemote(t.Context(), remote, mailapi.RemoteRequest{Root: "boss", Message: remoteMsg(t, dec)})
		assertCode(t, err, mailapi.CodeUsage)
		dec.Decision = &mail.Decision{RequestID: "m-other", Allow: true}
		_, err = f.svc.AppendRemote(t.Context(), remote, mailapi.RemoteRequest{Root: "boss", Message: remoteMsg(t, dec)})
		assertCode(t, err, mailapi.CodeUsage)
		assert.Len(t, f.mem.appends, 1)
		dec.Decision = &mail.Decision{RequestID: req.ID, Allow: true}
		_, err = f.svc.AppendRemote(t.Context(), remote, mailapi.RemoteRequest{Root: "boss", Message: remoteMsg(t, dec)})
		require.NoError(t, err)
	})
	t.Run("an allow of a request whose input was clipped is usage, a deny is stored", func(t *testing.T) {
		f := remoteFixture(t)
		req := f.mem.add(mail.Message{
			Kind: mail.KindApprovalRequest, From: mail.Party{Kind: mail.PartyAgent, Workspace: "kid"},
			To: mail.Party{Kind: mail.PartyAgent, Workspace: "ctl-ws", Environment: "laptop"}, Body: "may I?",
			Data: jsontext.Value(`{"request_id":"req-1","input_clipped":true}`),
		}, mail.StateRead)
		dec := downMsg("ctl-ws", "kid", mail.KindDecision)
		dec.ReplyTo, dec.Decision = req.ID, &mail.Decision{RequestID: req.ID, Allow: true}
		_, err := f.svc.AppendRemote(t.Context(), remote, mailapi.RemoteRequest{Root: "boss", Message: remoteMsg(t, dec)})
		assertCode(t, err, mailapi.CodeUsage)
		assert.Len(t, f.mem.appends, 1)
		dec.Decision.Allow = false
		_, err = f.svc.AppendRemote(t.Context(), remote, mailapi.RemoteRequest{Root: "boss", Message: remoteMsg(t, dec)})
		require.NoError(t, err)
	})
	t.Run("a forged thread and seq on a message with no reply_to are dropped", func(t *testing.T) {
		f := remoteFixture(t)
		m := downMsg("ctl-ws", "kid", mail.KindInstruction)
		m.Thread, m.Seq = "m-forged", 99
		got, err := f.svc.AppendRemote(t.Context(), remote, mailapi.RemoteRequest{Root: "boss", Message: remoteMsg(t, m)})
		require.NoError(t, err)
		stored := f.mem.appends[0]
		assert.Equal(t, got.ID, stored.Thread)
		assert.NotEqual(t, "m-forged", stored.Thread)
		assert.Equal(t, int64(1), stored.Seq)
		assert.Empty(t, f.store.AppendCalls()[0].M.Thread)
		assert.Zero(t, f.store.AppendCalls()[0].M.Seq)
	})
	t.Run("a to.environment on the message is cleared and the recipient is notified", func(t *testing.T) {
		f := remoteFixture(t)
		m := downMsg("ctl-ws", "kid", mail.KindInstruction)
		m.To.Environment = "elsewhere"
		_, err := f.svc.AppendRemote(t.Context(), remote, mailapi.RemoteRequest{Root: "boss", Message: remoteMsg(t, m)})
		require.NoError(t, err)
		assert.Empty(t, f.mem.appends[0].To.Environment)
		require.Len(t, f.notify.NotifyCalls(), 1)
		assert.Equal(t, "kid", f.notify.NotifyCalls()[0].Workspace)
	})
}

func TestServiceAppendRemoteUp(t *testing.T) {
	remote := Identity{Kind: mailapi.KindPerson}
	up := func(kind mail.Kind) *mail.Message { return downMsg("far-kid", "boss", kind) }
	t.Run("stores a note from a workspace on another environment", func(t *testing.T) {
		f := remoteFixture(t)
		_, err := f.svc.AppendRemote(t.Context(), remote, mailapi.RemoteRequest{Up: true, Environment: "box", Message: remoteMsg(t, up(mail.KindNote))})
		require.NoError(t, err)
		m := f.mem.appends[0]
		assert.Equal(t, mail.Party{Kind: mail.PartyAgent, Workspace: "far-kid", Environment: "box"}, m.From)
		assert.Empty(t, m.To.Environment)
		assert.Equal(t, "boss", f.notify.NotifyCalls()[0].Workspace)
	})
	t.Run("a sender that is a workspace of this machine is a forgery: caller_mismatch", func(t *testing.T) {
		for _, local := range []string{"kid", "kid2", "grand", "boss", "other"} {
			f := remoteFixture(t)
			m := up(mail.KindNote)
			m.From.Workspace = local
			_, err := f.svc.AppendRemote(t.Context(), remote, mailapi.RemoteRequest{Up: true, Environment: "box", Message: remoteMsg(t, m)})
			assertCode(t, err, mailapi.CodeCallerMismatch)
			assert.Empty(t, f.mem.appends, local)
			assert.Empty(t, f.notify.NotifyCalls(), local)
		}
	})
	t.Run("a remote workspace the ledger records is accepted only from its own environment", func(t *testing.T) {
		f := remoteFixture(t)
		f.tree.envs["far-kid"] = "box"
		f.tree.parents["far-kid"] = "boss"
		_, err := f.svc.AppendRemote(t.Context(), remote, mailapi.RemoteRequest{Up: true, Environment: "elsewhere", Message: remoteMsg(t, up(mail.KindNote))})
		assertCode(t, err, mailapi.CodeCallerMismatch)
		assert.Empty(t, f.mem.appends)
		_, err = f.svc.AppendRemote(t.Context(), remote, mailapi.RemoteRequest{Up: true, Environment: "box", Message: remoteMsg(t, up(mail.KindNote))})
		require.NoError(t, err)
	})
	t.Run("an environment that is not a plain id is usage", func(t *testing.T) {
		for _, env := range []string{"bad env", "a/b", "x\ny", strings.Repeat("e", 200)} {
			f := remoteFixture(t)
			_, err := f.svc.AppendRemote(t.Context(), remote, mailapi.RemoteRequest{Up: true, Environment: env, Message: remoteMsg(t, up(mail.KindNote))})
			assertCode(t, err, mailapi.CodeUsage)
			assert.Empty(t, f.mem.appends)
		}
	})
	t.Run("a to.environment on the message is cleared and the recipient is notified", func(t *testing.T) {
		f := remoteFixture(t)
		m := up(mail.KindNote)
		m.To.Environment = "elsewhere"
		_, err := f.svc.AppendRemote(t.Context(), remote, mailapi.RemoteRequest{Up: true, Environment: "box", Message: remoteMsg(t, m)})
		require.NoError(t, err)
		assert.Empty(t, f.mem.appends[0].To.Environment)
		require.Len(t, f.notify.NotifyCalls(), 1)
		assert.Equal(t, "boss", f.notify.NotifyCalls()[0].Workspace)
	})
	t.Run("an unknown target is workspace_not_found", func(t *testing.T) {
		f := remoteFixture(t)
		m := up(mail.KindNote)
		m.To.Workspace = "ghost"
		_, err := f.svc.AppendRemote(t.Context(), remote, mailapi.RemoteRequest{Up: true, Environment: "box", Message: remoteMsg(t, m)})
		assertCode(t, err, mailapi.CodeWorkspaceNotFound)
	})
	t.Run("an instruction or a cancel up is wrong_direction", func(t *testing.T) {
		for _, kind := range []mail.Kind{mail.KindInstruction, mail.KindCancel} {
			f := remoteFixture(t)
			_, err := f.svc.AppendRemote(t.Context(), remote, mailapi.RemoteRequest{Up: true, Environment: "box", Message: remoteMsg(t, up(kind))})
			assertCode(t, err, mailapi.CodeWrongDirection)
		}
	})
	t.Run("an up message with no environment is usage", func(t *testing.T) {
		f := remoteFixture(t)
		_, err := f.svc.AppendRemote(t.Context(), remote, mailapi.RemoteRequest{Up: true, Message: remoteMsg(t, up(mail.KindNote))})
		assertCode(t, err, mailapi.CodeUsage)
	})
}
