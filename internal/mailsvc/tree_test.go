package mailsvc

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
)

// newPersonFixture is a fixture whose service has the person switched on.
func newPersonFixture(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t)
	WithPerson()(f.svc)
	return f
}

func toPerson(t *testing.T, f *fixture, ws string, ask bool) (mailapi.Sent, error) {
	t.Helper()
	if ask {
		return f.svc.Ask(t.Context(), agent(ws), mailapi.AskRequest{To: mailapi.TargetPerson, Body: "merge?"})
	}
	return f.svc.Send(t.Context(), agent(ws), mailapi.SendRequest{To: mailapi.TargetPerson, Body: "done"})
}

// TestService_resolve covers each cell of the spec's table "Who may reach you".
func TestService_resolve(t *testing.T) {
	cells := []struct {
		name  string
		setup func(f *fixture)
		from  string
		ask   bool
		code  string // "" is accepted
	}{
		{name: "top-level send", from: "boss"},
		{name: "top-level ask", from: "boss", ask: true},
		{name: "child send", from: "kid", code: mailapi.CodeUseParent},
		{name: "child ask the person", from: "kid", ask: true, code: mailapi.CodeUseParent},
		{name: "hidden send", from: "boss", setup: func(f *fixture) { f.tree.hidden = map[string]bool{"boss": true} }},
		{name: "hidden ask", from: "boss", ask: true, setup: func(f *fixture) { f.tree.hidden = map[string]bool{"boss": true} }},
		{name: "loop run send", from: "boss", setup: func(f *fixture) { f.tree.loops = map[string]bool{"boss": true} }},
		{name: "loop run ask", from: "boss", ask: true, code: mailapi.CodeLoopRun, setup: func(f *fixture) { f.tree.loops = map[string]bool{"boss": true} }},
		{name: "made for another machine send", from: "boss", code: mailapi.CodePersonUnavailable, setup: func(f *fixture) { f.tree.envs["boss"] = "box" }},
		{name: "made for another machine ask", from: "boss", ask: true, code: mailapi.CodePersonUnavailable, setup: func(f *fixture) { f.tree.envs["boss"] = "box" }},
		{name: "started by another machine send", from: "boss", code: mailapi.CodePersonUnavailable, setup: func(f *fixture) {
			f.tree.granters = map[string][2]string{"boss": {"ctl", "box"}}
		}},
		{name: "started by another machine ask", from: "boss", ask: true, code: mailapi.CodePersonUnavailable, setup: func(f *fixture) {
			f.tree.granters = map[string][2]string{"boss": {"ctl", "box"}}
		}},
	}
	for _, c := range cells {
		t.Run(c.name, func(t *testing.T) {
			f := newPersonFixture(t)
			if c.setup != nil {
				c.setup(f)
			}
			got, err := toPerson(t, f, c.from, c.ask)
			if c.code != "" {
				assertCode(t, err, c.code)
				assert.Empty(t, f.mem.appends)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, mail.PartyPerson, got.To.Kind)
			m := f.mem.appends[0]
			assert.Equal(t, mail.Party{Kind: mail.PartyPerson}, m.To)
			assert.Equal(t, "boss", f.mem.appendRoots[0])
			assert.Empty(t, f.notify.NotifyCalls())
		})
	}
	t.Run("a child asking its parent still works", func(t *testing.T) {
		f := newPersonFixture(t)
		_, err := f.svc.Ask(t.Context(), agent("kid"), mailapi.AskRequest{To: "parent", Body: "?"})
		require.NoError(t, err)
	})
	t.Run("without the option the person is unavailable, but a child is still told to use its parent", func(t *testing.T) {
		f := newFixture(t)
		_, err := toPerson(t, f, "boss", false)
		assertCode(t, err, mailapi.CodePersonUnavailable)
		_, err = toPerson(t, f, "boss", true)
		assertCode(t, err, mailapi.CodePersonUnavailable)
		_, err = toPerson(t, f, "kid", false)
		assertCode(t, err, mailapi.CodeUseParent)
		assert.Empty(t, f.mem.appends)
	})
	t.Run("the person takes only a note", func(t *testing.T) {
		f := newPersonFixture(t)
		for _, kind := range []string{"instruction", "cancel", "answer", "result", "question"} {
			_, err := f.svc.Send(t.Context(), agent("boss"), mailapi.SendRequest{To: mailapi.TargetPerson, Kind: kind, Body: "x", ReplyTo: "m-1"})
			assertCode(t, err, mailapi.CodeUsage)
		}
		assert.Empty(t, f.mem.appends)
		for _, kind := range []string{"", "note"} {
			got, err := f.svc.Send(t.Context(), agent("boss"), mailapi.SendRequest{To: mailapi.TargetPerson, Kind: kind, Body: "x"})
			require.NoError(t, err)
			assert.Equal(t, mail.KindNote, got.Kind)
		}
	})
	t.Run("a cancel does not go to the person", func(t *testing.T) {
		f := newPersonFixture(t)
		_, err := f.svc.Cancel(t.Context(), agent("boss"), mailapi.CancelRequest{To: mailapi.TargetPerson})
		assertCode(t, err, mailapi.CodeUsage)
		assert.Empty(t, f.mem.appends)
	})
	t.Run("a ws party is no kind of caller", func(t *testing.T) {
		f := newPersonFixture(t)
		_, err := f.svc.Send(t.Context(), Identity{Kind: mail.PartyWS, Workspace: "boss"}, mailapi.SendRequest{To: mailapi.TargetPerson, Body: "x"})
		assertCode(t, err, mailapi.CodeUsage)
		assert.Empty(t, f.mem.appends)
	})
}
