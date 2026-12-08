package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/bobcob7/workspaces/internal/machine"
)

// maxResultSchemaRead bounds what is read for a schema: one byte over the
// limit, so machine.CompileSchema refuses it rather than ws reading more.
const maxResultSchemaRead = 64<<10 + 1

// resultSchemaPrompt is the line §5.2 step 2 appends to a child's first
// prompt, so the child records its verdict with data that matches the schema.
const resultSchemaPrompt = "When you finish, record your verdict with `ws machine result <VERDICT> --file <report> --data <json-file>`; the data must match the schema printed by `ws machine result --schema`."

// prepareResultSchema sets opts.schema to the result schema the spawn asks
// for: --result-schema, else the role's result_schema from config.toml
// (§5.2 step 1). It is read and compiled here, before anything starts, so an
// invalid schema is usage and nothing is created. A schema is refused with
// remote, which can't carry one yet. With a schema the child's first prompt
// gets the verdict line (§5.2 step 2).
func (a *App) prepareResultSchema(opts *machineSpawnOptions, remote bool) error {
	source, fromRole := opts.resultSchema, false
	if source == "" {
		source, fromRole = a.config.ResultSchemaFor(opts.role), true
	}
	if source == "" {
		return nil
	}
	if remote {
		return usageErrorf("--result-schema (or the role's result_schema) can't start a child on another environment yet")
	}
	raw, err := a.readResultSchema(source, fromRole)
	if err != nil {
		return newError(codeUsage, err)
	}
	if _, err := machine.CompileSchema(raw); err != nil {
		return newError(codeUsage, err)
	}
	opts.schema = raw
	opts.claudeArgs = withResultSchemaPrompt(opts.claudeArgs)
	return nil
}

// readResultSchema is the schema source names: - is stdin, inline JSON
// starts with "{", and anything else is a file. A file from a role is
// relative to the machine roles directory; one from the flag, to the
// working directory.
func (a *App) readResultSchema(source string, fromRole bool) ([]byte, error) {
	switch {
	case source == "-":
		if a.stdin == nil {
			return nil, errors.New("reading the result schema from stdin: no stdin")
		}
		return readLimited(a.stdin, source)
	case strings.HasPrefix(strings.TrimSpace(source), "{"):
		return []byte(source), nil
	}
	path := source
	if fromRole && !filepath.IsAbs(path) {
		path = filepath.Join(a.paths.MachineRoles, path)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("reading the result schema: %w", err)
	}
	defer func() { _ = f.Close() }()
	return readLimited(f, path)
}

// readLimited reads at most maxResultSchemaRead bytes of r, named source in
// the error.
func readLimited(r io.Reader, source string) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(r, maxResultSchemaRead))
	if err != nil {
		return nil, fmt.Errorf("reading the result schema from %s: %w", source, err)
	}
	return raw, nil
}

// withResultSchemaPrompt is args with resultSchemaPrompt added to the prompt,
// the first argument. A spawn with no prompt (a role's) gets the line alone.
// args is not changed.
func withResultSchemaPrompt(args []string) []string {
	if len(args) == 0 {
		return []string{resultSchemaPrompt}
	}
	out := slices.Clone(args)
	out[0] += "\n\n" + resultSchemaPrompt
	return out
}
