package outline

import (
	"encoding/json/v2"
	"fmt"
	"io"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/bobcob7/workspaces/internal/wiki"
)

const (
	// MaxMapBytes is the size limit of a --map file (C11).
	MaxMapBytes = 16 << 20

	maxMapEntries   = 100000
	maxPathSegments = 8
	maxTitleRunes   = 200
	outlineTag      = "outline"
)

var (
	docLinkPattern    = regexp.MustCompile(`\[([^\]\n]*)\]\((?:https?://[^\s/)]+)?/doc/([^\s)#]+)(#[^\s)]*)?\)`)
	mentionPattern    = regexp.MustCompile(`@\[([^\]\n]*)\]\(mention://[^)\s]*\)`)
	attachmentPattern = regexp.MustCompile(`\]\(([^)\s]*(?:/api/attachments\.redirect\?|uploads/)[^)\s]*)\)`)
	nonAlphanumeric   = regexp.MustCompile(`[^a-z0-9]+`)
)

// MapEntry is one document from the Outline API, as --map gives it.
type MapEntry struct {
	ID    string `json:"id"`
	URLID string `json:"urlId"` //nolint:tagliatelle // Outline's own field name.
	Title string `json:"title"`
}

// Options are the import's settings.
type Options struct {
	Prefix string
	Map    map[string]MapEntry // urlId -> entry, from --map
}

// Page is a page to create at Path, with its front matter.
type Page struct {
	Source string
	Path   string
	Title  string
	Body   string
	Tags   []string
	Extra  map[string]any
}

// Skip is an entry that was not imported, and why.
type Skip struct {
	Source string
	Reason string
}

// Unresolved is a link that names no imported page.
type Unresolved struct {
	Source string
	Text   string
}

// Plan is what an import creates, skips and rewrites, and what to warn about.
type Plan struct {
	Pages      []Page
	Skipped    []Skip
	Rewritten  int
	Unresolved []Unresolved
	Warnings   []string
}

// ParseMap decodes --map, a JSON array of documents from the Outline API,
// keyed by urlId.
func ParseMap(data []byte) (map[string]MapEntry, error) {
	if len(data) > MaxMapBytes {
		return nil, fmt.Errorf("--map is over %d bytes", MaxMapBytes)
	}
	var entries []MapEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, fmt.Errorf("reading --map: %w", err)
	}
	if len(entries) > maxMapEntries {
		return nil, fmt.Errorf("--map has more than %d entries", maxMapEntries)
	}
	byURLID := make(map[string]MapEntry, len(entries))
	for _, e := range entries {
		byURLID[e.URLID] = e
	}
	return byURLID, nil
}

// doc is a Markdown entry being converted.
type doc struct {
	source string
	title  string
	body   string
	path   string
}

// converter holds one conversion's state.
type converter struct {
	opts Options
	lim  limits
	plan *Plan
	docs []*doc
}

// Convert turns the Markdown entries of src into pages, rewriting their links
// to the new paths (W23). Nothing is written.
func Convert(src Source, opts Options) (*Plan, error) {
	return convert(src, opts, defaultLimits())
}

// convert is Convert under lim.
func convert(src Source, opts Options, lim limits) (*Plan, error) {
	if opts.Prefix != "" {
		if err := wiki.ValidPath(opts.Prefix); err != nil {
			return nil, fmt.Errorf("--prefix %s: %w", opts.Prefix, err)
		}
	}
	entries, err := src.Entries()
	if err != nil {
		return nil, err
	}
	c := &converter{opts: opts, lim: lim, plan: &Plan{}}
	if err := c.collect(entries); err != nil {
		return nil, err
	}
	c.assignPaths()
	c.rewriteLinks()
	c.buildPages()
	return c.plan, nil
}

// collect reads the Markdown entries of entries, skipping what C11 refuses.
func (c *converter) collect(entries []Entry) error {
	var total int64
	for _, e := range entries {
		stop, err := c.collectEntry(e, &total)
		if err != nil {
			return err
		}
		if stop {
			return nil
		}
	}
	return nil
}

// collectEntry adds e to the documents when it is a Markdown page within the
// limits. It reports true when the total size limit stops the import.
func (c *converter) collectEntry(e Entry, total *int64) (bool, error) {
	if e.Kind == KindDir {
		return false, nil
	}
	if !safeEntryName(e.Name) {
		c.skip(e.Name, "unsafe_path")
		return false, nil
	}
	if e.Kind == KindSymlink {
		c.skip(e.Name, "symlink")
		return false, nil
	}
	if !strings.HasSuffix(e.Name, ".md") {
		c.skip(e.Name, "not_markdown")
		return false, nil
	}
	if e.Size > c.lim.entryBytes {
		c.skip(e.Name, "too_large")
		return false, nil
	}
	data, fits, err := readEntry(e, c.lim.entryBytes)
	if err != nil {
		return false, err
	}
	if !fits {
		c.skip(e.Name, "too_large")
		return false, nil
	}
	if *total+int64(len(data)) > c.lim.totalBytes {
		c.plan.Warnings = append(c.plan.Warnings, fmt.Sprintf("export is over %d bytes uncompressed: stopped before %s", c.lim.totalBytes, e.Name))
		return true, nil
	}
	*total += int64(len(data))
	c.addDoc(e.Name, data)
	return false, nil
}

// addDoc adds the document of the Markdown entry name with content data, unless
// its content or title is refused.
func (c *converter) addDoc(name string, data []byte) {
	if !utf8.Valid(data) {
		c.skip(name, "invalid_text")
		return
	}
	title := strings.TrimSuffix(path.Base(name), ".md")
	if title == "" || utf8.RuneCountInString(title) > maxTitleRunes {
		c.skip(name, "invalid_title")
		return
	}
	c.docs = append(c.docs, &doc{source: name, title: title, body: stripTitleLine(string(data), title)})
}

// skip records that source was not imported, for reason.
func (c *converter) skip(source, reason string) {
	c.plan.Skipped = append(c.plan.Skipped, Skip{Source: source, Reason: reason})
}

// readEntry reads e, and reports false when it is over limit bytes.
func readEntry(e Entry, limit int64) ([]byte, bool, error) {
	rc, err := e.open()
	if err != nil {
		return nil, false, fmt.Errorf("opening %s: %w: %w", e.Name, wiki.ErrInvalid, err)
	}
	defer func() {
		// Read-only: a failed close loses no data.
		_ = rc.Close()
	}()
	data, err := io.ReadAll(io.LimitReader(rc, limit+1))
	if err != nil {
		return nil, false, fmt.Errorf("reading %s: %w: %w", e.Name, wiki.ErrInvalid, err)
	}
	return data, int64(len(data)) <= limit, nil
}

// stripTitleLine removes a leading "# <title>" line from body.
func stripTitleLine(body, title string) string {
	first, rest, found := strings.Cut(body, "\n")
	if !found || strings.TrimSpace(first) != "# "+title {
		return body
	}
	return strings.TrimLeft(rest, "\n")
}

// assignPaths gives each document its page path, dropping those with none.
func (c *converter) assignPaths() {
	prefix := prefixSegments(c.opts.Prefix)
	used := make(map[string]bool, len(c.docs))
	kept := c.docs[:0]
	for _, d := range c.docs {
		p := c.pathFor(d.source, prefix, used)
		if wiki.ValidPath(p) != nil {
			c.skip(d.source, "invalid_path")
			continue
		}
		d.path = p
		used[p] = true
		kept = append(kept, d)
	}
	c.docs = kept
}

// pathFor is the page path for source: the prefix, then each folder and the
// file name through wiki.Slugify, made unique in used.
func (c *converter) pathFor(source string, prefix []string, used map[string]bool) string {
	segments, deep := fitDepth(append(slices.Clone(prefix), sourceSegments(source)...))
	if deep {
		c.plan.Warnings = append(c.plan.Warnings, "path too deep, joined: "+source)
	}
	return unique(strings.Join(segments, "/"), used)
}

// prefixSegments are the segments of --prefix, none when it is empty.
func prefixSegments(prefix string) []string {
	if prefix == "" {
		return nil
	}
	return strings.Split(prefix, "/")
}

// sourceSegments are the slugged folders of name and its file name without .md.
func sourceSegments(name string) []string {
	segments := strings.Split(name, "/")
	last := len(segments) - 1
	segments[last] = strings.TrimSuffix(segments[last], ".md")
	for i, s := range segments {
		segments[i] = wiki.Slugify(s)
	}
	return segments
}

// fitDepth keeps the first seven segments and joins the rest with "-" when
// there are more than eight. It reports whether it joined any.
func fitDepth(segments []string) ([]string, bool) {
	if len(segments) <= maxPathSegments {
		return segments, false
	}
	kept := slices.Clone(segments[:maxPathSegments-1])
	return append(kept, strings.Join(segments[maxPathSegments-1:], "-")), true
}

// unique is p, or p with "-2", "-3" and so on when used has it.
func unique(p string, used map[string]bool) string {
	candidate := p
	for n := 2; used[candidate]; n++ {
		candidate = fmt.Sprintf("%s-%d", p, n)
	}
	return candidate
}

// rewriteLinks rewrites the links, mentions and attachment links of every document.
func (c *converter) rewriteLinks() {
	idx := newLinkIndex(c.docs, c.opts.Map)
	for _, d := range c.docs {
		d.body = c.rewriteBody(idx, d.source, d.body)
	}
}

// rewriteBody rewrites the document source's links and mentions in body, and
// warns about its attachment links.
func (c *converter) rewriteBody(idx *linkIndex, source, body string) string {
	body = docLinkPattern.ReplaceAllStringFunc(body, func(link string) string {
		return c.rewriteDocLink(idx, source, link)
	})
	body = mentionPattern.ReplaceAllString(body, "@$1")
	for _, m := range attachmentPattern.FindAllStringSubmatch(body, -1) {
		c.plan.Warnings = append(c.plan.Warnings, fmt.Sprintf("attachment link kept in %s: %s", source, m[1]))
	}
	return body
}

// rewriteDocLink is the wiki link for the Outline document link, or the link
// itself when it names no imported page.
func (c *converter) rewriteDocLink(idx *linkIndex, source, link string) string {
	parts := docLinkPattern.FindStringSubmatch(link)
	slug, urlID, ok := splitDocTarget(parts[2])
	var target *doc
	if ok {
		target = idx.find(slug, urlID)
	}
	if target == nil {
		c.plan.Unresolved = append(c.plan.Unresolved, Unresolved{Source: source, Text: link})
		return link
	}
	c.plan.Rewritten++
	return "[[" + target.path + parts[3] + "|" + parts[1] + "]]"
}

// splitDocTarget splits "<slug>-<urlId>" at its last hyphen.
func splitDocTarget(target string) (slug, urlID string, ok bool) {
	i := strings.LastIndex(target, "-")
	if i < 0 {
		return "", "", false
	}
	return target[:i], target[i+1:], true
}

// linkIndex finds the imported page a link names.
type linkIndex struct {
	byTitle map[string][]*doc
	bySlug  map[string][]*doc
	mapped  map[string]MapEntry
}

// newLinkIndex indexes docs by title and by outlineSlug of title.
func newLinkIndex(docs []*doc, mapped map[string]MapEntry) *linkIndex {
	idx := &linkIndex{byTitle: map[string][]*doc{}, bySlug: map[string][]*doc{}, mapped: mapped}
	for _, d := range docs {
		idx.byTitle[d.title] = append(idx.byTitle[d.title], d)
		slug := outlineSlug(d.title)
		idx.bySlug[slug] = append(idx.bySlug[slug], d)
	}
	return idx
}

// find is the imported page a link names: by urlId through --map when the map
// has it, else by slug. Nil when there is no single match.
func (idx *linkIndex) find(slug, urlID string) *doc {
	if entry, ok := idx.mapped[urlID]; ok {
		return only(idx.byTitle[entry.Title])
	}
	return only(idx.bySlug[strings.ToLower(slug)])
}

// only is the one document in docs, or nil when there is not exactly one.
func only(docs []*doc) *doc {
	if len(docs) != 1 {
		return nil
	}
	return docs[0]
}

// outlineSlug is title as Outline writes it in a link: lower case, runs of
// other characters as "-", trimmed.
func outlineSlug(title string) string {
	return strings.Trim(nonAlphanumeric.ReplaceAllString(strings.ToLower(title), "-"), "-")
}

// buildPages turns the documents into pages with their front matter.
func (c *converter) buildPages() {
	ids := mapIDsByTitle(c.opts.Map)
	for _, d := range c.docs {
		extra := map[string]any{"outline_path": d.source}
		if id, ok := ids[d.title]; ok {
			extra["outline_id"] = id
		}
		c.plan.Pages = append(c.plan.Pages, Page{Source: d.source, Path: d.path, Title: d.title, Body: d.body, Tags: []string{outlineTag}, Extra: extra})
	}
}

// mapIDsByTitle is the id of each title in mapped, leaving out titles that
// several entries share.
func mapIDsByTitle(mapped map[string]MapEntry) map[string]string {
	ids := make(map[string]string, len(mapped))
	counts := make(map[string]int, len(mapped))
	for _, e := range mapped {
		ids[e.Title] = e.ID
		counts[e.Title]++
	}
	for title, n := range counts {
		if n > 1 {
			delete(ids, title)
		}
	}
	return ids
}
