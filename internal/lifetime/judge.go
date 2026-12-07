package lifetime

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"time"

	"github.com/bobcob7/workspaces/internal/claude"
	"github.com/bobcob7/workspaces/internal/runner"
	"github.com/bobcob7/workspaces/internal/session"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// reader judges sessions during one pass. It lists Claude Code's sessions
// and reads its background service at most once, and only when a
// workspace needs it.
type reader struct {
	m *Manager
	// stale says whether to read the background service, to tell which
	// agents are stale.
	stale    bool
	listed   bool
	sessions []claude.Session
	listErr  error
	// services is each config directory's background service ("" is the
	// base's), read once per pass.
	services map[string]serviceStart
}

// serviceStart is when a background service's process started, or why that
// couldn't be read. A zero start is no running service.
type serviceStart struct {
	started time.Time
	err     error
}

func newReader(m *Manager, stale bool) *reader {
	return &reader{m: m, stale: stale, services: map[string]serviceStart{}}
}

// judge decides, from workspace id's session record, what the pass does
// with the workspace.
func (r *reader) judge(ctx context.Context, id string, rec *record) (*Session, verdict) {
	switch {
	case errors.Is(rec.err, workspace.ErrNoSession):
		return nil, r.unrecorded(id)
	case rec.err != nil:
		r.m.warn("kept workspace %s: %v", id, rec.err)
		return nil, keep
	case rec.sess.Kind == workspace.SessionShell:
		return r.shell(id)
	case rec.sess.Kind == workspace.SessionRunner:
		return r.runner(id, rec.sess.RunnerSessionID, rec.sess.StartedAt, rec.sess.Runner)
	}
	return r.agent(ctx, rec.sess.ClaudeSessionID)
}

// runner judges a ws runner session (ADR 0063): gone only when its runner
// directory doesn't exist, and kept, unknown, without a runner reader.
func (r *reader) runner(id, runnerID string, recordedAt time.Time, kind string) (*Session, verdict) {
	which := RunnerWS
	if kind == workspace.RunnerClaudeHeadless {
		which = RunnerClaudeHeadless
	}
	unknown := &Session{Kind: KindAgent, ID: runnerID, State: StateUnknown, Runner: which}
	runners := r.m.runners
	if runners == nil {
		return unknown, keep
	}
	if !runners.Exists(id) {
		return unknown, gone
	}
	state, pid, st, run := runners.State(id, recordedAt)
	model, endpoint := currentRunner(st, run)
	sess := &Session{
		Kind:             KindAgent,
		ID:               runnerID,
		State:            State(headlessState(which, state, st)),
		PID:              pid,
		Runner:           which,
		Model:            model,
		Blocked:          headlessBlocked(which, st),
		PermissionPolicy: headlessPolicy(which, st, run),
	}
	if which == RunnerClaudeHeadless {
		sess.Headless = headlessInfo(st, run)
	} else {
		sess.WSRunner = runnerInfo(st, run, endpoint)
	}
	return sess, keep
}

// headlessPolicy is a claude-headless child's permission policy: the one its
// daemon wrote to status.json, else the run's own, where "" is the default,
// strict. A ws runner has none.
func headlessPolicy(which string, st *runner.Status, run *runner.Run) string {
	switch {
	case which != RunnerClaudeHeadless:
		return ""
	case st != nil && st.PermissionPolicy != "":
		return st.PermissionPolicy
	case run != nil && run.Claude != nil:
		return cmp.Or(run.Claude.Policy, "strict")
	}
	return ""
}

// headlessState is the state of a claude-headless child, from the state the
// daemon wrote to status.json (design 7). The runner reader calls a live process
// working, but a session waiting for its next message, an approval, a sign-in or
// a limit is idle, and one that gave up or was stopped is stopped. A ws runner
// and a state the reader judged otherwise (dead, unknown) are as they are.
func headlessState(which, state string, st *runner.Status) string {
	if which != RunnerClaudeHeadless || st == nil || (state != string(StateWorking) && state != string(StateIdle)) {
		return state
	}
	switch session.State(st.State) {
	case session.StateStarting:
		return string(StateStarting)
	case session.StateIdle, session.StateNeedsApproval, session.StateSignedOut, session.StateLimited:
		return string(StateIdle)
	case session.StateFailed, session.StateStopped:
		return string(StateStopped)
	case session.StateWorking:
		return state
	}
	return state
}

// headlessBlocked maps the extended state the daemon writes to status.json
// for a claude-headless child to why it can't go on by itself (ADR 0093, design 7).
// A ws runner, and any other state, is not blocked.
func headlessBlocked(which string, st *runner.Status) *Blocked {
	if which != RunnerClaudeHeadless || st == nil {
		return nil
	}
	if st.Interrupted != nil {
		return &Blocked{Reason: BlockedInterrupted, Detail: interruptedDetail(st.Interrupted)}
	}
	if s := session.State(st.State); s.Blocked() {
		return &Blocked{Reason: blockedReason(s), Detail: st.Detail}
	}
	return nil
}

// blockedReason is the Blocked reason of a session state that is Blocked.
func blockedReason(s session.State) string {
	switch s {
	case session.StateNeedsApproval:
		return BlockedApproval
	case session.StateSignedOut:
		return BlockedSignedOut
	case session.StateLimited:
		return BlockedLimited
	default: // session.StateFailed
		return BlockedFailed
	}
}

// interruptedDetail says what cut off the turn and that its message was not
// resent.
func interruptedDetail(in *session.Interrupted) string {
	what := "the ws daemon restarted"
	if in.Reason == session.InterruptedClaudeExited {
		what = "claude exited"
	}
	return fmt.Sprintf("%s during turn %d; the message was not resent", what, in.Step)
}

// currentRunner is the model and endpoint a run uses now: status.json's when
// set, else run.toml's last endpoint history entry (ADR 0064).
func currentRunner(st *runner.Status, run *runner.Run) (model, endpoint string) {
	if st != nil {
		model, endpoint = st.Model, st.Endpoint
	}
	if run == nil || (model != "" && endpoint != "") {
		return model, endpoint
	}
	current := run.Current()
	return cmp.Or(model, current.Model), cmp.Or(endpoint, current.Endpoint)
}

// runnerInfo is a runner's details from its status and run, nil without
// either.
func runnerInfo(st *runner.Status, run *runner.Run, endpoint string) *RunnerInfo {
	if st == nil && run == nil {
		return nil
	}
	info := &RunnerInfo{Endpoint: endpoint}
	if run != nil {
		info.Alias = run.ModelAlias
	}
	if st != nil {
		info.Step, info.MaxSteps, info.Restarts = st.Step, st.MaxSteps, st.Restarts
		info.Usage, info.MCP, info.Exit = st.Usage, st.MCP, st.Exit
		info.EndpointChanges = st.EndpointChanges
	}
	return info
}

// headlessInfo is a claude-headless child's details from its status and run,
// nil without either. The ws runner's endpoint and alias are not part of it:
// claude has neither.
func headlessInfo(st *runner.Status, run *runner.Run) *HeadlessInfo {
	if st == nil && run == nil {
		return nil
	}
	info := &HeadlessInfo{}
	if run != nil && run.Claude != nil {
		info.Model, info.ConfigDir = run.Claude.Model, run.Claude.ConfigDir
		info.ConfigDirMode, info.Conversation = run.Claude.ConfigDirMode(), run.Claude.Conversation
	}
	if st != nil {
		info.ClaudeVersion, info.Turns, info.ProfileTokens = st.ClaudeVersion, st.Turns, st.ProfileTokens
		info.Usage, info.CostUSD = st.Usage, st.CostUSD
		info.Model = cmp.Or(info.Model, st.Model)
	}
	return info
}

// unrecorded judges a workspace with no session record: abandoned once
// it is unlocked and a minute old (ADR 0023), otherwise still being
// handed to its session.
func (r *reader) unrecorded(id string) verdict {
	ok, err := r.m.store.Abandoned(id)
	if err != nil {
		r.m.warn("kept workspace %s: %v", id, err)
		return keep
	}
	if ok {
		return abandoned
	}
	return keep
}

// shell judges a shell session: running while its lock is held, gone once
// it's free (ADR 0015).
func (r *reader) shell(id string) (*Session, verdict) {
	locked, err := r.m.store.Locked(id)
	if err != nil {
		r.m.warn("kept workspace %s: %v", id, err)
		return &Session{Kind: KindShell, State: StateUnknown}, keep
	}
	if locked {
		return &Session{Kind: KindShell, State: StateRunning}, keep
	}
	return &Session{Kind: KindShell, State: StateUnknown}, gone
}

// agent judges a Claude Code session: gone only when `claude agents
// --json --all` doesn't list it and its jobs directory doesn't exist
// (ADRs 0015, 0024). When either can't be read, it is kept.
func (r *reader) agent(ctx context.Context, id string) (*Session, verdict) {
	unknown := &Session{Kind: KindAgent, ID: id, State: StateUnknown, Runner: RunnerClaude}
	sessions, err := r.agents(ctx)
	if err != nil {
		return unknown, keep
	}
	for i := range sessions {
		if sessions[i].ID == id {
			return r.describe(ctx, &sessions[i]), keep
		}
	}
	exists, err := r.m.claude.JobExists(id)
	if err != nil {
		r.m.warn("kept the workspace of Claude Code session %s: %v", id, err)
		return unknown, keep
	}
	if exists {
		return unknown, keep
	}
	return unknown, gone
}

// describe reads a listed session by its pid, status, and start time,
// never its state (ADR 0024).
func (r *reader) describe(ctx context.Context, s *claude.Session) *Session {
	out := &Session{Kind: KindAgent, ID: s.ID, State: stateOf(s, r.m.now()), PID: s.PID, Runner: RunnerClaude, Model: r.model(ctx, s), Blocked: blockedOf(s)}
	if r.stale {
		out.Stale = r.staleness(ctx, s)
	}
	return out
}

// blockedOf says why listed session s can't go on by itself, from its
// waitingFor and its state. A blocked state without a waitingFor is not
// blocked: a fresh idle session also reads blocked (ADR 0024).
func blockedOf(s *claude.Session) *Blocked {
	switch w := s.WaitingFor; {
	case w == "":
	case signedOutWaiting.MatchString(w):
		return &Blocked{Reason: BlockedSignedOut, Detail: w}
	case w == "permission prompt", w == "sandbox request":
		return &Blocked{Reason: BlockedApproval, Detail: w}
	default:
		return &Blocked{Reason: BlockedInput, Detail: w}
	}
	if s.State == claude.StateFailed {
		return &Blocked{Reason: BlockedFailed}
	}
	return nil
}

// signedOutWaiting matches a waitingFor that says the session isn't signed
// in: "login", "log in", "sign in", "sign-in" or "signed out", as whole
// words, so "design", "assignment", "signal" and "dialog" don't match.
var signedOutWaiting = regexp.MustCompile(`(?i)\b(sign[- ]in|signed out|log[- ]?in)\b`)

// model is the model that answered session s most recently. A failure is
// logged and leaves it unknown, since the label isn't worth failing ws list.
func (r *reader) model(ctx context.Context, s *claude.Session) string {
	model, err := r.m.claude.Model(s)
	if err != nil {
		r.m.log.DebugContext(ctx, "couldn't read when a session's model answered", slog.String("session", s.ID), slog.Any("error", err))
		return ""
	}
	return model
}

// stateOf reads a listed session at now by its pid, status, and start
// time, never its state (ADR 0024).
func stateOf(s *claude.Session, now time.Time) State {
	switch {
	case s.Working():
		return StateWorking
	case s.HasProcess():
		return StateIdle
	case s.Starting(now):
		return StateStarting
	}
	return StateStopped
}

// staleness reports whether a session's process started before the
// process of the Claude Code background service that runs it, so it has
// the old environment (ADR 0018). That is the service of the session's own
// config directory: an overlay agent is judged against its overlay's
// service, not the base's. Both start times come from the operating
// system. A session without a process isn't stale. Without a running
// service, or when either start time can't be read, it isn't known.
func (r *reader) staleness(ctx context.Context, s *claude.Session) *bool {
	if !s.HasProcess() {
		return new(false)
	}
	service, ok := r.serviceStarted(ctx, s.ConfigDir)
	if !ok {
		return nil
	}
	started, err := r.m.procs.StartTime(s.PID)
	if err != nil {
		r.m.log.DebugContext(ctx, "couldn't read when a session's process started", slog.Int("pid", s.PID), slog.Any("error", err))
		return nil
	}
	return new(started.Before(service))
}

// serviceStarted is when the process of the Claude Code background service
// of config directory dir ("" is the base's) started, read once per pass;
// ok is false when no service runs or that can't be read.
func (r *reader) serviceStarted(ctx context.Context, dir string) (time.Time, bool) {
	svc, read := r.services[dir]
	if !read {
		svc.started, svc.err = r.readServiceStart(ctx, dir)
		r.services[dir] = svc
		if svc.err != nil {
			r.m.warn("couldn't read Claude Code's background service, so stale agents aren't marked: %v", svc.err)
		}
	}
	return svc.started, svc.err == nil && !svc.started.IsZero()
}

// readServiceStart finds the service's pid with `claude daemon status`
// and asks the operating system when that process started. No running
// service is the zero time.
func (r *reader) readServiceStart(ctx context.Context, dir string) (time.Time, error) {
	st, err := r.daemonStatus(ctx, dir)
	if err != nil || !st.Running {
		return time.Time{}, err
	}
	started, err := r.m.procs.StartTime(st.PID)
	if err != nil {
		return time.Time{}, fmt.Errorf("reading when its process %d started: %w", st.PID, err)
	}
	return started, nil
}

// daemonStatus is `claude daemon status` for config directory dir.
func (r *reader) daemonStatus(ctx context.Context, dir string) (claude.DaemonStatus, error) {
	if dir == "" {
		return r.m.claude.DaemonStatus(ctx)
	}
	return r.m.claude.DaemonStatusIn(ctx, dir)
}

// agents lists Claude Code's background sessions, once per pass. A
// failure is reported once, and keeps every agent and abandoned
// workspace (ADR 0015).
func (r *reader) agents(ctx context.Context) ([]claude.Session, error) {
	if !r.listed {
		r.listed = true
		r.sessions, r.listErr = r.m.claude.Agents(ctx, claude.ListOptions{All: true})
		if r.listErr != nil {
			r.m.warn("couldn't list Claude Code sessions, so no agent or abandoned workspace was removed: %v", r.listErr)
		}
	}
	return r.sessions, r.listErr
}
