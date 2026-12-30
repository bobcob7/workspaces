package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/agent"
	"github.com/bobcob7/workspaces/internal/config"
	"github.com/bobcob7/workspaces/internal/envscope"
	"github.com/bobcob7/workspaces/internal/lifetime"
	"github.com/bobcob7/workspaces/internal/loop"
	"github.com/bobcob7/workspaces/internal/machine"
	"github.com/bobcob7/workspaces/internal/repo"
	"github.com/bobcob7/workspaces/internal/review/record"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// listedWorkspace is workspace id, created two hours before testNow, with
// buff-bear at main.
func listedWorkspace(id string) workspace.Workspace {
	return workspace.Workspace{
		ID:        id,
		Path:      "/cfg/workspaces/" + id,
		CreatedAt: testNow().Add(-2 * time.Hour),
		Repos:     []workspace.Repo{{ID: "github.com/bobcob7/buff-bear", Path: "buff-bear", Ref: "main", RefKind: "branch", Commit: "3f2a9c1e"}},
	}
}

// newListApp is a test App whose lifetime manager lists entries and
// unknown, and whose store lists the workspaces in entries.
func newListApp(entries []lifetime.Entry, unknown []string) *mockedApp {
	e := newMockedApp()
	e.app.paths = testPaths()
	e.lifetime.ListFunc = func(context.Context) (lifetime.Listing, error) {
		return lifetime.Listing{Workspaces: entries, Unknown: unknown}, nil
	}
	e.store.ListFunc = func() ([]workspace.Workspace, error) { return entryWorkspaces(entries), nil }
	return e
}

func TestApp_newListCmd(t *testing.T) {
	app, _, _ := newTestApp()
	cmd := app.newListCmd()
	t.Run("has -a, -q, and --repo", func(t *testing.T) {
		assert.NotNil(t, cmd.Flags().ShorthandLookup("a"))
		assert.NotNil(t, cmd.Flags().ShorthandLookup("q"))
		assertFlag(t, cmd, "repo", "")
	})
	t.Run("has --env, repeatable", func(t *testing.T) {
		f := cmd.Flags().Lookup("env")
		require.NotNil(t, f)
		assert.Equal(t, "stringArray", f.Value.Type())
	})
	t.Run("takes no arguments", func(t *testing.T) {
		requireUsageError(t, cmd.Args(cmd, []string{"extra"}))
	})
	t.Run("lists without running the removal pass first", func(t *testing.T) {
		e := newMockedApp()
		cmd := e.app.newListCmd()
		cmd.SetContext(t.Context())
		require.NoError(t, cmd.RunE(cmd, nil))
		assert.Len(t, e.lifetime.ListCalls(), 1)
		assert.Empty(t, e.lifetime.SweepCalls())
	})
}

func TestApp_runList(t *testing.T) {
	named := listedWorkspace("fix-login")
	named.Name = "Fix login"
	agentEntry := lifetime.Entry{Workspace: named, Session: &lifetime.Session{Kind: lifetime.KindAgent, ID: "e8cdf5d8", State: lifetime.StateStopped, Stale: new(false), Runner: lifetime.RunnerClaude, Model: "claude-sonnet-5-5"}}
	shell := lifetime.Entry{Workspace: listedWorkspace("api-bump"), Session: &lifetime.Session{Kind: lifetime.KindShell, State: lifetime.StateRunning}}
	t.Run("a table, unknown directories last", func(t *testing.T) {
		e := newListApp([]lifetime.Entry{agentEntry, shell}, []string{"/cfg/workspaces/stray"})
		require.NoError(t, e.app.runList(t.Context(), &listOptions{}))
		assert.Equal(t, ""+
			"ID          NAME        CREATED   SESSION                   REPOS\n"+
			"fix-login   Fix login   2h ago    agent e8cdf5d8: stopped   buff-bear@main\n"+
			"api-bump    -           2h ago    shell                     buff-bear@main\n"+
			"unknown     -           -         -                         /cfg/workspaces/stray\n", e.stdout.String())
	})
	t.Run("nests remote children under their ledger parent", func(t *testing.T) {
		e := newRemoteListApp(t, []lifetime.Entry{{Workspace: listedWorkspace("plan-1")}})
		rec := addLinuxServer(t, e.app)
		enrollEnvironment(t, e.app, rec)
		writeRemoteSnapshot(t, e.app, rec, testNow(), remoteWorkspaces(
			remoteWorkspace("ip-1", "github.com/bobcob7/buff-bear", "", false),
			remoteWorkspace("ip-2", "github.com/bobcob7/buff-bear", "ip-1", false),
		))
		putLedgerEntry(t, e.app, &envscope.Entry{Environment: rec.ID, Workspace: "ip-1", Scope: []string{envscope.Local, rec.ID}, Parent: &envscope.Parent{Environment: envscope.Local, Workspace: "plan-1"}})
		require.NoError(t, e.app.runList(t.Context(), &listOptions{}))
		assert.Equal(t, ""+
			"ID         ENV                      NAME   CREATED   SESSION   REPOS\n"+
			"plan-1     local                    -      2h ago    -         buff-bear@main\n"+
			"└ ip-1     linux-server (offline)   -      2h ago    -         repo@main\n"+
			"  └ ip-2   linux-server (offline)   -      2h ago    -         repo@main\n", e.stdout.String())
	})
	t.Run("without a ledger a remote child stays a root", func(t *testing.T) {
		e := newRemoteListApp(t, []lifetime.Entry{{Workspace: listedWorkspace("plan-1")}})
		rec := addLinuxServer(t, e.app)
		enrollEnvironment(t, e.app, rec)
		writeRemoteSnapshot(t, e.app, rec, testNow(), remoteWorkspaces(remoteWorkspace("ip-1", "github.com/bobcob7/buff-bear", "", false)))
		require.NoError(t, e.app.runList(t.Context(), &listOptions{}))
		assert.Equal(t, ""+
			"ID       ENV                      NAME   CREATED   SESSION   REPOS\n"+
			"plan-1   local                    -      2h ago    -         buff-bear@main\n"+
			"ip-1     linux-server (offline)   -      2h ago    -         repo@main\n", e.stdout.String())
	})
	t.Run("-q prints only ids", func(t *testing.T) {
		e := newListApp([]lifetime.Entry{agentEntry, shell}, []string{"/cfg/workspaces/stray"})
		require.NoError(t, e.app.runList(t.Context(), &listOptions{idsOnly: true}))
		assert.Equal(t, "fix-login\napi-bump\n", e.stdout.String())
	})
	t.Run("--json", func(t *testing.T) {
		e := newListApp([]lifetime.Entry{agentEntry, shell}, []string{"/cfg/workspaces/stray"})
		e.app.global.json = true
		require.NoError(t, e.app.runList(t.Context(), &listOptions{}))
		assert.JSONEq(t, `{"workspaces":[
			{"id":"fix-login","name":"Fix login","path":"/cfg/workspaces/fix-login","created_at":"2026-10-19T10:00:00Z",
			 "session":{"kind":"agent","id":"e8cdf5d8","state":"stopped","pid":null,"stale":false,"runner":"claude","model":"claude-sonnet-5-5","ws_runner":null,"blocked":null},
			 "hidden":false,"parent":null,"repos":[{"id":"github.com/bobcob7/buff-bear","path":"buff-bear","ref":"main","ref_kind":"branch"}],"review":null,"loop_run":null,"progress":null,"rollup":null,"agent_state":null,"scope_parent":null,"scope":null,"environment":"local","environment_status":"online","stale":false},
			{"id":"api-bump","name":null,"path":"/cfg/workspaces/api-bump","created_at":"2026-10-19T10:00:00Z",
			 "session":{"kind":"shell","id":null,"state":"running","pid":null,"stale":null,"runner":null,"model":null,"ws_runner":null,"blocked":null},
			 "hidden":false,"parent":null,"repos":[{"id":"github.com/bobcob7/buff-bear","path":"buff-bear","ref":"main","ref_kind":"branch"}],"review":null,"loop_run":null,"progress":null,"rollup":null,"agent_state":null,"scope_parent":null,"scope":null,"environment":"local","environment_status":"online","stale":false},
			{"id":null,"name":null,"path":"/cfg/workspaces/stray","created_at":null,"session":null,"hidden":false,"parent":null,"repos":[],"review":null,"loop_run":null,"progress":null,"rollup":null,"agent_state":null,"scope_parent":null,"scope":null,"environment":"local","environment_status":"online","stale":false}
		],"hidden_count":0,"warnings":[]}`, e.stdout.String())
	})
	t.Run("--json has each workspace's progress, its rollup counting a hidden child", func(t *testing.T) {
		plan := listedWorkspace("plan")
		build := listedWorkspace("build")
		build.Parent = "plan"
		build.Hidden = true
		e := newListApp([]lifetime.Entry{{Workspace: plan}}, nil)
		e.store.ListFunc = func() ([]workspace.Workspace, error) { return []workspace.Workspace{plan, build}, nil }
		e.app.paths = config.NewPaths(t.TempDir())
		store := machine.NewStore(e.app.paths.State)
		require.NoError(t, store.WriteProgress("plan", "plan", &machine.Progress{Name: "ship", Total: 4, Done: 1, Note: "tests", UpdatedAt: testNow()}))
		require.NoError(t, store.WriteProgress("plan", "build", &machine.Progress{Total: 3, Done: 2}))
		e.app.global.json = true
		require.NoError(t, e.app.runList(t.Context(), &listOptions{}))
		var got listJSON
		require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &got))
		require.Len(t, got.Workspaces, 1)
		ws := got.Workspaces[0]
		require.NotNil(t, ws.Progress)
		require.NotNil(t, ws.Progress.Name)
		assert.Equal(t, "ship", *ws.Progress.Name)
		assert.Equal(t, 1, ws.Progress.Done)
		require.NotNil(t, ws.Rollup)
		assert.Equal(t, 7, ws.Rollup.Total)
		assert.Equal(t, 3, ws.Rollup.Done)
		require.NotNil(t, ws.Rollup.Fraction)
		assert.InDelta(t, 3.0/7.0, *ws.Rollup.Fraction, 0.0001)
	})
	t.Run("--json has null progress and rollup when no step is planned", func(t *testing.T) {
		e := newListApp([]lifetime.Entry{{Workspace: listedWorkspace("idle")}}, nil)
		e.app.paths = config.NewPaths(t.TempDir())
		require.NoError(t, machine.NewStore(e.app.paths.State).WriteProgress("idle", "idle", &machine.Progress{Name: "waiting"}))
		e.app.global.json = true
		require.NoError(t, e.app.runList(t.Context(), &listOptions{}))
		var got listJSON
		require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &got))
		require.Len(t, got.Workspaces, 1)
		require.NotNil(t, got.Workspaces[0].Progress)
		assert.Equal(t, "waiting", *got.Workspaces[0].Progress.Name)
		assert.Nil(t, got.Workspaces[0].Rollup)
	})
	t.Run("an unreadable progress record is a warning and leaves both null", func(t *testing.T) {
		e := newListApp([]lifetime.Entry{{Workspace: listedWorkspace("broken")}}, nil)
		e.app.paths = config.NewPaths(t.TempDir())
		store := machine.NewStore(e.app.paths.State)
		dir := store.Dir("broken", "broken")
		require.NoError(t, os.MkdirAll(dir, 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "progress.toml"), []byte("total = [\n"), 0o600))
		e.app.global.json = true
		require.NoError(t, e.app.runList(t.Context(), &listOptions{}))
		assert.Contains(t, e.stdout.String(), `"progress":null,"rollup":null`)
		assert.Contains(t, e.stdout.String(), "couldn't read broken's progress")
	})
	t.Run("--json with nothing to list", func(t *testing.T) {
		e := newListApp(nil, nil)
		e.app.global.json = true
		require.NoError(t, e.app.runList(t.Context(), &listOptions{}))
		assert.JSONEq(t, `{"workspaces":[],"hidden_count":0,"warnings":[]}`, e.stdout.String())
	})
	t.Run("--repo keeps matching workspaces and drops unknown directories", func(t *testing.T) {
		other := lifetime.Entry{Workspace: workspace.Workspace{ID: "other", Repos: []workspace.Repo{{ID: "github.com/bobcob7/api", Path: "api", Ref: "v2"}}}}
		e := newListApp([]lifetime.Entry{agentEntry, other}, []string{"/cfg/workspaces/stray"})
		require.NoError(t, e.app.runList(t.Context(), &listOptions{idsOnly: true, repo: "api"}))
		assert.Equal(t, "other\n", e.stdout.String())
	})
	hiddenWS := listedWorkspace("review-41")
	hiddenWS.Hidden = true
	hidden := lifetime.Entry{Workspace: hiddenWS, Session: &lifetime.Session{Kind: lifetime.KindAgent, ID: "7be1d0c2", State: lifetime.StateIdle, Stale: new(false)}}
	t.Run("leaves hidden workspaces out and says so on stderr", func(t *testing.T) {
		e := newListApp([]lifetime.Entry{agentEntry, hidden}, nil)
		require.NoError(t, e.app.runList(t.Context(), &listOptions{}))
		assert.Equal(t, ""+
			"ID          NAME        CREATED   SESSION                   REPOS\n"+
			"fix-login   Fix login   2h ago    agent e8cdf5d8: stopped   buff-bear@main\n", e.stdout.String())
		assert.Equal(t, "1 hidden workspace not shown; ws list -a shows them\n", e.stderr.String())
	})
	t.Run("--quiet drops the hidden note", func(t *testing.T) {
		e := newListApp([]lifetime.Entry{hidden, hidden}, nil)
		e.app.global.quiet = true
		require.NoError(t, e.app.runList(t.Context(), &listOptions{}))
		assert.Empty(t, e.stderr.String())
	})
	t.Run("-a includes hidden workspaces, marked", func(t *testing.T) {
		e := newListApp([]lifetime.Entry{agentEntry, hidden}, nil)
		require.NoError(t, e.app.runList(t.Context(), &listOptions{all: true}))
		assert.Equal(t, ""+
			"ID          NAME         CREATED   SESSION                   REPOS\n"+
			"fix-login   Fix login    2h ago    agent e8cdf5d8: stopped   buff-bear@main\n"+
			"review-41   - (hidden)   2h ago    agent 7be1d0c2: idle      buff-bear@main\n", e.stdout.String())
		assert.Empty(t, e.stderr.String())
	})
	t.Run("-q leaves hidden ids out without -a", func(t *testing.T) {
		e := newListApp([]lifetime.Entry{agentEntry, hidden}, nil)
		require.NoError(t, e.app.runList(t.Context(), &listOptions{idsOnly: true}))
		assert.Equal(t, "fix-login\n", e.stdout.String())
		assert.Empty(t, e.stderr.String())
		e.stdout.Reset()
		require.NoError(t, e.app.runList(t.Context(), &listOptions{idsOnly: true, all: true}))
		assert.Equal(t, "fix-login\nreview-41\n", e.stdout.String())
	})
	t.Run("--json counts hidden workspaces left out", func(t *testing.T) {
		e := newListApp([]lifetime.Entry{hidden, hidden}, nil)
		e.app.global.json = true
		require.NoError(t, e.app.runList(t.Context(), &listOptions{}))
		assert.JSONEq(t, `{"workspaces":[],"hidden_count":2,"warnings":[]}`, e.stdout.String())
		assert.Empty(t, e.stderr.String())
	})
	t.Run("--json -a marks hidden workspaces", func(t *testing.T) {
		e := newListApp([]lifetime.Entry{hidden}, nil)
		e.app.global.json = true
		require.NoError(t, e.app.runList(t.Context(), &listOptions{all: true}))
		var got listJSON
		require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &got))
		require.Len(t, got.Workspaces, 1)
		assert.True(t, got.Workspaces[0].Hidden)
		assert.Zero(t, got.HiddenCount)
	})
	t.Run("--repo counts only matching hidden workspaces", func(t *testing.T) {
		other := lifetime.Entry{Workspace: workspace.Workspace{ID: "other", Hidden: true, Repos: []workspace.Repo{{ID: "github.com/bobcob7/api", Path: "api", Ref: "v2"}}}}
		e := newListApp([]lifetime.Entry{hidden, other}, nil)
		e.app.global.json = true
		require.NoError(t, e.app.runList(t.Context(), &listOptions{repo: "api"}))
		assert.JSONEq(t, `{"workspaces":[],"hidden_count":1,"warnings":[]}`, e.stdout.String())
	})
	child := func(id, parent string) lifetime.Entry {
		ws := listedWorkspace(id)
		ws.Parent = parent
		return lifetime.Entry{Workspace: ws, Session: &lifetime.Session{Kind: lifetime.KindShell, State: lifetime.StateRunning}}
	}
	t.Run("lists each workspace under the one that started it", func(t *testing.T) {
		e := newListApp([]lifetime.Entry{agentEntry, shell, child("a", "fix-login"), child("a1", "a"), child("orphan", "gone")}, nil)
		require.NoError(t, e.app.runList(t.Context(), &listOptions{}))
		assert.Equal(t, ""+
			"ID          NAME        CREATED   SESSION                   REPOS\n"+
			"fix-login   Fix login   2h ago    agent e8cdf5d8: stopped   buff-bear@main\n"+
			"└ a         -           2h ago    shell                     buff-bear@main\n"+
			"  └ a1      -           2h ago    shell                     buff-bear@main\n"+
			"api-bump    -           2h ago    shell                     buff-bear@main\n"+
			"orphan      -           2h ago    shell                     buff-bear@main\n", e.stdout.String())
	})
	t.Run("--json gives each workspace its parent, oldest first", func(t *testing.T) {
		e := newListApp([]lifetime.Entry{child("a", "fix-login"), agentEntry}, nil)
		e.app.global.json = true
		require.NoError(t, e.app.runList(t.Context(), &listOptions{}))
		var got listJSON
		require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &got))
		require.Len(t, got.Workspaces, 2)
		assert.Equal(t, "fix-login", *got.Workspaces[0].Parent)
		assert.Nil(t, got.Workspaces[1].Parent)
	})
	t.Run("--parent lists only its direct children", func(t *testing.T) {
		e := newListApp([]lifetime.Entry{agentEntry, child("a", "fix-login"), child("a1", "a"), shell}, []string{"/cfg/workspaces/stray"})
		e.store.FindFunc = func(arg string) (workspace.Workspace, error) { return workspace.Workspace{ID: arg}, nil }
		require.NoError(t, e.app.runList(t.Context(), &listOptions{idsOnly: true, parent: "fix-login"}))
		assert.Equal(t, "a\n", e.stdout.String())
	})
	t.Run("--parent naming no workspace", func(t *testing.T) {
		e := newListApp(nil, nil)
		e.store.FindFunc = func(string) (workspace.Workspace, error) { return workspace.Workspace{}, workspace.ErrNotFound }
		requireCode(t, codeWorkspaceNotFound, e.app.runList(t.Context(), &listOptions{parent: "nope"}))
		assert.Empty(t, e.lifetime.ListCalls())
	})
	t.Run("an invalid --repo", func(t *testing.T) {
		e := newListApp(nil, nil)
		requireCode(t, codeSpecInvalid, e.app.runList(t.Context(), &listOptions{repo: "a b"}))
		assert.Empty(t, e.lifetime.ListCalls())
	})
	t.Run("-q with --json is a usage error", func(t *testing.T) {
		e := newListApp(nil, nil)
		e.app.global.json = true
		requireUsageError(t, e.app.runList(t.Context(), &listOptions{idsOnly: true}))
		assert.Empty(t, e.lifetime.ListCalls())
	})
	t.Run("warnings go to stderr, or into the JSON", func(t *testing.T) {
		e := newListApp(nil, nil)
		e.lifetime.WarningsFunc = func() []string { return []string{"couldn't list Claude Code sessions"} }
		require.NoError(t, e.app.runList(t.Context(), &listOptions{}))
		assert.Equal(t, "ws: warning: couldn't list Claude Code sessions\n", e.stderr.String())
		e.stdout.Reset()
		e.app.global.json = true
		require.NoError(t, e.app.runList(t.Context(), &listOptions{}))
		assert.JSONEq(t, `{"workspaces":[],"hidden_count":0,"warnings":["couldn't list Claude Code sessions"]}`, e.stdout.String())
	})
	t.Run("a failed listing", func(t *testing.T) {
		e := newListApp(nil, nil)
		e.lifetime.ListFunc = func(context.Context) (lifetime.Listing, error) { return lifetime.Listing{}, errTest }
		assert.ErrorIs(t, e.app.runList(t.Context(), &listOptions{}), errTest)
	})
	t.Run("end to end: a workspace goes once its session is gone", func(t *testing.T) {
		t.Parallel()
		e := newLifetimeE2E(t)
		path := e.start(t, "fix-login", "e8cdf5d8")
		id := filepath.Base(path)
		claudeMD := filepath.Join(e.paths.Workspaces, "CLAUDE.md")
		require.FileExists(t, claudeMD, "written with workspaces/")
		e.setAgents(t, "["+agentJSON("e8cdf5d8", path)+"]")
		require.Equal(t, exitOK, e.run(t, "--json", "list"), "stderr: %s", e.stderr.String())
		var got listJSON
		require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &got))
		require.Len(t, got.Workspaces, 1, "CLAUDE.md isn't listed")
		assert.Equal(t, "agent", string(got.Workspaces[0].Session.Kind))
		assert.Equal(t, "idle", string(got.Workspaces[0].Session.State))
		e.setAgents(t, "[]")
		require.NoError(t, os.MkdirAll(filepath.Join(e.jobs, "e8cdf5d8"), 0o750))
		require.Equal(t, exitOK, e.run(t, "list", "-q"))
		assert.Equal(t, id+"\n", e.stdout.String(), "kept while its jobs directory exists")
		require.NoError(t, os.RemoveAll(filepath.Join(e.jobs, "e8cdf5d8")))
		require.Equal(t, exitOK, e.run(t, "list", "-q"))
		assert.Empty(t, e.stdout.String())
		assert.NoDirExists(t, path)
		assert.NoDirExists(t, filepath.Join(e.paths.State, id))
		assert.FileExists(t, claudeMD, "the removal pass leaves CLAUDE.md")
		assert.Empty(t, e.calls(t), "a gone session needs no claude rm")
	})
	t.Run("end to end: an abandoned workspace goes with only the sessions started in it", func(t *testing.T) {
		t.Parallel()
		e := newLifetimeE2E(t)
		path := e.start(t, "killed", "e8cdf5d8")
		state := filepath.Join(e.paths.State, filepath.Base(path))
		require.NoError(t, os.Remove(filepath.Join(state, "session")))
		e.setAgents(t, "["+agentJSON("e8cdf5d8", path)+","+agentJSON("5d8d652c", path+"-2")+","+agentJSON("9a9a9a9a", filepath.Join(path, "n"))+","+agentJSON("7b7b7b7b", filepath.Join(path, "n", "sub"))+"]")
		require.Equal(t, exitOK, e.run(t, "list", "-q"))
		assert.Equal(t, filepath.Base(path)+"\n", e.stdout.String(), "kept for its first minute")
		old := time.Now().Add(-2 * time.Minute)
		require.NoError(t, os.Chtimes(state, old, old))
		require.Equal(t, exitOK, e.run(t, "list", "-q"), "stderr: %s", e.stderr.String())
		assert.Empty(t, e.stdout.String())
		assert.Equal(t, []string{"rm_e8cdf5d8"}, e.calls(t))
		assert.NoDirExists(t, path)
		assert.NoDirExists(t, state)
	})
	t.Run("end to end: a gone agent's trust goes with its workspace", func(t *testing.T) {
		t.Parallel()
		e := newLifetimeE2E(t)
		writeClaudeJSON(t, e.claudeJSON, e.paths.Workspaces)
		path := e.start(t, "fix-login", "e8cdf5d8")
		require.Equal(t, exitOK, e.run(t, "list", "-q"), "stderr: %s", e.stderr.String())
		assert.NoDirExists(t, path)
		assert.Equal(t, []string{e.paths.Workspaces}, trustedDirsIn(t, e.claudeJSON))
	})
	t.Run("end to end: a legacy workspace's session in its repo's directory is matched, and its trust goes", func(t *testing.T) {
		t.Parallel()
		e := newLifetimeE2E(t)
		path := e.start(t, "killed", "e8cdf5d8")
		repoDir := e.makeLegacy(t, path, "n")
		state := filepath.Join(e.paths.State, filepath.Base(path))
		require.NoError(t, os.Remove(filepath.Join(state, "session")))
		old := time.Now().Add(-2 * time.Minute)
		require.NoError(t, os.Chtimes(state, old, old))
		e.setAgents(t, "["+agentJSON("e8cdf5d8", repoDir)+"]")
		require.Equal(t, exitOK, e.run(t, "list", "-q"), "stderr: %s", e.stderr.String())
		assert.NoDirExists(t, path)
		assert.Equal(t, []string{"rm_e8cdf5d8"}, e.calls(t))
		assert.Equal(t, []string{e.paths.Workspaces}, trustedDirsIn(t, e.claudeJSON))
	})
	t.Run("end to end: an abandoned agent's trust goes with its workspace", func(t *testing.T) {
		t.Parallel()
		e := newLifetimeE2E(t)
		writeClaudeJSON(t, e.claudeJSON, e.paths.Workspaces)
		path := e.start(t, "killed", "e8cdf5d8")
		state := filepath.Join(e.paths.State, filepath.Base(path))
		require.NoError(t, os.Remove(filepath.Join(state, "session")))
		old := time.Now().Add(-2 * time.Minute)
		require.NoError(t, os.Chtimes(state, old, old))
		e.setAgents(t, "["+agentJSON("e8cdf5d8", path)+"]")
		require.Equal(t, exitOK, e.run(t, "list", "-q"), "stderr: %s", e.stderr.String())
		assert.NoDirExists(t, path)
		assert.Equal(t, []string{"rm_e8cdf5d8"}, e.calls(t))
		assert.Equal(t, []string{e.paths.Workspaces}, trustedDirsIn(t, e.claudeJSON))
	})
	t.Run("end to end: a shell workspace stays while a process started from it holds its lock", func(t *testing.T) {
		t.Parallel()
		e := newLifetimeE2E(t)
		path := e.start(t, "sh", "e8cdf5d8")
		state := filepath.Join(e.paths.State, filepath.Base(path))
		require.NoError(t, os.WriteFile(filepath.Join(state, "session"), []byte("kind = \"shell\"\nclaude_session_id = \"\"\n"), 0o600))
		lock := takeLock(t, filepath.Join(state, "lock"))
		child := exec.CommandContext(t.Context(), "/bin/cat")
		child.ExtraFiles = []*os.File{lock.File()}
		stdin, err := child.StdinPipe()
		require.NoError(t, err)
		require.NoError(t, child.Start())
		lock.Unlock()
		require.Equal(t, exitOK, e.run(t, "list"), "stderr: %s", e.stderr.String())
		assert.Contains(t, e.stdout.String(), filepath.Base(path)+" ")
		assert.DirExists(t, path)
		require.NoError(t, stdin.Close())
		require.NoError(t, child.Wait())
		require.Equal(t, exitOK, e.run(t, "list", "-q"))
		assert.Empty(t, e.stdout.String())
		assert.NoDirExists(t, path)
	})
	t.Run("end to end: an agent listed without a process yet stays", func(t *testing.T) {
		t.Parallel()
		e := newLifetimeE2E(t)
		path := e.start(t, "fix-login", "e8cdf5d8")
		e.setAgents(t, fmt.Sprintf(`[{"id":"e8cdf5d8","cwd":%q,"kind":"background","startedAt":%d,"state":"blocked"}]`, path, time.Now().UnixMilli()))
		require.Equal(t, exitOK, e.run(t, "list"), "stderr: %s", e.stderr.String())
		assert.Contains(t, e.stdout.String(), "agent e8cdf5d8: ")
		assert.DirExists(t, path)
	})
	t.Run("end to end: a corrupt session record keeps the workspace", func(t *testing.T) {
		t.Parallel()
		e := newLifetimeE2E(t)
		path := e.start(t, "fix-login", "e8cdf5d8")
		require.NoError(t, os.WriteFile(filepath.Join(e.paths.State, filepath.Base(path), "session"), []byte("kind = "), 0o600))
		require.Equal(t, exitOK, e.run(t, "--json", "list"))
		var got listJSON
		require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &got))
		require.Len(t, got.Workspaces, 1)
		assert.Nil(t, got.Workspaces[0].Session)
		require.Len(t, got.Warnings, 1)
		assert.Contains(t, got.Warnings[0], "kept workspace "+filepath.Base(path))
		assert.DirExists(t, path)
		assert.Empty(t, e.calls(t))
	})
	t.Run("end to end: a failing claude keeps agent workspaces", func(t *testing.T) {
		t.Parallel()
		e := newLifetimeE2E(t)
		e.start(t, "fix-login", "aaaa1111")
		e.setAgents(t, "not json")
		require.Equal(t, exitOK, e.run(t, "--json", "list"))
		var got listJSON
		require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &got))
		require.Len(t, got.Workspaces, 1)
		assert.Equal(t, "unknown", string(got.Workspaces[0].Session.State))
		assert.Len(t, got.Warnings, 1)
	})
	t.Run("--env lists a remote environment's snapshot entries as JSON", func(t *testing.T) {
		e := newRemoteListApp(t, nil)
		rec := addLinuxServer(t, e.app)
		writeRemoteSnapshot(t, e.app, rec, testNow(), remoteWorkspaces(remoteWorkspace("api-bump", "github.com/bobcob7/buff-bear", "", false)))
		e.app.global.json = true
		require.NoError(t, e.app.runList(t.Context(), &listOptions{envs: []string{"linux-server"}}))
		assert.JSONEq(t, `{"workspaces":[{"id":"api-bump","name":null,"path":"/srv/workspaces/api-bump","created_at":"2026-10-19T10:00:00Z","session":null,"hidden":false,"parent":null,"repos":[{"id":"github.com/bobcob7/buff-bear","path":"repo","ref":"main","ref_kind":"branch"}],"review":null,"loop_run":null,"progress":null,"rollup":null,"agent_state":null,"scope_parent":null,"scope":null,"environment":"linux-server","environment_status":"offline","stale":true}],"hidden_count":0,"warnings":[]}`, e.stdout.String())
	})
	t.Run("--env unknown is environment_unknown", func(t *testing.T) {
		e := newRemoteListApp(t, nil)
		err := e.app.runList(t.Context(), &listOptions{envs: []string{"nowhere"}})
		assert.Equal(t, codeEnvironmentUnknown, agentErrorCode(err))
	})
	t.Run("--env local --env linux-server lists both, local first", func(t *testing.T) {
		e := newRemoteListApp(t, []lifetime.Entry{{Workspace: listedWorkspace("fix-login")}})
		rec := addLinuxServer(t, e.app)
		writeRemoteSnapshot(t, e.app, rec, testNow(), remoteWorkspaces(remoteWorkspace("api-bump", "github.com/bobcob7/buff-bear", "", false)))
		e.app.global.json = true
		require.NoError(t, e.app.runList(t.Context(), &listOptions{envs: []string{"local", "linux-server"}}))
		var got listJSON
		require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &got))
		require.Len(t, got.Workspaces, 2)
		assert.Equal(t, "fix-login", *got.Workspaces[0].ID)
		assert.Equal(t, "local", got.Workspaces[0].Environment)
		assert.Equal(t, "api-bump", *got.Workspaces[1].ID)
		assert.Equal(t, "linux-server", got.Workspaces[1].Environment)
	})
	t.Run("hidden remote entries are left out and counted, unless -a", func(t *testing.T) {
		e := newRemoteListApp(t, nil)
		rec := addLinuxServer(t, e.app)
		writeRemoteSnapshot(t, e.app, rec, testNow(), remoteWorkspaces(remoteWorkspace("secret", "github.com/bobcob7/buff-bear", "", true)))
		e.app.global.json = true
		require.NoError(t, e.app.runList(t.Context(), &listOptions{envs: []string{"linux-server"}}))
		assert.JSONEq(t, `{"workspaces":[],"hidden_count":1,"warnings":[]}`, e.stdout.String())
		e.stdout.Reset()
		require.NoError(t, e.app.runList(t.Context(), &listOptions{envs: []string{"linux-server"}, all: true}))
		var got listJSON
		require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &got))
		require.Len(t, got.Workspaces, 1)
		assert.Zero(t, got.HiddenCount)
	})
	t.Run("--parent takes one --env", func(t *testing.T) {
		e := newRemoteListApp(t, nil)
		addLinuxServer(t, e.app)
		err := e.app.runList(t.Context(), &listOptions{envs: []string{"local", "linux-server"}, parent: "deps"})
		requireUsageError(t, err)
	})
	t.Run("--parent with one remote environment lists that workspace's children", func(t *testing.T) {
		e := newRemoteListApp(t, nil)
		rec := addLinuxServer(t, e.app)
		writeRemoteSnapshot(t, e.app, rec, testNow(), remoteWorkspaces(
			remoteWorkspace("deps", "github.com/bobcob7/buff-bear", "", false),
			remoteWorkspace("deps-test", "github.com/bobcob7/buff-bear", "deps", false),
			remoteWorkspace("other", "github.com/bobcob7/buff-bear", "", false),
		))
		e.app.global.json = true
		require.NoError(t, e.app.runList(t.Context(), &listOptions{envs: []string{"linux-server"}, parent: "deps"}))
		var got listJSON
		require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &got))
		require.Len(t, got.Workspaces, 1)
		assert.Equal(t, "deps-test", *got.Workspaces[0].ID)
	})
	t.Run("--repo filters remote entries by repo id", func(t *testing.T) {
		e := newRemoteListApp(t, nil)
		rec := addLinuxServer(t, e.app)
		writeRemoteSnapshot(t, e.app, rec, testNow(), remoteWorkspaces(
			remoteWorkspace("api-bump", "github.com/bobcob7/api", "", false),
			remoteWorkspace("buff-fix", "github.com/bobcob7/buff-bear", "", false),
		))
		e.app.global.json = true
		require.NoError(t, e.app.runList(t.Context(), &listOptions{envs: []string{"linux-server"}, repo: "api"}))
		var got listJSON
		require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &got))
		require.Len(t, got.Workspaces, 1)
		assert.Equal(t, "api-bump", *got.Workspaces[0].ID)
	})
	t.Run("-q prints remote ids", func(t *testing.T) {
		e := newRemoteListApp(t, nil)
		rec := addLinuxServer(t, e.app)
		writeRemoteSnapshot(t, e.app, rec, testNow(), remoteWorkspaces(remoteWorkspace("api-bump", "github.com/bobcob7/buff-bear", "", false)))
		require.NoError(t, e.app.runList(t.Context(), &listOptions{envs: []string{"linux-server"}, idsOnly: true}))
		assert.Equal(t, "api-bump\n", e.stdout.String())
	})
	t.Run("the ENV column appears only with a remote entry", func(t *testing.T) {
		e := newRemoteListApp(t, []lifetime.Entry{{Workspace: listedWorkspace("fix-login")}})
		rec := addLinuxServer(t, e.app)
		writeRemoteSnapshot(t, e.app, rec, testNow(), remoteWorkspaces(remoteWorkspace("api-bump", "github.com/bobcob7/buff-bear", "", false)))
		require.NoError(t, e.app.runList(t.Context(), &listOptions{envs: []string{"local", "linux-server"}}))
		assert.Equal(t, ""+
			"ID          ENV                      NAME   CREATED   SESSION   REPOS\n"+
			"fix-login   local                    -      2h ago    -         buff-bear@main\n"+
			"api-bump    linux-server (offline)   -      2h ago    -         repo@main\n", e.stdout.String())
	})
}

func TestFilterEntries(t *testing.T) {
	a := lifetime.Entry{Workspace: listedWorkspace("a")}
	b := lifetime.Entry{Workspace: workspace.Workspace{ID: "b"}}
	t.Run("no filter keeps everything", func(t *testing.T) {
		assert.Equal(t, []lifetime.Entry{a, b}, filterEntries([]lifetime.Entry{a, b}, nil))
	})
	t.Run("keeps workspaces with the repo", func(t *testing.T) {
		sp, err := repo.ParseSpec("buff-bear")
		require.NoError(t, err)
		assert.Equal(t, []lifetime.Entry{a}, filterEntries([]lifetime.Entry{a, b}, &sp))
	})
}

func TestHasRepo(t *testing.T) {
	ws := listedWorkspace("a")
	has := func(t *testing.T, spec string) bool {
		t.Helper()
		sp, err := repo.ParseSpec(spec)
		require.NoError(t, err)
		return hasRepo(&ws, &sp)
	}
	t.Run("by name", func(t *testing.T) {
		assert.True(t, has(t, "buff-bear"))
	})
	t.Run("at the ref checked out", func(t *testing.T) {
		assert.True(t, has(t, "buff-bear@main"))
	})
	t.Run("at another ref", func(t *testing.T) {
		assert.False(t, has(t, "buff-bear@v1.2.0"))
	})
	t.Run("another repo", func(t *testing.T) {
		assert.False(t, has(t, "api"))
	})
}

func TestRepoMatches(t *testing.T) {
	const id = "github.com/bobcob7/buff-bear"
	matches := func(t *testing.T, spec string) bool {
		t.Helper()
		sp, err := repo.ParseSpec(spec)
		require.NoError(t, err)
		return repoMatches(id, &sp)
	}
	t.Run("a name matches any owner", func(t *testing.T) {
		assert.True(t, matches(t, "buff-bear"))
	})
	t.Run("a name doesn't match a longer one", func(t *testing.T) {
		assert.False(t, matches(t, "bear"))
	})
	t.Run("owner/name", func(t *testing.T) {
		assert.True(t, matches(t, "bobcob7/buff-bear"))
	})
	t.Run("another owner", func(t *testing.T) {
		assert.False(t, matches(t, "someone/buff-bear"))
	})
	t.Run("a full id", func(t *testing.T) {
		assert.True(t, matches(t, "github.com/bobcob7/buff-bear"))
	})
	t.Run("another host", func(t *testing.T) {
		assert.False(t, matches(t, "gitlab.com/bobcob7/buff-bear"))
	})
	t.Run("a URL", func(t *testing.T) {
		assert.True(t, matches(t, "git@github.com:bobcob7/buff-bear.git"))
	})
}

func TestApp_listWorkspaces(t *testing.T) {
	t.Run("never null", func(t *testing.T) {
		app, _, _ := newTestApp()
		assert.Equal(t, []listWorkspaceJSON{}, app.listWorkspaces(nil, nil, nil))
	})
	t.Run("workspaces, then unknown directories", func(t *testing.T) {
		app, _, _ := newTestApp()
		got := app.listWorkspaces([]lifetime.Entry{{Workspace: listedWorkspace("a")}}, []string{"/cfg/workspaces/stray"}, nil)
		require.Len(t, got, 2)
		assert.Equal(t, "a", *got[0].ID)
		assert.Nil(t, got[0].Review)
		assert.Equal(t, listWorkspaceJSON{Path: "/cfg/workspaces/stray", Repos: []listRepoJSON{}}, got[1])
	})
	t.Run("a review workspace has its record", func(t *testing.T) {
		app, _, _ := newTestApp()
		app.paths = config.NewPaths(t.TempDir())
		rec := testRecord()
		require.NoError(t, os.MkdirAll(filepath.Join(app.paths.State, "a"), 0o750))
		require.NoError(t, record.Write(record.Path(app.paths.State, "a"), &rec))
		got := app.listWorkspaces([]lifetime.Entry{{Workspace: listedWorkspace("a")}}, nil, nil)
		require.NotNil(t, got[0].Review)
		assert.Equal(t, rec.Repo, got[0].Review.Repo)
		assert.Equal(t, 1, got[0].Review.Version)
	})
	t.Run("an unreadable record is a warning", func(t *testing.T) {
		app, _, _ := newTestApp()
		app.paths = config.NewPaths(t.TempDir())
		require.NoError(t, os.MkdirAll(filepath.Join(app.paths.State, "a"), 0o750))
		require.NoError(t, os.WriteFile(record.Path(app.paths.State, "a"), []byte("version = 99\n"), 0o600))
		got := app.listWorkspaces([]lifetime.Entry{{Workspace: listedWorkspace("a")}}, nil, nil)
		assert.Nil(t, got[0].Review)
		require.Len(t, app.warned, 1)
		assert.Contains(t, app.warned[0], "review record")
	})
}

func TestListWorkspace(t *testing.T) {
	t.Run("a workspace still being handed over has no session", func(t *testing.T) {
		got := listWorkspace(&lifetime.Entry{Workspace: listedWorkspace("a")})
		assert.Nil(t, got.Session)
		assert.Equal(t, "2026-10-19T10:00:00Z", *got.CreatedAt)
	})
	t.Run("no repos is an empty list", func(t *testing.T) {
		got := listWorkspace(&lifetime.Entry{Workspace: workspace.Workspace{ID: "a"}})
		assert.Equal(t, []listRepoJSON{}, got.Repos)
	})
}

func TestListSession_blocked(t *testing.T) {
	t.Run("a blocked session shows its reason and detail", func(t *testing.T) {
		got := listSession(&lifetime.Session{Kind: lifetime.KindAgent, ID: "x", State: lifetime.StateIdle, Blocked: &lifetime.Blocked{Reason: lifetime.BlockedApproval, Detail: "permission prompt"}})
		assert.Equal(t, &listBlockedJSON{Reason: "approval", Detail: "permission prompt"}, got.Blocked)
	})
	t.Run("an unblocked session has null", func(t *testing.T) {
		got := listSession(&lifetime.Session{Kind: lifetime.KindAgent, ID: "x", State: lifetime.StateIdle})
		assert.Nil(t, got.Blocked)
	})
}

func TestListSession(t *testing.T) {
	t.Run("none", func(t *testing.T) {
		assert.Nil(t, listSession(nil))
	})
	t.Run("an agent with a process", func(t *testing.T) {
		got := listSession(&lifetime.Session{Kind: lifetime.KindAgent, ID: "e8cdf5d8", State: lifetime.StateWorking, PID: 4242, Stale: new(true), Runner: lifetime.RunnerClaude, Model: "claude-sonnet-5-5"})
		data, err := json.Marshal(got)
		require.NoError(t, err)
		assert.JSONEq(t, `{"kind":"agent","id":"e8cdf5d8","state":"working","pid":4242,"stale":true,"runner":"claude","model":"claude-sonnet-5-5","ws_runner":null,"blocked":null}`, string(data))
	})
	t.Run("an agent that hasn't answered has no model", func(t *testing.T) {
		got := listSession(&lifetime.Session{Kind: lifetime.KindAgent, ID: "e8cdf5d8", State: lifetime.StateStarting, Runner: lifetime.RunnerClaude})
		data, err := json.Marshal(got)
		require.NoError(t, err)
		assert.JSONEq(t, `{"kind":"agent","id":"e8cdf5d8","state":"starting","pid":null,"stale":null,"runner":"claude","model":null,"ws_runner":null,"blocked":null}`, string(data))
	})
	t.Run("a ws runner's details", func(t *testing.T) {
		exit := "done"
		got := listSession(&lifetime.Session{
			Kind: lifetime.KindAgent, ID: "rn-3f2a9c1e", State: lifetime.StateIdle, Runner: lifetime.RunnerWS, Model: "qwen3.5:9b",
			WSRunner: &lifetime.RunnerInfo{Alias: "qwen9b", Endpoint: "fake-b", Step: 12, MaxSteps: 80, Usage: agent.Usage{Requests: 12, PromptTokens: 210344, CompletionTokens: 9120}, Exit: &exit, EndpointChanges: 1},
		})
		data, err := json.Marshal(got)
		require.NoError(t, err)
		assert.JSONEq(t, `{"kind":"agent","id":"rn-3f2a9c1e","state":"idle","pid":null,"stale":null,"runner":"ws","model":"qwen3.5:9b",
			"ws_runner":{"model_alias":"qwen9b","endpoint":"fake-b","step":12,"max_steps":80,"restarts":0,
			"usage":{"requests":12,"prompt_tokens":210344,"completion_tokens":9120},"mcp":[],"exit":"done","endpoint_changes":1},"blocked":null}`, string(data))
	})
	t.Run("a claude-headless child has claude_headless and a null ws_runner", func(t *testing.T) {
		got := listSession(&lifetime.Session{
			Kind: lifetime.KindAgent, ID: "rn-3f2a9c1e", State: lifetime.StateIdle, Runner: lifetime.RunnerClaudeHeadless, Model: "haiku",
			Headless: &lifetime.HeadlessInfo{
				ClaudeVersion: "2.1.337", Model: "haiku", ConfigDir: "/cfg/shared", ConfigDirMode: lifetime.ConfigDirWorkspace, Conversation: "0b6c5e8a-1c0f-4d57-9a6e-6b0e4d2f7a11", Turns: 3, CostUSD: 0.25, ProfileTokens: 6100,
				Usage: agent.Usage{Requests: 3, PromptTokens: 90, CompletionTokens: 12},
			},
		})
		data, err := json.Marshal(got)
		require.NoError(t, err)
		assert.JSONEq(t, `{"kind":"agent","id":"rn-3f2a9c1e","state":"idle","pid":null,"stale":null,"runner":"claude-headless","model":"haiku",
			"ws_runner":null,"claude_headless":{"claude_version":"2.1.337","model":"haiku","conversation_id":"0b6c5e8a-1c0f-4d57-9a6e-6b0e4d2f7a11","config_dir":"/cfg/shared","config_dir_mode":"workspace","turns":3,"profile_tokens":6100,
			"usage":{"requests":3,"prompt_tokens":90,"completion_tokens":12},"cost_usd":0.25},"blocked":null}`, string(data))
	})
	t.Run("a headless child on the shared dir says so and has a null config_dir", func(t *testing.T) {
		got := listClaudeHeadless(&lifetime.HeadlessInfo{ConfigDirMode: lifetime.ConfigDirShared})
		data, err := json.Marshal(got)
		require.NoError(t, err)
		assert.Contains(t, string(data), `"config_dir":null,"config_dir_mode":"shared"`)
	})
	t.Run("a shell", func(t *testing.T) {
		got := listSession(&lifetime.Session{Kind: lifetime.KindShell, State: lifetime.StateRunning})
		data, err := json.Marshal(got)
		require.NoError(t, err)
		assert.JSONEq(t, `{"kind":"shell","id":null,"state":"running","pid":null,"stale":null,"runner":null,"model":null,"ws_runner":null,"blocked":null}`, string(data))
	})
}

func TestApp_printList(t *testing.T) {
	t.Run("just the header with nothing to list", func(t *testing.T) {
		e := newListApp(nil, nil)
		e.app.printList(nil, false)
		assert.Equal(t, "ID   NAME   CREATED   SESSION   REPOS\n", e.stdout.String())
	})
}

func TestVisibleEntries(t *testing.T) {
	plain := lifetime.Entry{Workspace: workspace.Workspace{ID: "plain"}}
	hiddenPlain := lifetime.Entry{Workspace: workspace.Workspace{ID: "hidden-plain", Hidden: true}}
	hiddenRaised := lifetime.Entry{Workspace: workspace.Workspace{ID: "hidden-raised", Hidden: true}}
	none := func(*lifetime.Entry) bool { return false }
	raisedOnly := func(e *lifetime.Entry) bool { return e.Workspace.ID == "hidden-raised" }
	entries := []lifetime.Entry{plain, hiddenPlain, hiddenRaised}
	t.Run("all keeps everything and counts nothing", func(t *testing.T) {
		kept, hidden := visibleEntries(entries, true, none)
		assert.Equal(t, entries, kept)
		assert.Zero(t, hidden)
	})
	t.Run("a raised hidden run is kept without all", func(t *testing.T) {
		kept, hidden := visibleEntries(entries, false, raisedOnly)
		require.Len(t, kept, 2)
		assert.Equal(t, "plain", kept[0].Workspace.ID)
		assert.Equal(t, "hidden-raised", kept[1].Workspace.ID)
		assert.Equal(t, 1, hidden)
	})
	t.Run("a plain hidden workspace is left out and counted", func(t *testing.T) {
		kept, hidden := visibleEntries(entries, false, none)
		require.Len(t, kept, 1)
		assert.Equal(t, "plain", kept[0].Workspace.ID)
		assert.Equal(t, 2, hidden)
	})
}

func TestNameText(t *testing.T) {
	assert.Equal(t, "-", nameText("", false, loop.AttentionNone))
	assert.Equal(t, "x (hidden)", nameText("x", true, loop.AttentionNone))
	assert.Equal(t, "x (blocked)", nameText("x", true, loop.AttentionBlocked))
	assert.Equal(t, "x (needs attention)", nameText("x", false, loop.AttentionNeedsAttention))
}

// withLoopRun makes e's app keep its state in a temp dir, where workspace
// deps-bump is a loop run of loop deps-bump, with verdict as its recorded
// verdict unless it is "".
func withLoopRun(t *testing.T, e *mockedApp, verdict string) {
	t.Helper()
	e.app.paths = config.NewPaths(t.TempDir())
	e.app.loopData = loop.NewDataStore(e.app.paths.State)
	require.NoError(t, e.app.loopData.WriteRunMark("deps-bump", loop.RunMark{Loop: "deps-bump", StartedAt: testNow()}))
	if verdict == "" {
		return
	}
	require.NoError(t, machine.NewStore(e.app.paths.State).WriteResult("deps-bump", "deps-bump", &machine.Result{Verdict: verdict, RecordedAt: testNow()}, nil))
}

func TestApp_runListLoopRuns(t *testing.T) {
	run := func(state lifetime.State, hidden bool) lifetime.Entry {
		ws := listedWorkspace("deps-bump")
		ws.Name = "loop-deps-bump"
		ws.Hidden = hidden
		return lifetime.Entry{Workspace: ws, Session: &lifetime.Session{Kind: lifetime.KindAgent, ID: "s1", State: state, Stale: new(false)}}
	}
	t.Run("a hidden run that is blocked is listed without -a and not counted", func(t *testing.T) {
		e := newListApp([]lifetime.Entry{run(lifetime.StateIdle, true)}, nil)
		withLoopRun(t, e, "BLOCKED")
		e.app.global.json = true
		require.NoError(t, e.app.runList(t.Context(), &listOptions{}))
		var got listJSON
		require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &got))
		require.Len(t, got.Workspaces, 1)
		require.NotNil(t, got.Workspaces[0].LoopRun)
		assert.Equal(t, "deps-bump", got.Workspaces[0].LoopRun.Loop)
		require.NotNil(t, got.Workspaces[0].LoopRun.Attention)
		assert.Equal(t, "blocked", *got.Workspaces[0].LoopRun.Attention)
		assert.Contains(t, e.stdout.String(), `"blocked_at":"`+formatTime(testNow())+`"`, "when the verdict was recorded")
		assert.Zero(t, got.HiddenCount)
	})
	t.Run("a blocked run's name says so in the table", func(t *testing.T) {
		e := newListApp([]lifetime.Entry{run(lifetime.StateIdle, true)}, nil)
		withLoopRun(t, e, "BLOCKED")
		require.NoError(t, e.app.runList(t.Context(), &listOptions{}))
		assert.Contains(t, e.stdout.String(), "loop-deps-bump (blocked)")
	})
	t.Run("an idle run with no verdict needs attention", func(t *testing.T) {
		e := newListApp([]lifetime.Entry{run(lifetime.StateIdle, false)}, nil)
		withLoopRun(t, e, "")
		e.app.global.json = true
		require.NoError(t, e.app.runList(t.Context(), &listOptions{}))
		var got listJSON
		require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &got))
		require.Len(t, got.Workspaces, 1)
		require.NotNil(t, got.Workspaces[0].LoopRun.Attention)
		assert.Equal(t, "needs_attention", *got.Workspaces[0].LoopRun.Attention)
		assert.Contains(t, e.stdout.String(), `"blocked_at":null`, "nothing was recorded")
	})
	t.Run("a working run asks nothing", func(t *testing.T) {
		e := newListApp([]lifetime.Entry{run(lifetime.StateWorking, false)}, nil)
		withLoopRun(t, e, "BLOCKED")
		e.app.global.json = true
		require.NoError(t, e.app.runList(t.Context(), &listOptions{}))
		var got listJSON
		require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &got))
		require.Len(t, got.Workspaces, 1)
		require.NotNil(t, got.Workspaces[0].LoopRun)
		assert.Nil(t, got.Workspaces[0].LoopRun.Attention)
	})
	t.Run("a hidden run with nothing to ask is left out and counted", func(t *testing.T) {
		e := newListApp([]lifetime.Entry{run(lifetime.StateIdle, true)}, nil)
		withLoopRun(t, e, "PASS")
		e.app.global.json = true
		require.NoError(t, e.app.runList(t.Context(), &listOptions{}))
		assert.JSONEq(t, `{"workspaces":[],"hidden_count":1,"warnings":[]}`, e.stdout.String())
	})
}

func TestSessionText(t *testing.T) {
	t.Run("not recorded yet", func(t *testing.T) {
		assert.Equal(t, "-", sessionText(nil))
	})
	t.Run("a running shell", func(t *testing.T) {
		assert.Equal(t, "shell", sessionText(&lifetime.Session{Kind: lifetime.KindShell, State: lifetime.StateRunning}))
	})
	t.Run("a shell that can't be read", func(t *testing.T) {
		assert.Equal(t, "shell: unknown", sessionText(&lifetime.Session{Kind: lifetime.KindShell, State: lifetime.StateUnknown}))
	})
	t.Run("an agent", func(t *testing.T) {
		assert.Equal(t, "agent e8cdf5d8: idle", sessionText(&lifetime.Session{Kind: lifetime.KindAgent, ID: "e8cdf5d8", State: lifetime.StateIdle, Stale: new(false)}))
	})
	t.Run("a stale agent", func(t *testing.T) {
		assert.Equal(t, "agent e8cdf5d8: working, stale", sessionText(&lifetime.Session{Kind: lifetime.KindAgent, ID: "e8cdf5d8", State: lifetime.StateWorking, Stale: new(true)}))
	})
}

func TestReposText(t *testing.T) {
	t.Run("each repo's directory and ref", func(t *testing.T) {
		assert.Equal(t, "buff-bear@main, api@v2.1.0", reposText([]workspace.Repo{{Path: "buff-bear", Ref: "main"}, {Path: "api", Ref: "v2.1.0"}}))
	})
	t.Run("none", func(t *testing.T) {
		assert.Empty(t, reposText(nil))
	})
	t.Run("shows a root repo by its name, never as a dot", func(t *testing.T) {
		assert.Equal(t, "workspaces@main", reposText([]workspace.Repo{{ID: "github.com/bobcob7/workspaces", Path: ".", Ref: "main"}}))
	})
}

func TestAgo(t *testing.T) {
	t.Run("seconds", func(t *testing.T) {
		assert.Equal(t, "45s ago", ago(45*time.Second))
	})
	t.Run("minutes", func(t *testing.T) {
		assert.Equal(t, "20m ago", ago(20*time.Minute+30*time.Second))
	})
	t.Run("hours", func(t *testing.T) {
		assert.Equal(t, "47h ago", ago(47*time.Hour))
	})
	t.Run("days", func(t *testing.T) {
		assert.Equal(t, "3d ago", ago(72*time.Hour))
	})
	t.Run("in the future, after the clock went back", func(t *testing.T) {
		assert.Equal(t, "0s ago", ago(-time.Hour))
	})
}

func TestListSession_permissionPolicy(t *testing.T) {
	raw, err := json.Marshal(listSession(&lifetime.Session{Kind: lifetime.KindAgent, Runner: lifetime.RunnerClaudeHeadless, PermissionPolicy: "auto"}))
	require.NoError(t, err)
	assert.Contains(t, string(raw), `"permission_policy":"auto"`)
	raw, err = json.Marshal(listSession(&lifetime.Session{Kind: lifetime.KindAgent, Runner: lifetime.RunnerClaude}))
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "permission_policy", "an agent without a policy keeps its JSON")
}
