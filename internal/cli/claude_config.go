package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/bobcob7/workspaces/internal/claude"
	"github.com/bobcob7/workspaces/internal/config"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// claudeOverlays lists the workspaces' config overlays under the state
// directory (ADR 0085). Before the paths are set there are none.
func (a *App) claudeOverlays() ([]claude.Overlay, error) {
	if a.paths.State == "" {
		return nil, nil
	}
	dirs, err := filepath.Glob(filepath.Join(a.paths.State, "*", "claude"))
	if err != nil {
		return nil, err
	}
	var overlays []claude.Overlay
	for _, dir := range dirs {
		if _, err := os.Stat(filepath.Join(dir, claude.OverlayMarker)); err != nil {
			continue
		}
		id := filepath.Base(filepath.Dir(dir))
		overlays = append(overlays, claude.Overlay{ConfigDir: dir, WorkspaceDir: filepath.Join(a.paths.Workspaces, id)})
	}
	return overlays, nil
}

// claudeConfigMode is the flag, else $WS_CLAUDE_CONFIG_DIR, else
// [claude] config_dir, else auto. A bad flag or variable is usage.
func (a *App) claudeConfigMode(flag string) (string, error) {
	if flag != "" {
		return validClaudeConfigMode(flag, "--claude-config-dir")
	}
	if v := envValue(a.environ, "WS_CLAUDE_CONFIG_DIR"); v != "" {
		return validClaudeConfigMode(v, "WS_CLAUDE_CONFIG_DIR")
	}
	return a.config.Claude.Mode(), nil
}

func validClaudeConfigMode(mode, source string) (string, error) {
	if config.ValidClaudeConfigMode(mode) {
		return mode, nil
	}
	return "", usageErrorf("%s must be auto, workspace or shared, not %q", source, mode)
}

// checkClaudeConfigDirFlag refuses --claude-config-dir where the remote
// environment or the ws runner decides the config directory.
func checkClaudeConfigDirFlag(flag string, remote bool, runner string) error {
	switch {
	case flag == "":
		return nil
	case remote:
		return usageErrorf("--claude-config-dir can't be used with --env; the environment's own setting applies")
	case runner == config.RunnerWS || runner == config.RunnerClaudeHeadless:
		return usageErrorf("--claude-config-dir can't be used with --runner %s", runner)
	}
	return nil
}

// checkClaudeConfigFlag is checkClaudeConfigDirFlag, and the flag or
// variable's mode must be valid, before anything is created.
func (a *App) checkClaudeConfigFlag(flag string, remote bool, runner string) error {
	if err := checkSpawnFlags(flag, remote, runner); err != nil {
		return err
	}
	_, err := a.claudeConfigMode(flag)
	return err
}

// claudeStart is the config directory and extra environment of the session
// ws starts in ws (ADR 0085). Extra always holds WS_CONFIG_DIR=<CONFIG_DIR>.
// shared: ("", extra). Otherwise it seeds CONFIG_DIR/state/<id>/claude from
// the base, adds the sign-in token from secrets.env, and checks sign-in. Not
// signed in removes the overlay: workspace mode fails claude_signed_out,
// auto warns and shares the base. A cancelled ctx removes it and returns the
// context's error instead.
func (a *App) claudeStart(ctx context.Context, ws *workspace.Workspace, mode string) (configDir string, extra []string, err error) {
	shared := []string{"WS_CONFIG_DIR=" + a.paths.Root}
	if mode == config.ClaudeConfigShared {
		return "", shared, nil
	}
	dir := filepath.Join(a.paths.State, ws.ID, "claude")
	extra, err = a.overlayStart(ctx, dir, a.trustedDirs(ws))
	if err == nil {
		return dir, extra, nil
	}
	if rmErr := os.RemoveAll(dir); rmErr != nil {
		a.warned = append(a.warned, fmt.Sprintf("removing the overlay %s: %v", dir, rmErr))
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return "", nil, ctxErr
	}
	if mode == config.ClaudeConfigWorkspace {
		return "", nil, newError(codeClaudeSignedOut, err)
	}
	a.warned = append(a.warned, fmt.Sprintf("Claude Code isn't signed in for a separate config directory (%v); the agent shares %s", err, claude.BaseConfigDir(a.environ)))
	return "", shared, nil
}

// trustedDirs are the directories below the workspaces root whose trust the
// overlay of ws keeps when it is seeded: the workspace directory, its legacy
// session directory and the
// directory its state/<id>/trust record names (issue 166).
func (a *App) trustedDirs(ws *workspace.Workspace) []string {
	dirs := []string{ws.Path, ws.TrustDir()}
	if t, err := a.workspaces.Trust(ws.ID); err == nil {
		dirs = append(dirs, t.Dir)
	}
	return dirs
}

// overlayStart seeds dir as an overlay of the base and returns the start
// environment, or the reason Claude Code isn't signed in there.
func (a *App) overlayStart(ctx context.Context, dir string, keep []string) ([]string, error) {
	globalConfig := claude.GlobalConfigFile(claude.BaseEnviron(a.environ))
	if err := claude.SeedOverlay(dir, claude.BaseConfigDir(a.environ), claude.BaseImplicit(a.environ), globalConfig, a.paths.Workspaces, keep...); err != nil {
		return nil, err
	}
	extra := a.overlayEnv()
	signedIn, reason, err := a.claude.SignedIn(ctx, dir, extra)
	if err != nil {
		return nil, err
	}
	if !signedIn {
		return nil, errors.New(reason)
	}
	return extra, nil
}

// overlayEnv is the environment besides CLAUDE_CONFIG_DIR that claude runs
// with for any overlay: the start secrets and WS_CONFIG_DIR. The pool asks
// for it on every use, from several goroutines at once, so an overlay's
// daemon that Respawn or Send starts again has the current sign-in token
// too (ADR 0085).
func (a *App) overlayEnv() []string {
	return append(a.startSecrets(), "WS_CONFIG_DIR="+a.paths.Root)
}

// startSecrets are the sign-in token and API key from secrets.env that the
// environment doesn't already set (ADR 0085).
func (a *App) startSecrets() []string {
	secrets, warnings, err := config.ReadSecrets(a.paths.Root)
	if err != nil {
		warnings = append(warnings, err.Error())
	}
	a.warnConcurrently(warnings...)
	if err != nil {
		return nil
	}
	var env []string
	for _, name := range []string{"CLAUDE_CODE_OAUTH_TOKEN", "ANTHROPIC_API_KEY"} {
		value, ok := secrets[name]
		if ok && !envHas(a.environ, name) {
			env = append(env, name+"="+value)
		}
	}
	return env
}

// warnConcurrently records msgs as warnings unless they already are one. It
// is safe to call from several goroutines, as the pool's are: it guards
// warned against itself, not against the command's own appends, which don't
// run while the pool lists overlays.
func (a *App) warnConcurrently(msgs ...string) {
	a.warnedMu.Lock()
	defer a.warnedMu.Unlock()
	for _, msg := range msgs {
		if !slices.Contains(a.warned, msg) {
			a.warned = append(a.warned, msg)
		}
	}
}

// envHas reports whether environ sets name.
func envHas(environ []string, name string) bool {
	for _, kv := range environ {
		if k, _, ok := strings.Cut(kv, "="); ok && k == name {
			return true
		}
	}
	return false
}

// envValue is name's value in environ, the last one set; "" when unset.
func envValue(environ []string, name string) string {
	value := ""
	for _, kv := range environ {
		if k, v, ok := strings.Cut(kv, "="); ok && k == name {
			value = v
		}
	}
	return value
}
