package cli

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"github.com/bobcob7/workspaces/internal/claudehost"
	"github.com/bobcob7/workspaces/internal/runner"
)

// wideningFlags are claude options that widen what a child may do: its
// permission mode, extra directories, other settings, other allow rules and
// other tool servers. A strict headless child may not hand them to a child.
// A name ending in "*" is a prefix (--dangerously-skip-permissions, ...).
//
//nolint:gochecknoglobals // a read-only list
var wideningFlags = []string{
	"--permission-mode", "--dangerously*", "--allow-dangerously*", "--permission-prompt-tool",
	"--add-dir", "--settings", "--setting-sources", "--allowedTools", "--allowed-tools", "--mcp-config",
	"--plugin-dir", "--agents",
}

// wideningArg is the first of args that is a widening claude option, as
// `--flag` or `--flag=value`, before any `--`; "" if there is none.
func wideningArg(args []string) string {
	for _, arg := range args {
		if arg == "--" {
			return ""
		}
		name, _, _ := strings.Cut(arg, "=")
		for _, flag := range wideningFlags {
			if prefix, ok := strings.CutSuffix(flag, "*"); ok && strings.HasPrefix(name, prefix) {
				return name
			}
			if name == flag {
				return name
			}
		}
	}
	return ""
}

// checkStrictSpawn refuses a widening claude option when the caller is a
// claude-headless child under the strict policy: otherwise `ws machine
// spawn -- "<prompt>" --permission-mode bypassPermissions`, which the strict
// allow list permits, would start an unrestricted child. A caller that is not
// a strict headless child, or has no run, is not restricted.
func (a *App) checkStrictSpawn(caller string, args []string) error {
	flag := wideningArg(args)
	if flag == "" {
		return nil
	}
	run, err := runner.FilesFor(a.paths.State, caller).ReadRun()
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return newError(codeInternal, fmt.Errorf("reading the caller's run: %w", err))
	}
	if run.Kind != runner.KindClaudeHeadless {
		return nil
	}
	// A headless run without a claude block has no recorded policy: strict, the default.
	if run.Claude != nil && cmp.Or(run.Claude.Policy, claudehost.PolicyStrict) != claudehost.PolicyStrict {
		return nil
	}
	return usageErrorf("%s can't be passed to a child from a session under the strict permission policy: it would widen what the child may do", flag)
}
