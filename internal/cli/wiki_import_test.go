package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/wiki/outline"
)

// writeImportExport writes files, name to body, under a new export directory and returns it.
func writeImportExport(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		full := filepath.Join(dir, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
		require.NoError(t, os.WriteFile(full, []byte(body), 0o644))
	}
	return dir
}

// outlineExportFiles is a small export: two linked pages in a folder.
func outlineExportFiles() map[string]string {
	return map[string]string{
		"Handbook/Procedures/Git workflow.md": "# Git workflow\n\nSee [Testing](/doc/testing-AbCdEf1234).\n",
		"Handbook/Procedures/Testing.md":      "Testing body.\n",
	}
}

// tooManyMapEntries is one past the outline package's entry limit for --map.
const tooManyMapEntries = 100001

// mapEntriesJSON is a --map document with n documents, each with its own urlId.
func mapEntriesJSON(n int) []byte {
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

// importOutlineArgs are the import-outline arguments for the export at dir.
func importOutlineArgs(dir string, extra ...string) []string {
	return append([]string{"import-outline", dir}, extra...)
}

func TestApp_machineWikiImportOutline(t *testing.T) {
	t.Run("imports an export into a scope, rewriting its links", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		export := writeImportExport(t, outlineExportFiles())
		code, out := runMachineWiki(t, e, importOutlineArgs(export, "--scope", "local")...)
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, false, out["dry_run"])
		assert.InDelta(t, 1, jsonObject(t, out["links"])["rewritten"], 0)
		assert.Empty(t, jsonArray(t, jsonObject(t, out["links"])["unresolved"]))
		assert.Equal(t, "Handbook/Procedures/Testing.md", importedSource(t, out, "handbook/procedures/testing"))
		assert.Equal(t, "See [[handbook/procedures/testing|Testing]].\n", wikiBodyOf(t, e, "@wiki:local/handbook/procedures/git-workflow"))
	})
	t.Run("--dry-run lists the pages and writes nothing", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		export := writeImportExport(t, outlineExportFiles())
		code, out := runMachineWiki(t, e, importOutlineArgs(export, "--scope", "local", "--dry-run")...)
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, true, out["dry_run"])
		assert.Len(t, jsonArray(t, out["imported"]), 2)
		assert.Nil(t, jsonObject(t, jsonArray(t, out["imported"])[0])["page"])
		code, out = runMachineWiki(t, e, importOutlineArgs(export, "--scope", "local")...)
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Empty(t, jsonArray(t, out["skipped"]))
	})
	t.Run("skips a page whose path is taken as exists", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		export := writeImportExport(t, map[string]string{"Runbooks/Deploy.md": "Again.\n"})
		code, out := runMachineWiki(t, e, importOutlineArgs(export, "--scope", "local")...)
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Empty(t, jsonArray(t, out["imported"]))
		require.Len(t, jsonArray(t, out["skipped"]), 1)
		assert.Equal(t, "exists", jsonString(t, jsonObject(t, jsonArray(t, out["skipped"])[0])["reason"]))
	})
	t.Run("--prefix puts every page under the path", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		export := writeImportExport(t, outlineExportFiles())
		code, out := runMachineWiki(t, e, importOutlineArgs(export, "--scope", "local", "--prefix", "imported")...)
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, "imported/handbook/procedures/testing", importedPath(t, out, "Handbook/Procedures/Testing.md"))
	})
	t.Run("--map resolves a link by its urlId", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		export := writeImportExport(t, map[string]string{
			"Notes/Alpha.md": "Link [Beta](/doc/beta-AbCdEf1234).\n",
			"Notes/Gamma.md": "Gamma.\n",
			"Notes/Beta.md":  "Beta.\n",
		})
		mapFile := filepath.Join(t.TempDir(), "documents.json")
		require.NoError(t, os.WriteFile(mapFile, []byte(`[{"id":"doc-beta","urlId":"AbCdEf1234","title":"Gamma"}]`), 0o644))
		code, _ := runMachineWiki(t, e, importOutlineArgs(export, "--scope", "local", "--map", mapFile)...)
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, "Link [[notes/gamma|Beta]].\n", wikiBodyOf(t, e, "@wiki:local/notes/alpha"))
	})
	t.Run("a missing --scope is a usage error, exit 2", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		export := writeImportExport(t, outlineExportFiles())
		assert.Equal(t, exitUsage, runMachine(t, e, append([]string{"machine", "wiki"}, importOutlineArgs(export)...)...))
		assert.Equal(t, string(codeUsage), errorCodeOf(t, e.stderr))
	})
	t.Run("a --map that is not JSON is a usage error, exit 2", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		export := writeImportExport(t, outlineExportFiles())
		mapFile := filepath.Join(t.TempDir(), "documents.json")
		require.NoError(t, os.WriteFile(mapFile, []byte("{"), 0o644))
		assert.Equal(t, exitUsage, runMachine(t, e, append([]string{"machine", "wiki"}, importOutlineArgs(export, "--scope", "local", "--map", mapFile)...)...))
		assert.Equal(t, string(codeUsage), errorCodeOf(t, e.stderr))
	})
	t.Run("a --map one byte over MaxMapBytes is a usage error, exit 2", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		export := writeImportExport(t, outlineExportFiles())
		mapFile := filepath.Join(t.TempDir(), "documents.json")
		data := "[" + strings.Repeat(" ", outline.MaxMapBytes-1) + "]"
		require.NoError(t, os.WriteFile(mapFile, []byte(data), 0o644))
		assert.Equal(t, exitUsage, runMachine(t, e, append([]string{"machine", "wiki"}, importOutlineArgs(export, "--scope", "local", "--map", mapFile)...)...))
		assert.Equal(t, string(codeUsage), errorCodeOf(t, e.stderr))
	})
	t.Run("a --map with one entry more than the outline limit is a usage error, exit 2", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		export := writeImportExport(t, outlineExportFiles())
		mapFile := filepath.Join(t.TempDir(), "documents.json")
		require.NoError(t, os.WriteFile(mapFile, mapEntriesJSON(tooManyMapEntries), 0o644))
		assert.Equal(t, exitUsage, runMachine(t, e, append([]string{"machine", "wiki"}, importOutlineArgs(export, "--scope", "local", "--map", mapFile)...)...))
		assert.Equal(t, string(codeUsage), errorCodeOf(t, e.stderr))
	})
	t.Run("an export that is not a zip or directory is wiki_invalid, exit 2", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		file := filepath.Join(t.TempDir(), "export.zip")
		require.NoError(t, os.WriteFile(file, []byte("not a zip"), 0o644))
		assert.Equal(t, exitUsage, runMachine(t, e, append([]string{"machine", "wiki"}, importOutlineArgs(file, "--scope", "local")...)...))
		assert.Equal(t, string(codeWikiInvalid), errorCodeOf(t, e.stderr))
	})
	t.Run("--scope another project is wiki_forbidden, exit 4", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		export := writeImportExport(t, outlineExportFiles())
		assert.Equal(t, exitRefused, runMachine(t, e, append([]string{"machine", "wiki"}, importOutlineArgs(export, "--scope", "project:other")...)...))
		assert.Equal(t, string(codeWikiForbidden), errorCodeOf(t, e.stderr))
	})
}

func TestApp_wikiPersonImportOutline(t *testing.T) {
	t.Run("a person imports an export into a scope", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		export := writeImportExport(t, outlineExportFiles())
		code, out := runWikiJSON(t, e, importOutlineArgs(export, "--scope", "local")...)
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Len(t, jsonArray(t, out["imported"]), 2)
		assert.Equal(t, "See [[handbook/procedures/testing|Testing]].\n", wikiBodyOf(t, e, "@wiki:local/handbook/procedures/git-workflow"))
	})
}

// importedSource is the source of the imported entry at path in out.
func importedSource(t *testing.T, out map[string]any, path string) string {
	t.Helper()
	for _, item := range jsonArray(t, out["imported"]) {
		obj := jsonObject(t, item)
		if jsonString(t, obj["path"]) == path {
			return jsonString(t, obj["source"])
		}
	}
	require.FailNow(t, "no imported page at "+path)
	return ""
}

// importedPath is the path of the imported entry whose source is source in out.
func importedPath(t *testing.T, out map[string]any, source string) string {
	t.Helper()
	for _, item := range jsonArray(t, out["imported"]) {
		obj := jsonObject(t, item)
		if jsonString(t, obj["source"]) == source {
			return jsonString(t, obj["path"])
		}
	}
	require.FailNow(t, "no imported page from "+source)
	return ""
}
