package search

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSnippet(t *testing.T) {
	t.Run("picks the window with the most distinct terms", func(t *testing.T) {
		body := "alpha " + strings.Repeat("pad ", 120) + "beta gamma " + strings.Repeat("pad ", 120)
		text, _ := Snippet(body, []string{"alpha", "beta", "gamma"}, snippetWidth)
		assert.Contains(t, text, "beta gamma")
		assert.NotContains(t, text, "alpha")
		assert.True(t, strings.HasPrefix(text, ellipsis))
	})
	t.Run("marks the cut ends with an ellipsis", func(t *testing.T) {
		body := strings.Repeat("pad ", 100) + "target " + strings.Repeat("pad ", 100)
		text, _ := Snippet(body, []string{"target"}, snippetWidth)
		assert.True(t, strings.HasPrefix(text, ellipsis))
		assert.True(t, strings.HasSuffix(text, ellipsis))
	})
	t.Run("no ellipsis at the start of the text", func(t *testing.T) {
		text, _ := Snippet("target then more words", []string{"target"}, snippetWidth)
		assert.Equal(t, "target then more words", text)
	})
	t.Run("highlights are rune offsets around multibyte text", func(t *testing.T) {
		body := strings.Repeat("日本 ", 100) + "café alpha naïve"
		text, highlights := Snippet(body, []string{"alpha"}, snippetWidth)
		require.Len(t, highlights, 1)
		runes := []rune(text)
		assert.Equal(t, "alpha", string(runes[highlights[0][0]:highlights[0][1]]))
	})
	t.Run("highlights a prefix term on each token it starts", func(t *testing.T) {
		text, highlights := Snippet("deploy and dependency", []string{"dep*"}, snippetWidth)
		require.Len(t, highlights, 2)
		runes := []rune(text)
		assert.Equal(t, "deploy", string(runes[highlights[0][0]:highlights[0][1]]))
		assert.Equal(t, "dependency", string(runes[highlights[1][0]:highlights[1][1]]))
	})
	t.Run("flattens Markdown", func(t *testing.T) {
		body := "---\ntitle: x\n---\n# Heading\n- item [link text](http://x) and [[Page|label]] `code` *bold*\n```\ncode line\n```"
		text, highlights := Snippet(body, nil, snippetWidth)
		assert.Equal(t, "Heading item link text and label code bold code line", text)
		assert.Empty(t, highlights)
	})
	t.Run("without a match it returns the first runes and no highlights", func(t *testing.T) {
		text, highlights := Snippet(strings.Repeat("x", 300), []string{"absent"}, snippetWidth)
		assert.Equal(t, strings.Repeat("x", snippetWidth)+ellipsis, text)
		assert.Nil(t, highlights)
	})
	t.Run("drops tokens longer than 64 bytes", func(t *testing.T) {
		long := strings.Repeat("a", 65)
		_, highlights := Snippet(long, []string{"a*"}, snippetWidth)
		assert.Empty(t, highlights)
	})
}

func TestSnippet_matching(t *testing.T) {
	t.Run("matches a term whatever the case of the text", func(t *testing.T) {
		_, highlights := Snippet("Alpha beta", []string{"alpha"}, snippetWidth)
		assert.Equal(t, [][2]int{{0, 5}}, highlights)
	})
	t.Run("leaves out a token cut by the window end", func(t *testing.T) {
		text, highlights := Snippet("alpha bcdefgh", []string{"alpha", "bcdefgh"}, 8)
		assert.Equal(t, "alpha bc…", text)
		assert.Equal(t, [][2]int{{0, 5}}, highlights)
	})
	t.Run("returns rune offsets with a leading ellipsis after multibyte text", func(t *testing.T) {
		body := strings.Repeat("pad ", 60) + "alpha café 日本 beta " + strings.Repeat("pad ", 60)
		text, highlights := Snippet(body, []string{"alpha", "beta"}, snippetWidth)
		assert.True(t, strings.HasPrefix(text, "…alpha café 日本 beta"))
		assert.Equal(t, [][2]int{{1, 6}, {15, 19}}, highlights)
		runes := []rune(text)
		assert.Equal(t, "beta", string(runes[highlights[1][0]:highlights[1][1]]))
	})
	t.Run("picks the earliest of two windows with equal distinct terms", func(t *testing.T) {
		body := "alpha " + strings.Repeat("pad ", 100) + "alpha"
		text, highlights := Snippet(body, []string{"alpha"}, snippetWidth)
		assert.True(t, strings.HasPrefix(text, "alpha"))
		assert.Equal(t, [][2]int{{0, 5}}, highlights)
	})
	t.Run("drops fenced code markers of every fence kind", func(t *testing.T) {
		text, _ := Snippet("```go\ncode line\n```\n~~~\nhidden\n~~~", nil, snippetWidth)
		assert.Equal(t, "code line hidden", text)
	})
	t.Run("drops block quote markers", func(t *testing.T) {
		text, _ := Snippet("> quoted text", nil, snippetWidth)
		assert.Equal(t, "quoted text", text)
	})
	t.Run("drops underscore emphasis", func(t *testing.T) {
		text, highlights := Snippet("_italic_ word", []string{"italic"}, snippetWidth)
		assert.Equal(t, "italic word", text)
		assert.Equal(t, [][2]int{{0, 6}}, highlights)
	})
}
