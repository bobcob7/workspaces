package hub

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/bobcob7/workspaces/internal/wiki"
	"github.com/bobcob7/workspaces/internal/wiki/links"
	"github.com/bobcob7/workspaces/internal/wiki/search"
)

const (
	defaultSearchLimit = 20
	maxSearchLimit     = 200
	indexPath          = "index"
	sortUpdated        = "updated"
	sortTitle          = "title"
)

// Search runs q over scopes, or over every visible scope when none are named,
// and merges the hits (W16). Link filters see the links of every visible
// scope. A scope that cannot be reached is reported offline and left out.
func (h *Hub) Search(ctx context.Context, q string, scopes []wiki.Scope, opts search.Options) (*search.Result, []ScopeStatus, error) {
	node, err := search.Parse(q)
	if err != nil {
		return nil, nil, fmt.Errorf("searching: %w", err)
	}
	targets, err := h.searchTargets(scopes)
	if err != nil {
		return nil, nil, err
	}
	opts.Limit = normalizeLimit(opts.Limit)
	opts, err = h.withGraph(ctx, node, opts)
	if err != nil {
		return nil, nil, err
	}
	results, statuses, warnings, err := h.searchEach(ctx, node, targets, opts)
	if err != nil {
		return nil, nil, err
	}
	merged := mergeRuns(results, opts.Sort, opts.Limit)
	merged.Warnings = append(warnings, merged.Warnings...)
	return merged, statuses, nil
}

func (h *Hub) searchTargets(scopes []wiki.Scope) ([]wiki.Scope, error) {
	if len(scopes) > 0 {
		return scopes, nil
	}
	return h.visibleScopes()
}

func normalizeLimit(limit int) int {
	if limit <= 0 {
		return defaultSearchLimit
	}
	return min(limit, maxSearchLimit)
}

// withGraph sets the cross-scope link facts when the query has a link filter.
func (h *Hub) withGraph(ctx context.Context, node search.Node, opts search.Options) (search.Options, error) {
	if !usesLinks(node) {
		return opts, nil
	}
	visible, err := h.visibleScopes()
	if err != nil {
		return opts, err
	}
	pages, edges, err := h.collectLinks(ctx, visible)
	if err != nil {
		return opts, err
	}
	opts.Graph = newCrossFacts(pages, edges)
	return opts, nil
}

// searchEach runs node in every scope. An unreachable scope gets an offline
// status and a warning, and contributes no hits.
func (h *Hub) searchEach(ctx context.Context, node search.Node, scopes []wiki.Scope, opts search.Options) ([]*search.Result, []ScopeStatus, []string, error) {
	var results []*search.Result
	var statuses []ScopeStatus
	var warnings []string
	for _, s := range scopes {
		status := h.statusOf(s)
		result, err := h.searchOne(ctx, s, node, opts)
		down, err := markOffline(&status, err)
		if err != nil {
			return nil, nil, nil, err
		}
		statuses = append(statuses, status)
		if down {
			warnings = append(warnings, offlineWarning(s, status.Reason))
			continue
		}
		results = append(results, result)
	}
	return results, statuses, warnings, nil
}

func (h *Hub) searchOne(ctx context.Context, s wiki.Scope, node search.Node, opts search.Options) (*search.Result, error) {
	b, err := h.crossBackend(ctx, s)
	if err != nil {
		return nil, err
	}
	return b.Search(ctx, node, opts)
}

// usesLinks reports whether node has a filter that reads the link graph.
func usesLinks(node search.Node) bool {
	switch n := node.(type) {
	case search.And:
		return anyUsesLinks(n.Children)
	case search.Or:
		return anyUsesLinks(n.Children)
	case search.Not:
		return usesLinks(n.Child)
	case search.Filter:
		return linkFilter(n)
	}
	return false
}

func anyUsesLinks(children []search.Node) bool {
	return slices.ContainsFunc(children, usesLinks)
}

func linkFilter(f search.Filter) bool {
	switch f.Field {
	case "links", "linkedfrom":
		return true
	case "is":
		return f.Value == "orphan" || f.Value == "broken"
	}
	return false
}

// rankedHit is a hit with the order of the scope it came from.
type rankedHit struct {
	hit   search.Hit
	scope int
}

// mergeRuns merges per-scope results (W16): each score is divided by its
// scope's best score in the result. The hits are then ordered by sortKey,
// ties by scope order and path, and cut to limit.
func mergeRuns(results []*search.Result, sortKey string, limit int) *search.Result {
	merged := &search.Result{}
	var ranked []rankedHit
	for order, result := range results {
		merged.Total += result.Total
		merged.Warnings = append(merged.Warnings, result.Warnings...)
		ranked = appendRanked(ranked, result.Hits, order)
	}
	slices.SortStableFunc(ranked, comparerFor(sortKey))
	merged.Hits = hitsOf(ranked[:min(len(ranked), limit)])
	return merged
}

func appendRanked(ranked []rankedHit, hits []search.Hit, scope int) []rankedHit {
	best := bestScore(hits)
	for i := range hits {
		hit := hits[i]
		hit.Score = normalizedScore(hit.Score, best)
		ranked = append(ranked, rankedHit{hit: hit, scope: scope})
	}
	return ranked
}

func bestScore(hits []search.Hit) float64 {
	best := 0.0
	for i := range hits {
		best = max(best, hits[i].Score)
	}
	return best
}

func normalizedScore(score, best float64) float64 {
	if best <= 0 {
		return score
	}
	return score / best
}

func comparerFor(sortKey string) func(a, b rankedHit) int {
	switch sortKey {
	case sortUpdated:
		return compareUpdated
	case sortTitle:
		return compareTitle
	}
	return compareRelevance
}

//nolint:gocritic // hugeParam: slices.SortStableFunc passes values.
func compareRelevance(a, b rankedHit) int {
	return cmp.Or(
		cmp.Compare(b.hit.Score, a.hit.Score),
		b.hit.Summary.UpdatedAt.Compare(a.hit.Summary.UpdatedAt),
		cmp.Compare(a.scope, b.scope),
		strings.Compare(a.hit.Summary.Path, b.hit.Summary.Path),
	)
}

//nolint:gocritic // hugeParam: slices.SortStableFunc passes values.
func compareUpdated(a, b rankedHit) int {
	return cmp.Or(
		b.hit.Summary.UpdatedAt.Compare(a.hit.Summary.UpdatedAt),
		cmp.Compare(a.scope, b.scope),
		strings.Compare(a.hit.Summary.Path, b.hit.Summary.Path),
	)
}

//nolint:gocritic // hugeParam: slices.SortStableFunc passes values.
func compareTitle(a, b rankedHit) int {
	return cmp.Or(
		strings.Compare(strings.ToLower(a.hit.Summary.Title), strings.ToLower(b.hit.Summary.Title)),
		cmp.Compare(a.scope, b.scope),
		strings.Compare(a.hit.Summary.Path, b.hit.Summary.Path),
	)
}

func hitsOf(ranked []rankedHit) []search.Hit {
	hits := make([]search.Hit, 0, len(ranked))
	for i := range ranked {
		hits = append(hits, ranked[i].hit)
	}
	return hits
}

// crossFacts answers the link filters over every visible scope. It is the
// hub's search.GraphFacts.
type crossFacts struct {
	linksTo    map[string]map[string]bool
	linkedFrom map[string]map[string]bool
	orphans    map[string]bool
	broken     map[string]bool
}

func newCrossFacts(pages []wiki.Summary, edges []links.ResolvedEdge) crossFacts {
	facts := crossFacts{
		linksTo:    make(map[string]map[string]bool),
		linkedFrom: make(map[string]map[string]bool),
		orphans:    make(map[string]bool),
		broken:     make(map[string]bool),
	}
	for i := range edges {
		facts.addEdge(&edges[i])
	}
	for i := range pages {
		if pages[i].Path != indexPath && len(facts.linksTo[pages[i].ID]) == 0 {
			facts.orphans[pages[i].ID] = true
		}
	}
	return facts
}

func (f crossFacts) addEdge(edge *links.ResolvedEdge) {
	if edge.Resolved.Status == links.StatusBroken {
		f.broken[edge.From.ID] = true
	}
	if edge.Resolved.Target == nil {
		return
	}
	addPair(f.linksTo, edge.Resolved.Target.ID, edge.From.ID)
	addPair(f.linkedFrom, edge.From.ID, edge.Resolved.Target.ID)
}

func addPair(pairs map[string]map[string]bool, key, value string) {
	if pairs[key] == nil {
		pairs[key] = make(map[string]bool)
	}
	pairs[key][value] = true
}

// LinksTo is the ids of the pages with a link that resolves to target.
func (f crossFacts) LinksTo(target string) map[string]bool {
	return f.linksTo[target]
}

// LinkedFrom is the ids of the pages that target links to.
func (f crossFacts) LinkedFrom(target string) map[string]bool {
	return f.linkedFrom[target]
}

// Orphan reports whether no visible page links to id. The index page is never an orphan.
func (f crossFacts) Orphan(id string) bool {
	return f.orphans[id]
}

// Broken reports whether the page with id has a broken link.
func (f crossFacts) Broken(id string) bool {
	return f.broken[id]
}
