package mailsvc

import (
	"context"
	"sync"
	"testing"
	"time"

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
	t.Run("a loop run that is blocked again reports its new question", func(t *testing.T) {
		f := newPersonFixture(t)
		f.tree.loops = map[string]bool{"boss": true}
		first, err := f.svc.Report(t.Context(), agent("boss"), loopBlocked("deps-bump", "Which version?"))
		require.NoError(t, err)
		second, err := f.svc.Report(t.Context(), agent("boss"), loopBlocked("deps-bump", "Merge now?"))
		require.NoError(t, err)
		assert.False(t, second.Duplicate, "another question is another item")
		assert.NotEqual(t, first.ID, second.ID)
		require.Len(t, f.mem.entries, 2)
		assert.Equal(t, "Merge now?", f.mem.entries[1].Body)
		assert.False(t, openItem(&f.mem.entries[0]), "the question the run moved past is closed")
		assert.True(t, openItem(&f.mem.entries[1]))
	})
	t.Run("a loop run's question asked again after the person read it is a new item", func(t *testing.T) {
		f := newPersonFixture(t)
		f.tree.loops = map[string]bool{"boss": true}
		first, err := f.svc.Report(t.Context(), agent("boss"), loopBlocked("deps-bump", "Which version?"))
		require.NoError(t, err)
		require.NoError(t, f.svc.store.Receipt(t.Context(), "boss", mail.Receipt{ID: first.ID, State: mail.StateRead}))
		second, err := f.svc.Report(t.Context(), agent("boss"), loopBlocked("deps-bump", "Which version?"))
		require.NoError(t, err)
		assert.False(t, second.Duplicate)
		assert.NotEqual(t, first.ID, second.ID)
	})
	t.Run("a loop run's root reports an open question to the person once", func(t *testing.T) {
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
		assert.JSONEq(t, `{"type":"loop_blocked","loop":"deps-bump"}`, string(m.Data))
		again, err := f.svc.Report(t.Context(), agent("boss"), loopBlocked("deps-bump", "Which version?"))
		require.NoError(t, err)
		assert.True(t, again.Duplicate)
		assert.Equal(t, got.ID, again.ID)
		assert.Len(t, f.mem.entries, 1, "a second report adds no item")
	})
	t.Run("reports of one question at the same time make one item", func(t *testing.T) {
		f := newPersonFixture(t)
		f.tree.loops = map[string]bool{"boss": true}
		// Hold each read of the open items, so that without the root's lock
		// every report would read before any stores.
		f.store.QueryFunc = func(ctx context.Context, root string, q mail.Query) ([]mail.Entry, error) {
			got, err := f.mem.query(ctx, root, q)
			if q.From == "boss" {
				time.Sleep(20 * time.Millisecond)
			}
			return got, err
		}
		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() {
				_, err := f.svc.Report(t.Context(), agent("boss"), loopBlocked("deps-bump", "Which version?"))
				assert.NoError(t, err)
			})
		}
		wg.Wait()
		assert.Len(t, f.mem.entries, 1)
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
