package search

import (
	"cmp"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/bobcob7/workspaces/internal/wiki"
	"github.com/bobcob7/workspaces/internal/wiki/links"
)

// indexVersion is the Version an Index is written with. Load rejects others.
const indexVersion = 1

// Field positions in Doc.Len, Posting.Freq and Index.FieldLen.
const (
	fieldTitle = iota
	fieldPath
	fieldTags
	fieldBody
	fieldCount
)

// listSeparator joins the values of a list front matter key in Doc.Extra.
const listSeparator = "\x1f"

// maxPrefixTerms is the most index terms a prefix word expands to.
const maxPrefixTerms = 50

// Index is the search index of one scope. Docs are numbered densely; a removed
// doc is a tombstone that Save compacts away once tombstones pass 10 %.
type Index struct {
	Version  int
	Docs     []Doc
	Terms    map[string][]Posting
	FieldLen [fieldCount]float64

	numbers map[string]int32
	live    int
	dead    int
}

// Doc is one indexed page.
type Doc struct {
	Summary   wiki.Summary
	Aliases   []string
	Extra     map[string]string
	Links     []links.Raw
	LinkIDs   []string
	Len       [fieldCount]int32
	File      FileStat
	CreatedAt time.Time
}

// Posting records how often a term occurs in one doc, per field.
type Posting struct {
	Doc  int32
	Freq [fieldCount]int32
}

// FileStat is the file a page was read from, so a changed file can be told apart.
type FileStat struct {
	Size    int64
	ModTime int64
	SHA256  string
}

// GraphFacts answers the link filters. The backend supplies it for one scope,
// the hub for all of them.
type GraphFacts interface {
	LinksTo(target string) map[string]bool
	LinkedFrom(target string) map[string]bool
	Orphan(id string) bool
	Broken(id string) bool
}

// Options controls a search. Limit 0 means 20 and is capped at 200. Now sets the
// clock for recency and relative dates; zero means time.Now. Graph is nil when
// the link filters should match nothing. Body loads a page's body for phrases
// and snippets; nil means every body is empty.
type Options struct {
	Limit int
	Sort  string
	Now   time.Time
	Graph GraphFacts
	Body  func(id string) (string, error)
}

// Hit is one search result with its snippet.
type Hit struct {
	Summary    wiki.Summary
	Score      float64
	Snippet    string
	Highlights [][2]int
}

// Result is the hits of a search, the total before the limit, and warnings.
type Result struct {
	Hits     []Hit
	Total    int
	Warnings []string
}

// Build indexes pages. Every doc gets a zero FileStat.
func Build(pages []*wiki.Page) *Index {
	ix := newIndex()
	for _, page := range pages {
		ix.Upsert(page, FileStat{})
	}
	return ix
}

func newIndex() *Index {
	return &Index{Version: indexVersion, Terms: make(map[string][]Posting), numbers: make(map[string]int32)}
}

// Upsert indexes p, replacing the doc with the same id. st is the file p was read from.
func (ix *Index) Upsert(p *wiki.Page, st FileStat) {
	ix.Remove(p.ID)
	doc, freqs := buildDoc(p, st)
	//nolint:gosec // G115: a scope holds at most wiki.MaxPages docs.
	num := int32(len(ix.Docs))
	ix.Docs = append(ix.Docs, doc)
	ix.numbers[p.ID] = num
	for term, freq := range freqs {
		ix.Terms[term] = append(ix.Terms[term], Posting{Doc: num, Freq: freq})
	}
	ix.admit(doc.Len)
}

// Remove drops the page with id. Searches skip it at once; its postings go at the next compaction.
func (ix *Index) Remove(id string) {
	num, ok := ix.numbers[id]
	if !ok {
		return
	}
	ix.release(ix.Docs[num].Len)
	ix.Docs[num] = Doc{}
	delete(ix.numbers, id)
	ix.dead++
}

// admit folds a new doc's field lengths into the averages.
func (ix *Index) admit(lengths [fieldCount]int32) {
	count := float64(ix.live + 1)
	for field := range ix.FieldLen {
		ix.FieldLen[field] = (ix.FieldLen[field]*float64(ix.live) + float64(lengths[field])) / count
	}
	ix.live++
}

// release takes a removed doc's field lengths out of the averages.
func (ix *Index) release(lengths [fieldCount]int32) {
	ix.live--
	if ix.live == 0 {
		ix.FieldLen = [fieldCount]float64{}
		return
	}
	count := float64(ix.live)
	for field := range ix.FieldLen {
		ix.FieldLen[field] = (ix.FieldLen[field]*(count+1) - float64(lengths[field])) / count
	}
}

func buildDoc(p *wiki.Page, st FileStat) (Doc, map[string][fieldCount]int32) {
	fields := indexedFields(p)
	freqs := make(map[string][fieldCount]int32)
	var lengths [fieldCount]int32
	for field, tokens := range fields {
		//nolint:gosec // G115: a page's tokens are bounded by its 1 MiB file limit.
		lengths[field] = int32(len(tokens))
		for _, token := range tokens {
			counts := freqs[token]
			counts[field]++
			freqs[token] = counts
		}
	}
	summary := p.Summary()
	summary.Tags = slices.Clone(summary.Tags)
	raws, _ := links.Extract(p.Body, p.Path)
	doc := Doc{
		Summary:   summary,
		Aliases:   slices.Clone(p.Aliases),
		Extra:     extraText(p.Extra),
		Links:     raws,
		LinkIDs:   make([]string, len(raws)),
		Len:       lengths,
		File:      st,
		CreatedAt: p.CreatedAt,
	}
	return doc, freqs
}

func indexedFields(p *wiki.Page) [fieldCount][]string {
	var tags []string
	for _, tag := range p.Tags {
		tags = append(tags, Tokens(tag)...)
	}
	return [fieldCount][]string{
		fieldTitle: Tokens(p.Title),
		fieldPath:  Tokens(p.Path),
		fieldTags:  tags,
		fieldBody:  Tokens(p.Body),
	}
}

func extraText(extra map[string]any) map[string]string {
	text := make(map[string]string, len(extra))
	for key, value := range extra {
		text[key] = valueText(value)
	}
	return text
}

func valueText(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case []string:
		return strings.Join(v, listSeparator)
	case int64:
		return strconv.FormatInt(v, 10)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(v)
	}
	return fmt.Sprint(value)
}

// hasPosting reports whether doc num has term.
func (ix *Index) hasPosting(term string, num int32) bool {
	_, found := slices.BinarySearchFunc(ix.Terms[term], num, func(p Posting, want int32) int {
		return cmp.Compare(p.Doc, want)
	})
	return found
}

// expand returns the index terms a word stands for: itself, or for a prefix the
// most frequent terms that start with it.
func (ix *Index) expand(w Word) []string {
	if !w.Prefix {
		return []string{w.Text}
	}
	var terms []string
	for term := range ix.Terms {
		if strings.HasPrefix(term, w.Text) {
			terms = append(terms, term)
		}
	}
	slices.SortFunc(terms, func(a, b string) int {
		return cmp.Or(cmp.Compare(len(ix.Terms[b]), len(ix.Terms[a])), cmp.Compare(a, b))
	})
	return terms[:min(len(terms), maxPrefixTerms)]
}

// matcher evaluates a query against one index. Phrases read the page body only
// when exact is set; otherwise they need their words to be present.
type matcher struct {
	ix       *Index
	opts     Options
	bodies   map[int32]string
	terms    map[Word][]string
	warnings []string
}

func newMatcher(ix *Index, opts Options) *matcher {
	return &matcher{ix: ix, opts: opts, bodies: make(map[int32]string), terms: make(map[Word][]string)}
}

func (m *matcher) matches(n Node, num int32, exact bool) bool {
	switch node := n.(type) {
	case And:
		return m.allMatch(node.Children, num, exact)
	case Or:
		return m.anyMatch(node.Children, num, exact)
	case Not:
		return !m.matches(node.Child, num, true)
	case Word:
		return m.wordHit(node, num)
	case Phrase:
		return m.phraseHit(node, num, exact)
	case Filter:
		return m.filterHit(node, num)
	}
	return false
}

func (m *matcher) allMatch(children []Node, num int32, exact bool) bool {
	for _, child := range children {
		if !m.matches(child, num, exact) {
			return false
		}
	}
	return true
}

func (m *matcher) anyMatch(children []Node, num int32, exact bool) bool {
	for _, child := range children {
		if m.matches(child, num, exact) {
			return true
		}
	}
	return false
}

func (m *matcher) wordTerms(w Word) []string {
	terms, ok := m.terms[w]
	if !ok {
		terms = m.ix.expand(w)
		m.terms[w] = terms
	}
	return terms
}

func (m *matcher) wordHit(w Word, num int32) bool {
	for _, term := range m.wordTerms(w) {
		if m.ix.hasPosting(term, num) {
			return true
		}
	}
	return false
}

func (m *matcher) phraseHit(p Phrase, num int32, exact bool) bool {
	for _, word := range p.Words {
		if !m.ix.hasPosting(word, num) {
			return false
		}
	}
	return !exact || m.phraseInText(p.Words, num)
}

func (m *matcher) phraseInText(words []string, num int32) bool {
	title := Tokens(m.ix.Docs[num].Summary.Title)
	return containsRun(title, words) || containsRun(Tokens(m.body(num)), words)
}

func containsRun(tokens, run []string) bool {
	for at := 0; at+len(run) <= len(tokens); at++ {
		if slices.Equal(tokens[at:at+len(run)], run) {
			return true
		}
	}
	return false
}

// body returns the body of doc num, loading it once per search.
func (m *matcher) body(num int32) string {
	if text, ok := m.bodies[num]; ok {
		return text
	}
	text := m.loadBody(m.ix.Docs[num].Summary.ID)
	m.bodies[num] = text
	return text
}

func (m *matcher) loadBody(id string) string {
	if m.opts.Body == nil {
		return ""
	}
	text, err := m.opts.Body(id)
	if err != nil {
		m.warnings = append(m.warnings, fmt.Sprintf("reading page %s: %v", id, err))
		return ""
	}
	return text
}

func (m *matcher) filterHit(f Filter, num int32) bool {
	doc := &m.ix.Docs[num]
	switch f.Field {
	case "title":
		return containsRun(Tokens(doc.Summary.Title), Tokens(f.Value))
	case "path":
		return pathMatches(f.Value, doc.Summary.Path, doc.Aliases)
	case "tag":
		return slices.ContainsFunc(doc.Summary.Tags, func(tag string) bool { return strings.EqualFold(tag, f.Value) })
	case "scope":
		return scopeMatches(f.Value, doc.Summary.Scope)
	case "id":
		return doc.Summary.ID == f.Value
	case "links", "linkedfrom":
		return m.linkHit(f, doc.Summary.ID)
	case "is":
		return m.stateHit(f.Value, doc)
	case "updated", "created":
		return m.dateHit(f, doc)
	case fmField:
		return extraMatches(doc.Extra, f.Key, f.Value)
	}
	return false
}

func pathMatches(pattern, pagePath string, aliases []string) bool {
	switch {
	case strings.Contains(pattern, "*"):
		matched, err := path.Match(pattern, pagePath)
		return err == nil && matched
	case strings.HasSuffix(pattern, "/"):
		return strings.HasPrefix(pagePath, pattern)
	}
	return pagePath == pattern || slices.Contains(aliases, pattern)
}

func scopeMatches(value string, scope wiki.Scope) bool {
	if value == "project" || value == "repo" {
		return string(scope.Kind) == value
	}
	want, err := wiki.ParseScope(value)
	return err == nil && want == scope
}

func (m *matcher) linkHit(f Filter, id string) bool {
	graph := m.opts.Graph
	if graph == nil {
		return false
	}
	if f.Field == "links" {
		return graph.LinksTo(f.Value)[id]
	}
	return graph.LinkedFrom(f.Value)[id]
}

func (m *matcher) stateHit(state string, doc *Doc) bool {
	switch state {
	case "provisional":
		return doc.Summary.IDProvisional
	case "stale":
		return doc.Summary.Stale
	}
	graph := m.opts.Graph
	if graph == nil {
		return false
	}
	if state == "orphan" {
		return graph.Orphan(doc.Summary.ID)
	}
	return graph.Broken(doc.Summary.ID)
}

func (m *matcher) dateHit(f Filter, doc *Doc) bool {
	op, at, err := ParseDateFilter(f.Op+f.Value, m.opts.Now)
	if err != nil {
		return false
	}
	when := doc.Summary.UpdatedAt
	if f.Field == "created" {
		when = doc.CreatedAt
	}
	return compareTime(when, op, at)
}

// compareTime applies a date operator; no operator means >=.
func compareTime(when time.Time, op string, at time.Time) bool {
	switch op {
	case "<":
		return when.Before(at)
	case "<=":
		return !when.After(at)
	case ">":
		return when.After(at)
	}
	return !when.Before(at)
}

func extraMatches(extra map[string]string, key, value string) bool {
	text, ok := extra[key]
	if !ok {
		return false
	}
	return slices.ContainsFunc(strings.Split(text, listSeparator), func(part string) bool {
		return strings.EqualFold(part, value)
	})
}
