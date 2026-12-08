package cli

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/envproto"
	"github.com/bobcob7/workspaces/internal/envscope"
	"github.com/bobcob7/workspaces/internal/mail"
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
