package cli

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/environment"
	"github.com/bobcob7/workspaces/internal/envproto"
	"github.com/bobcob7/workspaces/internal/envscope"
	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// downMessage is a message from controller workspace ctl to target, as the controller sends it.
func downMessage(t *testing.T, id, from, to string) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(map[string]any{
		"id":   id,
		"from": map[string]any{"kind": "agent", "workspace": from, "environment": ""},
		"to":   map[string]any{"kind": "agent", "workspace": to, "environment": "linux"},
		"kind": "instruction", "body": "go", "v": 1,
	})
	require.NoError(t, err)
	return raw
}

// newMailAppendOps is the operations of an agent whose tree (root boss) was granted by controller workspace ctl.
func newMailAppendOps(t *testing.T, parent *envscope.Parent) (*agentOperations, *mockedApp) {
	t.Helper()
	e := newMailApp(t)
	if parent != nil {
		scope, err := envscope.New(linuxRef, nil)
		require.NoError(t, err)
		require.NoError(t, envscope.Write(e.app.paths.State, mailRoot, envscope.FileFor(scope, "granted", parent, time.Now())))
	}
	return &agentOperations{app: e.app, name: linuxRef.Name, self: linuxRef}, e
}

func TestAgentOperations_mailAppend(t *testing.T) {
	granted := &envscope.Parent{Environment: envscope.Local, Workspace: "ctl"}
	appendArgs := func(root string, msg json.RawMessage) *envproto.MailAppendArgs {
		return &envproto.MailAppendArgs{Root: root, Message: msg}
	}
	t.Run("appends a message from the tree's granting parent to a workspace below it", func(t *testing.T) {
		o, e := newMailAppendOps(t, granted)
		out, err := o.mailAppend(t.Context(), appendArgs("a1", downMessage(t, "m-ctl1", "ctl", "a1")))
		require.NoError(t, err)
		var res envproto.MailResult
		require.NoError(t, json.Unmarshal(out, &res))
		assert.Equal(t, envproto.MailResult{ID: "m-ctl1"}, res)
		stored := storedAll(t, e)
		require.Len(t, stored, 1)
		assert.Equal(t, mail.StateQueued, stored[0].State)
		assert.Equal(t, mail.Party{Kind: mail.PartyAgent, Workspace: "ctl", Environment: envscope.Local}, stored[0].From)
		assert.Equal(t, mail.Party{Kind: mail.PartyAgent, Workspace: "a1"}, stored[0].To)
	})
	t.Run("a repeated id is a duplicate and adds nothing", func(t *testing.T) {
		o, e := newMailAppendOps(t, granted)
		_, err := o.mailAppend(t.Context(), appendArgs("a1", downMessage(t, "m-ctl1", "ctl", "a1")))
		require.NoError(t, err)
		out, err := o.mailAppend(t.Context(), appendArgs("a1", downMessage(t, "m-ctl1", "ctl", "a1")))
		require.NoError(t, err)
		var res envproto.MailResult
		require.NoError(t, json.Unmarshal(out, &res))
		assert.True(t, res.Duplicate)
		assert.Len(t, storedAll(t, e), 1)
	})
	t.Run("refuses a sender that is not the parent that granted the tree", func(t *testing.T) {
		o, e := newMailAppendOps(t, granted)
		_, err := o.mailAppend(t.Context(), appendArgs("a1", downMessage(t, "m-x", "stranger", "a1")))
		assertReplyCode(t, err, "not_in_tree")
		assert.Empty(t, storedAll(t, e))
	})
	t.Run("refuses a tree nobody granted", func(t *testing.T) {
		o, e := newMailAppendOps(t, nil)
		_, err := o.mailAppend(t.Context(), appendArgs("a1", downMessage(t, "m-x", "ctl", "a1")))
		assertReplyCode(t, err, "not_in_tree")
		assert.Empty(t, storedAll(t, e))
	})
	t.Run("refuses a workspace this environment does not have", func(t *testing.T) {
		o, _ := newMailAppendOps(t, granted)
		_, err := o.mailAppend(t.Context(), appendArgs("ghost", downMessage(t, "m-x", "ctl", "ghost")))
		assertReplyCode(t, err, "workspace_not_found")
	})
	t.Run("refuses a root that is not in the target's own chain", func(t *testing.T) {
		o, e := newMailAppendOps(t, granted)
		_, err := o.mailAppend(t.Context(), appendArgs("other", downMessage(t, "m-x", "ctl", "a1")))
		assertReplyCode(t, err, "not_in_tree")
		assert.Empty(t, storedAll(t, e))
	})
	t.Run("refuses a message from a person or one that does not decode", func(t *testing.T) {
		o, _ := newMailAppendOps(t, granted)
		_, err := o.mailAppend(t.Context(), appendArgs("a1", json.RawMessage(`{"from":{"kind":"person"},"to":{"kind":"agent","workspace":"a1"}}`)))
		assertReplyCode(t, err, "usage")
		_, err = o.mailAppend(t.Context(), appendArgs("a1", json.RawMessage(`{"from":3}`)))
		assertReplyCode(t, err, "usage")
	})
}

// remoteTree makes e the machine of environment linux: one tree, root rroot
// with child rkid, which the controller's workspace plan granted; the app runs inside rkid.
func remoteTree(t *testing.T, e *mockedApp) {
	t.Helper()
	tree := []workspace.Workspace{{ID: "rroot", Path: "/cfg/workspaces/rroot"}, {ID: "rkid", Path: "/cfg/workspaces/rkid", Parent: "rroot"}}
	e.store.ListFunc = func() ([]workspace.Workspace, error) { return tree, nil }
	e.store.FindFunc = func(arg string) (workspace.Workspace, error) {
		for i := range tree {
			if tree[i].ID == arg {
				return tree[i], nil
			}
		}
		return workspace.Workspace{}, workspace.ErrNotFound
	}
	e.store.ContainingFunc = func(string) (workspace.Workspace, error) { return tree[1], nil }
	e.app.getwd = func() (string, error) { return "/cfg/workspaces/rkid/repo", nil }
	// The test app reports itself as the local machine, so the file is written for it.
	scope, err := envscope.New(localRef(), nil)
	require.NoError(t, err)
	require.NoError(t, envscope.Write(e.app.paths.State, "rroot", envscope.FileFor(scope, "granted", &envscope.Parent{Environment: envscope.Local, Workspace: "plan"}, time.Now())))
}

func TestMail_roundTripBetweenControllerAndAgent(t *testing.T) {
	ctl := newMailApp(t)
	writeCallerScope(t, ctl.app.paths.State, linuxRef)
	agent := newMailApp(t)
	remoteTree(t, agent)
	ops := &agentOperations{app: agent.app, name: linuxRef.Name, self: localRef()}
	controller := localMail{app: ctl.app}

	rkid := envproto.ScopeChild{Environment: linuxRef.Name, Workspace: "rkid", Parent: "plan", Entry: json.RawMessage(`{"id":"rkid","path":"/remote/rkid","hidden":false,"parent":"plan","repos":[],"session":null}`)}
	serveChildHost(t, ctl, []envproto.ScopeChild{rkid}, func(op string, args envproto.ScopeChildArgs) envproto.Reply {
		if op != "mail" {
			return envproto.Reply{Error: &envproto.ReplyError{Code: "usage", Message: "unexpected " + op}}
		}
		out, err := ops.mailAppend(t.Context(), &envproto.MailAppendArgs{Root: args.Root, Message: args.Message})
		if err != nil {
			return envproto.Reply{Error: replyError(err).(*envproto.ReplyError)} //nolint:errorlint // replyError returns the ReplyError itself
		}
		return envproto.Reply{OK: true, Result: out}
	})
	serveDaemonWith(t, agent.app, &childHost{answer: func(op string, raw json.RawMessage) envproto.Reply {
		var args envproto.ScopeMailArgs
		if op != "mail" || json.Unmarshal(raw, &args) != nil {
			return envproto.Reply{Error: &envproto.ReplyError{Code: "usage", Message: "unexpected " + op}}
		}
		res, err := controller.Append(t.Context(), "plan", linuxRef.Name, args.Message)
		if err != nil {
			return envproto.Reply{Error: &envproto.ReplyError{Code: "internal", Message: err.Error()}}
		}
		return scopeOK(t, res)
	}})

	t.Run("a message down lands in the agent's log from the controller's workspace", func(t *testing.T) {
		code, out := runMail(t, ctl, "send", "rkid", "start now")
		require.Equal(t, exitOK, code, ctl.stderr.String())
		assert.Equal(t, "written", out["state"])
		got, err := agent.app.mail.Query(t.Context(), "rroot", mail.Query{})
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, "start now", got[0].Body)
		assert.Equal(t, mail.Party{Kind: mail.PartyAgent, Workspace: "plan", Environment: envscope.Local}, got[0].From)
		assert.Equal(t, "rkid", got[0].To.Workspace)
		assert.Equal(t, mail.StateQueued, got[0].State)
	})
	t.Run("a message up lands in the controller's log from the agent's workspace", func(t *testing.T) {
		code, out := runMail(t, agent, "send", "plan", "all done")
		require.Equal(t, exitOK, code, agent.stderr.String())
		assert.Equal(t, "written", out["state"])
		var found *mail.Entry
		for _, e := range storedAll(t, ctl) {
			if e.Body == "all done" {
				found = &e
			}
		}
		require.NotNil(t, found)
		assert.Equal(t, mail.Party{Kind: mail.PartyAgent, Workspace: "rkid", Environment: linuxRef.Name}, found.From)
		assert.Equal(t, mail.Party{Kind: mail.PartyAgent, Workspace: "plan"}, found.To)
		assert.Equal(t, mail.StateQueued, found.State)
	})
	t.Run("a message to a workspace outside the caller's tree is refused on the sending side", func(t *testing.T) {
		code, _ := runMail(t, agent, "send", "boss", "hello")
		assert.Equal(t, exitRefused, code)
		assert.Equal(t, "not_in_tree", mailErrCode(t, agent))
	})
}

func TestLocalMail(t *testing.T) {
	t.Run("ancestors of a workspace, and no such workspace", func(t *testing.T) {
		e := newMailApp(t)
		got, err := localMail{app: e.app}.Ancestors("a1")
		require.NoError(t, err)
		assert.Equal(t, []string{"a", "plan", "boss"}, got)
		_, err = localMail{app: e.app}.Ancestors("ghost")
		require.ErrorIs(t, err, environment.ErrWorkspaceNotFound)
	})
	t.Run("refuses a message addressed to another workspace than the one named", func(t *testing.T) {
		e := newMailApp(t)
		_, err := localMail{app: e.app}.Append(t.Context(), "plan", "linux", downMessage(t, "m-1", "rkid", "b"))
		require.ErrorIs(t, err, environment.ErrWorkspaceNotFound)
		assert.Empty(t, storedAll(t, e))
	})
	t.Run("outbox lists queued messages to environments and sent marks them written", func(t *testing.T) {
		e := newMailApp(t)
		writeCallerScope(t, e.app.paths.State, linuxRef)
		serveChildHost(t, e, []envproto.ScopeChild{remoteHelperChild(t)}, mailAppendAnswer(t, &envproto.ReplyError{Code: "environment_outdated", Message: "old"}))
		code, _ := runMail(t, e, "send", "helper", "hi")
		require.Equal(t, exitOK, code, e.stderr.String())
		lm := localMail{app: e.app}
		out, err := lm.Outbox(t.Context(), 5)
		require.NoError(t, err)
		require.Len(t, out, 1)
		assert.Equal(t, "plan", out[0].Sender)
		assert.Equal(t, "helper", out[0].To)
		assert.Equal(t, linuxRef.Name, out[0].Environment)
		assert.Equal(t, mailRoot, out[0].Root)
		require.NoError(t, lm.Sent(t.Context(), out[0].Root, out[0].ID, linuxRef.Name))
		out, err = lm.Outbox(t.Context(), 5)
		require.NoError(t, err)
		assert.Empty(t, out)
	})
}
