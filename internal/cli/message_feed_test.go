package cli

import (
	"context"
	"encoding/json/jsontext"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
	"github.com/bobcob7/workspaces/internal/mailsvc"
)

// feedItemKeys are the keys of one item in ws message feed --json (notifications design §8).
var feedItemKeys = []string{
	"id", "workspace", "workspace_name", "runner", "agent_ended", "parent_name", "loop", "type", "via", "title", "body", "truncated", "options",
	"quiet", "open", "closed", "created_at", "closed_at", "answer", "blocked", "untrusted",
}

// keysOfObject is the keys of a JSON object.
func keysOfObject(obj map[string]any) []string {
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	return keys
}

// jsonItemsOf is the items of a feed or item listing's "items" array.
func jsonItemsOf(t *testing.T, out map[string]any) []any {
	t.Helper()
	items, ok := out["items"].([]any)
	require.True(t, ok, "items is %T, not an array", out["items"])
	return items
}

func TestMessage_feed(t *testing.T) {
	t.Run("--json prints the version, the items and the warnings, with the keys of notifications design §8", func(t *testing.T) {
		e := newMailApp(t)
		e.outside()
		q := seed(t, e, &mail.Message{Kind: mail.KindQuestion, From: agentParty("a"), To: personParty(), Body: "Merge now?", Options: []string{"Yes", "Wait"}})
		require.Equal(t, exitOK, runMessage(t, e, "--json", "feed"), e.stderr.String())
		out := jsonObjectOf(t, e.stdout.String())
		assert.NotEmpty(t, out["version"])
		assert.Equal(t, []any{}, out["warnings"])
		items := jsonItemsOf(t, out)
		require.Len(t, items, 1)
		item, ok := items[0].(map[string]any)
		require.True(t, ok)
		assert.ElementsMatch(t, feedItemKeys, keysOfObject(item))
		assert.Equal(t, q.ID, item["id"])
		assert.Equal(t, "a", item["workspace"])
		assert.Equal(t, "question", item["type"])
		assert.Equal(t, "person", item["via"])
		assert.Equal(t, true, item["open"])
		assert.Nil(t, item["closed"])
		assert.Equal(t, []any{"Yes", "Wait"}, item["options"])
	})
	t.Run("--json with nothing to tell is an empty items array, not null", func(t *testing.T) {
		e := newMailApp(t)
		e.outside()
		require.Equal(t, exitOK, runMessage(t, e, "--json", "feed"), e.stderr.String())
		assert.Equal(t, []any{}, jsonItemsOf(t, jsonObjectOf(t, e.stdout.String())))
	})
	t.Run("text is one line per item, tab-separated, and a title's escape sequence is not printed", func(t *testing.T) {
		e := newMailApp(t)
		e.outside()
		q := seed(t, e, &mail.Message{Kind: mail.KindQuestion, From: agentParty("a"), To: personParty(), Subject: "\x1b[2Jdone now", Body: "x"})
		require.Equal(t, exitOK, runMessage(t, e, "feed"), e.stderr.String())
		assert.NotContains(t, e.stdout.String(), "\x1b")
		assert.Equal(t, q.ID+"\tquestion\topen\ta\tdone now\n", e.stdout.String())
	})
	t.Run("--wait over 30s is a usage error", func(t *testing.T) {
		e := newMailApp(t)
		e.outside()
		require.Equal(t, exitUsage, runMessage(t, e, "--json", "feed", "--wait", "31s"))
		assert.Equal(t, "usage", mailErrCode(t, e))
	})
	t.Run("inside an agent's workspace it is person_only", func(t *testing.T) {
		e := newMailApp(t)
		agentIn(e, "plan")
		require.Equal(t, exitRefused, runMessage(t, e, "--json", "feed"))
		assert.Equal(t, "person_only", mailErrCode(t, e))
	})
}

func TestMessage_feedGolden(t *testing.T) {
	t.Run("--json matches the golden shape of an item", func(t *testing.T) {
		e := newMailApp(t)
		e.outside()
		seed(t, e, &mail.Message{Kind: mail.KindQuestion, From: agentParty("a"), To: personParty(), Body: "Merge now?", Options: []string{"Yes", "Wait"}})
		require.Equal(t, exitOK, runMessage(t, e, "--json", "feed"), e.stderr.String())
		got := normalizeFeed(e.stdout.String())
		want, err := os.ReadFile(filepath.Join("testdata", "message_feed.golden.json"))
		require.NoError(t, err)
		assert.Equal(t, strings.TrimSpace(string(want)), strings.TrimSpace(got))
	})
}

// normalizeFeed replaces the ids, times and version, which change from run to
// run, with fixed placeholders, so a feed can be compared with a golden file.
func normalizeFeed(s string) string {
	s = regexp.MustCompile(`"version":"[0-9a-f]{32}"`).ReplaceAllString(s, `"version":"VERSION"`)
	s = regexp.MustCompile(`m-[0-9A-Za-z]+`).ReplaceAllString(s, "m-ID")
	return regexp.MustCompile(`\d{4}-\d{2}-\d{2}T[0-9:.]+Z`).ReplaceAllString(s, "TIME")
}

func TestMessage_item(t *testing.T) {
	t.Run("--json prints the one item with its whole body", func(t *testing.T) {
		e := newMailApp(t)
		e.outside()
		body := strings.Repeat("x", 5000)
		q := seed(t, e, &mail.Message{Kind: mail.KindQuestion, From: agentParty("a"), To: personParty(), Body: body})
		require.Equal(t, exitOK, runMessage(t, e, "--json", "item", q.ID), e.stderr.String())
		out := jsonObjectOf(t, e.stdout.String())
		assert.Equal(t, q.ID, out["id"])
		assert.Equal(t, body, out["body"])
		assert.Equal(t, false, out["truncated"])
		assert.ElementsMatch(t, feedItemKeys, keysOfObject(out))
	})
	t.Run("an unknown id is no_message", func(t *testing.T) {
		e := newMailApp(t)
		e.outside()
		require.Equal(t, exitNotFound, runMessage(t, e, "--json", "item", "m-nope"))
		assert.Equal(t, "no_message", mailErrCode(t, e))
	})
	t.Run("inside an agent's workspace it is person_only", func(t *testing.T) {
		e := newMailApp(t)
		agentIn(e, "plan")
		q := seed(t, e, &mail.Message{Kind: mail.KindQuestion, From: agentParty("a"), To: personParty(), Body: "x"})
		require.Equal(t, exitRefused, runMessage(t, e, "--json", "item", q.ID))
		assert.Equal(t, "person_only", mailErrCode(t, e))
	})
}

func TestMessage_read(t *testing.T) {
	t.Run("read closes a message item, and it leaves the open feed", func(t *testing.T) {
		e := newMailApp(t)
		e.outside()
		note := seed(t, e, &mail.Message{Kind: mail.KindNote, From: agentParty("a"), To: personParty(), Body: "tests pass"})
		require.Equal(t, exitOK, runMessage(t, e, "--json", "read", note.ID), e.stderr.String())
		assert.Equal(t, mail.StateRead, stateOf(t, e, note.ID))
		require.Equal(t, exitOK, runMessage(t, e, "--json", "item", note.ID), e.stderr.String())
		out := jsonObjectOf(t, e.stdout.String())
		assert.Equal(t, false, out["open"])
		assert.Equal(t, "read", out["closed"])
	})
	t.Run("an unknown id marks nothing, not even the known ids beside it", func(t *testing.T) {
		e := newMailApp(t)
		e.outside()
		note := seed(t, e, &mail.Message{Kind: mail.KindNote, From: agentParty("a"), To: personParty(), Body: "tests pass"})
		before := stateOf(t, e, note.ID)
		require.Equal(t, exitNotFound, runMessage(t, e, "--json", "read", note.ID, "m-nope"))
		assert.Equal(t, "no_message", mailErrCode(t, e))
		assert.Equal(t, before, stateOf(t, e, note.ID))
	})
	t.Run("more than 100 ids is a usage error and marks nothing", func(t *testing.T) {
		e := newMailApp(t)
		e.outside()
		note := seed(t, e, &mail.Message{Kind: mail.KindNote, From: agentParty("a"), To: personParty(), Body: "tests pass"})
		args := []string{"--json", "read"}
		for range 101 {
			args = append(args, note.ID)
		}
		require.Equal(t, exitUsage, runMessage(t, e, args...))
		assert.Equal(t, "usage", mailErrCode(t, e))
	})
	t.Run("--json prints how many were marked", func(t *testing.T) {
		e := newMailApp(t)
		e.outside()
		note := seed(t, e, &mail.Message{Kind: mail.KindNote, From: agentParty("a"), To: personParty(), Body: "tests pass"})
		require.Equal(t, exitOK, runMessage(t, e, "--json", "read", note.ID), e.stderr.String())
		assert.InDelta(t, 1, jsonObjectOf(t, e.stdout.String())["marked"], 0)
	})
	t.Run("inside an agent's workspace it is person_only", func(t *testing.T) {
		e := newMailApp(t)
		agentIn(e, "plan")
		note := seed(t, e, &mail.Message{Kind: mail.KindNote, From: agentParty("a"), To: personParty(), Body: "x"})
		require.Equal(t, exitRefused, runMessage(t, e, "--json", "read", note.ID))
		assert.Equal(t, "person_only", mailErrCode(t, e))
	})
}

func TestMessage_replyToChildQuestion(t *testing.T) {
	t.Run("a child's question past 10 minutes is in the feed, and the person can answer it", func(t *testing.T) {
		e, _ := newDaemonlessMailApp(t)
		// The mailbox stamps what it stores with its clock, so this one is an hour behind.
		old := mailsvc.NewNotifyingStore(mail.NewFileStore(e.app.paths.State, func() time.Time { return testNow().Add(-time.Hour) }))
		e.mail = old
		serveMail(t, e, old)
		e.outside()
		q := seed(t, e, &mail.Message{Kind: mail.KindQuestion, From: agentParty("a1"), To: agentParty("a"), Body: "which branch?"})
		require.Equal(t, exitOK, runMessage(t, e, "--json", "reply", q.ID, "main"), e.stderr.String())
		assert.Equal(t, "answer", jsonObjectOf(t, e.stdout.String())["kind"])
	})
	t.Run("text shows a blocked action's command and hash", func(t *testing.T) {
		e := newMailApp(t)
		e.outside()
		data := jsontext.Value(`{"type":"blocked_action","command_sha256":"abc","reason":"why","allow_refused":"subagent"}`)
		note := seed(t, e, &mail.Message{Kind: mail.KindNote, From: mail.Party{Kind: mail.PartyWS, Workspace: "a"}, To: personParty(), Body: "git push --force", Data: data})
		require.Equal(t, exitOK, runMessage(t, e, "item", note.ID), e.stderr.String())
		assert.Contains(t, e.stdout.String(), "\ngit push --force\nsha256: abc\nreason: why\ncan't be allowed: subagent\n")
	})
	t.Run("a child's question not yet 10 minutes old is no_message to the person", func(t *testing.T) {
		e := newMailApp(t)
		e.outside()
		q := seed(t, e, &mail.Message{Kind: mail.KindQuestion, From: agentParty("a1"), To: agentParty("a"), Body: "which branch?"})
		require.Equal(t, exitNotFound, runMessage(t, e, "--json", "reply", q.ID, "main"))
		assert.Equal(t, "no_message", mailErrCode(t, e))
	})
}

func TestMessage_textOutput(t *testing.T) {
	t.Run("item and read don't let a message's escape sequences reach the terminal", func(t *testing.T) {
		e := newMailApp(t)
		e.outside()
		note := seed(t, e, &mail.Message{Kind: mail.KindNote, From: agentParty("a"), To: personParty(), Subject: "\x1b[2Jsubject", Body: "one\x1b[2J\x1b[H\rtwo\nthree\x07"})
		require.Equal(t, exitOK, runMessage(t, e, "item", note.ID), e.stderr.String())
		assert.Equal(t, note.ID+"\tmessage\topen\ta\tsubject\none two\nthree\n", e.stdout.String())
		e.stdout.Reset()
		require.Equal(t, exitOK, runMessage(t, e, "read", note.ID), e.stderr.String())
		assert.Equal(t, "marked 1 as read\n", e.stdout.String())
		assert.Equal(t, mail.StateRead, stateOf(t, e, note.ID))
	})
}

func TestMessage_readTrees(t *testing.T) {
	t.Run("each tree's ids get their own receipt", func(t *testing.T) {
		e, _ := newDaemonlessMailApp(t)
		e.outside()
		items := map[string]string{"m-1": "a", "m-2": "other", "m-3": "a"}
		client := &mailClientMock{
			MailItemFunc: func(_ context.Context, r mailapi.ItemRequest) (mailapi.FeedItem, error) {
				return mailapi.FeedItem{ID: r.ID, Workspace: items[r.ID], Via: mailapi.ViaPerson}, nil
			},
			MailReceiptFunc: func(_ context.Context, r mailapi.ReceiptRequest) (int, error) { return len(r.IDs), nil },
		}
		e.app.dialMail = func(context.Context, bool) (mailClient, error) { return client, nil }
		require.Equal(t, exitOK, runMessage(t, e, "read", "m-1", "m-2", "m-3"), e.stderr.String())
		calls := client.MailReceiptCalls()
		require.Len(t, calls, 2)
		assert.Equal(t, "a", calls[0].R.Workspace)
		assert.Equal(t, []string{"m-1", "m-3"}, calls[0].R.IDs)
		assert.Equal(t, "other", calls[1].R.Workspace)
		assert.Equal(t, []string{"m-2"}, calls[1].R.IDs)
		assert.Equal(t, "marked 3 as read\n", e.stdout.String())
	})
	t.Run("a child's question marks nothing", func(t *testing.T) {
		e, _ := newDaemonlessMailApp(t)
		e.outside()
		client := &mailClientMock{MailItemFunc: func(_ context.Context, r mailapi.ItemRequest) (mailapi.FeedItem, error) {
			via := mailapi.ViaPerson
			if r.ID == "m-child" {
				via = mailapi.ViaChild
			}
			return mailapi.FeedItem{ID: r.ID, Workspace: "a", Via: via}, nil
		}}
		e.app.dialMail = func(context.Context, bool) (mailClient, error) { return client, nil }
		require.Equal(t, exitRefused, runMessage(t, e, "--json", "read", "m-note", "m-child"))
		assert.Equal(t, "not_in_tree", mailErrCode(t, e))
		assert.Empty(t, client.MailReceiptCalls())
	})
}
