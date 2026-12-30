package mailsvc

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
)

var thePerson = Identity{Kind: mailapi.KindPerson}

// feedFixture is a person fixture whose clock the test moves.
type feedFixture struct {
	*fixture
	now time.Time
}

func newFeedFixture(t *testing.T) *feedFixture {
	t.Helper()
	f := &feedFixture{fixture: newPersonFixture(t), now: testNow}
	f.svc.clock = func() time.Time { return f.now }
	return f
}

func (f *feedFixture) feed(t *testing.T) mailapi.Feed {
	t.Helper()
	got, err := f.svc.Feed(t.Context(), thePerson, mailapi.FeedRequest{})
	require.NoError(t, err)
	return got
}

// childAsks stores a question from kid to boss in boss's tree, at testNow.
func (f *feedFixture) childAsks() mail.Entry {
	return f.mem.addIn("boss", mail.Message{
		Kind: mail.KindQuestion, From: mail.Party{Kind: mail.PartyAgent, Workspace: "kid"},
		To: mail.Party{Kind: mail.PartyAgent, Workspace: "boss"}, Body: "v1 or v2?",
	}, mail.StateQueued)
}

// tells stores a message to the person in boss's tree.
func (f *feedFixture) tells(m mail.Message) mail.Entry { //nolint:gocritic // hugeParam: a test helper.
	if m.From.Kind == "" {
		m.From = mail.Party{Kind: mail.PartyAgent, Workspace: "boss"}
	}
	if m.Kind == "" {
		m.Kind = mail.KindNote
	}
	m.To = mail.Party{Kind: mail.PartyPerson}
	return f.mem.addIn("boss", m, mail.StateQueued)
}

func itemIDs(f mailapi.Feed) []string {
	out := []string{}
	for i := range f.Items {
		out = append(out, f.Items[i].ID)
	}
	return out
}

func TestServiceFeed(t *testing.T) {
	t.Run("only the person may call it", func(t *testing.T) {
		f := newFeedFixture(t)
		_, err := f.svc.Feed(t.Context(), agent("boss"), mailapi.FeedRequest{})
		assertCode(t, err, mailapi.CodePersonOnly)
		_, err = f.svc.Feed(t.Context(), Identity{Kind: mailapi.KindPerson, Bound: true}, mailapi.FeedRequest{})
		assertCode(t, err, mailapi.CodePersonOnly)
		_, err = f.svc.Item(t.Context(), agent("boss"), mailapi.ItemRequest{ID: "m-1"})
		assertCode(t, err, mailapi.CodePersonOnly)
	})
	t.Run("refuses a long version and a wait out of range", func(t *testing.T) {
		f := newFeedFixture(t)
		for _, r := range []mailapi.FeedRequest{{Version: strings.Repeat("a", 65)}, {WaitMS: -1}, {WaitMS: 30001}} {
			_, err := f.svc.Feed(t.Context(), thePerson, r)
			assertCode(t, err, mailapi.CodeUsage)
		}
	})
	t.Run("lists a question to the person with its workspace", func(t *testing.T) {
		f := newFeedFixture(t)
		f.tree.hidden = map[string]bool{"boss": true}
		q := f.tells(mail.Message{Kind: mail.KindQuestion, Body: "\n  Merge now?\nmore", Options: []string{"Yes", "Wait"}})
		got := f.feed(t)
		require.Len(t, got.Items, 1)
		assert.Equal(t, mailapi.FeedItem{
			ID: q.ID, Workspace: "boss", WorkspaceName: "boss", Runner: "claude", Type: mailapi.ItemQuestion, Via: mailapi.ViaPerson,
			Title: "Merge now?", Body: "\n  Merge now?\nmore", Options: []string{"Yes", "Wait"}, Quiet: true, Open: true, CreatedAt: testNow,
		}, got.Items[0])
		assert.Len(t, got.Version, 32)
		assert.Empty(t, got.Warnings)
	})
	t.Run("an approval request is an approval", func(t *testing.T) {
		f := newFeedFixture(t)
		f.tells(mail.Message{Kind: mail.KindApprovalRequest, Subject: "Run it?"})
		got := f.feed(t).Items[0]
		assert.Equal(t, mailapi.ItemApproval, got.Type)
		assert.Equal(t, "Run it?", got.Title)
	})
	t.Run("data counts only from ws", func(t *testing.T) {
		f := newFeedFixture(t)
		data := jsontext.Value(`{"type":"blocked_action","allow":true}`)
		mine := f.tells(mail.Message{Body: "x", Data: data})
		theirs := f.tells(mail.Message{From: mail.Party{Kind: mail.PartyWS, Workspace: "boss"}, Body: "rm", Data: data})
		loop := f.tells(mail.Message{From: mail.Party{Kind: mail.PartyWS, Workspace: "boss"}, Body: "x", Data: jsontext.Value(`{"type":"loop_blocked","loop":"deps"}`)})
		dir := f.tells(mail.Message{From: mail.Party{Kind: mail.PartyWS, Workspace: "boss"}, Body: "x", Data: jsontext.Value(`{"type":"untrusted","directory":"/d","reason":"no"}`)})
		by := map[string]mailapi.FeedItem{}
		for _, it := range f.feed(t).Items {
			by[it.ID] = it
		}
		assert.Equal(t, mailapi.ItemMessage, by[mine.ID].Type)
		assert.Nil(t, by[mine.ID].Blocked)
		assert.Equal(t, mailapi.ItemBlockedAction, by[theirs.ID].Type)
		assert.Equal(t, &mailapi.FeedBlocked{Command: "rm", Allow: true}, by[theirs.ID].Blocked)
		assert.Equal(t, mailapi.ItemLoopBlocked, by[loop.ID].Type)
		assert.Equal(t, "deps", by[loop.ID].Loop)
		assert.Empty(t, by[mine.ID].Loop)
		assert.Equal(t, &mailapi.FeedUntrusted{Directory: "/d", Reason: "no"}, by[dir.ID].Untrusted)
	})
	t.Run("cuts a long body and title on a character boundary", func(t *testing.T) {
		f := newFeedFixture(t)
		body := "a" + strings.Repeat("é", 3000)
		m := f.tells(mail.Message{Body: body})
		got := f.feed(t).Items[0]
		assert.True(t, got.Truncated)
		assert.True(t, utf8.ValidString(got.Body))
		assert.Len(t, got.Body, 4095)
		assert.True(t, utf8.ValidString(got.Title))
		assert.Equal(t, 120, utf8.RuneCountInString(got.Title))
		whole, err := f.svc.Item(t.Context(), thePerson, mailapi.ItemRequest{ID: m.ID})
		require.NoError(t, err)
		assert.Equal(t, body, whole.Body)
		assert.False(t, whole.Truncated)
	})
	t.Run("an item that does not exist is no_message", func(t *testing.T) {
		f := newFeedFixture(t)
		_, err := f.svc.Item(t.Context(), thePerson, mailapi.ItemRequest{ID: "m-9"})
		assertCode(t, err, mailapi.CodeNoMessage)
	})
	t.Run("a child's question appears at 10 minutes and the person can answer from then", func(t *testing.T) {
		f := newFeedFixture(t)
		q := f.childAsks()
		reply := mailapi.ReplyRequest{ID: q.ID, Body: "v2", Workspace: "kid"}
		f.now = testNow.Add(10*time.Minute - time.Second)
		assert.Empty(t, f.feed(t).Items)
		_, err := f.svc.Item(t.Context(), thePerson, mailapi.ItemRequest{ID: q.ID})
		assertCode(t, err, mailapi.CodeNoMessage)
		_, err = f.svc.Reply(t.Context(), thePerson, reply)
		assertCode(t, err, mailapi.CodeNoMessage)
		f.now = testNow.Add(10 * time.Minute)
		f.mem.now = f.svc.clock
		got := f.feed(t).Items
		require.Len(t, got, 1)
		assert.Equal(t, mailapi.ViaChild, got[0].Via)
		assert.Equal(t, "kid", got[0].Workspace)
		assert.Equal(t, "boss", got[0].ParentName)
		_, err = f.svc.Reply(t.Context(), thePerson, reply)
		require.NoError(t, err)
		got = f.feed(t).Items
		require.Len(t, got, 1)
		assert.False(t, got[0].Open)
		assert.Equal(t, mailapi.ClosedAnswered, *got[0].Closed)
		assert.Equal(t, &mailapi.FeedAnswer{Text: "v2", At: f.now, By: "person", Delivery: mailapi.DeliveryWaiting}, got[0].Answer)
		_, err = f.svc.Reply(t.Context(), thePerson, reply)
		assertCode(t, err, mailapi.CodeAlreadyAnswered)
	})
	t.Run("a child's question answered within 10 minutes is never listed", func(t *testing.T) {
		f := newFeedFixture(t)
		q := f.childAsks()
		_, err := f.svc.Reply(t.Context(), agent("boss"), mailapi.ReplyRequest{ID: q.ID, Body: "v2"})
		require.NoError(t, err)
		f.now = testNow.Add(time.Hour)
		assert.Empty(t, f.feed(t).Items)
	})
	t.Run("delivery follows the answer's state", func(t *testing.T) {
		f := newFeedFixture(t)
		q := f.tells(mail.Message{Kind: mail.KindQuestion, Body: "?"})
		sent, err := f.svc.Reply(t.Context(), thePerson, mailapi.ReplyRequest{ID: q.ID, Body: "ok", Workspace: "boss"})
		require.NoError(t, err)
		for state, want := range map[mail.State]string{
			mail.StateHeld: mailapi.DeliveryHeld, mail.StateDelivered: mailapi.DeliveryNotified, mail.StateRead: mailapi.DeliveryRead,
		} {
			detail := ""
			if state == mail.StateHeld {
				detail = "the agent is busy"
			}
			require.NoError(t, f.mem.receipt(t.Context(), "boss", mail.Receipt{ID: sent.ID, State: state, Detail: detail}))
			assert.Equal(t, want, f.feed(t).Items[0].Answer.Delivery)
			assert.Equal(t, detail, f.feed(t).Items[0].Answer.HeldReason)
		}
	})
	t.Run("open items come first, then newest, and old closed items drop off", func(t *testing.T) {
		f := newFeedFixture(t)
		read := f.tells(mail.Message{Body: "read"})
		a := f.tells(mail.Message{Body: "a"})
		b := f.tells(mail.Message{Body: "b"})
		require.NoError(t, f.mem.receipt(t.Context(), "boss", mail.Receipt{ID: read.ID, State: mail.StateRead, At: testNow}))
		got := f.feed(t)
		assert.Equal(t, []string{a.ID, b.ID, read.ID}, itemIDs(got))
		assert.Equal(t, mailapi.ClosedRead, *got.Items[2].Closed)
		assert.Equal(t, testNow, *got.Items[2].ClosedAt)
		f.now = testNow.Add(7*24*time.Hour + time.Second)
		assert.Equal(t, []string{a.ID, b.ID}, itemIDs(f.feed(t)))
	})
	t.Run("keeps 200 closed items and every open one", func(t *testing.T) {
		f := newFeedFixture(t)
		for range 1100 {
			m := f.tells(mail.Message{Body: "x"})
			require.NoError(t, f.mem.receipt(t.Context(), "boss", mail.Receipt{ID: m.ID, State: mail.StateRead, At: testNow}))
		}
		f.tells(mail.Message{Body: "open"})
		assert.Len(t, f.feed(t).Items, 201)
	})
	t.Run("a removed workspace's items are gone", func(t *testing.T) {
		f := newFeedFixture(t)
		f.tells(mail.Message{From: mail.Party{Kind: mail.PartyAgent, Workspace: "kid"}, Body: "x"})
		require.Len(t, f.feed(t).Items, 1)
		delete(f.tree.parents, "kid")
		assert.Empty(t, f.feed(t).Items)
	})
	t.Run("an item not found while a tree can't be read is not no_message", func(t *testing.T) {
		f := newFeedFixture(t)
		q := f.tells(mail.Message{Body: "x"})
		f.store.QueryFunc = func(ctx context.Context, root string, query mail.Query) ([]mail.Entry, error) {
			if root == "boss" {
				return nil, errors.New("damaged")
			}
			return f.mem.query(ctx, root, query)
		}
		_, err := f.svc.Item(t.Context(), thePerson, mailapi.ItemRequest{ID: q.ID})
		assertCode(t, err, mailapi.CodeInternal)
	})
	t.Run("long answers and many items keep the feed well under 16 MiB", func(t *testing.T) {
		f := newFeedFixture(t)
		long := strings.Repeat("\x01", mail.MaxBodyBytes)
		for range maxClosedItems {
			q := f.tells(mail.Message{Kind: mail.KindQuestion, Body: long})
			_, err := f.svc.Reply(t.Context(), thePerson, mailapi.ReplyRequest{ID: q.ID, Body: long, Workspace: "boss"})
			require.NoError(t, err)
		}
		got := f.feed(t)
		require.NotEmpty(t, got.Items)
		assert.Len(t, got.Items[0].Answer.Text, maxFeedBodyBytes)
		assert.True(t, got.Items[0].Truncated)
		size := func(feed mailapi.Feed) int {
			b, err := json.Marshal(feed)
			require.NoError(t, err)
			return len(b)
		}
		assert.Less(t, size(got), maxFeedBytes+1024)
		for range 1000 {
			f.tells(mail.Message{Body: long})
		}
		got = f.feed(t)
		assert.Len(t, got.Items, 1000, "every open item is listed, the closed ones make room")
		assert.Empty(t, got.Items[999].Body)
		assert.True(t, got.Items[999].Truncated)
		assert.Less(t, size(got), hardFeedBytes+1024)
	})
	t.Run("open items past the hard limit are counted in a warning", func(t *testing.T) {
		f := newFeedFixture(t)
		subject := strings.Repeat("\x01", maxTitleChars)
		for range 14000 {
			f.mem.addIn("boss", mail.Message{
				Kind: mail.KindNote, From: mail.Party{Kind: mail.PartyAgent, Workspace: "boss"},
				To: mail.Party{Kind: mail.PartyPerson}, Subject: subject, Body: "x",
			}, mail.StateQueued)
		}
		f.store.QueryFunc = func(ctx context.Context, root string, q mail.Query) ([]mail.Entry, error) {
			if root != "boss" || q.Party == "" {
				return nil, nil
			}
			return f.mem.query(ctx, root, q)
		}
		got := f.feed(t)
		require.Len(t, got.Warnings, 1)
		assert.Contains(t, got.Warnings[0], "aren't listed")
		b, err := json.Marshal(got)
		require.NoError(t, err)
		assert.Less(t, len(b), hardFeedBytes+1024)
	})
	t.Run("an unreadable tree is a warning, not a failure", func(t *testing.T) {
		f := newFeedFixture(t)
		f.tells(mail.Message{Body: "x"})
		f.store.QueryFunc = func(ctx context.Context, root string, q mail.Query) ([]mail.Entry, error) {
			if root == "other" {
				return nil, errors.New("damaged")
			}
			return f.mem.query(ctx, root, q)
		}
		got := f.feed(t)
		assert.Len(t, got.Items, 1)
		require.Len(t, got.Warnings, 1)
		assert.Contains(t, got.Warnings[0], "other")
	})
	t.Run("a snapshot lists the workspaces once", func(t *testing.T) {
		f := newFeedFixture(t)
		q := f.tells(mail.Message{Body: "x"})
		f.childAsks()
		f.feed(t)
		assert.Equal(t, 1, f.tree.snapshots)
		_, err := f.svc.Item(t.Context(), thePerson, mailapi.ItemRequest{ID: q.ID})
		require.NoError(t, err)
		assert.Equal(t, 2, f.tree.snapshots)
	})
	t.Run("a failed listing is an error, not an empty feed", func(t *testing.T) {
		f := newFeedFixture(t)
		q := f.tells(mail.Message{Body: "x"})
		f.tree.snapshotErr = errors.New("disk")
		_, err := f.svc.Feed(t.Context(), thePerson, mailapi.FeedRequest{})
		assertCode(t, err, mailapi.CodeInternal)
		_, err = f.svc.Item(t.Context(), thePerson, mailapi.ItemRequest{ID: q.ID})
		assertCode(t, err, mailapi.CodeInternal)
	})
	t.Run("only an agent's own question up this machine's tree becomes the person's", func(t *testing.T) {
		kid := mail.Party{Kind: mail.PartyAgent, Workspace: "kid"}
		boss := mail.Party{Kind: mail.PartyAgent, Workspace: "boss"}
		for name, m := range map[string]mail.Message{
			"a parent's question to its child":    {From: boss, To: kid},
			"a question from ws":                  {From: mail.Party{Kind: mail.PartyWS, Workspace: "kid"}, To: boss},
			"a question from another environment": {From: mail.Party{Kind: mail.PartyAgent, Workspace: "kid", Environment: "box"}, To: boss},
			"a question to another environment":   {From: kid, To: mail.Party{Kind: mail.PartyAgent, Workspace: "boss", Environment: "box"}},
		} {
			f := newFeedFixture(t)
			m.Kind, m.Body = mail.KindQuestion, "?"
			f.mem.addIn("boss", m, mail.StateQueued)
			f.now = testNow.Add(time.Hour)
			assert.Empty(t, f.feed(t).Items, name)
		}
	})
	t.Run("a question to the person marked read stays open", func(t *testing.T) {
		f := newFeedFixture(t)
		q := f.tells(mail.Message{Kind: mail.KindQuestion, Body: "?"})
		require.NoError(t, f.mem.receipt(t.Context(), "boss", mail.Receipt{ID: q.ID, State: mail.StateRead, At: testNow}))
		got := f.feed(t).Items
		require.Len(t, got, 1)
		assert.True(t, got[0].Open)
		assert.Nil(t, got[0].Closed)
	})
	t.Run("an item closes as expired at its expiry time", func(t *testing.T) {
		f := newFeedFixture(t)
		at := testNow.Add(time.Minute)
		f.tells(mail.Message{Kind: mail.KindQuestion, Body: "?", ExpiresAt: &at})
		f.now = at.Add(-time.Nanosecond)
		assert.True(t, f.feed(t).Items[0].Open)
		f.now = at
		got := f.feed(t).Items[0]
		assert.False(t, got.Open)
		assert.Equal(t, mailapi.ClosedExpired, *got.Closed)
		assert.Equal(t, at, *got.ClosedAt)
	})
	t.Run("an item whose state is expired is closed", func(t *testing.T) {
		f := newFeedFixture(t)
		q := f.tells(mail.Message{Kind: mail.KindQuestion, Body: "?"})
		require.NoError(t, f.mem.receipt(t.Context(), "boss", mail.Receipt{ID: q.ID, State: mail.StateExpired, At: testNow}))
		got := f.feed(t).Items[0]
		assert.False(t, got.Open)
		assert.Equal(t, mailapi.ClosedExpired, *got.Closed)
		assert.Equal(t, testNow, *got.ClosedAt)
	})
	t.Run("newest first, and ties by id", func(t *testing.T) {
		f := newFeedFixture(t)
		f.mem.now = func() time.Time { return f.now }
		f.tells(mail.Message{ID: "old", Body: "x"})
		f.now = testNow.Add(time.Minute)
		f.tells(mail.Message{ID: "tie-b", Body: "x"})
		f.tells(mail.Message{ID: "tie-a", Body: "x"})
		f.now = testNow.Add(2 * time.Minute)
		f.mem.addIn("other", mail.Message{
			ID: "new", Kind: mail.KindNote, From: mail.Party{Kind: mail.PartyAgent, Workspace: "other"},
			To: mail.Party{Kind: mail.PartyPerson}, Body: "x",
		}, mail.StateDelivered)
		assert.Equal(t, []string{"new", "tie-a", "tie-b", "old"}, itemIDs(f.feed(t)))
	})
	t.Run("says why an action can't be allowed", func(t *testing.T) {
		f := newFeedFixture(t)
		f.tells(mail.Message{
			From: mail.Party{Kind: mail.PartyWS, Workspace: "boss"}, Body: "x",
			Data: jsontext.Value(`{"type":"blocked_action","tool":"Bash","allow_refused":"too long"}`),
		})
		assert.Equal(t, &mailapi.FeedBlocked{Tool: "Bash", Command: "x", AllowRefused: "too long"}, f.feed(t).Items[0].Blocked)
	})
}

// blocked starts a feed that waits for something other than have.
func blocked(t *testing.T, svc *Service, have string) <-chan mailapi.Feed {
	t.Helper()
	out := make(chan mailapi.Feed, 1)
	go func() {
		got, err := svc.Feed(t.Context(), thePerson, mailapi.FeedRequest{Version: have, WaitMS: 30000})
		assert.NoError(t, err)
		out <- got
	}()
	synctest.Wait()
	return out
}

func ended(ch <-chan mailapi.Feed) bool {
	synctest.Wait()
	return len(ch) > 0
}

// runs makes the fake tree report id as an agent of runner that has, or hasn't, ended.
func (f *feedFixture) runs(id, runner string, ended bool) {
	f.tree.runners, f.tree.ended = map[string]string{id: runner}, map[string]bool{id: ended}
}

// read records a read receipt of id in boss's tree by c.
func (f *feedFixture) read(t *testing.T, c Identity, id string) error {
	t.Helper()
	_, err := f.svc.Receipt(t.Context(), c, mailapi.ReceiptRequest{IDs: []string{id}, State: "read", Workspace: "boss"})
	return err
}

func TestServiceFeed_runners(t *testing.T) {
	t.Run("an item has its agent's runner and whether it has ended", func(t *testing.T) {
		for _, c := range []struct {
			runner string
			ended  bool
		}{{"claude", false}, {"claude-headless", false}, {"claude-headless", true}, {"ws", false}, {"ws", true}} {
			f := newFeedFixture(t)
			f.runs("boss", c.runner, c.ended)
			f.tells(mail.Message{Body: "hi"})
			got := f.feed(t).Items[0]
			assert.Equal(t, c.runner, got.Runner, c)
			assert.Equal(t, c.ended, got.AgentEnded, c)
			assert.True(t, got.Open, "only a question depends on whether its agent has ended: %v", c)
		}
	})
	t.Run("a delivered answer is read for all but claude", func(t *testing.T) {
		for runner, want := range map[string]string{
			"claude": mailapi.DeliveryNotified, "claude-headless": mailapi.DeliveryRead, "ws": mailapi.DeliveryRead,
		} {
			f := newFeedFixture(t)
			f.runs("boss", runner, false)
			q := f.tells(mail.Message{Kind: mail.KindQuestion, Body: "?"})
			sent, err := f.svc.Reply(t.Context(), thePerson, mailapi.ReplyRequest{ID: q.ID, Body: "ok", Workspace: "boss"})
			require.NoError(t, err)
			require.NoError(t, f.mem.receipt(t.Context(), "boss", mail.Receipt{ID: sent.ID, State: mail.StateDelivered}))
			assert.Equal(t, want, f.feed(t).Items[0].Answer.Delivery, runner)
		}
	})
	t.Run("an ended agent's question stays open until the person reads it", func(t *testing.T) {
		f := newFeedFixture(t)
		f.runs("boss", "ws", true)
		q := f.tells(mail.Message{Kind: mail.KindQuestion, Body: "?"})
		assert.True(t, f.feed(t).Items[0].Open)
		assertCode(t, f.read(t, agent("boss"), q.ID), mailapi.CodeNotInTree)
		assertCode(t, f.read(t, agent("kid"), q.ID), mailapi.CodeNotInTree)
		assert.True(t, f.feed(t).Items[0].Open)
		f.now = testNow.Add(time.Minute)
		require.NoError(t, f.read(t, thePerson, q.ID))
		got := f.feed(t).Items[0]
		assert.False(t, got.Open)
		require.NotNil(t, got.Closed)
		assert.Equal(t, mailapi.ClosedRead, *got.Closed)
		assert.Equal(t, f.now, *got.ClosedAt)
	})
	t.Run("an ended agent's approval request marked read stays open: only a question closes", func(t *testing.T) {
		f := newFeedFixture(t)
		f.runs("boss", "ws", true)
		a := f.tells(mail.Message{Kind: mail.KindApprovalRequest, Subject: "Run it?"})
		require.NoError(t, f.read(t, thePerson, a.ID))
		assert.True(t, f.feed(t).Items[0].Open)
	})
	t.Run("a live agent's question marked read stays open and can be answered", func(t *testing.T) {
		f := newFeedFixture(t)
		f.runs("boss", "ws", false)
		q := f.tells(mail.Message{Kind: mail.KindQuestion, Body: "?"})
		require.NoError(t, f.read(t, thePerson, q.ID))
		assert.True(t, f.feed(t).Items[0].Open)
		_, err := f.svc.Reply(t.Context(), thePerson, mailapi.ReplyRequest{ID: q.ID, Body: "ok", Workspace: "boss"})
		require.NoError(t, err)
	})
	t.Run("an ended child's open question isn't listed", func(t *testing.T) {
		f := newFeedFixture(t)
		f.runs("kid", "claude-headless", true)
		f.childAsks()
		f.now = testNow.Add(time.Hour)
		assert.Empty(t, f.feed(t).Items)
	})
	t.Run("a child's question answered before it ended is listed", func(t *testing.T) {
		f := newFeedFixture(t)
		q := f.childAsks()
		f.now = testNow.Add(11 * time.Minute)
		f.mem.now = f.svc.clock
		_, err := f.svc.Reply(t.Context(), thePerson, mailapi.ReplyRequest{ID: q.ID, Body: "v2", Workspace: "kid"})
		require.NoError(t, err)
		f.runs("kid", "ws", true)
		got := f.feed(t).Items
		require.Len(t, got, 1)
		assert.Equal(t, q.ID, got[0].ID)
		assert.True(t, got[0].AgentEnded)
		assert.Equal(t, "ws", got[0].Runner)
	})
}

func TestServiceFeed_wait(t *testing.T) {
	// bubble gives a fixture whose clock is the bubble's, starting at testNow.
	bubble := func(t *testing.T) *feedFixture {
		t.Helper()
		f := newFeedFixture(t)
		start := time.Now()
		f.svc.clock = func() time.Time { return testNow.Add(time.Since(start)) }
		return f
	}
	t.Run("a child's question wakes a blocked feed at 10 minutes", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			f := bubble(t)
			f.childAsks()
			time.Sleep(10*time.Minute - 10*time.Second)
			have := f.feed(t).Version
			out := blocked(t, f.svc, have)
			time.Sleep(10*time.Second - time.Millisecond)
			assert.False(t, ended(out))
			time.Sleep(time.Millisecond)
			require.True(t, ended(out))
			assert.Len(t, (<-out).Items, 1)
		})
	})
	t.Run("a receipt alone wakes the feed", func(t *testing.T) {
		for _, state := range []mail.State{mail.StateRead, mail.StateCancelled, mail.StateHeld} {
			synctest.Test(t, func(t *testing.T) {
				f := bubble(t)
				q := f.tells(mail.Message{Kind: mail.KindQuestion, Body: "?"})
				sent, err := f.svc.Reply(t.Context(), thePerson, mailapi.ReplyRequest{ID: q.ID, Body: "ok", Workspace: "boss"})
				require.NoError(t, err)
				n := f.tells(mail.Message{Body: "n"})
				id := n.ID
				if state == mail.StateHeld {
					id = sent.ID
				}
				out := blocked(t, f.svc, f.feed(t).Version)
				require.NoError(t, f.svc.changes.Receipt(t.Context(), "boss", mail.Receipt{ID: id, State: state, At: testNow}))
				assert.True(t, ended(out), state)
			})
		}
	})
	t.Run("a write that changes nothing in the feed keeps waiting until the end", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			f := bubble(t)
			have := f.feed(t).Version
			out := blocked(t, f.svc, have)
			_, err := f.svc.Send(t.Context(), agent("boss"), mailapi.SendRequest{To: "kid", Body: "go"})
			require.NoError(t, err)
			assert.False(t, ended(out))
			time.Sleep(30 * time.Second)
			require.True(t, ended(out))
			assert.Equal(t, have, (<-out).Version)
			assert.Zero(t, f.svc.polls.active(mailapi.KindPerson))
		})
	})
	t.Run("wakes at the oldest unlisted child question's 10 minutes", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			f := bubble(t)
			// Stored neither oldest first nor oldest last.
			for _, age := range []time.Duration{2 * time.Minute, 3 * time.Minute, time.Minute} {
				f.mem.now = func() time.Time { return testNow.Add(-age) }
				f.childAsks()
			}
			// The oldest turns 10 minutes old 7 minutes from now.
			time.Sleep(7*time.Minute - 10*time.Second)
			out := blocked(t, f.svc, f.feed(t).Version)
			time.Sleep(10*time.Second - time.Millisecond)
			assert.False(t, ended(out))
			time.Sleep(time.Millisecond)
			require.True(t, ended(out))
			assert.Len(t, (<-out).Items, 1)
		})
	})
	t.Run("a write during the snapshot is not lost", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			f := bubble(t)
			have := f.feed(t).Version
			wrote := false
			f.store.QueryFunc = func(ctx context.Context, root string, q mail.Query) ([]mail.Entry, error) {
				got, err := f.mem.query(ctx, root, q)
				if !wrote {
					wrote = true
					_, werr := f.svc.changes.Append(ctx, "boss", mail.Message{
						Kind: mail.KindNote, From: mail.Party{Kind: mail.PartyAgent, Workspace: "boss"},
						To: mail.Party{Kind: mail.PartyPerson}, Body: "late",
					})
					assert.NoError(t, werr)
				}
				return got, err
			}
			out := blocked(t, f.svc, have)
			require.True(t, ended(out))
			assert.Len(t, (<-out).Items, 1)
		})
	})
	t.Run("another version returns at once", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			f := bubble(t)
			assert.True(t, ended(blocked(t, f.svc, "old")))
		})
	})
}

// benchService has 200 roots with 50 messages each in real logs.
func benchService(b *testing.B) *Service {
	b.Helper()
	dir := b.TempDir()
	tree := &fakeTree{parents: map[string]string{}, envs: map[string]string{}}
	for w := range 200 {
		root := fmt.Sprintf("ws-%03d", w)
		tree.parents[root] = ""
		var log []byte
		for i := range 50 {
			m := mail.Message{
				V: mail.Version, ID: fmt.Sprintf("m-%03d-%02d", w, i), Seq: int64(i + 1), Kind: mail.KindNote,
				From: mail.Party{Kind: mail.PartyAgent, Workspace: root}, To: mail.Party{Kind: mail.PartyPerson},
				Body: strings.Repeat("some text ", 50), CreatedAt: testNow,
			}
			line, err := json.Marshal(map[string]any{"message": m})
			require.NoError(b, err)
			log = append(append(log, line...), '\n')
		}
		require.NoError(b, os.MkdirAll(filepath.Join(dir, root, "mail"), 0o700))
		require.NoError(b, os.WriteFile(filepath.Join(dir, root, "mail", "log.jsonl"), log, 0o600))
	}
	return New(mail.NewFileStore(dir, nil), tree, &NotifierMock{}, func() time.Time { return testNow })
}

func BenchmarkServiceFeed(b *testing.B) {
	svc := benchService(b)
	got, err := svc.Feed(b.Context(), thePerson, mailapi.FeedRequest{})
	require.NoError(b, err)
	require.Len(b, got.Items, 10000)
	for b.Loop() {
		_, err = svc.Feed(b.Context(), thePerson, mailapi.FeedRequest{})
		require.NoError(b, err)
	}
}

func TestServiceFeed_unreadableRecord(t *testing.T) {
	// unreadable makes kid's session record unreadable from now on.
	unreadable := func(t *testing.T, f *allowFixture) {
		t.Helper()
		tree, ok := f.svc.tree.(*fakeTree)
		require.True(t, ok)
		tree.unreadable = map[string]bool{"kid": true}
	}
	t.Run("a spent item still says the approval may have been sent", func(t *testing.T) {
		f := newAllowFixture(t)
		item := f.block(t, bash("ls", ""))
		f.typer.err = errors.New("broken pipe")
		_, err := f.allow(t, &item)
		require.NoError(t, err)
		f.at(t, 0)
		unreadable(t, f)
		f.spent(t, &item)
		_, err = f.allow(t, &item)
		require.ErrorContains(t, err, item.ID+" was approved already")
		f.dismiss(t, &item)
		got := f.item(t, item.ID).Blocked
		assert.False(t, got.Allow)
		assert.Equal(t, "maybe_sent", got.AllowRefused)
		assert.Empty(t, got.Delivery)
	})
	t.Run("a pending approval still says where it has got to", func(t *testing.T) {
		f := newAllowFixture(t)
		item := f.block(t, bash("ls", ""))
		f.typer.err = refusal{reason: "a dialog is open", retry: true}
		_, err := f.allow(t, &item)
		require.NoError(t, err)
		unreadable(t, f)
		got := f.item(t, item.ID).Blocked
		assert.False(t, got.Allow)
		assert.Empty(t, got.AllowRefused)
		assert.Equal(t, "waiting", got.Delivery)
		f.at(t, 0)
		got = f.item(t, item.ID).Blocked
		assert.False(t, got.Allow)
		assert.Empty(t, got.AllowRefused)
		assert.Equal(t, "held", got.Delivery)
		assert.Equal(t, "a dialog is open", got.HeldReason)
		_, err = f.allow(t, &item)
		require.ErrorContains(t, err, item.ID+" can't be allowed from here (unreadable_record)")
	})
	t.Run("any other item is unreadable_record", func(t *testing.T) {
		f := newAllowFixture(t)
		item := f.block(t, bash("ls", ""))
		unreadable(t, f)
		got := f.item(t, item.ID).Blocked
		assert.False(t, got.Allow)
		assert.Equal(t, "unreadable_record", got.AllowRefused)
		assert.Empty(t, got.Delivery)
	})
}
