package cli

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/lifetime"
	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
)

// runMessage runs `ws message <args>` and returns its exit code. Errors are
// read with --json, which prints them as JSON on stderr.
func runMessage(t *testing.T, e *mockedApp, args ...string) int {
	t.Helper()
	e.stdout.Reset()
	e.stderr.Reset()
	return e.app.execute(t.Context(), e.app.newRootCmd(), append([]string{"message"}, args...))
}

// personParty is the person end of a message.
func personParty() mail.Party {
	return mail.Party{Kind: mail.PartyPerson}
}

// agentIn makes workspace id an agent's: it has a Claude Code agent session.
func agentIn(e *mockedApp, id string) {
	e.lifetime.ListFunc = func(context.Context) (lifetime.Listing, error) {
		tree := machineTree()
		entries := make([]lifetime.Entry, 0, len(tree))
		for i := range tree {
			entry := lifetime.Entry{Workspace: tree[i]}
			if tree[i].ID == id {
				entry.Session = &lifetime.Session{Kind: lifetime.KindAgent}
			}
			entries = append(entries, entry)
		}
		return lifetime.Listing{Workspaces: entries}, nil
	}
}

func TestMessage_send(t *testing.T) {
	t.Run("a person's instruction is stored from the person, to any local workspace", func(t *testing.T) {
		e := newMailApp(t)
		e.outside()
		require.Equal(t, exitOK, runMessage(t, e, "--json", "send", "a", "do the thing"), e.stderr.String())
		out := jsonObjectOf(t, e.stdout.String())
		assert.ElementsMatch(t, []string{"id", "seq", "thread", "kind", "to", "state", "duplicate", "answer", "warnings"}, mapKeys(out))
		assert.Equal(t, "instruction", out["kind"])
		assert.Equal(t, "queued", out["state"])
		assert.Equal(t, false, out["duplicate"])
		to := jsonObject(t, out["to"])
		assert.Equal(t, "agent", to["kind"])
		assert.Equal(t, "a", to["workspace"])
		stored := storedAll(t, e)
		require.Len(t, stored, 1)
		assert.Equal(t, out["id"], stored[0].ID)
		assert.Equal(t, "do the thing", stored[0].Body)
		assert.Equal(t, personParty(), stored[0].From)
		assert.Equal(t, agentParty("a"), stored[0].To)
	})
	t.Run("the default output is a line of text, and --json is the object", func(t *testing.T) {
		e := newMailApp(t)
		e.outside()
		require.Equal(t, exitOK, runMessage(t, e, "send", "a", "hello"), e.stderr.String())
		stored := storedAll(t, e)
		require.Len(t, stored, 1)
		assert.Equal(t, stored[0].ID+" instruction to a: queued\n", e.stdout.String())
	})
	t.Run("inside a workspace with no agent session it is allowed", func(t *testing.T) {
		e := newMailApp(t)
		require.Equal(t, exitOK, runMessage(t, e, "send", "a", "from the shell"), e.stderr.String())
		assert.Len(t, storedAll(t, e), 1)
	})
	t.Run("a kind a person doesn't send is a usage error", func(t *testing.T) {
		e := newMailApp(t)
		e.outside()
		require.Equal(t, exitUsage, runMessage(t, e, "--json", "send", "--kind", "answer", "a", "x"))
		assert.Equal(t, "usage", mailErrCode(t, e))
		assert.Empty(t, storedAll(t, e))
	})
	t.Run("a workspace that is not on this machine is not found", func(t *testing.T) {
		e := newMailApp(t)
		e.outside()
		require.Equal(t, exitNotFound, runMessage(t, e, "--json", "send", "nowhere", "x"))
		assert.Equal(t, "workspace_not_found", mailErrCode(t, e))
	})
	t.Run("inside an agent's workspace it is person_only, and nothing is stored", func(t *testing.T) {
		e := newMailApp(t)
		agentIn(e, "plan")
		require.Equal(t, exitRefused, runMessage(t, e, "--json", "send", "a", "x"))
		assert.Equal(t, "person_only", mailErrCode(t, e))
		assert.Empty(t, storedAll(t, e))
	})
	t.Run("with WS_AGENT_WORKSPACE set it is person_only", func(t *testing.T) {
		e := newMailApp(t)
		e.outside()
		e.app.environ = []string{"WS_AGENT_WORKSPACE=plan"}
		require.Equal(t, exitRefused, runMessage(t, e, "--json", "send", "a", "x"))
		assert.Equal(t, "person_only", mailErrCode(t, e))
		assert.Empty(t, storedAll(t, e))
	})
}

func TestMessage_list(t *testing.T) {
	t.Run("lists what a person sent to a workspace, and nothing for another", func(t *testing.T) {
		e := newMailApp(t)
		e.outside()
		require.Equal(t, exitOK, runMessage(t, e, "send", "a", "do it"), e.stderr.String())
		require.Equal(t, exitOK, runMessage(t, e, "--json", "list", "a"), e.stderr.String())
		msgs := inboxMessages(t, jsonObjectOf(t, e.stdout.String()))
		require.Len(t, msgs, 1)
		assert.Equal(t, "instruction", msgs[0]["kind"])
		assert.Equal(t, "do it", msgs[0]["body"])
		assert.Equal(t, "person", jsonObject(t, msgs[0]["from"])["kind"])
		require.Equal(t, exitOK, runMessage(t, e, "--json", "list", "other"), e.stderr.String())
		assert.Empty(t, inboxMessages(t, jsonObjectOf(t, e.stdout.String())))
	})
	t.Run("as text, one line per message", func(t *testing.T) {
		e := newMailApp(t)
		e.outside()
		require.Equal(t, exitOK, runMessage(t, e, "send", "a", "do   it\nnow"), e.stderr.String())
		require.Equal(t, exitOK, runMessage(t, e, "list", "a"), e.stderr.String())
		lines := strings.Split(strings.TrimSpace(e.stdout.String()), "\n")
		require.Len(t, lines, 1)
		fields := strings.Split(lines[0], "\t")
		require.Len(t, fields, 5)
		assert.Equal(t, "instruction", fields[1])
		assert.Equal(t, "queued", fields[2])
		assert.Equal(t, "a", fields[3])
		assert.Equal(t, "do it now", fields[4])
	})
	t.Run("--open lists only the questions to you that nobody has answered", func(t *testing.T) {
		e := newMailApp(t)
		e.outside()
		q := seed(t, e, &mail.Message{Kind: mail.KindQuestion, From: agentParty("a"), To: personParty(), Body: "which branch?"})
		require.Equal(t, exitOK, runMessage(t, e, "send", "--kind", "question", "a", "which one?"), e.stderr.String())
		require.Equal(t, exitOK, runMessage(t, e, "--json", "list", "--open"), e.stderr.String())
		open := inboxMessages(t, jsonObjectOf(t, e.stdout.String()))
		require.Len(t, open, 1)
		assert.Equal(t, q.ID, open[0]["id"])
		require.Equal(t, exitOK, runMessage(t, e, "--json", "reply", q.ID, "main"), e.stderr.String())
		require.Equal(t, exitOK, runMessage(t, e, "--json", "list", "--open"), e.stderr.String())
		assert.Empty(t, inboxMessages(t, jsonObjectOf(t, e.stdout.String())))
	})
	t.Run("--open skips an expired question and keeps one that has not expired", func(t *testing.T) {
		e := newMailApp(t)
		e.outside()
		past := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
		future := time.Now().Add(24 * time.Hour)
		seed(t, e, &mail.Message{Kind: mail.KindQuestion, From: agentParty("a"), To: personParty(), Body: "old", ExpiresAt: &past})
		live := seed(t, e, &mail.Message{Kind: mail.KindQuestion, From: agentParty("a"), To: personParty(), Body: "new", ExpiresAt: &future})
		require.Equal(t, exitOK, runMessage(t, e, "--json", "list", "--open"), e.stderr.String())
		open := inboxMessages(t, jsonObjectOf(t, e.stdout.String()))
		require.Len(t, open, 1)
		assert.Equal(t, live.ID, open[0]["id"])
	})
	t.Run("inside an agent's workspace it is person_only", func(t *testing.T) {
		e := newMailApp(t)
		agentIn(e, "plan")
		require.Equal(t, exitRefused, runMessage(t, e, "--json", "list"))
		assert.Equal(t, "person_only", mailErrCode(t, e))
	})
}

func TestMessage_reply(t *testing.T) {
	t.Run("an answer goes back to the asker, in the question's thread", func(t *testing.T) {
		e := newMailApp(t)
		e.outside()
		q := seed(t, e, &mail.Message{Kind: mail.KindQuestion, From: agentParty("a"), To: personParty(), Body: "which branch?"})
		require.Equal(t, exitOK, runMessage(t, e, "--json", "reply", q.ID, "main"), e.stderr.String())
		out := jsonObjectOf(t, e.stdout.String())
		assert.Equal(t, "answer", out["kind"])
		stored := storedAll(t, e)
		var answer *mail.Entry
		for i := range stored {
			if stored[i].Kind == mail.KindAnswer {
				answer = &stored[i]
			}
		}
		require.NotNil(t, answer)
		assert.Equal(t, personParty(), answer.From)
		assert.Equal(t, agentParty("a"), answer.To)
		assert.Equal(t, q.ID, answer.ReplyTo)
		assert.Equal(t, q.Thread, answer.Thread)
		assert.Equal(t, "main", answer.Body)
	})
	t.Run("an approval request takes --allow or --deny", func(t *testing.T) {
		e := newMailApp(t)
		e.outside()
		q := seed(t, e, &mail.Message{Kind: mail.KindApprovalRequest, From: agentParty("a"), To: personParty(), Body: "may I push?"})
		require.Equal(t, exitUsage, runMessage(t, e, "--json", "reply", q.ID, "why"))
		require.Equal(t, exitOK, runMessage(t, e, "--json", "reply", q.ID, "--allow", "yes"), e.stderr.String())
		stored := storedAll(t, e)
		var decision *mail.Entry
		for i := range stored {
			if stored[i].Kind == mail.KindDecision {
				decision = &stored[i]
			}
		}
		require.NotNil(t, decision)
		require.NotNil(t, decision.Decision)
		assert.True(t, decision.Decision.Allow)
		assert.Equal(t, q.ID, decision.Decision.RequestID)
		assert.Equal(t, agentParty("a"), decision.To)
	})
	t.Run("the app's Allow and Deny decide a child's request to its parent", func(t *testing.T) {
		for _, flag := range []string{"--allow", "--deny"} {
			e := newMailApp(t)
			e.outside()
			e.app.stdin = strings.NewReader("")
			q := seed(t, e, &mail.Message{Kind: mail.KindApprovalRequest, From: agentParty("a"), To: agentParty("plan"), Body: "approve?"})
			require.Equal(t, exitOK, runMessage(t, e, "--json", "reply", q.ID, "--file", "-", flag), e.stderr.String())
			assert.Equal(t, "decision", jsonObjectOf(t, e.stdout.String())["kind"])
			assert.Equal(t, mail.StateAnswered, stateOf(t, e, q.ID))
		}
	})
	t.Run("another message between agents is no_message", func(t *testing.T) {
		e := newMailApp(t)
		e.outside()
		q := seed(t, e, &mail.Message{Kind: mail.KindQuestion, From: agentParty("a"), To: agentParty("plan"), Body: "v1?"})
		require.Equal(t, exitNotFound, runMessage(t, e, "--json", "reply", q.ID, "v2"))
		assert.Equal(t, "no_message", mailErrCode(t, e))
	})
	t.Run("--allow with --deny is a usage error and stores nothing", func(t *testing.T) {
		e := newMailApp(t)
		e.outside()
		q := seed(t, e, &mail.Message{Kind: mail.KindApprovalRequest, From: agentParty("a"), To: personParty(), Body: "may I push?"})
		require.Equal(t, exitUsage, runMessage(t, e, "--json", "reply", q.ID, "--allow", "--deny", "x"))
		assert.Len(t, storedAll(t, e), 1)
	})
	t.Run("--allow on a question is not_a_question", func(t *testing.T) {
		e := newMailApp(t)
		e.outside()
		q := seed(t, e, &mail.Message{Kind: mail.KindQuestion, From: agentParty("a"), To: personParty(), Body: "which branch?"})
		require.Equal(t, exitRefused, runMessage(t, e, "--json", "reply", q.ID, "--allow", "x"))
		assert.Equal(t, "not_a_question", mailErrCode(t, e))
		assert.Len(t, storedAll(t, e), 1)
	})
	t.Run("an expired question takes no answer", func(t *testing.T) {
		e := newMailApp(t)
		e.outside()
		past := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
		q := seed(t, e, &mail.Message{Kind: mail.KindQuestion, From: agentParty("a"), To: personParty(), Body: "x", ExpiresAt: &past})
		require.Equal(t, exitRefused, runMessage(t, e, "--json", "reply", q.ID, "main"))
		assert.Equal(t, "not_a_question", mailErrCode(t, e))
		assert.Len(t, storedAll(t, e), 1)
	})
	t.Run("a question takes one answer", func(t *testing.T) {
		e := newMailApp(t)
		e.outside()
		q := seed(t, e, &mail.Message{Kind: mail.KindQuestion, From: agentParty("a"), To: personParty(), Body: "which branch?"})
		require.Equal(t, exitOK, runMessage(t, e, "--json", "reply", q.ID, "main"), e.stderr.String())
		require.Equal(t, exitRefused, runMessage(t, e, "--json", "reply", q.ID, "dev"))
		assert.Equal(t, "already_answered", mailErrCode(t, e))
	})
	t.Run("a message not addressed to you is no_message", func(t *testing.T) {
		e := newMailApp(t)
		e.outside()
		q := seed(t, e, &mail.Message{Kind: mail.KindQuestion, From: agentParty("a"), To: agentParty("plan"), Body: "x"})
		require.Equal(t, exitNotFound, runMessage(t, e, "--json", "reply", q.ID, "y"))
		assert.Equal(t, "no_message", mailErrCode(t, e))
	})
	t.Run("a message the person sent is no_message, so it can't be answered or probed", func(t *testing.T) {
		e := newMailApp(t)
		e.outside()
		q := seed(t, e, &mail.Message{Kind: mail.KindQuestion, From: personParty(), To: agentParty("a"), Body: "x"})
		require.Equal(t, exitNotFound, runMessage(t, e, "--json", "reply", q.ID, "y"))
		assert.Equal(t, "no_message", mailErrCode(t, e))
		assert.Len(t, storedAll(t, e), 1)
	})
	t.Run("a note is not_a_question", func(t *testing.T) {
		e := newMailApp(t)
		e.outside()
		q := seed(t, e, &mail.Message{Kind: mail.KindNote, From: agentParty("a"), To: personParty(), Body: "fyi"})
		require.Equal(t, exitRefused, runMessage(t, e, "--json", "reply", q.ID, "y"))
		assert.Equal(t, "not_a_question", mailErrCode(t, e))
	})
	t.Run("inside an agent's workspace it is person_only", func(t *testing.T) {
		e := newMailApp(t)
		agentIn(e, "plan")
		q := seed(t, e, &mail.Message{Kind: mail.KindQuestion, From: agentParty("a"), To: personParty(), Body: "x"})
		require.Equal(t, exitRefused, runMessage(t, e, "--json", "reply", q.ID, "y"))
		assert.Equal(t, "person_only", mailErrCode(t, e))
	})
}

// TestMessage_guides pins the person's commands in ws llm, so the guide for
// each one says what the person can and can't do.
func TestMessage_guides(t *testing.T) {
	t.Run("the guide names the refusal and the exit code", func(t *testing.T) {
		text := mustGuide(t, "message")
		assert.Contains(t, text, "`person_only` (exit 4)")
	})
}

func TestMessage_watch(t *testing.T) {
	t.Run("one call prints the messages to or from the workspace after the seq, and the next seq", func(t *testing.T) {
		e := newMailApp(t)
		e.outside()
		seed(t, e, &mail.Message{Kind: mail.KindNote, From: personParty(), To: agentParty("a"), Body: "one"})
		two := seed(t, e, &mail.Message{Kind: mail.KindNote, From: agentParty("a"), To: personParty(), Body: "two"})
		seed(t, e, &mail.Message{Kind: mail.KindNote, From: personParty(), To: agentParty("b"), Body: "elsewhere"})
		require.Equal(t, exitOK, runMessage(t, e, "--json", "watch", "a", "--after-seq", "0"), e.stderr.String())
		out := jsonObjectOf(t, e.stdout.String())
		msgs, ok := out["messages"].([]any)
		require.True(t, ok, e.stdout.String())
		require.Len(t, msgs, 2)
		assert.InDelta(t, two.Seq, out["next_seq"], 0)
	})
	t.Run("--after-seq skips the messages already seen", func(t *testing.T) {
		e := newMailApp(t)
		e.outside()
		first := seed(t, e, &mail.Message{Kind: mail.KindNote, From: personParty(), To: agentParty("a"), Body: "one"})
		seed(t, e, &mail.Message{Kind: mail.KindNote, From: personParty(), To: agentParty("a"), Body: "two"})
		require.Equal(t, exitOK, runMessage(t, e, "--json", "watch", "a", "--after-seq", strconv.FormatInt(first.Seq, 10)), e.stderr.String())
		msgs, ok := jsonObjectOf(t, e.stdout.String())["messages"].([]any)
		require.True(t, ok)
		require.Len(t, msgs, 1)
		assert.Equal(t, "two", jsonObject(t, msgs[0])["body"])
	})
	t.Run("--wait with nothing new returns after the wait with the same seq", func(t *testing.T) {
		e := newMailApp(t)
		e.outside()
		seed(t, e, &mail.Message{Kind: mail.KindNote, From: personParty(), To: agentParty("a"), Body: "one"})
		require.Equal(t, exitOK, runMessage(t, e, "--json", "watch", "a", "--after-seq", "1", "--wait", "50ms"), e.stderr.String())
		out := jsonObjectOf(t, e.stdout.String())
		assert.Empty(t, out["messages"])
		assert.InDelta(t, 1, out["next_seq"], 0)
	})
	t.Run("the default output is one line per message", func(t *testing.T) {
		e := newMailApp(t)
		e.outside()
		m := seed(t, e, &mail.Message{Kind: mail.KindNote, From: personParty(), To: agentParty("a"), Body: "hello there"})
		require.Equal(t, exitOK, runMessage(t, e, "watch", "a"), e.stderr.String())
		assert.Equal(t, m.ID+"\tnote\tqueued\ta\thello there\n", e.stdout.String())
	})
	t.Run("a workspace is required", func(t *testing.T) {
		e := newMailApp(t)
		e.outside()
		require.Equal(t, exitUsage, runMessage(t, e, "--json", "watch"))
	})
	t.Run("--wait and --after-seq reach Mail.Watch", func(t *testing.T) {
		e := newMailApp(t)
		e.outside()
		var got []mailapi.WatchRequest
		e.app.dialMail = func(context.Context, bool) (mailClient, error) {
			return &mailClientMock{MailWatchFunc: func(_ context.Context, r mailapi.WatchRequest) (mailapi.Watched, error) {
				got = append(got, r)
				return mailapi.Watched{}, nil
			}}, nil
		}
		require.Equal(t, exitOK, runMessage(t, e, "--json", "watch", "a", "--wait", "30s", "--after-seq", "7"), e.stderr.String())
		require.Equal(t, exitOK, runMessage(t, e, "--json", "watch", "a"), e.stderr.String())
		require.Len(t, got, 2)
		assert.Equal(t, int64(30_000), got[0].WaitMS)
		assert.Equal(t, int64(7), got[0].AfterSeq)
		assert.Equal(t, "a", got[0].Workspace)
		assert.Zero(t, got[1].WaitMS, "without --wait the call does not block")
		assert.Zero(t, got[1].AfterSeq)
	})
	t.Run("a wait over 30s or a negative after-seq is refused by the CLI before it dials", func(t *testing.T) {
		// No daemon: only the CLI's own check can answer usage; without it the
		// call would reach the dial and fail daemon_unavailable.
		for _, args := range [][]string{{"--wait", "31s"}, {"--wait", "-1s"}, {"--after-seq", "-1"}} {
			e, _ := newDaemonlessMailApp(t)
			e.outside()
			require.Equal(t, exitUsage, runMessage(t, e, append([]string{"--json", "watch", "a"}, args...)...), args)
			assert.Equal(t, "usage", mailErrCode(t, e), args)
		}
	})
	t.Run("with no daemon it is daemon_unavailable", func(t *testing.T) {
		e, _ := newDaemonlessMailApp(t)
		e.outside()
		require.Equal(t, exitFailed, runMessage(t, e, "--json", "watch", "a"))
		assert.Equal(t, "daemon_unavailable", mailErrCode(t, e))
	})
	t.Run("with WS_AGENT_WORKSPACE set it is person_only", func(t *testing.T) {
		e := newMailApp(t)
		e.outside()
		e.app.environ = []string{"WS_AGENT_WORKSPACE=plan"}
		require.Equal(t, exitRefused, runMessage(t, e, "--json", "watch", "a"))
		assert.Equal(t, "person_only", mailErrCode(t, e))
	})
	t.Run("the guide names the watch and its exit codes", func(t *testing.T) {
		text := mustGuide(t, "message-watch")
		assert.Contains(t, text, "`daemon_unavailable`")
		assert.Contains(t, text, "--after-seq")
	})
}
