// Package session is the provider-neutral interface to agent sessions: a
// session is a conversation with an agent that runs in a workspace, whatever
// process runs it (ADR 0093).
package session

import (
	"context"
	"errors"
	"time"

	"github.com/bobcob7/workspaces/internal/agent"
)

// Ref names a session: the provider and the provider's id for it.
type Ref struct {
	Provider string `json:"provider"`
	ID       string `json:"id"`
}

// State is a provider-neutral session state.
type State string

// The session states.
const (
	StateStarting      State = "starting"
	StateWorking       State = "working"
	StateIdle          State = "idle"
	StateNeedsApproval State = "needs_approval"
	StateSignedOut     State = "signed_out"
	StateLimited       State = "limited"
	StateStopped       State = "stopped"
	StateFailed        State = "failed"
)

// Blocked reports whether the session waits on something outside its own
// work: an approval, a sign-in, a usage limit, or a failure to recover from.
func (s State) Blocked() bool {
	switch s {
	case StateNeedsApproval, StateSignedOut, StateLimited, StateFailed:
		return true
	default:
		return false
	}
}

// Spec is what a session starts from.
type Spec struct {
	Workspace    string            // workspace id
	Dir          string            // working directory: the workspace dir (ADR 0091)
	Prompt       string            // the first user turn
	Model        string            // provider model name or alias; "" for the default
	Role         string            // role name, "" for none
	Policy       Policy            // what may run unattended
	Tools        []string          // built-in tools offered; nil = the provider's profile default
	Instructions string            // ws's own instructions, appended to the provider's system prompt
	Env          map[string]string // extra environment (#169 later); never secrets from ws's own stores
}

// Policy is a permission policy for unattended sessions.
type Policy struct {
	Mode    string   // "strict" (default), "auto", "accept-edits", "bypass", "ask"
	Allow   []string // permission rules, e.g. "Bash(go test *)"
	Deny    []string
	Timeout time.Duration // for "ask": deny after this long unanswered; 0 = 10 min
}

// Message is one user turn.
type Message struct {
	Text string `json:"text"`
	ID   string `json:"id,omitempty"`   // the mailbox id; providers that acknowledge use it
	UUID string `json:"uuid,omitempty"` // the provider-side line id, when it takes one
}

// Sent is what a send route knows of the turn it handed to a provider: the
// mailbox id and how far it got. A provider that acknowledges answers
// "written" until the model has taken the message, then "delivered".
type Sent struct {
	ID    string `json:"id"`
	State string `json:"state"`
}

// Delivery is what one delivery pass over a session's mailbox did: the
// messages written to the provider, and the ones that stay queued (held by a
// cancel or a closing provider, or not yet due).
type Delivery struct {
	Written int `json:"written"`
	Queued  int `json:"queued"`
}

// Decision answers an approval request.
type Decision struct {
	RequestID string `json:"request_id"`
	Allow     bool   `json:"allow"`
	Message   string `json:"message"` // shown to the agent on deny
	// By is who decided: "" for a person, "parent:<workspace id>" for the
	// parent of a role whose claude_approver is "parent".
	By string `json:"by,omitempty"`
}

// Status is a session's state now.
type Status struct {
	Ref           Ref          `json:"ref"`
	State         State        `json:"state"`
	Detail        string       `json:"detail"`      // the provider's words for State, never a secret
	PID           int          `json:"pid"`         // the owning process: the ws daemon's pid, 0 without one
	ChildPID      int          `json:"child_pid"`   // the provider process (claude), 0 while none runs
	Interrupted   *Interrupted `json:"interrupted"` // the turn a restart cut off, until the next message
	Turns         int          `json:"turns"`       // results seen
	Pending       *Approval    `json:"pending"`     // the approval being waited on, if any
	Usage         Usage        `json:"usage"`
	ProfileTokens int          `json:"profile_tokens"` // first request's input+cache tokens; 0 until known
	TokenSource   string       `json:"token_source"`   // "env", "file", "cli-login"
	ResetsAt      *time.Time   `json:"resets_at"`      // for limited, when known
	UpdatedAt     time.Time    `json:"updated_at"`
}

// The reasons of an Interrupted turn.
const (
	InterruptedDaemonRestart = "daemon_restart"
	InterruptedClaudeExited  = "claude_exited"
)

// Interrupted is a turn that ended without its result because the daemon
// restarted or the provider process died; the message is never resent.
type Interrupted struct {
	Step   int       `json:"step"`
	Since  time.Time `json:"since"`  // when that turn's message was written
	Reason string    `json:"reason"` // InterruptedDaemonRestart or InterruptedClaudeExited
}

// Approval is a tool use waiting for a decision.
type Approval struct {
	RequestID string         `json:"request_id"`
	Tool      string         `json:"tool"`
	Input     map[string]any `json:"input"` // redacted
	Since     time.Time      `json:"since"`
}

// Usage is the tokens and cost a session has used.
type Usage struct {
	InputTokens, OutputTokens, CacheCreationTokens, CacheReadTokens int
	CostUSD                                                         float64
}

// Event is one entry of a session's event log; it is the agent package's
// event, so `ws machine logs` reads every runner the same way.
type Event = agent.Event

// Provider runs sessions of one kind.
type Provider interface {
	Name() string
	Start(ctx context.Context, spec Spec) (Ref, error)
	Resume(ctx context.Context, ref Ref) error
	Send(ctx context.Context, ref Ref, msg Message) error
	Approve(ctx context.Context, ref Ref, d Decision) error
	// Stop ends the session's process; the conversation is kept unless
	// opts.Discard.
	Stop(ctx context.Context, ref Ref, opts StopOptions) error
	Status(ctx context.Context, ref Ref) (Status, error)
	// Events reads the neutral event log from cursor (0 = start) and
	// returns the next cursor.
	Events(ctx context.Context, ref Ref, cursor int64, limit int) ([]Event, int64, error)
}

// Interrupter is a provider that can end the current turn without ending the
// process (design §6.2).
type Interrupter interface {
	Interrupt(ctx context.Context, ref Ref) error
}

// Deliverer is a provider that delivers the mailbox's queued messages to the
// session on a nudge (design §6.5).
type Deliverer interface {
	Deliver(ctx context.Context, ref Ref) (Delivery, error)
}

// StopOptions controls how a session's process ends.
type StopOptions struct {
	Grace   time.Duration // interrupt and close stdin, wait this long before SIGTERM; 0 = 5 s
	Discard bool
}

// Errors callers test with errors.Is.
var (
	ErrNoSession  = errors.New("no such session")
	ErrNotRunning = errors.New("the session has no process")
	ErrNoApproval = errors.New("no approval is pending with that id")
	// ErrNotApprover is a decision from someone the session does not take it from.
	ErrNotApprover = errors.New("not the approver of this session")
	ErrUnsupported = errors.New("the provider doesn't support this")
)
