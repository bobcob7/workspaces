package links

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/wiki"
)

var (
	pageA = wiki.Summary{ID: "wp-aaaaaaaaaaaa", Path: "a", Scope: localScope}
	pageB = wiki.Summary{ID: "wp-bbbbbbbbbbbb", Path: "b", Scope: localScope}
	pageC = wiki.Summary{ID: "wp-cccccccccccc", Path: "c", Scope: localScope}
)

func okEdge(from, to *wiki.Summary) ResolvedEdge {
	return ResolvedEdge{
		From:     *from,
		Resolved: Resolved{Raw: Raw{Kind: KindMarkdown}, Status: StatusOK, Target: to},
	}
}

func nodeIDs(nodes []Node) []string {
	ids := make([]string, 0, len(nodes))
	for _, node := range nodes {
		ids = append(ids, node.ID)
	}
	return ids
}

func TestBuildGraph(t *testing.T) {
	t.Run("dedups edges per from, to and kind, with a count", func(t *testing.T) {
		edges := []ResolvedEdge{okEdge(&pageA, &pageB), okEdge(&pageA, &pageB)}
		graph := BuildGraph([]wiki.Summary{pageA, pageB}, edges, GraphOptions{})
		require.Len(t, graph.Edges, 1)
		assert.Equal(t, GraphEdge{From: pageA.ID, To: pageB.ID, Kind: KindMarkdown, Count: 2}, graph.Edges[0])
		assert.False(t, graph.Truncated)
	})
	t.Run("adds a missing node for a broken target", func(t *testing.T) {
		broken := ResolvedEdge{
			From: pageA,
			Resolved: Resolved{
				Raw:    Raw{Kind: KindWikilink, Path: "gone", Title: "gone"},
				Scope:  localScope,
				Status: StatusBroken,
				Reason: ReasonNotFound,
			},
		}
		graph := BuildGraph([]wiki.Summary{pageA}, []ResolvedEdge{broken}, GraphOptions{})
		require.Len(t, graph.Nodes, 2)
		assert.Equal(t, []string{"missing:local/gone", pageA.ID}, nodeIDs(graph.Nodes))
		assert.True(t, graph.Nodes[0].Missing)
		assert.Equal(t, 1, graph.Nodes[0].Degree)
		assert.Equal(t, "missing:local/gone", graph.Edges[0].To)
	})
	t.Run("skips links whose scope is unavailable", func(t *testing.T) {
		unknown := ResolvedEdge{From: pageA, Resolved: Resolved{Status: StatusUnknown}}
		graph := BuildGraph([]wiki.Summary{pageA}, []ResolvedEdge{unknown}, GraphOptions{})
		assert.Empty(t, graph.Edges)
		assert.Equal(t, []string{pageA.ID}, nodeIDs(graph.Nodes))
	})
	t.Run("depth 1 stops at the neighbours of the root, in both directions", func(t *testing.T) {
		edges := []ResolvedEdge{okEdge(&pageA, &pageB), okEdge(&pageB, &pageC)}
		pages := []wiki.Summary{pageA, pageB, pageC}
		graph := BuildGraph(pages, edges, GraphOptions{Root: pageB.ID, Depth: 1})
		assert.Equal(t, []string{pageA.ID, pageB.ID, pageC.ID}, nodeIDs(graph.Nodes))
		graph = BuildGraph(pages, edges, GraphOptions{Root: pageA.ID, Depth: 1})
		assert.Equal(t, []string{pageA.ID, pageB.ID}, nodeIDs(graph.Nodes))
	})
	t.Run("depth 2 reaches two links away", func(t *testing.T) {
		edges := []ResolvedEdge{okEdge(&pageA, &pageB), okEdge(&pageB, &pageC)}
		graph := BuildGraph([]wiki.Summary{pageA, pageB, pageC}, edges, GraphOptions{Root: pageA.ID, Depth: 2})
		assert.Equal(t, []string{pageA.ID, pageB.ID, pageC.ID}, nodeIDs(graph.Nodes))
	})
	t.Run("keeps every node at exactly the default limit", func(t *testing.T) {
		graph := BuildGraph(pagesWithIDs(maxGraphNodes), nil, GraphOptions{})
		assert.Len(t, graph.Nodes, maxGraphNodes)
		assert.False(t, graph.Truncated)
	})
	t.Run("keeps every node at exactly an explicit limit", func(t *testing.T) {
		graph := BuildGraph([]wiki.Summary{pageA, pageB}, nil, GraphOptions{Limit: 2})
		assert.Len(t, graph.Nodes, 2)
		assert.False(t, graph.Truncated)
	})
	t.Run("truncates one node past the default limit, keeping the highest degree", func(t *testing.T) {
		pages := pagesWithIDs(maxGraphNodes + 1)
		hub := pages[maxGraphNodes]
		edges := []ResolvedEdge{okEdge(&hub, &pages[0]), okEdge(&hub, &pages[1]), okEdge(&hub, &pages[2])}
		graph := BuildGraph(pages, edges, GraphOptions{})
		ids := nodeIDs(graph.Nodes)
		assert.True(t, graph.Truncated)
		assert.Len(t, ids, maxGraphNodes)
		assert.Contains(t, ids, hub.ID)
		assert.NotContains(t, ids, pages[maxGraphNodes-1].ID)
	})
	t.Run("clamps the node limit to 2000", func(t *testing.T) {
		graph := BuildGraph(pagesWithIDs(maxGraphNodes+1), nil, GraphOptions{Limit: 5000})
		assert.Len(t, graph.Nodes, maxGraphNodes)
		assert.True(t, graph.Truncated)
	})
	t.Run("keeps the highest-degree nodes past the limit", func(t *testing.T) {
		edges := []ResolvedEdge{okEdge(&pageA, &pageB), okEdge(&pageC, &pageB)}
		graph := BuildGraph([]wiki.Summary{pageA, pageB, pageC}, edges, GraphOptions{Limit: 2})
		assert.True(t, graph.Truncated)
		assert.Equal(t, []string{pageA.ID, pageB.ID}, nodeIDs(graph.Nodes))
		assert.Equal(t, []GraphEdge{{From: pageA.ID, To: pageB.ID, Kind: KindMarkdown, Count: 1}}, graph.Edges)
	})
	t.Run("keeps exactly 5000 edges without truncation", func(t *testing.T) {
		pages := pagesWithIDs(100)
		graph := BuildGraph(pages, pairEdges(pages, maxGraphEdges), GraphOptions{})
		assert.Len(t, graph.Edges, maxGraphEdges)
		assert.False(t, graph.Truncated)
	})
	t.Run("truncates past 5000 edges", func(t *testing.T) {
		pages := pagesWithIDs(100)
		graph := BuildGraph(pages, pairEdges(pages, maxGraphEdges+1), GraphOptions{})
		assert.Len(t, graph.Edges, maxGraphEdges)
		assert.True(t, graph.Truncated)
	})
}

func pagesWithIDs(count int) []wiki.Summary {
	pages := make([]wiki.Summary, 0, count)
	for i := range count {
		pages = append(pages, wiki.Summary{ID: fmt.Sprintf("wp-%012x", i+1), Scope: localScope})
	}
	return pages
}

// pairEdges makes count edges, each between a different pair of pages.
func pairEdges(pages []wiki.Summary, count int) []ResolvedEdge {
	edges := make([]ResolvedEdge, 0, count)
	for i := range pages {
		for j := range pages {
			if i == j {
				continue
			}
			if len(edges) == count {
				return edges
			}
			edges = append(edges, okEdge(&pages[i], &pages[j]))
		}
	}
	return edges
}
