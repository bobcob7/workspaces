package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/wiki/projects"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// setTestWorkspaces makes the store list exactly list, and find each of them.
func setTestWorkspaces(e *mockedApp, list ...workspace.Workspace) {
	e.store.ListFunc = func() ([]workspace.Workspace, error) { return list, nil }
	e.store.FindFunc = func(arg string) (workspace.Workspace, error) {
		for _, ws := range list {
			if ws.ID == arg {
				return ws, nil
			}
		}
		return workspace.Workspace{}, workspace.ErrNotFound
	}
}

// makeTestState creates the state directory of workspace id.
func makeTestState(t *testing.T, e *mockedApp, id string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Join(e.app.paths.State, id), 0o700))
}

// registeredNames is the names of the projects in the registry.
func registeredNames(t *testing.T, e *mockedApp) []string {
	t.Helper()
	list, _, err := projects.List(e.app.paths.Wiki)
	require.NoError(t, err)
	names := []string{}
	for _, p := range list {
		names = append(names, p.Name)
	}
	return names
}

// wikiWorkspaceEntry is the entry of workspace id in out's workspaces.
func wikiWorkspaceEntry(t *testing.T, out map[string]any, id string) map[string]any {
	t.Helper()
	for _, item := range wikiItems(t, out, "workspaces") {
		entry := jsonObject(t, item)
		if entry["id"] == id {
			return entry
		}
	}
	require.Failf(t, "no workspace entry", "%s is not in %v", id, out["workspaces"])
	return nil
}

func TestApp_newWikiProjectCmd(t *testing.T) {
	t.Run("is hidden, with the list, add, set, clear and unset operations", func(t *testing.T) {
		e, _ := newWikiAgentApp(t)
		cmd := e.app.newWikiProjectCmd()
		assert.True(t, cmd.Hidden)
		names := []string{}
		for _, sub := range cmd.Commands() {
			names = append(names, sub.Name())
		}
		assert.ElementsMatch(t, []string{"list", "add", "set", "clear", "unset"}, names)
	})
}

func TestApp_wikiProjectSet(t *testing.T) {
	t.Run("sets the project, registers it, and prints the effective project", func(t *testing.T) {
		e, _ := newWikiAgentApp(t)
		makeTestState(t, e, "plan")
		code, out := runWiki(t, e, "project", "set", "plan", "infra")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, "plan", out["workspace"])
		project := jsonObject(t, out["project"])
		assert.Equal(t, "infra", project["name"])
		assert.Equal(t, "set", project["source"])
		assert.Nil(t, project["from"])
		assert.Equal(t, []string{"infra"}, registeredNames(t, e))
		tag, ok, err := projects.ReadTag(e.app.paths.State, "plan")
		require.NoError(t, err)
		require.True(t, ok)
		assert.Equal(t, "infra", tag.Project)
		assert.Equal(t, "set", tag.Source)
	})
	t.Run("an unknown workspace is workspace_not_found, and writes nothing", func(t *testing.T) {
		e, _ := newWikiAgentApp(t)
		code := runWikiErr(t, e, "project", "set", "ghost", "infra")
		assert.Equal(t, exitNotFound, code)
		assert.Equal(t, string(codeWorkspaceNotFound), errorCodeOf(t, e.stderr))
		assert.Empty(t, registeredNames(t, e))
	})
	t.Run("a bad name is wiki_invalid, and writes no tag", func(t *testing.T) {
		e, _ := newWikiAgentApp(t)
		code := runWikiErr(t, e, "project", "set", "plan", "Bad Name")
		assert.Equal(t, exitUsage, code)
		assert.Equal(t, string(codeWikiInvalid), errorCodeOf(t, e.stderr))
		_, ok, err := projects.ReadTag(e.app.paths.State, "plan")
		require.NoError(t, err)
		assert.False(t, ok)
	})
}

func TestApp_wikiProjectClearAndUnset(t *testing.T) {
	t.Run("clear gives the workspace no project, and says so", func(t *testing.T) {
		e, _ := newWikiAgentApp(t)
		tagPlanProject(t, e)
		code, out := runWiki(t, e, "project", "clear", "plan")
		require.Equal(t, exitOK, code, e.stderr.String())
		project := jsonObject(t, out["project"])
		assert.Equal(t, "", project["name"])
		assert.Equal(t, "cleared", project["source"])
		tag, ok, err := projects.ReadTag(e.app.paths.State, "plan")
		require.NoError(t, err)
		require.True(t, ok)
		assert.Equal(t, "cleared", tag.Source)
	})
	t.Run("unset removes the tag, so the workspace inherits again, and with no ancestor has none", func(t *testing.T) {
		e, _ := newWikiAgentApp(t)
		tagPlanProject(t, e)
		code, out := runWiki(t, e, "project", "unset", "plan")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Nil(t, out["project"])
		_, ok, err := projects.ReadTag(e.app.paths.State, "plan")
		require.NoError(t, err)
		assert.False(t, ok)
	})
	t.Run("unset of a workspace under a tagged ancestor shows the ancestor's project", func(t *testing.T) {
		e, _ := newWikiAgentApp(t)
		tagWorkspaceProject(t, e, "boss", "infra")
		tagPlanProject(t, e)
		code, out := runWiki(t, e, "project", "unset", "plan")
		require.Equal(t, exitOK, code, e.stderr.String())
		project := jsonObject(t, out["project"])
		assert.Equal(t, "infra", project["name"])
		assert.Equal(t, "ancestor", project["source"])
		assert.Equal(t, "boss", project["from"])
	})
}

func TestApp_wikiProjectList(t *testing.T) {
	t.Run("lists each project with its pages and the workspaces that set it, and every workspace's project", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		makeTestState(t, e, "plan")
		seedWiki(t, e, dir)
		code := runWikiErr(t, e, "project", "set", "plan", "infra")
		require.Equal(t, exitOK, code, e.stderr.String())
		code, out := runWiki(t, e, "project", "list")
		require.Equal(t, exitOK, code, e.stderr.String())
		entries := wikiItems(t, out, "projects")
		require.Len(t, entries, 1)
		entry := jsonObject(t, entries[0])
		assert.Equal(t, "infra", entry["name"])
		assert.Equal(t, float64(1), entry["pages"])
		members := wikiItems(t, entry, "workspaces")
		require.Len(t, members, 1)
		assert.Equal(t, map[string]any{"id": "plan", "name": "planner", "source": "set"}, jsonObject(t, members[0]))
		plan := wikiWorkspaceEntry(t, out, "plan")
		assert.Equal(t, "infra", plan["project"])
		assert.Equal(t, "set", plan["source"])
		boss := wikiWorkspaceEntry(t, out, "boss")
		assert.Nil(t, boss["project"])
		assert.Equal(t, "none", boss["source"])
		assert.Equal(t, []any{}, out["warnings"])
	})
	t.Run("an empty registry lists no projects", func(t *testing.T) {
		e, _ := newWikiAgentApp(t)
		code, out := runWiki(t, e, "project", "list")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, []any{}, out["projects"])
	})
}

func TestApp_wikiProjectAdd(t *testing.T) {
	t.Run("registers a project with its description", func(t *testing.T) {
		e, _ := newWikiAgentApp(t)
		code, out := runWiki(t, e, "project", "add", "infra", "--description", "Hosts")
		require.Equal(t, exitOK, code, e.stderr.String())
		project := jsonObject(t, out["project"])
		assert.Equal(t, "infra", project["name"])
		assert.Equal(t, "Hosts", project["description"])
		assert.NotEmpty(t, project["created_at"])
		assert.Equal(t, []string{"infra"}, registeredNames(t, e))
	})
	t.Run("a project already registered is wiki_exists", func(t *testing.T) {
		e, _ := newWikiAgentApp(t)
		require.Equal(t, exitOK, runMachine(t, e, "--json", "wiki", "project", "add", "infra"))
		code := runWikiErr(t, e, "project", "add", "infra")
		assert.Equal(t, exitRefused, code)
		assert.Equal(t, string(codeWikiExists), errorCodeOf(t, e.stderr))
	})
	t.Run("a bad name is wiki_invalid", func(t *testing.T) {
		e, _ := newWikiAgentApp(t)
		code := runWikiErr(t, e, "project", "add", "Bad Name")
		assert.Equal(t, exitUsage, code)
		assert.Equal(t, string(codeWikiInvalid), errorCodeOf(t, e.stderr))
	})
	t.Run("a description over 200 characters is wiki_invalid", func(t *testing.T) {
		e, _ := newWikiAgentApp(t)
		code := runWikiErr(t, e, "project", "add", "infra", "--description", strings.Repeat("x", 201))
		assert.Equal(t, exitUsage, code)
		assert.Equal(t, string(codeWikiInvalid), errorCodeOf(t, e.stderr))
	})
}

func TestApp_inheritProject(t *testing.T) {
	boss := workspace.Workspace{ID: "boss"}
	plan := workspace.Workspace{ID: "plan", Name: "planner", Parent: "boss"}
	t1 := workspace.Workspace{ID: "t1", Parent: "plan"}
	t.Run("gives the child its caller's project, from the caller", func(t *testing.T) {
		e, _ := newWikiAgentApp(t)
		setTestWorkspaces(e, boss, plan, t1)
		tagPlanProject(t, e)
		makeTestState(t, e, "t1")
		e.app.inheritProject("t1", "plan")
		tag, ok, err := projects.ReadTag(e.app.paths.State, "t1")
		require.NoError(t, err)
		require.True(t, ok)
		assert.Equal(t, projects.Tag{Project: "infra", Source: "inherited", From: "plan", SetAt: tag.SetAt}, tag)
		assert.Empty(t, e.app.warned)
	})
	t.Run("takes a grandparent's project through a caller with none, and names the caller", func(t *testing.T) {
		e, _ := newWikiAgentApp(t)
		setTestWorkspaces(e, boss, plan, t1)
		tagWorkspaceProject(t, e, "boss", "infra")
		makeTestState(t, e, "plan")
		makeTestState(t, e, "t1")
		e.app.inheritProject("t1", "plan")
		tag, ok, err := projects.ReadTag(e.app.paths.State, "t1")
		require.NoError(t, err)
		require.True(t, ok)
		assert.Equal(t, "infra", tag.Project)
		assert.Equal(t, "inherited", tag.Source)
		assert.Equal(t, "plan", tag.From)
	})
	t.Run("writes nothing when the caller has no project", func(t *testing.T) {
		e, _ := newWikiAgentApp(t)
		setTestWorkspaces(e, boss, plan, t1)
		makeTestState(t, e, "t1")
		e.app.inheritProject("t1", "plan")
		_, ok, err := projects.ReadTag(e.app.paths.State, "t1")
		require.NoError(t, err)
		assert.False(t, ok)
		assert.Empty(t, e.app.warned)
	})
	t.Run("writes nothing when the caller's project is cleared", func(t *testing.T) {
		e, _ := newWikiAgentApp(t)
		setTestWorkspaces(e, boss, plan, t1)
		makeTestState(t, e, "plan")
		require.NoError(t, e.app.clearProjectTag("plan"))
		makeTestState(t, e, "t1")
		e.app.inheritProject("t1", "plan")
		_, ok, err := projects.ReadTag(e.app.paths.State, "t1")
		require.NoError(t, err)
		assert.False(t, ok)
		assert.Empty(t, e.app.warned)
	})
	t.Run("a failed write is a warning, not an error", func(t *testing.T) {
		e, _ := newWikiAgentApp(t)
		setTestWorkspaces(e, boss, plan, t1)
		tagPlanProject(t, e)
		e.app.inheritProject("ghost", "plan")
		require.Len(t, e.app.warned, 1)
		assert.Contains(t, e.app.warned[0], "couldn't inherit the project for ghost")
	})
}

func TestApp_writeProjectFlag(t *testing.T) {
	t.Run("nil is no flag, and writes nothing", func(t *testing.T) {
		e, _ := newWikiAgentApp(t)
		makeTestState(t, e, "plan")
		e.app.writeProjectFlag("plan", nil)
		_, ok, err := projects.ReadTag(e.app.paths.State, "plan")
		require.NoError(t, err)
		assert.False(t, ok)
		assert.Empty(t, e.app.warned)
	})
	t.Run("an empty name clears the project", func(t *testing.T) {
		e, _ := newWikiAgentApp(t)
		makeTestState(t, e, "plan")
		empty := ""
		e.app.writeProjectFlag("plan", &empty)
		tag, ok, err := projects.ReadTag(e.app.paths.State, "plan")
		require.NoError(t, err)
		require.True(t, ok)
		assert.Equal(t, "cleared", tag.Source)
	})
	t.Run("a name sets the project and registers it", func(t *testing.T) {
		e, _ := newWikiAgentApp(t)
		makeTestState(t, e, "plan")
		name := "infra"
		e.app.writeProjectFlag("plan", &name)
		tag, ok, err := projects.ReadTag(e.app.paths.State, "plan")
		require.NoError(t, err)
		require.True(t, ok)
		assert.Equal(t, "set", tag.Source)
		assert.Equal(t, []string{"infra"}, registeredNames(t, e))
	})
	t.Run("a bad name is a warning, and writes no tag", func(t *testing.T) {
		e, _ := newWikiAgentApp(t)
		makeTestState(t, e, "plan")
		name := "Bad Name"
		e.app.writeProjectFlag("plan", &name)
		require.Len(t, e.app.warned, 1)
		assert.Contains(t, e.app.warned[0], "couldn't set the project of plan")
		_, ok, err := projects.ReadTag(e.app.paths.State, "plan")
		require.NoError(t, err)
		assert.False(t, ok)
	})
}

func TestCheckClaudeProject(t *testing.T) {
	t.Run("no flag is fine", func(t *testing.T) {
		assert.NoError(t, checkClaudeProject("", nil))
	})
	t.Run("a flag on a remote environment is usage", func(t *testing.T) {
		name := "infra"
		err := checkClaudeProject("linux-server", &name)
		require.Error(t, err)
		assert.Equal(t, codeUsage, asCLIError(err).code)
	})
	t.Run("an empty name, which clears, and a valid name are fine", func(t *testing.T) {
		empty, name := "", "infra"
		assert.NoError(t, checkClaudeProject("", &empty))
		assert.NoError(t, checkClaudeProject("", &name))
	})
	t.Run("a bad name is wiki_invalid", func(t *testing.T) {
		name := "Bad Name"
		err := checkClaudeProject("", &name)
		require.Error(t, err)
		assert.Equal(t, codeWikiInvalid, asCLIError(err).code)
	})
}

// runWikiErr runs ws --json wiki args, so a failure's error code is on stderr.
func runWikiErr(t *testing.T, e *mockedApp, args ...string) int {
	t.Helper()
	e.stderr.Reset()
	return runMachine(t, e, append([]string{"--json", "wiki"}, args...)...)
}

// testTagOf is the project tag of workspace id under state, and whether it has one.
func testTagOf(t *testing.T, state, id string) (projects.Tag, bool) {
	t.Helper()
	tag, ok, err := projects.ReadTag(state, id)
	require.NoError(t, err)
	return tag, ok
}
