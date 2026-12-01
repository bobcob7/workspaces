// Package search holds the wiki's search tokens and query parser. The index
// and ranking build on them.
package search

import (
	"strings"
	"unicode"
)

// maxTokenBytes is the longest token kept. Longer tokens are dropped.
const maxTokenBytes = 64

// Tokens lower-cases s and splits it on every rune that is not a letter or a
// digit. Tokens longer than 64 bytes are dropped.
func Tokens(s string) []string {
	var tokens []string
	for _, token := range strings.FieldsFunc(strings.Map(unicode.ToLower, s), isSeparator) {
		if len(token) <= maxTokenBytes {
			tokens = append(tokens, token)
		}
	}
	return tokens
}

func isSeparator(r rune) bool {
	return !unicode.IsLetter(r) && !unicode.IsDigit(r)
}
