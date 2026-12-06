package cli

import (
	"context"

	"github.com/bobcob7/workspaces/internal/workspace"
)

// trustKeeper re-asserts the Claude Code trust a workspace's session needs
// before ws restore, ws restart or ws continue respawns or continues it
// (ADR 0091, D5).
type trustKeeper struct{ app *App }

// EnsureTrust trusts ws's session directory in the config that owns the
// workspace, below the trusted workspaces root, recording any trust it adds
// first so removal takes it back. ErrParentUntrusted is returned as is.
func (k trustKeeper) EnsureTrust(ctx context.Context, ws *workspace.Workspace) error {
	a := k.app
	record := func(dir string, created bool) error { return a.workspaces.RecordTrust(ws.ID, dir, created) }
	return a.claude.Trust(ctx, ws.TrustDir(), a.paths.Workspaces, record)
}
