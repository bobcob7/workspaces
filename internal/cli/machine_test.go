package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/artifact"
	"github.com/bobcob7/workspaces/internal/claude"
	"github.com/bobcob7/workspaces/internal/config"
	"github.com/bobcob7/workspaces/internal/envproto"
	"github.com/bobcob7/workspaces/internal/envscope"
	"github.com/bobcob7/workspaces/internal/lifetime"
	"github.com/bobcob7/workspaces/internal/lockfile"
	"github.com/bobcob7/workspaces/internal/machine"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// machineTree is the workspaces newMachineApp knows, oldest first: the
// caller plan, started by boss, with children a and hidden b, a's child
// a1, and plan's sibling other.
func machineTree() []workspace.Workspace {
	return []workspace.Workspace{
		{ID: "boss", Path: "/cfg/workspaces/boss"},
		{ID: "plan", Path: "/cfg/workspaces/plan", Parent: "boss"},
		{ID: "a", Path: "/cfg/workspaces/a", Parent: "plan"},
		{ID: "b", Path: "/cfg/workspaces/b", Parent: "plan", Hidden: true},
		{ID: "a1", Path: "/cfg/workspaces/a1", Parent: "a"},
		{ID: "other", Path: "/cfg/workspaces/other", Parent: "boss"},
	}
}

// newMachineApp is a test App run inside workspace plan, whose stores know
// machineTree, and whose lifetime manager removes each workspace alone.
func newMachineApp(t *testing.T) *mockedApp {
	t.Helper()
	e := newMockedApp()
	tree := machineTree()
	e.store.ListFunc = func() ([]workspace.Workspace, error) { return tree, nil }
	e.store.FindFunc = func(arg string) (workspace.Workspace, error) {
		for i := range tree {
			if tree[i].ID == arg || tree[i].Path == arg {
				return tree[i], nil
			}
		}
		return workspace.Workspace{}, workspace.ErrNotFound
	}
	e.store.ContainingFunc = func(string) (workspace.Workspace, error) { return tree[1], nil }
	e.app.getwd = func() (string, error) { return "/cfg/workspaces/plan/buff-bear", nil }
	e.app.paths = config.NewPaths(t.TempDir())
	e.lifetime.ListFunc = func(context.Context) (lifetime.Listing, error) {
		entries := make([]lifetime.Entry, 0, len(tree))
		for i := range tree {
			entries = append(entries, lifetime.Entry{Workspace: tree[i]})
		}
		return lifetime.Listing{Workspaces: entries, Unknown: []string{"/cfg/workspaces/junk"}}, nil
	}
	removeEach(e, func(ws *workspace.Workspace) (lifetime.Removed, error) {
		return lifetime.Removed{Workspace: *ws}, nil
	})
	return e
}

// outside makes e run outside every workspace.
func (e *mockedApp) outside() {
	e.store.ContainingFunc = func(string) (workspace.Workspace, error) {
		return workspace.Workspace{}, workspace.ErrNotFound
	}
}

// runMachine runs `ws args...` through the root command, as ws does, and
// returns its exit code.
func runMachine(t *testing.T, e *mockedApp, args ...string) int {
	t.Helper()
	return e.app.execute(t.Context(), e.app.newRootCmd(), args)
}

// rmResultIDs is the ids in a ws rm --json result.
func rmResultIDs(t *testing.T, out string) []string {
	t.Helper()
	var result struct {
		Workspaces []rmJSON `json:"workspaces"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &result))
	ids := []string{}
	for _, w := range result.Workspaces {
		ids = append(ids, w.ID)
	}
	return ids
}

func TestApp_newMachineCmd(t *testing.T) {
	app, _, _ := newTestApp()
	cmd := app.newMachineCmd()
	t.Run("is in the group for agents", func(t *testing.T) {
		assert.Equal(t, agentsGroup, cmd.GroupID)
	})
	t.Run("has spawn, result, wait, children, envs, logs, search, rm, roles, memory, review, progress, artifact, wiki, publish, send, ask, reply, inbox, withdraw, and hook", func(t *testing.T) {
		var names []string
		for _, sub := range cmd.Commands() {
			names = append(names, sub.Name())
		}
		assert.ElementsMatch(t, []string{"spawn", "result", "wait", "children", "envs", "logs", "search", "rm", "roles", "memory", "review", "progress", "artifact", "wiki", "publish", "published", "send", "ask", "reply", "inbox", "withdraw", "hook"}, names)
	})
	t.Run("refuses an unknown operation", func(t *testing.T) {
		requireUsageError(t, cmd.Args(cmd, []string{"nope"}))
	})
	t.Run("without an operation prints its help", func(t *testing.T) {
		app, stdout, _ := newTestApp()
		cmd := app.newMachineCmd()
		cmd.SetOut(stdout)
		require.NoError(t, cmd.RunE(cmd, nil))
		assert.Contains(t, stdout.String(), "spawn")
	})
}

func TestApp_newMachineSpawnCmd(t *testing.T) {
	app, _, _ := newTestApp()
	newCmd := func(t *testing.T, args ...string) (*cobra.Command, []string) {
		t.Helper()
		cmd := app.newMachineSpawnCmd()
		require.NoError(t, cmd.ParseFlags(args))
		return cmd, cmd.Flags().Args()
	}
	t.Run("has ws claude's flags but --parent", func(t *testing.T) {
		cmd := app.newMachineSpawnCmd()
		assertFlag(t, cmd, "name", "")
		assertFlag(t, cmd, "offline", "false")
		assertFlag(t, cmd, "hidden", "false")
		assert.Nil(t, cmd.Flags().Lookup("parent"))
	})
	t.Run("refuses a missing prompt", func(t *testing.T) {
		cmd, args := newCmd(t, "buff-bear")
		requireUsageError(t, cmd.Args(cmd, args))
		cmd, args = newCmd(t, "buff-bear", "--")
		requireUsageError(t, cmd.Args(cmd, args))
	})
	t.Run("refuses --settings after --", func(t *testing.T) {
		cmd, args := newCmd(t, "buff-bear", "--", "fix it", "--settings", "{}")
		requireUsageError(t, cmd.Args(cmd, args))
	})
	t.Run("accepts specs and a prompt", func(t *testing.T) {
		cmd, args := newCmd(t, "buff-bear", "--", "fix it", "--model", "opus")
		assert.NoError(t, cmd.Args(cmd, args))
	})
	t.Run("prints JSON without --json, with the caller as parent", func(t *testing.T) {
		e := newClaudeEnv(t)
		e.ws.Parent = "fix-login-d8efb24f"
		e.store.ContainingFunc = func(string) (workspace.Workspace, error) {
			return workspace.Workspace{ID: "fix-login-d8efb24f"}, nil
		}
		e.app.newStores = func(config.Paths, config.Config) stores {
			return stores{cache: stubCache(), workspaces: e.store, lifetime: stubLifetime(), loopData: e.app.loopData}
		}
		code := e.app.execute(t.Context(), e.app.newRootCmd(), []string{"machine", "spawn", "--name", "Fix Login", "buff-bear", "--", "fix it"})
		require.Equal(t, exitOK, code, e.stderr.String())
		require.Len(t, e.store.CreateCalls(), 1)
		assert.Equal(t, "fix-login-d8efb24f", e.store.CreateCalls()[0].Opts.Parent)
		assert.Equal(t, "Fix Login", e.store.CreateCalls()[0].Opts.Name)
		var got claudeResult
		require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &got))
		assert.Equal(t, "x", got.ID)
		require.NotNil(t, got.Parent)
		assert.Equal(t, "fix-login-d8efb24f", *got.Parent)
	})
}

func TestApp_newMachineChildrenCmd(t *testing.T) {
	app, _, _ := newTestApp()
	cmd := app.newMachineChildrenCmd()
	t.Run("has --all", func(t *testing.T) {
		assertFlag(t, cmd, "all", "false")
	})
	t.Run("takes no arguments", func(t *testing.T) {
		requireUsageError(t, cmd.Args(cmd, []string{"x"}))
	})
	t.Run("prints JSON without --json, without a removal pass first", func(t *testing.T) {
		e := newMachineApp(t)
		require.Equal(t, exitOK, runMachine(t, e, "machine", "children"), e.stderr.String())
		assert.True(t, json.Valid(e.stdout.Bytes()), e.stdout.String())
		assert.Empty(t, e.lifetime.SweepCalls())
	})
}

func TestApp_newMachineRmCmd(t *testing.T) {
	app, _, _ := newTestApp()
	cmd := app.newMachineRmCmd()
	t.Run("has --all, --dry-run, and --keep-children", func(t *testing.T) {
		assertFlag(t, cmd, "all", "false")
		assertFlag(t, cmd, "dry-run", "false")
		assertFlag(t, cmd, "keep-children", "false")
	})
	t.Run("needs workspaces or --all", func(t *testing.T) {
		cmd := app.newMachineRmCmd()
		requireUsageError(t, cmd.Args(cmd, nil))
		require.NoError(t, cmd.ParseFlags([]string{"--all"}))
		assert.NoError(t, cmd.Args(cmd, nil))
		requireUsageError(t, cmd.Args(cmd, []string{"a"}))
	})
	t.Run("prints JSON without --json, after the removal pass", func(t *testing.T) {
		e := newMachineApp(t)
		require.Equal(t, exitOK, runMachine(t, e, "machine", "rm", "--dry-run", "a"), e.stderr.String())
		assert.Len(t, e.lifetime.SweepCalls(), 1)
		assert.Equal(t, []string{"a"}, rmResultIDs(t, e.stdout.String()))
		assert.True(t, e.lifetime.RemoveTreeCalls()[0].Opts.DryRun)
	})
}

func TestIsAgentCommand(t *testing.T) {
	app, _, _ := newTestApp()
	root := app.newRootCmd()
	find := func(t *testing.T, args ...string) *cobra.Command {
		t.Helper()
		cmd, _, err := root.Find(args)
		require.NoError(t, err)
		return cmd
	}
	t.Run("machine and its commands are", func(t *testing.T) {
		assert.True(t, isAgentCommand(find(t, "machine")))
		assert.True(t, isAgentCommand(find(t, "machine", "rm")))
	})
	t.Run("the others aren't", func(t *testing.T) {
		assert.False(t, isAgentCommand(root))
		assert.False(t, isAgentCommand(find(t, "rm")))
		assert.False(t, isAgentCommand(find(t, "cache", "list")))
	})
}

func TestPromptAfterDash(t *testing.T) {
	newCmd := func(t *testing.T, args ...string) (*cobra.Command, []string) {
		t.Helper()
		cmd := &cobra.Command{Use: "spawn"}
		require.NoError(t, cmd.ParseFlags(args))
		return cmd, cmd.Flags().Args()
	}
	t.Run("accepts a prompt", func(t *testing.T) {
		cmd, args := newCmd(t, "buff-bear", "--", "fix it")
		assert.NoError(t, promptAfterDash(cmd, args))
	})
	t.Run("refuses no --", func(t *testing.T) {
		cmd, args := newCmd(t, "buff-bear")
		requireUsageError(t, promptAfterDash(cmd, args))
	})
	t.Run("refuses nothing after --", func(t *testing.T) {
		cmd, args := newCmd(t, "buff-bear", "--")
		requireUsageError(t, promptAfterDash(cmd, args))
	})
	t.Run("refuses a blank prompt", func(t *testing.T) {
		cmd, args := newCmd(t, "--", "  ")
		requireUsageError(t, promptAfterDash(cmd, args))
	})
}

func TestCheckMachineRmArgs(t *testing.T) {
	cmd := &cobra.Command{Use: "rm"}
	t.Run("workspaces", func(t *testing.T) {
		assert.NoError(t, checkMachineRmArgs(cmd, false, []string{"a"}))
	})
	t.Run("--all", func(t *testing.T) {
		assert.NoError(t, checkMachineRmArgs(cmd, true, nil))
	})
	t.Run("neither", func(t *testing.T) {
		requireUsageError(t, checkMachineRmArgs(cmd, false, nil))
	})
	t.Run("both", func(t *testing.T) {
		requireUsageError(t, checkMachineRmArgs(cmd, true, []string{"a"}))
	})
}

func TestApp_caller(t *testing.T) {
	t.Run("the workspace containing the working directory", func(t *testing.T) {
		e := newMachineApp(t)
		id, err := e.app.caller()
		require.NoError(t, err)
		assert.Equal(t, "plan", id)
		assert.Equal(t, "/cfg/workspaces/plan/buff-bear", e.store.ContainingCalls()[0].Dir)
	})
	t.Run("outside_workspace outside one", func(t *testing.T) {
		e := newMachineApp(t)
		e.outside()
		_, err := e.app.caller()
		requireCode(t, codeOutsideWorkspace, err)
		assert.ErrorIs(t, err, errOutsideWorkspace)
	})
	t.Run("a working directory that can't be read", func(t *testing.T) {
		e := newMachineApp(t)
		e.app.getwd = func() (string, error) { return "", errTest }
		_, err := e.app.caller()
		assert.ErrorIs(t, err, errTest)
	})
}

func TestApp_runMachineSpawn_artifactHints(t *testing.T) {
	e := roleSpawnEnv(t)
	e.app.now = testNow
	rec, err := e.app.artifactStore().Add(t.Context(), &artifact.NewArtifact{Name: "login.txt", Data: []byte("hi"), By: artifact.Person()})
	require.NoError(t, err)
	opts := roleSpawnOptions()
	opts.vars = []string{"TASK=fix @artifact:" + rec.ID, "TASKS=t.md", "BASE=feat/x", "BRANCH=feat/x-t1"}
	require.NoError(t, e.app.runMachineSpawn(t.Context(), opts))
	args := e.claude.StartCalls()[0].Opts.Args
	require.NotEmpty(t, args)
	assert.True(t, strings.HasSuffix(args[0], artifact.HintLine([]string{rec.ID})), args[0])
}

func TestApp_runMachineSpawn(t *testing.T) {
	t.Run("is ws claude with the caller as parent", func(t *testing.T) {
		e := newClaudeEnv(t)
		e.store.ContainingFunc = func(string) (workspace.Workspace, error) {
			return workspace.Workspace{ID: "fix-login-d8efb24f"}, nil
		}
		e.app.global.json = true
		require.NoError(t, e.app.runMachineSpawn(t.Context(), spawnOptions("fix it")))
		require.Len(t, e.store.CreateCalls(), 1)
		assert.Equal(t, "fix-login-d8efb24f", e.store.CreateCalls()[0].Opts.Parent)
		assert.Equal(t, []string{"fix it"}, e.claude.StartCalls()[0].Opts.Args)
	})
	t.Run("never attaches, even to an idle session on a terminal", func(t *testing.T) {
		e := newClaudeEnv(t)
		e.idle()
		e.app.interactive = true
		e.store.ContainingFunc = func(string) (workspace.Workspace, error) {
			return workspace.Workspace{ID: "fix-login-d8efb24f"}, nil
		}
		e.app.newStores = func(config.Paths, config.Config) stores {
			return stores{cache: stubCache(), workspaces: e.store, lifetime: stubLifetime(), loopData: e.app.loopData}
		}
		code := e.app.execute(t.Context(), e.app.newRootCmd(), []string{"machine", "spawn", "--", "fix it"})
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Empty(t, e.claude.AttachCalls())
	})
	t.Run("outside a workspace, creates nothing", func(t *testing.T) {
		e := newClaudeEnv(t)
		err := e.app.runMachineSpawn(t.Context(), spawnOptions("fix it"))
		requireCode(t, codeOutsideWorkspace, err)
		assert.Empty(t, e.store.CreateCalls())
		assert.Empty(t, e.claude.CheckCalls())
	})
	t.Run("with a role, renders its prompt and records the role", func(t *testing.T) {
		e := roleSpawnEnv(t)
		e.app.global.json = true
		require.NoError(t, e.app.runMachineSpawn(t.Context(), roleSpawnOptions()))
		require.Len(t, e.claude.StartCalls(), 1)
		args := e.claude.StartCalls()[0].Opts.Args
		require.Len(t, args, 5)
		assert.Contains(t, args[0], "feat/x-t1")
		assert.Contains(t, args[0], "ws machine result PASS")
		assert.Equal(t, []string{"--model", "haiku", "--permission-mode", "auto"}, args[1:])
		assert.Contains(t, e.stdout.String(), `"role":"implementer"`)
		rec, err := machine.NewStore(e.app.paths.State).Read("boss", "x")
		require.NoError(t, err)
		require.NotNil(t, rec.Spawn)
		assert.Equal(t, "implementer", rec.Spawn.Role)
		assert.Equal(t, "haiku", rec.Spawn.Model)
		assert.Equal(t, []string{"PASS"}, rec.Spawn.Pass)
		assert.Equal(t, []string{"FAIL"}, rec.Spawn.Fail)
		assert.Equal(t, map[string]string{"TASK": "T1", "TASKS": "t.md", "BASE": "feat/x", "BRANCH": "feat/x-t1"}, rec.Spawn.Vars)
		assert.Equal(t, []string{"plan", "boss"}, rec.Spawn.Ancestors)
	})
	t.Run("with a role, the result names the Claude runner and the role's model", func(t *testing.T) {
		e := roleSpawnEnv(t)
		e.app.global.json = true
		require.NoError(t, e.app.runMachineSpawn(t.Context(), roleSpawnOptions()))
		assert.Contains(t, e.stdout.String(), `"runner":"claude","model":"haiku","ws_runner":null`)
	})
	t.Run("a --model after -- is the model the child started with", func(t *testing.T) {
		e := roleSpawnEnv(t)
		e.app.global.json = true
		opts := roleSpawnOptions()
		opts.claudeArgs = []string{"Fix item 1.", "--model", "opus"}
		require.NoError(t, e.app.runMachineSpawn(t.Context(), opts))
		assert.Contains(t, e.stdout.String(), `"model":"opus"`)
	})
	t.Run("with a role, the prompt after -- follows the rendered prompt", func(t *testing.T) {
		e := roleSpawnEnv(t)
		opts := roleSpawnOptions()
		opts.claudeArgs = []string{"Fix item 1.", "--model", "opus"}
		require.NoError(t, e.app.runMachineSpawn(t.Context(), opts))
		args := e.claude.StartCalls()[0].Opts.Args
		assert.True(t, strings.HasSuffix(args[0], "\n\nFix item 1."), args[0])
		assert.Equal(t, []string{"--model", "haiku", "--permission-mode", "auto", "--model", "opus"}, args[1:])
	})
	t.Run("with a role, a refusal creates nothing", func(t *testing.T) {
		cases := []struct {
			name string
			code errorCode
			edit func(*machineSpawnOptions)
		}{
			{"--var without --role", codeUsage, func(o *machineSpawnOptions) { o.role, o.vars = "", []string{"TASK=T1"} }},
			{"a var the role doesn't have", codeUsage, func(o *machineSpawnOptions) { o.vars = append(o.vars, "NOPE=1") }},
			{"a var given twice", codeUsage, func(o *machineSpawnOptions) { o.vars = append(o.vars, "TASK=T2") }},
			{"a var missing", codeUsage, func(o *machineSpawnOptions) { o.vars = o.vars[:3] }},
			{"an unknown role", codeRoleUnknown, func(o *machineSpawnOptions) { o.role = "nope" }},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				e := roleSpawnEnv(t)
				opts := roleSpawnOptions()
				tc.edit(opts)
				requireCode(t, tc.code, e.app.runMachineSpawn(t.Context(), opts))
				assert.Empty(t, e.store.CreateCalls())
			})
		}
	})
	t.Run("without a role, the result says role null and records nothing", func(t *testing.T) {
		e := roleSpawnEnv(t)
		e.app.global.json = true
		require.NoError(t, e.app.runMachineSpawn(t.Context(), spawnOptions("fix it")))
		assert.Contains(t, e.stdout.String(), `"role":null`)
		assert.Contains(t, e.stdout.String(), `"runner":"claude","model":null,"ws_runner":null`)
		_, err := os.Stat(filepath.Join(e.app.paths.State, "boss", "machine", "x", "spawn.toml"))
		assert.ErrorIs(t, err, os.ErrNotExist)
	})
	t.Run("a record that can't be written is a warning, and the child starts", func(t *testing.T) {
		e := roleSpawnEnv(t)
		e.app.global.json = true
		require.NoError(t, os.MkdirAll(e.app.paths.State, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(e.app.paths.State, "boss"), nil, 0o644))
		require.NoError(t, e.app.runMachineSpawn(t.Context(), roleSpawnOptions()))
		require.Len(t, e.claude.StartCalls(), 1)
		assert.Contains(t, e.stdout.String(), "couldn't record role implementer for x")
	})
	t.Run("scope without a grant spawns locally and writes no scope.json", func(t *testing.T) {
		e := roleSpawnEnv(t)
		e.app.global.json = true
		require.NoError(t, e.app.runMachineSpawn(t.Context(), spawnOptions("fix it")))
		require.Len(t, e.store.CreateCalls(), 1)
		_, err := os.Stat(envscope.Path(e.app.paths.State, "x"))
		require.ErrorIs(t, err, os.ErrNotExist)
		assert.NotContains(t, e.stdout.String(), "environment")
	})
	t.Run("scope --env out of scope is environment_out_of_scope", func(t *testing.T) {
		e := roleSpawnEnv(t)
		host := serveScopeHost(t, e.app, scopeOK(t, nil))
		opts := spawnOptions("fix it")
		opts.target = linuxRef.Name
		err := e.app.runMachineSpawn(t.Context(), opts)
		requireCode(t, codeEnvironmentOutOfScope, err)
		assert.Equal(t, map[string]any{"environment": "linux", "allowed": []string{"local"}}, errorDetails(t, err))
		assert.Empty(t, e.store.CreateCalls())
		assert.Empty(t, host.Calls())
	})
	t.Run("scope --env-scope wider than the caller's is refused", func(t *testing.T) {
		e := roleSpawnEnv(t)
		host := serveScopeHost(t, e.app, scopeOK(t, nil))
		writeCallerScope(t, e.app.paths.State, linuxRef)
		opts := spawnOptions("fix it")
		opts.narrow = []string{linuxRef.Name, winRef.Name}
		err := e.app.runMachineSpawn(t.Context(), opts)
		requireCode(t, codeEnvironmentOutOfScope, err)
		assert.Equal(t, "win-rig", errorDetails(t, err)["environment"])
		assert.Empty(t, e.store.CreateCalls())
		assert.Empty(t, host.Calls())
	})
	t.Run("scope --env-scope wider than the caller's is refused for a remote target", func(t *testing.T) {
		e := roleSpawnEnv(t)
		host := serveScopeHost(t, e.app, scopeOK(t, nil))
		writeCallerScope(t, e.app.paths.State, linuxRef)
		opts := spawnOptions("fix it")
		opts.target = linuxRef.Name
		opts.narrow = []string{winRef.Name}
		err := e.app.runMachineSpawn(t.Context(), opts)
		requireCode(t, codeEnvironmentOutOfScope, err)
		assert.Equal(t, "win-rig", errorDetails(t, err)["environment"])
		assert.Empty(t, host.Calls())
	})
	t.Run("scope ignores a default_scope edited in config.toml", func(t *testing.T) {
		e := roleSpawnEnv(t)
		host := serveScopeHost(t, e.app, scopeOK(t, nil))
		e.app.config.Environments.DefaultScope = []string{linuxRef.Name}
		opts := spawnOptions("fix it")
		opts.target = linuxRef.Name
		requireCode(t, codeEnvironmentOutOfScope, e.app.runMachineSpawn(t.Context(), opts))
		assert.Empty(t, e.store.CreateCalls())
		assert.Empty(t, host.Calls())
	})
	t.Run("scope ignores environment variables", func(t *testing.T) {
		e := roleSpawnEnv(t)
		host := serveScopeHost(t, e.app, scopeOK(t, nil))
		e.app.environ = append(e.app.environ, "WS_ENV_SCOPE=linux", "WS_SCOPE=linux", "WS_ENVIRONMENT=linux")
		opts := spawnOptions("fix it")
		opts.target = linuxRef.Name
		requireCode(t, codeEnvironmentOutOfScope, e.app.runMachineSpawn(t.Context(), opts))
		assert.Empty(t, e.store.CreateCalls())
		assert.Empty(t, host.Calls())
	})
	t.Run("scope --env in scope calls scope spawn", func(t *testing.T) {
		e := roleSpawnEnv(t)
		e.app.global.json = true
		writeCallerScope(t, e.app.paths.State, linuxRef)
		host := serveScopeHost(t, e.app, scopeOK(t, map[string]any{
			"id": "x", "session": "e8cdf5d8", "path": "/cfg/workspaces/x", "parent": nil, "repos": []any{},
			"warnings": []string{}, "runner": "claude", "model": nil, "ws_runner": nil, "scope": []string{"local", "linux"},
		}))
		opts := roleSpawnOptions()
		opts.target = linuxRef.Name
		require.NoError(t, e.app.runMachineSpawn(t.Context(), opts))
		assert.Empty(t, e.store.CreateCalls())
		calls := host.Calls()
		require.Len(t, calls, 1)
		assert.Equal(t, envscope.Local, calls[0].caller)
		assert.Equal(t, "spawn", calls[0].op)
		var args envproto.ScopeSpawnArgs
		require.NoError(t, json.Unmarshal(calls[0].args, &args))
		require.NotNil(t, args.Workspace)
		assert.Equal(t, "plan", *args.Workspace)
		assert.Equal(t, []string{"boss"}, args.Ancestors)
		assert.ElementsMatch(t, []string{envscope.Local, linuxRef.ID}, args.Scope)
		assert.Equal(t, "linux", args.Target)
		assert.Nil(t, args.Create.Parent)
		require.NotNil(t, args.Spawn)
		assert.Equal(t, "implementer", args.Spawn.Role)
		out := decodeJSONObject(t, e.stdout)
		assert.Equal(t, "linux", out["environment"])
		assert.Equal(t, []any{"local", "linux"}, out["scope"])
	})
	t.Run("an @artifact prompt for the environment is checked, and an unknown reference is artifact_unknown", func(t *testing.T) {
		e := roleSpawnEnv(t)
		e.app.global.json = true
		writeCallerScope(t, e.app.paths.State, linuxRef)
		serveScopeHost(t, e.app, scopeOK(t, map[string]any{
			"id": "x", "session": "e8cdf5d8", "path": "/cfg/workspaces/x", "parent": nil, "repos": []any{},
			"warnings": []string{}, "runner": "claude", "model": nil, "ws_runner": nil, "scope": []string{"local", "linux"},
		}))
		opts := spawnOptions("fix @artifact:art-00000000")
		opts.target = linuxRef.Name
		requireCode(t, codeArtifactUnknown, e.app.runMachineSpawn(t.Context(), opts))
	})
	t.Run("a role routed to ws by config creates a runner on the environment", func(t *testing.T) {
		e := roleSpawnEnv(t)
		e.app.config = loadRunnerConfig(t, runnerToml+"\n[runner.roles.implementer]\nrunner = \"ws\"\n")
		writeCallerScope(t, e.app.paths.State, linuxRef)
		host := serveScopeHost(t, e.app, scopeOK(t, map[string]any{
			"id": "x", "session": "e8cdf5d8", "path": "/cfg/workspaces/x", "parent": nil, "repos": []any{},
			"warnings": []string{}, "runner": "ws", "model": nil, "ws_runner": nil, "scope": []string{"local", "linux"},
		}))
		opts := roleSpawnOptions()
		opts.target = linuxRef.Name
		require.NoError(t, e.app.runMachineSpawn(t.Context(), opts))
		calls := host.Calls()
		require.Len(t, calls, 1)
		var args envproto.ScopeSpawnArgs
		require.NoError(t, json.Unmarshal(calls[0].args, &args))
		assert.Equal(t, envproto.KindRunner, args.Create.Kind)
	})
	t.Run("scope a local child inherits the caller's scope", func(t *testing.T) {
		e := roleSpawnEnv(t)
		writeCallerScope(t, e.app.paths.State, linuxRef, winRef)
		require.NoError(t, e.app.runMachineSpawn(t.Context(), spawnOptions("fix it")))
		scope, file := scopeFileOf(t, e.app.paths.State, "x")
		assert.Equal(t, "inherited", file.Source)
		assert.Equal(t, []string{"local", "linux", "win-rig"}, scope.Names())
	})
	t.Run("scope a local child narrows to --env-scope", func(t *testing.T) {
		e := roleSpawnEnv(t)
		writeCallerScope(t, e.app.paths.State, linuxRef, winRef)
		opts := spawnOptions("fix it")
		opts.narrow = []string{linuxRef.Name}
		require.NoError(t, e.app.runMachineSpawn(t.Context(), opts))
		scope, file := scopeFileOf(t, e.app.paths.State, "x")
		assert.Equal(t, "narrowed", file.Source)
		assert.Equal(t, []string{"local", "linux"}, scope.Names())
	})
}

// implementerVars are the --var flags for the built-in implementer role.
var implementerVars = []string{"TASK=T1", "TASKS=t.md", "BASE=feat/x", "BRANCH=feat/x-t1"}

// roleSpawnOptions is ws machine spawn --role implementer for implementerVars
// with buff-bear, and no prompt after --.
func roleSpawnOptions() *machineSpawnOptions {
	opts := spawnOptions()
	opts.role = "implementer"
	opts.vars = implementerVars
	return opts
}

// spawnOptions is ws machine spawn with buff-bear and claudeArgs, and no role.
func spawnOptions(claudeArgs ...string) *machineSpawnOptions {
	var opts machineSpawnOptions
	opts.specs = []string{"buff-bear"}
	opts.claudeArgs = claudeArgs
	return &opts
}

// roleSpawnEnv is a claude env run inside plan, under boss, where the new
// workspace is x: so x's root is boss, and its ancestors are plan and boss.
// Its state directory is a fresh one.
func roleSpawnEnv(t *testing.T) *claudeEnv {
	t.Helper()
	e := newClaudeEnv(t)
	e.app.paths = config.NewPaths(t.TempDir())
	tree := []workspace.Workspace{
		{ID: "boss", Path: "/cfg/workspaces/boss"},
		{ID: "plan", Path: "/cfg/workspaces/plan", Parent: "boss"},
		{ID: "x", Path: "/cfg/workspaces/x", Parent: "plan"},
	}
	e.store.ListFunc = func() ([]workspace.Workspace, error) { return tree, nil }
	e.store.FindFunc = func(arg string) (workspace.Workspace, error) {
		for i := range tree {
			if tree[i].ID == arg {
				return tree[i], nil
			}
		}
		return workspace.Workspace{}, workspace.ErrNotFound
	}
	e.store.ContainingFunc = func(string) (workspace.Workspace, error) {
		return workspace.Workspace{ID: "plan"}, nil
	}
	return e
}

func TestApp_runMachineSpawn_peerTools(t *testing.T) {
	t.Run("a child with no role has no SendMessage or ListAgents", func(t *testing.T) {
		e := roleSpawnEnv(t)
		require.NoError(t, e.app.runMachineSpawn(t.Context(), spawnOptions("fix it")))
		require.Len(t, e.claude.StartCalls(), 1)
		assert.Equal(t, []string{"SendMessage", "ListAgents", "AskUserQuestion"}, e.claude.StartCalls()[0].Opts.DisallowedTools)
	})
	t.Run("a role's child has no SendMessage or ListAgents unless the role sets claude_send_message", func(t *testing.T) {
		e := roleSpawnEnv(t)
		require.NoError(t, e.app.runMachineSpawn(t.Context(), roleSpawnOptions()))
		require.Len(t, e.claude.StartCalls(), 1)
		assert.Equal(t, []string{"SendMessage", "ListAgents", "AskUserQuestion"}, e.claude.StartCalls()[0].Opts.DisallowedTools)
	})
	t.Run("a role that sets claude_send_message keeps SendMessage and ListAgents", func(t *testing.T) {
		e := roleSpawnEnv(t)
		cfg := testConfig()
		cfg.Runner.Roles = map[string]config.RunnerRole{"implementer": {ClaudeSendMessage: true}}
		e.app.config = cfg
		require.NoError(t, e.app.runMachineSpawn(t.Context(), roleSpawnOptions()))
		require.Len(t, e.claude.StartCalls(), 1)
		assert.Equal(t, []string{"AskUserQuestion"}, e.claude.StartCalls()[0].Opts.DisallowedTools)
	})
}

func TestApp_runMachineSpawn_remotePeerTools(t *testing.T) {
	spawnRemote := func(t *testing.T, e *claudeEnv, opts *machineSpawnOptions) envproto.CreateArgs {
		t.Helper()
		e.app.global.json = true
		writeCallerScope(t, e.app.paths.State, linuxRef)
		host := serveScopeHost(t, e.app, scopeOK(t, map[string]any{
			"id": "x", "session": "e8cdf5d8", "path": "/cfg/workspaces/x", "parent": nil, "repos": []any{},
			"warnings": []string{}, "runner": "claude", "model": nil, "ws_runner": nil, "scope": []string{"local", "linux"},
		}))
		opts.target = linuxRef.Name
		require.NoError(t, e.app.runMachineSpawn(t.Context(), opts))
		calls := host.Calls()
		require.Len(t, calls, 1)
		var args envproto.ScopeSpawnArgs
		require.NoError(t, json.Unmarshal(calls[0].args, &args))
		return args.Create
	}
	t.Run("a remote child with no role leaves peer_tools absent, so the environment disallows them", func(t *testing.T) {
		create := spawnRemote(t, roleSpawnEnv(t), spawnOptions("fix it"))
		assert.Nil(t, create.PeerTools)
	})
	t.Run("a remote role's child leaves peer_tools absent unless the role sets claude_send_message", func(t *testing.T) {
		create := spawnRemote(t, roleSpawnEnv(t), roleSpawnOptions())
		assert.Nil(t, create.PeerTools)
	})
	t.Run("a remote child of a role that sets claude_send_message carries peer_tools true", func(t *testing.T) {
		e := roleSpawnEnv(t)
		cfg := testConfig()
		cfg.Runner.Roles = map[string]config.RunnerRole{"implementer": {ClaudeSendMessage: true}}
		e.app.config = cfg
		create := spawnRemote(t, e, roleSpawnOptions())
		require.NotNil(t, create.PeerTools)
		assert.True(t, *create.PeerTools)
	})
}

func TestClaudeModel(t *testing.T) {
	t.Run("no --model is no model", func(t *testing.T) {
		assert.Empty(t, claudeModel([]string{"fix it", "--permission-mode", "auto"}))
	})
	t.Run("the model after --model", func(t *testing.T) {
		assert.Equal(t, "haiku", claudeModel([]string{"p", "--model", "haiku"}))
	})
	t.Run("--model= is the same", func(t *testing.T) {
		assert.Equal(t, "sonnet", claudeModel([]string{"p", "--model=sonnet"}))
	})
	t.Run("the last one wins", func(t *testing.T) {
		assert.Equal(t, "opus", claudeModel([]string{"p", "--model", "haiku", "--model", "opus"}))
	})
	t.Run("a trailing --model names nothing", func(t *testing.T) {
		assert.Empty(t, claudeModel([]string{"p", "--model"}))
	})
}

func TestMachineSpawnArgs(t *testing.T) {
	app, _, _ := newTestApp()
	validate := func(t *testing.T, args ...string) error {
		t.Helper()
		cmd := app.newMachineSpawnCmd()
		require.NoError(t, cmd.ParseFlags(args))
		return cmd.Args(cmd, cmd.Flags().Args())
	}
	t.Run("without --role, needs a prompt after --", func(t *testing.T) {
		requireUsageError(t, validate(t, "buff-bear"))
		requireUsageError(t, validate(t, "buff-bear", "--"))
		assert.NoError(t, validate(t, "buff-bear", "--", "fix it"))
	})
	t.Run("with --role, the prompt is optional", func(t *testing.T) {
		assert.NoError(t, validate(t, "--role", "implementer", "buff-bear"))
		assert.NoError(t, validate(t, "--role", "implementer", "buff-bear", "--"))
	})
	t.Run("refuses --settings after -- either way", func(t *testing.T) {
		requireUsageError(t, validate(t, "--role", "implementer", "buff-bear", "--", "", "--settings", "{}"))
		requireUsageError(t, validate(t, "buff-bear", "--", "fix it", "--settings", "{}"))
	})
}

func TestApp_spawnRole(t *testing.T) {
	app, _, _ := newTestApp()
	app.paths = config.NewPaths(t.TempDir())
	t.Run("renders the prompt and sets claude's arguments", func(t *testing.T) {
		opts := roleSpawnOptions()
		opts.claudeArgs = []string{"", "--effort", "high"}
		ro, vars, err := app.spawnRole(opts)
		require.NoError(t, err)
		assert.Equal(t, "implementer", ro.Name)
		assert.Equal(t, "T1", vars["TASK"])
		assert.NotContains(t, opts.claudeArgs[0], "--effort")
		assert.Equal(t, []string{"--model", "haiku", "--permission-mode", "auto", "--effort", "high"}, opts.claudeArgs[1:])
	})
	t.Run("an unknown role is role_unknown", func(t *testing.T) {
		_, _, err := app.spawnRole(&machineSpawnOptions{role: "nope"})
		requireCode(t, codeRoleUnknown, err)
	})
	t.Run("a bad var is usage", func(t *testing.T) {
		opts := roleSpawnOptions()
		opts.vars = []string{"TASK"}
		_, _, err := app.spawnRole(opts)
		requireUsageError(t, err)
	})
	t.Run("a prompt that doesn't render is usage", func(t *testing.T) {
		opts := roleSpawnOptions()
		opts.vars = implementerVars[:3]
		_, _, err := app.spawnRole(opts)
		requireUsageError(t, err)
	})
}

func TestApp_runMachineChildren(t *testing.T) {
	ids := func(t *testing.T, out string) []string {
		t.Helper()
		var got listJSON
		require.NoError(t, json.Unmarshal([]byte(out), &got))
		var ids []string
		for _, w := range got.Workspaces {
			require.NotNil(t, w.ID)
			ids = append(ids, *w.ID)
		}
		return ids
	}
	t.Run("a local child's rollup includes its remote descendants", func(t *testing.T) {
		e := newMachineApp(t)
		e.app.global.json = true
		writeCallerScope(t, e.app.paths.State, linuxRef)
		require.NoError(t, machine.NewStore(e.app.paths.State).WriteProgress("boss", "a", &machine.Progress{Total: 1}))
		child := remoteHelperChild(t)
		child.Parent = "a"
		child.Rollup = &envproto.ScopeRollup{Total: 2, Done: 1}
		serveChildHost(t, e, []envproto.ScopeChild{child}, helperAnswer(t, remoteHelperRecord(t)))
		require.NoError(t, e.app.runMachineChildren(t.Context(), false))
		var got machineChildrenJSON
		require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &got))
		require.NotNil(t, got.Workspaces[0].ID)
		require.Equal(t, "a", *got.Workspaces[0].ID)
		require.NotNil(t, got.Workspaces[0].Rollup)
		assert.Equal(t, 3, got.Workspaces[0].Rollup.Total)
		assert.Equal(t, 1, got.Workspaces[0].Rollup.Done)
	})
	t.Run("a remote child's rollup is the controller's", func(t *testing.T) {
		e := newMachineApp(t)
		e.app.global.json = true
		writeCallerScope(t, e.app.paths.State, linuxRef)
		child := remoteHelperChild(t)
		child.Rollup = &envproto.ScopeRollup{Total: 2, Done: 1}
		record := remoteHelperRecord(t)
		record.Rollup = json.RawMessage(`{"total":3,"done":2,"fraction":0.6666666666666666}`)
		serveChildHost(t, e, []envproto.ScopeChild{child}, helperAnswer(t, record))
		require.NoError(t, e.app.runMachineChildren(t.Context(), false))
		var got machineChildrenJSON
		require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &got))
		last := got.Workspaces[len(got.Workspaces)-1]
		require.NotNil(t, last.Rollup)
		assert.Equal(t, 2, last.Rollup.Total)
		assert.Equal(t, 1, last.Rollup.Done)
	})
	t.Run("without --all only direct remote children are listed", func(t *testing.T) {
		e := newMachineApp(t)
		e.app.global.json = true
		writeCallerScope(t, e.app.paths.State, linuxRef)
		direct := remoteHelperChild(t)
		deep := remoteHelperChild(t)
		deep.Workspace = "deep"
		deep.Parent = "a"
		deep.Entry = json.RawMessage("null")
		serveChildHost(t, e, []envproto.ScopeChild{direct, deep}, helperAnswer(t, remoteHelperRecord(t)))
		require.NoError(t, e.app.runMachineChildren(t.Context(), false))
		assert.Equal(t, []string{"a", "b", "helper"}, ids(t, e.stdout.String()))
	})
	t.Run("lists the direct children, hidden ones included", func(t *testing.T) {
		e := newMachineApp(t)
		e.app.global.json = true
		require.NoError(t, e.app.runMachineChildren(t.Context(), false))
		assert.Equal(t, []string{"a", "b"}, ids(t, e.stdout.String()))
		assert.Contains(t, e.stdout.String(), `"hidden_count":0`)
		assert.Contains(t, e.stdout.String(), `"parent":"plan"`)
	})
	t.Run("--all lists every descendant, oldest first", func(t *testing.T) {
		e := newMachineApp(t)
		e.app.global.json = true
		require.NoError(t, e.app.runMachineChildren(t.Context(), true))
		assert.Equal(t, []string{"a", "b", "a1"}, ids(t, e.stdout.String()))
	})
	t.Run("nothing but descendants, not unknown directories", func(t *testing.T) {
		e := newMachineApp(t)
		e.app.global.json = true
		require.NoError(t, e.app.runMachineChildren(t.Context(), true))
		assert.NotContains(t, e.stdout.String(), "junk")
		assert.NotContains(t, e.stdout.String(), `"other"`)
		assert.NotContains(t, e.stdout.String(), `"boss"`)
	})
	t.Run("each child's role and result, or null", func(t *testing.T) {
		e := newMachineApp(t)
		e.app.global.json = true
		store := machine.NewStore(e.app.paths.State)
		require.NoError(t, store.WriteSpawn("boss", "a", &machine.Spawn{Role: "implementer", Pass: []string{"PASS"}, Fail: []string{"FAIL"}}))
		require.NoError(t, store.WriteResult("boss", "a", &machine.Result{Verdict: "FAIL", RecordedAt: testNow()}, nil))
		require.NoError(t, e.app.runMachineChildren(t.Context(), false))
		var got machineChildrenJSON
		require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &got))
		require.Len(t, got.Workspaces, 2)
		a, b := got.Workspaces[0], got.Workspaces[1]
		assert.Equal(t, "a", *a.ID)
		require.NotNil(t, a.Role)
		assert.Equal(t, "implementer", *a.Role)
		require.NotNil(t, a.Result)
		assert.Equal(t, "FAIL", a.Result.Verdict)
		assert.Equal(t, "fail", a.Result.Outcome)
		assert.Nil(t, a.Result.Report)
		assert.Equal(t, "b", *b.ID)
		assert.Nil(t, b.Role)
		assert.Nil(t, b.Result)
		assert.Contains(t, e.stdout.String(), `"role":"implementer","result":{"verdict":"FAIL"`)
		assert.Contains(t, e.stdout.String(), `"role":null,"result":null`)
	})
	t.Run("a record that can't be read is a warning", func(t *testing.T) {
		e := newMachineApp(t)
		e.app.global.json = true
		dir := machine.NewStore(e.app.paths.State).Dir("boss", "a")
		require.NoError(t, os.MkdirAll(dir, 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "result.toml"), []byte("verdict = [\n"), 0o600))
		require.NoError(t, e.app.runMachineChildren(t.Context(), false))
		assert.Contains(t, e.stdout.String(), `"role":null,"result":null`)
		assert.Contains(t, e.stdout.String(), "couldn't read a's machine record")
	})
	t.Run("each child's progress and rollup, once per child", func(t *testing.T) {
		e := newMachineApp(t)
		e.app.global.json = true
		require.NoError(t, machine.NewStore(e.app.paths.State).WriteProgress("boss", "a", &machine.Progress{Name: "impl", Total: 3, Done: 1}))
		require.NoError(t, e.app.runMachineChildren(t.Context(), false))
		assert.Equal(t, 2, strings.Count(e.stdout.String(), `"progress":`))
		assert.Equal(t, 2, strings.Count(e.stdout.String(), `"rollup":`))
		var got machineChildrenJSON
		require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &got))
		require.Len(t, got.Workspaces, 2)
		a := got.Workspaces[0]
		require.NotNil(t, a.Progress)
		require.NotNil(t, a.Progress.Name)
		assert.Equal(t, "impl", *a.Progress.Name)
		require.NotNil(t, a.Rollup)
		assert.Equal(t, 3, a.Rollup.Total)
		assert.Equal(t, 1, a.Rollup.Done)
	})
	t.Run("a child with no record and no result has a null progress and a null rollup", func(t *testing.T) {
		e := newMachineApp(t)
		e.app.global.json = true
		require.NoError(t, e.app.runMachineChildren(t.Context(), false))
		var got machineChildrenJSON
		require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &got))
		require.Len(t, got.Workspaces, 2)
		b := got.Workspaces[1]
		assert.Equal(t, "b", *b.ID)
		assert.Nil(t, b.Progress)
		assert.Nil(t, b.Rollup)
	})
	t.Run("an unreadable progress file is a warning, with both fields null", func(t *testing.T) {
		e := newMachineApp(t)
		e.app.global.json = true
		store := machine.NewStore(e.app.paths.State)
		require.NoError(t, store.WriteProgress("boss", "b", &machine.Progress{Total: 1}))
		path := filepath.Join(store.Dir("boss", "b"), "progress.toml")
		require.NoError(t, os.WriteFile(path, []byte("version = 1\ntotal = -3\n"), 0o600))
		require.NoError(t, e.app.runMachineChildren(t.Context(), false))
		var got machineChildrenJSON
		require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &got))
		b := got.Workspaces[1]
		assert.Equal(t, "b", *b.ID)
		assert.Nil(t, b.Progress)
		assert.Nil(t, b.Rollup)
		require.Len(t, got.Warnings, 1)
		assert.Contains(t, got.Warnings[0], "couldn't read b's progress")
	})
	t.Run("none is an empty list", func(t *testing.T) {
		e := newMachineApp(t)
		e.store.ContainingFunc = func(string) (workspace.Workspace, error) { return machineTree()[5], nil }
		e.app.global.json = true
		require.NoError(t, e.app.runMachineChildren(t.Context(), false))
		assert.JSONEq(t, `{"workspaces":[],"hidden_count":0,"warnings":[]}`, e.stdout.String())
	})
	t.Run("outside a workspace", func(t *testing.T) {
		e := newMachineApp(t)
		e.outside()
		requireCode(t, codeOutsideWorkspace, e.app.runMachineChildren(t.Context(), false))
		assert.Empty(t, e.lifetime.ListCalls())
	})
	t.Run("a listing that fails", func(t *testing.T) {
		e := newMachineApp(t)
		e.lifetime.ListFunc = func(context.Context) (lifetime.Listing, error) { return lifetime.Listing{}, errTest }
		assert.ErrorIs(t, e.app.runMachineChildren(t.Context(), false), errTest)
	})
}

func TestDescendantEntries(t *testing.T) {
	entryIDs := func(entries []lifetime.Entry) []string {
		var ids []string
		for i := range entries {
			ids = append(ids, entries[i].Workspace.ID)
		}
		return ids
	}
	t.Run("a workspace's descendants", func(t *testing.T) {
		var entries []lifetime.Entry
		for _, ws := range machineTree() {
			entries = append(entries, lifetime.Entry{Workspace: ws})
		}
		assert.Equal(t, []string{"a1"}, entryIDs(descendantEntries(entries, "a")))
	})
	t.Run("in the listing's order, oldest first, not the tree's", func(t *testing.T) {
		entries := []lifetime.Entry{
			{Workspace: workspace.Workspace{ID: "a", Parent: "plan"}},
			{Workspace: workspace.Workspace{ID: "a1", Parent: "a"}},
			{Workspace: workspace.Workspace{ID: "b", Parent: "plan"}},
		}
		assert.Equal(t, []string{"a", "a1", "b"}, entryIDs(descendantEntries(entries, "plan")))
	})
}

func TestDescendants(t *testing.T) {
	t.Run("children and theirs", func(t *testing.T) {
		assert.Equal(t, map[string]bool{"a": true, "b": true, "a1": true}, descendants(machineTree(), "plan"))
	})
	t.Run("never the workspace itself or its ancestors", func(t *testing.T) {
		got := descendants(machineTree(), "plan")
		assert.False(t, got["plan"])
		assert.False(t, got["boss"])
		assert.False(t, got["other"])
	})
	t.Run("a cycle ends", func(t *testing.T) {
		list := []workspace.Workspace{{ID: "x", Parent: "y"}, {ID: "y", Parent: "x"}}
		assert.Equal(t, map[string]bool{"y": true}, descendants(list, "x"))
	})
}

func TestDirectChildren(t *testing.T) {
	assert.Equal(t, []string{"a", "b"}, directChildren(machineTree(), "plan"))
	assert.Equal(t, []string{}, directChildren(machineTree(), "a1"))
}

func TestRefuseOutside(t *testing.T) {
	targets := []rmTarget{
		{arg: "a", ws: workspace.Workspace{ID: "a"}},
		{arg: "boss", ws: workspace.Workspace{ID: "boss"}},
		{arg: "nope", err: workspace.ErrNotFound},
		{arg: "s-gone", swept: &lifetime.Removed{Workspace: workspace.Workspace{ID: "gone"}}},
	}
	refuseOutside(targets, map[string]bool{"a": true})
	require.NoError(t, targets[0].err)
	requireCode(t, codeNotDescendant, targets[1].err)
	require.ErrorIs(t, targets[2].err, workspace.ErrNotFound, "keeps its own error")
	requireCode(t, codeNotDescendant, targets[3].err)
}

func TestApp_runMachineRm(t *testing.T) {
	run := func(t *testing.T, e *mockedApp, opts *machineRmOptions) error {
		t.Helper()
		e.app.global.json = true
		return e.app.runMachineRm(t.Context(), opts)
	}
	t.Run("removes a descendant", func(t *testing.T) {
		e := newMachineApp(t)
		require.NoError(t, run(t, e, &machineRmOptions{workspaces: []string{"a1"}}))
		assert.JSONEq(t, `{"workspaces":[{"id":"a1","parent":null,"removed":true,"error":null}],"warnings":[]}`, e.stdout.String())
	})
	t.Run("refuses the caller, its ancestors, and unrelated workspaces, and removes the rest", func(t *testing.T) {
		e := newMachineApp(t)
		err := run(t, e, &machineRmOptions{workspaces: []string{"plan", "a", "boss", "other", "b"}})
		requireCode(t, codeNotDescendant, err)
		assert.Equal(t, exitRefused, asCLIError(err).exitCode())
		assert.JSONEq(t, `{"workspaces":[
			{"id":"plan","parent":null,"removed":false,"error":{"code":"not_descendant","message":"plan is not a workspace this one started"}},
			{"id":"a","parent":null,"removed":true,"error":null},
			{"id":"boss","parent":null,"removed":false,"error":{"code":"not_descendant","message":"boss is not a workspace this one started"}},
			{"id":"other","parent":null,"removed":false,"error":{"code":"not_descendant","message":"other is not a workspace this one started"}},
			{"id":"b","parent":null,"removed":true,"error":null}
		],"warnings":[]}`, e.stdout.String())
		var removed []string
		for _, c := range e.lifetime.RemoveTreeCalls() {
			removed = append(removed, c.Ws.ID)
		}
		assert.Equal(t, []string{"a", "b"}, removed)
	})
	t.Run("a refused workspace is reported by its id, not the argument", func(t *testing.T) {
		e := newMachineApp(t)
		requireCode(t, codeNotDescendant, run(t, e, &machineRmOptions{workspaces: []string{"/cfg/workspaces/plan"}}))
		assert.Equal(t, []string{"plan"}, rmResultIDs(t, e.stdout.String()))
	})
	t.Run("a workspace not found is its item's error", func(t *testing.T) {
		e := newMachineApp(t)
		requireCode(t, codeWorkspaceNotFound, run(t, e, &machineRmOptions{workspaces: []string{"nope", "a"}}))
		assert.Equal(t, []string{"nope", "a"}, rmResultIDs(t, e.stdout.String()))
	})
	t.Run("--all removes every direct child", func(t *testing.T) {
		e := newMachineApp(t)
		require.NoError(t, run(t, e, &machineRmOptions{all: true}))
		assert.Equal(t, []string{"a", "b"}, rmResultIDs(t, e.stdout.String()))
	})
	t.Run("--all without children removes nothing", func(t *testing.T) {
		e := newMachineApp(t)
		e.store.ContainingFunc = func(string) (workspace.Workspace, error) { return machineTree()[5], nil }
		require.NoError(t, run(t, e, &machineRmOptions{all: true}))
		assert.JSONEq(t, `{"workspaces":[],"warnings":[]}`, e.stdout.String())
	})
	t.Run("--keep-children gives the children to the caller", func(t *testing.T) {
		e := newMachineApp(t)
		require.NoError(t, run(t, e, &machineRmOptions{workspaces: []string{"a"}, keepChildren: true}))
		opts := e.lifetime.RemoveTreeCalls()[0].Opts
		assert.True(t, opts.KeepChildren)
		assert.Equal(t, "plan", opts.Caller)
	})
	t.Run("--dry-run is passed on", func(t *testing.T) {
		e := newMachineApp(t)
		require.NoError(t, run(t, e, &machineRmOptions{workspaces: []string{"a"}, dryRun: true}))
		assert.True(t, e.lifetime.RemoveTreeCalls()[0].Opts.DryRun)
	})
	t.Run("a descendant the removal pass just removed counts as removed", func(t *testing.T) {
		e := newMachineApp(t)
		e.app.swept = []lifetime.Removed{{Workspace: workspace.Workspace{ID: "c", Path: "/cfg/workspaces/c", Parent: "a"}, SessionID: "s-c"}}
		require.NoError(t, run(t, e, &machineRmOptions{workspaces: []string{"s-c"}}))
		assert.JSONEq(t, `{"workspaces":[{"id":"c","parent":null,"removed":true,"error":null}],"warnings":[]}`, e.stdout.String())
	})
	t.Run("one the removal pass removed that wasn't a descendant is refused", func(t *testing.T) {
		e := newMachineApp(t)
		e.app.swept = []lifetime.Removed{{Workspace: workspace.Workspace{ID: "c", Parent: "other"}, SessionID: "s-c"}}
		requireCode(t, codeNotDescendant, run(t, e, &machineRmOptions{workspaces: []string{"s-c"}}))
	})
	t.Run("outside a workspace, removes nothing", func(t *testing.T) {
		e := newMachineApp(t)
		e.outside()
		requireCode(t, codeOutsideWorkspace, run(t, e, &machineRmOptions{workspaces: []string{"a"}}))
		assert.Empty(t, e.lifetime.RemoveTreeCalls())
	})
	t.Run("workspaces that can't be listed", func(t *testing.T) {
		e := newMachineApp(t)
		e.store.ListFunc = func() ([]workspace.Workspace, error) { return nil, errTest }
		require.ErrorIs(t, run(t, e, &machineRmOptions{workspaces: []string{"a"}}), errTest)
		assert.Empty(t, e.lifetime.RemoveTreeCalls())
	})
}

// TestMachine_endToEnd runs each ws machine command as ws does, through
// the root command and execute, without --json.
func TestMachine_endToEnd(t *testing.T) {
	t.Run("every command fails with outside_workspace outside a workspace, as JSON", func(t *testing.T) {
		for _, args := range [][]string{
			{"machine", "spawn", "buff-bear", "--", "fix it"},
			{"machine", "children"},
			{"machine", "children", "--all"},
			{"machine", "rm", "a"},
			{"machine", "rm", "--all"},
		} {
			e := newMachineApp(t)
			e.outside()
			assert.Equal(t, exitUsage, runMachine(t, e, args...), args)
			assert.Empty(t, e.stdout.String(), args)
			assert.JSONEq(t, `{"error":{"code":"outside_workspace","message":"`+errOutsideWorkspace.Error()+`","details":null}}`, e.stderr.String(), args)
		}
	})
	t.Run("a usage error is JSON", func(t *testing.T) {
		e := newMachineApp(t)
		assert.Equal(t, exitUsage, runMachine(t, e, "machine", "spawn", "buff-bear"))
		assert.Contains(t, e.stderr.String(), `{"error":{"code":"usage"`)
	})
	t.Run("a flag error is JSON", func(t *testing.T) {
		e := newMachineApp(t)
		assert.Equal(t, exitUsage, runMachine(t, e, "machine", "rm", "--nope"))
		assert.Contains(t, e.stderr.String(), `{"error":{"code":"usage"`)
	})
	t.Run("children prints JSON", func(t *testing.T) {
		e := newMachineApp(t)
		require.Equal(t, exitOK, runMachine(t, e, "machine", "children"), e.stderr.String())
		assert.True(t, json.Valid(e.stdout.Bytes()), e.stdout.String())
	})
	t.Run("rm refuses a tree that a cycle of parents leads back to the caller", func(t *testing.T) {
		e := newMachineApp(t)
		cycle := []workspace.Workspace{{ID: "plan", Parent: "b"}, {ID: "b", Parent: "plan"}}
		e.store.ListFunc = func() ([]workspace.Workspace, error) { return cycle, nil }
		e.store.FindFunc = func(arg string) (workspace.Workspace, error) {
			for i := range cycle {
				if cycle[i].ID == arg {
					return cycle[i], nil
				}
			}
			return workspace.Workspace{}, workspace.ErrNotFound
		}
		e.store.ContainingFunc = func(string) (workspace.Workspace, error) { return cycle[0], nil }
		e.lifetime.RemoveTreeFunc = func(_ context.Context, ws *workspace.Workspace, opts lifetime.TreeOptions) ([]lifetime.TreeItem, error) {
			assert.Equal(t, "plan", opts.Caller)
			return []lifetime.TreeItem{{Workspace: *ws, Err: fmt.Errorf("%w: %s", lifetime.ErrCallerInTree, opts.Caller)}}, nil
		}
		assert.Equal(t, exitRefused, runMachine(t, e, "machine", "rm", "b"))
		assert.Contains(t, e.stdout.String(), `"code":"not_descendant"`)
	})
	t.Run("rm refuses with exit 4 and prints JSON", func(t *testing.T) {
		e := newMachineApp(t)
		assert.Equal(t, exitRefused, runMachine(t, e, "machine", "rm", "plan"))
		assert.Contains(t, e.stdout.String(), `"code":"not_descendant"`)
		assert.Empty(t, e.stderr.String())
	})
	t.Run("spawn prints JSON", func(t *testing.T) {
		e := newMachineApp(t)
		e.app.claude = &claudeClientMock{
			TrustFunc: func(context.Context, string, string, func(string, bool) error) error { return nil },
			CheckFunc: func(context.Context) error { return nil },
			StartFunc: func(context.Context, claude.StartOptions) (claude.Started, error) {
				return claude.Started{ID: "e8cdf5d8", Idle: true}, nil
			},
		}
		lockPath := filepath.Join(t.TempDir(), "lock")
		e.store.CreateFunc = func(_ context.Context, opts workspace.CreateOptions) (workspace.Workspace, *lockfile.Lock, error) {
			lock, ok, err := lockfile.TryExclusiveLock(lockPath)
			require.NoError(t, err)
			require.True(t, ok)
			return workspace.Workspace{ID: "x", Path: "/cfg/workspaces/x", Parent: opts.Parent}, lock, nil
		}
		e.store.RecordSessionFunc = func(string, workspace.SessionKind, string) error { return nil }
		e.store.RecordAgentSessionFunc = func(string, workspace.AgentSession) error { return nil }
		e.store.TrustFunc = func(string) (workspace.Trust, error) { return workspace.Trust{}, fs.ErrNotExist }
		e.app.interactive = true
		require.Equal(t, exitOK, runMachine(t, e, "machine", "spawn", "--", "fix it"), e.stderr.String())
		assert.Contains(t, e.stdout.String(), `"parent":"plan"`)
	})
	t.Run("end to end: rm never removes the caller through a cycle of parents", func(t *testing.T) {
		t.Parallel()
		e := newLifetimeE2E(t)
		plan := e.start(t, "plan", "11111111")
		e.setAgents(t, "["+agentJSON("11111111", plan)+"]")
		helper := e.start(t, "helper", "22222222")
		setParent(t, &e.paths, filepath.Base(plan), filepath.Base(helper))
		setParent(t, &e.paths, filepath.Base(helper), filepath.Base(plan))
		e.setAgents(t, "["+agentJSON("11111111", plan)+","+agentJSON("22222222", helper)+"]")
		e.stdout, e.stderr = &bytes.Buffer{}, &bytes.Buffer{}
		e.app = New("test", nil, e.stdout, e.stderr, e.configs, e.environ)
		e.app.claude = noOverlayPool(claude.New(slog.New(slog.NewJSONHandler(io.Discard, nil)), filepath.Join(e.scratch, "claude"), e.environ))
		e.app.getwd = func() (string, error) { return plan, nil }
		assert.Equal(t, exitRefused, e.app.Run(t.Context(), []string{"machine", "rm", filepath.Base(helper)}), "stderr: %s", e.stderr.String())
		assert.Contains(t, e.stdout.String(), `"code":"not_descendant"`)
		assert.DirExists(t, plan)
		assert.DirExists(t, helper)
		assert.Empty(t, e.calls(t))
	})
}

// setParent rewrites workspace id's record to give it parent, as a
// hand-edited record could.
func setParent(t *testing.T, paths *config.Paths, id, parent string) {
	t.Helper()
	path := filepath.Join(paths.State, id, "workspace.toml")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	text, ok := strings.CutPrefix(string(data), "version = 5\n")
	require.True(t, ok, "record starts with its version: %s", data)
	text = fmt.Sprintf("version = 5\nparent = %q\n", parent) + text
	require.NoError(t, os.WriteFile(path, []byte(text), 0o600))
}

func TestApp_runMachineSpawnRunner(t *testing.T) {
	t.Run("without --runner the Claude path never asks the daemon, even with broken runner tables", func(t *testing.T) {
		e := newClaudeEnv(t)
		e.app.dialDaemon = func(context.Context) (runnerDaemon, error) {
			t.Error("the Claude path asked the daemon")
			return nil, errTest
		}
		cfg := testConfig()
		cfg.RunnerErr = errors.New("a broken [runner] table")
		e.app.configs = &configLoaderMock{LoadFunc: func(string) (config.Paths, config.Config, error) {
			return config.NewPaths(t.TempDir()), cfg, nil
		}}
		e.store.ContainingFunc = func(string) (workspace.Workspace, error) { return workspace.Workspace{ID: "fix-login-d8efb24f"}, nil }
		e.app.newStores = func(config.Paths, config.Config) stores {
			return stores{cache: stubCache(), workspaces: e.store, lifetime: stubLifetime(), loopData: e.app.loopData}
		}
		code := e.app.execute(t.Context(), e.app.newRootCmd(), []string{"machine", "spawn", "--name", "Fix Login", "buff-bear", "--", "fix it"})
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Contains(t, e.stdout.String(), `"runner":"claude"`)
		assert.Contains(t, e.stdout.String(), `"ws_runner":null`)
		assert.NotContains(t, e.stdout.String(), "conversation_id", "only a claude-headless child has one")
	})
	t.Run("--endpoint with the Claude runner is usage, and nothing is created", func(t *testing.T) {
		e := newClaudeEnv(t)
		e.store.ContainingFunc = func(string) (workspace.Workspace, error) { return workspace.Workspace{ID: "plan"}, nil }
		e.app.newStores = func(config.Paths, config.Config) stores {
			return stores{cache: stubCache(), workspaces: e.store, lifetime: stubLifetime(), loopData: e.app.loopData}
		}
		code := e.app.execute(t.Context(), e.app.newRootCmd(), []string{"machine", "spawn", "--endpoint", "cpu", "--", "fix it"})
		assert.Equal(t, exitUsage, code)
		assert.Equal(t, "usage", errorCodeOf(t, e.stderr))
		assert.Empty(t, e.store.CreateCalls())
	})
	t.Run("a ws child is started on the runner and printed as its JSON", func(t *testing.T) {
		e := newRunnerEnv(t, runnerToml)
		code := e.app.execute(t.Context(), e.app.newRootCmd(), []string{"machine", "spawn", "--runner", "ws", "--name", "Fix Login", "--", "fix it", "--model", "qwen9b"})
		require.Equal(t, exitOK, code, e.stderr.String())
		var got struct {
			Session  string  `json:"session"`
			Parent   *string `json:"parent"`
			Runner   string  `json:"runner"`
			Model    *string `json:"model"`
			WSRunner *struct {
				ModelAlias    *string  `json:"model_alias"`
				Endpoint      string   `json:"endpoint"`
				URL           string   `json:"url"`
				ContextTokens int      `json:"context_tokens"`
				MCPServers    []string `json:"mcp_servers"`
			} `json:"ws_runner"`
		}
		require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &got), e.stdout.String())
		assert.True(t, strings.HasPrefix(got.Session, "rn-"))
		require.NotNil(t, got.Parent)
		assert.Equal(t, "plan", *got.Parent)
		assert.Equal(t, "ws", got.Runner)
		assert.NotContains(t, e.stdout.String(), "conversation_id", "only a claude-headless child has one")
		require.NotNil(t, got.Model)
		assert.Equal(t, "qwen/qwen3.5-9b", *got.Model)
		require.NotNil(t, got.WSRunner)
		require.NotNil(t, got.WSRunner.ModelAlias)
		assert.Equal(t, "qwen9b", *got.WSRunner.ModelAlias)
		assert.Equal(t, "gpu", got.WSRunner.Endpoint)
		assert.Equal(t, "http://gpu-a.inference.svc:1234", got.WSRunner.URL)
		assert.Equal(t, 65536, got.WSRunner.ContextTokens)
		assert.NotNil(t, got.WSRunner.MCPServers)
		assert.Empty(t, got.WSRunner.MCPServers)
	})
	t.Run("after a ws child's prompt, anything but --model is usage, and nothing is created", func(t *testing.T) {
		e := newRunnerEnv(t, runnerToml)
		code := e.app.execute(t.Context(), e.app.newRootCmd(), []string{"machine", "spawn", "--runner", "ws", "--name", "Fix Login", "--", "fix it", "--permission-mode", "auto"})
		assert.Equal(t, exitUsage, code)
		assert.Equal(t, "usage", errorCodeOf(t, e.stderr))
		assert.Empty(t, e.store.CreateCalls())
		assert.Empty(t, e.daemon.PreflightCalls())
	})
}

func TestApp_spawnRunner(t *testing.T) {
	routed := runnerToml + "\n[runner.roles.implementer]\nrunner = \"ws\"\n"
	cases := []struct {
		name      string
		toml      string
		opts      machineSpawnOptions
		want      string
		wantUsage bool
	}{
		{name: "claude unless named", toml: runnerToml, want: "claude"},
		{name: "--runner ws", toml: runnerToml, opts: machineSpawnOptions{claudeOptions: claudeOptions{runner: "ws"}}, want: "ws"},
		{name: "a role routed to ws by its runner", toml: routed, opts: machineSpawnOptions{role: "implementer"}, want: "ws"},
		{name: "--runner claude overrides the role's runner", toml: routed, opts: machineSpawnOptions{role: "implementer", claudeOptions: claudeOptions{runner: "claude"}}, want: "claude"},
		{name: "an unknown runner is usage", toml: runnerToml, opts: machineSpawnOptions{claudeOptions: claudeOptions{runner: "gpu"}}, wantUsage: true},
		{name: "--endpoint with claude is usage", toml: runnerToml, opts: machineSpawnOptions{claudeOptions: claudeOptions{endpoint: "cpu"}}, wantUsage: true},
		{name: "--endpoint with --runner claude is usage", toml: runnerToml, opts: machineSpawnOptions{claudeOptions: claudeOptions{runner: "claude", endpoint: "cpu"}}, wantUsage: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newRunnerEnv(t, tc.toml)
			got, err := e.app.spawnRunner(&tc.opts)
			if tc.wantUsage {
				requireUsageError(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestRunnerModelArgs(t *testing.T) {
	t.Run("nothing after the prompt names no model", func(t *testing.T) {
		model, err := runnerModelArgs(nil)
		require.NoError(t, err)
		assert.Empty(t, model)
	})
	t.Run("--model <m> names the model", func(t *testing.T) {
		model, err := runnerModelArgs([]string{"--model", "qwen/qwen3.5-9b"})
		require.NoError(t, err)
		assert.Equal(t, "qwen/qwen3.5-9b", model)
	})
	t.Run("anything else is usage", func(t *testing.T) {
		for _, args := range [][]string{{"--model"}, {"--model", ""}, {"--permission-mode", "auto"}, {"--model", "a", "b"}} {
			_, err := runnerModelArgs(args)
			requireUsageError(t, err)
		}
	})
}

func TestApp_runMachineSpawn_project(t *testing.T) {
	caller := workspace.Workspace{ID: "fix-login-d8efb24f"}
	spawn := func(t *testing.T, tagCaller func(*claudeEnv)) *claudeEnv {
		t.Helper()
		e := newClaudeEnv(t)
		e.app.paths = config.NewPaths(t.TempDir())
		e.app.global.json = true
		e.store.ContainingFunc = func(string) (workspace.Workspace, error) { return caller, nil }
		require.NoError(t, os.MkdirAll(filepath.Join(e.app.paths.State, caller.ID), 0o700))
		tagCaller(e)
		require.NoError(t, os.MkdirAll(filepath.Join(e.app.paths.State, "x"), 0o700))
		require.NoError(t, e.app.runMachineSpawn(t.Context(), spawnOptions("fix it")))
		return e
	}
	t.Run("the child inherits its caller's project, from the caller", func(t *testing.T) {
		e := spawn(t, func(e *claudeEnv) {
			require.NoError(t, e.app.setProjectTag(caller.ID, "infra"))
		})
		tag, ok := testTagOf(t, e.app.paths.State, "x")
		require.True(t, ok)
		assert.Equal(t, "infra", tag.Project)
		assert.Equal(t, "inherited", tag.Source)
		assert.Equal(t, caller.ID, tag.From)
		assert.Empty(t, e.app.warned)
	})
	t.Run("a caller with no project gives the child none", func(t *testing.T) {
		e := spawn(t, func(*claudeEnv) {})
		_, ok := testTagOf(t, e.app.paths.State, "x")
		assert.False(t, ok)
	})
	t.Run("a failed inherit write is a warning, and the spawn succeeds", func(t *testing.T) {
		e := newClaudeEnv(t)
		e.app.paths = config.NewPaths(t.TempDir())
		e.app.global.json = true
		e.store.ContainingFunc = func(string) (workspace.Workspace, error) { return caller, nil }
		require.NoError(t, os.MkdirAll(filepath.Join(e.app.paths.State, caller.ID), 0o700))
		require.NoError(t, e.app.setProjectTag(caller.ID, "infra"))
		// The child's state dir exists (ws claude writes its timings there), so
		// block its project tag file with a directory to make the write fail.
		require.NoError(t, os.MkdirAll(filepath.Join(e.app.paths.State, "x", "project.toml"), 0o700))
		require.NoError(t, e.app.runMachineSpawn(t.Context(), spawnOptions("fix it")))
		require.Len(t, e.app.warned, 1)
		assert.Contains(t, e.app.warned[0], "couldn't inherit the project for x")
	})
	t.Run("a ws child inherits its caller's project after its runner starts", func(t *testing.T) {
		e := newRunnerEnv(t, runnerToml)
		require.NoError(t, os.MkdirAll(filepath.Join(e.app.paths.State, "plan"), 0o700))
		require.NoError(t, e.app.setProjectTag("plan", "infra"))
		code := e.app.execute(t.Context(), e.app.newRootCmd(), []string{"machine", "spawn", "--runner", "ws", "--name", "Fix Login", "--", "fix it"})
		require.Equal(t, exitOK, code, e.stderr.String())
		tag, ok := testTagOf(t, e.app.paths.State, "fix-login-d8efb24f")
		require.True(t, ok)
		assert.Equal(t, "infra", tag.Project)
		assert.Equal(t, "inherited", tag.Source)
		assert.Equal(t, "plan", tag.From)
		assert.Empty(t, e.app.warned)
	})
	t.Run("a remote child inherits nothing, and no tag is written under its name", func(t *testing.T) {
		e := roleSpawnEnv(t)
		e.app.global.json = true
		require.NoError(t, os.MkdirAll(filepath.Join(e.app.paths.State, "plan"), 0o700))
		require.NoError(t, e.app.setProjectTag("plan", "infra"))
		addEnvironmentForScope(t, e.app, linuxRef.Name)
		writeCallerScope(t, e.app.paths.State, linuxRef)
		host := serveScopeHost(t, e.app, scopeOK(t, map[string]any{
			"id": "x", "session": "e8cdf5d8", "path": "/cfg/workspaces/x", "parent": "plan", "repos": []any{},
			"warnings": []string{}, "runner": "claude", "model": nil, "ws_runner": nil, "scope": []string{"local", "linux"},
		}))
		opts := spawnOptions("fix it")
		opts.target = linuxRef.Name
		require.NoError(t, e.app.runMachineSpawn(t.Context(), opts))
		require.Len(t, host.Calls(), 1)
		assert.Equal(t, "spawn", host.Calls()[0].op)
		assert.Empty(t, e.store.CreateCalls())
		_, ok := testTagOf(t, e.app.paths.State, "x")
		assert.False(t, ok)
		assert.Empty(t, e.app.warned)
	})
}
