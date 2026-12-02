package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// wikiRefs is the "ref" of each page in a listing or result array.
func wikiRefs(t *testing.T, items []any, field string) []string {
	t.Helper()
	var refs []string
	for _, item := range items {
		obj := jsonObject(t, item)
		if field != "" {
			obj = jsonObject(t, obj[field])
		}
		refs = append(refs, jsonString(t, obj["ref"]))
	}
	return refs
}

// wikiItems is the array under key in obj.
func wikiItems(t *testing.T, obj map[string]any, key string) []any {
	t.Helper()
	items, ok := obj[key].([]any)
	require.True(t, ok, "%s is %v, not an array", key, obj[key])
	return items
}

// runWiki runs ws wiki args and returns the exit code and its JSON output.
func runWiki(t *testing.T, e *mockedApp, args ...string) (int, map[string]any) {
	t.Helper()
	e.stdout.Reset()
	e.stderr.Reset()
	code := runMachine(t, e, append([]string{"wiki"}, args...)...)
	if code != exitOK {
		return code, nil
	}
	return code, jsonObjectOf(t, e.stdout.String())
}

func TestApp_WikiScopes(t *testing.T) {
	t.Run("lists every visible scope with its kind and page count", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		code, out := runWiki(t, e, "scopes")
		require.Equal(t, exitOK, code, e.stderr.String())
		var kinds []string
		for _, s := range wikiItems(t, out, "scopes") {
			kinds = append(kinds, jsonString(t, jsonObject(t, s)["scope"]))
		}
		assert.Contains(t, kinds, "local")
		assert.Contains(t, kinds, "project:infra")
		assert.Contains(t, kinds, "project:other")
		assert.Nil(t, out["project"], "a person without --workspace has no project")
		assert.Equal(t, []any{}, out["warnings"])
	})
	t.Run("--workspace adds the workspace's repo and its project", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		tagPlanProject(t, e)
		code, out := runWiki(t, e, "scopes", "--workspace", "plan")
		require.Equal(t, exitOK, code, e.stderr.String())
		project := jsonObject(t, out["project"])
		assert.Equal(t, "infra", project["name"])
		assert.Equal(t, "set", project["source"])
		assert.Nil(t, project["from"])
		var repo map[string]any
		for _, s := range wikiItems(t, out, "scopes") {
			if obj := jsonObject(t, s); obj["kind"] == "repo" {
				repo = obj
			}
		}
		require.NotNil(t, repo, "the repo scope is listed")
		assert.Equal(t, true, repo["writable"])
		assert.Contains(t, jsonString(t, repo["dir"]), "buff-bear")
	})
	t.Run("an unknown workspace is workspace_not_found", func(t *testing.T) {
		e, _ := newWikiAgentApp(t)
		assert.Equal(t, exitNotFound, runMachine(t, e, "--json", "wiki", "scopes", "--workspace", "nope"))
		assert.Equal(t, string(codeWorkspaceNotFound), errorCodeOf(t, e.stderr))
	})
}

func TestApp_WikiList(t *testing.T) {
	t.Run("lists pages of every visible scope, by scope then path", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		code, out := runWiki(t, e, "list", "--workspace", "plan")
		require.Equal(t, exitOK, code, e.stderr.String())
		refs := wikiRefs(t, wikiItems(t, out, "pages"), "")
		assert.Contains(t, refs, "@wiki:local/runbooks/deploy")
		assert.Contains(t, refs, "@wiki:project:infra/infra/hosts")
		assert.Contains(t, refs, "@wiki:repo:"+wikiTestRepo+"/architecture")
		assert.Equal(t, false, out["truncated"])
		for _, item := range wikiItems(t, out, "pages") {
			page := jsonObject(t, item)
			if page["ref"] == "@wiki:local/runbooks/rollback" {
				assert.Equal(t, []any{}, page["tags"], "a page without tags lists []")
			}
		}
	})
	t.Run("--scope, --prefix and --tag narrow the listing", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		code, out := runWiki(t, e, "list", "--scope", "local", "--prefix", "runbooks", "--tag", "ops")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, []string{"@wiki:local/runbooks/deploy"}, wikiRefs(t, wikiItems(t, out, "pages"), ""))
	})
	t.Run("--limit cuts the listing and says so", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		code, out := runWiki(t, e, "list", "--scope", "local", "--limit", "1")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Len(t, wikiItems(t, out, "pages"), 1)
		assert.Equal(t, true, out["truncated"])
	})
	t.Run("--limit cuts across scopes, where no single scope has more", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		code, out := runWiki(t, e, "list", "--workspace", "plan", "--scope", "project:infra", "--scope", "repo:"+wikiTestRepo, "--limit", "1")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Len(t, wikiItems(t, out, "pages"), 1)
		assert.Equal(t, true, out["truncated"])
	})
	t.Run("a limit out of range is usage", func(t *testing.T) {
		e, _ := newWikiAgentApp(t)
		assert.Equal(t, exitUsage, runMachine(t, e, "--json", "wiki", "list", "--limit", "0"))
		assert.Equal(t, string(codeUsage), errorCodeOf(t, e.stderr))
	})
	t.Run("a bad scope is wiki_invalid", func(t *testing.T) {
		e, _ := newWikiAgentApp(t)
		assert.Equal(t, exitUsage, runMachine(t, e, "--json", "wiki", "list", "--scope", "nowhere"))
		assert.Equal(t, string(codeWikiInvalid), errorCodeOf(t, e.stderr))
	})
	t.Run("a bad tag is wiki_invalid", func(t *testing.T) {
		e, _ := newWikiAgentApp(t)
		assert.Equal(t, exitUsage, runMachine(t, e, "--json", "wiki", "list", "--tag", "Bad Tag!"))
		assert.Equal(t, string(codeWikiInvalid), errorCodeOf(t, e.stderr))
	})
}

func TestApp_WikiSearch(t *testing.T) {
	t.Run("finds pages with a snippet, a score and their scope status", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		code, out := runWiki(t, e, "search", "deploy")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, "deploy", out["query"])
		require.NotEmpty(t, out["results"])
		hit := jsonObject(t, wikiItems(t, out, "results")[0])
		assert.Contains(t, jsonString(t, jsonObject(t, hit["page"])["ref"]), "deploy")
		assert.NotNil(t, hit["highlights"])
		assert.NotEmpty(t, out["scopes"])
	})
	t.Run("a limit below the matches is truncated, and one that holds them is not", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		code, out := runWiki(t, e, "search", "deploy", "--limit", "1")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Len(t, wikiItems(t, out, "results"), 1)
		assert.Equal(t, true, out["truncated"])
		code, out = runWiki(t, e, "search", "deploy", "--limit", "2")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Len(t, wikiItems(t, out, "results"), 2)
		assert.Equal(t, false, out["truncated"])
	})
	t.Run("a query that doesn't parse is wiki_invalid with its column", func(t *testing.T) {
		e, _ := newWikiAgentApp(t)
		assert.Equal(t, exitUsage, runMachine(t, e, "--json", "wiki", "search", "("))
		assert.Equal(t, string(codeWikiInvalid), errorCodeOf(t, e.stderr))
	})
	t.Run("--sort must be relevance, updated or title", func(t *testing.T) {
		e, _ := newWikiAgentApp(t)
		assert.Equal(t, exitUsage, runMachine(t, e, "--json", "wiki", "search", "deploy", "--sort", "size"))
		assert.Equal(t, string(codeUsage), errorCodeOf(t, e.stderr))
	})
	t.Run("--limit must be from 1 to 200", func(t *testing.T) {
		e, _ := newWikiAgentApp(t)
		assert.Equal(t, exitUsage, runMachine(t, e, "--json", "wiki", "search", "deploy", "--limit", "201"))
		assert.Equal(t, string(codeUsage), errorCodeOf(t, e.stderr))
	})
}

func TestApp_WikiShow(t *testing.T) {
	t.Run("shows the page with its body, its links and no conversations yet", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		code, out := runWiki(t, e, "show", "@wiki:local/runbooks/deploy")
		require.Equal(t, exitOK, code, e.stderr.String())
		page := jsonObject(t, out["page"])
		assert.Equal(t, "Deploy runbook", page["title"])
		assert.Contains(t, jsonString(t, page["body"]), "deploy job")
		assert.Equal(t, []any{"ops"}, page["tags"])
		assert.Equal(t, []any{}, page["aliases"])
		links := jsonObject(t, out["links"])
		assert.EqualValues(t, 1, links["outgoing"])
		assert.EqualValues(t, 0, links["broken"])
		assert.EqualValues(t, 0, links["backlinks"])
		assert.Equal(t, []any{}, out["conversations"])
	})
	t.Run("counts a link to a missing page as broken", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		code, out := runWiki(t, e, "show", "@wiki:local/runbooks/stale")
		require.Equal(t, exitOK, code, e.stderr.String())
		links := jsonObject(t, out["links"])
		assert.EqualValues(t, 1, links["outgoing"])
		assert.EqualValues(t, 1, links["broken"])
	})
	t.Run("a person reads another project's page with --workspace", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		code, out := runWiki(t, e, "show", "@wiki:project:other/secret/plan", "--workspace", "plan")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, "Other plan", jsonObject(t, out["page"])["title"])
	})
	t.Run("an unknown page is wiki_unknown, exit 3", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		assert.Equal(t, exitNotFound, runMachine(t, e, "--json", "wiki", "show", "@wiki:local/nope"))
		assert.Equal(t, string(codeWikiUnknown), errorCodeOf(t, e.stderr))
	})
	t.Run("a bad reference is wiki_invalid", func(t *testing.T) {
		e, _ := newWikiAgentApp(t)
		assert.Equal(t, exitUsage, runMachine(t, e, "--json", "wiki", "show", "@wiki:bogus"))
		assert.Equal(t, string(codeWikiInvalid), errorCodeOf(t, e.stderr))
	})
}
