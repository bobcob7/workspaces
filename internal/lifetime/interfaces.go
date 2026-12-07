package lifetime

import (
	"context"
	"time"

	"github.com/bobcob7/workspaces/internal/claude"
	"github.com/bobcob7/workspaces/internal/runner"
	"github.com/bobcob7/workspaces/internal/workspace"
)

//go:generate go tool moq -out moq_test.go . workspaceStore claudeClient processReader powerReader reviewJudge runnerReader runnerControl trustKeeper

// workspaceStore is the set of workspaces and their state (ADRs 0012,
// 0022, 0023).
type workspaceStore interface {
	CleanLeftovers() []string
	List() ([]workspace.Workspace, error)
	Unknown() ([]string, error)
	Session(id string) (workspace.Session, error)
	Locked(id string) (bool, error)
	Abandoned(id string) (bool, error)
	GuardedDir(id string) (string, error)
	Remove(id string, opts workspace.RemoveOptions) error
	SetParent(id, parent string) (workspace.Workspace, error)
}

// claudeClient runs the Claude Code CLI (ADR 0024).
type claudeClient interface {
	Agents(ctx context.Context, opts claude.ListOptions) ([]claude.Session, error)
	Stop(ctx context.Context, id string) error
	Remove(ctx context.Context, id string) error
	Respawn(ctx context.Context, id string) error
	// Route makes the next call for session id use config directory dir, ""
	// for the base (ADR 0085).
	Route(id, dir string)
	JobExists(id string) (bool, error)
	DaemonStatus(ctx context.Context) (claude.DaemonStatus, error)
	DaemonStatusIn(ctx context.Context, configDir string) (claude.DaemonStatus, error)
	StopDaemon(ctx context.Context) error
	RunDaemon(ctx context.Context) (int, error)
	UsageLimit(s *claude.Session, message string) (*claude.Limit, error)
	Model(s *claude.Session) (string, error)
	Send(ctx context.Context, s *claude.Session, message string) error
}

// processReader reads when a process started from the operating system
// (ADR 0018's stale sessions).
type processReader interface {
	StartTime(pid int) (time.Time, error)
}

// powerReader tells whether the machine is fully awake, rather than in a
// macOS dark wake (ADR 0047).
type powerReader interface {
	Awake(ctx context.Context) (bool, error)
}

// reviewJudge tells whether a workspace is a review whose every profile
// has reported (ADR 0045). A workspace that isn't a review isn't complete.
type reviewJudge interface {
	Complete(ctx context.Context, ws *workspace.Workspace) (bool, error)
}

// trustKeeper re-asserts the Claude Code trust a workspace's session needs
// before it is respawned or continued (ADR 0091, D5).
type trustKeeper interface {
	EnsureTrust(ctx context.Context, ws *workspace.Workspace) error
}

// runnerReader reads runner sessions (ADR 0063); stopping and resuming go
// through the daemon (T19). id is the workspace's id, state/<id>/runner.
type runnerReader interface {
	State(id string, recordedAt time.Time) (state string, pid int, st *runner.Status, run *runner.Run)
	Exists(id string) bool
}

// runnerControl stops and resumes ws runners (ADRs 0063, 0068). Stop returns
// once the runner is no longer running, or an error when it still may be.
type runnerControl interface {
	Stop(ctx context.Context, id string) error
	Resume(ctx context.Context, id string) error
	// Send writes text as the next user turn of a claude-headless run.
	Send(ctx context.Context, id, text string) error
}
