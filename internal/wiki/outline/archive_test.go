package outline

import (
	"archive/zip"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/wiki"
)

// testEntry is one entry written by writeTestZip: its name, body and mode.
type testEntry struct {
	name string
	body string
	mode fs.FileMode
}

// writeTestZip writes entries to a new .zip file and returns its path.
func writeTestZip(t *testing.T, entries ...testEntry) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "export.zip")
	f, err := os.Create(file)
	require.NoError(t, err)
	zw := zip.NewWriter(f)
	for _, e := range entries {
		h := &zip.FileHeader{Name: e.name, Method: zip.Deflate}
		h.SetMode(e.mode)
		w, err := zw.CreateHeader(h)
		require.NoError(t, err)
		_, err = io.WriteString(w, e.body)
		require.NoError(t, err)
	}
	require.NoError(t, zw.Close())
	require.NoError(t, f.Close())
	return file
}

// writeTestDir writes files, name to body, under a new directory and returns it.
func writeTestDir(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		full := filepath.Join(dir, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
		require.NoError(t, os.WriteFile(full, []byte(body), 0o644))
	}
	return dir
}

// entryKinds maps each entry name to its kind.
func entryKinds(entries []Entry) map[string]EntryKind {
	kinds := make(map[string]EntryKind, len(entries))
	for _, e := range entries {
		kinds[e.Name] = e.Kind
	}
	return kinds
}

func TestOpenSource(t *testing.T) {
	t.Parallel()
	t.Run("lists a zip's entries with their kinds and sizes", func(t *testing.T) {
		t.Parallel()
		file := writeTestZip(t,
			testEntry{name: "Docs/", mode: fs.ModeDir | 0o755},
			testEntry{name: "Docs/Page.md", body: "hello"},
			testEntry{name: "Docs/link.md", body: "Page.md", mode: fs.ModeSymlink | 0o777},
		)
		src, err := OpenSource(file)
		require.NoError(t, err)
		t.Cleanup(func() { assert.NoError(t, src.Close()) })
		entries, err := src.Entries()
		require.NoError(t, err)
		assert.Equal(t, map[string]EntryKind{"Docs/": KindDir, "Docs/Page.md": KindFile, "Docs/link.md": KindSymlink}, entryKinds(entries))
		assert.Equal(t, int64(len("hello")), entries[1].Size)
	})
	t.Run("lists an unpacked directory and reads its files", func(t *testing.T) {
		t.Parallel()
		dir := writeTestDir(t, map[string]string{"Docs/Page.md": "hello"})
		src, err := OpenSource(dir)
		require.NoError(t, err)
		t.Cleanup(func() { assert.NoError(t, src.Close()) })
		entries, err := src.Entries()
		require.NoError(t, err)
		assert.Equal(t, map[string]EntryKind{"Docs": KindDir, "Docs/Page.md": KindFile}, entryKinds(entries))
		data, _, err := readEntry(entries[len(entries)-1], 100)
		require.NoError(t, err)
		assert.Equal(t, "hello", string(data))
	})
	t.Run("lists a symlink in an unpacked directory without following it", func(t *testing.T) {
		t.Parallel()
		dir := writeTestDir(t, map[string]string{"Docs/Page.md": "hello"})
		require.NoError(t, os.Symlink(filepath.Join(dir, "Docs"), filepath.Join(dir, "Again")))
		src, err := OpenSource(dir)
		require.NoError(t, err)
		t.Cleanup(func() { assert.NoError(t, src.Close()) })
		entries, err := src.Entries()
		require.NoError(t, err)
		assert.Equal(t, KindSymlink, entryKinds(entries)["Again"])
		assert.NotContains(t, entryKinds(entries), "Again/Page.md")
	})
	t.Run("refuses an archive over the size limit", func(t *testing.T) {
		t.Parallel()
		file := writeTestZip(t, testEntry{name: "a.md", body: "hello"})
		lim := defaultLimits()
		lim.archiveBytes = 1
		_, err := openSource(file, lim)
		assert.ErrorIs(t, err, wiki.ErrInvalid)
	})
	t.Run("refuses a zip with more entries than the limit", func(t *testing.T) {
		t.Parallel()
		file := writeTestZip(t, testEntry{name: "a.md", body: "x"}, testEntry{name: "b.md", body: "y"})
		lim := defaultLimits()
		lim.entries = 1
		src, err := openSource(file, lim)
		require.NoError(t, err)
		t.Cleanup(func() { assert.NoError(t, src.Close()) })
		_, err = src.Entries()
		assert.ErrorIs(t, err, wiki.ErrInvalid)
	})
	t.Run("refuses a directory with more entries than the limit", func(t *testing.T) {
		t.Parallel()
		dir := writeTestDir(t, map[string]string{"a.md": "x", "b.md": "y"})
		lim := defaultLimits()
		lim.entries = 1
		src, err := openSource(dir, lim)
		require.NoError(t, err)
		t.Cleanup(func() { assert.NoError(t, src.Close()) })
		_, err = src.Entries()
		assert.ErrorIs(t, err, wiki.ErrInvalid)
	})
	t.Run("refuses a file that is not a zip", func(t *testing.T) {
		t.Parallel()
		file := filepath.Join(t.TempDir(), "export.zip")
		require.NoError(t, os.WriteFile(file, []byte("not a zip"), 0o644))
		_, err := OpenSource(file)
		assert.ErrorIs(t, err, wiki.ErrInvalid)
	})
	t.Run("refuses a path that does not exist", func(t *testing.T) {
		t.Parallel()
		_, err := OpenSource(filepath.Join(t.TempDir(), "missing"))
		assert.ErrorIs(t, err, wiki.ErrInvalid)
	})
}

func TestSafeEntryName(t *testing.T) {
	t.Parallel()
	cases := map[string]bool{
		"Docs/Page.md":    true,
		"Docs/":           true,
		"../evil.md":      false,
		"Docs/../evil.md": false,
		"/abs.md":         false,
		`a\b.md`:          false,
		"C:x.md":          false,
		"a/./b.md":        false,
		"a/./b":           false,
		"a//b.md":         false,
		"a//b":            false,
		"./a.md":          false,
		"a/b.md\x00":      false,
		"":                false,
	}
	for name, want := range cases {
		assert.Equal(t, want, safeEntryName(name), name)
	}
}
