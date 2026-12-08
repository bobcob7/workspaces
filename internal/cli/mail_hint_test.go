package cli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/mail"
)

// warningsOf is the warnings in the JSON object a verb printed.
// asMap, asList and asString are v as the JSON type it must be.
func asMap(t *testing.T, v any) map[string]any {
	t.Helper()
	m, ok := v.(map[string]any)
	require.True(t, ok, "not an object: %v", v)
	return m
}

func asList(t *testing.T, v any) []any {
	t.Helper()
	l, ok := v.([]any)
	require.True(t, ok, "not a list: %v", v)
	return l
}

func asString(t *testing.T, v any) string {
	t.Helper()
	str, ok := v.(string)
	require.True(t, ok, "not a string: %v", v)
	return str
}

func hintWarnings(t *testing.T, out map[string]any) []string {
	t.Helper()
	raw, ok := out["warnings"].([]any)
	require.True(t, ok, "no warnings in %v", out)
	got := make([]string, 0, len(raw))
	for _, w := range raw {
		got = append(got, asString(t, w))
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
	const hint = "2 unread messages (1 to answer); run ws machine inbox"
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
		assert.Contains(t, hintWarnings(t, out), "1 unread message; run ws machine inbox")
	})
	t.Run("mail to a workspace of that name on another environment is not counted", func(t *testing.T) {
		e := newHintApp(t)
		seed(t, e, &mail.Message{Kind: mail.KindNote, From: agentParty("a"), To: mail.Party{Kind: mail.PartyAgent, Workspace: "plan", Environment: "lab"}, Body: "elsewhere"})
		_, out := runMail(t, e, "children")
		for _, w := range hintWarnings(t, out) {
			assert.NotContains(t, w, "unread")
		}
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

func TestMailHint_daemonDown(t *testing.T) {
	t.Run("a verb prints no hint, no warning and no error, and starts no daemon", func(t *testing.T) {
		e, _ := newDaemonlessMailApp(t)
		withLoopData(t, e.app)
		var autostarts []bool
		dialReal := e.app.dialMail
		e.app.dialMail = func(ctx context.Context, autostart bool) (mailClient, error) {
			autostarts = append(autostarts, autostart)
			return dialReal(ctx, autostart)
		}
		code, out := runMail(t, e, "children")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Empty(t, hintWarnings(t, out))
		require.NotEmpty(t, autostarts)
		assert.NotContains(t, autostarts, true, "the hint never starts a daemon")
		_, err := os.Stat(filepath.Join(e.app.paths.State, "mail"))
		assert.ErrorIs(t, err, os.ErrNotExist)
	})
	t.Run("a daemon that does not answer within a second is skipped", func(t *testing.T) {
		e := newHintApp(t)
		var dials int
		e.app.dialMail = func(ctx context.Context, _ bool) (mailClient, error) {
			dials++
			if dials > 1 { // children's own read of the open questions
				return nil, newError(codeDaemonUnavailable, errors.New("not answering"))
			}
			<-ctx.Done()
			return nil, ctx.Err()
		}
		start := time.Now()
		code, out := runMail(t, e, "children")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Empty(t, hintWarnings(t, out))
		assert.Less(t, time.Since(start), 5*time.Second)
	})
}

func TestMachineChildrenMessages(t *testing.T) {
	childrenOf := func(t *testing.T, e *mockedApp) map[string]map[string]any {
		t.Helper()
		code, out := runMail(t, e, "children", "--all")
		require.Equal(t, exitOK, code, e.stderr.String())
		got := map[string]map[string]any{}
		for _, w := range asList(t, out["workspaces"]) {
			item := asMap(t, w)
			got[asString(t, item["id"])] = item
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
			m := asMap(t, msgs[0])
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
