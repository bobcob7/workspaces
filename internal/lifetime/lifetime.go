// Package lifetime keeps each workspace exactly as long as its session:
// it removes workspaces whose session is gone, reads each workspace's
// session for ws list, removes workspaces with their sessions for ws rm,
// respawns agents that aren't running for ws restore, and replaces Claude
// Code's background service and respawns every running session for ws
// restart (ADRs 0015, 0018, 0023, 0024, 0025, 0027).
package lifetime

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/bobcob7/workspaces/internal/agent"
	"github.com/bobcob7/workspaces/internal/mcp"
	"github.com/bobcob7/workspaces/internal/runner"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// Manager decides whether workspaces' sessions are gone, and removes
// them.
type Manager struct {
	log    *slog.Logger
	store  workspaceStore
	claude claudeClient
	procs  processReader
	power  powerReader
	// runners reads runner sessions; nil keeps them, unknown (ADR 0063).
	runners runnerReader
	// control stops and resumes runner sessions; ws rm and ws restore need it
	// for them (ADR 0063).
	control runnerControl
	// stamp is the file whose modification time is when the removal pass
	// last ran.
	stamp string
	// respawnLock is the file ws restore and ws restart lock while they
	// respawn sessions.
	respawnLock string
	// continueLock is the file a ws continue pass locks while it sends
	// messages (ADR 0047).
	continueLock string
	now          func() time.Time
	sleep        func(ctx context.Context, d time.Duration) error
	mu           sync.Mutex
	warnings     []string
	// reviews judges finished reviews, which the removal pass removes;
	// nil keeps them (ADR 0045).
	reviews reviewJudge
	// trust re-asserts a workspace's Claude Code trust before its session
	// is respawned or continued; nil re-asserts nothing (ADR 0091).
	trust trustKeeper
}

// SetTrust makes ws restore, ws restart and ws continue re-assert a
// workspace's Claude Code trust with k before they respawn or continue its
// session (ADR 0091, D5).
func (m *Manager) SetTrust(k trustKeeper) {
	m.trust = k
}

// ensureTrust re-asserts ws's trust before session sessionID is respawned
// or sent to. A failure is a warning: the respawn or send still runs, and
// decides for itself.
func (m *Manager) ensureTrust(ctx context.Context, ws *workspace.Workspace, sessionID string) {
	if m.trust == nil {
		return
	}
	if err := m.trust.EnsureTrust(ctx, ws); err != nil {
		m.warn("couldn't re-trust %s for session %s: %v", ws.TrustDir(), sessionID, err)
	}
}

// route makes session sessionID run under the config directory that ws's
// session record names, before the session is respawned or sent to, so
// ownership doesn't depend on listing order (ADR 0085). A workspace without
// a recorded directory keeps the routing the listing gave.
func (m *Manager) route(ws *workspace.Workspace, sessionID string) {
	sess, err := m.store.Session(ws.ID)
	if errors.Is(err, workspace.ErrNoSession) {
		return
	}
	if err != nil {
		m.warn("couldn't read the session record of %s: %v", ws.ID, err)
		return
	}
	if sess.ConfigDir != "" {
		m.claude.Route(sessionID, sess.ConfigDir)
	}
}

// UseRunners makes the removal pass and ws list read runner sessions with
// runners (ADR 0063).
func (m *Manager) UseRunners(runners runnerReader) {
	m.runners = runners
}

// UseRunnerControl makes ws rm stop a runner session, and ws restore resume
// a stopped one, through control (ADR 0063).
func (m *Manager) UseRunnerControl(control runnerControl) {
	m.control = control
}

// RemoveFinishedReviews makes the removal pass remove reviews that
// reviews judges complete (ADR 0045).
func (m *Manager) RemoveFinishedReviews(reviews reviewJudge) {
	m.reviews = reviews
}

// New returns a Manager for the workspaces in store, whose state is under
// stateDir, reading their agents' sessions with c, their processes' start
// times with procs, and whether the machine is fully awake with power.
func New(log *slog.Logger, store workspaceStore, c claudeClient, procs processReader, power powerReader, stateDir string) *Manager {
	return &Manager{
		log:          log,
		store:        store,
		claude:       c,
		procs:        procs,
		power:        power,
		stamp:        filepath.Join(stateDir, stampName),
		respawnLock:  filepath.Join(stateDir, respawnLockName),
		continueLock: filepath.Join(stateDir, continueLockName),
		now:          time.Now,
		sleep:        sleep,
	}
}

// sleep waits for d, or until ctx is done.
func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// stampName is the removal pass's timestamp file in the state directory.
// It is hidden, so it's never taken for a workspace's state.
const stampName = ".removal-pass"

// respawnLockName is the respawn lock's file in the state directory, taken
// by ws restore and ws restart (ADR 0027). It is hidden, so it's never
// taken for a workspace's state.
const respawnLockName = ".respawn.lock"

// Kind is what kind of session a workspace has, as ws list shows it.
type Kind string

// Session kinds.
const (
	KindAgent Kind = "agent"
	KindShell Kind = "shell"
)

// State is ws's reading of a session (ADR 0024), not Claude Code's own
// state field.
type State string

// Session states.
const (
	// StateWorking is an agent with a process, in the middle of a turn.
	StateWorking State = "working"
	// StateIdle is an agent with a process, waiting.
	StateIdle State = "idle"
	// StateStarting is an agent with no process yet that started less than
	// about 10 s ago.
	StateStarting State = "starting"
	// StateStopped is an agent with no process.
	StateStopped State = "stopped"
	// StateUnknown is a session ws couldn't read.
	StateUnknown State = "unknown"
	// StateRunning is a shell that is still running.
	StateRunning State = "running"
)

// Runners of agents (ADR 0063).
const (
	// RunnerClaude is the runner of a Claude Code agent.
	RunnerClaude = "claude"
	// RunnerWS is ws's own runner.
	RunnerWS = "ws"
	// RunnerClaudeHeadless is a Claude Code driven over stream-json by the
	// ws runner (ADR 0093).
	RunnerClaudeHeadless = "claude-headless"
)

// Session is a workspace's session as ws reads it.
type Session struct {
	Kind Kind
	// ID is the agent's Claude Code session id; empty for a shell.
	ID    string
	State State
	// PID is the agent's process, or 0 without one or for a shell.
	PID int
	// Stale is whether the agent's process started before the process of
	// Claude Code's current background service (ADR 0018); nil when that
	// isn't known, or for a shell.
	Stale *bool
	// Runner is what runs an agent, RunnerClaude; "" for a shell.
	Runner string
	// Model is the model that answered the agent most recently; "" until
	// it has answered, and for a shell.
	Model string
	// WSRunner is a ws runner's details; nil for a Claude agent, a
	// claude-headless agent or a shell.
	WSRunner *RunnerInfo
	// PermissionPolicy is a claude-headless child's policy (strict, auto,
	// accept-edits, bypass or ask); "" for any other agent.
	PermissionPolicy string
	// Headless is a claude-headless agent's details; nil for any other.
	Headless *HeadlessInfo
	// Blocked says why the agent can't go on by itself; nil when it can.
	Blocked *Blocked
}

// Blocked says why an agent can't go on by itself; nil when it can.
type Blocked struct {
	// Reason is one of the Blocked constants.
	Reason string
	// Detail is the provider's own words, for people; never a secret.
	Detail string
}

// Why an agent is blocked.
const (
	// BlockedApproval is a permission prompt or sandbox request.
	BlockedApproval = "approval"
	// BlockedInput is input needed, a dialog open, or a worker request.
	BlockedInput = "input"
	// BlockedSignedOut is a session that isn't logged in: its waitingFor asks
	// for a login (signedOutWaiting).
	BlockedSignedOut = "signed_out"
	// BlockedLimited is a usage or rate limit. Only the headless runner
	// produces it (ADR 0093); no --bg child does.
	BlockedLimited = "limited"
	// BlockedFailed is a session the provider ended as failed.
	BlockedFailed = "failed"
	// BlockedInterrupted is a headless turn cut off by a daemon restart or a
	// dead claude; its message was not resent.
	BlockedInterrupted = "interrupted"
)

// RunnerInfo is what ws reads of a ws runner beyond its session (ADR 0063):
// the endpoint and model it uses now, and its progress.
type RunnerInfo struct {
	// Alias is the model alias the run was spawned with; "" for a raw id.
	Alias string
	// Endpoint is the endpoint the run uses now.
	Endpoint        string
	Step            int
	MaxSteps        int
	Restarts        int
	Usage           agent.Usage
	MCP             []mcp.Status
	Exit            *string
	EndpointChanges int
}

// HeadlessInfo is what ws reads of a claude-headless agent beyond its session
// (ADR 0093): only what status.json and run.toml know to be true.
type HeadlessInfo struct {
	// ClaudeVersion is the claude release that ran the last turn; "" until
	// it has started.
	ClaudeVersion string
	// Model is the model the agent was asked for ("" for claude's default).
	Model string
	// ConfigDir is the CLAUDE_CONFIG_DIR the run set; "" for the daemon's own.
	ConfigDir string
	// ConfigDirMode is ConfigDirShared or ConfigDirWorkspace; "" when the
	// run isn't readable, so it isn't guessed.
	ConfigDirMode string
	// Conversation is Claude's conversation uuid, from run.toml; "" when
	// the run isn't readable. Not the session id, which ws owns.
	Conversation string
	Turns        int
	// ProfileTokens is the first request of the session: the fixed cost of
	// its prompt and tools; 0 until known.
	ProfileTokens int
	// Usage is the totals over every turn, across restarts.
	Usage   agent.Usage
	CostUSD float64
}

// HeadlessInfo.ConfigDirMode values.
const (
	ConfigDirShared    = runner.ConfigDirShared
	ConfigDirWorkspace = runner.ConfigDirWorkspace
)

// Entry is a workspace and its session. Session is nil while the session
// is still being recorded.
type Entry struct {
	Workspace workspace.Workspace
	Session   *Session
	// RecordUnreadable is true when the workspace's session record can't
	// be read, so Session is nil although it may have one.
	RecordUnreadable bool
}

// Listing is every workspace, and the directories under workspaces/ that
// aren't workspaces (ADR 0012).
type Listing struct {
	Workspaces []Entry
	Unknown    []string
}

// Removed is a workspace that was removed, or would be with a dry run.
type Removed struct {
	Workspace workspace.Workspace
	// SessionID is its agent's session id: Claude Code's, or a ws runner's rn- id;
	// empty otherwise.
	SessionID string
}

// Warnings are problems that didn't stop an operation, for the command's
// output (ADR 0016).
func (m *Manager) Warnings() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.warnings)
}

func (m *Manager) warn(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	m.log.Warn("lifetime warning", slog.String("warning", msg))
	m.mu.Lock()
	defer m.mu.Unlock()
	m.warnings = append(m.warnings, msg)
}
