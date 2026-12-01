package search

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/wiki"
)

func word(text string) Word {
	return Word{Text: text}
}

func requireParseError(t *testing.T, query string, column int) {
	t.Helper()
	_, err := Parse(query)
	require.ErrorIs(t, err, wiki.ErrInvalid, query)
	var parseErr *ParseError
	require.ErrorAs(t, err, &parseErr, query)
	assert.Equal(t, column, parseErr.Column, query)
}

func TestParse(t *testing.T) {
	t.Run("reads the precedence of OR, implicit AND and NOT", func(t *testing.T) {
		cases := map[string]Node{
			"a":                 word("a"),
			"A":                 word("a"),
			"a*":                Word{Text: "a", Prefix: true},
			"a b OR c":          Or{Children: []Node{And{Children: []Node{word("a"), word("b")}}, word("c")}},
			"a OR b c":          Or{Children: []Node{word("a"), And{Children: []Node{word("b"), word("c")}}}},
			"a AND b":           And{Children: []Node{word("a"), word("b")}},
			"-a b":              And{Children: []Node{Not{Child: word("a")}, word("b")}},
			"NOT (a OR b)":      Not{Child: Or{Children: []Node{word("a"), word("b")}}},
			"(a b) c":           And{Children: []Node{And{Children: []Node{word("a"), word("b")}}, word("c")}},
			`"a b" c`:           And{Children: []Node{Phrase{Words: []string{"a", "b"}}, word("c")}},
			"--a":               Not{Child: Not{Child: word("a")}},
			"foo_bar":           And{Children: []Node{word("foo"), word("bar")}},
			"foo_bar*":          And{Children: []Node{word("foo"), Word{Text: "bar", Prefix: true}}},
			"foo:bar":           And{Children: []Node{word("foo"), word("bar")}},
			"-tag:ops":          Not{Child: Filter{Field: "tag", Value: "ops"}},
			"(a)":               word("a"),
			"(a OR b) (c OR d)": And{Children: []Node{Or{Children: []Node{word("a"), word("b")}}, Or{Children: []Node{word("c"), word("d")}}}},
		}
		for text, want := range cases {
			got, err := Parse(text)
			require.NoError(t, err, text)
			assert.Equal(t, want, got, text)
		}
	})
	t.Run("keeps lower-case and, or and not as words", func(t *testing.T) {
		got, err := Parse("a and b or not")
		require.NoError(t, err)
		assert.Equal(t, And{Children: []Node{word("a"), word("and"), word("b"), word("or"), word("not")}}, got)
	})
	t.Run("reads filters and phrases", func(t *testing.T) {
		cases := map[string]Node{
			"title:x":                   Filter{Field: "title", Value: "x"},
			`title:"a b"`:               Filter{Field: "title", Value: "a b"},
			"path:runbooks/*":           Filter{Field: "path", Value: "runbooks/*"},
			"tag:ops":                   Filter{Field: "tag", Value: "ops"},
			"scope:repo:github.com/o/n": Filter{Field: "scope", Value: "repo:github.com/o/n"},
			"id:wp-0123456789ab":        Filter{Field: "id", Value: "wp-0123456789ab"},
			"links:wp-0123456789ab":     Filter{Field: "links", Value: "wp-0123456789ab"},
			"linkedfrom:a/b":            Filter{Field: "linkedfrom", Value: "a/b"},
			"is:stale":                  Filter{Field: "is", Value: "stale"},
			"updated:>2026-11-01":       Filter{Field: "updated", Op: ">", Value: "2026-11-01"},
			"created:<=7d":              Filter{Field: "created", Op: "<=", Value: "7d"},
			"updated:7d":                Filter{Field: "updated", Value: "7d"},
			"fm.owner:ops":              Filter{Field: "fm", Key: "owner", Value: "ops"},
			`"a b"`:                     Phrase{Words: []string{"a", "b"}},
		}
		for text, want := range cases {
			got, err := Parse(text)
			require.NoError(t, err, text)
			assert.Equal(t, want, got, text)
		}
	})
	t.Run("reads an empty query as matching everything", func(t *testing.T) {
		for _, text := range []string{"", "   "} {
			got, err := Parse(text)
			require.NoError(t, err, text)
			assert.Equal(t, And{}, got, text)
		}
	})
	t.Run("round-trips through String", func(t *testing.T) {
		queries := []string{
			"a",
			"a b",
			"a OR b",
			"a b OR c",
			"a OR b c",
			"-a b",
			"NOT (a OR b)",
			"a -b",
			"(a b) c",
			"(a OR b) c",
			"-(a b)",
			"--a",
			"a* b",
			`"a b" c`,
			"foo_bar",
			"foo_bar* x",
			"a or b and not",
			"title:x",
			`title:"a b"`,
			`title:"a)"`,
			"path:runbooks/",
			"tag:ops -is:stale",
			"updated:>2026-11-01",
			"updated:<=2026-11-30T12:00:00Z",
			"updated:7d",
			"fm.owner:ops",
			"links:wp-0123456789ab",
			"scope:repo:github.com/o/n",
			"((a OR b) OR c) -d",
		}
		for _, text := range queries {
			node, err := Parse(text)
			require.NoError(t, err, text)
			again, err := Parse(node.String())
			require.NoError(t, err, node.String())
			assert.Equal(t, node, again, text)
		}
	})
	t.Run("reports each grammar error at its column", func(t *testing.T) {
		cases := map[string]int{
			"(a":                 1,
			"a)":                 2,
			"(a) )":              5,
			`"a b`:               1,
			`""`:                 1,
			"()":                 1,
			"(AND)":              2,
			"a OR":               3,
			"a AND":              3,
			"a AND AND b":        3,
			"OR a":               1,
			"-":                  1,
			"NOT":                1,
			":x":                 1,
			"title:":             1,
			"is:bogus":           4,
			"id:nope":            4,
			"tag:Ops":            5,
			"scope:wrong":        7,
			"updated:>":          9,
			"updated:2026-13-40": 9,
			"fm.Bad:x":           1,
			`title:"a`:           7,
		}
		for text, column := range cases {
			requireParseError(t, text, column)
		}
	})
	t.Run("accepts a query of exactly MaxQueryBytes and rejects one byte more", func(t *testing.T) {
		atLimit := "a" + strings.Repeat(" ", MaxQueryBytes-1)
		_, err := Parse(atLimit)
		require.NoError(t, err)
		requireParseError(t, atLimit+" ", 1)
	})
	t.Run("accepts MaxAtoms atoms and rejects one more at its column", func(t *testing.T) {
		atLimit := strings.TrimSpace(strings.Repeat("a ", MaxAtoms))
		_, err := Parse(atLimit)
		require.NoError(t, err)
		requireParseError(t, atLimit+" b", 2*MaxAtoms+1)
	})
	t.Run("accepts MaxDepth nested groups and rejects one more", func(t *testing.T) {
		atLimit := strings.Repeat("(", MaxDepth) + "a" + strings.Repeat(")", MaxDepth)
		_, err := Parse(atLimit)
		require.NoError(t, err)
		requireParseError(t, strings.Repeat("(", MaxDepth+1)+"a"+strings.Repeat(")", MaxDepth+1), MaxDepth+1)
	})
	t.Run("accepts MaxDepth negations and rejects one more", func(t *testing.T) {
		_, err := Parse(strings.Repeat("-", MaxDepth) + "a")
		require.NoError(t, err)
		requireParseError(t, strings.Repeat("-", MaxDepth+1)+"a", MaxDepth+1)
	})
	t.Run("reads a word with punctuation as words", func(t *testing.T) {
		got, err := Parse("c++")
		require.NoError(t, err)
		assert.Equal(t, word("c"), got)
	})
}

func TestParseError_Error(t *testing.T) {
	t.Run("names the column and the problem", func(t *testing.T) {
		err := &ParseError{Column: 3, Msg: "AND has no operand"}
		assert.Equal(t, "query column 3: AND has no operand", err.Error())
	})
}

func TestParseError_Is(t *testing.T) {
	t.Run("matches wiki.ErrInvalid only", func(t *testing.T) {
		err := &ParseError{Column: 1, Msg: "x"}
		require.ErrorIs(t, err, wiki.ErrInvalid)
		assert.NotErrorIs(t, err, wiki.ErrNotFound)
	})
}

func TestParseDateFilter(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	t.Run("reads a day as its start in UTC", func(t *testing.T) {
		op, at, err := ParseDateFilter("2026-11-01", now)
		require.NoError(t, err)
		assert.Empty(t, op)
		assert.Equal(t, time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), at)
	})
	t.Run("reads an RFC 3339 time in UTC", func(t *testing.T) {
		op, at, err := ParseDateFilter("<=2026-11-30T14:00:00+02:00", now)
		require.NoError(t, err)
		assert.Equal(t, "<=", op)
		assert.Equal(t, time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC), at)
	})
	t.Run("reads an operator before a date", func(t *testing.T) {
		for _, text := range []string{">", "<", ">=", "<="} {
			op, _, err := ParseDateFilter(text+"2026-11-01", now)
			require.NoError(t, err, text)
			assert.Equal(t, text, op)
		}
	})
	t.Run("reads a relative value as the time n units before now, with >= by default", func(t *testing.T) {
		cases := map[string]time.Duration{
			"2h": 2 * time.Hour,
			"7d": 7 * 24 * time.Hour,
			"1w": 7 * 24 * time.Hour,
			"0h": 0,
		}
		for text, back := range cases {
			op, at, err := ParseDateFilter(text, now)
			require.NoError(t, err, text)
			assert.Equal(t, ">=", op, text)
			assert.Equal(t, now.Add(-back), at, text)
		}
	})
	t.Run("applies an explicit operator to a relative value", func(t *testing.T) {
		op, at, err := ParseDateFilter("<2h", now)
		require.NoError(t, err)
		assert.Equal(t, "<", op)
		assert.Equal(t, now.Add(-2*time.Hour), at)
	})
	t.Run("rejects values it cannot read", func(t *testing.T) {
		for _, text := range []string{
			"", ">", ">>2026-11-01", "2026-13-01", "2026-11-01T", "tomorrow",
			"7m", "-1d", "99999999999999999999d", "9999999999999d",
		} {
			_, _, err := ParseDateFilter(text, now)
			require.ErrorIs(t, err, wiki.ErrInvalid, text)
		}
	})
}

func TestAnd_String(t *testing.T) {
	t.Run("joins children with spaces and parenthesizes nested groups", func(t *testing.T) {
		assert.Equal(t, "(a b) c", And{Children: []Node{And{Children: []Node{word("a"), word("b")}}, word("c")}}.String())
		assert.Equal(t, "(a OR b) c", And{Children: []Node{Or{Children: []Node{word("a"), word("b")}}, word("c")}}.String())
	})
	t.Run("writes no text for no children", func(t *testing.T) {
		assert.Empty(t, And{}.String())
	})
}

func TestOr_String(t *testing.T) {
	t.Run("joins children with OR and parenthesizes nested Or", func(t *testing.T) {
		assert.Equal(t, "(a OR b) OR c", Or{Children: []Node{Or{Children: []Node{word("a"), word("b")}}, word("c")}}.String())
		assert.Equal(t, "a b OR c", Or{Children: []Node{And{Children: []Node{word("a"), word("b")}}, word("c")}}.String())
	})
}

func TestNot_String(t *testing.T) {
	t.Run("writes a dash before its child and parenthesizes groups", func(t *testing.T) {
		assert.Equal(t, "-a", Not{Child: word("a")}.String())
		assert.Equal(t, "-(a b)", Not{Child: And{Children: []Node{word("a"), word("b")}}}.String())
		assert.Equal(t, "--a", Not{Child: Not{Child: word("a")}}.String())
	})
}

func TestWord_String(t *testing.T) {
	t.Run("adds a star to a prefix", func(t *testing.T) {
		assert.Equal(t, "a*", Word{Text: "a", Prefix: true}.String())
		assert.Equal(t, "a", word("a").String())
	})
}

func TestPhrase_String(t *testing.T) {
	t.Run("writes the words in double quotes", func(t *testing.T) {
		assert.Equal(t, `"a b"`, Phrase{Words: []string{"a", "b"}}.String())
	})
}

func TestFilter_String(t *testing.T) {
	t.Run("writes field, operator and value", func(t *testing.T) {
		assert.Equal(t, "updated:>=2026-11-01", Filter{Field: "updated", Op: ">=", Value: "2026-11-01"}.String())
		assert.Equal(t, "fm.owner:ops", Filter{Field: "fm", Key: "owner", Value: "ops"}.String())
	})
	t.Run("quotes a value with a space or a ')'", func(t *testing.T) {
		assert.Equal(t, `title:"a b"`, Filter{Field: "title", Value: "a b"}.String())
		assert.Equal(t, `title:"a)"`, Filter{Field: "title", Value: "a)"}.String())
	})
}
