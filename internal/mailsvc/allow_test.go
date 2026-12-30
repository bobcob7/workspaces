package mailsvc

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/claude"
	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
)

type allowFixture struct {
	*typistFixture
	svc *Service
}

func newAllowFixture(t *testing.T) *allowFixture {
	t.Helper()
	f := &allowFixture{typistFixture: newTypistFixture(t)}
	f.serve()
	return f
}

func (f *allowFixture) serve() {
	f.svc = New(f.store, newTree(), &NotifierMock{NotifyFunc: func(string) {}}, f.clock.Now, WithPerson())
}

func bash(command, toolUse string) *mailapi.Blocked {
	return &mailapi.Blocked{Tool: "Bash", Command: command, Reason: "[Irreversible]", ToolUseID: toolUse}
}

func (f *allowFixture) report(t *testing.T, b *mailapi.Blocked) (mailapi.Sent, error) {
	t.Helper()
	return f.svc.Report(t.Context(), agent("kid"), mailapi.ReportRequest{Type: mailapi.ItemBlockedAction, Blocked: b})
}

func (f *allowFixture) block(t *testing.T, b *mailapi.Blocked) mailapi.FeedItem {
	t.Helper()
	sent, err := f.report(t, b)
	require.NoError(t, err)
	return f.item(t, sent.ID)
}

func (f *allowFixture) item(t *testing.T, id string) mailapi.FeedItem {
	t.Helper()
	got, err := f.svc.Item(t.Context(), thePerson, mailapi.ItemRequest{ID: id})
	require.NoError(t, err)
	return got
}

func (f *allowFixture) allow(t *testing.T, item *mailapi.FeedItem) (mailapi.Sent, error) {
	t.Helper()
	require.NotNil(t, item.Blocked)
	return f.svc.Allow(t.Context(), thePerson, mailapi.AllowRequest{ID: item.ID, SHA256: item.Blocked.CommandSHA256})
}

// spent asserts item is shown as maybe typed, and can't be allowed.
func (f *allowFixture) spent(t *testing.T, item *mailapi.FeedItem) {
	t.Helper()
	got := f.item(t, item.ID)
	assert.True(t, got.Open)
	assert.False(t, got.Blocked.Allow)
	assert.Equal(t, "maybe_sent", got.Blocked.AllowRefused)
	assert.Equal(t, "held", got.Blocked.Delivery)
	assert.Contains(t, got.Blocked.HeldReason, "it may have been typed already")
	_, err := f.allow(t, item)
	assertCode(t, err, mailapi.CodeUsage)
	assert.Empty(t, f.store.pendingApprovals())
}

// dismiss marks item read, as the apps' Dismiss button does.
func (f *allowFixture) dismiss(t *testing.T, item *mailapi.FeedItem) {
	t.Helper()
	_, err := f.svc.Receipt(t.Context(), thePerson, mailapi.ReceiptRequest{IDs: []string{item.ID}, State: "read", Workspace: item.Workspace})
	require.NoError(t, err)
}

// failingReceipts is a Store that writes no receipt.
type failingReceipts struct{ Store }

func (*failingReceipts) Receipt(context.Context, string, mail.Receipt) error {
	return errors.New("disk full")
}

// nothingSent asserts no approval waits and, however long the typist runs, nothing is typed.
func (f *allowFixture) nothingSent(t *testing.T) {
	t.Helper()
	assert.Empty(t, f.store.pendingApprovals())
	f.follow(t, time.Minute)
	assert.Empty(t, f.typer.got())
}

func TestAllowRefused(t *testing.T) {
	t.Parallel()
	ok := bash("git push --force", "")
	exact := strings.Repeat("a", 32<<10)
	for name, c := range map[string]struct {
		b      *mailapi.Blocked
		before []mail.Entry
		want   string
	}{
		"a plain command":             {b: ok},
		"newlines and tabs":           {b: bash("a\n\tb \"é\" 👍", "")},
		"exactly 32 KiB":              {b: bash(exact, "")},
		"another tool":                {b: &mailapi.Blocked{Tool: "Write", Command: "{}", Subagent: true}, want: "not_bash"},
		"a subagent":                  {b: &mailapi.Blocked{Tool: "Bash", Command: exact + "a", Subagent: true}, want: "subagent"},
		"one byte over 32 KiB":        {b: bash(exact+"a", ""), want: "too_long"},
		"the end of a paste":          {b: bash("echo \x1b[201~", ""), want: "hidden_characters"},
		"a CR":                        {b: bash("echo a\rrm b", ""), want: "hidden_characters"},
		"a bidirectional control":     {b: bash("echo \u202e", ""), want: "hidden_characters"},
		"an isolate":                  {b: bash("echo \u2066", ""), want: "hidden_characters"},
		"a zero-width space":          {b: bash("echo a\u200bb", ""), want: "hidden_characters"},
		"a line separator":            {b: bash("echo a\u2028b", ""), want: "hidden_characters"},
		"a filler Claude drops":       {b: bash("echo \u3164", ""), want: "hidden_characters"},
		"a decomposed letter":         {b: bash("echo e\u0301", ""), want: "hidden_characters"},
		"invalid UTF-8":               {b: bash("echo \xff", ""), want: "hidden_characters"},
		"the reviewer couldn't run":   {b: &mailapi.Blocked{Tool: "Bash", Command: "ls", Reason: "Auto mode could not evaluate this"}, want: "no_reviewer"},
		"no classifier":               {b: &mailapi.Blocked{Tool: "Bash", Command: "ls", Reason: "x: Classifier unavailable"}, want: "no_reviewer"},
		"allowed before":              {b: ok, before: []mail.Entry{approvedItem(ok.Command)}, want: "blocked_again"},
		"another command than before": {b: ok, before: []mail.Entry{approvedItem("ls")}},
		"allowed before the last":     {b: ok, before: []mail.Entry{approvedItem(ok.Command), approvedItem("ls")}},
		"allowed last":                {b: ok, before: []mail.Entry{approvedItem("ls"), approvedItem(ok.Command)}, want: "blocked_again"},
		"may have been typed, ever":   {b: ok, before: []mail.Entry{spentItem(ok.Command), approvedItem("ls")}, want: "blocked_again"},
		"a no-break space":            {b: bash("true\u00a0# ; rm x", ""), want: "hidden_characters"},
		"an ideographic space":        {b: bash("a\u3000b", ""), want: "hidden_characters"},
		"a narrow no-break space":     {b: bash("a\u202fb", ""), want: "hidden_characters"},
		"blank braille":               {b: bash("a\u2800b", ""), want: "hidden_characters"},
		"a variation selector":        {b: bash("a\ufe0f", ""), want: "hidden_characters"},
		"a selector supplement":       {b: bash("a\U000e0100", ""), want: "hidden_characters"},
		"private use":                 {b: bash("a\ue000", ""), want: "hidden_characters"},
		"unassigned":                  {b: bash("a\u0378", ""), want: "hidden_characters"},
		"a joiner":                    {b: bash("a\u200db", ""), want: "hidden_characters"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, allowRefused(c.b, c.before))
		})
	}
}

func approvedItem(command string) mail.Entry {
	return mail.Entry{Body: command, State: mail.StateRead, Detail: allowedDetail}
}

func spentItem(command string) mail.Entry {
	return mail.Entry{Body: command, State: mail.StateHeld, Detail: spentDetail("x")}
}

// Every command allowRefused accepts is typed byte for byte.
func TestApprovalText_isTypedWhole(t *testing.T) {
	t.Parallel()
	check := func(command string) {
		if allowRefused(bash(command, ""), nil) == "" {
			require.Equal(t, approvalText(command), claude.Sanitize(approvalText(command)), "%q", command)
		}
	}
	for r := rune(0); r <= 0x10ffff; r++ {
		check(string(r))
		check("a" + string(r) + "b")
	}
	check("a\r\nb")
	check("trailing \n\n")
}

func TestService_Allow_refusals(t *testing.T) {
	t.Parallel()
	for name, b := range map[string]*mailapi.Blocked{
		"not_bash":          {Tool: "Write", Command: `{"file_path":"/etc/x"}`},
		"subagent":          {Tool: "Bash", Command: "ls", Subagent: true},
		"too_long":          bash(strings.Repeat("a", 32<<10+1), ""),
		"hidden_characters": bash("echo \x1b[201~", ""),
		"no_reviewer":       {Tool: "Bash", Command: "ls", Reason: "Classifier unavailable"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newAllowFixture(t)
			item := f.block(t, b)
			assert.False(t, item.Blocked.Allow)
			assert.Equal(t, name, item.Blocked.AllowRefused)
			if name == "too_long" {
				assert.Len(t, item.Blocked.Command, 32<<10)
				assert.True(t, strings.HasSuffix(item.Blocked.Command, "[cut by ws]"))
			}
			_, err := f.allow(t, &item)
			assertCode(t, err, mailapi.CodeUsage)
			f.nothingSent(t)
		})
	}
	t.Run("a command of exactly 32 KiB of newlines and quotes is stored whole", func(t *testing.T) {
		t.Parallel()
		f := newAllowFixture(t)
		command := strings.Repeat("\"\n", 16<<10)
		item := f.block(t, bash(command, ""))
		assert.Equal(t, command, item.Blocked.Command)
		assert.True(t, item.Blocked.Allow)
		assert.Empty(t, item.Body)
		feed, err := f.svc.Feed(t.Context(), thePerson, mailapi.FeedRequest{})
		require.NoError(t, err)
		require.Len(t, feed.Items, 1)
		assert.Equal(t, command, feed.Items[0].Blocked.Command)
		assert.False(t, feed.Items[0].Truncated)
	})
	t.Run("a wrong hash", func(t *testing.T) {
		t.Parallel()
		f := newAllowFixture(t)
		item := f.block(t, bash("ls", ""))
		_, err := f.svc.Allow(t.Context(), thePerson, mailapi.AllowRequest{ID: item.ID, SHA256: commandHash("rm")})
		assertCode(t, err, mailapi.CodeUsage)
		f.nothingSent(t)
	})
	t.Run("a newer blocked action refuses the older button, with either hash", func(t *testing.T) {
		t.Parallel()
		f := newAllowFixture(t)
		old := f.block(t, bash("ls", "1"))
		newer := f.block(t, bash("rm x", "2"))
		_, err := f.allow(t, &old)
		assertCode(t, err, mailapi.CodeNotAQuestion)
		_, err = f.svc.Allow(t.Context(), thePerson, mailapi.AllowRequest{ID: old.ID, SHA256: newer.Blocked.CommandSHA256})
		assertCode(t, err, mailapi.CodeNotAQuestion)
		f.nothingSent(t)
	})
	t.Run("an agent, a bound process, an unknown id and an ordinary message", func(t *testing.T) {
		t.Parallel()
		f := newAllowFixture(t)
		item := f.block(t, bash("ls", ""))
		req := mailapi.AllowRequest{ID: item.ID, SHA256: item.Blocked.CommandSHA256}
		_, err := f.svc.Allow(t.Context(), agent("kid"), req)
		assertCode(t, err, mailapi.CodePersonOnly)
		_, err = f.svc.Allow(t.Context(), Identity{Kind: mailapi.KindPerson, Bound: true}, req)
		assertCode(t, err, mailapi.CodePersonOnly)
		_, err = f.svc.Allow(t.Context(), thePerson, mailapi.AllowRequest{ID: "m-none", SHA256: req.SHA256})
		assertCode(t, err, mailapi.CodeNoMessage)
		forged, err := f.svc.Send(t.Context(), agent("boss"), mailapi.SendRequest{
			To: "person", Kind: "note", Body: "ls", Data: []byte(`{"type":"blocked_action","allow":true,"command_sha256":"` + req.SHA256 + `"}`),
		})
		require.NoError(t, err)
		_, err = f.svc.Allow(t.Context(), thePerson, mailapi.AllowRequest{ID: forged.ID, SHA256: req.SHA256})
		assertCode(t, err, mailapi.CodeUsage)
		f.nothingSent(t)
	})
	t.Run("an item marked read is closed", func(t *testing.T) {
		t.Parallel()
		f := newAllowFixture(t)
		item := f.block(t, bash("ls", ""))
		_, err := f.svc.Receipt(t.Context(), thePerson, mailapi.ReceiptRequest{IDs: []string{item.ID}, State: "read", Workspace: "kid"})
		require.NoError(t, err)
		_, err = f.allow(t, &item)
		assertCode(t, err, mailapi.CodeNotAQuestion)
		f.nothingSent(t)
	})
}

func TestService_Allow_noTerminal(t *testing.T) {
	for _, runner := range []string{"claude-headless", "ws"} {
		t.Run(runner+" is never offered Allow", func(t *testing.T) {
			f := newAllowFixture(t)
			tree, ok := f.svc.tree.(*fakeTree)
			require.True(t, ok)
			tree.runners = map[string]string{"kid": runner}
			item := f.block(t, bash("rm -r build", "t1"))
			assert.False(t, item.Blocked.Allow)
			assert.Equal(t, "no_terminal", item.Blocked.AllowRefused)
			_, err := f.allow(t, &item)
			assertCode(t, err, mailapi.CodeUsage)
			require.ErrorContains(t, err, item.ID+" can't be allowed from here (no_terminal): send the agent a message instead")
			f.nothingSent(t)
		})
	}
}

func TestService_Allow_unreadableRecord(t *testing.T) {
	f := newAllowFixture(t)
	tree, ok := f.svc.tree.(*fakeTree)
	require.True(t, ok)
	tree.unreadable = map[string]bool{"kid": true}
	item := f.block(t, bash("rm -r build", "t1"))
	assert.False(t, item.Blocked.Allow)
	assert.Equal(t, "unreadable_record", item.Blocked.AllowRefused)
	_, err := f.allow(t, &item)
	assertCode(t, err, mailapi.CodeUsage)
	require.ErrorContains(t, err, item.ID+" can't be allowed from here (unreadable_record)")
	f.nothingSent(t)
}

func TestTypist_approvals(t *testing.T) {
	t.Parallel()
	t.Run("tapping twice types once, before any answer notice, and closes the item as allowed", func(t *testing.T) {
		t.Parallel()
		f := newAllowFixture(t)
		f.answer(t, "kid", personParty(), "yes")
		item := f.block(t, bash("git push --force", ""))
		first, err := f.allow(t, &item)
		require.NoError(t, err)
		assert.False(t, first.Duplicate)
		second, err := f.allow(t, &item)
		require.NoError(t, err)
		assert.True(t, second.Duplicate)
		assert.Equal(t, "waiting", f.item(t, item.ID).Blocked.Delivery)
		f.at(t, 5*time.Second)
		assert.Equal(t, []typed{
			{"kid", "I approve the action that was just blocked. Run it once:\ngit push --force"}, {"kid", answerNotice},
		}, f.typer.got())
		got := f.item(t, item.ID)
		require.NotNil(t, got.Closed)
		assert.Equal(t, mailapi.ClosedAllowed, *got.Closed)
		assert.Empty(t, got.Blocked.Delivery)
		_, err = f.allow(t, &item)
		assertCode(t, err, mailapi.CodeNotAQuestion)
		f.follow(t, time.Hour)
		assert.Len(t, f.typer.got(), 2)
		assert.False(t, f.typist.Pending())
		again := f.block(t, bash("git push --force", "other"))
		assert.Equal(t, "blocked_again", again.Blocked.AllowRefused)
	})
	t.Run("a restart between the tap and the typing types nothing", func(t *testing.T) {
		t.Parallel()
		f := newAllowFixture(t)
		item := f.block(t, bash("ls", ""))
		_, err := f.allow(t, &item)
		require.NoError(t, err)
		f.restart()
		f.serve()
		f.follow(t, time.Hour)
		assert.Empty(t, f.typer.got())
		assert.True(t, f.item(t, item.ID).Open)
	})
	t.Run("a dialog is retried every 30 s for 10 minutes, then the button is back", func(t *testing.T) {
		t.Parallel()
		f := newAllowFixture(t)
		item := f.block(t, bash("ls", ""))
		f.typer.err = refusal{reason: "a dialog is open", retry: true}
		_, err := f.allow(t, &item)
		require.NoError(t, err)
		f.at(t, 0)
		assert.True(t, f.typist.Pending())
		held := f.item(t, item.ID).Blocked
		assert.Equal(t, "held", held.Delivery)
		assert.Equal(t, "a dialog is open", held.HeldReason)
		f.follow(t, time.Hour)
		assert.Len(t, f.typer.got(), 20)
		assert.False(t, f.typist.Pending())
		got := f.item(t, item.ID)
		assert.True(t, got.Open)
		assert.Empty(t, got.Blocked.Delivery)
		_, err = f.allow(t, &got)
		require.NoError(t, err)
	})
	for name, failure := range map[string]error{
		"text Claude didn't record": refusal{reason: "Claude didn't record it"},
		"an unexplained failure":    errors.New("broken pipe"),
	} {
		t.Run(name+" may have arrived, so it is never offered or typed again", func(t *testing.T) {
			t.Parallel()
			f := newAllowFixture(t)
			item := f.block(t, bash("ls", ""))
			f.typer.err = failure
			_, err := f.allow(t, &item)
			require.NoError(t, err)
			f.at(t, 0)
			f.spent(t, &item)
			f.follow(t, time.Hour)
			f.spent(t, &item)
			f.restart()
			f.serve()
			f.spent(t, &item)
			assert.Len(t, f.typer.got(), 1)
			again := f.block(t, bash("ls", "again"))
			assert.Equal(t, "blocked_again", again.Blocked.AllowRefused)
		})
	}
	t.Run("a daemon that dies while typing leaves the approval spent", func(t *testing.T) {
		t.Parallel()
		f := newAllowFixture(t)
		item := f.block(t, bash("ls", ""))
		_, err := f.allow(t, &item)
		require.NoError(t, err)
		approvals := f.store.pendingApprovals()
		require.Len(t, approvals, 1)
		require.True(t, f.typist.begin(t.Context(), &approvals[0]))
		f.restart()
		f.serve()
		f.spent(t, &item)
	})
	t.Run("a typed approval whose receipt can't be written is not offered again", func(t *testing.T) {
		t.Parallel()
		f := newAllowFixture(t)
		item := f.block(t, bash("ls", ""))
		_, err := f.allow(t, &item)
		require.NoError(t, err)
		f.typist.store = f.store
		f.typist.typer = funcTyper(func(context.Context, string) error {
			f.store.Store = &failingReceipts{Store: f.disk}
			return nil
		})
		f.at(t, 0)
		f.store.Store = f.disk
		f.spent(t, &item)
	})
	t.Run("nothing is typed when it can't first be recorded", func(t *testing.T) {
		t.Parallel()
		f := newAllowFixture(t)
		item := f.block(t, bash("ls", ""))
		_, err := f.allow(t, &item)
		require.NoError(t, err)
		f.store.Store = &failingReceipts{Store: f.disk}
		f.at(t, 0)
		assert.Empty(t, f.typer.got())
		f.store.Store = f.disk
		f.at(t, notTypedDelay)
		assert.Len(t, f.typer.got(), 1)
	})
	t.Run("an item dismissed after the tap is never typed", func(t *testing.T) {
		t.Parallel()
		f := newAllowFixture(t)
		item := f.block(t, bash("ls", ""))
		f.typer.err = refusal{reason: "a dialog is open", retry: true}
		_, err := f.allow(t, &item)
		require.NoError(t, err)
		f.at(t, 0)
		f.dismiss(t, &item)
		f.typer.err = nil
		f.follow(t, time.Hour)
		assert.Len(t, f.typer.got(), 1)
		assert.Empty(t, f.store.pendingApprovals())
		got := f.item(t, item.ID)
		assert.False(t, got.Open)
		assert.Equal(t, mailapi.ClosedRead, *got.Closed)
		again := f.block(t, bash("ls", "again"))
		assert.True(t, again.Blocked.Allow, "nothing was typed")
	})
	t.Run("a dismissed item that may have been typed stays remembered", func(t *testing.T) {
		t.Parallel()
		f := newAllowFixture(t)
		item := f.block(t, bash("ls", ""))
		f.typer.err = errors.New("broken pipe")
		_, err := f.allow(t, &item)
		require.NoError(t, err)
		f.at(t, 0)
		f.dismiss(t, &item)
		assert.False(t, f.item(t, item.ID).Open)
		again := f.block(t, bash("ls", "again"))
		assert.Equal(t, "blocked_again", again.Blocked.AllowRefused)
	})
	t.Run("an approval waiting to be typed holds back the answer notices of its workspace", func(t *testing.T) {
		t.Parallel()
		f := newAllowFixture(t)
		f.answer(t, "kid", personParty(), "yes")
		item := f.block(t, bash("ls", ""))
		f.typer.err = refusal{reason: "a dialog is open", retry: true}
		_, err := f.allow(t, &item)
		require.NoError(t, err)
		f.follow(t, time.Minute)
		for _, call := range f.typer.got() {
			assert.NotEqual(t, answerNotice, call.text)
		}
	})
	t.Run("an approval that may have arrived holds back no answer notice", func(t *testing.T) {
		t.Parallel()
		f := newAllowFixture(t)
		f.answer(t, "kid", personParty(), "yes")
		item := f.block(t, bash("ls", ""))
		f.typer.err = errors.New("broken pipe")
		_, err := f.allow(t, &item)
		require.NoError(t, err)
		f.follow(t, time.Minute)
		assert.Contains(t, f.typer.got(), typed{"kid", answerNotice})
	})
	t.Run("an agent that isn't typed to gets its button back", func(t *testing.T) {
		t.Parallel()
		f := newAllowFixture(t)
		item := f.block(t, bash("ls", ""))
		f.typer.err = ErrNoTyping
		_, err := f.allow(t, &item)
		require.NoError(t, err)
		f.at(t, 0)
		assert.Empty(t, f.store.pendingApprovals())
		got := f.item(t, item.ID)
		assert.True(t, got.Blocked.Allow)
		assert.Empty(t, got.Blocked.Delivery)
		_, err = f.allow(t, &got)
		require.NoError(t, err)
	})
	t.Run("an action blocked after the tap drops the approval", func(t *testing.T) {
		t.Parallel()
		f := newAllowFixture(t)
		item := f.block(t, bash("ls", "1"))
		_, err := f.allow(t, &item)
		require.NoError(t, err)
		f.block(t, bash("rm x", "2"))
		f.follow(t, time.Hour)
		assert.Empty(t, f.typer.got())
		assert.Empty(t, f.store.pendingApprovals())
	})
}

func TestService_Report_blocked(t *testing.T) {
	t.Parallel()
	t.Run("one tool use is one item, and at most 20 stay open", func(t *testing.T) {
		t.Parallel()
		f := newAllowFixture(t)
		first := f.block(t, bash("ls", "same"))
		again, err := f.report(t, bash("ls", "same"))
		require.NoError(t, err)
		assert.True(t, again.Duplicate)
		for i := range 21 {
			f.clock.set(testNow.Add(time.Duration(i+1) * 5 * time.Second))
			f.block(t, bash("ls", strconv.Itoa(i)))
		}
		feed, err := f.svc.Feed(t.Context(), thePerson, mailapi.FeedRequest{})
		require.NoError(t, err)
		open := 0
		for i := range feed.Items {
			if feed.Items[i].Open {
				open++
			}
		}
		assert.Equal(t, 20, open)
		assert.False(t, f.item(t, first.ID).Open)
	})
	t.Run("1000 reports in a minute meet the rate limit", func(t *testing.T) {
		t.Parallel()
		f := newAllowFixture(t)
		stored := 0
		for i := range 1000 {
			if _, err := f.report(t, bash("ls", strconv.Itoa(i))); err != nil {
				require.ErrorIs(t, err, mail.ErrRateLimited)
				assertCode(t, err, mailapi.CodeRateLimited)
				continue
			}
			stored++
		}
		assert.Equal(t, mail.RateLimitPerMinute, stored)
	})
	t.Run("the person, and a report without its action, are refused", func(t *testing.T) {
		t.Parallel()
		f := newAllowFixture(t)
		_, err := f.svc.Report(t.Context(), thePerson, mailapi.ReportRequest{Type: mailapi.ItemBlockedAction, Blocked: bash("ls", "")})
		assertCode(t, err, mailapi.CodeUsage)
		for _, b := range []*mailapi.Blocked{nil, {Tool: "Bash"}, {Command: "ls"}} {
			_, err = f.report(t, b)
			assertCode(t, err, mailapi.CodeUsage)
		}
	})
	t.Run("the item shows the last question to the person and the answer", func(t *testing.T) {
		t.Parallel()
		f := newAllowFixture(t)
		asked, err := f.svc.Ask(t.Context(), agent("boss"), mailapi.AskRequest{To: "person", Body: "Push?"})
		require.NoError(t, err)
		_, err = f.svc.Reply(t.Context(), thePerson, mailapi.ReplyRequest{ID: asked.ID, Body: "Yes", Workspace: "boss"})
		require.NoError(t, err)
		sent, err := f.svc.Report(t.Context(), agent("boss"), mailapi.ReportRequest{Type: mailapi.ItemBlockedAction, Blocked: bash("git push", "")})
		require.NoError(t, err)
		got := f.item(t, sent.ID)
		assert.Equal(t, "Push?", got.Blocked.Question)
		assert.Equal(t, "Yes", got.Blocked.Answer)
	})
	t.Run("the question is the workspace's newest one asked before the block", func(t *testing.T) {
		t.Parallel()
		f := newAllowFixture(t)
		ask := func(who, body string) {
			asked, err := f.svc.Ask(t.Context(), agent(who), mailapi.AskRequest{To: "person", Body: body})
			require.NoError(t, err)
			_, err = f.svc.Reply(t.Context(), thePerson, mailapi.ReplyRequest{ID: asked.ID, Body: "re " + body, Workspace: who})
			require.NoError(t, err)
		}
		ask("boss", "old")
		ask("boss", "newest before")
		// A child can't ask the person, but its question could be in the mailbox.
		_, err := f.store.Append(t.Context(), "boss", mail.Message{
			Kind: mail.KindQuestion, From: mail.Party{Kind: mail.PartyAgent, Workspace: "kid"}, To: personParty(), Body: "another agent's",
		})
		require.NoError(t, err)
		sent, err := f.svc.Report(t.Context(), agent("boss"), mailapi.ReportRequest{Type: mailapi.ItemBlockedAction, Blocked: bash("git push", "")})
		require.NoError(t, err)
		ask("boss", "asked after")
		got := f.item(t, sent.ID)
		assert.Equal(t, "newest before", got.Blocked.Question)
		assert.Equal(t, "re newest before", got.Blocked.Answer)
	})
	t.Run("a long question and answer are cut in the feed, and the command isn't", func(t *testing.T) {
		t.Parallel()
		f := newAllowFixture(t)
		long := strings.Repeat("q", maxFeedBodyBytes+1)
		asked, err := f.svc.Ask(t.Context(), agent("boss"), mailapi.AskRequest{To: "person", Body: long})
		require.NoError(t, err)
		_, err = f.svc.Reply(t.Context(), thePerson, mailapi.ReplyRequest{ID: asked.ID, Body: long, Workspace: "boss"})
		require.NoError(t, err)
		sent, err := f.svc.Report(t.Context(), agent("boss"), mailapi.ReportRequest{Type: mailapi.ItemBlockedAction, Blocked: bash("ls", "")})
		require.NoError(t, err)
		feed, err := f.svc.Feed(t.Context(), thePerson, mailapi.FeedRequest{})
		require.NoError(t, err)
		var got *mailapi.FeedItem
		for i := range feed.Items {
			if feed.Items[i].ID == sent.ID {
				got = &feed.Items[i]
			}
		}
		require.NotNil(t, got)
		assert.Len(t, got.Blocked.Question, maxFeedBodyBytes)
		assert.Len(t, got.Blocked.Answer, maxFeedBodyBytes)
		assert.True(t, got.Truncated)
		assert.Equal(t, "ls", got.Blocked.Command)
	})
}

func TestService_Report_untrusted(t *testing.T) {
	t.Parallel()
	t.Run("a close that can't be written is an error, so it is reported again", func(t *testing.T) {
		t.Parallel()
		f := newAllowFixture(t)
		u := mailapi.Untrusted{Workspace: "kid", Directory: "/d", Reason: "r"}
		_, err := f.svc.Report(t.Context(), thePerson, mailapi.ReportRequest{Type: mailapi.ItemUntrusted, Untrusted: &u})
		require.NoError(t, err)
		f.store.Store = &failingReceipts{Store: f.disk}
		_, err = f.svc.Report(t.Context(), thePerson, mailapi.ReportRequest{Type: mailapi.ItemUntrusted, Untrusted: &mailapi.Untrusted{Workspace: "kid", Resolved: true}})
		assertCode(t, err, mailapi.CodeInternal)
	})
	report := func(f *allowFixture, c Identity, u mailapi.Untrusted) (mailapi.Sent, error) {
		return f.svc.Report(context.Background(), c, mailapi.ReportRequest{Type: mailapi.ItemUntrusted, Untrusted: &u})
	}
	t.Run("one open item per workspace, from the person or itself, closed when resolved", func(t *testing.T) {
		t.Parallel()
		f := newAllowFixture(t)
		u := mailapi.Untrusted{Workspace: "kid", Directory: "/data/kid", Reason: strings.Repeat("é", 600)}
		first, err := report(f, thePerson, u)
		require.NoError(t, err)
		again, err := report(f, agent("kid"), u)
		require.NoError(t, err)
		assert.True(t, again.Duplicate)
		assert.Equal(t, first.ID, again.ID)
		got := f.item(t, first.ID)
		assert.Equal(t, mailapi.ItemUntrusted, got.Type)
		assert.Equal(t, "/data/kid", got.Untrusted.Directory)
		assert.Equal(t, strings.Repeat("é", 500), got.Untrusted.Reason)
		_, err = report(f, agent("kid"), mailapi.Untrusted{Resolved: true})
		require.NoError(t, err)
		assert.False(t, f.item(t, first.ID).Open)
		later, err := report(f, thePerson, u)
		require.NoError(t, err)
		assert.NotEqual(t, first.ID, later.ID)
		_, err = report(f, thePerson, mailapi.Untrusted{Workspace: "kid2", Resolved: true})
		require.NoError(t, err)
		assert.True(t, f.item(t, later.ID).Open)
	})
	t.Run("another workspace, an unknown one and no folder are refused", func(t *testing.T) {
		t.Parallel()
		f := newAllowFixture(t)
		_, err := report(f, agent("kid"), mailapi.Untrusted{Workspace: "boss", Directory: "/d", Reason: "r"})
		assertCode(t, err, mailapi.CodeUsage)
		_, err = report(f, thePerson, mailapi.Untrusted{Workspace: "nobody", Directory: "/d", Reason: "r"})
		assertCode(t, err, mailapi.CodeWorkspaceNotFound)
		_, err = report(f, agent("kid"), mailapi.Untrusted{Reason: "r"})
		assertCode(t, err, mailapi.CodeUsage)
		_, err = f.svc.Report(t.Context(), agent("kid"), mailapi.ReportRequest{Type: mailapi.ItemUntrusted})
		assertCode(t, err, mailapi.CodeUsage)
	})
}
