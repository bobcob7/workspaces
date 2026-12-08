package cli

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/config"
	"github.com/bobcob7/workspaces/internal/envproto"
	"github.com/bobcob7/workspaces/internal/envscope"
	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// mailChildCalls are the scope.child mail calls a host got, oldest first.
func mailChildCalls(t *testing.T, host *childHost) []envproto.ScopeChildArgs {
	t.Helper()
	var out []envproto.ScopeChildArgs
	for _, c := range host.Calls() {
		if c.op != "child" {
			continue
		}
		var args envproto.ScopeChildArgs
		require.NoError(t, json.Unmarshal(c.args, &args))
		if args.Op == "mail" {
			out = append(out, args)
		}
	}
	return out
}

// mailAppendAnswer answers a mail child call with a stored message, or err when it is not nil.
func mailAppendAnswer(t *testing.T, fail *envproto.ReplyError) func(string, envproto.ScopeChildArgs) envproto.Reply {
	t.Helper()
	return func(op string, args envproto.ScopeChildArgs) envproto.Reply {
		if op != "mail" {
			return envproto.Reply{Error: &envproto.ReplyError{Code: "usage", Message: "unexpected " + op}}
		}
		if fail != nil {
			return envproto.Reply{Error: fail}
		}
		var m struct {
			ID string `json:"id"`
		}
		require.NoError(t, json.Unmarshal(args.Message, &m))
		return scopeOK(t, envproto.MailResult{ID: m.ID})
	}
}

func newRemoteMailApp(t *testing.T, fail *envproto.ReplyError) (*mockedApp, *childHost) {
	t.Helper()
	e := newMailApp(t)
	writeCallerScope(t, e.app.paths.State, linuxRef)
	host := serveChildHost(t, e, []envproto.ScopeChild{remoteHelperChild(t)}, mailAppendAnswer(t, fail))
	return e, host
}

func TestApp_machineSend_remote(t *testing.T) {
	t.Run("a message to a remote child is pushed with mail.append and the mirror is written", func(t *testing.T) {
		e, host := newRemoteMailApp(t, nil)
		code, out := runMail(t, e, "send", "helper", "do the thing")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, "written", out["state"])
		calls := mailChildCalls(t, host)
		require.Len(t, calls, 1)
		assert.Equal(t, "helper", calls[0].Child)
		assert.Equal(t, "plan", calls[0].Parent)
		assert.Equal(t, "helper", calls[0].Root)
		var sent mail.Message
		require.NoError(t, json.Unmarshal(calls[0].Message, &sent))
		assert.Equal(t, "plan", sent.From.Workspace)
		assert.Equal(t, "helper", sent.To.Workspace)
		assert.Equal(t, "do the thing", sent.Body)
		assert.NotEmpty(t, sent.ID)
		assert.Equal(t, mail.StateWritten, storedAll(t, e)[0].State)
	})
	t.Run("an environment that is too old leaves the message queued with a warning", func(t *testing.T) {
		e, host := newRemoteMailApp(t, &envproto.ReplyError{Code: "environment_outdated", Message: "linux speaks protocol 5"})
		code, out := runMail(t, e, "send", "helper", "hello")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, "queued", out["state"])
		warnings, ok := out["warnings"].([]any)
		require.True(t, ok)
		require.Len(t, warnings, 1)
		assert.Contains(t, warnings[0], "queued")
		assert.Contains(t, warnings[0], "linux")
		assert.Len(t, mailChildCalls(t, host), 1)
	})
	t.Run("a repeated send with the same key does not push a message that already went", func(t *testing.T) {
		e, host := newRemoteMailApp(t, nil)
		code, _ := runMail(t, e, "send", "helper", "once", "--idempotency-key", "k1")
		require.Equal(t, exitOK, code, e.stderr.String())
		code, out := runMail(t, e, "send", "helper", "once", "--idempotency-key", "k1")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, true, out["duplicate"])
		assert.Equal(t, "written", out["state"])
		assert.Len(t, mailChildCalls(t, host), 1)
	})
	t.Run("a message to a workspace outside the caller's tree is refused and sends nothing", func(t *testing.T) {
		e, host := newRemoteMailApp(t, nil)
		code, _ := runMail(t, e, "send", "other", "hello")
		require.Equal(t, exitRefused, code)
		assert.Equal(t, "not_in_tree", mailErrCode(t, e))
		assert.Empty(t, mailChildCalls(t, host))
	})
	t.Run("each later call retries queued messages, at most 5", func(t *testing.T) {
		e, host := newRemoteMailApp(t, &envproto.ReplyError{Code: "environment_outdated", Message: "old"})
		for range 7 {
			code, _ := runMail(t, e, "send", "helper", "again")
			require.Equal(t, exitOK, code, e.stderr.String())
		}
		before := len(mailChildCalls(t, host))
		host.answer = func(op string, raw json.RawMessage) envproto.Reply {
			if op == "children" {
				return scopeOK(t, envproto.ScopeChildrenResult{Children: []envproto.ScopeChild{remoteHelperChild(t)}})
			}
			var args envproto.ScopeChildArgs
			require.NoError(t, json.Unmarshal(raw, &args))
			return mailAppendAnswer(t, nil)(args.Op, args)
		}
		code, _ := runMail(t, e, "inbox")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, 5, len(mailChildCalls(t, host))-before)
		written := 0
		for _, entry := range storedAll(t, e) {
			if entry.State == mail.StateWritten {
				written++
			}
		}
		assert.Equal(t, 5, written)
	})
}

func TestApp_machineSend_remoteParent(t *testing.T) {
	grant := func(t *testing.T, e *mockedApp) {
		t.Helper()
		scope, err := envscope.New(localRef(), nil)
		require.NoError(t, err)
		require.NoError(t, envscope.Write(e.app.paths.State, mailRoot, envscope.FileFor(scope, "granted", &envscope.Parent{Environment: envscope.Local, Workspace: "ctl"}, testNow())))
	}
	mailHost := func(t *testing.T, e *mockedApp, fail *envproto.ReplyError) *childHost {
		t.Helper()
		host := &childHost{answer: func(op string, _ json.RawMessage) envproto.Reply {
			if op != "mail" || fail != nil {
				if fail == nil {
					fail = &envproto.ReplyError{Code: "usage", Message: "unexpected " + op}
				}
				return envproto.Reply{Error: fail}
			}
			return scopeOK(t, envproto.MailResult{ID: "m-up"})
		}}
		serveDaemonWith(t, e.app, host)
		return host
	}
	upCalls := func(host *childHost) []envproto.ScopeMailArgs {
		var out []envproto.ScopeMailArgs
		for _, c := range host.Calls() {
			if c.op == "mail" {
				var args envproto.ScopeMailArgs
				require.NoError(t, json.Unmarshal(c.args, &args))
				out = append(out, args)
			}
		}
		return out
	}
	t.Run("a message to the workspace that granted the tree goes up with scope.mail", func(t *testing.T) {
		e := newMailApp(t)
		grant(t, e)
		host := mailHost(t, e, nil)
		code, out := runMail(t, e, "send", "ctl", "done")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, "written", out["state"])
		calls := upCalls(host)
		require.Len(t, calls, 1)
		require.NotNil(t, calls[0].Workspace)
		assert.Equal(t, "plan", *calls[0].Workspace)
		var sent mail.Message
		require.NoError(t, json.Unmarshal(calls[0].Message, &sent))
		assert.Equal(t, "ctl", sent.To.Workspace)
		assert.Equal(t, "plan", sent.From.Workspace)
	})
	t.Run("a tree nobody granted has no such parent", func(t *testing.T) {
		e := newMailApp(t)
		code, _ := runMail(t, e, "send", "ctl", "done")
		assert.Equal(t, exitRefused, code)
		assert.Equal(t, "not_in_tree", mailErrCode(t, e))
	})
	t.Run("an unreachable controller leaves the message queued with a warning", func(t *testing.T) {
		e := newMailApp(t)
		grant(t, e)
		mailHost(t, e, &envproto.ReplyError{Code: "environment_outdated", Message: "protocol 5"})
		code, out := runMail(t, e, "send", "ctl", "done")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, "queued", out["state"])
		assert.NotEmpty(t, out["warnings"])
	})
}

func TestApp_retryQueuedMail(t *testing.T) {
	// queue sends n messages to the remote helper while its environment is too old to take them.
	queue := func(t *testing.T, n int) (*mockedApp, *childHost) {
		t.Helper()
		e, host := newRemoteMailApp(t, &envproto.ReplyError{Code: "environment_outdated", Message: "old"})
		for range n {
			code, _ := runMail(t, e, "send", "helper", "again")
			require.Equal(t, exitOK, code, e.stderr.String())
		}
		host.answer = func(op string, raw json.RawMessage) envproto.Reply {
			if op == "children" {
				return scopeOK(t, envproto.ScopeChildrenResult{Children: []envproto.ScopeChild{remoteHelperChild(t)}})
			}
			var args envproto.ScopeChildArgs
			require.NoError(t, json.Unmarshal(raw, &args))
			return mailAppendAnswer(t, nil)(args.Op, args)
		}
		return e, host
	}
	written := func(t *testing.T, e *mockedApp) int {
		t.Helper()
		n := 0
		for _, entry := range storedAll(t, e) {
			if entry.State == mail.StateWritten {
				n++
			}
		}
		return n
	}
	t.Run("pushes a queued message without any ws machine call of its sender", func(t *testing.T) {
		e, _ := queue(t, 1)
		e.app.retryQueuedMail(t.Context())
		assert.Equal(t, 1, written(t, e))
	})
	t.Run("pushes at most 5 per pass", func(t *testing.T) {
		e, host := queue(t, 8)
		before := len(mailChildCalls(t, host))
		e.app.retryQueuedMail(t.Context())
		assert.Equal(t, 5, len(mailChildCalls(t, host))-before)
		assert.Equal(t, 5, written(t, e))
	})
	t.Run("pushes a message going up to the parent elsewhere", func(t *testing.T) {
		e := newMailApp(t)
		scope, err := envscope.New(localRef(), nil)
		require.NoError(t, err)
		require.NoError(t, envscope.Write(e.app.paths.State, mailRoot, envscope.FileFor(scope, "granted", &envscope.Parent{Environment: envscope.Local, Workspace: "ctl"}, testNow())))
		host := &childHost{answer: func(string, json.RawMessage) envproto.Reply {
			return envproto.Reply{Error: &envproto.ReplyError{Code: "environment_outdated", Message: "old"}}
		}}
		serveDaemonWith(t, e.app, host)
		code, out := runMail(t, e, "send", "ctl", "done")
		require.Equal(t, exitOK, code, e.stderr.String())
		require.Equal(t, "queued", out["state"])
		host.answer = func(string, json.RawMessage) envproto.Reply { return scopeOK(t, envproto.MailResult{ID: "m-up"}) }
		e.app.retryQueuedMail(t.Context())
		assert.Equal(t, 1, written(t, e))
	})
}

func TestAgentLoops_Tick_retriesMail(t *testing.T) {
	e := newTickEnv(t)
	store := mail.NewFileStore(t.TempDir(), nil)
	prev := e.app.newStores
	e.app.newStores = func(p config.Paths, c config.Config) stores {
		st := prev(p, c)
		st.mail = store
		return st
	}
	e.store.ListFunc = func() ([]workspace.Workspace, error) { return []workspace.Workspace{{ID: "plan"}}, nil }
	_, err := store.Append(t.Context(), "plan", mail.Message{
		ID: "m-up", Kind: mail.KindNote, Body: "done",
		From: mail.Party{Kind: mail.PartyAgent, Workspace: "plan"},
		To:   mail.Party{Kind: mail.PartyAgent, Workspace: "ctl", Environment: "linux"},
	})
	require.NoError(t, err)
	_, err = agentLoops{newApp: e.writersApp, root: "/cfg"}.Tick(t.Context())
	require.NoError(t, err)
	assert.NotEmpty(t, e.app.warned)
}
