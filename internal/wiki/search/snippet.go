package search

import (
	"regexp"
	"strings"
)

// snippetWidth is the window of a snippet, in runes.
const snippetWidth = 200

const ellipsis = "…"

var (
	fencePattern        = regexp.MustCompile("^(```|~~~)")
	listMarkerPattern   = regexp.MustCompile(`^(?:[-*+]|\d+[.)])\s+`)
	markdownLinkPattern = regexp.MustCompile(`\[([^\[\]]*)\]\([^)]*\)`)
	wikiLabelPattern    = regexp.MustCompile(`\[\[[^\[\]|]*\|([^\[\]]*)\]\]`)
	wikiTargetPattern   = regexp.MustCompile(`\[\[([^\[\]]*)\]\]`)
)

// termPattern is a query term: a token, or a token prefix when it was written with "*".
type termPattern struct {
	text   string
	prefix bool
}

// tokenSpan is a matched token of the flattened text, in rune offsets, with the
// indexes of the terms it matches.
type tokenSpan struct {
	start, end int
	matches    []int
}

// windowCounts counts the terms inside the current window.
type windowCounts struct {
	counts   []int
	distinct int
}

// Snippet flattens body from Markdown and returns the window of width runes with
// the most distinct terms, marked "…" where it is cut, and the rune offsets
// [start, end) of each matched token in the returned text. A term ending in "*"
// matches tokens that start with it. With no match it returns the first width
// runes and no highlights.
func Snippet(body string, terms []string, width int) (string, [][2]int) {
	runes := []rune(flatten(body))
	patterns := parseTerms(terms)
	spans := matchedSpans(runes, patterns)
	start := bestStart(spans, len(patterns), width)
	return cutWindow(runes, spans, start, width)
}

func parseTerms(terms []string) []termPattern {
	patterns := make([]termPattern, 0, len(terms))
	for _, term := range terms {
		text, prefix := strings.CutSuffix(strings.ToLower(term), "*")
		if text != "" {
			patterns = append(patterns, termPattern{text: text, prefix: prefix})
		}
	}
	return patterns
}

func (p termPattern) matches(token string) bool {
	if p.prefix {
		return strings.HasPrefix(token, p.text)
	}
	return token == p.text
}

func matchedSpans(runes []rune, patterns []termPattern) []tokenSpan {
	var spans []tokenSpan
	for start := 0; start < len(runes); {
		if isSeparator(runes[start]) {
			start++
			continue
		}
		end := start
		for end < len(runes) && !isSeparator(runes[end]) {
			end++
		}
		if span, ok := matchSpan(runes, start, end, patterns); ok {
			spans = append(spans, span)
		}
		start = end
	}
	return spans
}

func matchSpan(runes []rune, start, end int, patterns []termPattern) (tokenSpan, bool) {
	token := strings.ToLower(string(runes[start:end]))
	if len(token) > maxTokenBytes {
		return tokenSpan{}, false
	}
	var matches []int
	for i, pattern := range patterns {
		if pattern.matches(token) {
			matches = append(matches, i)
		}
	}
	return tokenSpan{start: start, end: end, matches: matches}, len(matches) > 0
}

// bestStart returns the rune offset of the window start with the most distinct
// terms, the earliest on a tie. It returns 0 when no term matches.
func bestStart(spans []tokenSpan, termCount, width int) int {
	window := windowCounts{counts: make([]int, termCount)}
	best, bestDistinct := 0, 0
	next := 0
	for first := range spans {
		next = max(next, first)
		for next < len(spans) && spans[next].end <= spans[first].start+width {
			window.add(spans[next].matches)
			next++
		}
		if window.distinct > bestDistinct {
			best, bestDistinct = spans[first].start, window.distinct
		}
		if first < next {
			window.remove(spans[first].matches)
		}
	}
	return best
}

func (w *windowCounts) add(matches []int) {
	for _, term := range matches {
		if w.counts[term] == 0 {
			w.distinct++
		}
		w.counts[term]++
	}
}

func (w *windowCounts) remove(matches []int) {
	for _, term := range matches {
		w.counts[term]--
		if w.counts[term] == 0 {
			w.distinct--
		}
	}
}

func cutWindow(runes []rune, spans []tokenSpan, start, width int) (string, [][2]int) {
	end := min(start+width, len(runes))
	var b strings.Builder
	offset := 0
	if start > 0 {
		b.WriteString(ellipsis)
		offset = 1
	}
	b.WriteString(string(runes[start:end]))
	if end < len(runes) {
		b.WriteString(ellipsis)
	}
	return b.String(), highlights(spans, start, end, offset)
}

// highlights returns the spans inside [start, end), shifted by offset runes for a leading ellipsis.
func highlights(spans []tokenSpan, start, end, offset int) [][2]int {
	var marks [][2]int
	for _, span := range spans {
		if span.start >= start && span.end <= end {
			marks = append(marks, [2]int{span.start - start + offset, span.end - start + offset})
		}
	}
	return marks
}

// flatten turns Markdown into plain words: front matter, fences, heading, quote
// and list markers, link syntax and emphasis go; whitespace is collapsed.
func flatten(body string) string {
	lines := strings.Split(stripFrontMatter(body), "\n")
	parts := make([]string, 0, len(lines))
	for _, line := range lines {
		if flat := flattenLine(line); flat != "" {
			parts = append(parts, flat)
		}
	}
	return strings.Join(parts, " ")
}

func stripFrontMatter(body string) string {
	rest, ok := strings.CutPrefix(body, "---\n")
	if !ok {
		return body
	}
	_, after, found := strings.Cut(rest, "\n---\n")
	if !found {
		return body
	}
	return after
}

func stripMarkup(text string) string {
	return strings.NewReplacer("*", "", "_", "", "`", "").Replace(text)
}

func flattenLine(line string) string {
	trimmed := strings.TrimSpace(line)
	if fencePattern.MatchString(trimmed) {
		return ""
	}
	trimmed = strings.TrimLeft(trimmed, "#> \t")
	trimmed = listMarkerPattern.ReplaceAllString(trimmed, "")
	trimmed = markdownLinkPattern.ReplaceAllString(trimmed, "$1")
	trimmed = wikiLabelPattern.ReplaceAllString(trimmed, "$1")
	trimmed = wikiTargetPattern.ReplaceAllString(trimmed, "$1")
	trimmed = stripMarkup(trimmed)
	return strings.Join(strings.Fields(trimmed), " ")
}
