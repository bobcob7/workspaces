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
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/artifact"
	"github.com/bobcob7/workspaces/internal/cache"
	"github.com/bobcob7/workspaces/internal/claude"
	"github.com/bobcob7/workspaces/internal/config"
	"github.com/bobcob7/workspaces/internal/envproto"
	"github.com/bobcob7/workspaces/internal/exectest"
	"github.com/bobcob7/workspaces/internal/gate"
	"github.com/bobcob7/workspaces/internal/gittest"
	"github.com/bobcob7/workspaces/internal/lifetime"
	"github.com/bobcob7/workspaces/internal/lockfile"
	"github.com/bobcob7/workspaces/internal/loop"
	"github.com/bobcob7/workspaces/internal/mailapi"
	"github.com/bobcob7/workspaces/internal/mailsvc"
	"github.com/bobcob7/workspaces/internal/repo"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// testPaths and testConfig are what newTestApp's config loader returns.
func testPaths() config.Paths {
	return config.NewPaths("/cfg")
}

func testConfig() config.Config {
	return config.Config{Defaults: config.Defaults{Host: "github.com", Owners: []string{"bobcob7"}}, Claude: config.Claude{ConfigDir: config.ClaudeConfigShared}}
}

// newTestApp returns an App whose config loader and repo cache succeed
// without touching the filesystem.
func newTestApp() (app *App, stdout, stderr *bytes.Buffer) {
	stdout, stderr = &bytes.Buffer{}, &bytes.Buffer{}
	configs := &configLoaderMock{
		LoadFunc: func(string) (config.Paths, config.Config, error) {
			return testPaths(), testConfig(), nil
		},
	}
	app = New("test", nil, stdout, stderr, configs, nil)
	app.config.Claude.ConfigDir = config.ClaudeConfigShared
	s := stores{cache: stubCache(), workspaces: stubWorkspaces(), lifetime: stubLifetime(), loopData: loop.NewDataStore(testPaths().State)}
	app.newStores = func(config.Paths, config.Config) stores { return s }
	app.lifetime = s.lifetime
	app.loopData = s.loopData
	app.now = testNow
	app.gate = &fakeGate{}
	app.homeDir = func() (string, error) { return "/home/me", nil }
	return app, stdout, stderr
}

// fakeGate is a gateRunner that records each request and returns result, err.
type fakeGate struct {
	result   gate.Result
	err      error
	requests []gate.Request
}

func (f *fakeGate) Run(_ context.Context, req gate.Request) (gate.Result, error) {
	f.requests = append(f.requests, req)
	return f.result, f.err
}

// testNow is newTestApp's clock.
func testNow() time.Time {
	return time.Date(2026, 10, 19, 12, 0, 0, 0, time.UTC)
}

// withLoopStore makes app's commands use a real loop store and loop data in
// temp dirs.
func withLoopStore(t *testing.T, app *App) *loop.Store {
	t.Helper()
	store := loop.NewStore(t.TempDir())
	withLoopData(t, app)
	prev := app.newStores
	app.newStores = func(p config.Paths, c config.Config) stores {
		s := prev(p, c)
		s.loops = store
		return s
	}
	return store
}

// withLoopData makes app's commands keep loop history, reports, and memory in
// a temp dir, and returns that dir's store.
func withLoopData(t *testing.T, app *App) *loop.DataStore {
	t.Helper()
	data := loop.NewDataStore(t.TempDir())
	prev := app.newStores
	app.newStores = func(p config.Paths, c config.Config) stores {
		s := prev(p, c)
		s.loopData = data
		return s
	}
	return data
}

// stubWorkspaces is a workspace store with no workspaces.
func stubWorkspaces() *workspaceStoreMock {
	return &workspaceStoreMock{
		UsesCommitFunc: func(string, string) (bool, error) { return false, nil },
		WarningsFunc:   func() []string { return nil },
		ContainingFunc: func(string) (workspace.Workspace, error) { return workspace.Workspace{}, workspace.ErrNotFound },
		ListFunc:       func() ([]workspace.Workspace, error) { return nil, nil },
		SessionFunc:    func(string) (workspace.Session, error) { return workspace.Session{}, workspace.ErrNoSession },
	}
}

// stubLifetime is a lifetime manager with nothing to remove or list.
func stubLifetime() *lifetimeManagerMock {
	return &lifetimeManagerMock{
		SweepFunc: func(context.Context) []lifetime.Removed { return nil },
		ListFunc:  func(context.Context) (lifetime.Listing, error) { return lifetime.Listing{}, nil },
		RestoreFunc: func(context.Context, lifetime.RestoreOptions) ([]lifetime.Restored, error) {
			return nil, nil
		},
		RestartFunc: func(context.Context, lifetime.RestartOptions) ([]lifetime.Restarted, error) {
			return nil, nil
		},
		WarningsFunc: func() []string { return nil },
	}
}

// mockedApp is a test App as withConfig leaves it, with its mocks.
type mockedApp struct {
	app      *App
	stdout   *bytes.Buffer
	stderr   *bytes.Buffer
	cache    *repoCacheMock
	store    *workspaceStoreMock
	lifetime *lifetimeManagerMock
	// mail is the mailbox of the daemon a test serves (prepareMail), to seed and to look at.
	mail *mailsvc.NotifyingStore
}

func newMockedApp() *mockedApp {
	app, stdout, stderr := newTestApp()
	e := &mockedApp{app: app, stdout: stdout, stderr: stderr, cache: stubCache(), store: stubWorkspaces(), lifetime: stubLifetime()}
	app.cache, app.workspaces, app.lifetime = e.cache, e.store, e.lifetime
	app.loopData = loop.NewDataStore(testPaths().State)
	app.newStores = func(config.Paths, config.Config) stores {
		return stores{cache: e.cache, workspaces: e.store, lifetime: e.lifetime, loopData: loop.NewDataStore(testPaths().State)}
	}
	return e
}

// cmdWithContext is a command whose Context is the test's.
func cmdWithContext(t *testing.T) *cobra.Command {
	t.Helper()
	cmd := &cobra.Command{}
	cmd.SetContext(t.Context())
	return cmd
}

// testID is the repo stubCache resolves every spec to.
func testID() repo.ID {
	return repo.ID{Host: "github.com", Owner: "bobcob7", Name: "buff-bear"}
}

// stubCache is a repo cache where everything succeeds: every spec resolves
// to testID, which is cached.
func stubCache() *repoCacheMock {
	resolved := func(context.Context, *repo.Spec) (cache.Resolution, error) {
		return cache.Resolution{ID: testID(), Upstream: testID().UpstreamURL(), Cached: true, Source: cache.SourceCache}, nil
	}
	return &repoCacheMock{
		ResolveFunc: resolved,
		LookupFunc:  resolved,
		AddFunc:     func(context.Context, repo.ID, string) (bool, error) { return true, nil },
		FetchEachFunc: func(_ context.Context, ids []repo.ID) []error {
			return make([]error, len(ids))
		},
		IDsFunc:    func() ([]repo.ID, error) { return []repo.ID{testID()}, nil },
		ListFunc:   func(context.Context) ([]cache.Entry, error) { return nil, nil },
		SearchFunc: func(context.Context, string, int, bool) ([]cache.Match, error) { return nil, nil },
		RefsFunc: func(_ context.Context, id repo.ID) (cache.RefListing, error) {
			return cache.RefListing{ID: id, DefaultBranch: "main", Refs: []cache.RefInfo{}}, nil
		},
		RemoveFunc: func(context.Context, repo.ID) error { return nil },
		PruneFunc: func(context.Context, func(repo.ID, string) (bool, error), bool) ([]cache.PrunedRef, error) {
			return nil, nil
		},
		PruneBranchesFunc: func(context.Context, func(cache.Branch) (bool, error), bool) ([]cache.PrunedBranch, error) {
			return nil, nil
		},
		PathFunc:     func(id repo.ID) string { return "/cfg/cache/repos/" + id.String() + ".git" },
		WarningsFunc: func() []string { return nil },
	}
}

// newTestTree returns the "list" command of a minimal "ws cache list" tree,
// so command paths look like real ones.
func newTestTree() *cobra.Command {
	root := &cobra.Command{Use: "ws"}
	cacheCmd := &cobra.Command{Use: "cache"}
	list := &cobra.Command{Use: "list"}
	root.AddCommand(cacheCmd)
	cacheCmd.AddCommand(list)
	return list
}

// requireCode checks that err is a cliError with this code.
func requireCode(t *testing.T, want errorCode, err error) {
	t.Helper()
	ce, ok := errors.AsType[*cliError](err)
	require.True(t, ok, "want *cliError, got %T: %v", err, err)
	require.Equal(t, want, ce.code)
}

func requireUsageError(t *testing.T, err error) {
	t.Helper()
	requireCode(t, codeUsage, err)
}

// assertFlag checks that cmd has the flag, with this default.
func assertFlag(t *testing.T, cmd *cobra.Command, name, def string) {
	t.Helper()
	f := cmd.Flags().Lookup(name)
	require.NotNil(t, f, "--%s", name)
	assert.Equal(t, def, f.DefValue, "--%s default", name)
}

func TestNew(t *testing.T) {
	app, stdout, stderr := newTestApp()
	assert.Equal(t, "test", app.version)
	assert.Same(t, stdout, app.stdout)
	assert.Same(t, stderr, app.stderr)
	assert.False(t, app.indentJSON, "a buffer isn't a terminal")
	assert.NotNil(t, app.configs)
	assert.NotNil(t, app.shell)
	t.Run("builds a real claude client", func(t *testing.T) {
		_, ok := app.claude.(*claude.Pool)
		assert.True(t, ok)
	})
	t.Run("logging starts off", func(t *testing.T) {
		assert.False(t, app.log.Enabled(t.Context(), slog.LevelError))
	})
	t.Run("logger follows the level", func(t *testing.T) {
		app.level.Set(slog.LevelDebug)
		assert.True(t, app.log.Enabled(t.Context(), slog.LevelDebug))
	})
	t.Run("builds a real cache, workspace store, and lifetime manager", func(t *testing.T) {
		app := New("test", nil, io.Discard, io.Discard, &configLoaderMock{}, nil)
		s := app.newStores(testPaths(), testConfig())
		_, ok := s.cache.(*cache.Cache)
		assert.True(t, ok)
		_, ok = s.workspaces.(*workspace.Store)
		assert.True(t, ok)
		_, ok = s.lifetime.(*lifetime.Manager)
		assert.True(t, ok)
	})
	t.Run("uses the real clock", func(t *testing.T) {
		app := New("test", nil, io.Discard, io.Discard, &configLoaderMock{}, nil)
		assert.NotNil(t, app.now)
	})
}

func TestApp_Run(t *testing.T) {
	app, stdout, _ := newTestApp()
	code := app.Run(t.Context(), []string{"--version"})
	assert.Equal(t, exitOK, code)
	assert.Contains(t, stdout.String(), "test")
}

func TestApp_execute(t *testing.T) {
	newRoot := func(err error) *cobra.Command {
		return &cobra.Command{
			Use:           "ws",
			SilenceUsage:  true,
			SilenceErrors: true,
			RunE:          func(*cobra.Command, []string) error { return err },
		}
	}
	t.Run("success exits 0 and writes nothing", func(t *testing.T) {
		app, stdout, stderr := newTestApp()
		assert.Equal(t, exitOK, app.execute(t.Context(), newRoot(nil), nil))
		assert.Empty(t, stdout.String())
		assert.Empty(t, stderr.String())
	})
	t.Run("coded error uses its exit code", func(t *testing.T) {
		app, stdout, stderr := newTestApp()
		code := app.execute(t.Context(), newRoot(newError(codeShellRunning, errTest)), nil)
		assert.Equal(t, exitRefused, code)
		assert.Empty(t, stdout.String())
		assert.NotEmpty(t, stderr.String())
	})
	t.Run("reported error only sets the exit code", func(t *testing.T) {
		app, _, stderr := newTestApp()
		ce := newError(codeFetchFailed, errTest)
		ce.reported = true
		code := app.execute(t.Context(), newRoot(ce), nil)
		assert.Equal(t, exitFailed, code)
		assert.Empty(t, stderr.String())
	})
	t.Run("a shell's exit status is the exit code, with nothing printed", func(t *testing.T) {
		app, stdout, stderr := newTestApp()
		code := app.execute(t.Context(), newRoot(asCLIError(&shellExitError{status: 130})), nil)
		assert.Equal(t, 130, code)
		assert.Empty(t, stdout.String())
		assert.Empty(t, stderr.String())
	})
	t.Run("uncoded error is a usage error", func(t *testing.T) {
		app, _, _ := newTestApp()
		code := app.execute(t.Context(), newRoot(errors.New("unknown flag")), nil)
		assert.Equal(t, exitUsage, code)
	})
	t.Run("passes args to the command", func(t *testing.T) {
		app, _, _ := newTestApp()
		var got []string
		root := newRoot(nil)
		root.RunE = func(_ *cobra.Command, args []string) error {
			got = args
			return nil
		}
		app.execute(t.Context(), root, []string{"a", "b"})
		assert.Equal(t, []string{"a", "b"}, got)
	})
}

func TestApp_newRootCmd(t *testing.T) {
	app, _, _ := newTestApp()
	root := app.newRootCmd()
	t.Run("silences cobra's own error output", func(t *testing.T) {
		assert.True(t, root.SilenceUsage)
		assert.True(t, root.SilenceErrors)
	})
	t.Run("has the global flags", func(t *testing.T) {
		for _, name := range []string{"config-dir", "json", "quiet", "verbose"} {
			assert.NotNil(t, root.PersistentFlags().Lookup(name), name)
		}
		assert.NotNil(t, root.PersistentFlags().ShorthandLookup("v"))
	})
	t.Run("has every command", func(t *testing.T) {
		var names []string
		for _, cmd := range root.Commands() {
			names = append(names, cmd.Name())
		}
		assert.ElementsMatch(t, []string{"claude", "shell", "attach", "restore", "restart", "continue", "loop", "list", "rm", "stop", "rename", "hide", "unhide", "cache", "config", "daemon", "env", "artifact", "wiki", "message", "send", "review", "llm", "machine", "progress", "runner"}, names)
	})
	t.Run("keeps artifact hidden from help", func(t *testing.T) {
		cmd, _, err := root.Find([]string{"artifact"})
		require.NoError(t, err)
		assert.True(t, cmd.Hidden)
	})
	t.Run("keeps wiki hidden from help", func(t *testing.T) {
		cmd, _, err := root.Find([]string{"wiki"})
		require.NoError(t, err)
		assert.True(t, cmd.Hidden)
	})
	t.Run("keeps runner hidden from help", func(t *testing.T) {
		cmd, _, err := root.Find([]string{"runner"})
		require.NoError(t, err)
		assert.True(t, cmd.Hidden)
	})
	t.Run("lists machine under Commands for agents", func(t *testing.T) {
		require.True(t, root.ContainsGroup(agentsGroup))
		machine, _, err := root.Find([]string{"machine"})
		require.NoError(t, err)
		assert.Equal(t, agentsGroup, machine.GroupID)
		assert.Contains(t, root.UsageString(), "Commands for agents:\n  machine")
	})
	t.Run("lists the commands agents use instead of machine for people", func(t *testing.T) {
		require.True(t, root.ContainsGroup(peopleGroup))
		for _, name := range []string{"claude", "list", "rm", "continue", "restart"} {
			cmd, _, err := root.Find([]string{name})
			require.NoError(t, err)
			assert.Equal(t, peopleGroup, cmd.GroupID, name)
			assert.False(t, isAgentCommand(cmd), name)
		}
	})
	t.Run("points agents at machine", func(t *testing.T) {
		assert.Contains(t, root.Long, "use only the ws machine commands")
		for name, op := range map[string]string{"claude": "spawn", "list": "children", "rm": "rm"} {
			cmd, _, err := root.Find([]string{name})
			require.NoError(t, err)
			assert.Contains(t, cmd.Long, "Agents use ws machine "+op, name)
		}
	})
	t.Run("flag errors are usage errors", func(t *testing.T) {
		requireUsageError(t, root.FlagErrorFunc()(root, errTest))
	})
	t.Run("verbose turns on debug logging", func(t *testing.T) {
		app, _, _ := newTestApp()
		root := app.newRootCmd()
		app.global.verbose = true
		root.PersistentPreRun(root, nil)
		assert.True(t, app.log.Enabled(t.Context(), slog.LevelDebug))
	})
	t.Run("commands for agents print JSON without --json", func(t *testing.T) {
		app, _, _ := newTestApp()
		root := app.newRootCmd()
		machine, _, err := root.Find([]string{"machine", "children"})
		require.NoError(t, err)
		root.PersistentPreRun(machine, nil)
		assert.True(t, app.global.json)
	})
	t.Run("other commands keep --json off", func(t *testing.T) {
		app, _, _ := newTestApp()
		root := app.newRootCmd()
		rm, _, err := root.Find([]string{"rm"})
		require.NoError(t, err)
		root.PersistentPreRun(rm, nil)
		assert.False(t, app.global.json)
	})
	t.Run("logging stays off without verbose", func(t *testing.T) {
		app, _, _ := newTestApp()
		root := app.newRootCmd()
		root.PersistentPreRun(root, nil)
		assert.False(t, app.log.Enabled(t.Context(), slog.LevelError))
	})
}

func TestRunE(t *testing.T) {
	t.Run("success stays nil", func(t *testing.T) {
		fn := runE(func(*cobra.Command, []string) error { return nil })
		assert.NoError(t, fn(nil, nil))
	})
	t.Run("uncoded error becomes internal", func(t *testing.T) {
		fn := runE(func(*cobra.Command, []string) error { return errTest })
		requireCode(t, codeInternal, fn(nil, nil))
	})
	t.Run("coded error keeps its code", func(t *testing.T) {
		fn := runE(func(*cobra.Command, []string) error { return newError(codeRefNotFound, errTest) })
		requireCode(t, codeRefNotFound, fn(nil, nil))
	})
}

func TestApp_withConfig(t *testing.T) {
	newApp := func(err error) (*App, *configLoaderMock) {
		configs := &configLoaderMock{
			LoadFunc: func(string) (config.Paths, config.Config, error) {
				if err != nil {
					return config.Paths{}, config.Config{}, err
				}
				return testPaths(), testConfig(), nil
			},
		}
		app, _, _ := newTestApp()
		app.configs = configs
		return app, configs
	}
	t.Run("loads the config before running", func(t *testing.T) {
		app, _ := newApp(nil)
		var ran bool
		fn := app.withConfig(func(*cobra.Command, []string) error {
			ran = true
			assert.Equal(t, testPaths(), app.paths)
			assert.Equal(t, testConfig(), app.config)
			return nil
		})
		require.NoError(t, fn(cmdWithContext(t), nil))
		assert.True(t, ran)
	})
	t.Run("builds the stores from the loaded config", func(t *testing.T) {
		app, _ := newApp(nil)
		var gotPaths config.Paths
		var gotConfig config.Config
		s := stores{cache: stubCache(), workspaces: stubWorkspaces(), lifetime: stubLifetime()}
		app.newStores = func(p config.Paths, c config.Config) stores {
			gotPaths, gotConfig = p, c
			return s
		}
		require.NoError(t, app.withConfig(succeed)(cmdWithContext(t), nil))
		assert.Equal(t, testPaths(), gotPaths)
		assert.Equal(t, testConfig(), gotConfig)
		assert.Same(t, s.cache, app.cache)
		assert.Same(t, s.workspaces, app.workspaces)
		assert.Same(t, s.lifetime, app.lifetime)
	})
	t.Run("runs the removal pass before the command", func(t *testing.T) {
		app, _ := newApp(nil)
		m := stubLifetime()
		removed := []lifetime.Removed{{Workspace: workspace.Workspace{ID: "x"}}}
		m.SweepFunc = func(context.Context) []lifetime.Removed { return removed }
		app.newStores = func(config.Paths, config.Config) stores {
			return stores{cache: stubCache(), workspaces: stubWorkspaces(), lifetime: m}
		}
		fn := app.withConfig(func(*cobra.Command, []string) error {
			assert.Len(t, m.SweepCalls(), 1, "before the command")
			return nil
		})
		require.NoError(t, fn(cmdWithContext(t), nil))
		assert.Equal(t, removed, app.swept)
	})
	t.Run("passes --config-dir", func(t *testing.T) {
		app, configs := newApp(nil)
		app.global.configDir = "/elsewhere"
		require.NoError(t, app.withConfig(succeed)(cmdWithContext(t), nil))
		require.Len(t, configs.LoadCalls(), 1)
		assert.Equal(t, "/elsewhere", configs.LoadCalls()[0].ConfigDir)
	})
	t.Run("returns the command's error", func(t *testing.T) {
		app, _ := newApp(nil)
		fail := func(*cobra.Command, []string) error { return errTest }
		assert.ErrorIs(t, app.withConfig(fail)(cmdWithContext(t), nil), errTest)
	})
	t.Run("invalid config is config_invalid", func(t *testing.T) {
		app, _ := newApp(fmt.Errorf("bad: %w", config.ErrInvalid))
		requireCode(t, codeConfigInvalid, app.withConfig(succeed)(cmdWithContext(t), nil))
	})
	t.Run("other errors are wrapped without a code", func(t *testing.T) {
		app, _ := newApp(errTest)
		err := app.withConfig(succeed)(cmdWithContext(t), nil)
		require.ErrorIs(t, err, errTest)
		_, ok := errors.AsType[*cliError](err)
		assert.False(t, ok)
	})
	t.Run("doesn't run the command when loading fails", func(t *testing.T) {
		app, _ := newApp(errTest)
		var ran bool
		_ = app.withConfig(func(*cobra.Command, []string) error {
			ran = true
			return nil
		})(cmdWithContext(t), nil)
		assert.False(t, ran)
	})
}

func TestApp_withConfigUnswept(t *testing.T) {
	app, _, _ := newTestApp()
	m := stubLifetime()
	app.newStores = func(config.Paths, config.Config) stores {
		return stores{cache: stubCache(), workspaces: stubWorkspaces(), lifetime: m}
	}
	var ran bool
	fn := app.withConfigUnswept(func(*cobra.Command, []string) error {
		ran = true
		return nil
	})
	require.NoError(t, fn(cmdWithContext(t), nil))
	assert.True(t, ran)
	assert.Same(t, m, app.lifetime)
	assert.Empty(t, m.SweepCalls())
}

// succeed is a command body that returns no error.
func succeed(*cobra.Command, []string) error {
	return nil
}

func TestApp_noJSON(t *testing.T) {
	cmd := newTestTree()
	t.Run("allows no --json", func(t *testing.T) {
		app := &App{}
		assert.NoError(t, app.noJSON(cmd, nil))
	})
	t.Run("rejects --json", func(t *testing.T) {
		app := &App{global: globalOptions{json: true}}
		err := app.noJSON(cmd, nil)
		requireUsageError(t, err)
		assert.EqualError(t, err, "cache list doesn't support --json")
	})
}

// lifetimeE2E is a real App with local upstreams, configured in a temp
// dir, whose claude is fakeLifetimeClaude and whose Claude Code
// configuration directory is a temp dir of its own.
type lifetimeE2E struct {
	app     *App
	configs configLoader
	environ []string
	paths   config.Paths
	scratch string
	jobs    string
	// claudeJSON is Claude Code's config; ws claude trusts nothing until a
	// test writes it.
	claudeJSON string
	stdout     *bytes.Buffer
	stderr     *bytes.Buffer
}

func newLifetimeE2E(t *testing.T) *lifetimeE2E {
	t.Helper()
	up := gittest.NewUpstream(t)
	up.Repo(t, "o", "n")
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	e := &lifetimeE2E{
		paths:   config.NewPaths(filepath.Join(root, "cfg")),
		scratch: filepath.Join(root, "scratch"),
		jobs:    filepath.Join(root, "claude-config", "jobs"),
	}
	require.NoError(t, os.MkdirAll(e.scratch, 0o750))
	require.NoError(t, os.MkdirAll(e.jobs, 0o750))
	e.setAgents(t, "[]")
	e.configs = &configLoaderMock{LoadFunc: func(string) (config.Paths, config.Config, error) {
		return e.paths, config.Config{Defaults: config.Defaults{Host: gittest.Host, Owners: []string{"o"}}}, nil
	}}
	e.environ = append(slices.Clone(up.Environ), "CLAUDE_CONFIG_DIR="+filepath.Dir(e.jobs))
	e.claudeJSON = filepath.Join(filepath.Dir(e.jobs), ".claude.json")
	writeClaudeJSON(t, e.claudeJSON, e.paths.Workspaces)
	fakeLifetimeClaude(t, e.scratch)
	return e
}

// run runs ws with args in a new App, as a new ws process would, and
// returns its exit code.
func (e *lifetimeE2E) run(t *testing.T, args ...string) int {
	t.Helper()
	e.stdout, e.stderr = &bytes.Buffer{}, &bytes.Buffer{}
	e.app = New("test", nil, e.stdout, e.stderr, e.configs, e.environ)
	e.app.claude = noOverlayPool(claude.New(slog.New(slog.NewJSONHandler(io.Discard, nil)), filepath.Join(e.scratch, "claude"), e.environ))
	return e.app.Run(t.Context(), args)
}

// setRespawned sets what `claude agents --json` prints once `claude
// respawn` has run.
func (e *lifetimeE2E) setRespawned(t *testing.T, agents string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(e.scratch, "respawned.json"), []byte(agents), 0o600))
}

// setAgents sets what `claude agents --json` prints.
func (e *lifetimeE2E) setAgents(t *testing.T, agents string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(e.scratch, "agents.json"), []byte(agents), 0o600))
}

// workspaceID is the id of the one workspace whose state is under
// stateDir and whose id was made from a --name sanitized to base: base, a
// dash, and a random suffix (ADR 0036).
func workspaceID(t *testing.T, stateDir, base string) string {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(stateDir, base+"-*"))
	require.NoError(t, err)
	require.Len(t, matches, 1, "workspaces named %s", base)
	return filepath.Base(matches[0])
}

// start creates a workspace named name with ws claude, as session id,
// which Claude Code then lists, idle, in the workspace, and returns its
// path.
func (e *lifetimeE2E) start(t *testing.T, name, id string) string {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(e.scratch, "next-id"), []byte(id), 0o600))
	require.Equal(t, exitOK, e.run(t, "claude", "--name", name, "n", "--", "fix it"), "stderr: %s", e.stderr.String())
	id, _, ok := strings.Cut(e.stdout.String(), "  ")
	require.True(t, ok, "ws claude printed %q", e.stdout.String())
	// A child that a parallel test forked while creation held the lock
	// holds it too until that child execs.
	require.Eventually(t, func() bool {
		held, err := lockfile.HeldExclusively(filepath.Join(e.paths.State, id, "lock"))
		return err == nil && !held
	}, 5*time.Second, 10*time.Millisecond, "creation lock still held")
	return filepath.Join(e.paths.Workspaces, id)
}

// calls is the stop, rm, and respawn commands the fake claude ran.
func (e *lifetimeE2E) calls(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(e.scratch, "calls"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	require.NoError(t, err)
	return strings.Fields(strings.ReplaceAll(string(data), " ", "_"))
}

// writeClaudeJSON writes Claude Code's config at path, trusting dirs.
func writeClaudeJSON(t *testing.T, path string, dirs ...string) {
	t.Helper()
	projects := map[string]any{}
	for _, dir := range dirs {
		projects[dir] = map[string]any{"hasTrustDialogAccepted": true}
	}
	data, err := json.Marshal(map[string]any{"projects": projects})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, data, 0o600))
}

// trustedDirsIn are the directories Claude Code's config at path trusts,
// sorted.
func trustedDirsIn(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	var got map[string]map[string]map[string]any
	require.NoError(t, json.Unmarshal(data, &got))
	var dirs []string
	for dir, p := range got["projects"] {
		if p["hasTrustDialogAccepted"] == true {
			dirs = append(dirs, dir)
		}
	}
	slices.Sort(dirs)
	return dirs
}

// takeLock takes the lock at path once it is free. A process that another
// parallel test forks holds a copy of this process's descriptors until it
// execs, so a lock this process has just released can look held for a
// moment.
func takeLock(t *testing.T, path string) *lockfile.Lock {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for {
		l, ok, err := lockfile.TryExclusiveLock(path)
		require.NoError(t, err)
		if ok {
			return l
		}
		select {
		case <-ctx.Done():
			require.FailNow(t, "the lock is still held", path)
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// agentJSON is one background session as `claude agents --json` prints
// it, idle with a process.
func agentJSON(id, cwd string) string {
	return fmt.Sprintf(`{"pid":4242,"id":%q,"cwd":%q,"kind":"background","startedAt":%d,"sessionId":"uuid-%s","name":"x","status":"idle","state":"blocked"}`,
		id, cwd, time.Now().Add(-time.Minute).UnixMilli(), id)
}

// stoppedAgentJSON is one background session as `claude agents --json`
// prints it with no process, created an hour ago.
func stoppedAgentJSON(id, cwd string) string {
	return fmt.Sprintf(`{"id":%q,"cwd":%q,"kind":"background","startedAt":%d,"sessionId":"uuid-%s","name":"x","state":"stopped"}`,
		id, cwd, time.Now().Add(-time.Hour).UnixMilli(), id)
}

// fakeLifetimeClaude writes an executable sh script standing in for
// claude 2.1.303: `agents` prints dir/agents.json, `stop`, `rm`, and
// `respawn` append "<command> <id>" to dir/calls, `respawn` then replaces
// dir/agents.json with dir/respawned.json if there is one, and `--bg`
// starts the session in dir/next-id. The background service's pid is in
// dir/daemon-pid while one runs: `daemon stop` and `daemon run` append
// their command to dir/calls, `daemon stop` fails if dir/fail-stop exists
// and otherwise removes the pid, `daemon run` writes its own pid and
// exits, and `daemon status` prints the pid, or fails without one.
func fakeLifetimeClaude(t *testing.T, dir string) string {
	t.Helper()
	path := filepath.Join(dir, "claude")
	script := "#!/bin/sh\n" +
		"dir=" + dir + "\n" +
		`case "$1" in` + "\n" +
		`--version) echo "2.1.303 (Claude Code)" ;;` + "\n" +
		`agents) cat "$dir/agents.json" ;;` + "\n" +
		`stop|rm) echo "$1 $2" >> "$dir/calls" ;;` + "\n" +
		`respawn) echo "$1 $2" >> "$dir/calls"; if [ -f "$dir/respawned.json" ]; then cp "$dir/respawned.json" "$dir/agents.json"; fi ;;` + "\n" +
		`--bg) printf 'backgrounded · %s · x\n' "$(cat "$dir/next-id")" ;;` + "\n" +
		`daemon) case "$2" in` + "\n" +
		`  stop) echo "$1 $2" >> "$dir/calls"; if [ -f "$dir/fail-stop" ]; then echo "stop failed" >&2; exit 1; fi; rm -f "$dir/daemon-pid" ;;` + "\n" +
		`  run) echo "$1 $2" >> "$dir/calls"; echo $$ > "$dir/daemon-pid.tmp"; mv "$dir/daemon-pid.tmp" "$dir/daemon-pid" ;;` + "\n" +
		`  status) [ -f "$dir/daemon-pid" ] || exit 1; printf 'pid:     %s\nversion: 2.1.303\nuptime:  1s\norigin:  foreground\n' "$(cat "$dir/daemon-pid")" ;;` + "\n" +
		`  *) exit 1 ;;` + "\n" +
		`  esac ;;` + "\n" +
		`*) exit 1 ;;` + "\n" +
		"esac\n"
	exectest.WriteScript(t, path, script)
	return path
}

// claudeEnv is an App for ws claude whose workspace store creates
// workspace x with a real, held lock, and whose claude client starts
// session e8cdf5d8 with a prompt.
type claudeEnv struct {
	app      *App
	stdout   *bytes.Buffer
	stderr   *bytes.Buffer
	store    *workspaceStoreMock
	claude   *claudeClientMock
	ws       workspace.Workspace
	lockPath string
}

func newClaudeEnv(t *testing.T) *claudeEnv {
	t.Helper()
	app, stdout, stderr := newTestApp()
	e := &claudeEnv{
		app:    app,
		stdout: stdout,
		stderr: stderr,
		ws: workspace.Workspace{ID: "x", Path: "/cfg/workspaces/x", Repos: []workspace.Repo{
			{ID: "github.com/bobcob7/buff-bear", Path: "buff-bear", Ref: "main", RefKind: "branch", Commit: "3f2a9c1e"},
		}},
		lockPath: filepath.Join(t.TempDir(), "lock"),
	}
	e.store = &workspaceStoreMock{
		CreateFunc: func(context.Context, workspace.CreateOptions) (workspace.Workspace, *lockfile.Lock, error) {
			lock, ok, err := lockfile.TryExclusiveLock(e.lockPath)
			require.NoError(t, err)
			require.True(t, ok)
			return e.ws, lock, nil
		},
		RecordAgentSessionFunc: func(string, workspace.AgentSession) error { return nil },
		TrustFunc:              func(string) (workspace.Trust, error) { return workspace.Trust{}, fs.ErrNotExist },
		RemoveFunc:             func(string, workspace.RemoveOptions) error { return nil },
		WarningsFunc:           func() []string { return nil },
		ContainingFunc: func(string) (workspace.Workspace, error) {
			return workspace.Workspace{}, workspace.ErrNotFound
		},
		FindFunc: func(arg string) (workspace.Workspace, error) {
			if arg == "fix-login-d8efb24f" {
				return workspace.Workspace{ID: arg}, nil
			}
			return workspace.Workspace{}, workspace.ErrNotFound
		},
	}
	e.claude = &claudeClientMock{
		CheckFunc: func(context.Context) error { return nil },
		StartFunc: func(context.Context, claude.StartOptions) (claude.Started, error) {
			return claude.Started{ID: "e8cdf5d8"}, nil
		},
		TrustFunc:  func(context.Context, string, string, func(string, bool) error) error { return nil },
		AttachFunc: func(context.Context, string) error { return nil },
		RemoveFunc: func(context.Context, string) error { return nil },
	}
	app.cache, app.workspaces, app.claude = stubCache(), e.store, e.claude
	app.paths = testPaths()
	// ws claude writes timings under the state dir of the workspace the fake
	// store returns; /cfg is not writable, so give the state its own dir.
	app.paths.State = t.TempDir()
	app.getwd = func() (string, error) { return "/somewhere", nil }
	return e
}

// reportsSucceed gives workspace x its state directory and a daemon that
// takes every report.
func (e *claudeEnv) reportsSucceed(t *testing.T) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Join(e.app.paths.State, "x"), 0o700))
	mc := &mailClientMock{MailReportFunc: func(context.Context, mailapi.ReportRequest) (mailapi.Sent, error) { return mailapi.Sent{}, nil }}
	e.app.dialMail = func(context.Context, bool) (mailClient, error) { return mc, nil }
}

// idle makes the session start without a prompt.
func (e *claudeEnv) idle() {
	e.claude.StartFunc = func(context.Context, claude.StartOptions) (claude.Started, error) {
		return claude.Started{ID: "e8cdf5d8", Idle: true}, nil
	}
}

// termFrame is one answer of a scripted terminal's Next.
type termFrame struct {
	data []byte
	exit *envproto.TerminalExit
	err  error
}

// termEnv is an App wired to a scripted remote terminal, a stdin pipe, and
// fake raw-mode, size, signal and pause seams.
type termEnv struct {
	app      *App
	stdout   *bytes.Buffer
	term     *remoteTerminalMock
	frames   chan termFrame
	stdinW   *io.PipeWriter
	mu       sync.Mutex
	inputs   [][]byte
	resizes  [][2]int
	closed   int
	raw      int
	restored int
	pauses   []time.Duration
	winch    chan<- os.Signal
	opened   []envproto.TerminalOpenArgs
	size     [2]int
	notified []os.Signal
	stopped  int
}

func newTermEnv(t *testing.T) *termEnv {
	t.Helper()
	e := &termEnv{frames: make(chan termFrame, 16), size: [2]int{100, 30}}
	stdinR, stdinW := io.Pipe()
	e.stdinW = stdinW
	t.Cleanup(func() { _ = stdinW.Close() })
	m := newMockedApp()
	e.app, e.stdout = m.app, m.stdout
	e.app.stdin = stdinR
	e.term = &remoteTerminalMock{
		NextFunc: func() ([]byte, *envproto.TerminalExit, error) {
			f := <-e.frames
			return f.data, f.exit, f.err
		},
		InputFunc: func(p []byte) error {
			e.mu.Lock()
			defer e.mu.Unlock()
			e.inputs = append(e.inputs, bytes.Clone(p))
			return nil
		},
		ResizeFunc: func(cols, rows int) error {
			e.mu.Lock()
			defer e.mu.Unlock()
			e.resizes = append(e.resizes, [2]int{cols, rows})
			return nil
		},
		CloseFunc: func() error {
			e.mu.Lock()
			e.closed++
			e.mu.Unlock()
			e.frames <- termFrame{exit: &envproto.TerminalExit{Reason: "closed"}}
			return nil
		},
	}
	opener := &terminalOpenerMock{OpenTerminalFunc: func(_ context.Context, _ string, args envproto.TerminalOpenArgs) (remoteTerminal, envproto.TerminalOpenResult, error) {
		e.mu.Lock()
		e.opened = append(e.opened, args)
		e.mu.Unlock()
		return e.term, envproto.TerminalOpenResult{SID: "0123456789abcdef"}, nil
	}}
	e.app.dialTerminals = func(context.Context) (terminalOpener, error) { return opener, nil }
	e.app.stdinTerminal = func() bool { return true }
	e.app.rawMode = func() (func(), error) {
		e.mu.Lock()
		e.raw++
		e.mu.Unlock()
		return func() {
			e.mu.Lock()
			e.restored++
			e.mu.Unlock()
		}, nil
	}
	e.app.termSize = func() (int, int, error) {
		e.mu.Lock()
		defer e.mu.Unlock()
		return e.size[0], e.size[1], nil
	}
	e.app.pause = func(_ context.Context, d time.Duration) {
		e.mu.Lock()
		e.pauses = append(e.pauses, d)
		e.mu.Unlock()
	}
	e.app.notify = func(c chan<- os.Signal, sigs ...os.Signal) {
		e.mu.Lock()
		e.winch = c
		e.notified = append([]os.Signal(nil), sigs...)
		e.mu.Unlock()
	}
	e.app.stopNotify = func(chan<- os.Signal) {
		e.mu.Lock()
		e.stopped++
		e.mu.Unlock()
	}
	return e
}

func exited(code int) *envproto.TerminalExit {
	return &envproto.TerminalExit{Code: &code, Reason: "exited"}
}

// claudeE2E is a real App with local upstreams, configured in a temp dir,
// whose claude is fakeClaudeScript.
type claudeE2E struct {
	app     *App
	paths   config.Paths
	scratch string
	// claudeJSON is Claude Code's global config, in its own temp
	// CLAUDE_CONFIG_DIR; it trusts the workspace root.
	claudeJSON string
	stdout     *bytes.Buffer
	stderr     *bytes.Buffer
	// up holds the upstream repo o/n.
	up *gittest.Upstream
}

func newClaudeE2E(t *testing.T, bgBody string) *claudeE2E {
	t.Helper()
	up := gittest.NewUpstream(t)
	up.Repo(t, "o", "n")
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	e := &claudeE2E{paths: config.NewPaths(filepath.Join(root, "cfg")), scratch: filepath.Join(root, "scratch"), claudeJSON: filepath.Join(root, "claude-config", ".claude.json"), stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}, up: up}
	require.NoError(t, os.MkdirAll(e.scratch, 0o750))
	require.NoError(t, os.MkdirAll(filepath.Dir(e.claudeJSON), 0o700))
	e.trustRoot(t, true)
	environ := append(slices.Clone(up.Environ), "CLAUDE_CONFIG_DIR="+filepath.Dir(e.claudeJSON))
	configs := &configLoaderMock{LoadFunc: func(string) (config.Paths, config.Config, error) {
		return e.paths, config.Config{Defaults: config.Defaults{Host: gittest.Host, Owners: []string{"o"}}, Claude: config.Claude{ConfigDir: config.ClaudeConfigShared}}, nil
	}}
	e.app = New("test", nil, e.stdout, e.stderr, configs, environ)
	e.app.claude = noOverlayPool(claude.New(slog.New(slog.NewJSONHandler(io.Discard, nil)), fakeClaudeScript(t, e.scratch, bgBody), environ))
	return e
}

// trustRoot writes Claude Code's config with the workspace root trusted
// or not.
func (e *claudeE2E) trustRoot(t *testing.T, trusted bool) {
	t.Helper()
	if trusted {
		writeClaudeJSON(t, e.claudeJSON, e.paths.Workspaces)
		return
	}
	writeClaudeJSON(t, e.claudeJSON)
}

// fakeClaudeScript writes an executable sh script standing in for claude
// 2.1.303. For --bg it records its arguments, working directory, and
// whether fd 3 is open in dir/out, then runs bgBody.
func fakeClaudeScript(t *testing.T, dir, bgBody string) string {
	t.Helper()
	path := filepath.Join(dir, "claude")
	script := "#!/bin/sh\n" +
		`if [ "$1" = --version ]; then echo "2.1.303 (Claude Code)"; exit 0; fi` + "\n" +
		`{ printf '%s\n' "$@"; echo "pwd=$(pwd -P)"; [ -e /dev/fd/3 ] && echo "fd3=open"; } > "` + dir + `/out"` + "\n" +
		bgBody + "\n"
	exectest.WriteScript(t, path, script)
	return path
}

func (e *claudeEnv) run(t *testing.T, args ...string) error {
	t.Helper()
	return e.app.runClaude(t.Context(), &claudeOptions{specs: []string{"buff-bear"}, claudeArgs: args})
}

// hintEnv is a claude test env whose artifact store is a temp dir, holding
// one artifact, whose id it returns.
func hintEnv(t *testing.T) (*claudeEnv, string) {
	t.Helper()
	e := newClaudeEnv(t)
	e.app.paths = config.NewPaths(t.TempDir())
	e.app.now = testNow
	rec, err := e.app.artifactStore().Add(t.Context(), &artifact.NewArtifact{Name: "login.txt", Data: []byte("hi"), By: artifact.Person()})
	require.NoError(t, err)
	return e, rec.ID
}

// noOverlayPool is a Pool over c with no overlays, so a real Client can be a
// claudeClient.
func noOverlayPool(c *claude.Client) *claude.Pool {
	return claude.NewPool(c, func() ([]claude.Overlay, error) { return nil, nil }, nil)
}
