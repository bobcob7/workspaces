package runner

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/machine"
	"github.com/bobcob7/workspaces/internal/mail"
)

// fakeMail is a mailClient that behaves as the daemon's Mail.Inbox does for
// ws-1: it lists the unread down-kind messages to ws-1 above a seq, oldest
// first, and marks each delivered as it lists it. It has no store and no state
// directory.
type fakeMail struct {
	entries    []mail.Entry
	inboxErr   error
	receiptErr error
	inboxCalls []int64
	receipts   []string
}

func (f *fakeMail) Inbox(_ context.Context, afterSeq int64, _ time.Duration) ([]mail.Entry, error) {
	f.inboxCalls = append(f.inboxCalls, afterSeq)
	if f.inboxErr != nil {
		return nil, f.inboxErr
	}
	var out []mail.Entry
	for i := range f.entries {
		e := &f.entries[i]
		if e.Seq <= afterSeq || e.To.Workspace != "ws-1" || !slices.Contains(mail.DownKinds(), e.Kind) ||
			(e.State != mail.StateQueued && e.State != mail.StateDelivered) {
			continue
		}
		e.State = mail.StateDelivered
		out = append(out, *e)
	}
	return out, nil
}

func (f *fakeMail) Delivered(_ context.Context, id string) error {
	f.receipts = append(f.receipts, id)
	return f.receiptErr
}

func (*fakeMail) Ask(context.Context, string, string, string, []string) (bool, error) {
	return true, nil
}

func (*fakeMail) Send(context.Context, string, string, string) error { return nil }

func (*fakeMail) ReportBlocked(context.Context, string, string) error { return nil }

// add queues a message to ws-1 from from and returns it.
func (f *fakeMail) add(from mail.Party, kind mail.Kind, body string) mail.Entry {
	e := fakeEntry(int64(len(f.entries)+1), from, kind)
	e.Body = body
	f.entries = append(f.entries, e)
	return e
}

func fakeEntry(seq int64, from mail.Party, kind mail.Kind) mail.Entry {
	var e mail.Entry
	e.ID = "m-" + string(rune('A'+seq%26)) + "-" + itoa(seq)
	e.Thread = e.ID
	e.Seq, e.Kind, e.From, e.State = seq, kind, from, mail.StateQueued
	e.To = mail.Party{Kind: mail.PartyAgent, Workspace: "ws-1"}
	e.Body = "body"
	return e
}

func itoa(n int64) string {
	digits := "0123456789"
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{digits[n%10]}, b...)
	}
	return string(b)
}

// erroringLineage is a resultStore whose Lineage fails.
type erroringLineage struct {
	*machine.Store
	err error
}

func (e erroringLineage) Lineage(string) (string, []string, error) { return "", nil, e.err }

func TestSession_inboxCursor(t *testing.T) {
	t.Parallel()
	kid := mail.Party{Kind: mail.PartyAgent, Workspace: "kid-1"}
	boss := mail.Party{Kind: mail.PartyAgent, Workspace: "boss-1"}
	t.Run("a message the daemon listed is not asked for or framed again, framed or not", func(t *testing.T) {
		t.Parallel()
		files, workspace := newRunFixture(t, "http://gpu.example", nil)
		f := &fakeMail{}
		f.add(kid, mail.KindNote, "from a child")
		first := f.add(boss, mail.KindInstruction, "from the parent")
		s := inboxSession(t, files, workspace, f)
		frames, err := s.inbox(t.Context())
		require.NoError(t, err)
		require.Len(t, frames, 1)
		assert.Contains(t, frames[0], first.ID)
		frames, err = s.inbox(t.Context())
		require.NoError(t, err)
		assert.Empty(t, frames)
		second := f.add(boss, mail.KindNote, "later")
		frames, err = s.inbox(t.Context())
		require.NoError(t, err)
		require.Len(t, frames, 1)
		assert.Contains(t, frames[0], second.ID)
		assert.Equal(t, []int64{0, 2, 2}, f.inboxCalls)
		assert.Equal(t, []string{first.ID, second.ID}, f.receipts)
	})
	t.Run("an up kind from an ancestor is not framed", func(t *testing.T) {
		t.Parallel()
		files, workspace := newRunFixture(t, "http://gpu.example", nil)
		boss := mail.Party{Kind: mail.PartyAgent, Workspace: "boss-1"}
		f := &fakeMail{entries: []mail.Entry{fakeEntry(1, boss, mail.KindResult), fakeEntry(2, boss, mail.KindApprovalRequest)}}
		// a daemon that listed them anyway must not get them framed
		s := inboxSession(t, files, workspace, &listsAll{f})
		frames, err := s.inbox(t.Context())
		require.NoError(t, err)
		assert.Empty(t, frames)
		assert.Empty(t, f.receipts)
	})
}

// listsAll is a fakeMail whose Inbox lists every entry after a seq, whatever
// its kind or state: a daemon that cannot be trusted to filter.
type listsAll struct{ *fakeMail }

func (l *listsAll) Inbox(_ context.Context, afterSeq int64, _ time.Duration) ([]mail.Entry, error) {
	var out []mail.Entry
	for i := range l.entries {
		if l.entries[i].Seq > afterSeq {
			out = append(out, l.entries[i])
		}
	}
	return out, nil
}

func TestSession_inboxFailures(t *testing.T) {
	t.Parallel()
	boss := mail.Party{Kind: mail.PartyAgent, Workspace: "boss-1"}
	t.Run("a failed receipt still returns the frame and writes message_in, so a message is delivered at least once", func(t *testing.T) {
		t.Parallel()
		files, workspace := newRunFixture(t, "http://gpu.example", nil)
		f := &fakeMail{entries: []mail.Entry{fakeEntry(1, boss, mail.KindInstruction)}, receiptErr: errors.New("disk full")}
		s := inboxSession(t, files, workspace, f)
		frames, err := s.inbox(t.Context())
		require.NoError(t, err)
		require.Len(t, frames, 1)
		assert.Contains(t, frames[0], f.entries[0].ID)
		require.Len(t, f.receipts, 1, "the receipt was tried")
		assert.Contains(t, readTranscript(t, files), `"kind":"message_in"`)
	})
	t.Run("a failing Inbox is returned, wrapped", func(t *testing.T) {
		t.Parallel()
		files, workspace := newRunFixture(t, "http://gpu.example", nil)
		boom := errors.New("log unreadable")
		s := inboxSession(t, files, workspace, &fakeMail{inboxErr: boom})
		frames, err := s.inbox(t.Context())
		require.ErrorIs(t, err, boom)
		require.ErrorContains(t, err, "reading the queued messages of ws-1")
		assert.Empty(t, frames)
	})
	t.Run("a failing Lineage is returned, wrapped, before the mailbox is read", func(t *testing.T) {
		t.Parallel()
		files, workspace := newRunFixture(t, "http://gpu.example", nil)
		f := &fakeMail{}
		s := inboxSession(t, files, workspace, f)
		boom := errors.New("no such workspace")
		s.in.Store = erroringLineage{Store: machine.NewStore(stateDir(files)), err: boom}
		frames, err := s.inbox(t.Context())
		require.ErrorIs(t, err, boom)
		require.ErrorContains(t, err, "finding the lineage of ws-1")
		assert.Empty(t, frames)
		assert.Empty(t, f.inboxCalls)
	})
}
