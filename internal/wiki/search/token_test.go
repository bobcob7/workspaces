package search

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTokens(t *testing.T) {
	t.Run("lower-cases and splits on runes that are not letters or digits", func(t *testing.T) {
		assert.Equal(t, []string{"deploy", "guide", "v2"}, Tokens("Deploy-Guide, v2!"))
	})
	t.Run("keeps unicode letters and digits", func(t *testing.T) {
		assert.Equal(t, []string{"ünïcode", "café", "42"}, Tokens("Ünïcode café/42"))
	})
	t.Run("splits on path and link punctuation", func(t *testing.T) {
		assert.Equal(t, []string{"runbooks", "deploy", "md"}, Tokens("runbooks/deploy.md"))
	})
	t.Run("returns none when nothing is a letter or digit", func(t *testing.T) {
		assert.Empty(t, Tokens(" -- ()"))
	})
	t.Run("returns none for an empty string", func(t *testing.T) {
		assert.Empty(t, Tokens(""))
	})
	t.Run("keeps a token of 64 bytes and drops one of 65", func(t *testing.T) {
		atLimit := strings.Repeat("a", 64)
		overLimit := strings.Repeat("b", 65)
		assert.Equal(t, []string{atLimit}, Tokens(atLimit+" "+overLimit))
	})
	t.Run("counts bytes, not runes, against the limit", func(t *testing.T) {
		atLimit := strings.Repeat("é", 32)
		overLimit := strings.Repeat("é", 33)
		assert.Equal(t, []string{atLimit}, Tokens(atLimit+" "+overLimit))
	})
	t.Run("treats invalid UTF-8 as a separator", func(t *testing.T) {
		assert.Equal(t, []string{"a", "b"}, Tokens("a\xffb"))
	})
}
