package links

import (
	"cmp"
	"maps"
	"slices"

	"github.com/bobcob7/workspaces/internal/wiki"
)

const (
	maxGraphNodes = 2000
	maxGraphEdges = 5000
	maxGraphDepth = 3
)

// BacklinkEdge is one link into a page.
type BacklinkEdge struct {
	From wiki.Summary
	Raw  Raw
}

// CheckResult is one scope's check.
type CheckResult struct {
	Broken      []Problem
	Unresolved  []Problem
	Orphans     []wiki.Summary
	Provisional []wiki.Summary
}

// Problem is a link that a check reports, and the page it is in.
type Problem struct {
	Page   wiki.Summary
	Raw    Raw
	Reason string
}

// ResolvedEdge is a link from a page, with its resolution.
type ResolvedEdge struct {
	From     wiki.Summary
	Resolved Resolved
}

// Graph is the pages and their resolved links.
type Graph struct {
	Nodes     []Node
	Edges     []GraphEdge
	Truncated bool
}

// Node is a page, or the missing target of a broken link.
type Node struct {
	ID      string // page id, or "missing:<scope>/<target>"
	Scope   wiki.Scope
	Path    string
	Title   string
	Tags    []string
	Degree  int
	Missing bool
}

// GraphEdge is the links of one kind from one page to another, counted.
type GraphEdge struct {
	From, To string
	Kind     Kind
	Count    int
}

// GraphOptions picks the graph: a whole scope, or the pages within Depth
// links of Root.
type GraphOptions struct {
	Root  string // page id, "" for the whole scope
	Depth int    // 1 to 3; below 1 means 1
	Limit int    // nodes, default and max 2000
}

type edgeKey struct {
	from, to string
	kind     Kind
}

// BuildGraph makes the graph of pages and their resolved links: dedups
// edges per (from, to, kind) with a count, adds missing nodes for broken
// targets, computes degree, applies Root/Depth (BFS both directions) and
// the node limit (highest degree kept, Truncated).
func BuildGraph(pages []wiki.Summary, edges []ResolvedEdge, opts GraphOptions) Graph {
	nodes, graphEdges := collectGraph(pages, edges)
	setDegrees(nodes, graphEdges)
	selected, nodesTruncated := selectNodes(nodes, graphEdges, opts)
	kept, edgesTruncated := keepEdges(graphEdges, selected)
	return Graph{Nodes: selected, Edges: kept, Truncated: nodesTruncated || edgesTruncated}
}

func collectGraph(pages []wiki.Summary, edges []ResolvedEdge) (map[string]Node, []GraphEdge) {
	nodes := make(map[string]Node, len(pages))
	for i := range pages {
		addNode(nodes, &pages[i])
	}
	counts := make(map[edgeKey]int)
	for i := range edges {
		edge := &edges[i]
		to, ok := targetNode(nodes, &edge.Resolved)
		if !ok {
			continue
		}
		addNode(nodes, &edge.From)
		counts[edgeKey{from: edge.From.ID, to: to, kind: edge.Resolved.Raw.Kind}]++
	}
	return nodes, sortedEdges(counts)
}

func addNode(nodes map[string]Node, page *wiki.Summary) {
	if _, ok := nodes[page.ID]; ok {
		return
	}
	nodes[page.ID] = Node{ID: page.ID, Scope: page.Scope, Path: page.Path, Title: page.Title, Tags: page.Tags}
}

// targetNode is the node id a resolved link points at. A link that is
// unknown, because its scope is not here, points at nothing.
func targetNode(nodes map[string]Node, res *Resolved) (string, bool) {
	switch res.Status {
	case StatusOK:
		if res.Target == nil {
			return "", false
		}
		addNode(nodes, res.Target)
		return res.Target.ID, true
	case StatusBroken:
		return addMissing(nodes, res), true
	}
	return "", false
}

func addMissing(nodes map[string]Node, res *Resolved) string {
	name := missingName(&res.Raw)
	id := "missing:" + res.Scope.String() + "/" + name
	if _, ok := nodes[id]; !ok {
		nodes[id] = Node{ID: id, Scope: res.Scope, Path: name, Title: name, Missing: true}
	}
	return id
}

func missingName(raw *Raw) string {
	for _, name := range []string{raw.Path, raw.Title, raw.ID, raw.Text} {
		if name != "" {
			return name
		}
	}
	return ""
}

func sortedEdges(counts map[edgeKey]int) []GraphEdge {
	edges := make([]GraphEdge, 0, len(counts))
	for key, count := range counts {
		edges = append(edges, GraphEdge{From: key.from, To: key.to, Kind: key.kind, Count: count})
	}
	slices.SortFunc(edges, compareEdges)
	return edges
}

func compareEdges(a, b GraphEdge) int {
	return cmp.Or(cmp.Compare(a.From, b.From), cmp.Compare(a.To, b.To), cmp.Compare(string(a.Kind), string(b.Kind)))
}

func setDegrees(nodes map[string]Node, edges []GraphEdge) {
	for _, edge := range edges {
		bumpDegree(nodes, edge.From)
		bumpDegree(nodes, edge.To)
	}
}

func bumpDegree(nodes map[string]Node, id string) {
	node := nodes[id]
	node.Degree++
	nodes[id] = node
}

// selectNodes keeps the nodes near the root, or all of them, and at most the
// limit of them, highest degree first. Its nodes are sorted by id.
func selectNodes(nodes map[string]Node, edges []GraphEdge, opts GraphOptions) ([]Node, bool) {
	inScope := nodesNear(nodes, edges, opts)
	limit := nodeLimit(opts.Limit)
	if len(inScope) <= limit {
		return inScope, false
	}
	slices.SortFunc(inScope, byDegreeThenID)
	kept := slices.Clone(inScope[:limit])
	slices.SortFunc(kept, byID)
	return kept, true
}

func byDegreeThenID(a, b Node) int { //nolint:gocritic // hugeParam: slices.SortFunc passes values.
	return cmp.Or(cmp.Compare(b.Degree, a.Degree), cmp.Compare(a.ID, b.ID))
}

func byID(a, b Node) int { //nolint:gocritic // hugeParam: slices.SortFunc passes values.
	return cmp.Compare(a.ID, b.ID)
}

func nodesNear(nodes map[string]Node, edges []GraphEdge, opts GraphOptions) []Node {
	whole := opts.Root == ""
	near := map[string]bool{}
	if !whole {
		near = neighborhood(opts.Root, edges, depthOf(opts.Depth))
	}
	out := make([]Node, 0, len(nodes))
	for _, id := range slices.Sorted(maps.Keys(nodes)) {
		if whole || near[id] {
			out = append(out, nodes[id])
		}
	}
	return out
}

// neighborhood is root and the ids within depth links of it, in either
// direction.
func neighborhood(root string, edges []GraphEdge, depth int) map[string]bool {
	adjacent := make(map[string][]string)
	for _, edge := range edges {
		adjacent[edge.From] = append(adjacent[edge.From], edge.To)
		adjacent[edge.To] = append(adjacent[edge.To], edge.From)
	}
	seen := map[string]bool{root: true}
	frontier := []string{root}
	for range depth {
		var next []string
		for _, id := range frontier {
			next = appendUnseen(next, seen, adjacent[id])
		}
		frontier = next
	}
	return seen
}

func appendUnseen(next []string, seen map[string]bool, ids []string) []string {
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		next = append(next, id)
	}
	return next
}

func depthOf(depth int) int {
	return min(max(depth, 1), maxGraphDepth)
}

func nodeLimit(limit int) int {
	if limit < 1 || limit > maxGraphNodes {
		return maxGraphNodes
	}
	return limit
}

// keepEdges keeps the edges whose two ends are both among nodes, and at most
// maxGraphEdges of them.
func keepEdges(edges []GraphEdge, nodes []Node) ([]GraphEdge, bool) {
	present := make(map[string]bool, len(nodes))
	for _, node := range nodes {
		present[node.ID] = true
	}
	kept := make([]GraphEdge, 0, len(edges))
	for _, edge := range edges {
		if present[edge.From] && present[edge.To] {
			kept = append(kept, edge)
		}
	}
	if len(kept) > maxGraphEdges {
		return kept[:maxGraphEdges], true
	}
	return kept, false
}
