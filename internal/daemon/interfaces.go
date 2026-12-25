package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"syscall"
	"time"

	"github.com/bobcob7/workspaces/internal/envproto"
	"github.com/bobcob7/workspaces/internal/machine"
	"github.com/bobcob7/workspaces/internal/mailapi"
	"github.com/bobcob7/workspaces/internal/mailsvc"
	"github.com/bobcob7/workspaces/internal/session"
)

//go:generate go tool moq -out moq_test.go . RunnerSupervisor headlessSessions processReader processStarter RunnerRecords EnvironmentHost TerminalStream MailService

// Errors the daemon's callers test with errors.Is.
var (
	ErrRunning        = errors.New("a ws daemon already runs for this config directory")
	ErrNotRunning     = errors.New("no ws daemon is running")
	ErrUnavailable    = errors.New("the ws daemon is unavailable")
	ErrNotSupervising = errors.New("this daemon doesn't supervise runners")
)

// headlessSessions is the daemon's claude-headless sessions; claudehost.Manager
// is the real one. The sessions live in the daemon, so they have no runner
// process to supervise.
type headlessSessions interface {
	Start(ctx context.Context, id string) error
	// Resume reopens a session after a daemon boot.
	Resume(ctx context.Context, id string) error
	Send(ctx context.Context, id, text string) (session.Sent, error)
	Approve(ctx context.Context, id string, d session.Decision) error
	// Notify wakes id's delivery loop: mail for it was stored.
	Notify(id string)
	// Interrupt ends the turn in flight without ending the process.
	Interrupt(ctx context.Context, id string) error
	Stop(ctx context.Context, id string) error
	// Shutdown ends every session for the daemon's own exit. It returns the
	// ids of the sessions that did not end in time.
	Shutdown(ctx context.Context) (unfinished []string)
	Live(id string) bool
}

// RunnerSupervisor is what the server serves: Supervisor, or NopSupervisor
// for a daemon that starts no runners.
type RunnerSupervisor interface {
	// Reconcile adopts and resumes the runners found before the daemon
	// listens.
	Reconcile(ctx context.Context) error
	// Watch resumes or finalizes dead runners until ctx ends.
	Watch(ctx context.Context)
	Runners() []RunnerStatus
	// Sessions lists the processes the daemon holds a session for: the pid and
	// process group of each headless claude and ws runner, which bind a mail
	// request to a workspace (design §4.10).
	Sessions() []Session
	Preflight(ctx context.Context, req PreflightRequest) (PreflightResponse, error)
	Start(ctx context.Context, id string, resume bool) (int, error)
	// Stop reports false when the runner had already exited.
	Stop(ctx context.Context, id string) (bool, error)
	// StopAll interrupts the ws runners, or with keep leaves them running. It
	// ends every headless session whatever keep says: they live in the daemon.
	StopAll(ctx context.Context, keep bool) (stopped, kept []string)
	// Send writes text as the next user turn of a claude-headless run. The
	// state it reports is "written" until the model has taken the message.
	Send(ctx context.Context, id, text string) (session.Sent, error)
	// Approve answers a claude-headless run's pending approval.
	Approve(ctx context.Context, id string, d session.Decision) error
	// Notify wakes a claude-headless run's delivery loop: mail for it was
	// stored (design §6.2). It is the mail service's Notifier.
	Notify(id string)
	// Interrupt ends the turn a claude-headless run has in flight; the mail
	// service calls it for a cancel.
	Interrupt(ctx context.Context, id string) error
	Idle() bool // no live runner
	// Warnings are the configuration problems the daemon reports in its status.
	Warnings() []string
}

// MailService is the mail logic the /v1/mail routes call: mailsvc.Service. The
// daemon resolves the caller's Identity; the service decides (design §4.9).
type MailService interface {
	Send(ctx context.Context, c mailsvc.Identity, r mailapi.SendRequest) (mailapi.Sent, error)
	Ask(ctx context.Context, c mailsvc.Identity, r mailapi.AskRequest) (mailapi.Sent, error)
	Reply(ctx context.Context, c mailsvc.Identity, r mailapi.ReplyRequest) (mailapi.Sent, error)
	Cancel(ctx context.Context, c mailsvc.Identity, r mailapi.CancelRequest) (mailapi.Sent, error)
	Inbox(ctx context.Context, c mailsvc.Identity, r mailapi.InboxRequest) (mailapi.Inbox, error)
	// Count answers an inbox request with count_only.
	Count(ctx context.Context, c mailsvc.Identity, r mailapi.InboxRequest) (mailapi.Counts, error)
	Wait(ctx context.Context, c mailsvc.Identity, r mailapi.WaitRequest) (mailapi.Waited, error)
	Receipt(ctx context.Context, c mailsvc.Identity, r mailapi.ReceiptRequest) (int, error)
	Watch(ctx context.Context, c mailsvc.Identity, r mailapi.WatchRequest) (mailapi.Watched, error)
	Feed(ctx context.Context, c mailsvc.Identity, r mailapi.FeedRequest) (mailapi.Feed, error)
	Item(ctx context.Context, c mailsvc.Identity, r mailapi.ItemRequest) (mailapi.FeedItem, error)
	Withdraw(ctx context.Context, c mailsvc.Identity, r mailapi.WithdrawRequest) (mailapi.Sent, error)
	Report(ctx context.Context, c mailsvc.Identity, r mailapi.ReportRequest) (mailapi.Sent, error)
	Allow(ctx context.Context, c mailsvc.Identity, r mailapi.AllowRequest) (mailapi.Sent, error)
	AppendRemote(ctx context.Context, c mailsvc.Identity, r mailapi.RemoteRequest) (mailapi.RemoteResult, error)
}

// EnvironmentHost is what serves remote environments in the daemon (ADR
// 0074): the controller, or NopEnvironments.
type EnvironmentHost interface {
	// Start listens for environments until Close. A failure is kept as a
	// warning; the daemon keeps running.
	Start(ctx context.Context) error
	// Reload rereads the environments' state.
	Reload(ctx context.Context) error
	Status() EnvironmentsStatus
	Warnings() []string
	// Call sends one operation to an environment and waits for its reply (D8).
	Call(ctx context.Context, name string, req CallRequest) (CallReply, error)
	// OpenTerminal opens a terminal on an environment (T6's controller). The
	// returned stream is nil when the error is not.
	OpenTerminal(ctx context.Context, name string, args envproto.TerminalOpenArgs) (TerminalStream, envproto.TerminalOpenResult, error)
	// Scope runs one scope operation for caller ("local" for the person on the
	// daemon socket) and returns the reply to send (ADR 0082).
	Scope(ctx context.Context, caller, op string, args json.RawMessage) envproto.Reply
	Close() error
}

// TerminalStream is an open terminal (environment.Terminal in ws).
type TerminalStream interface {
	// Output is the bytes to show, markers included; it closes when the
	// terminal ends.
	Output() <-chan []byte
	// Exit is valid once Output has closed.
	Exit() envproto.TerminalExit
	Input(ctx context.Context, p []byte) error
	Resize(ctx context.Context, cols, rows int) error
	Close(ctx context.Context) error
}

// CallRequest is POST /v1/environments/{name}/call's body.
type CallRequest struct {
	Op        string          `json:"op"`
	Args      json.RawMessage `json:"args"`
	RequestID string          `json:"request_id"`
	Deadline  time.Time       `json:"deadline"`
}

// CallReply is its 200 answer: the agent's reply as it sent it.
type CallReply struct {
	Reply json.RawMessage `json:"reply"`
}

// Errors an EnvironmentHost returns for a call; the server maps each to its
// code and status.
var (
	ErrEnvironmentUnknown  = errors.New("no such environment")
	ErrEnvironmentOffline  = errors.New("the environment is offline")
	ErrEnvironmentOutdated = errors.New("the environment's ws is too old")
	ErrNotForwarded        = errors.New("operation not forwarded")
	ErrRequestPending      = errors.New("the request id is already pending")
)

// HostError carries one of those sentinels and the details the error
// envelope reports.
type HostError struct {
	Err     error
	Message string
	Details map[string]any
}

// Error is Message, or the sentinel's text when Message is empty, or a
// generic text when there is no sentinel either.
func (e *HostError) Error() string {
	switch {
	case e.Message != "":
		return e.Message
	case e.Err != nil:
		return e.Err.Error()
	}
	return "the environment call failed"
}

// Unwrap returns the sentinel.
func (e *HostError) Unwrap() error { return e.Err }

// processReader reads a process's start time, to tell a live runner from a
// reused pid.
type processReader interface {
	StartTime(pid int) (time.Time, error)
}

// processStarter starts and signals runner processes.
type processStarter interface {
	// Start runs exe with args in its own session, stdin and stdout on
	// /dev/null, stderr appended to logPath, working directory dir and
	// environment env. It returns the process id, which is also its group id.
	Start(exe string, args []string, dir, logPath string, env []string) (pid int, err error)
	Signal(pgid int, sig syscall.Signal) error
}

// RunnerRecords is what a runner's finalizer records through: machine.Store
// plus the lineage ws machine result computes.
type RunnerRecords interface {
	Dir(root, child string) string
	Read(root, child string) (machine.Record, error)
	WriteResult(root, child string, r *machine.Result, report []byte) error
	Lineage(child string) (root string, ancestors []string, err error)
}

// RunnerStatus is one runner the daemon watches.
type RunnerStatus struct {
	Workspace string `json:"workspace"`
	Session   string `json:"session"`
	PID       int    `json:"pid"`
	State     string `json:"state"`
	Restarts  int    `json:"restarts"`
	Adopted   bool   `json:"adopted"`
}

// PreflightRequest names a model to check; each empty field is the default.
// Check selects `ws runner check`'s defaults over the role's.
type PreflightRequest struct {
	Role     string `json:"role"`
	Endpoint string `json:"endpoint"`
	Model    string `json:"model"`
	Check    bool   `json:"check"`
}

// PreflightResponse is `ws runner check`'s object (reference.md).
type PreflightResponse struct {
	Endpoint      string   `json:"endpoint"`
	URL           string   `json:"url"`
	API           string   `json:"api"`
	Probe         string   `json:"probe"`
	Model         *string  `json:"model"` // null for an endpoint-only check
	Version       *string  `json:"version"`
	Capabilities  []string `json:"capabilities"`
	ContextTokens *int     `json:"context_tokens"` // null for an endpoint-only check
	Models        []string `json:"models"`
	TokenSource   *string  `json:"token_source"`
	Warnings      []string `json:"warnings"`
}

// NopSupervisor is the RunnerSupervisor of a daemon with no runners: every
// runner request is ErrNotSupervising.
type NopSupervisor struct{}

// Reconcile has no runners to adopt.
func (NopSupervisor) Reconcile(context.Context) error { return nil }

// Watch returns at once: there is nothing to watch.
func (NopSupervisor) Watch(context.Context) {}

// Runners returns no runners.
func (NopSupervisor) Runners() []RunnerStatus { return []RunnerStatus{} }

// Sessions returns no sessions: nothing is bound.
func (NopSupervisor) Sessions() []Session { return nil }

// Preflight is ErrNotSupervising.
func (NopSupervisor) Preflight(context.Context, PreflightRequest) (PreflightResponse, error) {
	return PreflightResponse{}, ErrNotSupervising
}

// Start is ErrNotSupervising.
func (NopSupervisor) Start(context.Context, string, bool) (int, error) {
	return 0, ErrNotSupervising
}

// Stop is ErrNotSupervising.
func (NopSupervisor) Stop(context.Context, string) (bool, error) { return false, ErrNotSupervising }

// StopAll has no runner to stop or keep.
func (NopSupervisor) StopAll(context.Context, bool) (stopped, kept []string) { return nil, nil }

// Send is ErrNotSupervising.
func (NopSupervisor) Send(context.Context, string, string) (session.Sent, error) {
	return session.Sent{}, ErrNotSupervising
}

// Approve is ErrNotSupervising.
func (NopSupervisor) Approve(context.Context, string, session.Decision) error {
	return ErrNotSupervising
}

// Notify does nothing: a daemon with no supervisor holds no sessions.
func (NopSupervisor) Notify(string) {}

// Interrupt is ErrNotSupervising.
func (NopSupervisor) Interrupt(context.Context, string) error { return ErrNotSupervising }

// Idle is always true: there is no runner.
func (NopSupervisor) Idle() bool { return true }

// Warnings has none.
func (NopSupervisor) Warnings() []string { return []string{} }
