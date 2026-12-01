package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/wiki"
	"github.com/bobcob7/workspaces/internal/wiki/hub"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// pageMarkdown is a page file with front matter, for create and update.
func pageMarkdown(title, body string) string {
	return "---\ntitle: " + title + "\n---\n" + body
}

// wikiPageField is a field of the page in out, as a string.
func wikiPageField(t *testing.T, out map[string]any, field string) string {
	t.Helper()
	return jsonString(t, jsonObject(t, out["page"])[field])
}

// wikiBodyOf is the body of the page ref, read through ws machine wiki get.
func wikiBodyOf(t *testing.T, e *mockedApp, ref string) string {
	t.Helper()
	code, out := runMachineWiki(t, e, "get", ref, "--body")
	require.Equal(t, exitOK, code, e.stderr.String())
	return jsonString(t, jsonObject(t, out["page"])["body"])
}

func TestApp_machineWikiCreate(t *testing.T) {
	t.Run("creates a local page from a file and reports it", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		e.app.stdin = strings.NewReader(pageMarkdown("New", "Read [[runbooks/rollback]].\n"))
		code, out := runMachineWiki(t, e, "create", "runbooks/new", "-")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, true, out["created"])
		assert.Equal(t, "@wiki:local/runbooks/new", wikiPageField(t, out, "ref"))
		assert.Equal(t, "New", wikiPageField(t, out, "title"))
		assert.Nil(t, jsonObject(t, out["page"])["body"], "the body is null in the output")
		assert.Equal(t, "Read [[runbooks/rollback]].\n", wikiBodyOf(t, e, "@wiki:local/runbooks/new"))
	})
	t.Run("defaults to the agent's project when it has one", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		tagPlanProject(t, e)
		e.app.stdin = strings.NewReader("Hosts, again.\n")
		code, out := runMachineWiki(t, e, "create", "infra/again", "-")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, "@wiki:project:infra/infra/again", wikiPageField(t, out, "ref"))
	})
	t.Run("--scope another project is wiki_forbidden, exit 4", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		e.app.stdin = strings.NewReader("x\n")
		assert.Equal(t, exitRefused, runMachine(t, e, "machine", "wiki", "create", "x", "-", "--scope", "project:other"))
		assert.Equal(t, string(codeWikiForbidden), errorCodeOf(t, e.stderr))
	})
	t.Run("a taken path is wiki_exists, exit 4", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		e.app.stdin = strings.NewReader("x\n")
		assert.Equal(t, exitRefused, runMachine(t, e, "machine", "wiki", "create", "runbooks/deploy", "-"))
		assert.Equal(t, string(codeWikiExists), errorCodeOf(t, e.stderr))
	})
	t.Run("an id in the front matter is wiki_invalid, exit 2", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		e.app.stdin = strings.NewReader("---\nid: wp-0123456789ab\n---\nx\n")
		assert.Equal(t, exitUsage, runMachine(t, e, "machine", "wiki", "create", "runbooks/id", "-"))
		assert.Equal(t, string(codeWikiInvalid), errorCodeOf(t, e.stderr))
	})
	t.Run("a file over 1 MiB is wiki_invalid, exit 2", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		e.app.stdin = strings.NewReader(strings.Repeat("a", wiki.MaxPageBytes+1))
		assert.Equal(t, exitUsage, runMachine(t, e, "machine", "wiki", "create", "runbooks/big", "-"))
		assert.Equal(t, string(codeWikiInvalid), errorCodeOf(t, e.stderr))
	})
	t.Run("--title and --tag override the file's", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		e.app.stdin = strings.NewReader(pageMarkdown("File", "x\n"))
		code, out := runMachineWiki(t, e, "create", "runbooks/over", "-", "--title", "Flag", "--tag", "ops", "--tag", "dev")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, "Flag", wikiPageField(t, out, "title"))
		assert.Equal(t, []any{"ops", "dev"}, jsonObject(t, out["page"])["tags"])
	})
	t.Run("reports broken and unresolved links with their lines", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		e.app.stdin = strings.NewReader("One.\n\n[[runbooks/rolback]] and [[wiki:global/go/testing]]\n")
		code, out := runMachineWiki(t, e, "create", "runbooks/links", "-")
		require.Equal(t, exitOK, code, e.stderr.String())
		links := jsonObject(t, out["links"])
		assert.EqualValues(t, 2, links["outgoing"])
		broken := jsonArray(t, links["broken"])
		require.Len(t, broken, 1)
		assert.Equal(t, "[[runbooks/rolback]]", jsonString(t, jsonObject(t, broken[0])["text"]))
		assert.EqualValues(t, 3, jsonObject(t, broken[0])["line"])
		assert.Len(t, jsonArray(t, links["unresolved"]), 1)
	})
	t.Run("a missing file is wiki_invalid", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		assert.Equal(t, exitUsage, runMachine(t, e, "machine", "wiki", "create", "runbooks/none", filepath.Join(dir, "nope.md")))
		assert.Equal(t, string(codeWikiInvalid), errorCodeOf(t, e.stderr))
	})
	t.Run("a bad path is wiki_invalid", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		e.app.stdin = strings.NewReader("x\n")
		assert.Equal(t, exitUsage, runMachine(t, e, "machine", "wiki", "create", "../escape", "-"))
		assert.Equal(t, string(codeWikiInvalid), errorCodeOf(t, e.stderr))
	})
	t.Run("a create with no file argument is usage", func(t *testing.T) {
		e, _ := newWikiAgentApp(t)
		assert.Equal(t, exitUsage, runMachine(t, e, "machine", "wiki", "create", "runbooks/x"))
		assert.Equal(t, string(codeUsage), errorCodeOf(t, e.stderr))
	})
}

func TestApp_machineWikiUpdate(t *testing.T) {
	t.Run("replaces the body and keeps the id, path and tags", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		before := runWikiGet(t, e, "@wiki:local/runbooks/deploy")
		e.app.stdin = strings.NewReader("Run the new deploy.\n")
		code, out := runMachineWiki(t, e, "update", "@wiki:local/runbooks/deploy", "-", "--base-etag", before.etag)
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, before.id, wikiPageField(t, out, "id"))
		assert.Equal(t, "runbooks/deploy", wikiPageField(t, out, "path"))
		assert.Equal(t, []any{"ops"}, jsonObject(t, out["page"])["tags"])
		assert.Equal(t, false, out["created"])
		assert.Equal(t, "Run the new deploy.\n", wikiBodyOf(t, e, "@wiki:local/runbooks/deploy"))
		assert.Equal(t, []any{}, out["warnings"])
	})
	t.Run("a stale --base-etag is wiki_conflict with the current etag, exit 4", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		before := wikiBodyOf(t, e, "@wiki:local/runbooks/deploy")
		e.app.stdin = strings.NewReader("x\n")
		assert.Equal(t, exitRefused, runMachine(t, e, "machine", "wiki", "update", "@wiki:local/runbooks/deploy", "-", "--base-etag", "sha256:stale"))
		assert.Equal(t, string(codeWikiConflict), errorCodeOf(t, e.stderr))
		assert.Equal(t, before, wikiBodyOf(t, e, "@wiki:local/runbooks/deploy"), "a refused write changes nothing")
	})
	t.Run("without --base-etag the write goes ahead with a warning", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		e.app.stdin = strings.NewReader("Blind.\n")
		code, out := runMachineWiki(t, e, "update", "@wiki:local/runbooks/rollback", "-")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Contains(t, jsonStringList(t, out["warnings"]), "no --base-etag: the page was overwritten without a conflict check")
	})
	t.Run("the file's front matter id must be the page's, else wiki_invalid", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		before := runWikiGet(t, e, "@wiki:local/runbooks/rollback")
		other := runWikiGet(t, e, "@wiki:local/runbooks/deploy")
		e.app.stdin = strings.NewReader("---\nid: " + other.id + "\n---\nx\n")
		assert.Equal(t, exitUsage, runMachine(t, e, "machine", "wiki", "update", "@wiki:local/runbooks/rollback", "-", "--base-etag", before.etag))
		assert.Equal(t, string(codeWikiInvalid), errorCodeOf(t, e.stderr))
	})
	t.Run("the page's id in the front matter is accepted", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		before := runWikiGet(t, e, "@wiki:local/runbooks/rollback")
		e.app.stdin = strings.NewReader("---\nid: " + before.id + "\n---\nSame id.\n")
		code, _ := runMachineWiki(t, e, "update", "@wiki:local/runbooks/rollback", "-", "--base-etag", before.etag)
		require.Equal(t, exitOK, code, e.stderr.String())
	})
	t.Run("--keep-tags keeps the page's tags when the file has tags", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		before := runWikiGet(t, e, "@wiki:local/runbooks/deploy")
		e.app.stdin = strings.NewReader("---\ntags: [dev]\n---\nKept.\n")
		code, out := runMachineWiki(t, e, "update", "@wiki:local/runbooks/deploy", "-", "--keep-tags", "--base-etag", before.etag)
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, []any{"ops"}, jsonObject(t, out["page"])["tags"])
	})
	t.Run("--tag replaces the tags and --title the title", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		before := runWikiGet(t, e, "@wiki:local/runbooks/deploy")
		e.app.stdin = strings.NewReader("Body.\n")
		code, out := runMachineWiki(t, e, "update", "@wiki:local/runbooks/deploy", "-", "--base-etag", before.etag, "--tag", "dev", "--title", "Renamed")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, []any{"dev"}, jsonObject(t, out["page"])["tags"])
		assert.Equal(t, "Renamed", wikiPageField(t, out, "title"))
	})
	t.Run("an update of a missing page is wiki_unknown, exit 3", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		e.app.stdin = strings.NewReader("x\n")
		assert.Equal(t, exitNotFound, runMachine(t, e, "machine", "wiki", "update", "@wiki:local/nope", "-"))
		assert.Equal(t, string(codeWikiUnknown), errorCodeOf(t, e.stderr))
	})
}

func TestApp_machineWikiMv(t *testing.T) {
	t.Run("moves the page, keeps its id and rewrites links to the old path", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		before := runWikiGet(t, e, "@wiki:local/runbooks/rollback")
		code, out := runMachineWiki(t, e, "mv", "@wiki:local/runbooks/rollback", "runbooks/rollback-v2", "--base-etag", before.etag)
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, "runbooks/rollback", jsonString(t, out["old_path"]))
		assert.Equal(t, before.id, wikiPageField(t, out, "id"))
		assert.Equal(t, "runbooks/rollback-v2", wikiPageField(t, out, "path"))
		rewritten := wikiRefs(t, jsonArray(t, out["rewritten"]), "")
		assert.Contains(t, rewritten, "@wiki:local/runbooks/deploy")
		assert.Contains(t, wikiBodyOf(t, e, "@wiki:local/runbooks/deploy"), "[[runbooks/rollback-v2]]")
		code, _ = runMachineWiki(t, e, "get", "@wiki:local/runbooks/rollback")
		assert.Equal(t, exitOK, code, "the old path still resolves through the alias")
	})
	t.Run("--no-rewrite leaves links to the old path", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		before := runWikiGet(t, e, "@wiki:local/runbooks/rollback")
		code, out := runMachineWiki(t, e, "mv", "@wiki:local/runbooks/rollback", "runbooks/rollback-v3", "--no-rewrite", "--base-etag", before.etag)
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Empty(t, jsonArray(t, out["rewritten"]))
		assert.Contains(t, wikiBodyOf(t, e, "@wiki:local/runbooks/deploy"), "[[runbooks/rollback]]")
	})
	t.Run("a taken path is wiki_exists, exit 4", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		assert.Equal(t, exitRefused, runMachine(t, e, "machine", "wiki", "mv", "@wiki:local/runbooks/rollback", "runbooks/deploy"))
		assert.Equal(t, string(codeWikiExists), errorCodeOf(t, e.stderr))
	})
	t.Run("a stale --base-etag is wiki_conflict, exit 4", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		assert.Equal(t, exitRefused, runMachine(t, e, "machine", "wiki", "mv", "@wiki:local/runbooks/rollback", "runbooks/moved", "--base-etag", "sha256:stale"))
		assert.Equal(t, string(codeWikiConflict), errorCodeOf(t, e.stderr))
	})
	t.Run("a move without --base-etag warns", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		code, out := runMachineWiki(t, e, "mv", "@wiki:local/runbooks/stale", "runbooks/stale-2")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Contains(t, jsonStringList(t, out["warnings"]), "no --base-etag: the page was moved without a conflict check")
	})
	t.Run("a bad new path is wiki_invalid", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		assert.Equal(t, exitUsage, runMachine(t, e, "machine", "wiki", "mv", "@wiki:local/runbooks/rollback", "a/../b"))
		assert.Equal(t, string(codeWikiInvalid), errorCodeOf(t, e.stderr))
	})
}

func TestApp_machineWikiRm(t *testing.T) {
	t.Run("removes the page to the trash and names the trash file", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		before := runWikiGet(t, e, "@wiki:local/runbooks/rollback")
		code, out := runMachineWiki(t, e, "rm", "@wiki:local/runbooks/rollback", "--base-etag", before.etag)
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, before.id, jsonString(t, jsonObject(t, out["removed"])["id"]))
		assert.NotNil(t, out["trash"])
		code, _ = runMachineWiki(t, e, "get", "@wiki:local/runbooks/rollback")
		assert.Equal(t, exitNotFound, code)
		assert.Equal(t, string(codeWikiUnknown), errorCodeOf(t, e.stderr))
	})
	t.Run("a stale --base-etag is wiki_conflict and the page stays, exit 4", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		assert.Equal(t, exitRefused, runMachine(t, e, "machine", "wiki", "rm", "@wiki:local/runbooks/rollback", "--base-etag", "sha256:stale"))
		assert.Equal(t, string(codeWikiConflict), errorCodeOf(t, e.stderr))
		code, _ := runMachineWiki(t, e, "get", "@wiki:local/runbooks/rollback")
		assert.Equal(t, exitOK, code)
	})
	t.Run("a removal without --base-etag warns", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		code, out := runMachineWiki(t, e, "rm", "@wiki:local/runbooks/stale")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Contains(t, jsonStringList(t, out["warnings"]), "no --base-etag: the page was removed without a conflict check")
	})
}

func TestApp_machineWikiLinks(t *testing.T) {
	t.Run("lists outgoing links with their targets and the backlinks", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		code, out := runMachineWiki(t, e, "links", "@wiki:local/runbooks/deploy")
		require.Equal(t, exitOK, code, e.stderr.String())
		outgoing := jsonArray(t, out["outgoing"])
		require.Len(t, outgoing, 1)
		assert.Equal(t, "ok", jsonString(t, jsonObject(t, outgoing[0])["status"]))
		assert.Equal(t, "@wiki:local/runbooks/rollback", jsonString(t, jsonObject(t, jsonObject(t, outgoing[0])["target"])["ref"]))
		assert.Empty(t, jsonArray(t, out["backlinks"]), "nothing links to deploy")
		code, out = runMachineWiki(t, e, "links", "@wiki:local/runbooks/rollback")
		require.Equal(t, exitOK, code, e.stderr.String())
		backlinks := jsonArray(t, out["backlinks"])
		require.Len(t, backlinks, 1)
		assert.Equal(t, []string{"@wiki:local/runbooks/deploy"}, wikiRefs(t, backlinks, "page"))
	})
	t.Run("a missing page is wiki_unknown, exit 3", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		assert.Equal(t, exitNotFound, runMachine(t, e, "machine", "wiki", "links", "@wiki:local/nope"))
		assert.Equal(t, string(codeWikiUnknown), errorCodeOf(t, e.stderr))
	})
}

func TestApp_machineWikiGraph(t *testing.T) {
	t.Run("shows the nodes and edges of the scopes read", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		code, out := runMachineWiki(t, e, "graph", "--scope", "local")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.NotEmpty(t, jsonArray(t, out["nodes"]))
		assert.NotEmpty(t, jsonArray(t, out["edges"]))
		assert.Equal(t, false, out["truncated"])
	})
	t.Run("--depth outside 1 to 3 is usage", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		assert.Equal(t, exitUsage, runMachine(t, e, "machine", "wiki", "graph", "--depth", "4"))
		assert.Equal(t, string(codeUsage), errorCodeOf(t, e.stderr))
	})
	t.Run("--limit outside 1 to 2000 is usage", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		assert.Equal(t, exitUsage, runMachine(t, e, "machine", "wiki", "graph", "--limit", "2001"))
		assert.Equal(t, string(codeUsage), errorCodeOf(t, e.stderr))
	})
	t.Run("--root limits the graph to the pages around it", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		code, out := runMachineWiki(t, e, "graph", "--root", "@wiki:local/runbooks/deploy", "--depth", "1")
		require.Equal(t, exitOK, code, e.stderr.String())
		paths := graphPaths(t, out)
		assert.Contains(t, paths, "runbooks/deploy")
		assert.Contains(t, paths, "runbooks/rollback")
		assert.NotContains(t, paths, "infra/hosts")
	})
}

func TestApp_machineWikiCheck(t *testing.T) {
	t.Run("reports the broken links of the scopes checked", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		code, out := runMachineWiki(t, e, "check", "--scope", "local")
		require.Equal(t, exitOK, code, e.stderr.String())
		broken := jsonArray(t, out["broken"])
		require.Len(t, broken, 1)
		assert.Equal(t, "[[runbooks/missing]]", jsonString(t, jsonObject(t, broken[0])["text"]))
		assert.Equal(t, "not_found", jsonString(t, jsonObject(t, broken[0])["reason"]))
		assert.Equal(t, []any{}, out["fixed_ids"], "fixed_ids is empty without --fix-ids")
	})
	t.Run("--scope another project is wiki_forbidden, exit 4", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		assert.Equal(t, exitRefused, runMachine(t, e, "machine", "wiki", "check", "--scope", "project:other"))
		assert.Equal(t, string(codeWikiForbidden), errorCodeOf(t, e.stderr))
	})
}

func TestApp_wikiPut(t *testing.T) {
	t.Run("without create_only, a page at the path is updated", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		before := runWikiGet(t, e, "@wiki:local/runbooks/rollback")
		e.app.stdin = strings.NewReader(`{"version":1,"scope":"local","id":null,"path":"runbooks/rollback","title":"Rollback","tags":[],"frontmatter":{},"body":"Upserted.\n","base_etag":null,"create_only":false}`)
		code, out := runWikiPut(t, e)
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, false, out["created"])
		assert.Equal(t, before.id, wikiPageField(t, out, "id"))
		assert.Equal(t, "Upserted.\n", wikiBodyOf(t, e, "@wiki:local/runbooks/rollback"))
	})
	t.Run("creates a page from JSON and updates it by id", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		e.app.stdin = strings.NewReader(`{"version":1,"scope":"local","id":null,"path":"runbooks/json","title":"JSON","tags":["ops"],"frontmatter":{"owner":"ops"},"body":"# JSON\n","base_etag":null,"create_only":true}`)
		code, out := runWikiPut(t, e)
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, true, out["created"])
		id := wikiPageField(t, out, "id")
		e.app.stdin = strings.NewReader(fmt.Sprintf(`{"version":1,"scope":"local","id":%q,"path":"runbooks/json","title":"JSON","tags":["ops"],"frontmatter":{},"body":"Updated.\n","base_etag":null,"create_only":false}`, id))
		code, out = runWikiPut(t, e)
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, false, out["created"])
		assert.Equal(t, id, wikiPageField(t, out, "id"))
		assert.Contains(t, jsonStringList(t, out["warnings"]), "no --base-etag: the page was overwritten without a conflict check")
		assert.Equal(t, "Updated.\n", wikiBodyOf(t, e, "@wiki:local/runbooks/json"))
	})
	t.Run("an id with a different path is wiki_invalid: use mv", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		before := runWikiGet(t, e, "@wiki:local/runbooks/rollback")
		e.app.stdin = strings.NewReader(fmt.Sprintf(`{"version":1,"scope":"local","id":%q,"path":"runbooks/elsewhere","title":"x","tags":[],"frontmatter":{},"body":"x","base_etag":null,"create_only":false}`, before.id))
		assert.Equal(t, exitUsage, runMachineWikiPut(t, e))
		assert.Equal(t, string(codeWikiInvalid), errorCodeOf(t, e.stderr))
	})
	t.Run("create_only on a taken path is wiki_exists, exit 4", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		e.app.stdin = strings.NewReader(`{"version":1,"scope":"local","id":null,"path":"runbooks/deploy","title":"x","tags":[],"frontmatter":{},"body":"x","base_etag":null,"create_only":true}`)
		assert.Equal(t, exitRefused, runMachineWikiPut(t, e))
		assert.Equal(t, string(codeWikiExists), errorCodeOf(t, e.stderr))
	})
	t.Run("a field the input doesn't know is usage", func(t *testing.T) {
		e, _ := newWikiAgentApp(t)
		e.app.stdin = strings.NewReader(`{"version":1,"scope":"local","path":"x","title":"x","bogus":true}`)
		assert.Equal(t, exitUsage, runMachineWikiPut(t, e))
		assert.Equal(t, string(codeUsage), errorCodeOf(t, e.stderr))
	})
	t.Run("JSON over the put limit is usage", func(t *testing.T) {
		e, _ := newWikiAgentApp(t)
		e.app.stdin = strings.NewReader(`{"version":1,"scope":"local","path":"x","title":"` + strings.Repeat("a", wikiPutLimit) + `"}`)
		assert.Equal(t, exitUsage, runMachineWikiPut(t, e))
		assert.Equal(t, string(codeUsage), errorCodeOf(t, e.stderr))
	})
	t.Run("another version is usage", func(t *testing.T) {
		e, _ := newWikiAgentApp(t)
		e.app.stdin = strings.NewReader(`{"version":2,"scope":"local","path":"x","title":"x"}`)
		assert.Equal(t, exitUsage, runMachineWikiPut(t, e))
		assert.Equal(t, string(codeUsage), errorCodeOf(t, e.stderr))
	})
	t.Run("a path other than - is usage", func(t *testing.T) {
		e, _ := newWikiAgentApp(t)
		assert.Equal(t, exitUsage, runMachine(t, e, "--json", "wiki", "put", "file.json"))
		assert.Equal(t, string(codeUsage), errorCodeOf(t, e.stderr))
	})
	t.Run("a stale base_etag by id is wiki_conflict, exit 4, and the page is unchanged", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		before := runWikiGet(t, e, "@wiki:local/runbooks/rollback")
		e.app.stdin = strings.NewReader(fmt.Sprintf(`{"version":1,"scope":"local","id":%q,"path":"runbooks/rollback","title":"x","tags":[],"frontmatter":{},"body":"Stale.\n","base_etag":"sha256:stale","create_only":false}`, before.id))
		assert.Equal(t, exitRefused, runMachineWikiPut(t, e))
		assert.Equal(t, string(codeWikiConflict), errorCodeOf(t, e.stderr))
		assert.Equal(t, "Roll back the deploy.\n", wikiBodyOf(t, e, "@wiki:local/runbooks/rollback"))
	})
	t.Run("a current base_etag by path writes with no warning", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		before := runWikiGet(t, e, "@wiki:local/runbooks/rollback")
		e.app.stdin = strings.NewReader(fmt.Sprintf(`{"version":1,"scope":"local","id":null,"path":"runbooks/rollback","title":"Rollback","tags":[],"frontmatter":{},"body":"Checked.\n","base_etag":%q,"create_only":false}`, before.etag))
		code, out := runWikiPut(t, e)
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, false, out["created"])
		assert.Equal(t, before.id, wikiPageField(t, out, "id"))
		assert.Empty(t, jsonStringList(t, out["warnings"]))
		assert.Equal(t, "Checked.\n", wikiBodyOf(t, e, "@wiki:local/runbooks/rollback"))
	})
	t.Run("a put by path without base_etag warns", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		e.app.stdin = strings.NewReader(`{"version":1,"scope":"local","id":null,"path":"runbooks/rollback","title":"Rollback","tags":[],"frontmatter":{},"body":"Blind.\n","base_etag":null,"create_only":false}`)
		code, out := runWikiPut(t, e)
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Contains(t, jsonStringList(t, out["warnings"]), "no --base-etag: the page was overwritten without a conflict check")
	})
	t.Run("a path that is another page's alias does not update that page", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		before := runWikiGet(t, e, "@wiki:local/runbooks/rollback")
		code, _ := runMachineWiki(t, e, "mv", "@wiki:local/runbooks/rollback", "runbooks/rollback-v2", "--base-etag", before.etag)
		require.Equal(t, exitOK, code, e.stderr.String())
		e.app.stdin = strings.NewReader(`{"version":1,"scope":"local","id":null,"path":"runbooks/rollback","title":"x","tags":[],"frontmatter":{},"body":"Via alias.\n","base_etag":null,"create_only":false}`)
		code, out := runWikiPut(t, e)
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, true, out["created"])
		assert.NotEqual(t, before.id, wikiPageField(t, out, "id"))
		assert.Equal(t, "Roll back the deploy.\n", wikiBodyOf(t, e, "@wiki:local/runbooks/rollback-v2"))
	})
}

// wikiGetResult is the id, etag and path of a page read through get.
type wikiGetResult struct {
	id   string
	etag string
	path string
}

// runWikiGet reads the page ref, failing the test when it can't be read.
func runWikiGet(t *testing.T, e *mockedApp, ref string) wikiGetResult {
	t.Helper()
	code, out := runMachineWiki(t, e, "get", ref)
	require.Equal(t, exitOK, code, e.stderr.String())
	return wikiGetResult{id: wikiPageField(t, out, "id"), etag: wikiPageField(t, out, "etag"), path: wikiPageField(t, out, "path")}
}

// runWikiPut runs ws wiki put - with the app's stdin, as a person.
func runWikiPut(t *testing.T, e *mockedApp) (int, map[string]any) {
	t.Helper()
	e.stdout.Reset()
	e.stderr.Reset()
	code := runMachine(t, e, "--json", "wiki", "put", "-")
	if code != exitOK {
		return code, nil
	}
	return code, jsonObjectOf(t, e.stdout.String())
}

// runMachineWikiPut is ws wiki put - and its exit code, with the error on stderr.
func runMachineWikiPut(t *testing.T, e *mockedApp) int {
	t.Helper()
	e.stderr.Reset()
	return runMachine(t, e, "--json", "wiki", "put", "-")
}

// jsonArray is v as a JSON array.
func jsonArray(t *testing.T, v any) []any {
	t.Helper()
	list, ok := v.([]any)
	require.True(t, ok, "want a JSON array, got %T", v)
	return list
}

// jsonStringList is v as the strings of a JSON array.
func jsonStringList(t *testing.T, v any) []string {
	t.Helper()
	var out []string
	for _, item := range jsonArray(t, v) {
		out = append(out, jsonString(t, item))
	}
	return out
}

// graphPaths is the path of each node in a graph output.
func graphPaths(t *testing.T, out map[string]any) []string {
	t.Helper()
	var paths []string
	for _, n := range jsonArray(t, out["nodes"]) {
		paths = append(paths, jsonString(t, jsonObject(t, n)["path"]))
	}
	return paths
}

func TestWikiWriteError(t *testing.T) {
	t.Run("an existing path is wiki_exists with its id", func(t *testing.T) {
		ce := asCLIError(wikiError(fmt.Errorf("creating: %w", &wiki.ExistsError{ID: "wp-0123456789ab"})))
		assert.Equal(t, codeWikiExists, ce.code)
		assert.Equal(t, "wp-0123456789ab", ce.details["id"])
		assert.Equal(t, exitRefused, ce.exitCode())
	})
	t.Run("a conflict is wiki_conflict with its etag and reason", func(t *testing.T) {
		ce := asCLIError(wikiError(fmt.Errorf("writing: %w", &wiki.ConflictError{ETag: "sha256:ab", Reason: "etag"})))
		assert.Equal(t, codeWikiConflict, ce.code)
		etag, ok := ce.details["etag"].(*string)
		require.True(t, ok)
		assert.Equal(t, "sha256:ab", *etag)
		assert.Equal(t, "etag", ce.details["reason"])
		assert.Equal(t, exitRefused, ce.exitCode())
	})
	t.Run("a conflict with no etag has a null etag", func(t *testing.T) {
		ce := asCLIError(wikiError(&wiki.ConflictError{Reason: "busy"}))
		assert.Equal(t, codeWikiConflict, ce.code)
		assert.Nil(t, ce.details["etag"])
	})
	t.Run("a full scope is wiki_full, exit 4", func(t *testing.T) {
		ce := asCLIError(wikiError(fmt.Errorf("creating: %w", wiki.ErrFull)))
		assert.Equal(t, codeWikiFull, ce.code)
		assert.Equal(t, exitRefused, ce.exitCode())
	})
	t.Run("bare exists and conflict sentinels map to their codes", func(t *testing.T) {
		assert.Equal(t, codeWikiExists, asCLIError(wikiError(wiki.ErrExists)).code)
		assert.Equal(t, codeWikiConflict, asCLIError(wikiError(wiki.ErrConflict)).code)
	})
}

func TestWikiWriteInput(t *testing.T) {
	t.Run("a file that can't be opened is wiki_invalid", func(t *testing.T) {
		e, _ := newWikiAgentApp(t)
		_, err := e.app.readWikiInput(filepath.Join(t.TempDir(), "missing.md"))
		require.Error(t, err)
		assert.Equal(t, codeWikiInvalid, asCLIError(err).code)
	})
	t.Run("a file over the limit is wiki_invalid when read", func(t *testing.T) {
		e, _ := newWikiAgentApp(t)
		file := filepath.Join(t.TempDir(), "page.md")
		require.NoError(t, os.WriteFile(file, []byte(strings.Repeat("a", wiki.MaxPageBytes+1)), 0o600))
		_, err := e.app.readWikiInput(file)
		require.Error(t, err)
		assert.Equal(t, codeWikiInvalid, asCLIError(err).code)
	})
	t.Run("a file of exactly the limit is read whole", func(t *testing.T) {
		e, _ := newWikiAgentApp(t)
		file := filepath.Join(t.TempDir(), "page.md")
		require.NoError(t, os.WriteFile(file, []byte(strings.Repeat("a", wiki.MaxPageBytes)), 0o600))
		data, err := e.app.readWikiInput(file)
		require.NoError(t, err)
		assert.Len(t, data, wiki.MaxPageBytes)
	})
}

// fullBackend is a global scope that holds wiki.MaxPages pages: every put is
// wiki_full.
type fullBackend struct {
	hub.Backend
}

// Put refuses the page, as a full scope does.
func (fullBackend) Put(context.Context, *wiki.PutRequest) (*wiki.PutResult, error) {
	return nil, fmt.Errorf("scope global holds %d pages: %w", wiki.MaxPages, wiki.ErrFull)
}

func TestWikiWriter_create(t *testing.T) {
	t.Run("a full scope is wiki_full, exit 4, and nothing is written", func(t *testing.T) {
		h := hub.New(hub.Config{WikiDir: t.TempDir(), Global: fullBackend{}, Now: testNow}, hub.Caller{Person: true})
		w := wikiWriter{hub: h, by: wikiPersonBy, now: testNow()}
		_, err := w.create(t.Context(), wiki.Scope{Kind: wiki.KindGlobal}, "runbooks/full", []byte("x\n"), &wikiWriteOptions{})
		require.Error(t, err)
		ce := asCLIError(err)
		assert.Equal(t, codeWikiFull, ce.code)
		assert.Equal(t, exitRefused, ce.exitCode())
	})
}

// runWikiJSON runs ws --json wiki args and returns the exit code and its JSON
// output.
func runWikiJSON(t *testing.T, e *mockedApp, args ...string) (int, map[string]any) {
	t.Helper()
	e.stdout.Reset()
	e.stderr.Reset()
	code := runMachine(t, e, append([]string{"--json", "wiki"}, args...)...)
	if code != exitOK {
		return code, nil
	}
	return code, jsonObjectOf(t, e.stdout.String())
}

func TestApp_wikiPersonCommands(t *testing.T) {
	t.Run("mv moves the page, keeps its id and reports the old path", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		before := runWikiGet(t, e, "@wiki:local/runbooks/rollback")
		code, out := runWikiJSON(t, e, "mv", "@wiki:local/runbooks/rollback", "runbooks/rollback-person", "--base-etag", before.etag)
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, "runbooks/rollback", jsonString(t, out["old_path"]))
		assert.Equal(t, before.id, wikiPageField(t, out, "id"))
		assert.Equal(t, "runbooks/rollback-person", wikiPageField(t, out, "path"))
		assert.Contains(t, wikiRefs(t, jsonArray(t, out["rewritten"]), ""), "@wiki:local/runbooks/deploy")
		assert.Empty(t, jsonStringList(t, out["warnings"]))
	})
	t.Run("rm removes the page, names its trash file and warns without --base-etag", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		before := runWikiGet(t, e, "@wiki:local/runbooks/rollback")
		code, out := runWikiJSON(t, e, "rm", "@wiki:local/runbooks/rollback", "--base-etag", before.etag)
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, before.id, jsonString(t, jsonObject(t, out["removed"])["id"]))
		assert.IsType(t, "", out["trash"])
		assert.Empty(t, jsonStringList(t, out["warnings"]))
		code, out = runWikiJSON(t, e, "rm", "@wiki:local/runbooks/stale")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Contains(t, jsonStringList(t, out["warnings"]), "no --base-etag: the page was removed without a conflict check")
	})
	t.Run("links lists the outgoing links and the backlinks", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		code, out := runWikiJSON(t, e, "links", "@wiki:local/runbooks/rollback")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, "@wiki:local/runbooks/rollback", wikiPageField(t, out, "ref"))
		assert.Empty(t, jsonArray(t, out["outgoing"]))
		assert.Equal(t, []string{"@wiki:local/runbooks/deploy"}, wikiRefs(t, jsonArray(t, out["backlinks"]), "page"))
	})
	t.Run("graph shows the nodes and edges, not truncated", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		code, out := runWikiJSON(t, e, "graph", "--scope", "local")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.NotEmpty(t, jsonArray(t, out["nodes"]))
		assert.NotEmpty(t, jsonArray(t, out["edges"]))
		assert.Equal(t, false, out["truncated"])
		assert.Contains(t, out, "warnings")
	})
	t.Run("check reports the broken links of a workspace's scopes", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		code, out := runWikiJSON(t, e, "check", "--scope", "local", "--workspace", "plan")
		require.Equal(t, exitOK, code, e.stderr.String())
		broken := jsonArray(t, out["broken"])
		require.Len(t, broken, 1)
		assert.Equal(t, "[[runbooks/missing]]", jsonString(t, jsonObject(t, broken[0])["text"]))
		assert.Equal(t, []any{}, out["fixed_ids"])
	})
}

func TestApp_machineWikiCheckFixIDs(t *testing.T) {
	t.Run("--fix-ids writes the id of a provisional page, and a second check has none", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		file := filepath.Join(e.app.paths.Wiki, "local", "pages", "notes", "loose.md")
		require.NoError(t, os.MkdirAll(filepath.Dir(file), 0o700))
		require.NoError(t, os.WriteFile(file, []byte("# Loose\n\nNo front matter.\n"), 0o600))
		code, out := runMachineWiki(t, e, "check", "--scope", "local")
		require.Equal(t, exitOK, code, e.stderr.String())
		provisional := jsonArray(t, out["provisional"])
		require.Len(t, provisional, 1)
		provisionalID := jsonString(t, jsonObject(t, provisional[0])["id"])
		assert.Equal(t, []any{}, out["fixed_ids"], "fixed_ids is empty without --fix-ids")
		code, out = runMachineWiki(t, e, "check", "--scope", "local", "--fix-ids")
		require.Equal(t, exitOK, code, e.stderr.String())
		fixed := jsonArray(t, out["fixed_ids"])
		require.Len(t, fixed, 1)
		fixedID := jsonString(t, jsonObject(t, fixed[0])["id"])
		assert.NotEqual(t, provisionalID, fixedID)
		assert.Equal(t, "@wiki:local/notes/loose", jsonString(t, jsonObject(t, fixed[0])["ref"]))
		code, got := runMachineWiki(t, e, "get", "@wiki:local/notes/loose")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, fixedID, jsonString(t, jsonObject(t, got["page"])["id"]))
		assert.Equal(t, false, jsonObject(t, got["page"])["id_provisional"])
		code, out = runMachineWiki(t, e, "check", "--scope", "local")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Empty(t, jsonArray(t, out["provisional"]))
	})
}

// enrollEnvironment makes e an enrolled environment, where project and local
// pages are offline.
func enrollEnvironment(t *testing.T, e *mockedApp) {
	t.Helper()
	require.NoError(t, os.MkdirAll(e.app.paths.Environment, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(e.app.paths.Environment, "agent.toml"), []byte("x = 1\n"), 0o600))
}

// errorBodyOf is the error object printed on stderr.
func errorBodyOf(t *testing.T, e *mockedApp) (string, map[string]any) {
	t.Helper()
	var body struct {
		Error struct {
			Message string         `json:"message"`
			Details map[string]any `json:"details"`
		} `json:"error"`
	}
	require.NoError(t, json.Unmarshal(e.stderr.Bytes(), &body), e.stderr.String())
	return body.Error.Message, body.Error.Details
}

func TestApp_machineWikiCreateEnrolledDefault(t *testing.T) {
	t.Run("falls back to the only writable scope", func(t *testing.T) {
		e, _ := newWikiAgentApp(t)
		enrollEnvironment(t, e)
		e.app.stdin = strings.NewReader("Hello.\n")
		code, out := runMachineWiki(t, e, "create", "wiki-test/x", "-")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, "repo:"+wikiTestRepo, wikiPageField(t, out, "scope"))
	})
	t.Run("lists the writable scopes when several qualify", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		enrollEnvironment(t, e)
		const second = "github.com/bobcob7/second"
		require.NoError(t, os.MkdirAll(filepath.Join(dir, "second", "docs", "wiki"), 0o755))
		tree := []workspace.Workspace{{ID: "plan", Name: "planner", Path: dir,
			Repos: []workspace.Repo{{ID: wikiTestRepo, Path: "buff-bear"}, {ID: second, Path: "second"}}}}
		e.store.ListFunc = func() ([]workspace.Workspace, error) { return tree, nil }
		e.store.ContainingFunc = func(string) (workspace.Workspace, error) { return tree[0], nil }
		e.app.stdin = strings.NewReader("Hello.\n")
		require.Equal(t, exitFailed, runMachine(t, e, "machine", "wiki", "create", "wiki-test/x", "-"))
		assert.Equal(t, string(codeWikiUnreachable), errorCodeOf(t, e.stderr))
		msg, details := errorBodyOf(t, e)
		want := []any{"repo:" + wikiTestRepo, "repo:" + second}
		assert.Equal(t, want, details["writable_scopes"])
		assert.Equal(t, "remote_environment", details["reason"])
		assert.Contains(t, msg, "--scope")
		for _, s := range want {
			assert.Contains(t, msg, s)
		}
	})
	t.Run("an explicit --scope is never replaced", func(t *testing.T) {
		e, _ := newWikiAgentApp(t)
		enrollEnvironment(t, e)
		e.app.stdin = strings.NewReader("Hello.\n")
		require.Equal(t, exitFailed, runMachine(t, e, "machine", "wiki", "create", "x", "-", "--scope", "local"))
		assert.Equal(t, string(codeWikiUnreachable), errorCodeOf(t, e.stderr))
	})
}
