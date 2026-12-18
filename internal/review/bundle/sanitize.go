package bundle

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Limits on the header fields of an item. A value over its limit, or one
// with nothing left after filtering, becomes "unknown".
const (
	maxAuthor = 64
	maxID     = 100
	maxLabel  = 120
)

// Sanitize makes third-party text safe to show the model. Invalid UTF-8
// becomes U+FFFD, CRLF and lone CR become LF, and characters that could hide
// or reorder text (controls other than tab and LF, bidi controls, invisible
// and tag characters) become visible \u{XXXX} escapes.
func Sanitize(s string) string {
	s = strings.ToValidUTF8(s, "�")
	s = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(s)
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if escapedRune(r) {
			fmt.Fprintf(&b, `\u{%04X}`, r)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// escapedRune reports whether Sanitize writes r as an escape.
func escapedRune(r rune) bool {
	if r == '\t' || r == '\n' {
		return false
	}
	return r < 0x20 || (r >= 0x7f && r <= 0x9f) || isFormatRune(r)
}

// isFormatRune reports whether r is a format character (Unicode category Cf:
// bidi controls, zero-width characters, tag characters), a line or paragraph
// separator, a variation selector, or one of the blank fillers that are not
// in Cf: the characters that can hide or reorder text.
func isFormatRune(r rune) bool {
	switch {
	case unicode.Is(unicode.Cf, r), unicode.Is(unicode.Zl, r), unicode.Is(unicode.Zp, r):
		return true
	case r == 0x034f, r == 0x115f, r == 0x1160, r == 0x180e, r == 0x3164, r == 0xffa0:
		return true
	case r >= 0xfe00 && r <= 0xfe0f, r >= 0xe0100 && r <= 0xe01ef:
		return true
	}
	return false
}

// Cap shortens s to at most limit bytes, cutting on a rune boundary, and
// appends a note of how many bytes were cut.
func Cap(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	cut := max(limit, 0)
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "\n[… truncated: " + strconv.Itoa(len(s)-cut) + " more bytes]"
}

// cleanKind returns kind when it is one of the fixed item kinds.
func cleanKind(kind string) string {
	switch kind {
	case "title", "body", "comment", "review", "thread-comment", "commit", "diff", "finding":
		return kind
	}
	return "unknown"
}

// cleanAuthor keeps the characters a forge login can have.
func cleanAuthor(s string) string {
	return orUnknown(keepRunes(s, isLoginRune), maxAuthor)
}

// cleanID keeps the characters a forge node id or commit oid can have.
func cleanID(s string) string {
	return orUnknown(keepRunes(s, isIDRune), maxID)
}

// cleanLabel keeps the characters a label may have, and caps its length.
// Quotes and angle brackets are dropped, so a label can't end its header.
func cleanLabel(s string) string {
	label := strings.TrimSpace(keepRunes(s, isLabelRune))
	if len(label) > maxLabel {
		label = label[:maxLabel]
	}
	return label
}

// orUnknown returns s, or "unknown" when s is empty or longer than limit.
func orUnknown(s string, limit int) string {
	if s == "" || len(s) > limit {
		return "unknown"
	}
	return s
}

// keepRunes returns the runes of s for which keep is true.
func keepRunes(s string, keep func(rune) bool) string {
	var b strings.Builder
	for _, r := range s {
		if keep(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// isLoginRune reports whether r may appear in a login such as dependabot[bot].
func isLoginRune(r rune) bool {
	return isASCIIAlnum(r) || r == '_' || r == '.' || r == '[' || r == ']' || r == '-'
}

// isIDRune reports whether r may appear in a node id.
func isIDRune(r rune) bool {
	return isASCIIAlnum(r) || r == '_' || r == '=' || r == '-'
}

// isLabelRune reports whether r may appear in a label: a login character, a
// space, or one of the punctuation marks that path:line (resolved) needs.
func isLabelRune(r rune) bool {
	return isLoginRune(r) || r == ' ' || r == ':' || r == '/' || r == '(' || r == ')' || r == ','
}

// isASCIIAlnum reports whether r is an ASCII letter or digit.
func isASCIIAlnum(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
}
