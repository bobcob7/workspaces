package cli

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/config"
	"github.com/bobcob7/workspaces/internal/machine"
)

// verdictSchema is a small valid result schema for the spawn tests.
const verdictSchema = `{"type":"object","properties":{"verdict":{"type":"string"}},"required":["verdict"]}`

// schemaFor is the schema a local spawn asks for: prepareResultSchema's
// opts.schema, and its error.
func schemaFor(a *App, opts *machineSpawnOptions) ([]byte, error) {
	err := a.prepareResultSchema(opts, false)
	return opts.schema, err
}

func TestApp_spawnResultSchema(t *testing.T) {
	t.Run("no schema is nil and reads nothing", func(t *testing.T) {
		e := newClaudeEnv(t)
		got, err := schemaFor(e.app, spawnOptions("fix it"))
		require.NoError(t, err)
		assert.Nil(t, got)
	})
	t.Run("an inline JSON schema is read as written", func(t *testing.T) {
		e := newClaudeEnv(t)
		opts := spawnOptions("fix it")
		opts.resultSchema = verdictSchema
		got, err := schemaFor(e.app, opts)
		require.NoError(t, err)
		require.NotNil(t, got)
		assert.JSONEq(t, verdictSchema, string(got))
	})
	t.Run("a path is read from the working directory", func(t *testing.T) {
		e := newClaudeEnv(t)
		path := filepath.Join(t.TempDir(), "schema.json")
		require.NoError(t, os.WriteFile(path, []byte(verdictSchema), 0o600))
		opts := spawnOptions("fix it")
		opts.resultSchema = path
		got, err := schemaFor(e.app, opts)
		require.NoError(t, err)
		assert.JSONEq(t, verdictSchema, string(got))
	})
	t.Run("- reads the schema from stdin", func(t *testing.T) {
		e := newClaudeEnv(t)
		e.app.stdin = strings.NewReader(verdictSchema)
		opts := spawnOptions("fix it")
		opts.resultSchema = "-"
		got, err := schemaFor(e.app, opts)
		require.NoError(t, err)
		assert.JSONEq(t, verdictSchema, string(got))
	})
	t.Run("a role's result_schema applies, a path relative to the roles dir", func(t *testing.T) {
		e := roleSpawnEnv(t)
		require.NoError(t, os.MkdirAll(e.app.paths.MachineRoles, 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(e.app.paths.MachineRoles, "verdict.json"), []byte(verdictSchema), 0o600))
		cfg := testConfig()
		cfg.Runner.Roles = map[string]config.RunnerRole{"implementer": {ResultSchema: "verdict.json"}}
		e.app.config = cfg
		got, err := schemaFor(e.app, roleSpawnOptions())
		require.NoError(t, err)
		require.NotNil(t, got)
		assert.JSONEq(t, verdictSchema, string(got))
	})
	t.Run("a role's result_schema may be inline JSON", func(t *testing.T) {
		e := roleSpawnEnv(t)
		cfg := testConfig()
		cfg.Runner.Roles = map[string]config.RunnerRole{"implementer": {ResultSchema: verdictSchema}}
		e.app.config = cfg
		got, err := schemaFor(e.app, roleSpawnOptions())
		require.NoError(t, err)
		assert.JSONEq(t, verdictSchema, string(got))
	})
	t.Run("the flag wins over the role's result_schema", func(t *testing.T) {
		e := roleSpawnEnv(t)
		cfg := testConfig()
		cfg.Runner.Roles = map[string]config.RunnerRole{"implementer": {ResultSchema: `{"type":"string"}`}}
		e.app.config = cfg
		opts := roleSpawnOptions()
		opts.resultSchema = verdictSchema
		got, err := schemaFor(e.app, opts)
		require.NoError(t, err)
		assert.JSONEq(t, verdictSchema, string(got))
	})
	t.Run("an invalid schema is usage", func(t *testing.T) {
		e := newClaudeEnv(t)
		opts := spawnOptions("fix it")
		opts.resultSchema = `{"type":"nope"}`
		_, err := schemaFor(e.app, opts)
		requireCode(t, codeUsage, err)
	})
	t.Run("a remote $ref is usage", func(t *testing.T) {
		e := newClaudeEnv(t)
		opts := spawnOptions("fix it")
		opts.resultSchema = `{"$ref":"https://example.com/schema.json"}`
		_, err := schemaFor(e.app, opts)
		requireCode(t, codeUsage, err)
	})
	t.Run("a schema is refused for a child on another environment", func(t *testing.T) {
		e := newClaudeEnv(t)
		opts := spawnOptions("fix it")
		opts.resultSchema = verdictSchema
		requireCode(t, codeUsage, e.app.prepareResultSchema(opts, true))
		assert.Nil(t, opts.schema)
	})
	t.Run("a file over 64 KiB is usage and is not read whole", func(t *testing.T) {
		e := newClaudeEnv(t)
		path := filepath.Join(t.TempDir(), "big.json")
		require.NoError(t, os.WriteFile(path, []byte("{"+strings.Repeat(" ", 1<<20)+"}"), 0o600))
		opts := spawnOptions("fix it")
		opts.resultSchema = path
		_, err := schemaFor(e.app, opts)
		requireCode(t, codeUsage, err)
	})
	t.Run("an endless stdin is usage and is read only up to the limit", func(t *testing.T) {
		e := newClaudeEnv(t)
		r := &endlessReader{}
		e.app.stdin = r
		opts := spawnOptions("fix it")
		opts.resultSchema = "-"
		_, err := schemaFor(e.app, opts)
		requireCode(t, codeUsage, err)
		assert.LessOrEqual(t, r.read, 1<<20)
	})
	t.Run("a schema over 64 KiB is usage", func(t *testing.T) {
		e := newClaudeEnv(t)
		opts := spawnOptions("fix it")
		opts.resultSchema = "{" + strings.Repeat(" ", 64<<10) + "}"
		_, err := schemaFor(e.app, opts)
		requireCode(t, codeUsage, err)
	})
}

// endlessReader yields spaces forever and counts them, so a read that is not
// bounded never ends (the test would hang) and one that is shows in read.
type endlessReader struct{ read int }

func (r *endlessReader) Read(p []byte) (int, error) {
	if r.read > 1<<30 {
		return 0, io.ErrUnexpectedEOF
	}
	for i := range p {
		p[i] = ' '
	}
	r.read += len(p)
	return len(p), nil
}

func TestApp_runMachineSpawn_resultSchema(t *testing.T) {
	t.Run("a spawn with --result-schema stores the schema and its hash, and asks for a verdict", func(t *testing.T) {
		e := roleSpawnEnv(t)
		opts := spawnOptions("fix it")
		opts.resultSchema = verdictSchema
		require.NoError(t, e.app.runMachineSpawn(t.Context(), opts))
		require.Len(t, e.claude.StartCalls(), 1)
		args := e.claude.StartCalls()[0].Opts.Args
		require.NotEmpty(t, args)
		assert.Equal(t, "fix it\n\n"+resultSchemaPrompt, args[0])
		store := machine.NewStore(e.app.paths.State)
		schema, err := store.ReadSchema("boss", "x")
		require.NoError(t, err)
		assert.JSONEq(t, verdictSchema, string(schema))
		rec, err := store.Read("boss", "x")
		require.NoError(t, err)
		require.NotNil(t, rec.Spawn)
		assert.Len(t, rec.Spawn.ResultSchema, 64)
		assert.Equal(t, machine.DefaultPass, rec.Spawn.Pass)
		assert.Equal(t, machine.DefaultFail, rec.Spawn.Fail)
	})
	t.Run("a role's result_schema is stored and the role's prompt ends with the verdict line", func(t *testing.T) {
		e := roleSpawnEnv(t)
		cfg := testConfig()
		cfg.Runner.Roles = map[string]config.RunnerRole{"implementer": {ResultSchema: verdictSchema}}
		e.app.config = cfg
		require.NoError(t, e.app.runMachineSpawn(t.Context(), roleSpawnOptions()))
		require.Len(t, e.claude.StartCalls(), 1)
		args := e.claude.StartCalls()[0].Opts.Args
		require.NotEmpty(t, args)
		assert.True(t, strings.HasSuffix(args[0], "\n\n"+resultSchemaPrompt), args[0])
		store := machine.NewStore(e.app.paths.State)
		schema, err := store.ReadSchema("boss", "x")
		require.NoError(t, err)
		assert.JSONEq(t, verdictSchema, string(schema))
		rec, err := store.Read("boss", "x")
		require.NoError(t, err)
		require.NotNil(t, rec.Spawn)
		assert.Len(t, rec.Spawn.ResultSchema, 64)
	})
	t.Run("a spawn with a schema and no prompt starts the child with the verdict line alone", func(t *testing.T) {
		e := roleSpawnEnv(t)
		opts := spawnOptions()
		opts.resultSchema = verdictSchema
		require.NoError(t, e.app.runMachineSpawn(t.Context(), opts))
		require.Len(t, e.claude.StartCalls(), 1)
		assert.Equal(t, []string{resultSchemaPrompt}, e.claude.StartCalls()[0].Opts.Args)
	})
	t.Run("an invalid schema refuses the spawn before anything starts", func(t *testing.T) {
		e := roleSpawnEnv(t)
		opts := spawnOptions("fix it")
		opts.resultSchema = `{"type":"nope"}`
		err := e.app.runMachineSpawn(t.Context(), opts)
		requireCode(t, codeUsage, err)
		assert.Empty(t, e.store.CreateCalls())
		assert.Empty(t, e.claude.StartCalls())
	})
	t.Run("without a schema the prompt and the store are unchanged", func(t *testing.T) {
		e := roleSpawnEnv(t)
		require.NoError(t, e.app.runMachineSpawn(t.Context(), spawnOptions("fix it")))
		require.Len(t, e.claude.StartCalls(), 1)
		assert.Equal(t, []string{"fix it"}, e.claude.StartCalls()[0].Opts.Args)
		schema, err := machine.NewStore(e.app.paths.State).ReadSchema("boss", "x")
		require.NoError(t, err)
		assert.Nil(t, schema)
	})
}

func TestApp_runMachineSpawnRunner_resultSchema(t *testing.T) {
	t.Run("a ws child stores its result schema under its own root, with no tree", func(t *testing.T) {
		e := newRunnerEnv(t, runnerToml)
		code := e.app.execute(t.Context(), e.app.newRootCmd(), []string{"machine", "spawn", "--runner", "ws", "--name", "Fix Login", "--result-schema", verdictSchema, "--", "fix it"})
		require.Equal(t, exitOK, code, e.stderr.String())
		store := machine.NewStore(e.app.paths.State)
		schema, err := store.ReadSchema("fix-login-d8efb24f", "fix-login-d8efb24f")
		require.NoError(t, err)
		assert.JSONEq(t, verdictSchema, string(schema))
		rec, err := store.Read("fix-login-d8efb24f", "fix-login-d8efb24f")
		require.NoError(t, err)
		require.NotNil(t, rec.Spawn)
		assert.Len(t, rec.Spawn.ResultSchema, 64)
	})
	t.Run("an invalid schema on a ws child creates nothing", func(t *testing.T) {
		e := newRunnerEnv(t, runnerToml)
		code := e.app.execute(t.Context(), e.app.newRootCmd(), []string{"machine", "spawn", "--runner", "ws", "--name", "Fix Login", "--result-schema", `{"type":"nope"}`, "--", "fix it"})
		assert.Equal(t, exitUsage, code)
		assert.Empty(t, e.store.CreateCalls())
	})
}

func TestApp_runMachineSpawn_headlessResultSchema(t *testing.T) {
	t.Run("a claude-headless child stores its result schema under its own root", func(t *testing.T) {
		e := newRunnerEnv(t, headlessToml)
		code := e.app.execute(t.Context(), e.app.newRootCmd(), []string{"machine", "spawn", "--runner", "claude-headless", "--name", "Fix Login", "--result-schema", verdictSchema, "--", "fix it"})
		require.Equal(t, exitOK, code, e.stderr.String())
		store := machine.NewStore(e.app.paths.State)
		schema, err := store.ReadSchema("fix-login-d8efb24f", "fix-login-d8efb24f")
		require.NoError(t, err)
		assert.JSONEq(t, verdictSchema, string(schema))
		rec, err := store.Read("fix-login-d8efb24f", "fix-login-d8efb24f")
		require.NoError(t, err)
		require.NotNil(t, rec.Spawn)
		assert.Len(t, rec.Spawn.ResultSchema, 64)
	})
}
