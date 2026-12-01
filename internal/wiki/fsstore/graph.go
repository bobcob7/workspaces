package fsstore

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/bobcob7/workspaces/internal/wiki"
	"github.com/bobcob7/workspaces/internal/wiki/links"
	"github.com/bobcob7/workspaces/internal/wiki/search"
)

// Outgoing is the links of the page with id, as the index holds them.
func (s *Store) Outgoing(ctx context.Context, id string) ([]links.Raw, error) {
	ix, _, _, err := s.refresh(ctx)
	if err != nil {
		return nil, err
	}
	doc := docByID(ix, id)
	if doc == nil {
		return nil, fmt.Errorf("page %s in %s: %w", id, s.scope, wiki.ErrNotFound)
	}
	return doc.Links, nil
}

func docByID(ix *search.Index, id string) *search.Doc {
	for _, doc := range liveDocs(ix) {
		if doc.Summary.ID == id {
			return doc
		}
	}
	return nil
}

// Backlinks is the links of this scope that resolve to target. A link into
// this scope matches by the page it resolves to, aliases included. A link
// from another scope matches by its id, path or title.
//
//nolint:gocritic // hugeParam: design fixes a value parameter.
func (s *Store) Backlinks(ctx context.Context, target wiki.Summary) ([]links.BacklinkEdge, error) {
	ix, _, _, err := s.refresh(ctx)
	if err != nil {
		return nil, err
	}
	found := []links.BacklinkEdge{}
	resolved := s.resolvedEdges(ix)
	for i := range resolved {
		edge := &resolved[i]
		if edge.Resolved.Scope != target.Scope || !s.pointsAt(&edge.Resolved, &target) {
			continue
		}
		found = append(found, links.BacklinkEdge{From: edge.From, Raw: edge.Resolved.Raw})
	}
	return found, nil
}

// pointsAt reports whether a link resolved to res, in target's scope, is to target.
func (s *Store) pointsAt(res *links.Resolved, target *wiki.Summary) bool {
	if target.Scope == s.scope {
		return res.Target != nil && res.Target.ID == target.ID
	}
	raw := &res.Raw
	return raw.ID == target.ID || raw.Path == target.Path || (raw.Title != "" && raw.Title == target.Title)
}

// Table is the scope's pages for resolving links into this scope.
func (s *Store) Table(ctx context.Context) (links.Table, error) {
	ix, _, _, err := s.refresh(ctx)
	if err != nil {
		return nil, err
	}
	return newPageTable(liveDocs(ix)), nil
}

// Graph is the scope's link graph, whole or around opts.Root.
func (s *Store) Graph(ctx context.Context, opts links.GraphOptions) (*links.Graph, error) {
	ix, _, _, err := s.refresh(ctx)
	if err != nil {
		return nil, err
	}
	pages := make([]wiki.Summary, 0, len(ix.Docs))
	for _, doc := range liveDocs(ix) {
		pages = append(pages, doc.Summary)
	}
	graph := links.BuildGraph(pages, s.resolvedEdges(ix), opts)
	return &graph, nil
}

// Check reports this scope's broken and unresolved links, orphans and
// provisional ids. backlinksFrom counts the backlinks of a page from every
// visible scope; a page with none is an orphan unless it is the index.
func (s *Store) Check(ctx context.Context, backlinksFrom func(wiki.Summary) int) (*links.CheckResult, error) {
	ix, _, _, err := s.refresh(ctx)
	if err != nil {
		return nil, err
	}
	result := &links.CheckResult{}
	s.checkLinks(ix, result)
	checkPages(liveDocs(ix), backlinksFrom, result)
	return result, nil
}

func (s *Store) checkLinks(ix *search.Index, result *links.CheckResult) {
	resolved := s.resolvedEdges(ix)
	for i := range resolved {
		edge := &resolved[i]
		problem := links.Problem{Page: edge.From, Raw: edge.Resolved.Raw, Reason: edge.Resolved.Reason}
		switch edge.Resolved.Status {
		case links.StatusBroken:
			result.Broken = append(result.Broken, problem)
		case links.StatusUnknown:
			result.Unresolved = append(result.Unresolved, problem)
		}
	}
}

func checkPages(docs []*search.Doc, backlinksFrom func(wiki.Summary) int, result *links.CheckResult) {
	for _, doc := range docs {
		page := doc.Summary
		if page.IDProvisional {
			result.Provisional = append(result.Provisional, page)
		}
		if page.Path != indexPath && backlinksFrom(page) == 0 {
			result.Orphans = append(result.Orphans, page)
		}
	}
}

// FixIDs gives each provisional page its own id and writes it into the page
// file. It returns the pages it fixed, with their new ids.
func (s *Store) FixIDs(ctx context.Context) ([]wiki.Summary, error) {
	unlock, err := s.lock(ctx)
	if err != nil {
		return nil, err
	}
	defer unlock()
	root, err := s.openRoot(true)
	if err != nil {
		return nil, err
	}
	defer closeRoot(root)
	pages, _, err := s.scan(ctx)
	if err != nil {
		return nil, err
	}
	fixed := []wiki.Summary{}
	now := s.timestamp()
	for _, item := range pages {
		if !item.page.IDProvisional {
			continue
		}
		summary, err := s.fixPage(root, item.page, pages, now)
		if err != nil {
			return nil, err
		}
		fixed = append(fixed, summary)
	}
	return fixed, nil
}

// fixPage writes page under a new id that no page of pages has.
func (s *Store) fixPage(root *os.Root, page *wiki.Page, pages []scanned, now time.Time) (wiki.Summary, error) {
	id, err := wiki.NewID(s.random)
	if err != nil {
		return wiki.Summary{}, err
	}
	if findByID(pages, id) != nil {
		return wiki.Summary{}, &wiki.ExistsError{ID: id}
	}
	fixed := *page
	fixed.ID = id
	fixed.IDProvisional = false
	data, parsed, err := s.renderPage(&fixed, now)
	if err != nil {
		return wiki.Summary{}, err
	}
	if err := s.writeFileAtomic(root, pageFile(page.Path), data); err != nil {
		return wiki.Summary{}, err
	}
	return parsed.Summary(), nil
}

// rewriteLinked rewrites, in the other pages of the scope, the links to the
// moved page's old path, and writes those pages. Provisional pages are left
// alone: writing them would fix their ids. The moved page keeps resolving its
// old path through its alias.
func (s *Store) rewriteLinked(root *os.Root, pages []scanned, moved *wiki.Page, newPath string, now time.Time) ([]wiki.Summary, error) {
	rewritten := []wiki.Summary{}
	for _, item := range pages {
		page := item.page
		if page.ID == moved.ID || page.IDProvisional {
			continue
		}
		body, count := links.Rewrite(page.Body, page.Path, moved.Path, newPath, s.scope)
		if count == 0 {
			continue
		}
		updated := *page
		updated.Body = body
		updated.UpdatedAt = now
		data, parsed, err := s.renderPage(&updated, now)
		if err != nil {
			return nil, err
		}
		if err := s.writeFileAtomic(root, pageFile(page.Path), data); err != nil {
			return nil, err
		}
		rewritten = append(rewritten, parsed.Summary())
	}
	return rewritten, nil
}
