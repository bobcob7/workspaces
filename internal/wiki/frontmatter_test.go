package wiki

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const sampleFile = "---\n" +
	"id: wp-3f9a0c1d2e4b\n" +
	"title: Deploy runbook\n" +
	"tags: [Ops, deploy]\n" +
	"aliases: [runbooks/old-deploy]\n" +
	"created_at: 2026-11-01T09:00:00Z\n" +
	"updated_at: 2026-11-30T12:00:00Z\n" +
	"owner: ops\n" +
	"---\n" +
	"# Deploy runbook\n" +
	"body\n"

// frontMatterOfSize is front matter of exactly size bytes, padded with a comment.
func frontMatterOfSize(size int) string {
	return "id: wp-3f9a0c1d2e4b\n# " + strings.Repeat("c", size-23) + "\n"
}

// pageOfSize is a page file of exactly size bytes.
func pageOfSize(size int) []byte {
	head := "---\nid: wp-3f9a0c1d2e4b\n---\n"
	return []byte(head + strings.Repeat("x", size-len(head)))
}

// withFrontMatter wraps front matter in its fences and adds a body.
func withFrontMatter(front string) []byte {
	return []byte("---\n" + front + "---\nbody\n")
}

// listOf is a flow list of n copies of item.
func listOf(n int, item string) string {
	return "[" + strings.TrimSuffix(strings.Repeat(item+", ", n), ", ") + "]"
}

func parseTestPage(t *testing.T, data []byte) (*Page, error) {
	t.Helper()
	return Parse(testScope(), "runbooks/deploy", data, testModTime())
}

func TestParse(t *testing.T) {
	t.Run("reads every field of a page file", func(t *testing.T) {
		data := []byte(sampleFile)
		page, err := parseTestPage(t, data)
		require.NoError(t, err)
		assert.Equal(t, "wp-3f9a0c1d2e4b", page.ID)
		assert.False(t, page.IDProvisional)
		assert.Equal(t, testScope(), page.Scope)
		assert.Equal(t, "runbooks/deploy", page.Path)
		assert.Equal(t, "Deploy runbook", page.Title)
		assert.Equal(t, []string{"ops", "deploy"}, page.Tags)
		assert.Equal(t, []string{"runbooks/old-deploy"}, page.Aliases)
		assert.True(t, page.CreatedAt.Equal(time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)))
		assert.True(t, page.UpdatedAt.Equal(time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)))
		assert.Equal(t, map[string]any{"owner": "ops"}, page.Extra)
		assert.Equal(t, "# Deploy runbook\nbody\n", page.Body)
		assert.Equal(t, ETag(data), page.ETag)
		assert.Equal(t, int64(len(data)), page.Size)
	})
	t.Run("takes the title from the heading and a provisional id without front matter", func(t *testing.T) {
		page, err := Parse(testScope(), "notes/a", []byte("# Notes\n\ntext\n"), testModTime())
		require.NoError(t, err)
		assert.Equal(t, "Notes", page.Title)
		assert.True(t, page.IDProvisional)
		assert.Equal(t, ProvisionalID(testScope(), "notes/a"), page.ID)
		assert.Equal(t, "# Notes\n\ntext\n", page.Body)
		assert.True(t, page.CreatedAt.Equal(testModTime()))
		assert.True(t, page.UpdatedAt.Equal(testModTime()))
	})
	t.Run("takes the last path segment as title when there is no heading", func(t *testing.T) {
		page, err := parseTestPage(t, []byte("text\n"))
		require.NoError(t, err)
		assert.Equal(t, "deploy", page.Title)
	})
	t.Run("keeps a provisional id when the id is empty", func(t *testing.T) {
		page, err := parseTestPage(t, withFrontMatter("id:\ntitle: x\n"))
		require.NoError(t, err)
		assert.True(t, page.IDProvisional)
		assert.Equal(t, ProvisionalID(testScope(), "runbooks/deploy"), page.ID)
	})
	t.Run("rejects an id that is not a page id", func(t *testing.T) {
		_, err := parseTestPage(t, withFrontMatter("id: nope\n"))
		assert.ErrorIs(t, err, ErrInvalid)
	})
	t.Run("refuses anchors, aliases, custom tags and repeated keys", func(t *testing.T) {
		for _, front := range []string{"a: &x 1\nb: *x\n", "owner: !custom ops\n", "title: &t Deploy\n", "a: 1\na: 2\n"} {
			_, err := parseTestPage(t, withFrontMatter(front))
			assert.ErrorIs(t, err, ErrInvalid, front)
		}
	})
	t.Run("refuses a custom tag even on a value that would otherwise be valid", func(t *testing.T) {
		_, err := parseTestPage(t, withFrontMatter("tags: !custom [ops]\n"))
		assert.ErrorIs(t, err, ErrInvalid)
	})
	t.Run("refuses tags that are not tag names", func(t *testing.T) {
		for _, front := range []string{"tags: [\"Bad Tag\"]\n", "tags: [\"-x\"]\n"} {
			_, err := parseTestPage(t, withFrontMatter(front))
			assert.ErrorIs(t, err, ErrInvalid, front)
		}
	})
	t.Run("refuses aliases that are not page paths", func(t *testing.T) {
		_, err := parseTestPage(t, withFrontMatter("aliases: [\"../x\"]\n"))
		assert.ErrorIs(t, err, ErrInvalid)
	})
	t.Run("takes the first level-one heading as title, not a level-two one", func(t *testing.T) {
		page, err := parseTestPage(t, []byte("## sub\n# Real\n"))
		require.NoError(t, err)
		assert.Equal(t, "Real", page.Title)
	})
	t.Run("does not take a level-two heading as title", func(t *testing.T) {
		page, err := parseTestPage(t, []byte("## x\n"))
		require.NoError(t, err)
		assert.Equal(t, "deploy", page.Title)
	})
	t.Run("refuses a file that is not UTF-8 text without NUL", func(t *testing.T) {
		for _, data := range []string{"hi\x00there", "hi\xfftxt"} {
			_, err := parseTestPage(t, []byte(data))
			assert.ErrorIs(t, err, ErrInvalid, data)
		}
	})
	t.Run("accepts multi-byte UTF-8 text", func(t *testing.T) {
		_, err := parseTestPage(t, []byte("héllo ✓\n"))
		assert.NoError(t, err)
	})
	t.Run("refuses front matter that is not closed", func(t *testing.T) {
		_, err := parseTestPage(t, []byte("---\nid: wp-3f9a0c1d2e4b\n"))
		assert.ErrorIs(t, err, ErrInvalid)
	})
	t.Run("accepts front matter closed by --- at the end of the file without a newline", func(t *testing.T) {
		page, err := parseTestPage(t, []byte("---\nid: wp-3f9a0c1d2e4b\ntitle: Deploy runbook\n---"))
		require.NoError(t, err)
		assert.Equal(t, "wp-3f9a0c1d2e4b", page.ID)
		assert.Equal(t, "Deploy runbook", page.Title)
		assert.Empty(t, page.Body)
	})
	t.Run("accepts empty front matter closed by --- at the end of the file", func(t *testing.T) {
		page, err := parseTestPage(t, []byte("---\n---"))
		require.NoError(t, err)
		assert.Empty(t, page.Body)
	})
	t.Run("refuses front matter that is not a mapping", func(t *testing.T) {
		_, err := parseTestPage(t, withFrontMatter("- a\n- b\n"))
		assert.ErrorIs(t, err, ErrInvalid)
	})
	t.Run("refuses a key that is not a name", func(t *testing.T) {
		_, err := parseTestPage(t, withFrontMatter("Owner: ops\n"))
		assert.ErrorIs(t, err, ErrInvalid)
	})
	t.Run("reads extra values of each allowed type", func(t *testing.T) {
		page, err := parseTestPage(t, withFrontMatter("s: text\ni: 7\nf: 2.5\nb: true\nl: [a, b]\n"))
		require.NoError(t, err)
		assert.Equal(t, map[string]any{"s": "text", "i": int64(7), "f": 2.5, "b": true, "l": []string{"a", "b"}}, page.Extra)
	})
	t.Run("refuses an extra value of another type", func(t *testing.T) {
		_, err := parseTestPage(t, withFrontMatter("day: 2026-01-01\n"))
		assert.ErrorIs(t, err, ErrInvalid)
	})
	t.Run("accepts a page of MaxPageBytes and refuses one byte more", func(t *testing.T) {
		_, err := parseTestPage(t, pageOfSize(MaxPageBytes))
		require.NoError(t, err)
		_, err = parseTestPage(t, pageOfSize(MaxPageBytes+1))
		assert.ErrorIs(t, err, ErrInvalid)
	})
	t.Run("accepts front matter of MaxFrontMatterBytes and refuses one byte more", func(t *testing.T) {
		_, err := parseTestPage(t, withFrontMatter(frontMatterOfSize(MaxFrontMatterBytes)))
		require.NoError(t, err)
		_, err = parseTestPage(t, withFrontMatter(frontMatterOfSize(MaxFrontMatterBytes+1)))
		assert.ErrorIs(t, err, ErrInvalid)
	})
	t.Run("accepts MaxExtraKeys extra keys and refuses one more", func(t *testing.T) {
		var front strings.Builder
		for i := range MaxExtraKeys + 1 {
			fmt.Fprintf(&front, "k%d: v\n", i)
		}
		all := front.String()
		lines := strings.SplitAfter(all, "\n")
		_, err := parseTestPage(t, withFrontMatter(strings.Join(lines[:MaxExtraKeys], "")))
		require.NoError(t, err)
		_, err = parseTestPage(t, withFrontMatter(all))
		assert.ErrorIs(t, err, ErrInvalid)
	})
	t.Run("accepts an extra string of MaxExtraString bytes and refuses one more", func(t *testing.T) {
		_, err := parseTestPage(t, withFrontMatter("note: "+strings.Repeat("a", MaxExtraString)+"\n"))
		require.NoError(t, err)
		_, err = parseTestPage(t, withFrontMatter("note: "+strings.Repeat("a", MaxExtraString+1)+"\n"))
		assert.ErrorIs(t, err, ErrInvalid)
	})
	t.Run("accepts MaxListItems list items and refuses one more", func(t *testing.T) {
		_, err := parseTestPage(t, withFrontMatter("items: "+listOf(MaxListItems, "a")+"\n"))
		require.NoError(t, err)
		_, err = parseTestPage(t, withFrontMatter("items: "+listOf(MaxListItems+1, "a")+"\n"))
		assert.ErrorIs(t, err, ErrInvalid)
	})
	t.Run("accepts an extra list item of MaxExtraString bytes and refuses one more", func(t *testing.T) {
		_, err := parseTestPage(t, withFrontMatter("items: [\""+strings.Repeat("a", MaxExtraString)+"\"]\n"))
		require.NoError(t, err)
		_, err = parseTestPage(t, withFrontMatter("items: [\""+strings.Repeat("a", MaxExtraString+1)+"\"]\n"))
		assert.ErrorIs(t, err, ErrInvalid)
	})
	t.Run("accepts a title of MaxTitleRunes runes and refuses one more", func(t *testing.T) {
		_, err := parseTestPage(t, withFrontMatter("title: "+strings.Repeat("é", MaxTitleRunes)+"\n"))
		require.NoError(t, err)
		_, err = parseTestPage(t, withFrontMatter("title: "+strings.Repeat("x", MaxTitleRunes+1)+"\n"))
		assert.ErrorIs(t, err, ErrInvalid)
	})
	t.Run("accepts MaxTags tags and refuses one more", func(t *testing.T) {
		_, err := parseTestPage(t, withFrontMatter("tags: "+listOf(MaxTags, "ops")+"\n"))
		require.NoError(t, err)
		_, err = parseTestPage(t, withFrontMatter("tags: "+listOf(MaxTags+1, "ops")+"\n"))
		assert.ErrorIs(t, err, ErrInvalid)
	})
	t.Run("accepts MaxAliases aliases and refuses one more", func(t *testing.T) {
		_, err := parseTestPage(t, withFrontMatter("aliases: "+listOf(MaxAliases, "a/b")+"\n"))
		require.NoError(t, err)
		_, err = parseTestPage(t, withFrontMatter("aliases: "+listOf(MaxAliases+1, "a/b")+"\n"))
		assert.ErrorIs(t, err, ErrInvalid)
	})
}

func TestRender(t *testing.T) {
	t.Run("writes front matter in the design's key order", func(t *testing.T) {
		page := &Page{
			ID:        "wp-3f9a0c1d2e4b",
			Title:     "Deploy runbook",
			Tags:      []string{"ops", "deploy"},
			Aliases:   []string{"runbooks/old-deploy"},
			CreatedAt: time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC),
			UpdatedAt: time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC),
			Extra:     map[string]any{"owner": "ops"},
			Body:      "# Deploy runbook\n",
		}
		want := "---\nid: wp-3f9a0c1d2e4b\ntitle: Deploy runbook\ntags: [ops, deploy]\n" +
			"aliases: [runbooks/old-deploy]\ncreated_at: 2026-11-01T09:00:00Z\n" +
			"updated_at: 2026-11-30T12:00:00Z\nowner: ops\n---\n# Deploy runbook\n"
		assert.Equal(t, want, string(Render(page)))
	})
	t.Run("writes extra keys sorted by name", func(t *testing.T) {
		page := &Page{
			ID:        "wp-3f9a0c1d2e4b",
			Title:     "Deploy runbook",
			CreatedAt: time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC),
			UpdatedAt: time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC),
			Extra:     map[string]any{"zeta": "z", "alpha": "a", "mid": int64(2)},
			Body:      "x",
		}
		want := "---\nid: wp-3f9a0c1d2e4b\ntitle: Deploy runbook\ntags: []\naliases: []\n" +
			"created_at: 2026-11-01T09:00:00Z\nupdated_at: 2026-11-30T12:00:00Z\n" +
			"alpha: a\nmid: 2\nzeta: z\n---\nx"
		for range 20 {
			assert.Equal(t, want, string(Render(page)))
		}
	})
	t.Run("round-trips every field and three extra keys of each type", func(t *testing.T) {
		page := testPage()
		got, err := Parse(page.Scope, page.Path, Render(page), testModTime())
		require.NoError(t, err)
		assert.Equal(t, page.ID, got.ID)
		assert.Equal(t, page.Title, got.Title)
		assert.Equal(t, page.Tags, got.Tags)
		assert.Equal(t, page.Aliases, got.Aliases)
		assert.True(t, page.CreatedAt.Equal(got.CreatedAt))
		assert.True(t, page.UpdatedAt.Equal(got.UpdatedAt))
		assert.Equal(t, page.Extra, got.Extra)
		assert.Equal(t, page.Body, got.Body)
	})
	t.Run("round-trips a title that looks like a date", func(t *testing.T) {
		page := &Page{ID: "wp-3f9a0c1d2e4b", Title: "2026-11-01", Body: "x"}
		got, err := Parse(testScope(), "notes/a", Render(page), testModTime())
		require.NoError(t, err)
		assert.Equal(t, "2026-11-01", got.Title)
	})
	t.Run("round-trips special floats", func(t *testing.T) {
		page := &Page{ID: "wp-3f9a0c1d2e4b", Extra: map[string]any{"inf": math.Inf(1), "neg": math.Inf(-1), "zero": 0.0}}
		got, err := Parse(testScope(), "notes/a", Render(page), testModTime())
		require.NoError(t, err)
		assert.Equal(t, page.Extra, got.Extra)
	})
	t.Run("writes timestamps in UTC whatever zone they were set in", func(t *testing.T) {
		zone := time.FixedZone("UTC+2", 2*60*60)
		page := &Page{
			ID:        "wp-3f9a0c1d2e4b",
			Title:     "Deploy runbook",
			CreatedAt: time.Date(2026, 11, 30, 14, 0, 0, 0, zone),
			UpdatedAt: time.Date(2026, 11, 30, 14, 0, 0, 0, zone),
			Body:      "# Deploy runbook\n",
		}
		got := string(Render(page))
		assert.Contains(t, got, "created_at: 2026-11-30T12:00:00Z\n")
		assert.Contains(t, got, "updated_at: 2026-11-30T12:00:00Z\n")
	})
	t.Run("panics on an extra value of another type", func(t *testing.T) {
		page := &Page{Extra: map[string]any{"n": 1}}
		assert.Panics(t, func() { Render(page) })
	})
	t.Run("never writes the stale mark into the file", func(t *testing.T) {
		page := &Page{ID: "wp-3f9a0c1d2e4b", Title: "Deploy runbook", Body: "# Deploy runbook\n"}
		fresh := Render(page)
		page.Stale = true
		assert.Equal(t, string(fresh), string(Render(page)))
	})
}

func TestETag(t *testing.T) {
	t.Run("is sha256 and the hex digest", func(t *testing.T) {
		assert.Equal(t, "sha256:ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad", ETag([]byte("abc")))
	})
	t.Run("changes with the bytes", func(t *testing.T) {
		assert.NotEqual(t, ETag([]byte("abc")), ETag([]byte("abd")))
	})
}
