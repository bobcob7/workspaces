package global

import (
	"fmt"
	"time"

	"github.com/bobcob7/workspaces/internal/wiki"
	"github.com/bobcob7/workspaces/internal/wiki/links"
	"github.com/bobcob7/workspaces/internal/wiki/search"
	"github.com/bobcob7/workspaces/internal/wiki/wikihttp"
)

// globalScope is the scope every page of the global wiki is in.
func globalScope() wiki.Scope {
	return wiki.Scope{Kind: wiki.KindGlobal}
}

// summaryFromWire is the domain summary of s.
func summaryFromWire(s wikihttp.Summary) (wiki.Summary, error) { //nolint:gocritic // hugeParam: the design fixes this value parameter.
	scope, err := wiki.ParseScope(s.Scope)
	if err != nil {
		return wiki.Summary{}, fmt.Errorf("reading a page's scope: %w", err)
	}
	updated, err := parseWireTime(s.UpdatedAt)
	if err != nil {
		return wiki.Summary{}, err
	}
	return wiki.Summary{
		ID:            s.ID,
		Path:          s.Path,
		Title:         s.Title,
		ETag:          s.ETag,
		IDProvisional: s.IDProvisional,
		Scope:         scope,
		Tags:          s.Tags,
		UpdatedAt:     updated,
		Size:          s.Size,
		Stale:         s.Stale,
	}, nil
}

// summariesFromWire is summaryFromWire for each of ss.
func summariesFromWire(ss []wikihttp.Summary) ([]wiki.Summary, error) {
	out := make([]wiki.Summary, 0, len(ss))
	for i := range ss {
		s, err := summaryFromWire(ss[i])
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

// pageFromWire is the domain page of p.
func pageFromWire(p wikihttp.Page) (*wiki.Page, error) { //nolint:gocritic // hugeParam: the design fixes this value parameter.
	scope, err := wiki.ParseScope(p.Scope)
	if err != nil {
		return nil, fmt.Errorf("reading a page's scope: %w", err)
	}
	created, err := parseWireTime(p.CreatedAt)
	if err != nil {
		return nil, err
	}
	updated, err := parseWireTime(p.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &wiki.Page{
		ID:            p.ID,
		IDProvisional: p.IDProvisional,
		Scope:         scope,
		Path:          p.Path,
		Title:         p.Title,
		Tags:          p.Tags,
		Aliases:       p.Aliases,
		Extra:         p.Frontmatter,
		CreatedAt:     created,
		UpdatedAt:     updated,
		Body:          p.Body,
		ETag:          p.ETag,
		Size:          p.Size,
	}, nil
}

// rawsFromWire is the domain links of raws.
func rawsFromWire(raws []wikihttp.Raw) ([]links.Raw, error) {
	out := make([]links.Raw, 0, len(raws))
	for i := range raws {
		raw, err := rawFromWire(raws[i])
		if err != nil {
			return nil, err
		}
		out = append(out, raw)
	}
	return out, nil
}

// rawFromWire is the domain link of r.
func rawFromWire(r wikihttp.Raw) (links.Raw, error) { //nolint:gocritic // hugeParam: the design fixes this value parameter.
	raw := links.Raw{
		Kind:     links.Kind(r.Kind),
		Text:     r.Text,
		Line:     r.Line,
		ID:       deref(r.ID),
		Path:     deref(r.Path),
		Title:    deref(r.Title),
		Fragment: deref(r.Fragment),
		Invalid:  deref(r.Invalid),
	}
	if r.Scope == nil {
		return raw, nil
	}
	scope, err := wiki.ParseScope(*r.Scope)
	if err != nil {
		return links.Raw{}, fmt.Errorf("reading a link's scope: %w", err)
	}
	raw.Scope = &scope
	return raw, nil
}

// backlinksFromWire is the domain backlink edges of bl.
func backlinksFromWire(bl []wikihttp.Backlink) ([]links.BacklinkEdge, error) {
	out := make([]links.BacklinkEdge, 0, len(bl))
	for i := range bl {
		from, err := summaryFromWire(bl[i].Page)
		if err != nil {
			return nil, err
		}
		out = append(out, links.BacklinkEdge{
			From: from,
			Raw:  links.Raw{Kind: links.Kind(bl[i].Kind), Text: bl[i].Text, Line: bl[i].Line},
		})
	}
	return out, nil
}

// hitsFromWire is the domain search hits of hits.
func hitsFromWire(hits []wikihttp.Hit) ([]search.Hit, error) {
	out := make([]search.Hit, 0, len(hits))
	for i := range hits {
		summary, err := summaryFromWire(hits[i].Page)
		if err != nil {
			return nil, err
		}
		out = append(out, search.Hit{Summary: summary, Score: hits[i].Score, Snippet: hits[i].Snippet, Highlights: hits[i].Highlights})
	}
	return out, nil
}

// graphFromWire is the domain graph of g.
func graphFromWire(g wikihttp.Graph) (*links.Graph, error) { //nolint:gocritic // hugeParam: the design fixes this value parameter.
	out := &links.Graph{Truncated: g.Truncated, Nodes: make([]links.Node, 0, len(g.Nodes)), Edges: make([]links.GraphEdge, 0, len(g.Edges))}
	for i := range g.Nodes {
		scope, err := wiki.ParseScope(g.Nodes[i].Scope)
		if err != nil {
			return nil, fmt.Errorf("reading a graph node's scope: %w", err)
		}
		out.Nodes = append(out.Nodes, links.Node{
			ID: g.Nodes[i].ID, Scope: scope, Path: g.Nodes[i].Path, Title: g.Nodes[i].Title,
			Tags: g.Nodes[i].Tags, Degree: g.Nodes[i].Degree, Missing: g.Nodes[i].Missing,
		})
	}
	for i := range g.Edges {
		e := g.Edges[i]
		out.Edges = append(out.Edges, links.GraphEdge{From: e.From, To: e.To, Kind: links.Kind(e.Kind), Count: e.Count})
	}
	return out, nil
}

// parseWireTime reads an RFC 3339 time the server sent.
func parseWireTime(s string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("reading a time %q: %w", s, err)
	}
	return t, nil
}

// deref is s, or "" for nil.
func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// optionalString is s, or nil for "", which the protocol sends as null.
func optionalString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
