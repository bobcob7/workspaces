package cli

import (
	"context"

	"github.com/bobcob7/workspaces/internal/workspace"
)

// trustKeeper re-asserts the Claude Code trust a workspace's session needs
// before ws restore, ws restart or ws continue respawns or continues it, and
// before ws send or agent.send types into it (ADR 0091, D5; ADR 0101).
type trustKeeper struct {
	app *App
	// warn takes what goes wrong in telling the person; nil keeps it with the
	// command's warnings.
	warn func(...string)
}

// EnsureTrust trusts ws's session directory in the config that owns the
// workspace, below the workspaces root, recording any trust it adds first so
// removal takes it back. A project entry ws created for the same directory
// before, and Claude Code has since set to untrusted, stays recorded as
// created, so removal still deletes it.
// The person is told when trusting fails, and when it works again.
func (k trustKeeper) EnsureTrust(ctx context.Context, ws *workspace.Workspace) error {
	a := k.app
	record := func(dir string, created bool) error {
		if old, err := a.workspaces.Trust(ws.ID); err == nil && old.Dir == dir {
			created = created || old.CreatedEntry
		}
		return a.workspaces.RecordTrust(ws.ID, dir, created)
	}
	err := a.claude.Trust(ctx, ws.TrustDir(), a.paths.Workspaces, record)
	warn := k.warn
	if warn == nil {
		warn = a.warnConcurrently
	}
	a.reportTrust(ctx, ws, err, warn)
	return err
}
