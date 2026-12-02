package wikihttp

import (
	"time"

	"github.com/bobcob7/workspaces/internal/wiki"
	"github.com/bobcob7/workspaces/internal/wiki/links"
)

// Protocol is the version of the global wiki API this package speaks.
const Protocol = 1

// HeaderProtocol is the header every answer carries, with Protocol.
const HeaderProtocol = "Ws-Wiki-Protocol"

// Summary is a page without its body, as the protocol sends it.
type Summary struct {
	ID            string   `json:"id"`
	IDProvisional bool     `json:"id_provisional"`
	Scope         string   `json:"scope"`
	Path          string   `json:"path"`
	Ref           string   `json:"ref"`
	Title         string   `json:"title"`
	Tags          []string `json:"tags"`
	ETag          string   `json:"etag"`
	UpdatedAt     string   `json:"updated_at"`
	Size          int64    `json:"size"`
	Stale         bool     `json:"stale"`
}

// Page is a page with its metadata and body, as the protocol sends it.
type Page struct {
	ID            string         `json:"id"`
	IDProvisional bool           `json:"id_provisional"`
	Scope         string         `json:"scope"`
	Path          string         `json:"path"`
	Ref           string         `json:"ref"`
	Title         string         `json:"title"`
	Tags          []string       `json:"tags"`
	Aliases       []string       `json:"aliases"`
	Frontmatter   map[string]any `json:"frontmatter"`
	CreatedAt     string         `json:"created_at"`
	UpdatedAt     string         `json:"updated_at"`
	ETag          string         `json:"etag"`
	Size          int64          `json:"size"`
	Stale         bool           `json:"stale"`
	Body          string         `json:"body"`
}

// Raw is a link as written in a page, before it is resolved.
type Raw struct {
	Kind     string  `json:"kind"`
	Text     string  `json:"text"`
	Line     int     `json:"line"`
	Fragment *string `json:"fragment"`
	Scope    *string `json:"scope"`
	ID       *string `json:"id"`
	Path     *string `json:"path"`
	Title    *string `json:"title"`
	Invalid  *string `json:"invalid"`
}

// Backlink is a link in another page that points at this one.
type Backlink struct {
	Page Summary `json:"page"`
	Kind string  `json:"kind"`
	Text string  `json:"text"`
	Line int     `json:"line"`
}

// Hit is one search result.
type Hit struct {
	Page       Summary  `json:"page"`
	Score      float64  `json:"score"`
	Snippet    string   `json:"snippet"`
	Highlights [][2]int `json:"highlights"`
}

// GraphNode is a page, or the missing target of a broken link, in a graph.
type GraphNode struct {
	ID      string   `json:"id"`
	Scope   string   `json:"scope"`
	Path    string   `json:"path"`
	Title   string   `json:"title"`
	Tags    []string `json:"tags"`
	Degree  int      `json:"degree"`
	Missing bool     `json:"missing"`
}

// GraphEdge is the links of one kind from one page to another, counted.
type GraphEdge struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Kind  string `json:"kind"`
	Count int    `json:"count"`
}

// Graph is the wire form of links.Graph.
type Graph struct {
	Nodes     []GraphNode `json:"nodes"`
	Edges     []GraphEdge `json:"edges"`
	Truncated bool        `json:"truncated"`
	Warnings  []string    `json:"warnings"`
}

// ChangeEntry is one entry of the change feed, as the protocol sends it.
type ChangeEntry struct {
	ID        string `json:"id"`
	Path      string `json:"path"`
	ETag      string `json:"etag"`
	UpdatedAt string `json:"updated_at"`
	Deleted   bool   `json:"deleted"`
}

// HealthAnswer is GET /v1/wiki/health's answer.
type HealthAnswer struct {
	Protocol int      `json:"protocol"`
	Server   string   `json:"server"`
	Pages    int      `json:"pages"`
	Warnings []string `json:"warnings"`
}

// PageAnswer is a single page: the full page, or a summary for resolve.
type PageAnswer struct {
	Page     *Page    `json:"page"`
	Warnings []string `json:"warnings"`
}

// SummaryAnswer is a single page's summary.
type SummaryAnswer struct {
	Page     Summary  `json:"page"`
	Warnings []string `json:"warnings"`
}

// PagesAnswer is one page of a list; Next is null at the end.
type PagesAnswer struct {
	Pages    []Summary `json:"pages"`
	Next     *string   `json:"next"`
	Warnings []string  `json:"warnings"`
}

// PutAnswer is a write's answer; Created is true for a new page.
type PutAnswer struct {
	Page     Page     `json:"page"`
	Created  bool     `json:"created"`
	Warnings []string `json:"warnings"`
}

// MoveAnswer is a move's answer, with the pages whose links were rewritten.
type MoveAnswer struct {
	Page      Page      `json:"page"`
	OldPath   string    `json:"old_path"`
	Rewritten []Summary `json:"rewritten"`
	Warnings  []string  `json:"warnings"`
}

// DeleteAnswer is a delete's answer.
type DeleteAnswer struct {
	Removed  Summary  `json:"removed"`
	Warnings []string `json:"warnings"`
}

// LinksAnswer is a page's outgoing links and its backlinks.
type LinksAnswer struct {
	Outgoing  []Raw      `json:"outgoing"`
	Backlinks []Backlink `json:"backlinks"`
	Warnings  []string   `json:"warnings"`
}

// BacklinksAnswer is the backlinks of a page in another scope.
type BacklinksAnswer struct {
	Backlinks []Backlink `json:"backlinks"`
	Warnings  []string   `json:"warnings"`
}

// SearchAnswer is a search's hits, the total before the limit, and warnings.
type SearchAnswer struct {
	Results  []Hit    `json:"results"`
	Total    int      `json:"total"`
	Warnings []string `json:"warnings"`
}

// ChangesAnswer is one page of the change feed; NextSince is where to continue.
type ChangesAnswer struct {
	Changes   []ChangeEntry `json:"changes"`
	NextSince string        `json:"next_since"`
	More      bool          `json:"more"`
	Warnings  []string      `json:"warnings"`
}

// formatTime writes t as the protocol does: RFC 3339 in UTC, to the second.
func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

// summaryOf is the wire form of s.
func summaryOf(s *wiki.Summary) Summary {
	return Summary{
		ID:            s.ID,
		IDProvisional: s.IDProvisional,
		Scope:         s.Scope.String(),
		Path:          s.Path,
		Ref:           s.Ref(),
		Title:         s.Title,
		Tags:          nonNilStrings(s.Tags),
		ETag:          s.ETag,
		UpdatedAt:     formatTime(s.UpdatedAt),
		Size:          s.Size,
		Stale:         s.Stale,
	}
}

// pageOf is the wire form of p, with its body.
func pageOf(p *wiki.Page) Page {
	summary := p.Summary()
	return Page{
		ID:            p.ID,
		IDProvisional: p.IDProvisional,
		Scope:         p.Scope.String(),
		Path:          p.Path,
		Ref:           summary.Ref(),
		Title:         p.Title,
		Tags:          nonNilStrings(p.Tags),
		Aliases:       nonNilStrings(p.Aliases),
		Frontmatter:   nonNilMap(p.Extra),
		CreatedAt:     formatTime(p.CreatedAt),
		UpdatedAt:     formatTime(p.UpdatedAt),
		ETag:          p.ETag,
		Size:          p.Size,
		Stale:         false,
		Body:          p.Body,
	}
}

// rawOf is the wire form of r.
func rawOf(r *links.Raw) Raw {
	return Raw{
		Kind:     string(r.Kind),
		Text:     r.Text,
		Line:     r.Line,
		Fragment: optional(r.Fragment),
		Scope:    scopeOptional(r),
		ID:       optional(r.ID),
		Path:     optional(r.Path),
		Title:    optional(r.Title),
		Invalid:  optional(r.Invalid),
	}
}

// scopeOptional is the scope a raw link names, or nil for the linking page's scope.
func scopeOptional(r *links.Raw) *string {
	if r.Scope == nil {
		return nil
	}
	name := r.Scope.String()
	return &name
}

// backlinkOf is the wire form of e.
func backlinkOf(e *links.BacklinkEdge) Backlink {
	return Backlink{
		Page: summaryOf(&e.From),
		Kind: string(e.Raw.Kind),
		Text: e.Raw.Text,
		Line: e.Raw.Line,
	}
}

// graphOf is the wire form of g.
func graphOf(g *links.Graph) Graph {
	out := Graph{Nodes: make([]GraphNode, 0, len(g.Nodes)), Edges: make([]GraphEdge, 0, len(g.Edges)), Truncated: g.Truncated, Warnings: []string{}}
	for i := range g.Nodes {
		out.Nodes = append(out.Nodes, nodeOf(&g.Nodes[i]))
	}
	for i := range g.Edges {
		out.Edges = append(out.Edges, GraphEdge{From: g.Edges[i].From, To: g.Edges[i].To, Kind: string(g.Edges[i].Kind), Count: g.Edges[i].Count})
	}
	return out
}

// nodeOf is the wire form of n.
func nodeOf(n *links.Node) GraphNode {
	return GraphNode{
		ID:      n.ID,
		Scope:   n.Scope.String(),
		Path:    n.Path,
		Title:   n.Title,
		Tags:    nonNilStrings(n.Tags),
		Degree:  n.Degree,
		Missing: n.Missing,
	}
}

// changeEntryOf is the wire form of c.
func changeEntryOf(c *Change) ChangeEntry {
	return ChangeEntry{ID: c.ID, Path: c.Path, ETag: c.ETag, UpdatedAt: formatTime(c.UpdatedAt), Deleted: c.Deleted}
}

// optional is s as a nullable string: nil for "".
func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// nonNilStrings is s, or an empty list for nil, so the wire sends [].
func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// nonNilMap is m, or an empty object for nil, so the wire sends {}.
func nonNilMap(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}
