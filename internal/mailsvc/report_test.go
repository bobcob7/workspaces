package mailsvc

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
)

// loopBlocked is the request a loop run's root makes when it ends BLOCKED.
func loopBlocked(loop, body string) mailapi.ReportRequest {
	return mailapi.ReportRequest{Type: mailapi.ItemLoopBlocked, Title: "Loop " + loop + " is blocked", Body: body, Loop: loop}
}

func TestService_Report(t *testing.T) {
	t.Run("a loop run's root reports its question to the person, once", func(t *testing.T) {
		f := newPersonFixture(t)
		f.tree.loops = map[string]bool{"boss": true}
		got, err := f.svc.Report(t.Context(), agent("boss"), loopBlocked("deps-bump", "Which version?"))
		require.NoError(t, err)
		assert.False(t, got.Duplicate)
		require.Len(t, f.mem.entries, 1)
		m := f.mem.entries[0]
		assert.Equal(t, got.ID, m.ID)
		assert.Equal(t, mail.KindNote, m.Kind)
		assert.Equal(t, mail.Party{Kind: mail.PartyWS, Workspace: "boss"}, m.From)
		assert.Equal(t, mail.Party{Kind: mail.PartyPerson}, m.To)
		assert.Equal(t, "Loop deps-bump is blocked", m.Subject)
		assert.Equal(t, "Which version?", m.Body)
		assert.Equal(t, "loop_blocked:boss", m.IdempotencyKey)
		assert.JSONEq(t, `{"type":"loop_blocked","loop":"deps-bump"}`, string(m.Data))
		again, err := f.svc.Report(t.Context(), agent("boss"), loopBlocked("deps-bump", "Which version now?"))
		require.NoError(t, err)
		assert.True(t, again.Duplicate)
		assert.Equal(t, got.ID, again.ID)
		assert.Len(t, f.mem.entries, 1, "a second report adds no item")
		assert.Equal(t, "Which version?", f.mem.entries[0].Body, "a second report replaces nothing")
	})
	t.Run("a workspace that is not a loop run's root is refused", func(t *testing.T) {
		f := newFixture(t)
		f.tree.loops = map[string]bool{"boss": true}
		for _, ws := range []string{"kid", "other"} {
			_, err := f.svc.Report(t.Context(), agent(ws), loopBlocked("deps-bump", "?"))
			assertCode(t, err, mailapi.CodeUsage)
		}
		assert.Empty(t, f.mem.entries)
	})
	t.Run("a person may not report, and only loop_blocked is a type", func(t *testing.T) {
		f := newFixture(t)
		f.tree.loops = map[string]bool{"boss": true}
		_, err := f.svc.Report(t.Context(), Identity{Kind: mailapi.KindPerson}, loopBlocked("deps-bump", "?"))
		assertCode(t, err, mailapi.CodeUsage)
		req := loopBlocked("deps-bump", "?")
		req.Type = "blocked_action"
		_, err = f.svc.Report(t.Context(), agent("boss"), req)
		assertCode(t, err, mailapi.CodeUsage)
		assert.Empty(t, f.mem.entries)
	})
	t.Run("a report needs its text and the loop's name", func(t *testing.T) {
		f := newFixture(t)
		f.tree.loops = map[string]bool{"boss": true}
		_, err := f.svc.Report(t.Context(), agent("boss"), loopBlocked("deps-bump", "  "))
		assertCode(t, err, mailapi.CodeUsage)
		_, err = f.svc.Report(t.Context(), agent("boss"), loopBlocked("", "Which version?"))
		assertCode(t, err, mailapi.CodeUsage)
		assert.Empty(t, f.mem.entries)
	})
}
