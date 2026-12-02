// Package links finds the links between wiki pages, resolves them against the
// pages of each scope, rewrites them when a page moves and builds the link
// graph. Everything here is a pure function of its inputs.
package links

import (
	"cmp"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/bobcob7/workspaces/internal/wiki"
)

// Kind is the syntax a link was written in.
type Kind string

const (
	// KindWikilink is [[T]], [[T|label]], [[T#heading]] or [[T#heading|label]].
	KindWikilink Kind = "wikilink"
	// KindMarkdown is [text](dest) to a page, or an image of one.
	KindMarkdown Kind = "markdown"
	// KindReference is @wiki:<scope>/<path> or @wiki:wp-<12 hex>.
	KindReference Kind = "reference"
)

// MaxLinksPerPage is the most links Extract and Rewrite look at in one page.
const MaxLinksPerPage = 2000

const (
	wikiPrefix      = "wiki:"
	refPrefix       = "@wiki:"
	maxRawText      = 300
	maxMarkdownDest = 1024
	ellipsis        = "…"
	maxFenceIndent  = 3
	minFenceLength  = 3
)

var (
	wikilinkPattern  = regexp.MustCompile(`\[\[([^\[\]|#\n]{1,256})(?:#([^\[\]|\n]{1,128}))?(?:\|([^\[\]\n]{1,256}))?\]\]`)
	markdownPattern  = regexp.MustCompile(`\[((?:[^\[\]\n]|\[[^\[\]\n]*\]){0,512})\]\(\s*<?([^()\s<>]+)>?(?:\s+"[^"\n]{0,256}")?\s*\)`)
	referencePattern = regexp.MustCompile(`@wiki:((?:wp-[0-9a-f]{12})|(?:local|global|project:[a-z0-9][a-z0-9-]{0,62}|repo:[a-z0-9.-]+(?::[0-9]{1,5})?/[A-Za-z0-9._-]{1,100}/[A-Za-z0-9._-]{1,100})/[a-z0-9][a-z0-9._/-]{0,199})(?:#([A-Za-z0-9._-]{1,128}))?`)
	schemePattern    = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*:`)
)

// Raw is one link as written.
type Raw struct {
	Kind     Kind
	Text     string      // the whole match, at most 300 bytes (cut with "…")
	Line     int         // 1-based
	Scope    *wiki.Scope // nil: the linking page's scope
	ID       string      // id targets
	Path     string      // path targets (may also be tried as a title, see Title)
	Title    string      // title targets, and the fallback for a wikilink path
	Fragment string
	Invalid  string // "", "invalid" or "outside_scope": broken before resolution
}

// Extract returns every link in body, in order, at most MaxLinksPerPage, and
// whether more were dropped. pagePath is the linking page's path, for
// relative markdown links.
func Extract(body, pagePath string) ([]Raw, bool) {
	found := scanCandidates(body, pagePath)
	truncated := len(found) > MaxLinksPerPage
	raws := make([]Raw, 0, min(len(found), MaxLinksPerPage))
	capped := capCandidates(found)
	for i := range capped {
		raws = append(raws, capped[i].raw)
	}
	return raws, truncated
}

// form says how a link's target is written, which decides what Rewrite puts
// in its place.
type form int

const (
	formPlain    form = iota // a wikilink's page path
	formScoped               // wiki:<scope>/<path> or @wiki:<scope>/<path>
	formRelative             // a markdown path relative to the page's directory
	formRooted               // a markdown path from the scope root, "/<path>.md"
)

// candidate is a link found in a body. The span is the part of the body that
// Rewrite replaces; intact reports that no code or comment hides any of it.
type candidate struct {
	raw       Raw
	form      form
	start     int
	end       int
	spanStart int
	spanEnd   int
	intact    bool
}

func capCandidates(found []candidate) []candidate {
	return found[:min(len(found), MaxLinksPerPage)]
}

func scanCandidates(body, pagePath string) []candidate {
	masked := maskNonLinks(body)
	var found []candidate
	for _, m := range wikilinkPattern.FindAllStringSubmatchIndex(masked, -1) {
		found = append(found, wikilinkCandidate(masked, m))
	}
	for _, m := range markdownPattern.FindAllStringSubmatchIndex(masked, -1) {
		if link, ok := markdownCandidate(masked, pagePath, m); ok {
			found = append(found, link)
		}
	}
	for _, m := range referencePattern.FindAllStringSubmatchIndex(masked, -1) {
		found = append(found, referenceCandidate(masked, m))
	}
	slices.SortStableFunc(found, func(a, b candidate) int { return cmp.Compare(a.start, b.start) })
	finish(found, body, masked)
	return found
}

// finish sets each link's line, its text and whether its span is intact.
func finish(found []candidate, body, masked string) {
	line, last := 1, 0
	for i := range found {
		link := &found[i]
		line += strings.Count(body[last:link.start], "\n")
		last = link.start
		link.raw.Line = line
		link.raw.Text = truncateText(body[link.start:link.end])
		link.intact = body[link.spanStart:link.spanEnd] == masked[link.spanStart:link.spanEnd]
	}
}

func wikilinkCandidate(masked string, m []int) candidate {
	name := strings.TrimSpace(group(masked, m, 1))
	fragment := group(masked, m, 2)
	link := candidate{form: formPlain, start: m[0], end: m[1], spanStart: m[2], spanEnd: m[3]}
	rest, isWiki := strings.CutPrefix(name, wikiPrefix)
	if !isWiki {
		link.raw = titleRaw(name, fragment)
		return link
	}
	link.form = formScoped
	link.spanStart, link.spanEnd = wikiSpan(masked, m[2], m[3])
	link.raw = wikiTargetRaw(KindWikilink, rest, fragment)
	return link
}

// wikiSpan is the target text after "wiki:" in masked[from:to].
func wikiSpan(masked string, from, to int) (int, int) {
	target := masked[from:to]
	start := from + strings.Index(target, wikiPrefix) + len(wikiPrefix)
	return start, from + len(strings.TrimRight(target, " \t"))
}

// titleRaw classifies a wikilink target that is not wiki:. It is a path when
// it is a valid page path, and always a title for the fallback.
func titleRaw(name, fragment string) Raw {
	raw := Raw{Kind: KindWikilink, Fragment: fragment, Title: strings.Join(strings.Fields(name), " ")}
	if raw.Title == "" {
		raw.Invalid = ReasonInvalid
		return raw
	}
	if target := strings.ToLower(strings.TrimPrefix(raw.Title, "/")); wiki.ValidPath(target) == nil {
		raw.Path = target
	}
	return raw
}

func markdownCandidate(masked, pagePath string, m []int) (candidate, bool) {
	dest := group(masked, m, 2)
	if len(dest) > maxMarkdownDest {
		return candidate{}, false
	}
	if strings.HasPrefix(dest, wikiPrefix) {
		return wikiMarkdownCandidate(m, dest), true
	}
	if isExternal(dest) {
		return candidate{}, false
	}
	return pathMarkdownCandidate(m, pagePath, dest)
}

// isExternal reports a destination that is a URL, a same-page fragment or a
// protocol-relative URL. Such links are not links to pages.
func isExternal(dest string) bool {
	return strings.HasPrefix(dest, "#") || strings.HasPrefix(dest, "//") || schemePattern.MatchString(dest)
}

func wikiMarkdownCandidate(m []int, dest string) candidate {
	target, fragment, _ := strings.Cut(dest, "#")
	rest := strings.TrimSuffix(strings.TrimPrefix(target, wikiPrefix), ".md")
	link := candidate{form: formScoped, start: m[0], end: m[1]}
	link.spanStart = m[4] + len(wikiPrefix)
	link.spanEnd = link.spanStart + len(rest)
	decoded, err := url.PathUnescape(rest)
	if err != nil {
		link.raw = Raw{Kind: KindMarkdown, Fragment: fragment, Invalid: ReasonInvalid}
		return link
	}
	link.raw = wikiTargetRaw(KindMarkdown, decoded, fragment)
	return link
}

func pathMarkdownCandidate(m []int, pagePath, dest string) (candidate, bool) {
	target, fragment, _ := strings.Cut(dest, "#")
	if !strings.HasSuffix(target, ".md") {
		return candidate{}, false
	}
	pathText := strings.TrimSuffix(target, ".md")
	link := candidate{form: formRelative, start: m[0], end: m[1], spanStart: m[4], spanEnd: m[4] + len(pathText)}
	if strings.HasPrefix(pathText, "/") {
		link.form = formRooted
		link.spanStart++
	}
	link.raw = markdownRaw(pathText, pagePath, fragment)
	return link, true
}

// markdownRaw resolves a markdown path against the linking page's directory,
// or against the scope root when it starts with "/".
func markdownRaw(pathText, pagePath, fragment string) Raw {
	raw := Raw{Kind: KindMarkdown, Fragment: fragment}
	joined := joinMarkdownPath(pathText, pagePath)
	if joined == ".." || strings.HasPrefix(joined, "../") {
		raw.Invalid = ReasonOutsideScope
		return raw
	}
	decoded, err := url.PathUnescape(joined)
	if err != nil {
		raw.Invalid = ReasonInvalid
		return raw
	}
	target := strings.ToLower(decoded)
	if wiki.ValidPath(target) != nil {
		raw.Invalid = ReasonInvalid
		return raw
	}
	raw.Path = target
	return raw
}

func joinMarkdownPath(pathText, pagePath string) string {
	if root, rooted := strings.CutPrefix(pathText, "/"); rooted {
		return path.Clean(root)
	}
	return path.Join(path.Dir(pagePath), pathText)
}

func referenceCandidate(masked string, m []int) candidate {
	target := strings.TrimRight(group(masked, m, 1), "./")
	return candidate{
		raw:       wikiTargetRaw(KindReference, target, group(masked, m, 2)),
		form:      formScoped,
		start:     m[0],
		end:       m[1],
		spanStart: m[2],
		spanEnd:   m[2] + len(target),
	}
}

// wikiTargetRaw parses the text after "wiki:" or "@wiki:" the way ParseRef
// does, keeping the heading as written.
func wikiTargetRaw(kind Kind, rest, fragment string) Raw {
	ref, err := wiki.ParseRef(refPrefix + rest)
	if err != nil {
		return Raw{Kind: kind, Fragment: fragment, Invalid: ReasonInvalid}
	}
	return Raw{Kind: kind, Scope: ref.Scope, ID: ref.ID, Path: ref.Path, Fragment: fragment}
}

func group(s string, m []int, n int) string {
	if m[2*n] < 0 {
		return ""
	}
	return s[m[2*n]:m[2*n+1]]
}

// linkScope is the scope a link points into: its own, or the page's.
func linkScope(raw *Raw, from wiki.Scope) wiki.Scope {
	if raw.Scope == nil {
		return from
	}
	return *raw.Scope
}

func truncateText(text string) string {
	if len(text) <= maxRawText {
		return text
	}
	cut := maxRawText - len(ellipsis)
	for !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut] + ellipsis
}

// maskNonLinks blanks fenced code, inline code and HTML comments to spaces,
// keeping every newline, so byte offsets and line numbers still hold.
func maskNonLinks(body string) string {
	return blankInline(blankFences(body))
}

type fence struct {
	char   byte
	length int
}

func blankFences(body string) string {
	out := []byte(body)
	var open fence
	fenced := false
	for start := 0; start < len(body); {
		end := lineEnd(body, start)
		line := body[start:end]
		marker, opens := openingFence(line)
		switch {
		case fenced:
			blankRange(out, start, end)
			fenced = !closesFence(line, open)
		case opens:
			blankRange(out, start, end)
			open, fenced = marker, true
		}
		start = end + 1
	}
	return string(out)
}

func lineEnd(body string, start int) int {
	i := strings.IndexByte(body[start:], '\n')
	if i < 0 {
		return len(body)
	}
	return start + i
}

func openingFence(line string) (fence, bool) {
	marker := strings.TrimLeft(line, " ")
	if marker == "" || len(line)-len(marker) > maxFenceIndent {
		return fence{}, false
	}
	char := marker[0]
	if char != '`' && char != '~' {
		return fence{}, false
	}
	n := runLength(marker, char)
	if n < minFenceLength || (char == '`' && strings.Contains(marker[n:], "`")) {
		return fence{}, false
	}
	return fence{char: char, length: n}, true
}

func closesFence(line string, open fence) bool {
	trimmed := strings.TrimLeft(line, " ")
	if len(line)-len(trimmed) > maxFenceIndent {
		return false
	}
	n := runLength(trimmed, open.char)
	return n >= open.length && strings.TrimRight(trimmed[n:], " \t\r") == ""
}

func runLength(s string, c byte) int {
	n := 0
	for n < len(s) && s[n] == c {
		n++
	}
	return n
}

func blankInline(text string) string {
	out := []byte(text)
	for i := 0; i < len(text); {
		switch {
		case strings.HasPrefix(text[i:], "<!--"):
			end := commentEnd(text, i)
			blankRange(out, i, end)
			i = end
		case text[i] == '`':
			i = blankCodeSpan(out, text, i)
		default:
			i++
		}
	}
	return string(out)
}

// blankCodeSpan blanks the code span opened at i. An opening run with no
// matching closing run is literal text, and only the run itself is skipped.
func blankCodeSpan(out []byte, text string, i int) int {
	n := runLength(text[i:], '`')
	closeAt := closingRun(text, i+n, n)
	if closeAt < 0 {
		return i + n
	}
	blankRange(out, i, closeAt+n)
	return closeAt + n
}

func closingRun(text string, from, n int) int {
	for i := from; i < len(text); {
		next := strings.IndexByte(text[i:], '`')
		if next < 0 {
			return -1
		}
		at := i + next
		run := runLength(text[at:], '`')
		if run == n {
			return at
		}
		i = at + run
	}
	return -1
}

func commentEnd(text string, i int) int {
	const open = "<!--"
	end := strings.Index(text[i+len(open):], "-->")
	if end < 0 {
		return len(text)
	}
	return i + len(open) + end + len("-->")
}

func blankRange(out []byte, from, to int) {
	for i := from; i < to; i++ {
		if out[i] != '\n' {
			out[i] = ' '
		}
	}
}
