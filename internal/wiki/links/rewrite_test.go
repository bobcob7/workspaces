package links

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRewrite(t *testing.T) {
	t.Run("rewrites same-scope path links and keeps labels and fragments", func(t *testing.T) {
		body := "[[old]] [[old|Label]] [[old#H]] [[old#H|Label]]"
		got, count := Rewrite(body, "index", "old", "new/page", localScope)
		assert.Equal(t, "[[new/page]] [[new/page|Label]] [[new/page#H]] [[new/page#H|Label]]", got)
		assert.Equal(t, 4, count)
	})
	t.Run("leaves title links alone", func(t *testing.T) {
		body := "[[Old Title]] [[Old Title|x]]"
		got, count := Rewrite(body, "index", "old", "new", localScope)
		assert.Equal(t, body, got)
		assert.Equal(t, 0, count)
	})
	t.Run("rewrites a title-looking wikilink whose text is a valid path", func(t *testing.T) {
		got, count := Rewrite("[[Deploy]]", "index", "deploy", "ops/new", localScope)
		assert.Equal(t, "[[ops/new]]", got)
		assert.Equal(t, 1, count)
	})
	t.Run("keeps the relative style of markdown links", func(t *testing.T) {
		body := "[x](old.md#h) [y](../sub/old.md)"
		got, count := Rewrite(body, "sub/page", "sub/old", "moved/new", localScope)
		assert.Equal(t, "[x](../moved/new.md#h) [y](../moved/new.md)", got)
		assert.Equal(t, 2, count)
	})
	t.Run("keeps the root style of markdown links", func(t *testing.T) {
		got, count := Rewrite("[x](/old.md)", "sub/page", "old", "new", localScope)
		assert.Equal(t, "[x](/new.md)", got)
		assert.Equal(t, 1, count)
	})
	t.Run("rewrites wiki: and reference links in the same scope", func(t *testing.T) {
		body := "[x](wiki:local/old.md) see @wiki:local/old. and [[wiki:local/old]]"
		got, count := Rewrite(body, "index", "old", "new", localScope)
		assert.Equal(t, "[x](wiki:local/new.md) see @wiki:local/new. and [[wiki:local/new]]", got)
		assert.Equal(t, 3, count)
	})
	t.Run("leaves other scopes, ids and code alone", func(t *testing.T) {
		body := "[[wiki:project:x/old]] [[wiki:wp-0123456789ab]] `[[old]]`\n```\n[[old]]\n```"
		got, count := Rewrite(body, "index", "old", "new", localScope)
		assert.Equal(t, body, got)
		assert.Equal(t, 0, count)
	})
	t.Run("does not rewrite a link whose target is partly code", func(t *testing.T) {
		body := "[[old`x`]]"
		got, count := Rewrite(body, "index", "old", "new", localScope)
		assert.Equal(t, body, got)
		assert.Equal(t, 0, count)
	})
	t.Run("returns the body unchanged when no link matches", func(t *testing.T) {
		body := "plain text with [other](other.md)"
		got, count := Rewrite(body, "index", "old", "new", localScope)
		assert.Equal(t, body, got)
		assert.Equal(t, 0, count)
	})
}

func TestRelativePath(t *testing.T) {
	t.Run("writes the target relative to the directory", func(t *testing.T) {
		assert.Equal(t, "x", relativePath(".", "x"))
		assert.Equal(t, "new/x", relativePath("sub", "sub/new/x"))
		assert.Equal(t, "../new/x", relativePath("sub", "new/x"))
		assert.Equal(t, "../../a/b", relativePath("x/y", "a/b"))
	})
}
