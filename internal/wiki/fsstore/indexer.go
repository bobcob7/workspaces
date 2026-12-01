package fsstore

import (
	"bytes"
	"context"
	"fmt"
	"os"

	"github.com/bobcob7/workspaces/internal/wiki"
	"github.com/bobcob7/workspaces/internal/wiki/links"
	"github.com/bobcob7/workspaces/internal/wiki/search"
)

const indexName = "index.gob"

// Index returns the scope's search index, brought up to date with the page
// files, and the scan warnings. A changed index is saved under the lock when
// the lock is free.
func (s *Store) Index(ctx context.Context) (*search.Index, []string, error) {
	ix, _, warnings, err := s.refresh(ctx)
	return ix, warnings, err
}

// refresh scans the pages and brings the index up to date with them. It
// returns the scanned pages too, so a caller that needs bodies reads them once.
func (s *Store) refresh(ctx context.Context) (*search.Index, []scanned, []string, error) {
	pages, warnings, err := s.scan(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	ix := s.loadIndex()
	if !refreshIndex(ix, pages) {
		return ix, pages, warnings, nil
	}
	s.setLinkIDs(ix)
	s.saveIndex(ctx, ix)
	return ix, pages, warnings, nil
}

// refreshIndex upserts the pages whose file stat differs from the indexed one
// and removes the docs whose page is gone. It reports whether anything changed.
func refreshIndex(ix *search.Index, pages []scanned) bool {
	indexed := make(map[string]search.FileStat)
	for _, doc := range liveDocs(ix) {
		indexed[doc.Summary.ID] = doc.File
	}
	changed := false
	present := make(map[string]bool, len(pages))
	for _, item := range pages {
		id := item.page.ID
		present[id] = true
		if stat, ok := indexed[id]; ok && stat == item.stat {
			continue
		}
		ix.Upsert(item.page, item.stat)
		changed = true
	}
	for id := range indexed {
		if !present[id] {
			ix.Remove(id)
			changed = true
		}
	}
	return changed
}

// liveDocs are the docs of ix that are not tombstones.
func liveDocs(ix *search.Index) []*search.Doc {
	docs := make([]*search.Doc, 0, len(ix.Docs))
	for i := range ix.Docs {
		if ix.Docs[i].Summary.ID != "" {
			docs = append(docs, &ix.Docs[i])
		}
	}
	return docs
}

// setLinkIDs stores, for each link of each doc, the id it resolves to in this
// scope at this time, or "" when it doesn't.
func (s *Store) setLinkIDs(ix *search.Index) {
	tables := s.tables(newPageTable(liveDocs(ix)))
	for _, doc := range liveDocs(ix) {
		for i := range doc.Links {
			doc.LinkIDs[i] = resolvedID(links.Resolve(doc.Links[i], s.scope, tables))
		}
	}
}

// resolvedID is the id of the page a resolved link points at in this scope, or "".
func resolvedID(res links.Resolved) string { //nolint:gocritic // hugeParam: links.Resolve returns a value.
	if res.Target == nil || res.Status != links.StatusOK {
		return ""
	}
	return res.Target.ID
}

// tables answers link resolution for this scope with table, and for every
// other scope with nothing, so their links stay unknown.
func (s *Store) tables(table links.Table) func(wiki.Scope) links.Table {
	return func(scope wiki.Scope) links.Table {
		if scope != s.scope {
			return nil
		}
		return table
	}
}

// loadIndex reads index.gob. A missing or unreadable index gives an empty one,
// so the caller rebuilds it from the pages.
func (s *Store) loadIndex() *search.Index {
	root, err := os.OpenRoot(s.metaDir)
	if err != nil {
		return search.Build(nil)
	}
	defer closeRoot(root)
	file, err := root.Open(indexName)
	if err != nil {
		return search.Build(nil)
	}
	defer func() { _ = file.Close() }()
	ix, err := search.Load(file)
	if err != nil {
		s.log.Warn("rebuilding wiki search index", "scope", s.scope.String(), "error", err)
		return search.Build(nil)
	}
	return ix
}

// saveIndex writes ix under the scope lock. A busy lock skips the save: the
// index is a cache, and the next call rebuilds it the same way.
func (s *Store) saveIndex(ctx context.Context, ix *search.Index) {
	unlock, err := s.lock(ctx)
	if err != nil {
		s.log.WarnContext(ctx, "saving wiki search index", "scope", s.scope.String(), "error", err)
		return
	}
	defer unlock()
	if err := s.writeIndex(ix); err != nil {
		s.log.WarnContext(ctx, "saving wiki search index", "scope", s.scope.String(), "error", err)
	}
}

func (s *Store) writeIndex(ix *search.Index) error {
	var buf bytes.Buffer
	if err := ix.Save(&buf); err != nil {
		return fmt.Errorf("encoding search index: %w", err)
	}
	if err := os.MkdirAll(s.metaDir, s.dirMode); err != nil {
		return fmt.Errorf("creating %s: %w", s.metaDir, err)
	}
	root, err := os.OpenRoot(s.metaDir)
	if err != nil {
		return fmt.Errorf("opening %s: %w", s.metaDir, err)
	}
	defer closeRoot(root)
	return s.writeFileAtomic(root, indexName, buf.Bytes())
}

// Search runs q over the scope's pages. Link filters answer from this scope's
// links and phrases and snippets read the bodies just scanned.
func (s *Store) Search(ctx context.Context, q search.Node, opts search.Options) (*search.Result, error) {
	ix, pages, warnings, err := s.refresh(ctx)
	if err != nil {
		return nil, err
	}
	if opts.Graph == nil {
		opts.Graph = newLinkFacts(liveDocs(ix), s.resolvedEdges(ix))
	}
	opts.Body = bodyLookup(pages)
	result := ix.Search(q, opts)
	result.Warnings = append(warnings, result.Warnings...)
	return result, nil
}

// bodyLookup returns the body of the page with id among pages.
func bodyLookup(pages []scanned) func(string) (string, error) {
	bodies := make(map[string]string, len(pages))
	for _, item := range pages {
		bodies[item.page.ID] = item.page.Body
	}
	return func(id string) (string, error) {
		return bodies[id], nil
	}
}

// resolvedEdges is every link of every doc, resolved in this scope.
func (s *Store) resolvedEdges(ix *search.Index) []links.ResolvedEdge {
	tables := s.tables(newPageTable(liveDocs(ix)))
	var edges []links.ResolvedEdge
	for _, doc := range liveDocs(ix) {
		for i := range doc.Links {
			resolved := links.Resolve(doc.Links[i], s.scope, tables)
			edges = append(edges, links.ResolvedEdge{From: doc.Summary, Resolved: resolved})
		}
	}
	return edges
}

// linkFacts answers the search link filters for one scope.
type linkFacts struct {
	linksTo    map[string]map[string]bool
	linkedFrom map[string]map[string]bool
	orphans    map[string]bool
	broken     map[string]bool
}

func newLinkFacts(docs []*search.Doc, edges []links.ResolvedEdge) linkFacts {
	facts := linkFacts{
		linksTo:    make(map[string]map[string]bool),
		linkedFrom: make(map[string]map[string]bool),
		orphans:    make(map[string]bool),
		broken:     make(map[string]bool),
	}
	for i := range edges {
		edge := &edges[i]
		if edge.Resolved.Status == links.StatusBroken {
			facts.broken[edge.From.ID] = true
		}
		if edge.Resolved.Target != nil {
			addPair(facts.linksTo, edge.Resolved.Target.ID, edge.From.ID)
			addPair(facts.linkedFrom, edge.From.ID, edge.Resolved.Target.ID)
		}
	}
	for _, doc := range docs {
		if doc.Summary.Path != indexPath && len(facts.linksTo[doc.Summary.ID]) == 0 {
			facts.orphans[doc.Summary.ID] = true
		}
	}
	return facts
}

func addPair(pairs map[string]map[string]bool, key, value string) {
	if pairs[key] == nil {
		pairs[key] = make(map[string]bool)
	}
	pairs[key][value] = true
}

// LinksTo is the ids of the pages with a link that resolves to target.
func (f linkFacts) LinksTo(target string) map[string]bool {
	return f.linksTo[target]
}

// LinkedFrom is the ids of the pages that target links to.
func (f linkFacts) LinkedFrom(target string) map[string]bool {
	return f.linkedFrom[target]
}

// Orphan reports whether no page of this scope links to id. The index page is never an orphan.
func (f linkFacts) Orphan(id string) bool {
	return f.orphans[id]
}

// Broken reports whether the page with id has a broken link.
func (f linkFacts) Broken(id string) bool {
	return f.broken[id]
}

// indexPath is the path of the page that is never an orphan (W24).
const indexPath = "index"

// pageTable is one scope's pages for link resolution.
type pageTable struct {
	byID    map[string]wiki.Summary
	byPath  map[string]wiki.Summary
	byAlias map[string]wiki.Summary
	byTitle map[string][]wiki.Summary
}

func newPageTable(docs []*search.Doc) pageTable {
	table := pageTable{
		byID:    make(map[string]wiki.Summary, len(docs)),
		byPath:  make(map[string]wiki.Summary, len(docs)),
		byAlias: make(map[string]wiki.Summary),
		byTitle: make(map[string][]wiki.Summary),
	}
	for _, doc := range docs {
		table.add(doc)
	}
	return table
}

func (t pageTable) add(doc *search.Doc) {
	sum := doc.Summary
	t.byID[sum.ID] = sum
	t.byPath[sum.Path] = sum
	for _, alias := range doc.Aliases {
		if _, taken := t.byAlias[alias]; !taken {
			t.byAlias[alias] = sum
		}
	}
	t.byTitle[sum.Title] = append(t.byTitle[sum.Title], sum)
}

// ByID is the page with id.
func (t pageTable) ByID(id string) (wiki.Summary, bool) {
	sum, ok := t.byID[id]
	return sum, ok
}

// ByPath is the page at path.
func (t pageTable) ByPath(path string) (wiki.Summary, bool) {
	sum, ok := t.byPath[path]
	return sum, ok
}

// ByAlias is the page that has path as an alias.
func (t pageTable) ByAlias(path string) (wiki.Summary, bool) {
	sum, ok := t.byAlias[path]
	return sum, ok
}

// ByTitle is the pages with title.
func (t pageTable) ByTitle(title string) []wiki.Summary {
	return t.byTitle[title]
}
