package wiki

import (
	"fmt"
	"regexp"
	"strings"
)

// HintMarker is the text that shows a prompt already carries the wiki hint.
const HintMarker = `run "ws machine wiki get <ref>"`

const (
	refPrefix  = "@wiki:"
	hintFormat = `(Wiki pages %s: %s for each, then read the file at the "file" it prints.)`
)

var (
	refPattern         = regexp.MustCompile(`@wiki:((?:wp-[0-9a-f]{12})|(?:local|global|project:[a-z0-9][a-z0-9-]{0,62}|repo:[a-z0-9.-]+(?::[0-9]{1,5})?/[A-Za-z0-9._-]{1,100}/[A-Za-z0-9._-]{1,100})/[a-z0-9][a-z0-9._/-]{0,199})(?:#([A-Za-z0-9._-]{1,128}))?`)
	fragmentPattern    = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)
	pathBytePattern    = regexp.MustCompile(`^[a-z0-9._/-]$`)
	htmlCommentPattern = regexp.MustCompile(`(?s)<!--.*?-->`)
)

// Ref is a reference to a page: a Scope and Path, or an ID, with an optional
// Fragment heading.
type Ref struct {
	Scope    *Scope
	Path     string
	ID       string
	Fragment string
}

// ParseRef parses "@wiki:<scope>/<path>" or "@wiki:wp-<12 hex>", each with an
// optional "#<heading>". The "@wiki:" prefix is optional.
func ParseRef(s string) (Ref, error) {
	target, fragment, hasFragment := strings.Cut(strings.TrimPrefix(s, refPrefix), "#")
	if hasFragment && !fragmentPattern.MatchString(fragment) {
		return Ref{}, fmt.Errorf("reference %q has an invalid heading: %w", s, ErrInvalid)
	}
	if strings.HasPrefix(target, "wp-") {
		return parseIDRef(s, target, fragment)
	}
	return parsePathRef(s, target, fragment)
}

func parseIDRef(s, id, fragment string) (Ref, error) {
	if !ValidID(id) {
		return Ref{}, fmt.Errorf("reference %q: %s is not wp- and 12 hex digits: %w", s, id, ErrInvalid)
	}
	return Ref{ID: id, Fragment: fragment}, nil
}

func parsePathRef(s, target, fragment string) (Ref, error) {
	scopeText, path, err := splitRefTarget(target)
	if err != nil {
		return Ref{}, fmt.Errorf("reference %q: %w", s, err)
	}
	scope, err := ParseScope(scopeText)
	if err != nil {
		return Ref{}, fmt.Errorf("reference %q: %w", s, err)
	}
	if err := ValidPath(path); err != nil {
		return Ref{}, fmt.Errorf("reference %q: %w", s, err)
	}
	return Ref{Scope: &scope, Path: path, Fragment: fragment}, nil
}

// splitRefTarget cuts a target into its scope and page path. A repo scope has
// three "/" parts; every other scope has one.
func splitRefTarget(target string) (string, string, error) {
	parts := strings.Split(target, "/")
	scopeParts := 1
	if strings.HasPrefix(target, "repo:") {
		scopeParts = 3
	}
	if len(parts) <= scopeParts {
		return "", "", fmt.Errorf("%q has no page path: %w", target, ErrInvalid)
	}
	return strings.Join(parts[:scopeParts], "/"), strings.Join(parts[scopeParts:], "/"), nil
}

// FindRefs returns the distinct references in text in first-seen order.
// Fenced code, inline code and HTML comments are skipped, and a trailing "."
// is not part of a reference.
func FindRefs(text string) []Ref {
	stripped := stripCode(text)
	seen := map[string]bool{}
	var refs []Ref
	for _, loc := range refPattern.FindAllStringIndex(stripped, -1) {
		if loc[1] < len(stripped) && pathBytePattern.MatchString(stripped[loc[1]:loc[1]+1]) {
			continue
		}
		ref, err := ParseRef(strings.TrimRight(stripped[loc[0]:loc[1]], ".,)/"))
		if err != nil || seen[ref.String()] {
			continue
		}
		seen[ref.String()] = true
		refs = append(refs, ref)
	}
	return refs
}

// String is the reference in the form ParseRef accepts.
func (r Ref) String() string {
	target := refPrefix + r.ID
	if r.Scope != nil {
		target = refPrefix + r.Scope.String() + "/" + r.Path
	}
	if r.Fragment != "" {
		return target + "#" + r.Fragment
	}
	return target
}

// HintLine is the line that tells a child agent how to read refs, or "" for none.
func HintLine(refs []Ref) string {
	if len(refs) == 0 {
		return ""
	}
	names := make([]string, 0, len(refs))
	for _, ref := range refs {
		names = append(names, ref.String())
	}
	return fmt.Sprintf(hintFormat, strings.Join(names, ", "), HintMarker)
}

// AppendHint adds HintLine to prompt after a blank line. It adds nothing when
// the prompt has no references or already carries HintMarker, and it returns
// the references it found either way.
func AppendHint(prompt string) (string, []Ref) {
	refs := FindRefs(prompt)
	if len(refs) == 0 || strings.Contains(prompt, HintMarker) {
		return prompt, refs
	}
	return prompt + "\n\n" + HintLine(refs), refs
}

// stripCode blanks fenced code, inline code and HTML comments. Every other
// byte keeps its offset, and newlines stay, so line numbers survive.
func stripCode(text string) string {
	text = blankFences(text)
	text = htmlCommentPattern.ReplaceAllStringFunc(text, blankBytes)
	return blankInlineCode(text)
}

// fence is an open fenced code block: its marker character and run length.
type fence struct {
	char   byte
	length int
}

// blankFences blanks each fenced block, its fence lines included. A block opens
// with three or more backticks or tildes and closes at a line of the same
// character, at least as long, or at the end of the text.
func blankFences(text string) string {
	lines := strings.SplitAfter(text, "\n")
	var open fence
	for i, line := range lines {
		switch {
		case open.length == 0:
			if f, ok := openingFence(line); ok {
				open = f
				lines[i] = blankBytes(line)
			}
		case closesFence(line, open):
			lines[i] = blankBytes(line)
			open = fence{}
		default:
			lines[i] = blankBytes(line)
		}
	}
	return strings.Join(lines, "")
}

func openingFence(line string) (fence, bool) {
	body := strings.TrimLeft(line, " ")
	if body == "" || (body[0] != '`' && body[0] != '~') {
		return fence{}, false
	}
	char := body[0]
	length := runLength(body, char)
	info := body[length:]
	if length < 3 || (char == '`' && strings.ContainsRune(info, '`')) {
		return fence{}, false
	}
	return fence{char: char, length: length}, true
}

func closesFence(line string, open fence) bool {
	body := strings.TrimLeft(line, " ")
	length := runLength(body, open.char)
	return length >= open.length && strings.TrimSpace(body[length:]) == ""
}

// blankInlineCode blanks each code span: a backtick run, its content and the
// next run of the same length. A run with no match is literal text.
func blankInlineCode(text string) string {
	var out strings.Builder
	for i := 0; i < len(text); {
		if text[i] != '`' {
			out.WriteByte(text[i])
			i++
			continue
		}
		n := runLength(text[i:], '`')
		end := closingRun(text, i+n, n)
		if end < 0 {
			out.WriteString(text[i : i+n])
			i += n
			continue
		}
		out.WriteString(blankBytes(text[i:end]))
		i = end
	}
	return out.String()
}

// closingRun is the index just past the first run of exactly n backticks at or
// after from, or -1 when there is none.
func closingRun(text string, from, n int) int {
	for i := from; i < len(text); {
		if text[i] != '`' {
			i++
			continue
		}
		length := runLength(text[i:], '`')
		if length == n {
			return i + length
		}
		i += length
	}
	return -1
}

// runLength is the number of leading bytes of s equal to char.
func runLength(s string, char byte) int {
	n := 0
	for n < len(s) && s[n] == char {
		n++
	}
	return n
}

func blankBytes(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c != '\n' {
			b[i] = ' '
		}
	}
	return string(b)
}
