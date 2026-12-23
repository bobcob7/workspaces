package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/review/record"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// writeReviewRecord writes a review record for workspace id, asked for by
// requester, as ws review start would.
func writeReviewRecord(t *testing.T, e *reviewStartEnv, id, requester string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Join(e.app.paths.State, id), 0o750))
	rec := record.Record{
		Version:   1,
		Repo:      "github.com/bobcob7/buff-bear",
		Ref:       testCommit,
		Requester: requester,
		Profiles:  []record.Profile{{Name: "security"}},
		PR:        &record.PR{Number: 42, URL: githubPR, Base: "main"},
	}
	require.NoError(t, record.Write(record.Path(e.app.paths.State, id), &rec))
}

// machineReviewOut decodes the JSON ws machine review start printed.
func machineReviewOut(t *testing.T, e *reviewStartEnv) machineReviewJSON {
	t.Helper()
	var out machineReviewJSON
	require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &out), e.stdout.String())
	return out
}

func TestApp_runMachineReviewStart(t *testing.T) {
	t.Run("starts an isolated review owned by the caller", func(t *testing.T) {
		e := newURLStartEnv(t)
		require.NoError(t, e.app.runMachineReviewStart(t.Context(), &machineReviewOptions{url: githubPR}))
		rec := e.record(t)
		assert.Equal(t, "fix-login-d8efb24f", rec.Requester)
		assert.Equal(t, 42, rec.PR.Number)
		assert.Contains(t, e.claudeArgs(t), "--setting-sources=user")
		out := machineReviewOut(t, e)
		assert.False(t, out.Already)
		assert.Equal(t, e.ws.ID, out.ID)
		assert.Equal(t, "ws machine review wait "+e.ws.ID, out.WaitCommand)
		assert.Equal(t, githubPR, out.URL)
	})
	t.Run("a second call returns the review it started, and starts nothing", func(t *testing.T) {
		e := newURLStartEnv(t)
		opts := &machineReviewOptions{url: githubPR}
		require.NoError(t, e.app.runMachineReviewStart(t.Context(), opts))
		first := machineReviewOut(t, e)
		e.stdout.Reset()
		require.NoError(t, e.app.runMachineReviewStart(t.Context(), opts))
		assert.Len(t, e.claude.StartCalls(), 1)
		out := machineReviewOut(t, e)
		assert.True(t, out.Already)
		assert.Equal(t, first.ID, out.ID)
	})
	t.Run("--again starts another review", func(t *testing.T) {
		e := newURLStartEnv(t)
		require.NoError(t, e.app.runMachineReviewStart(t.Context(), &machineReviewOptions{url: githubPR}))
		e.stdout.Reset()
		require.NoError(t, e.app.runMachineReviewStart(t.Context(), &machineReviewOptions{url: githubPR, again: true}))
		assert.Len(t, e.claude.StartCalls(), 2)
		assert.False(t, machineReviewOut(t, e).Already)
	})
	t.Run("a reviewer can't start a review", func(t *testing.T) {
		e := newURLStartEnv(t)
		writeReviewRecord(t, e, "fix-login-d8efb24f", "someone")
		requireUsageError(t, e.app.runMachineReviewStart(t.Context(), &machineReviewOptions{url: githubPR}))
		assert.Empty(t, e.claude.StartCalls())
	})
	t.Run("a repo spec is pr_url_invalid before anything is read", func(t *testing.T) {
		e := newURLStartEnv(t)
		requireCode(t, codePRURLInvalid, e.app.runMachineReviewStart(t.Context(), &machineReviewOptions{url: "buff-bear"}))
		assert.Empty(t, e.gh.PRViewCalls())
		assert.Empty(t, e.claude.StartCalls())
	})
	t.Run("a --model with other characters is usage, and starts nothing", func(t *testing.T) {
		e := newURLStartEnv(t)
		requireUsageError(t, e.app.runMachineReviewStart(t.Context(), &machineReviewOptions{url: githubPR, model: "big model"}))
		assert.Empty(t, e.claude.StartCalls())
	})
	t.Run("a --focus that starts with - is usage", func(t *testing.T) {
		e := newURLStartEnv(t)
		requireUsageError(t, e.app.runMachineReviewStart(t.Context(), &machineReviewOptions{url: githubPR, focus: "-x"}))
		assert.Empty(t, e.claude.StartCalls())
	})
}

func TestApp_runMachineReviewWait(t *testing.T) {
	t.Run("a review of a sibling is not_descendant", func(t *testing.T) {
		e := newReviewStartEnv(t)
		e.store.FindFunc = func(arg string) (workspace.Workspace, error) { return workspace.Workspace{ID: arg}, nil }
		e.store.ListFunc = func() ([]workspace.Workspace, error) {
			return []workspace.Workspace{{ID: "fix-login-d8efb24f"}, {ID: "other-d8efb24f"}}, nil
		}
		writeReviewRecord(t, e, "review-other", "other-d8efb24f")
		requireCode(t, codeNotDescendant, e.app.runMachineReviewWait(t.Context(), "review-other", time.Minute))
	})
	t.Run("an unknown review is review_not_found", func(t *testing.T) {
		e := newReviewStartEnv(t)
		requireCode(t, codeReviewNotFound, e.app.runMachineReviewWait(t.Context(), "review-nope", time.Minute))
	})
	t.Run("--timeout must be positive", func(t *testing.T) {
		e := newReviewStartEnv(t)
		e.store.FindFunc = func(arg string) (workspace.Workspace, error) { return workspace.Workspace{ID: arg}, nil }
		e.store.ListFunc = func() ([]workspace.Workspace, error) { return []workspace.Workspace{{ID: "fix-login-d8efb24f"}}, nil }
		writeReviewRecord(t, e, "review-mine", "fix-login-d8efb24f")
		requireUsageError(t, e.app.runMachineReviewWait(t.Context(), "review-mine", 0))
	})
}
