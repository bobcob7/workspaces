package mailsvc

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
)

func TestServiceReceipt(t *testing.T) {
	t.Run("the recipient records delivered and read", func(t *testing.T) {
		f := newFixture(t)
		a, b := f.note(t, "kid", "parent", "a"), f.note(t, "kid", "parent", "b")
		n, err := f.svc.Receipt(t.Context(), agent("boss"), mailapi.ReceiptRequest{IDs: []string{a, b}, State: "delivered"})
		require.NoError(t, err)
		assert.Equal(t, 2, n)
		assert.Equal(t, mail.StateDelivered, f.mem.entries[0].State)
		n, err = f.svc.Receipt(t.Context(), agent("boss"), mailapi.ReceiptRequest{IDs: []string{a}, State: "read"})
		require.NoError(t, err)
		assert.Equal(t, 1, n)
		assert.Equal(t, mail.StateRead, f.mem.entries[0].State)
		assert.Equal(t, mail.StateDelivered, f.mem.entries[1].State)
	})
	t.Run("anyone but the recipient is not in the tree and nothing is written", func(t *testing.T) {
		// "other" is in another tree: it does not see the message at all.
		for who, code := range map[string]string{"kid": mailapi.CodeNotInTree, "kid2": mailapi.CodeNotInTree, "grand": mailapi.CodeNotInTree, "other": mailapi.CodeNoMessage} {
			f := newFixture(t)
			a := f.note(t, "kid", "parent", "a")
			_, err := f.svc.Receipt(t.Context(), agent(who), mailapi.ReceiptRequest{IDs: []string{a}, State: "read"})
			assertCode(t, err, code)
			assert.Equal(t, mail.StateQueued, f.mem.entries[0].State, who)
		}
	})
	t.Run("exactly 1000 ids are accepted, a repeated id included, and counted as given", func(t *testing.T) {
		f := newFixture(t)
		a := f.note(t, "kid", "parent", "a")
		ids := make([]string, maxListLimit)
		for i := range ids {
			ids[i] = a
		}
		n, err := f.svc.Receipt(t.Context(), agent("boss"), mailapi.ReceiptRequest{IDs: ids, State: "read"})
		require.NoError(t, err)
		assert.Equal(t, maxListLimit, n)
		assert.Equal(t, mail.StateRead, f.mem.entries[0].State)
	})
	t.Run("one id that is not the caller's refuses the whole request", func(t *testing.T) {
		f := newFixture(t)
		mine := f.note(t, "kid", "parent", "mine")
		theirs := f.note(t, "boss", "kid", "theirs")
		_, err := f.svc.Receipt(t.Context(), agent("boss"), mailapi.ReceiptRequest{IDs: []string{mine, theirs}, State: "read"})
		assertCode(t, err, mailapi.CodeNotInTree)
		assert.Equal(t, mail.StateQueued, f.mem.entries[0].State, "the valid id must not be applied either")
	})
	t.Run("an unknown id is no_message", func(t *testing.T) {
		f := newFixture(t)
		_, err := f.svc.Receipt(t.Context(), agent("boss"), mailapi.ReceiptRequest{IDs: []string{"m-404"}, State: "read"})
		assertCode(t, err, mailapi.CodeNoMessage)
	})
	t.Run("a state other than delivered or read, no ids, too many ids and a person are usage errors", func(t *testing.T) {
		f := newFixture(t)
		a := f.note(t, "kid", "parent", "a")
		for _, st := range []string{"answered", "written", "queued", "", "bogus"} {
			_, err := f.svc.Receipt(t.Context(), agent("boss"), mailapi.ReceiptRequest{IDs: []string{a}, State: st})
			assertCode(t, err, mailapi.CodeUsage)
		}
		_, err := f.svc.Receipt(t.Context(), agent("boss"), mailapi.ReceiptRequest{State: "read"})
		assertCode(t, err, mailapi.CodeUsage)
		many := make([]string, 1001)
		for i := range many {
			many[i] = a
		}
		_, err = f.svc.Receipt(t.Context(), agent("boss"), mailapi.ReceiptRequest{IDs: many, State: "read"})
		assertCode(t, err, mailapi.CodeUsage)
		_, err = f.svc.Receipt(t.Context(), Identity{Kind: mailapi.KindPerson}, mailapi.ReceiptRequest{IDs: []string{a}, State: "read"})
		assertCode(t, err, mailapi.CodeUsage)
		_, err = f.svc.Receipt(t.Context(), agent("ghost"), mailapi.ReceiptRequest{IDs: []string{a}, State: "read"})
		assertCode(t, err, mailapi.CodeNotInTree)
		assert.Equal(t, mail.StateQueued, f.mem.entries[0].State)
	})
	t.Run("the real store keeps a receipt monotonic", func(t *testing.T) {
		fs := mail.NewFileStore(t.TempDir(), func() time.Time { return testNow })
		svc := New(fs, newTree(), &NotifierMock{NotifyFunc: func(string) {}}, func() time.Time { return testNow })
		sent, err := svc.Send(t.Context(), agent("kid"), mailapi.SendRequest{To: "parent", Kind: "note", Body: "x"})
		require.NoError(t, err)
		_, err = svc.Receipt(t.Context(), agent("boss"), mailapi.ReceiptRequest{IDs: []string{sent.ID}, State: "read"})
		require.NoError(t, err)
		_, err = svc.Receipt(t.Context(), agent("boss"), mailapi.ReceiptRequest{IDs: []string{sent.ID}, State: "delivered"})
		require.NoError(t, err)
		got, err := fs.Query(t.Context(), "boss", mail.Query{ID: sent.ID})
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, mail.StateRead, got[0].State)
	})
}

func TestService_Receipt_person(t *testing.T) {
	read := func(ids ...string) mailapi.ReceiptRequest {
		return mailapi.ReceiptRequest{IDs: ids, State: "read", Workspace: "kid"}
	}
	t.Run("the person marks a message to them read, in the tree the workspace names", func(t *testing.T) {
		f := newPersonFixture(t)
		sent, err := toPerson(t, f, "boss", false)
		require.NoError(t, err)
		n, err := f.svc.Receipt(t.Context(), person, read(sent.ID))
		require.NoError(t, err)
		assert.Equal(t, 1, n)
		require.Len(t, f.store.ReceiptCalls(), 1)
		assert.Equal(t, "boss", f.store.ReceiptCalls()[0].Root)
		assert.Equal(t, mail.StateRead, f.store.ReceiptCalls()[0].R.State)
		assert.Equal(t, mail.PartyPerson, f.store.ReceiptCalls()[0].R.By)
	})
	t.Run("a message between two agents, delivered, and a bound connection are refused", func(t *testing.T) {
		f := newPersonFixture(t)
		between := f.note(t, "kid", "parent", "a")
		_, err := f.svc.Receipt(t.Context(), person, read(between))
		assertCode(t, err, mailapi.CodeNotInTree)
		sent, err := toPerson(t, f, "boss", false)
		require.NoError(t, err)
		req := read(sent.ID)
		req.State = "delivered"
		_, err = f.svc.Receipt(t.Context(), person, req)
		assertCode(t, err, mailapi.CodeUsage)
		_, err = f.svc.Receipt(t.Context(), Identity{Kind: mailapi.KindPerson, Bound: true}, read(sent.ID))
		assertCode(t, err, mailapi.CodePersonOnly)
		assert.Empty(t, f.store.ReceiptCalls())
	})
}
