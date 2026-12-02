package hub

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/wiki"
	wikiglobal "github.com/bobcob7/workspaces/internal/wiki/global"
	"github.com/bobcob7/workspaces/internal/wiki/links"
	"github.com/bobcob7/workspaces/internal/wiki/search"
)

var (
	olderTime = time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	newerTime = time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
)

func hitAt(path string, score float64, updated time.Time) search.Hit {
	return search.Hit{Summary: wiki.Summary{Path: path, Title: path, UpdatedAt: updated}, Score: score}
}

func hitPaths(hits []search.Hit) []string {
	paths := make([]string, 0, len(hits))
	for i := range hits {
		paths = append(paths, hits[i].Summary.Path)
	}
	return paths
}

func TestMergeRuns(t *testing.T) {
	t.Parallel()
	t.Run("scores are divided by each scope's best score", func(t *testing.T) {
		t.Parallel()
		results := []*search.Result{
			{Hits: []search.Hit{hitAt("a", 4, olderTime), hitAt("b", 2, olderTime)}, Total: 2},
			{Hits: []search.Hit{hitAt("c", 10, olderTime)}, Total: 1},
		}
		merged := mergeRuns(results, "", 10)
		assert.Equal(t, []string{"a", "c", "b"}, hitPaths(merged.Hits))
		assert.InDelta(t, 1.0, merged.Hits[0].Score, 1e-9)
		assert.InDelta(t, 0.5, merged.Hits[2].Score, 1e-9)
		assert.Equal(t, 3, merged.Total)
	})
	t.Run("ties go to the newer page, then to the earlier scope", func(t *testing.T) {
		t.Parallel()
		newer := []*search.Result{
			{Hits: []search.Hit{hitAt("a", 1, olderTime)}},
			{Hits: []search.Hit{hitAt("b", 1, newerTime)}},
		}
		assert.Equal(t, []string{"b", "a"}, hitPaths(mergeRuns(newer, "", 10).Hits))
		sameTime := []*search.Result{
			{Hits: []search.Hit{hitAt("z", 1, olderTime)}},
			{Hits: []search.Hit{hitAt("a", 1, olderTime)}},
		}
		assert.Equal(t, []string{"z", "a"}, hitPaths(mergeRuns(sameTime, "", 10).Hits))
	})
	t.Run("the sort orders the hits by title", func(t *testing.T) {
		t.Parallel()
		results := []*search.Result{
			{Hits: []search.Hit{hitAt("zeta", 1, olderTime)}},
			{Hits: []search.Hit{hitAt("alpha", 1, olderTime)}},
		}
		assert.Equal(t, []string{"alpha", "zeta"}, hitPaths(mergeRuns(results, "title", 10).Hits))
	})
	t.Run("the updated sort orders the newest page first, not the best score", func(t *testing.T) {
		results := []*search.Result{
			{Hits: []search.Hit{hitAt("a", 5, olderTime), hitAt("b", 1, newerTime)}},
		}
		assert.Equal(t, []string{"a", "b"}, hitPaths(mergeRuns(results, "", 10).Hits))
		assert.Equal(t, []string{"b", "a"}, hitPaths(mergeRuns(results, "updated", 10).Hits))
	})
	t.Run("the limit cuts the merged hits", func(t *testing.T) {
		t.Parallel()
		results := []*search.Result{
			{Hits: []search.Hit{hitAt("a", 3, olderTime), hitAt("b", 2, olderTime)}},
			{Hits: []search.Hit{hitAt("c", 1, olderTime)}},
		}
		assert.Equal(t, []string{"a", "c"}, hitPaths(mergeRuns(results, "", 2).Hits))
	})
}

func TestNormalizeLimit(t *testing.T) {
	t.Run("zero is 20, a limit above 200 is capped at 200, others are kept", func(t *testing.T) {
		assert.Equal(t, 20, normalizeLimit(0))
		assert.Equal(t, 5, normalizeLimit(5))
		assert.Equal(t, 200, normalizeLimit(500))
	})
}

func TestHub_Search(t *testing.T) {
	t.Parallel()
	offlineGlobal := func() *BackendMock {
		return &BackendMock{
			ScopeFunc: func() wiki.Scope { return wiki.Scope{Kind: wiki.KindGlobal} },
			SearchFunc: func(context.Context, search.Node, search.Options) (*search.Result, error) {
				return nil, &wiki.UnreachableError{Reason: "dial"}
			},
		}
	}
	setup := func(t *testing.T, global Backend, globalSkip func() bool) *Hub {
		t.Helper()
		f := newFixture(t)
		cfg := Config{WikiDir: f.wikiDir, Global: global, GlobalSkip: globalSkip}
		h := New(cfg, Caller{Project: "infra"})
		putPage(t, backendOf(t, h, projectScope("infra")), "runbook", "deploy the service")
		putPage(t, backendOf(t, h, localScope), "notes", "deploy notes and deploy again")
		return h
	}
	t.Run("an offline global is reported and the other hits are kept", func(t *testing.T) {
		t.Parallel()
		h := setup(t, offlineGlobal(), nil)
		result, statuses, err := h.Search(t.Context(), "deploy", nil, search.Options{})
		require.NoError(t, err)
		assert.ElementsMatch(t, []string{"runbook", "notes"}, hitPaths(result.Hits))
		assert.Equal(t, []string{"global wiki unreachable (dial)"}, result.Warnings)
		require.Len(t, statuses, 3)
		assert.Equal(t, statusOffline, statuses[2].Status)
		assert.Equal(t, "dial", statuses[2].Reason)
	})
	t.Run("in the failure window the cache serves the global hits, stale, with the warning", func(t *testing.T) {
		t.Parallel()
		h := setup(t, cachedGlobal(t, "ops/runbook", "deploy from the cache"), func() bool { return true })
		result, statuses, err := h.Search(t.Context(), "deploy", nil, search.Options{})
		require.NoError(t, err)
		var cachedHits []search.Hit
		for _, hit := range result.Hits {
			if hit.Summary.Scope.Kind == wiki.KindGlobal {
				cachedHits = append(cachedHits, hit)
			}
		}
		require.Len(t, cachedHits, 1)
		assert.True(t, cachedHits[0].Summary.Stale)
		assert.Contains(t, result.Warnings, "global wiki unreachable (recent_failure): served from the cache of pages read before")
		assert.NotEqual(t, statusOffline, statuses[2].Status)
	})
	t.Run("in the failure window a global scope without a cache stays offline", func(t *testing.T) {
		t.Parallel()
		h := setup(t, wikiglobal.NewBackend(nil, nil, nil), func() bool { return true })
		result, statuses, err := h.Search(t.Context(), "deploy", nil, search.Options{})
		require.NoError(t, err)
		assert.ElementsMatch(t, []string{"runbook", "notes"}, hitPaths(result.Hits))
		assert.Equal(t, statusOffline, statuses[2].Status)
		assert.Equal(t, reasonRecentFailure, statuses[2].Reason)
	})
	t.Run("a link filter sees the links of every visible scope", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		h := f.hub(Caller{Project: "infra"}, nil)
		putPage(t, backendOf(t, h, projectScope("infra")), "runbook", "the runbook")
		putPage(t, backendOf(t, h, localScope), "notes", "See [[wiki:project:infra/runbook]].")
		result, _, err := h.Search(t.Context(), "is:orphan", nil, search.Options{})
		require.NoError(t, err)
		assert.Equal(t, []string{"notes"}, hitPaths(result.Hits))
	})
	t.Run("the default limit is 20 hits", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		h := f.hub(Caller{Project: "infra"}, nil)
		store := backendOf(t, h, projectScope("infra"))
		for i := range 25 {
			putPage(t, store, fmt.Sprintf("page-%02d", i), "deploy")
		}
		result, _, err := h.Search(t.Context(), "deploy", nil, search.Options{})
		require.NoError(t, err)
		assert.Len(t, result.Hits, 20)
		assert.Equal(t, 25, result.Total)
	})
	t.Run("an explicit scope list searches only those scopes", func(t *testing.T) {
		t.Parallel()
		h := setup(t, nil, nil)
		result, statuses, err := h.Search(t.Context(), "deploy", []wiki.Scope{localScope}, search.Options{})
		require.NoError(t, err)
		assert.Equal(t, []string{"notes"}, hitPaths(result.Hits))
		require.Len(t, statuses, 1)
		assert.Equal(t, localScope, statuses[0].Scope)
	})
	t.Run("a remote environment reports a named project scope as offline", func(t *testing.T) {
		h := New(Config{WikiDir: newFixture(t).wikiDir}, Caller{Remote: true, Project: "infra"})
		result, statuses, err := h.Search(t.Context(), "deploy", []wiki.Scope{projectScope("infra")}, search.Options{})
		require.NoError(t, err)
		assert.Empty(t, result.Hits)
		require.Len(t, statuses, 1)
		assert.Equal(t, statusOffline, statuses[0].Status)
		assert.Equal(t, "remote_environment", statuses[0].Reason)
	})
	t.Run("a global in its failure window is not called", func(t *testing.T) {
		t.Parallel()
		global := offlineGlobal()
		h := setup(t, global, func() bool { return true })
		_, statuses, err := h.Search(t.Context(), "deploy", nil, search.Options{})
		require.NoError(t, err)
		assert.Empty(t, global.SearchCalls())
		assert.Equal(t, reasonRecentFailure, statuses[2].Reason)
	})
}

func TestNewCrossFacts(t *testing.T) {
	t.Parallel()
	local := wiki.Summary{ID: "wp-111111111111", Path: "notes", Scope: localScope}
	project := wiki.Summary{ID: "wp-222222222222", Path: "runbook", Scope: projectScope("infra")}
	index := wiki.Summary{ID: "wp-333333333333", Path: indexPath, Scope: projectScope("infra")}
	pages := []wiki.Summary{local, project, index}
	edges := []links.ResolvedEdge{
		{From: local, Resolved: links.Resolved{Status: links.StatusOK, Target: &project}},
		{From: project, Resolved: links.Resolved{Status: links.StatusBroken}},
	}
	facts := newCrossFacts(pages, edges)
	t.Run("a link answers linksTo and linkedFrom", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, map[string]bool{local.ID: true}, facts.LinksTo(project.ID))
		assert.Equal(t, map[string]bool{project.ID: true}, facts.LinkedFrom(local.ID))
	})
	t.Run("orphans are unlinked pages, never the index", func(t *testing.T) {
		t.Parallel()
		assert.True(t, facts.Orphan(local.ID))
		assert.False(t, facts.Orphan(project.ID))
		assert.False(t, facts.Orphan(index.ID))
	})
	t.Run("a page with a broken link is broken", func(t *testing.T) {
		t.Parallel()
		assert.True(t, facts.Broken(project.ID))
		assert.False(t, facts.Broken(local.ID))
	})
}
