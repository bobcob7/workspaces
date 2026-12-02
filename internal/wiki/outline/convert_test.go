package outline

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/wiki"
)

const gitWorkflowBody = "# Git workflow\n\n" +
	"See [Testing](/doc/testing-AbCdEf1234) and [Go](https://outline.example/doc/Go-Standards-Zz99Yy88Xx#rules).\n\n" +
	"Dup: [Git](/doc/git-workflow-Qq11Ww22Ee) and [Gone](/doc/missing-Mm00Nn11Oo).\n\n" +
	"Thanks @[Dana Ruiz](mention://user/u1).\n\n" +
	"![pic](/api/attachments.redirect?id=att1)\n"

// standardEntries is an export with a nested collection, links, a mention, an
// attachment, a duplicate title and a leading title line.
func standardEntries() []testEntry {
	return []testEntry{
		{name: "Handbook/Procedures/Git workflow.md", body: gitWorkflowBody},
		{name: "Handbook/Procedures/Testing.md", body: "Testing body.\n"},
		{name: "Handbook/Procedures/Go standards.md", body: "Go body.\n"},
		{name: "Notes/Git workflow.md", body: "First.\n"},
		{name: "Notes/Git Workflow.md", body: "Second.\n"},
		{name: "Leading.md", body: "# Leading\n\nBody.\n"},
		{name: "uploads/x.png", body: "png"},
	}
}

// convertEntries converts the zip export made of entries, under lim, with opts.
func convertEntries(t *testing.T, lim limits, opts Options, entries ...testEntry) (*Plan, error) {
	t.Helper()
	file := writeTestZip(t, entries...)
	src, err := openSource(file, lim)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, src.Close()) })
	return convert(src, opts, lim)
}

// pageByPath is the page at path in plan, failing the test when there is none.
func pageByPath(t *testing.T, plan *Plan, path string) Page {
	t.Helper()
	for _, p := range plan.Pages {
		if p.Path == path {
			return p
		}
	}
	require.FailNow(t, "no page at "+path)
	return Page{}
}

// pagePaths is the path of every page in plan.
func pagePaths(plan *Plan) []string {
	paths := make([]string, 0, len(plan.Pages))
	for _, p := range plan.Pages {
		paths = append(paths, p.Path)
	}
	return paths
}

// skipReasons maps each skipped source to its reason.
func skipReasons(plan *Plan) map[string]string {
	reasons := make(map[string]string, len(plan.Skipped))
	for _, s := range plan.Skipped {
		reasons[s.Source] = s.Reason
	}
	return reasons
}

func TestConvert(t *testing.T) {
	t.Parallel()
	t.Run("imports Markdown pages at their slugged paths", func(t *testing.T) {
		t.Parallel()
		plan, err := convertEntries(t, defaultLimits(), Options{}, standardEntries()...)
		require.NoError(t, err)
		assert.ElementsMatch(t, []string{
			"handbook/procedures/git-workflow",
			"handbook/procedures/testing",
			"handbook/procedures/go-standards",
			"notes/git-workflow",
			"notes/git-workflow-2",
			"leading",
		}, pagePaths(plan))
		assert.Equal(t, []string{outlineTag}, pageByPath(t, plan, "leading").Tags)
		assert.Equal(t, "handbook/procedures/git-workflow", pageByPath(t, plan, "handbook/procedures/git-workflow").Path)
	})
	t.Run("applies --prefix to every page path", func(t *testing.T) {
		t.Parallel()
		plan, err := convertEntries(t, defaultLimits(), Options{Prefix: "imported"}, standardEntries()...)
		require.NoError(t, err)
		assert.Contains(t, pagePaths(plan), "imported/handbook/procedures/testing")
	})
	t.Run("refuses an invalid --prefix", func(t *testing.T) {
		t.Parallel()
		_, err := convertEntries(t, defaultLimits(), Options{Prefix: "../x"}, standardEntries()...)
		assert.ErrorIs(t, err, wiki.ErrInvalid)
	})
	t.Run("removes a leading title line from the body", func(t *testing.T) {
		t.Parallel()
		plan, err := convertEntries(t, defaultLimits(), Options{}, standardEntries()...)
		require.NoError(t, err)
		assert.Equal(t, "Body.\n", pageByPath(t, plan, "leading").Body)
	})
	t.Run("rewrites document links to wiki links, keeping fragments", func(t *testing.T) {
		t.Parallel()
		plan, err := convertEntries(t, defaultLimits(), Options{}, standardEntries()...)
		require.NoError(t, err)
		body := pageByPath(t, plan, "handbook/procedures/git-workflow").Body
		assert.Contains(t, body, "See [[handbook/procedures/testing|Testing]] and [[handbook/procedures/go-standards#rules|Go]].")
		assert.Equal(t, 2, plan.Rewritten)
	})
	t.Run("rewrites mentions to plain names", func(t *testing.T) {
		t.Parallel()
		plan, err := convertEntries(t, defaultLimits(), Options{}, standardEntries()...)
		require.NoError(t, err)
		assert.Contains(t, pageByPath(t, plan, "handbook/procedures/git-workflow").Body, "Thanks @Dana Ruiz.")
	})
	t.Run("leaves an ambiguous slug unresolved and reports it", func(t *testing.T) {
		t.Parallel()
		plan, err := convertEntries(t, defaultLimits(), Options{}, standardEntries()...)
		require.NoError(t, err)
		assert.Contains(t, pageByPath(t, plan, "handbook/procedures/git-workflow").Body, "[Git](/doc/git-workflow-Qq11Ww22Ee)")
		assert.Contains(t, plan.Unresolved, Unresolved{Source: "Handbook/Procedures/Git workflow.md", Text: "[Git](/doc/git-workflow-Qq11Ww22Ee)"})
		assert.Contains(t, plan.Unresolved, Unresolved{Source: "Handbook/Procedures/Git workflow.md", Text: "[Gone](/doc/missing-Mm00Nn11Oo)"})
	})
	t.Run("warns about attachment links and keeps them", func(t *testing.T) {
		t.Parallel()
		plan, err := convertEntries(t, defaultLimits(), Options{}, standardEntries()...)
		require.NoError(t, err)
		assert.Contains(t, pageByPath(t, plan, "handbook/procedures/git-workflow").Body, "(/api/attachments.redirect?id=att1)")
		assert.Contains(t, plan.Warnings, "attachment link kept in Handbook/Procedures/Git workflow.md: /api/attachments.redirect?id=att1")
	})
	t.Run("suffixes duplicate paths with -2", func(t *testing.T) {
		t.Parallel()
		plan, err := convertEntries(t, defaultLimits(), Options{}, standardEntries()...)
		require.NoError(t, err)
		assert.Equal(t, "Second.\n", pageByPath(t, plan, "notes/git-workflow-2").Body)
	})
	t.Run("skips entries that are not Markdown", func(t *testing.T) {
		t.Parallel()
		plan, err := convertEntries(t, defaultLimits(), Options{}, standardEntries()...)
		require.NoError(t, err)
		assert.Equal(t, "not_markdown", skipReasons(plan)["uploads/x.png"])
	})
	t.Run("uses the --map urlId exactly and records outline_id", func(t *testing.T) {
		t.Parallel()
		mapped := map[string]MapEntry{
			"Qq11Ww22Ee": {ID: "doc-2", URLID: "Qq11Ww22Ee", Title: "Git Workflow"},
		}
		plan, err := convertEntries(t, defaultLimits(), Options{Map: mapped}, standardEntries()...)
		require.NoError(t, err)
		body := pageByPath(t, plan, "handbook/procedures/git-workflow").Body
		assert.Contains(t, body, "[[notes/git-workflow-2|Git]]")
		assert.NotContains(t, body, "[[notes/git-workflow|Git]]")
		assert.Equal(t, "doc-2", pageByPath(t, plan, "notes/git-workflow-2").Extra["outline_id"])
		assert.Equal(t, "Handbook/Procedures/Testing.md", pageByPath(t, plan, "handbook/procedures/testing").Extra["outline_path"])
	})
	t.Run("falls back to the slug for a urlId that --map lacks", func(t *testing.T) {
		t.Parallel()
		mapped := map[string]MapEntry{"Zz00Zz00Zz": {ID: "doc-9", URLID: "Zz00Zz00Zz", Title: "Other"}}
		plan, err := convertEntries(t, defaultLimits(), Options{Map: mapped}, standardEntries()...)
		require.NoError(t, err)
		assert.Contains(t, pageByPath(t, plan, "handbook/procedures/git-workflow").Body, "[[handbook/procedures/testing|Testing]]")
		assert.NotContains(t, pageByPath(t, plan, "handbook/procedures/testing").Extra, "outline_id")
	})
	t.Run("matches slugs case-insensitively", func(t *testing.T) {
		t.Parallel()
		plan, err := convertEntries(t, defaultLimits(), Options{}, standardEntries()...)
		require.NoError(t, err)
		assert.Contains(t, pageByPath(t, plan, "handbook/procedures/git-workflow").Body, "[[handbook/procedures/go-standards#rules|Go]]")
	})
	t.Run("keeps eight path segments and joins the rest with -", func(t *testing.T) {
		t.Parallel()
		plan, err := convertEntries(t, defaultLimits(), Options{}, testEntry{name: "a/b/c/d/e/f/g/h/i.md", body: "deep\n"})
		require.NoError(t, err)
		assert.Equal(t, []string{"a/b/c/d/e/f/g/h-i"}, pagePaths(plan))
		assert.Contains(t, plan.Warnings, "path too deep, joined: a/b/c/d/e/f/g/h/i.md")
	})
}

func TestConvert_hostileEntries(t *testing.T) {
	t.Parallel()
	t.Run("skips entries whose names leave the export", func(t *testing.T) {
		t.Parallel()
		plan, err := convertEntries(t, defaultLimits(), Options{},
			testEntry{name: "../evil.md", body: "x\n"},
			testEntry{name: "/abs.md", body: "x\n"},
			testEntry{name: `a\b.md`, body: "x\n"},
			testEntry{name: "C:x.md", body: "x\n"},
			testEntry{name: "ok.md", body: "fine\n"},
		)
		require.NoError(t, err)
		reasons := skipReasons(plan)
		assert.Equal(t, "unsafe_path", reasons["../evil.md"])
		assert.Equal(t, "unsafe_path", reasons["/abs.md"])
		assert.Equal(t, "unsafe_path", reasons[`a\b.md`])
		assert.Equal(t, "unsafe_path", reasons["C:x.md"])
		assert.Equal(t, []string{"ok"}, pagePaths(plan))
	})
	t.Run("skips symlink entries without following them", func(t *testing.T) {
		t.Parallel()
		plan, err := convertEntries(t, defaultLimits(), Options{},
			testEntry{name: "Real.md", body: "real\n"},
			testEntry{name: "link.md", body: "Real.md", mode: fs.ModeSymlink | 0o777},
		)
		require.NoError(t, err)
		assert.Equal(t, "symlink", skipReasons(plan)["link.md"])
		assert.Equal(t, []string{"real"}, pagePaths(plan))
	})
	t.Run("skips a symlink in an unpacked export", func(t *testing.T) {
		t.Parallel()
		dir := writeTestDir(t, map[string]string{"Real.md": "real\n"})
		require.NoError(t, os.Symlink(dir+"/Real.md", dir+"/link.md"))
		src, err := openSource(dir, defaultLimits())
		require.NoError(t, err)
		t.Cleanup(func() { assert.NoError(t, src.Close()) })
		plan, err := convert(src, Options{}, defaultLimits())
		require.NoError(t, err)
		assert.Equal(t, "symlink", skipReasons(plan)["link.md"])
	})
	t.Run("skips an entry over the per-entry size limit", func(t *testing.T) {
		t.Parallel()
		lim := defaultLimits()
		lim.entryBytes = 10
		plan, err := convertEntries(t, lim, Options{},
			testEntry{name: "exact.md", body: strings.Repeat("a", 10)},
			testEntry{name: "over.md", body: strings.Repeat("a", 11)},
		)
		require.NoError(t, err)
		assert.Equal(t, "too_large", skipReasons(plan)["over.md"])
		assert.Equal(t, []string{"exact"}, pagePaths(plan))
	})
	t.Run("skips a one-MiB-plus-one entry under the default limit", func(t *testing.T) {
		t.Parallel()
		plan, err := convertEntries(t, defaultLimits(), Options{},
			testEntry{name: "big.md", body: strings.Repeat("a", 1<<20+1)},
		)
		require.NoError(t, err)
		assert.Equal(t, "too_large", skipReasons(plan)["big.md"])
		assert.Empty(t, plan.Pages)
	})
	t.Run("stops at the total size limit with a warning", func(t *testing.T) {
		t.Parallel()
		lim := defaultLimits()
		lim.totalBytes = 15
		plan, err := convertEntries(t, lim, Options{},
			testEntry{name: "a.md", body: strings.Repeat("a", 10)},
			testEntry{name: "b.md", body: strings.Repeat("b", 10)},
			testEntry{name: "c.md", body: "c"},
		)
		require.NoError(t, err)
		assert.Equal(t, []string{"a"}, pagePaths(plan))
		require.Len(t, plan.Warnings, 1)
		assert.Contains(t, plan.Warnings[0], "stopped before b.md")
	})
	t.Run("skips a page that is not UTF-8 or has no title", func(t *testing.T) {
		t.Parallel()
		plan, err := convertEntries(t, defaultLimits(), Options{},
			testEntry{name: "bad.md", body: "\xff\xfe"},
			testEntry{name: "Docs/.md", body: "untitled\n"},
		)
		require.NoError(t, err)
		reasons := skipReasons(plan)
		assert.Equal(t, "invalid_text", reasons["bad.md"])
		assert.Equal(t, "invalid_title", reasons["Docs/.md"])
	})
	t.Run("skips an entry whose declared size is over the limit without reading it", func(t *testing.T) {
		lim := defaultLimits()
		lim.entryBytes = 10
		reader := &countingReader{remaining: 5}
		src := fakeSource{entries: []Entry{fakeEntry("lie.md", 11, reader)}}
		plan, err := convert(src, Options{}, lim)
		require.NoError(t, err)
		assert.Equal(t, "too_large", skipReasons(plan)["lie.md"])
		assert.Zero(t, reader.read)
	})
	t.Run("stops reading an entry at the limit when its declared size is small", func(t *testing.T) {
		lim := defaultLimits()
		lim.entryBytes = 10
		reader := &countingReader{remaining: 100 * 10}
		src := fakeSource{entries: []Entry{fakeEntry("lie.md", 1, reader)}}
		plan, err := convert(src, Options{}, lim)
		require.NoError(t, err)
		assert.Equal(t, "too_large", skipReasons(plan)["lie.md"])
		assert.LessOrEqual(t, reader.read, int(lim.entryBytes)+1)
	})
}

// fakeSource is an export whose entries are given directly.
type fakeSource struct {
	entries []Entry
}

// Entries lists the entries of the fake export.
func (s fakeSource) Entries() ([]Entry, error) {
	return s.entries, nil
}

// Close does nothing: a fake export holds no file.
func (fakeSource) Close() error {
	return nil
}

// fakeEntry is a regular file named name, declared size bytes, read from r.
func fakeEntry(name string, size int64, r io.Reader) Entry {
	return Entry{
		Name: name,
		Kind: KindFile,
		Size: size,
		open: func() (io.ReadCloser, error) { return io.NopCloser(r), nil },
	}
}

// countingReader yields remaining bytes of 'a' and counts what it yields.
type countingReader struct {
	remaining int
	read      int
}

// Read yields 'a' bytes until remaining runs out.
func (r *countingReader) Read(p []byte) (int, error) {
	if r.remaining == 0 {
		return 0, io.EOF
	}
	n := min(len(p), r.remaining)
	for i := range n {
		p[i] = 'a'
	}
	r.remaining -= n
	r.read += n
	return n, nil
}

// mapJSON is a --map document with n entries, each with its own urlId.
func mapJSON(n int) []byte {
	var b strings.Builder
	b.WriteString("[")
	for i := range n {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `{"id":"doc-%d","urlId":"u%d","title":"Doc %d"}`, i, i, i)
	}
	b.WriteString("]")
	return []byte(b.String())
}

func TestParseMap(t *testing.T) {
	t.Run("keys each document by its urlId", func(t *testing.T) {
		mapped, err := ParseMap([]byte(`[{"id":"doc-1","urlId":"AbCdEf1234","title":"Alpha"}]`))
		require.NoError(t, err)
		assert.Equal(t, MapEntry{ID: "doc-1", URLID: "AbCdEf1234", Title: "Alpha"}, mapped["AbCdEf1234"])
	})
	t.Run("accepts a map of exactly MaxMapBytes", func(t *testing.T) {
		data := "[" + strings.Repeat(" ", MaxMapBytes-2) + "]"
		require.Len(t, data, MaxMapBytes)
		mapped, err := ParseMap([]byte(data))
		require.NoError(t, err)
		assert.Empty(t, mapped)
	})
	t.Run("refuses a map one byte over MaxMapBytes", func(t *testing.T) {
		data := "[" + strings.Repeat(" ", MaxMapBytes-1) + "]"
		require.Len(t, data, MaxMapBytes+1)
		_, err := ParseMap([]byte(data))
		assert.ErrorContains(t, err, "is over")
	})
	t.Run("accepts exactly maxMapEntries entries", func(t *testing.T) {
		mapped, err := ParseMap(mapJSON(maxMapEntries))
		require.NoError(t, err)
		assert.Len(t, mapped, maxMapEntries)
	})
	t.Run("refuses one entry more than maxMapEntries", func(t *testing.T) {
		_, err := ParseMap(mapJSON(maxMapEntries + 1))
		assert.ErrorContains(t, err, "more than")
	})
}
