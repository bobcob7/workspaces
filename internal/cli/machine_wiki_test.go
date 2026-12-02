package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/wiki"
	"github.com/bobcob7/workspaces/internal/wiki/hub"
	"github.com/bobcob7/workspaces/internal/workspace"
)

func TestAgentWiki_pageFile(t *testing.T) {
	t.Run("a page path that escapes .ws-wiki is wiki_invalid and writes nothing", func(t *testing.T) {
		root := t.TempDir()
		ws := workspace.Workspace{ID: "plan", Path: filepath.Join(root, "plan")}
		m := &agentWiki{caller: hub.Caller{Workspace: &ws}}
		page := &wiki.Page{Path: "../../escaped", Scope: wiki.Scope{Kind: wiki.KindLocal}}
		_, err := m.pageFile(page, "")
		require.Error(t, err)
		assert.Equal(t, codeWikiInvalid, asCLIError(err).code)
		_, statErr := os.Stat(filepath.Join(ws.Path, "escaped.md"))
		assert.ErrorIs(t, statErr, os.ErrNotExist)
	})
}

// runMachineWiki runs ws machine wiki args and returns the exit code and its
// JSON output.
func runMachineWiki(t *testing.T, e *mockedApp, args ...string) (int, map[string]any) {
	t.Helper()
	e.stdout.Reset()
	e.stderr.Reset()
	code := runMachine(t, e, append([]string{"machine", "wiki"}, args...)...)
	if code != exitOK {
		return code, nil
	}
	return code, jsonObjectOf(t, e.stdout.String())
}

// wikiGetFile is the file get printed in out.
func wikiGetFile(t *testing.T, out map[string]any) string {
	t.Helper()
	return jsonString(t, out["file"])
}

func TestApp_machineWikiGet(t *testing.T) {
	t.Run("copies a local page into .ws-wiki and prints the copy", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		code, out := runMachineWiki(t, e, "get", "@wiki:local/runbooks/deploy")
		require.Equal(t, exitOK, code, e.stderr.String())
		want := filepath.Join(dir, ".ws-wiki", "local", "runbooks", "deploy.md")
		assert.Equal(t, want, wikiGetFile(t, out))
		data, err := os.ReadFile(want)
		require.NoError(t, err)
		assert.Contains(t, string(data), "title: Deploy runbook")
		assert.Contains(t, string(data), "Run the deploy job")
		info, err := os.Stat(want)
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
		assert.Nil(t, jsonObject(t, out["page"])["body"], "the body is null without --body")
	})
	t.Run("--body puts the body in the output", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		code, out := runMachineWiki(t, e, "get", "runbooks/deploy", "--body")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Contains(t, jsonString(t, jsonObject(t, out["page"])["body"]), "Run the deploy job")
	})
	t.Run("--out copies into the directory as the last path segment", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		out := t.TempDir()
		code, got := runMachineWiki(t, e, "get", "@wiki:local/runbooks/deploy", "--out", out)
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, filepath.Join(out, "deploy.md"), wikiGetFile(t, got))
		_, err := os.Stat(filepath.Join(out, "deploy.md"))
		require.NoError(t, err)
	})
	t.Run("a repo page is read in place and not copied", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		code, out := runMachineWiki(t, e, "get", "@wiki:repo:"+wikiTestRepo+"/architecture")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, filepath.Join(dir, "buff-bear", "docs", "wiki", "architecture.md"), wikiGetFile(t, out))
		_, err := os.Stat(filepath.Join(dir, ".ws-wiki"))
		assert.ErrorIs(t, err, os.ErrNotExist)
	})
	t.Run("a page of another project is wiki_forbidden, exit 4", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		assert.Equal(t, exitRefused, runMachine(t, e, "machine", "wiki", "get", "@wiki:project:other/secret/plan"))
		assert.Equal(t, string(codeWikiForbidden), errorCodeOf(t, e.stderr))
	})
	t.Run("a missing page is wiki_unknown, exit 3", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		assert.Equal(t, exitNotFound, runMachine(t, e, "machine", "wiki", "get", "@wiki:local/nope"))
		assert.Equal(t, string(codeWikiUnknown), errorCodeOf(t, e.stderr))
	})
	t.Run("a missing bare path names the input and the searched scopes", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		require.Equal(t, exitNotFound, runMachine(t, e, "machine", "wiki", "get", "nope/nothing"))
		assert.Equal(t, string(codeWikiUnknown), errorCodeOf(t, e.stderr))
		msg, details := errorBodyOf(t, e)
		assert.Contains(t, msg, "nope/nothing")
		assert.NotContains(t, msg, "@wiki::")
		assert.Equal(t, "nope/nothing", details["ref"])
		assert.Contains(t, details["scopes"], "local")
		assert.Contains(t, details["scopes"], "repo:"+wikiTestRepo)
	})
	t.Run("a bad reference is wiki_invalid, exit 2", func(t *testing.T) {
		e, _ := newWikiAgentApp(t)
		assert.Equal(t, exitUsage, runMachine(t, e, "machine", "wiki", "get", "@wiki:bogus"))
		assert.Equal(t, string(codeWikiInvalid), errorCodeOf(t, e.stderr))
	})
	t.Run("a workspace-less caller is outside_workspace", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		e.store.ContainingFunc = func(string) (workspace.Workspace, error) {
			return workspace.Workspace{}, workspace.ErrNotFound
		}
		assert.Equal(t, exitUsage, runMachine(t, e, "machine", "wiki", "get", "@wiki:local/runbooks/deploy"))
		assert.Equal(t, string(codeOutsideWorkspace), errorCodeOf(t, e.stderr))
	})
}

func TestApp_machineWikiSearch(t *testing.T) {
	t.Run("searches the scopes the agent can read", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		code, out := runMachineWiki(t, e, "search", "deploy")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.NotEmpty(t, out["results"])
	})
	t.Run("--scope of another project is wiki_forbidden, exit 4", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		assert.Equal(t, exitRefused, runMachine(t, e, "machine", "wiki", "search", "plan", "--scope", "project:other"))
		assert.Equal(t, string(codeWikiForbidden), errorCodeOf(t, e.stderr))
	})
	t.Run("--sort and --limit are checked as usage", func(t *testing.T) {
		e, _ := newWikiAgentApp(t)
		assert.Equal(t, exitUsage, runMachine(t, e, "machine", "wiki", "search", "x", "--sort", "bogus"))
		assert.Equal(t, string(codeUsage), errorCodeOf(t, e.stderr))
		e.stderr.Reset()
		assert.Equal(t, exitUsage, runMachine(t, e, "machine", "wiki", "search", "x", "--limit", "0"))
		assert.Equal(t, string(codeUsage), errorCodeOf(t, e.stderr))
	})
}

func TestApp_machineWikiList(t *testing.T) {
	t.Run("lists the repo, local and own project, but not another project", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		tagPlanProject(t, e)
		code, out := runMachineWiki(t, e, "list")
		require.Equal(t, exitOK, code, e.stderr.String())
		refs := wikiRefs(t, wikiItems(t, out, "pages"), "")
		assert.Contains(t, refs, "@wiki:local/runbooks/deploy")
		assert.Contains(t, refs, "@wiki:project:infra/infra/hosts")
		assert.Contains(t, refs, "@wiki:repo:"+wikiTestRepo+"/architecture")
		for _, ref := range refs {
			assert.NotContains(t, ref, "project:other")
		}
	})
	t.Run("--scope project:other is wiki_forbidden, exit 4", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		assert.Equal(t, exitRefused, runMachine(t, e, "machine", "wiki", "list", "--scope", "project:other"))
		assert.Equal(t, string(codeWikiForbidden), errorCodeOf(t, e.stderr))
	})
}

func TestApp_machineWikiScopes(t *testing.T) {
	t.Run("lists the scopes with the agent's project", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		tagPlanProject(t, e)
		code, out := runMachineWiki(t, e, "scopes")
		require.Equal(t, exitOK, code, e.stderr.String())
		project := jsonObject(t, out["project"])
		assert.Equal(t, "infra", project["name"])
		assert.Equal(t, "set", project["source"])
		var kinds []string
		for _, s := range wikiItems(t, out, "scopes") {
			kinds = append(kinds, jsonString(t, jsonObject(t, s)["kind"]))
		}
		assert.NotContains(t, kinds, "global", "global isn't configured")
		assert.Contains(t, kinds, "repo")
		assert.Contains(t, kinds, "local")
	})
	t.Run("an agent with no project has a null project", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		code, out := runMachineWiki(t, e, "scopes")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Nil(t, out["project"])
	})
}

func TestApp_machineWikiProject(t *testing.T) {
	t.Run("prints the effective project, inherited from the parent", func(t *testing.T) {
		e, _ := newWikiAgentApp(t)
		tagWorkspaceProject(t, e, "boss", "infra")
		code, out := runMachineWiki(t, e, "project")
		require.Equal(t, exitOK, code, e.stderr.String())
		project := jsonObject(t, out["project"])
		assert.Equal(t, "infra", project["name"])
		assert.Equal(t, "ancestor", project["source"])
		assert.Equal(t, "boss", project["from"])
		assert.Equal(t, []any{}, out["warnings"])
	})
	t.Run("prints null when there is no project", func(t *testing.T) {
		e, _ := newWikiAgentApp(t)
		code, out := runMachineWiki(t, e, "project")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Nil(t, out["project"])
	})
}

func TestApp_machineWikiEnrolled(t *testing.T) {
	t.Run("an enrolled environment's agent can't read local pages: wiki_unreachable, exit 1", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		require.NoError(t, os.MkdirAll(e.app.paths.Environment, 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(e.app.paths.Environment, "agent.toml"), []byte("x = 1\n"), 0o600))
		assert.Equal(t, exitFailed, runMachine(t, e, "machine", "wiki", "list", "--scope", "local"))
		assert.Equal(t, string(codeWikiUnreachable), errorCodeOf(t, e.stderr))
	})
}
