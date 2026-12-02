package cli

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/artifact"
	"github.com/bobcob7/workspaces/internal/config"
	"github.com/bobcob7/workspaces/internal/wiki"
	"github.com/bobcob7/workspaces/internal/wiki/convo"
	"github.com/bobcob7/workspaces/internal/wiki/hub"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// hintWikiEnv is a claude environment with one local wiki page, runbooks/deploy.
func hintWikiEnv(t *testing.T) (*claudeEnv, string) {
	t.Helper()
	e := newClaudeEnv(t)
	e.app.paths = config.NewPaths(t.TempDir())
	e.app.now = testNow
	h := hub.New(hub.Config{WikiDir: e.app.paths.Wiki, Now: testNow}, hub.Caller{Person: true})
	b, err := h.Backend(t.Context(), wiki.Scope{Kind: wiki.KindLocal})
	require.NoError(t, err)
	_, err = b.Put(t.Context(), &wiki.PutRequest{Path: "runbooks/deploy", Title: "Deploy runbook", Body: "Run it.\n", CreateOnly: true})
	require.NoError(t, err)
	page, err := b.Get(t.Context(), wiki.PageRef{Path: "runbooks/deploy"})
	require.NoError(t, err)
	return e, page.ID
}

// wikiPromptHint is the wiki hint line for refs, as a prompt carries it.
func wikiPromptHint(refs ...string) string {
	parsed := make([]wiki.Ref, 0, len(refs))
	for _, r := range refs {
		ref, err := wiki.ParseRef(r)
		if err != nil {
			panic(err)
		}
		parsed = append(parsed, ref)
	}
	return wiki.HintLine(parsed)
}

func TestApp_WikiHints(t *testing.T) {
	t.Run("an unknown reference is wiki_unknown, and creates no workspace or state", func(t *testing.T) {
		e, _ := hintWikiEnv(t)
		requireCode(t, codeWikiUnknown, e.run(t, "fix it @wiki:local/nope"))
		assert.Empty(t, e.store.CreateCalls())
		assert.NoDirExists(t, e.app.paths.State)
	})
	t.Run("a known reference gets one hint line, and a prompt that has it gets no second", func(t *testing.T) {
		e, _ := hintWikiEnv(t)
		prompt := "fix it @wiki:local/runbooks/deploy"
		require.NoError(t, e.run(t, prompt))
		assert.Equal(t, []string{prompt + "\n\n" + wikiPromptHint("@wiki:local/runbooks/deploy")}, e.claude.StartCalls()[0].Opts.Args)
		again, _, err := e.app.wikiHints(t.Context(), []string{prompt + "\n\n" + wikiPromptHint("@wiki:local/runbooks/deploy")})
		require.NoError(t, err)
		assert.Equal(t, 1, strings.Count(again[0], wiki.HintMarker))
	})
	t.Run("a prompt without a reference is unchanged", func(t *testing.T) {
		e, _ := hintWikiEnv(t)
		require.NoError(t, e.run(t, "fix it"))
		assert.Equal(t, []string{"fix it"}, e.claude.StartCalls()[0].Opts.Args)
	})
	t.Run("an artifact and a wiki reference get both lines, artifact first", func(t *testing.T) {
		e, _ := hintWikiEnv(t)
		artifactID := newArtifactID(t, e)
		require.NoError(t, e.run(t, "fix it @artifact:"+artifactID+" and @wiki:local/runbooks/deploy"))
		got := e.claude.StartCalls()[0].Opts.Args[0]
		artifactAt := strings.Index(got, artifact.HintLine([]string{artifactID}))
		wikiAt := strings.Index(got, wikiPromptHint("@wiki:local/runbooks/deploy"))
		assert.GreaterOrEqual(t, artifactAt, 0)
		assert.Greater(t, wikiAt, artifactAt)
	})
	t.Run("a global reference while global is unreachable is allowed with a warning", func(t *testing.T) {
		e, _ := hintWikiEnv(t)
		args, pages, err := e.app.wikiHints(t.Context(), []string{"fix it @wiki:global/notes/x"})
		require.NoError(t, err)
		assert.Contains(t, args[0], wikiPromptHint("@wiki:global/notes/x"))
		assert.Empty(t, pages)
		require.Len(t, e.app.warned, 1)
		assert.Contains(t, e.app.warned[0], "global wiki unreachable")
	})
	t.Run("the new workspace is recorded as citing the page", func(t *testing.T) {
		e, id := hintWikiEnv(t)
		require.NoError(t, e.run(t, "fix it @wiki:local/runbooks/deploy"))
		links, warnings, err := convo.ForPage(e.app.wikiLinksDir(), id)
		require.NoError(t, err)
		assert.Empty(t, warnings)
		require.Len(t, links, 1)
		assert.Equal(t, convo.ActionCited, links[0].Action)
	})
}

// newArtifactID adds a text artifact to e's store and returns its id.
func newArtifactID(t *testing.T, e *claudeEnv) string {
	t.Helper()
	added, err := e.app.artifactStore().Add(t.Context(), &artifact.NewArtifact{Name: "notes.txt", Data: []byte("x"), By: artifact.Person()})
	require.NoError(t, err)
	return added.ID
}

func TestApp_WikiCite(t *testing.T) {
	t.Run("records a cited link, skips a reference that names no page, and lists the conversation", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		code, out := runWiki(t, e, "cite", "@wiki:local/runbooks/deploy", "@wiki:local/nope", "--workspace", "plan")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.EqualValues(t, 1, out["recorded"])
		skipped := wikiItems(t, out, "skipped")
		require.Len(t, skipped, 1)
		assert.Equal(t, "not_found", jsonString(t, jsonObject(t, skipped[0])["reason"]))
		code, conv := runWiki(t, e, "conversations", "--workspace", "plan")
		require.Equal(t, exitOK, code, e.stderr.String())
		pages := wikiItems(t, conv, "pages")
		require.Len(t, pages, 1)
		assert.Equal(t, []any{"cited"}, jsonObject(t, pages[0])["actions"])
	})
	t.Run("a workspace ws doesn't list is workspace_not_found", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		assert.NotEqual(t, exitOK, runMachine(t, e, "wiki", "cite", "@wiki:local/runbooks/deploy", "--workspace", "gone", "--json"))
		assert.Equal(t, string(codeWorkspaceNotFound), errorCodeOf(t, e.stderr))
	})
	t.Run("more than 100 references is usage", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		args := []string{"wiki", "cite", "--workspace", "plan", "--json"}
		for range maxWikiCite + 1 {
			args = append(args, "@wiki:local/runbooks/deploy")
		}
		assert.Equal(t, exitUsage, runMachine(t, e, args...))
		assert.Equal(t, string(codeUsage), errorCodeOf(t, e.stderr))
	})
}

func TestApp_WikiConversations(t *testing.T) {
	t.Run("a workspace that read nothing has no pages", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		code, out := runWiki(t, e, "conversations", "--workspace", "plan")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Empty(t, wikiItems(t, out, "pages"))
		assert.Equal(t, []any{}, out["warnings"])
	})
	t.Run("--workspace is required", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		assert.Equal(t, exitUsage, runMachine(t, e, "wiki", "conversations", "--json"))
	})
	t.Run("more than 200 pages lists the newest 200 and warns", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		for i := range maxConversationPages + 1 {
			page := convo.PageInfo{ID: fmt.Sprintf("wp-%012x", i), Scope: "local", Path: fmt.Sprintf("p/%d", i), Title: "Page"}
			link := convo.NewLink{Workspace: "plan", Name: "planner", Root: "boss", Action: convo.ActionRead, At: testNow().Add(time.Duration(i) * time.Second)}
			require.NoError(t, convo.Record(t.Context(), e.app.wikiLinksDir(), page, link))
		}
		code, out := runWiki(t, e, "conversations", "--workspace", "plan")
		require.Equal(t, exitOK, code, e.stderr.String())
		pages := wikiItems(t, out, "pages")
		require.Len(t, pages, maxConversationPages)
		newest := jsonObject(t, jsonObject(t, pages[0])["page"])
		assert.Equal(t, "@wiki:local/p/200", newest["ref"])
		assert.Contains(t, out["warnings"], "only the newest 200 pages are listed")
	})
}

// runnerWikiEnv is a ws runner environment that spawns from plan, with the
// local wiki page runbooks/deploy. It returns the page's id.
func runnerWikiEnv(t *testing.T) (*runnerEnv, string) {
	t.Helper()
	e := newRunnerEnv(t, runnerToml)
	dir := t.TempDir()
	tree := []workspace.Workspace{
		{ID: "boss", Path: filepath.Join(dir, "boss")},
		{ID: "plan", Name: "planner", Path: dir, Parent: "boss"},
	}
	e.store.ListFunc = func() ([]workspace.Workspace, error) { return tree, nil }
	e.app.getwd = func() (string, error) { return dir, nil }
	seedWiki(t, e.mockedApp, dir)
	h := hub.New(hub.Config{WikiDir: e.app.paths.Wiki, Now: testNow}, hub.Caller{Person: true})
	b, err := h.Backend(t.Context(), wiki.Scope{Kind: wiki.KindLocal})
	require.NoError(t, err)
	page, err := b.Get(t.Context(), wiki.PageRef{Path: "runbooks/deploy"})
	require.NoError(t, err)
	return e, page.ID
}

func TestApp_WikiSpawnRunner(t *testing.T) {
	t.Run("a ws child's prompt gets the wiki hint and its page is recorded as cited", func(t *testing.T) {
		e, id := runnerWikiEnv(t)
		code := e.app.execute(t.Context(), e.app.newRootCmd(), []string{"machine", "spawn", "--runner", "ws", "--name", "Fix Login", "--", "fix it @wiki:local/runbooks/deploy"})
		require.Equal(t, exitOK, code, e.stderr.String())
		run := readRun(t, e, "fix-login-d8efb24f")
		assert.Contains(t, run.Prompt, wikiPromptHint("@wiki:local/runbooks/deploy"))
		links, warnings, err := convo.ForPage(e.app.wikiLinksDir(), id)
		require.NoError(t, err)
		assert.Empty(t, warnings)
		require.Len(t, links, 1)
		assert.Equal(t, "fix-login-d8efb24f", links[0].Workspace)
		assert.Equal(t, convo.ActionCited, links[0].Action)
	})
	t.Run("an unknown reference is wiki_unknown, and no child is created", func(t *testing.T) {
		e, _ := runnerWikiEnv(t)
		code := e.app.execute(t.Context(), e.app.newRootCmd(), []string{"machine", "spawn", "--runner", "ws", "--name", "Fix Login", "--", "fix it @wiki:local/nope"})
		assert.NotEqual(t, exitOK, code)
		assert.Equal(t, string(codeWikiUnknown), errorCodeOf(t, e.stderr))
		assert.Empty(t, e.store.CreateCalls())
		assert.Empty(t, e.daemon.PreflightCalls())
		assert.NoDirExists(t, filepath.Join(e.app.paths.State, "fix-login-d8efb24f"))
	})
}

func TestApp_machineWikiGetRecordsRead(t *testing.T) {
	t.Run("get records a read that show and conversations list", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		code, _ := runMachineWiki(t, e, "get", "@wiki:local/runbooks/deploy")
		require.Equal(t, exitOK, code, e.stderr.String())
		code, conv := runWiki(t, e, "conversations", "--workspace", "plan")
		require.Equal(t, exitOK, code, e.stderr.String())
		pages := wikiItems(t, conv, "pages")
		require.Len(t, pages, 1)
		assert.Equal(t, []any{"read"}, jsonObject(t, pages[0])["actions"])
		code, shown := runWiki(t, e, "show", "@wiki:local/runbooks/deploy")
		require.Equal(t, exitOK, code, e.stderr.String())
		rows := wikiItems(t, shown, "conversations")
		require.Len(t, rows, 1)
		assert.Equal(t, false, jsonObject(t, rows[0])["removed"])
	})
	t.Run("show marks a workspace that is no longer listed as removed", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		code, _ := runMachineWiki(t, e, "get", "@wiki:local/runbooks/deploy")
		require.Equal(t, exitOK, code, e.stderr.String())
		boss := []workspace.Workspace{{ID: "boss", Path: filepath.Join(dir, "boss")}}
		e.store.ListFunc = func() ([]workspace.Workspace, error) { return boss, nil }
		code, shown := runWiki(t, e, "show", "@wiki:local/runbooks/deploy")
		require.Equal(t, exitOK, code, e.stderr.String())
		rows := wikiItems(t, shown, "conversations")
		require.Len(t, rows, 1)
		assert.Equal(t, true, jsonObject(t, rows[0])["removed"])
	})
}
