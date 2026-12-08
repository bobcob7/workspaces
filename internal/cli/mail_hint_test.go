package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/mail"
)

// warningsOf is the warnings in the JSON object a verb printed.
func hintWarnings(t *testing.T, out map[string]any) []string {
	t.Helper()
	raw, ok := out["warnings"].([]any)
	require.True(t, ok, "no warnings in %v", out)
	got := make([]string, 0, len(raw))
	for _, w := range raw {
		got = append(got, w.(string))
	}
	return got
}

// newHintApp is newMailApp where ws machine children can run too.
func newHintApp(t *testing.T) *mockedApp {
	t.Helper()
	e := newMailApp(t)
	withLoopData(t, e.app)
	return e
}

func TestMailHint(t *testing.T) {
	const hint = "2 unread messages (1 question from your parent, 1 note from a child); run ws machine inbox"
	unread := func(t *testing.T, e *mockedApp) {
		t.Helper()
		seed(t, e, &mail.Message{Kind: mail.KindQuestion, From: agentParty("boss"), To: agentParty("plan"), Body: "which?"})
		seed(t, e, &mail.Message{Kind: mail.KindNote, From: agentParty("a"), To: agentParty("plan"), Body: "fyi"})
	}
	t.Run("children shows the hint", func(t *testing.T) {
		e := newHintApp(t)
		unread(t, e)
		code, out := runMail(t, e, "children")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Contains(t, hintWarnings(t, out), hint)
	})
	t.Run("a verb without a mailbox of its own shows it too", func(t *testing.T) {
		e := newHintApp(t)
		unread(t, e)
		code, out := runMail(t, e, "roles")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Contains(t, hintWarnings(t, out), hint)
	})
	t.Run("inbox, send, ask and reply don't", func(t *testing.T) {
		e := newHintApp(t)
		unread(t, e)
		for _, args := range [][]string{
			{"inbox", "--no-mark-read"},
			{"send", "parent", "hello"},
			{"ask", "parent", "what?"},
		} {
			code, out := runMail(t, e, args...)
			require.Equal(t, exitOK, code, "%v: %s", args, e.stderr.String())
			for _, w := range hintWarnings(t, out) {
				assert.NotContains(t, w, "unread", "%v", args)
			}
		}
		q := seed(t, e, &mail.Message{Kind: mail.KindQuestion, From: agentParty("a"), To: agentParty("plan"), Body: "q"})
		code, out := runMail(t, e, "reply", q.ID, "yes")
		require.Equal(t, exitOK, code, e.stderr.String())
		for _, w := range hintWarnings(t, out) {
			assert.NotContains(t, w, "unread")
		}
	})
	t.Run("a read message is no hint, and no message is no hint", func(t *testing.T) {
		e := newHintApp(t)
		code, out := runMail(t, e, "children")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Empty(t, hintWarnings(t, out))
		unread(t, e)
		code, _ = runMail(t, e, "inbox")
		require.Equal(t, exitOK, code, e.stderr.String())
		code, out = runMail(t, e, "children")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Empty(t, hintWarnings(t, out))
	})
	t.Run("one message is singular, and mail to others is not counted", func(t *testing.T) {
		e := newHintApp(t)
		seed(t, e, &mail.Message{Kind: mail.KindNote, From: agentParty("a"), To: agentParty("plan"), Body: "fyi"})
		seed(t, e, &mail.Message{Kind: mail.KindNote, From: agentParty("a"), To: agentParty("a1"), Body: "not yours"})
		seed(t, e, &mail.Message{Kind: mail.KindNote, From: agentParty("plan"), To: agentParty("a"), Body: "sent by you"})
		code, out := runMail(t, e, "children")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Contains(t, hintWarnings(t, out), "1 unread message (1 note from a child); run ws machine inbox")
	})
	t.Run("an expired question is not unread work", func(t *testing.T) {
		e := newHintApp(t)
		past := testNow().Add(-1)
		seed(t, e, &mail.Message{Kind: mail.KindQuestion, From: agentParty("a"), To: agentParty("plan"), Body: "q", ExpiresAt: &past})
		_, out := runMail(t, e, "children")
		for _, w := range hintWarnings(t, out) {
			assert.NotContains(t, w, "unread")
		}
	})
}

func TestMachineChildrenMessages(t *testing.T) {
	childrenOf := func(t *testing.T, e *mockedApp) map[string]map[string]any {
		t.Helper()
		code, out := runMail(t, e, "children", "--all")
		require.Equal(t, exitOK, code, e.stderr.String())
		got := map[string]map[string]any{}
		for _, w := range out["workspaces"].([]any) {
			item := w.(map[string]any)
			got[item["id"].(string)] = item
		}
		return got
	}
	t.Run("a child with an open question has messages, a descendant's counts for its parent", func(t *testing.T) {
		e := newHintApp(t)
		q := seed(t, e, &mail.Message{Kind: mail.KindQuestion, From: agentParty("a1"), To: agentParty("plan"), Subject: "Deep?", Body: "SECRET-BODY", Options: []string{"x", "y"}})
		kids := childrenOf(t, e)
		for _, id := range []string{"a", "a1"} {
			msgs, ok := kids[id]["messages"].([]any)
			require.True(t, ok, "%s: %v", id, kids[id])
			m := msgs[0].(map[string]any)
			assert.Equal(t, q.ID, m["id"])
			assert.Equal(t, "Deep?", m["subject"])
			assert.Equal(t, []any{"x", "y"}, m["options"])
			assert.NotContains(t, m, "body")
		}
		assert.NotContains(t, kids["b"], "messages")
		assert.NotContains(t, e.stdout.String(), "SECRET-BODY")
	})
	t.Run("an answered question is not listed", func(t *testing.T) {
		e := newHintApp(t)
		q := seed(t, e, &mail.Message{Kind: mail.KindQuestion, From: agentParty("a"), To: agentParty("plan"), Subject: "Done?"})
		seed(t, e, &mail.Message{Kind: mail.KindAnswer, ReplyTo: q.ID, From: agentParty("plan"), To: agentParty("a"), Body: "yes"})
		assert.NotContains(t, childrenOf(t, e)["a"], "messages")
	})
}
