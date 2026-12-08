package runner

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/machine"
	"github.com/bobcob7/workspaces/internal/mail"
)

// fakeMail is a mailStore over a fixed list of entries that filters as the
// FileStore does: by To, States, Kinds and AfterSeq, then by Limit.
type fakeMail struct {
	entries    []mail.Entry
	queryErr   error
	receiptErr error
	queries    []mail.Query
	receipts   []mail.Receipt
}

func (f *fakeMail) Query(_ context.Context, _ string, q mail.Query) ([]mail.Entry, error) { //nolint:gocritic // hugeParam: mailStore takes Query by value.
	f.queries = append(f.queries, q)
	if f.queryErr != nil {
		return nil, f.queryErr
	}
	limit := q.Limit
	if limit <= 0 {
		limit = 200
	}
	limit = min(limit, 1000)
	var out []mail.Entry
	for i := range f.entries {
		e := &f.entries[i]
		if e.Seq <= q.AfterSeq || (q.To != "" && e.To.Workspace != q.To) ||
			(len(q.States) > 0 && !slices.Contains(q.States, e.State)) ||
			(len(q.Kinds) > 0 && !slices.Contains(q.Kinds, e.Kind)) {
			continue
		}
		if len(out) == limit {
			break
		}
		out = append(out, *e)
	}
	return out, nil
}

func (f *fakeMail) Receipt(_ context.Context, _ string, r mail.Receipt) error { //nolint:gocritic // hugeParam: mailStore takes Receipt by value.
	f.receipts = append(f.receipts, r)
	return f.receiptErr
}

func fakeEntry(seq int64, from mail.Party, kind mail.Kind) mail.Entry {
	var e mail.Entry
	e.ID = "m-" + string(rune('A'+seq%26)) + "-" + itoa(seq)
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

func TestSession_inboxPaging(t *testing.T) {
	t.Parallel()
	kid := mail.Party{Kind: mail.PartyAgent, Workspace: "kid-1"}
	t.Run("a parent's message behind more queued child messages than a page holds is still delivered", func(t *testing.T) {
		t.Parallel()
		files, workspace := newRunFixture(t, "http://gpu.example", nil)
		f := &fakeMail{}
		for seq := int64(1); seq <= 2500; seq++ {
			f.entries = append(f.entries, fakeEntry(seq, kid, mail.KindNote))
		}
		f.entries = append(f.entries, fakeEntry(2501, mail.Party{Kind: mail.PartyAgent, Workspace: "boss-1"}, mail.KindInstruction))
		s := inboxSession(t, files, workspace, f)
		frames, err := s.inbox(t.Context())
		require.NoError(t, err)
		require.Len(t, frames, 1)
		assert.Contains(t, frames[0], `relation="parent"`)
		require.Len(t, f.receipts, 1)
		assert.Equal(t, f.entries[2500].ID, f.receipts[0].ID)
		assert.Equal(t, mail.StateDelivered, f.receipts[0].State)
	})
	t.Run("an up kind from an ancestor is not framed", func(t *testing.T) {
		t.Parallel()
		files, workspace := newRunFixture(t, "http://gpu.example", nil)
		boss := mail.Party{Kind: mail.PartyAgent, Workspace: "boss-1"}
		f := &fakeMail{entries: []mail.Entry{fakeEntry(1, boss, mail.KindResult), fakeEntry(2, boss, mail.KindApprovalRequest)}}
		s := inboxSession(t, files, workspace, f)
		frames, err := s.inbox(t.Context())
		require.NoError(t, err)
		assert.Empty(t, frames)
		assert.Empty(t, f.receipts)
	})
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
	t.Run("a failing Query is returned, wrapped", func(t *testing.T) {
		t.Parallel()
		files, workspace := newRunFixture(t, "http://gpu.example", nil)
		boom := errors.New("log unreadable")
		s := inboxSession(t, files, workspace, &fakeMail{queryErr: boom})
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
		assert.Empty(t, f.queries)
	})
}
