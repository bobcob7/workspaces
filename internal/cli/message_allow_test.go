package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/mailapi"
	"github.com/bobcob7/workspaces/internal/mailsvc"
)

func TestMessage_allow(t *testing.T) {
	blocked := func(t *testing.T, e *mockedApp) mailapi.FeedItem {
		t.Helper()
		svc := testMailService(e, e.mail)
		sent, err := svc.Report(t.Context(), mailsvc.Identity{Kind: mailapi.KindAgent, Workspace: "a"}, mailapi.ReportRequest{
			Type: mailapi.ItemBlockedAction, Blocked: &mailapi.Blocked{Tool: "Bash", Command: "git push --force"},
		})
		require.NoError(t, err)
		item, err := svc.Item(t.Context(), mailsvc.Identity{Kind: mailapi.KindPerson}, mailapi.ItemRequest{ID: sent.ID})
		require.NoError(t, err)
		return item
	}
	t.Run("a person's allow is taken, and a second is a duplicate", func(t *testing.T) {
		e := newMailApp(t)
		e.outside()
		item := blocked(t, e)
		for _, duplicate := range []bool{false, true} {
			require.Equal(t, exitOK, runMessage(t, e, "--json", "allow", item.ID, "--sha256", item.Blocked.CommandSHA256), e.stderr.String())
			out := jsonObjectOf(t, e.stdout.String())
			assert.Equal(t, item.ID, out["id"])
			assert.Equal(t, duplicate, out["duplicate"])
		}
	})
	t.Run("another hash, or none, is a usage error", func(t *testing.T) {
		e := newMailApp(t)
		e.outside()
		item := blocked(t, e)
		assert.Equal(t, exitUsage, runMessage(t, e, "--json", "allow", item.ID, "--sha256", "abc"))
		assert.Equal(t, exitUsage, runMessage(t, e, "--json", "allow", item.ID))
		assert.Equal(t, exitUsage, runMessage(t, e, "--json", "allow"))
	})
	t.Run("an agent is refused with person_only", func(t *testing.T) {
		e := newMailApp(t)
		e.outside()
		item := blocked(t, e)
		e.app.environ = append(e.app.environ, agentWorkspaceEnv+"=a")
		assert.Equal(t, exitRefused, runMessage(t, e, "--json", "allow", item.ID, "--sha256", item.Blocked.CommandSHA256))
		assert.Contains(t, e.stderr.String(), "person_only")
	})
}
