package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/bobcob7/workspaces/internal/wiki"
	"github.com/bobcob7/workspaces/internal/wiki/hub"
	"github.com/bobcob7/workspaces/internal/wiki/links"
)

const (
	// wikiPutVersion is the only version of the JSON ws wiki put reads.
	wikiPutVersion = 1
	// wikiPutLimit is the most JSON ws wiki put reads (ADR 0088, C11).
	wikiPutLimit      = wiki.MaxPageBytes + 64<<10
	wikiGraphLimit    = 2000
	maxWikiGraphDepth = 3
	wikiPersonBy      = "person"
)

// wikiWriter makes the writes of the wiki for one caller: the hub it writes
// through, who is recorded as the writer, and the time a page file is read at.
type wikiWriter struct {
	hub *hub.Hub
	by  string
	now time.Time
}

// wikiWriteOptions are the flags of the writes. Each command reads the ones it
// has.
type wikiWriteOptions struct {
	scope     string
	baseETag  string
	title     string
	tags      []string
	keepTags  bool
	noRewrite bool
}

// wikiWriteJSON is a page as a write left it, with the links it holds.
type wikiWriteJSON struct {
	Page     wikiFullPageJSON   `json:"page"`
	Created  bool               `json:"created"`
	Links    wikiWriteLinksJSON `json:"links"`
	Warnings []string           `json:"warnings"`
}

// wikiWriteLinksJSON counts a written page's links, and lists those that
// don't resolve.
type wikiWriteLinksJSON struct {
	Outgoing   int                   `json:"outgoing"`
	Broken     []wikiLinkProblemJSON `json:"broken"`
	Unresolved []wikiLinkProblemJSON `json:"unresolved"`
}

// wikiLinkProblemJSON is a link that doesn't resolve, where it is and why.
type wikiLinkProblemJSON struct {
	Text   string `json:"text"`
	Line   int    `json:"line"`
	Reason string `json:"reason"`
}

// wikiMoveJSON is a page after mv: its new path, the old one, and the pages
// whose links changed.
type wikiMoveJSON struct {
	Page      wikiFullPageJSON `json:"page"`
	OldPath   string           `json:"old_path"`
	Rewritten []wikiPageJSON   `json:"rewritten"`
	Warnings  []string         `json:"warnings"`
}

// wikiRemoveJSON is a removed page, and its trash file.
type wikiRemoveJSON struct {
	Removed  wikiPageJSON `json:"removed"`
	Trash    *string      `json:"trash"`
	Warnings []string     `json:"warnings"`
}

// wikiPutJSON is the input of ws wiki put (design.md, ws wiki).
type wikiPutJSON struct {
	Version     int            `json:"version"`
	Scope       string         `json:"scope"`
	ID          string         `json:"id"`
	Path        string         `json:"path"`
	Title       string         `json:"title"`
	Tags        []string       `json:"tags"`
	Frontmatter map[string]any `json:"frontmatter"`
	Body        string         `json:"body"`
	BaseETag    string         `json:"base_etag"`
	CreateOnly  bool           `json:"create_only"`
}

// wikiLinksDetailJSON is a page's outgoing links and the links into it.
type wikiLinksDetailJSON struct {
	Page      wikiPageJSON       `json:"page"`
	Outgoing  []wikiOutgoingJSON `json:"outgoing"`
	Backlinks []wikiBacklinkJSON `json:"backlinks"`
	Warnings  []string           `json:"warnings"`
}

// wikiOutgoingJSON is one link out of a page, and what it resolved to.
type wikiOutgoingJSON struct {
	Kind     string        `json:"kind"`
	Text     string        `json:"text"`
	Line     int           `json:"line"`
	Fragment *string       `json:"fragment"`
	Status   string        `json:"status"`
	Reason   *string       `json:"reason"`
	Target   *wikiPageJSON `json:"target"`
}

// wikiBacklinkJSON is one link into a page, and the page it is in.
type wikiBacklinkJSON struct {
	Page wikiPageJSON `json:"page"`
	Kind string       `json:"kind"`
	Text string       `json:"text"`
	Line int          `json:"line"`
}

// wikiGraphJSON is the link graph of some scopes.
type wikiGraphJSON struct {
	Nodes     []wikiGraphNodeJSON `json:"nodes"`
	Edges     []wikiGraphEdgeJSON `json:"edges"`
	Truncated bool                `json:"truncated"`
	Warnings  []string            `json:"warnings"`
}

// wikiGraphNodeJSON is a page in the graph, or the missing target of a link.
type wikiGraphNodeJSON struct {
	ID      string   `json:"id"`
	Scope   string   `json:"scope"`
	Path    string   `json:"path"`
	Title   string   `json:"title"`
	Tags    []string `json:"tags"`
	Degree  int      `json:"degree"`
	Missing bool     `json:"missing"`
}

// wikiGraphEdgeJSON counts the links of one kind from one page to another.
type wikiGraphEdgeJSON struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Kind  string `json:"kind"`
	Count int    `json:"count"`
}

// wikiCheckJSON is the link check of some scopes.
type wikiCheckJSON struct {
	Broken      []wikiProblemJSON `json:"broken"`
	Unresolved  []wikiProblemJSON `json:"unresolved"`
	Orphans     []wikiPageJSON    `json:"orphans"`
	Provisional []wikiPageJSON    `json:"provisional"`
	FixedIDs    []wikiPageJSON    `json:"fixed_ids"`
	Warnings    []string          `json:"warnings"`
}

// wikiProblemJSON is a link a check reports, and the page it is in.
type wikiProblemJSON struct {
	Page   wikiPageJSON `json:"page"`
	Text   string       `json:"text"`
	Line   int          `json:"line"`
	Reason string       `json:"reason"`
}

// wikiGraphOptions are the flags of graph.
type wikiGraphOptions struct {
	scopes []string
	root   string
	depth  int
	limit  int
}

// wikiCheckOptions are the flags of check.
type wikiCheckOptions struct {
	scopes []string
	fixIDs bool
}

// create writes a new page at path in scope, from data, a page file. Front
// matter in data is honoured, but it may not carry an id (W4).
func (w wikiWriter) create(ctx context.Context, scope wiki.Scope, path string, data []byte, opts *wikiWriteOptions) (wikiWriteJSON, error) {
	page, err := wiki.Parse(scope, path, data, w.now)
	if err != nil {
		return wikiWriteJSON{}, wikiError(err)
	}
	if !page.IDProvisional {
		return wikiWriteJSON{}, newError(codeWikiInvalid, fmt.Errorf("a new page takes no id: remove id from %s's front matter: %w", path, wiki.ErrInvalid))
	}
	b, err := w.hub.Backend(ctx, scope)
	if err != nil {
		return wikiWriteJSON{}, wikiError(err)
	}
	return w.put(ctx, b, &wiki.PutRequest{
		Path:       page.Path,
		Title:      titleOf(opts.title, page.Title),
		Tags:       tagsOf(opts, page.Tags, nil),
		Extra:      page.Extra,
		Body:       page.Body,
		CreateOnly: true,
		By:         w.by,
	}, nil)
}

// update replaces the page ref with data, a page file. Its id, if the front
// matter names one, must be the page's (wiki_invalid otherwise).
func (w wikiWriter) update(ctx context.Context, ref string, data []byte, opts *wikiWriteOptions) (wikiWriteJSON, error) {
	b, page, warnings, err := w.hub.ResolvePathOrRef(ctx, ref)
	if err != nil {
		return wikiWriteJSON{}, wikiError(err)
	}
	input, err := wiki.Parse(page.Scope, page.Path, data, w.now)
	if err != nil {
		return wikiWriteJSON{}, wikiError(err)
	}
	if err := checkInputID(input, page); err != nil {
		return wikiWriteJSON{}, err
	}
	return w.put(ctx, b, w.updateRequest(input, page, opts), append(warnings, noBaseETagWarnings(opts.baseETag, "overwritten")...))
}

// updateRequest is the write that replaces page with input.
func (w wikiWriter) updateRequest(input, page *wiki.Page, opts *wikiWriteOptions) *wiki.PutRequest {
	return &wiki.PutRequest{
		ID:       page.ID,
		Path:     page.Path,
		Title:    titleOf(opts.title, input.Title),
		Tags:     tagsOf(opts, input.Tags, page.Tags),
		Extra:    input.Extra,
		Body:     input.Body,
		BaseETag: opts.baseETag,
		By:       w.by,
	}
}

// checkInputID is wiki_invalid unless input has no id or page's id.
func checkInputID(input, page *wiki.Page) error {
	if input.IDProvisional || input.ID == page.ID {
		return nil
	}
	return newError(codeWikiInvalid, fmt.Errorf("front matter id %s is not the id of %s: %w", input.ID, page.Path, wiki.ErrInvalid))
}

// put writes req and reports the page with its links.
func (w wikiWriter) put(ctx context.Context, b hub.Backend, req *wiki.PutRequest, warnings []string) (wikiWriteJSON, error) {
	res, err := b.Put(ctx, req)
	if err != nil {
		return wikiWriteJSON{}, wikiError(err)
	}
	out, err := w.hub.Outgoing(ctx, res.Page)
	if err != nil {
		return wikiWriteJSON{}, wikiError(err)
	}
	return wikiWriteJSON{
		Page:     pageJSON(res.Page, false),
		Created:  res.Created,
		Links:    writeLinksOf(out),
		Warnings: emptySlice(append(warnings, res.Warnings...)),
	}, nil
}

// move renames the page ref to newPath. Its links are rewritten unless
// opts.noRewrite (W5).
func (w wikiWriter) move(ctx context.Context, ref, newPath string, opts *wikiWriteOptions) (wikiMoveJSON, error) {
	b, page, warnings, err := w.hub.ResolvePathOrRef(ctx, ref)
	if err != nil {
		return wikiMoveJSON{}, wikiError(err)
	}
	res, err := b.Move(ctx, &wiki.MoveRequest{
		ID:       page.ID,
		NewPath:  newPath,
		BaseETag: opts.baseETag,
		Rewrite:  !opts.noRewrite,
	})
	if err != nil {
		return wikiMoveJSON{}, wikiError(err)
	}
	warnings = append(warnings, noBaseETagWarnings(opts.baseETag, "moved")...)
	return wikiMoveJSON{
		Page:      pageJSON(res.Page, false),
		OldPath:   res.OldPath,
		Rewritten: summariesJSON(res.Rewritten),
		Warnings:  emptySlice(append(warnings, res.Warnings...)),
	}, nil
}

// remove deletes the page ref. Its file goes to the trash, except for a
// global or repo page (W7).
func (w wikiWriter) remove(ctx context.Context, ref string, opts *wikiWriteOptions) (wikiRemoveJSON, error) {
	b, page, warnings, err := w.hub.ResolvePathOrRef(ctx, ref)
	if err != nil {
		return wikiRemoveJSON{}, wikiError(err)
	}
	res, err := b.Delete(ctx, page.ID, opts.baseETag)
	if err != nil {
		return wikiRemoveJSON{}, wikiError(err)
	}
	warnings = append(warnings, noBaseETagWarnings(opts.baseETag, "removed")...)
	return wikiRemoveJSON{
		Removed:  wikiSummary(&res.Removed),
		Trash:    stringOrNil(res.Trash),
		Warnings: emptySlice(append(warnings, res.Warnings...)),
	}, nil
}

// putJSON is ws wiki put: it updates the page with the id in in, or else the
// page at its path, and creates one when no page is there.
func (w wikiWriter) putJSON(ctx context.Context, in *wikiPutJSON) (wikiWriteJSON, error) {
	if in.Version != wikiPutVersion {
		return wikiWriteJSON{}, usageErrorf("put reads version %d, not %d", wikiPutVersion, in.Version)
	}
	scope, err := wiki.ParseScope(in.Scope)
	if err != nil {
		return wikiWriteJSON{}, wikiError(err)
	}
	b, err := w.hub.Backend(ctx, scope)
	if err != nil {
		return wikiWriteJSON{}, wikiError(err)
	}
	if in.ID != "" {
		return w.putByID(ctx, b, in)
	}
	if !in.CreateOnly {
		id, err := pageIDAt(ctx, b, in.Path)
		if err != nil {
			return wikiWriteJSON{}, err
		}
		if id != "" {
			in.ID = id
			return w.putByID(ctx, b, in)
		}
	}
	return w.put(ctx, b, &wiki.PutRequest{
		Path:       in.Path,
		Title:      in.Title,
		Tags:       in.Tags,
		Extra:      in.Frontmatter,
		Body:       in.Body,
		CreateOnly: in.CreateOnly,
		By:         w.by,
	}, nil)
}

// putByID updates the page with in.ID. Its path must be in.Path: a rename is
// mv (wiki_invalid otherwise).
func (w wikiWriter) putByID(ctx context.Context, b hub.Backend, in *wikiPutJSON) (wikiWriteJSON, error) {
	page, err := b.Get(ctx, wiki.PageRef{ID: in.ID})
	if err != nil {
		return wikiWriteJSON{}, wikiError(err)
	}
	if page.Path != in.Path {
		return wikiWriteJSON{}, newError(codeWikiInvalid, fmt.Errorf("page %s is at %s, not %s: use mv: %w", in.ID, page.Path, in.Path, wiki.ErrInvalid))
	}
	return w.put(ctx, b, &wiki.PutRequest{
		ID:       page.ID,
		Path:     page.Path,
		Title:    in.Title,
		Tags:     in.Tags,
		Extra:    in.Frontmatter,
		Body:     in.Body,
		BaseETag: in.BaseETag,
		By:       w.by,
	}, noBaseETagWarnings(in.BaseETag, "overwritten"))
}

// pageIDAt is the id of the page at path in b, or "" when no page is there.
// Any other failure to look is returned.
func pageIDAt(ctx context.Context, b hub.Backend, path string) (string, error) {
	page, err := b.Get(ctx, wiki.PageRef{Path: path})
	if errors.Is(err, wiki.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", wikiError(err)
	}
	if page.Path != path {
		return "", nil
	}
	return page.ID, nil
}

// titleOf is the flag's title when one is given, else the page file's.
func titleOf(flag, fromFile string) string {
	if flag != "" {
		return flag
	}
	return fromFile
}

// tagsOf is the tags a write gives its page: --tag when given, the page's own
// with --keep-tags, the file's when it has tags, else the page's (W6).
func tagsOf(opts *wikiWriteOptions, fromFile, current []string) []string {
	switch {
	case len(opts.tags) > 0:
		return opts.tags
	case opts.keepTags:
		return current
	case len(fromFile) > 0:
		return fromFile
	}
	return current
}

// noBaseETagWarnings is the warning a write without --base-etag gets (W6).
func noBaseETagWarnings(baseETag, verb string) []string {
	if baseETag != "" {
		return nil
	}
	return []string{fmt.Sprintf("no --base-etag: the page was %s without a conflict check", verb)}
}

// writeLinksOf counts the links of a written page and lists the ones that
// don't resolve.
func writeLinksOf(out []links.Resolved) wikiWriteLinksJSON {
	counts := wikiWriteLinksJSON{Outgoing: len(out), Broken: []wikiLinkProblemJSON{}, Unresolved: []wikiLinkProblemJSON{}}
	for i := range out {
		switch out[i].Status {
		case links.StatusBroken:
			counts.Broken = append(counts.Broken, linkProblemOf(&out[i]))
		case links.StatusUnknown:
			counts.Unresolved = append(counts.Unresolved, linkProblemOf(&out[i]))
		}
	}
	return counts
}

func linkProblemOf(r *links.Resolved) wikiLinkProblemJSON {
	return wikiLinkProblemJSON{Text: r.Raw.Text, Line: r.Raw.Line, Reason: r.Reason}
}

// linksWiki is the links out of the page ref and into it (ws machine wiki
// links, ws wiki links).
func linksWiki(ctx context.Context, h *hub.Hub, ref string) (wikiLinksDetailJSON, error) {
	_, page, warnings, err := h.ResolvePathOrRef(ctx, ref)
	if err != nil {
		return wikiLinksDetailJSON{}, wikiError(err)
	}
	out, err := h.Outgoing(ctx, page)
	if err != nil {
		return wikiLinksDetailJSON{}, wikiError(err)
	}
	backlinks, err := h.Backlinks(ctx, page)
	if err != nil {
		return wikiLinksDetailJSON{}, wikiError(err)
	}
	return wikiLinksDetailJSON{
		Page:      wikiSummary(summaryOf(page)),
		Outgoing:  outgoingJSON(out),
		Backlinks: backlinksJSON(backlinks),
		Warnings:  emptySlice(warnings),
	}, nil
}

func outgoingJSON(out []links.Resolved) []wikiOutgoingJSON {
	res := make([]wikiOutgoingJSON, 0, len(out))
	for i := range out {
		res = append(res, wikiOutgoingJSON{
			Kind:     string(out[i].Raw.Kind),
			Text:     out[i].Raw.Text,
			Line:     out[i].Raw.Line,
			Fragment: stringOrNil(out[i].Raw.Fragment),
			Status:   out[i].Status,
			Reason:   stringOrNil(out[i].Reason),
			Target:   targetJSON(out[i].Target),
		})
	}
	return res
}

// targetJSON is a link's target page, or nil for a link that has none.
func targetJSON(target *wiki.Summary) *wikiPageJSON {
	if target == nil {
		return nil
	}
	s := wikiSummary(target)
	return &s
}

func backlinksJSON(edges []links.BacklinkEdge) []wikiBacklinkJSON {
	res := make([]wikiBacklinkJSON, 0, len(edges))
	for i := range edges {
		res = append(res, wikiBacklinkJSON{
			Page: wikiSummary(&edges[i].From),
			Kind: string(edges[i].Raw.Kind),
			Text: edges[i].Raw.Text,
			Line: edges[i].Raw.Line,
		})
	}
	return res
}

// graphWiki is the link graph of the scopes named, or else every reachable
// scope, around the page root when one is named (ws machine wiki graph).
func graphWiki(ctx context.Context, h *hub.Hub, opts *wikiGraphOptions) (wikiGraphJSON, error) {
	if err := checkWikiGraph(opts); err != nil {
		return wikiGraphJSON{}, err
	}
	statuses, warnings, err := h.Scopes(ctx)
	if err != nil {
		return wikiGraphJSON{}, wikiError(err)
	}
	scopes, err := listTargets(opts.scopes, statuses)
	if err != nil {
		return wikiGraphJSON{}, err
	}
	graphOpts, rootWarnings, err := graphOptionsOf(ctx, h, opts)
	if err != nil {
		return wikiGraphJSON{}, err
	}
	g, err := h.Graph(ctx, scopes, graphOpts)
	if err != nil {
		return wikiGraphJSON{}, wikiError(err)
	}
	return wikiGraphJSON{
		Nodes:     graphNodesJSON(g.Nodes),
		Edges:     graphEdgesJSON(g.Edges),
		Truncated: g.Truncated,
		Warnings:  emptySlice(append(warnings, rootWarnings...)),
	}, nil
}

// checkWikiGraph is a usage error for a depth or a limit out of range.
func checkWikiGraph(opts *wikiGraphOptions) error {
	if opts.depth < 1 || opts.depth > maxWikiGraphDepth {
		return usageErrorf("--depth must be from 1 to %d, not %d", maxWikiGraphDepth, opts.depth)
	}
	return checkWikiLimit(opts.limit, wikiGraphLimit)
}

// graphOptionsOf is the graph's options, with the root page's id.
func graphOptionsOf(ctx context.Context, h *hub.Hub, opts *wikiGraphOptions) (links.GraphOptions, []string, error) {
	graphOpts := links.GraphOptions{Depth: opts.depth, Limit: opts.limit}
	if opts.root == "" {
		return graphOpts, nil, nil
	}
	_, page, warnings, err := h.ResolvePathOrRef(ctx, opts.root)
	if err != nil {
		return links.GraphOptions{}, nil, wikiError(err)
	}
	graphOpts.Root = page.ID
	return graphOpts, warnings, nil
}

func graphNodesJSON(nodes []links.Node) []wikiGraphNodeJSON {
	res := make([]wikiGraphNodeJSON, 0, len(nodes))
	for i := range nodes {
		res = append(res, wikiGraphNodeJSON{
			ID:      nodes[i].ID,
			Scope:   nodes[i].Scope.String(),
			Path:    nodes[i].Path,
			Title:   nodes[i].Title,
			Tags:    emptySlice(nodes[i].Tags),
			Degree:  nodes[i].Degree,
			Missing: nodes[i].Missing,
		})
	}
	return res
}

func graphEdgesJSON(edges []links.GraphEdge) []wikiGraphEdgeJSON {
	res := make([]wikiGraphEdgeJSON, 0, len(edges))
	for i := range edges {
		res = append(res, wikiGraphEdgeJSON{From: edges[i].From, To: edges[i].To, Kind: string(edges[i].Kind), Count: edges[i].Count})
	}
	return res
}

// checkWiki is the link check of the scopes named, or else every reachable
// scope (ws machine wiki check). fixIDs writes the ids of provisional pages
// (W4).
func checkWiki(ctx context.Context, h *hub.Hub, opts *wikiCheckOptions) (wikiCheckJSON, error) {
	statuses, warnings, err := h.Scopes(ctx)
	if err != nil {
		return wikiCheckJSON{}, wikiError(err)
	}
	scopes, err := listTargets(opts.scopes, statuses)
	if err != nil {
		return wikiCheckJSON{}, err
	}
	result, fixed, err := h.Check(ctx, scopes, opts.fixIDs)
	if err != nil {
		return wikiCheckJSON{}, wikiError(err)
	}
	return wikiCheckJSON{
		Broken:      problemsJSON(result.Broken),
		Unresolved:  problemsJSON(result.Unresolved),
		Orphans:     summariesJSON(result.Orphans),
		Provisional: summariesJSON(result.Provisional),
		FixedIDs:    summariesJSON(fixed),
		Warnings:    emptySlice(warnings),
	}, nil
}

func problemsJSON(problems []links.Problem) []wikiProblemJSON {
	res := make([]wikiProblemJSON, 0, len(problems))
	for i := range problems {
		res = append(res, wikiProblemJSON{
			Page:   wikiSummary(&problems[i].Page),
			Text:   problems[i].Raw.Text,
			Line:   problems[i].Raw.Line,
			Reason: problems[i].Reason,
		})
	}
	return res
}

// readWikiInput reads a page file, or stdin for "-", of at most a page's size
// (wiki_invalid past it).
func (a *App) readWikiInput(file string) ([]byte, error) {
	src, closeSrc, err := a.wikiInputSource(file)
	if err != nil {
		return nil, err
	}
	defer closeSrc()
	data, err := io.ReadAll(io.LimitReader(src, wiki.MaxPageBytes+1))
	if err != nil {
		return nil, newError(codeWikiInvalid, fmt.Errorf("reading %s: %w", file, err))
	}
	if len(data) > wiki.MaxPageBytes {
		return nil, newError(codeWikiInvalid, fmt.Errorf("%s is over %d bytes: %w", file, wiki.MaxPageBytes, wiki.ErrInvalid))
	}
	return data, nil
}

// wikiInputSource opens file for reading, or returns stdin for "-". The
// returned func closes it.
func (a *App) wikiInputSource(file string) (io.Reader, func(), error) {
	if file == "-" {
		return a.stdin, func() {}, nil
	}
	f, err := os.Open(file)
	if err != nil {
		return nil, nil, newError(codeWikiInvalid, fmt.Errorf("reading %s: %w", file, err))
	}
	return f, func() {
		// Read-only: a failed close loses no data.
		_ = f.Close()
	}, nil
}

// readWikiPutJSON reads ws wiki put's JSON from stdin. Unknown fields are a
// usage error.
func (a *App) readWikiPutJSON() (wikiPutJSON, error) {
	data, err := io.ReadAll(io.LimitReader(a.stdin, wikiPutLimit+1))
	if err != nil {
		return wikiPutJSON{}, newError(codeUsage, fmt.Errorf("reading stdin: %w", err))
	}
	if len(data) > wikiPutLimit {
		return wikiPutJSON{}, usageErrorf("put reads at most %d bytes of JSON", wikiPutLimit)
	}
	var in wikiPutJSON
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		return wikiPutJSON{}, newError(codeUsage, fmt.Errorf("reading put's JSON: %w", err))
	}
	return in, nil
}

// parseWriteScope is the scope named by --scope, or fallback when none is.
func parseWriteScope(name string, fallback wiki.Scope) (wiki.Scope, error) {
	if name == "" {
		return fallback, nil
	}
	s, err := wiki.ParseScope(name)
	if err != nil {
		return wiki.Scope{}, wikiError(err)
	}
	return s, nil
}

// defaultWriteScope is where a create without --scope goes: the agent's
// project, else local (W9).
func (m *agentWiki) defaultWriteScope() wiki.Scope {
	if m.project.Project != "" {
		return wiki.Scope{Kind: wiki.KindProject, Name: m.project.Project}
	}
	return wiki.Scope{Kind: wiki.KindLocal}
}

// createScope is the scope a create goes to: the one --scope names, else the
// default. When the default is offline for this caller (enrolled environments
// can't write project or local pages) the only writable scope stands in for
// it; with several, the error lists them so the agent can pass --scope.
func (m *agentWiki) createScope(ctx context.Context, name string) (wiki.Scope, error) {
	def := m.defaultWriteScope()
	scope, err := parseWriteScope(name, def)
	if err != nil || name != "" {
		return scope, err
	}
	writable, err := m.hub.WritableScopes()
	if err != nil {
		return wiki.Scope{}, wikiError(err)
	}
	if slices.Contains(writable, def) {
		return def, nil
	}
	if len(writable) == 1 {
		return writable[0], nil
	}
	names := make([]string, 0, len(writable))
	for _, s := range writable {
		names = append(names, s.String())
	}
	var cause error = &wiki.UnreachableError{Reason: "remote_environment"}
	if _, accessErr := m.hub.Backend(ctx, def); accessErr != nil {
		cause = accessErr
	}
	if len(names) > 0 {
		cause = fmt.Errorf("%w; writable scopes: %s; pass --scope", cause, strings.Join(names, ", "))
	}
	out := wikiError(cause)
	if ce, ok := errors.AsType[*cliError](out); ok {
		if ce.details == nil {
			ce.details = map[string]any{}
		}
		ce.details["writable_scopes"] = names
	}
	return wiki.Scope{}, out
}

// agentWriter is the writer for the agent in m, recorded by its workspace.
func (a *App) agentWriter(m *agentWiki) wikiWriter {
	return wikiWriter{hub: m.hub, by: m.by(), now: a.now()}
}

// by is the workspace an agent's writes are recorded as.
func (m *agentWiki) by() string {
	if m.caller.Workspace == nil {
		return ""
	}
	return m.caller.Workspace.ID
}

// personWriter is the writer for a person, through h.
func (a *App) personWriter(h *hub.Hub) wikiWriter {
	return wikiWriter{hub: h, by: wikiPersonBy, now: a.now()}
}

// newMachineWikiCreateCmd is ws machine wiki create.
func (a *App) newMachineWikiCreateCmd() *cobra.Command {
	var opts wikiWriteOptions
	cmd := &cobra.Command{
		Use:   "create <PATH> <FILE|-> [--scope <s>] [--title <t>] [--tag <t>]...",
		Short: "Create a page from a Markdown file, in your project or local scope by default",
		Args:  artifactArgs(2, "a page path and a file"),
		RunE: a.withAgentWiki(func(ctx context.Context, m *agentWiki, args []string) error {
			scope, err := m.createScope(ctx, opts.scope)
			if err != nil {
				return err
			}
			data, err := a.readWikiInput(args[1])
			if err != nil {
				return err
			}
			out, err := a.agentWriter(m).create(ctx, scope, args[0], data, &opts)
			if err != nil {
				return err
			}
			return a.writeJSON(out)
		}),
	}
	cmd.Flags().StringVar(&opts.scope, "scope", "", "the scope to create the page in (default: your project, else local)")
	addTitleTagFlags(cmd, &opts)
	return cmd
}

// newMachineWikiUpdateCmd is ws machine wiki update.
func (a *App) newMachineWikiUpdateCmd() *cobra.Command {
	var opts wikiWriteOptions
	cmd := &cobra.Command{
		Use:   "update <REF> <FILE|-> [--base-etag <e>] [--title <t>] [--tag <t>]... [--keep-tags]",
		Short: "Replace a page with a Markdown file, keeping its id and path",
		Args:  artifactArgs(2, "a page reference and a file"),
		RunE: a.withAgentWiki(func(ctx context.Context, m *agentWiki, args []string) error {
			data, err := a.readWikiInput(args[1])
			if err != nil {
				return err
			}
			out, err := a.agentWriter(m).update(ctx, args[0], data, &opts)
			if err != nil {
				return err
			}
			return a.writeJSON(out)
		}),
	}
	addUpdateFlags(cmd, &opts)
	return cmd
}

// newMachineWikiMvCmd is ws machine wiki mv.
func (a *App) newMachineWikiMvCmd() *cobra.Command {
	var opts wikiWriteOptions
	cmd := &cobra.Command{
		Use:   "mv <REF> <NEW_PATH> [--base-etag <e>] [--no-rewrite]",
		Short: "Move a page to a new path, keeping its id, and rewrite links to the old path",
		Args:  artifactArgs(2, "a page reference and a new path"),
		RunE: a.withAgentWiki(func(ctx context.Context, m *agentWiki, args []string) error {
			out, err := a.agentWriter(m).move(ctx, args[0], args[1], &opts)
			if err != nil {
				return err
			}
			return a.writeJSON(out)
		}),
	}
	addMoveFlags(cmd, &opts)
	return cmd
}

// newMachineWikiRmCmd is ws machine wiki rm.
func (a *App) newMachineWikiRmCmd() *cobra.Command {
	var opts wikiWriteOptions
	cmd := &cobra.Command{
		Use:   "rm <REF> [--base-etag <e>]",
		Short: "Remove a page, moving its file to the trash where the scope keeps one",
		Args:  artifactArgs(1, "a page reference"),
		RunE: a.withAgentWiki(func(ctx context.Context, m *agentWiki, args []string) error {
			out, err := a.agentWriter(m).remove(ctx, args[0], &opts)
			if err != nil {
				return err
			}
			return a.writeJSON(out)
		}),
	}
	addBaseETagFlag(cmd, &opts)
	return cmd
}

// newMachineWikiLinksCmd is ws machine wiki links.
func (a *App) newMachineWikiLinksCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "links <REF>",
		Short: "List the links out of a page, and the links into it",
		Args:  artifactArgs(1, "a page reference"),
		RunE: a.withAgentWiki(func(ctx context.Context, m *agentWiki, args []string) error {
			out, err := linksWiki(ctx, m.hub, args[0])
			if err != nil {
				return err
			}
			return a.writeJSON(out)
		}),
	}
}

// newMachineWikiGraphCmd is ws machine wiki graph.
func (a *App) newMachineWikiGraphCmd() *cobra.Command {
	var opts wikiGraphOptions
	cmd := &cobra.Command{
		Use:   "graph [--scope <s>]... [--root <REF>] [--depth <1-3>] [--limit <n>]",
		Short: "Show the pages and the links between them",
		Args:  noArgs,
		RunE: a.withAgentWiki(func(ctx context.Context, m *agentWiki, _ []string) error {
			out, err := graphWiki(ctx, m.hub, &opts)
			if err != nil {
				return err
			}
			return a.writeJSON(out)
		}),
	}
	addGraphFlags(cmd, &opts)
	return cmd
}

// newMachineWikiCheckCmd is ws machine wiki check.
func (a *App) newMachineWikiCheckCmd() *cobra.Command {
	var opts wikiCheckOptions
	cmd := &cobra.Command{
		Use:   "check [--scope <s>]... [--fix-ids]",
		Short: "Report broken and unresolved links, orphans and provisional ids",
		Args:  noArgs,
		RunE: a.withAgentWiki(func(ctx context.Context, m *agentWiki, _ []string) error {
			out, err := checkWiki(ctx, m.hub, &opts)
			if err != nil {
				return err
			}
			return a.writeJSON(out)
		}),
	}
	addCheckFlags(cmd, &opts)
	return cmd
}

// newWikiPutCmd is ws wiki put.
func (a *App) newWikiPutCmd() *cobra.Command {
	var workspaceID string
	cmd := &cobra.Command{
		Use:   "put - [--workspace <id>]",
		Short: "Create or update a page from JSON on stdin",
		Args:  artifactArgs(1, "- to read the JSON from stdin"),
		RunE: runE(a.withConfig(func(cmd *cobra.Command, args []string) error {
			if args[0] != "-" {
				return usageErrorf("put reads its JSON from stdin: use -")
			}
			in, err := a.readWikiPutJSON()
			if err != nil {
				return err
			}
			h, _, err := a.personWiki(workspaceID)
			if err != nil {
				return err
			}
			out, err := a.personWriter(h).putJSON(cmd.Context(), &in)
			if err != nil {
				return err
			}
			return a.writeJSON(out)
		})),
	}
	addWorkspaceFlag(cmd, &workspaceID)
	return cmd
}

// newWikiMvCmd is ws wiki mv.
func (a *App) newWikiMvCmd() *cobra.Command {
	var opts wikiWriteOptions
	var workspaceID string
	cmd := &cobra.Command{
		Use:   "mv <REF> <NEW_PATH> [--base-etag <e>] [--no-rewrite] [--workspace <id>]",
		Short: "Move a page to a new path, keeping its id",
		Args:  artifactArgs(2, "a page reference and a new path"),
		RunE: runE(a.withConfig(func(cmd *cobra.Command, args []string) error {
			h, _, err := a.personWiki(workspaceID)
			if err != nil {
				return err
			}
			out, err := a.personWriter(h).move(cmd.Context(), args[0], args[1], &opts)
			if err != nil {
				return err
			}
			return a.writeJSON(out)
		})),
	}
	addMoveFlags(cmd, &opts)
	addWorkspaceFlag(cmd, &workspaceID)
	return cmd
}

// newWikiRmCmd is ws wiki rm.
func (a *App) newWikiRmCmd() *cobra.Command {
	var opts wikiWriteOptions
	var workspaceID string
	cmd := &cobra.Command{
		Use:   "rm <REF> [--base-etag <e>] [--workspace <id>]",
		Short: "Remove a page",
		Args:  artifactArgs(1, "a page reference"),
		RunE: runE(a.withConfig(func(cmd *cobra.Command, args []string) error {
			h, _, err := a.personWiki(workspaceID)
			if err != nil {
				return err
			}
			out, err := a.personWriter(h).remove(cmd.Context(), args[0], &opts)
			if err != nil {
				return err
			}
			return a.writeJSON(out)
		})),
	}
	addBaseETagFlag(cmd, &opts)
	addWorkspaceFlag(cmd, &workspaceID)
	return cmd
}

// newWikiLinksCmd is ws wiki links.
func (a *App) newWikiLinksCmd() *cobra.Command {
	var workspaceID string
	cmd := &cobra.Command{
		Use:   "links <REF> [--workspace <id>]",
		Short: "List the links out of a page, and the links into it",
		Args:  artifactArgs(1, "a page reference"),
		RunE: runE(a.withConfig(func(cmd *cobra.Command, args []string) error {
			h, _, err := a.personWiki(workspaceID)
			if err != nil {
				return err
			}
			out, err := linksWiki(cmd.Context(), h, args[0])
			if err != nil {
				return err
			}
			return a.writeJSON(out)
		})),
	}
	addWorkspaceFlag(cmd, &workspaceID)
	return cmd
}

// newWikiGraphCmd is ws wiki graph.
func (a *App) newWikiGraphCmd() *cobra.Command {
	var opts wikiGraphOptions
	var workspaceID string
	cmd := &cobra.Command{
		Use:   "graph [--scope <s>]... [--root <REF>] [--depth <n>] [--limit <n>] [--workspace <id>]",
		Short: "Show the pages and the links between them",
		Args:  noArgs,
		RunE: runE(a.withConfig(func(cmd *cobra.Command, _ []string) error {
			h, _, err := a.personWiki(workspaceID)
			if err != nil {
				return err
			}
			out, err := graphWiki(cmd.Context(), h, &opts)
			if err != nil {
				return err
			}
			return a.writeJSON(out)
		})),
	}
	addGraphFlags(cmd, &opts)
	addWorkspaceFlag(cmd, &workspaceID)
	return cmd
}

// newWikiCheckCmd is ws wiki check.
func (a *App) newWikiCheckCmd() *cobra.Command {
	var opts wikiCheckOptions
	var workspaceID string
	cmd := &cobra.Command{
		Use:   "check [--scope <s>]... [--fix-ids] [--workspace <id>]",
		Short: "Report broken and unresolved links, orphans and provisional ids",
		Args:  noArgs,
		RunE: runE(a.withConfig(func(cmd *cobra.Command, _ []string) error {
			h, _, err := a.personWiki(workspaceID)
			if err != nil {
				return err
			}
			out, err := checkWiki(cmd.Context(), h, &opts)
			if err != nil {
				return err
			}
			return a.writeJSON(out)
		})),
	}
	addCheckFlags(cmd, &opts)
	addWorkspaceFlag(cmd, &workspaceID)
	return cmd
}

// addTitleTagFlags adds the flags a create and an update share.
func addTitleTagFlags(cmd *cobra.Command, opts *wikiWriteOptions) {
	cmd.Flags().StringVar(&opts.title, "title", "", "the page's title, overriding the one in the file")
	cmd.Flags().StringArrayVar(&opts.tags, "tag", nil, "a tag for the page; repeat for several")
}

func addUpdateFlags(cmd *cobra.Command, opts *wikiWriteOptions) {
	addTitleTagFlags(cmd, opts)
	addBaseETagFlag(cmd, opts)
	cmd.Flags().BoolVar(&opts.keepTags, "keep-tags", false, "keep the page's tags even when the file has tags")
}

func addMoveFlags(cmd *cobra.Command, opts *wikiWriteOptions) {
	addBaseETagFlag(cmd, opts)
	cmd.Flags().BoolVar(&opts.noRewrite, "no-rewrite", false, "leave links to the old path as they are")
}

func addBaseETagFlag(cmd *cobra.Command, opts *wikiWriteOptions) {
	cmd.Flags().StringVar(&opts.baseETag, "base-etag", "", "the etag the page had when you read it; a change since is wiki_conflict")
}

func addGraphFlags(cmd *cobra.Command, opts *wikiGraphOptions) {
	cmd.Flags().StringArrayVar(&opts.scopes, "scope", nil, "only pages of this scope; repeat for several")
	cmd.Flags().StringVar(&opts.root, "root", "", "only pages within --depth links of this page")
	cmd.Flags().IntVar(&opts.depth, "depth", 1, "how many links from --root to follow, from 1 to 3")
	cmd.Flags().IntVar(&opts.limit, "limit", wikiGraphLimit, "how many nodes to show, from 1 to 2000")
}

func addCheckFlags(cmd *cobra.Command, opts *wikiCheckOptions) {
	cmd.Flags().StringArrayVar(&opts.scopes, "scope", nil, "only check this scope; repeat for several")
	cmd.Flags().BoolVar(&opts.fixIDs, "fix-ids", false, "write ids for the scope's provisional pages")
}

// addWorkspaceFlag adds the --workspace flag of the person commands.
func addWorkspaceFlag(cmd *cobra.Command, workspaceID *string) {
	cmd.Flags().StringVar(workspaceID, "workspace", "", "add this workspace's repos and project to the visible scopes")
}
