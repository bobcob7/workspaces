package wiki

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseRef(t *testing.T) {
	t.Run("parses scoped and id references, with or without the prefix", func(t *testing.T) {
		local := Scope{Kind: KindLocal}
		repo := Scope{Kind: KindRepo, Name: "github.com/o/n"}
		cases := map[string]Ref{
			"@wiki:local/a":                  {Scope: &local, Path: "a"},
			"local/a":                        {Scope: &local, Path: "a"},
			"@wiki:repo:github.com/o/n/docs": {Scope: &repo, Path: "docs"},
			"@wiki:wp-0123456789ab":          {ID: "wp-0123456789ab"},
			"wp-0123456789ab":                {ID: "wp-0123456789ab"},
			"@wiki:wp-0123456789ab#h":        {ID: "wp-0123456789ab", Fragment: "h"},
			"@wiki:local/a/b#Intro.part-1":   {Scope: &local, Path: "a/b", Fragment: "Intro.part-1"},
		}
		for text, want := range cases {
			t.Run(text, func(t *testing.T) {
				got, err := ParseRef(text)
				require.NoError(t, err)
				assert.Equal(t, want, got)
				again, err := ParseRef(got.String())
				require.NoError(t, err)
				assert.Equal(t, got, again)
			})
		}
	})
	t.Run("rejects malformed references", func(t *testing.T) {
		for _, text := range []string{
			"", "@wiki:", "@wiki:local/", "@wiki:local", "@wiki:local/../x",
			"@wiki:repo:github.com/o/n", "@wiki:wp-XYZ", "@wiki:wp-0123456789abc",
			"@wiki:local/a#", "@wiki:local/a#bad heading", "@wiki:nope/x",
			"@wiki:local/%2e%2e/x", "@wiki:local/a/%2e%2e",
		} {
			t.Run(text, func(t *testing.T) {
				_, err := ParseRef(text)
				assert.ErrorIs(t, err, ErrInvalid)
			})
		}
	})
}

// longPath is a page path of exactly MaxPathBytes bytes in four segments.
func longPath() string {
	segment := strings.Repeat("a", 60)
	return strings.Join([]string{segment, segment, segment, strings.Repeat("a", MaxPathBytes-3*61)}, "/")
}

func TestRef_String(t *testing.T) {
	t.Run("writes an id reference", func(t *testing.T) {
		assert.Equal(t, "@wiki:wp-0123456789ab", Ref{ID: "wp-0123456789ab"}.String())
	})
	t.Run("writes a scoped reference with its heading", func(t *testing.T) {
		scope := Scope{Kind: KindProject, Name: "infra"}
		assert.Equal(t, "@wiki:project:infra/runbooks/deploy#steps", Ref{Scope: &scope, Path: "runbooks/deploy", Fragment: "steps"}.String())
	})
}

func TestFindRefs(t *testing.T) {
	t.Run("finds the four reference forms and drops a trailing period", func(t *testing.T) {
		text := "See @wiki:local/a and @wiki:project:infra/x/y. Also @wiki:repo:github.com/o/n/docs-page, @wiki:wp-0123456789ab#h."
		refs := FindRefs(text)
		require.Len(t, refs, 4)
		assert.Equal(t, "@wiki:local/a", refs[0].String())
		assert.Equal(t, "@wiki:project:infra/x/y", refs[1].String())
		assert.Equal(t, "@wiki:repo:github.com/o/n/docs-page", refs[2].String())
		assert.Equal(t, "@wiki:wp-0123456789ab#h", refs[3].String())
	})
	t.Run("drops duplicates and keeps first-seen order", func(t *testing.T) {
		refs := FindRefs("@wiki:local/b @wiki:local/a @wiki:local/b")
		require.Len(t, refs, 2)
		assert.Equal(t, "@wiki:local/b", refs[0].String())
		assert.Equal(t, "@wiki:local/a", refs[1].String())
	})
	t.Run("ignores references in fenced code", func(t *testing.T) {
		assert.Empty(t, FindRefs("```\n@wiki:local/a\n```\n"))
	})
	t.Run("ignores references in inline code", func(t *testing.T) {
		assert.Empty(t, FindRefs("use `@wiki:local/a` here"))
	})
	t.Run("ignores references in HTML comments", func(t *testing.T) {
		assert.Empty(t, FindRefs("<!-- @wiki:local/a -->"))
	})
	t.Run("stops a reference at a closing parenthesis", func(t *testing.T) {
		refs := FindRefs("(@wiki:local/a),")
		require.Len(t, refs, 1)
		assert.Equal(t, "@wiki:local/a", refs[0].String())
	})
	t.Run("drops a trailing slash, comma and parenthesis from a path", func(t *testing.T) {
		refs := FindRefs("see @wiki:local/a/ now and @wiki:local/b, or (@wiki:local/c)")
		require.Len(t, refs, 3)
		assert.Equal(t, "@wiki:local/a", refs[0].String())
		assert.Equal(t, "@wiki:local/b", refs[1].String())
		assert.Equal(t, "@wiki:local/c", refs[2].String())
	})
	t.Run("drops a trailing parenthesis or comma after a reference", func(t *testing.T) {
		for text, want := range map[string]string{
			"(see @wiki:local/a)": "@wiki:local/a",
			"@wiki:local/a,":      "@wiki:local/a",
			"@wiki:local/a)":      "@wiki:local/a",
			"@wiki:local/a/),":    "@wiki:local/a",
		} {
			refs := FindRefs(text)
			require.Len(t, refs, 1, text)
			assert.Equal(t, want, refs[0].String(), text)
		}
	})
	t.Run("drops a reference whose path is invalid", func(t *testing.T) {
		assert.Empty(t, FindRefs("@wiki:local/../x"))
	})
	t.Run("drops a reference whose path is over MaxPathBytes instead of cutting it", func(t *testing.T) {
		assert.Empty(t, FindRefs("@wiki:local/"+longPath()+"a"))
	})
	t.Run("keeps a reference whose path is exactly MaxPathBytes", func(t *testing.T) {
		refs := FindRefs("@wiki:local/" + longPath())
		require.Len(t, refs, 1)
		assert.Equal(t, "@wiki:local/"+longPath(), refs[0].String())
	})
	t.Run("does not close a fence with text after the closing fence characters", func(t *testing.T) {
		assert.Empty(t, FindRefs("```\n@wiki:local/a\n```x\n@wiki:local/b"))
	})
	t.Run("ignores references in tilde fences", func(t *testing.T) {
		assert.Empty(t, FindRefs("~~~\n@wiki:local/a\n~~~\n"))
	})
	t.Run("ignores references in a fence closed only by a longer fence of the same character", func(t *testing.T) {
		assert.Empty(t, FindRefs("````\n```\n@wiki:local/a\n```\n````\n"))
	})
	t.Run("does not close a fence with a different character or a shorter run", func(t *testing.T) {
		assert.Empty(t, FindRefs("````\n~~~\n```\n@wiki:local/a\n````\n"))
	})
	t.Run("closes a fence with a longer fence of the same character", func(t *testing.T) {
		refs := FindRefs("```\n@wiki:local/a\n````\n@wiki:local/b")
		require.Len(t, refs, 1)
		assert.Equal(t, "@wiki:local/b", refs[0].String())
	})
	t.Run("does not open a backtick fence whose info string has a backtick", func(t *testing.T) {
		refs := FindRefs("```a`b\n@wiki:local/a\n")
		require.Len(t, refs, 1)
		assert.Equal(t, "@wiki:local/a", refs[0].String())
	})
	t.Run("does not open a fence with fewer than three backticks", func(t *testing.T) {
		refs := FindRefs("``\n@wiki:local/a")
		require.Len(t, refs, 1)
		assert.Equal(t, "@wiki:local/a", refs[0].String())
	})
	t.Run("ignores references to the end of the text in an unclosed fence", func(t *testing.T) {
		assert.Empty(t, FindRefs("```\n@wiki:local/a\n@wiki:local/b"))
	})
	t.Run("finds a reference after a closed fence", func(t *testing.T) {
		refs := FindRefs("```\nx\n```\n@wiki:local/a")
		require.Len(t, refs, 1)
		assert.Equal(t, "@wiki:local/a", refs[0].String())
	})
	t.Run("matches a code span by its backtick run length", func(t *testing.T) {
		assert.Empty(t, FindRefs("``a ` @wiki:local/a ``"))
	})
	t.Run("treats a backtick run with no matching run as literal text", func(t *testing.T) {
		refs := FindRefs("a `` @wiki:local/a ` b")
		require.Len(t, refs, 1)
		assert.Equal(t, "@wiki:local/a", refs[0].String())
	})
}

func TestStripCode(t *testing.T) {
	t.Run("keeps offsets and newlines", func(t *testing.T) {
		text := "a\n```\nb\n```\nc `d` <!-- e\nf -->g"
		got := stripCode(text)
		assert.Len(t, got, len(text))
		assert.Equal(t, strings.Count(text, "\n"), strings.Count(got, "\n"))
		assert.True(t, strings.HasPrefix(got, "a\n"))
		assert.True(t, strings.HasSuffix(got, "g"))
		assert.NotContains(t, got, "b")
		assert.NotContains(t, got, "d")
		assert.Contains(t, got, "c ")
	})
}

func TestHintLine(t *testing.T) {
	t.Run("is the design's hint line byte for byte", func(t *testing.T) {
		project := Scope{Kind: KindProject, Name: "infra"}
		refs := []Ref{{Scope: &project, Path: "runbooks/deploy"}, {ID: "wp-3f9a0c1d2e4b"}}
		want := `(Wiki pages @wiki:project:infra/runbooks/deploy, @wiki:wp-3f9a0c1d2e4b: run "ws machine wiki get <ref>" for each, then read the file at the "file" it prints.)`
		assert.Equal(t, want, HintLine(refs))
	})
	t.Run("is empty for no references", func(t *testing.T) {
		assert.Empty(t, HintLine(nil))
	})
}

func TestAppendHint(t *testing.T) {
	t.Run("leaves a prompt without references unchanged", func(t *testing.T) {
		got, refs := AppendHint("no refs here")
		assert.Equal(t, "no refs here", got)
		assert.Empty(t, refs)
	})
	t.Run("appends one hint line after a blank line", func(t *testing.T) {
		got, refs := AppendHint("read @wiki:local/a")
		assert.Equal(t, "read @wiki:local/a\n\n"+HintLine(refs), got)
		require.Len(t, refs, 1)
	})
	t.Run("does not add a second hint when the marker is present", func(t *testing.T) {
		once, _ := AppendHint("read @wiki:local/a")
		twice, refs := AppendHint(once)
		assert.Equal(t, once, twice)
		assert.Len(t, refs, 1)
	})
}
