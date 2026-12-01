package links

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testPagePath = "sub/page"

func describeRaw(raw *Raw) string {
	parts := []string{string(raw.Kind)}
	if raw.Scope != nil {
		parts = append(parts, "scope="+raw.Scope.String())
	}
	for _, field := range []struct{ name, value string }{
		{"id", raw.ID},
		{"path", raw.Path},
		{"title", raw.Title},
		{"fragment", raw.Fragment},
		{"invalid", raw.Invalid},
	} {
		if field.value != "" {
			parts = append(parts, field.name+"="+field.value)
		}
	}
	return strings.Join(parts, " ")
}

func extractDescriptions(t *testing.T, body string) []string {
	t.Helper()
	raws, truncated := Extract(body, testPagePath)
	require.False(t, truncated)
	out := make([]string, 0, len(raws))
	for i := range raws {
		out = append(out, describeRaw(&raws[i]))
	}
	return out
}

func TestExtract(t *testing.T) {
	t.Run("describes every syntax and target", func(t *testing.T) {
		cases := map[string]string{
			"[[Some Page]]":                       "wikilink title=Some Page",
			"[[Index]]":                           "wikilink path=index title=Index",
			"[[page#Heading|label]]":              "wikilink path=page title=page fragment=Heading",
			"[[wiki:local/a]]":                    "wikilink scope=local path=a",
			"[[wiki:wp-0123456789ab]]":            "wikilink id=wp-0123456789ab",
			"[[wiki:wp-XYZ]]":                     "wikilink invalid=invalid",
			"[[wiki:project:feeler/notes]]":       "wikilink scope=project:feeler path=notes",
			"[[wiki:repo:github.com/o/n/docs/a]]": "wikilink scope=repo:github.com/o/n path=docs/a",
			"[text](other.md)":                    "markdown path=sub/other",
			"![img](a.md)":                        "markdown path=sub/a",
			"[text](/abs.md)":                     "markdown path=abs",
			"[text](../up.md)":                    "markdown path=up",
			"[text](../../x.md)":                  "markdown invalid=outside_scope",
			"[text](a%20b.md)":                    "markdown invalid=invalid",
			"[text](Mixed%2FCase.md)":             "markdown path=sub/mixed/case",
			"[t](wiki:local/a.md#h)":              "markdown scope=local path=a fragment=h",
			"[t](wiki:wp-0123456789ab)":           "markdown id=wp-0123456789ab",
			"@wiki:local/a/b#Intro":               "reference scope=local path=a/b fragment=Intro",
			"see @wiki:global/notes.":             "reference scope=global path=notes",
			"@wiki:wp-0123456789ab":               "reference id=wp-0123456789ab",
		}
		for body, want := range cases {
			t.Run(body, func(t *testing.T) {
				assert.Equal(t, []string{want}, extractDescriptions(t, body))
			})
		}
	})
	t.Run("ignores external, non-page and non-md links", func(t *testing.T) {
		for _, body := range []string{
			"[t](https://example.com/a.md)", "[t](#only)", "[t](//cdn.example/a.md)",
			"[t](notes.txt)", "![img](pic.png)", "[t](mailto:a@b.md)",
		} {
			t.Run(body, func(t *testing.T) {
				assert.Empty(t, extractDescriptions(t, body))
			})
		}
	})
	t.Run("skips fenced code, inline code and comments", func(t *testing.T) {
		for _, body := range []string{
			"```\n[[a]]\n```",
			"~~~go\n[[a]]\n~~~",
			"`[[a]]`",
			"<!-- [[a]] -->",
			"<!--\n[[a]]\n-->",
			"````\n```\n[[a]]\n````",
		} {
			t.Run(body, func(t *testing.T) {
				assert.Empty(t, extractDescriptions(t, body))
			})
		}
	})
	t.Run("keeps links after a fenced block", func(t *testing.T) {
		assert.Equal(t, []string{"wikilink path=b title=b"}, extractDescriptions(t, "~~~\n[[a]]\n~~~\n[[b]]"))
	})
	t.Run("does not open a fence on a backtick line with a backtick in its info string", func(t *testing.T) {
		assert.Equal(t, []string{"wikilink path=a title=a"}, extractDescriptions(t, "```a`b\n[[a]]"))
	})
	t.Run("counts lines, including after a fenced block", func(t *testing.T) {
		raws, _ := Extract("a\n```\nx\n```\n[[b]]\n\n[[c]]", testPagePath)
		require.Len(t, raws, 2)
		assert.Equal(t, 5, raws[0].Line)
		assert.Equal(t, 7, raws[1].Line)
		assert.Equal(t, "[[b]]", raws[0].Text)
	})
	t.Run("returns no links for a page without any", func(t *testing.T) {
		raws, truncated := Extract("plain text", testPagePath)
		assert.Empty(t, raws)
		assert.False(t, truncated)
	})
	t.Run("keeps the first 2000 links and reports truncation", func(t *testing.T) {
		raws, truncated := Extract(strings.Repeat("[[a]]\n", MaxLinksPerPage+1), testPagePath)
		assert.Equal(t, 2000, MaxLinksPerPage)
		assert.Len(t, raws, MaxLinksPerPage)
		assert.True(t, truncated)
	})
	t.Run("keeps exactly 2000 links without truncation", func(t *testing.T) {
		raws, truncated := Extract(strings.Repeat("[[a]]\n", MaxLinksPerPage), testPagePath)
		assert.Len(t, raws, MaxLinksPerPage)
		assert.False(t, truncated)
	})
	t.Run("cuts link text to 300 bytes", func(t *testing.T) {
		body := "[" + strings.Repeat("x", 400) + "](other.md)"
		raws, _ := Extract(body, testPagePath)
		require.Len(t, raws, 1)
		assert.Len(t, raws[0].Text, 300)
		assert.True(t, strings.HasSuffix(raws[0].Text, "…"))
	})
	t.Run("trims trailing prose punctuation from references", func(t *testing.T) {
		raws, _ := Extract("@wiki:local/a/.", testPagePath)
		require.Len(t, raws, 1)
		assert.Equal(t, "a", raws[0].Path)
	})
	t.Run("marks a wikilink with an empty target invalid", func(t *testing.T) {
		assert.Equal(t, []string{"wikilink invalid=invalid"}, extractDescriptions(t, "[[ ]]"))
	})
}
