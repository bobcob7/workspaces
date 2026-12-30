package mailsvc

import (
	"context"

	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/session"
)

//go:generate go tool moq -out moq_test.go . Store Tree Notifier Interrupter Approver

// Store is the mailbox the service writes: mail.Store, which the daemon builds
// as the single-writer FileStore (design §4.4).
type Store interface {
	Append(ctx context.Context, root string, m mail.Message) (mail.Message, error)
	Receipt(ctx context.Context, root string, r mail.Receipt) error
	Query(ctx context.Context, root string, q mail.Query) ([]mail.Entry, error)
}

// Tree answers ancestry and root questions from the workspace list and the
// remote ledger (design §4.9).
type Tree interface {
	// Root is the root workspace of id's tree; ok is false for an unknown workspace.
	Root(id string) (root string, ok bool)
	// Relation is how id to stands to from: "parent", "ancestor" (to is above
	// from), "child" (to is any descendant of from), or ok false when to is
	// not in from's tree line.
	Relation(from, to string) (relation string, ok bool)
	// Ancestors are id's ancestors on this machine, nearest first.
	Ancestors(id string) []string
	// Environment is the environment workspace id lives on; "" is this machine.
	Environment(id string) string
	// Granter is the workspace elsewhere that started the tree rooted at root
	// (the controller's side of a remote tree); ok is false when nothing did.
	Granter(root string) (workspace, environment string, ok bool)
	// LoopRun is whether id is the root workspace of a scheduled loop run.
	LoopRun(id string) bool
	// Snapshot is the tree as it is now, listed once. It is the only way to
	// list, so that a failed listing is never taken for an empty one.
	Snapshot() (TreeView, error)
}

// TreeView is a Tree at one moment: every answer comes from the same listing,
// so asking costs no further reads. It is for one goroutine.
type TreeView interface {
	// Roots are the workspaces of this machine that nothing on it started.
	Roots() []string
	// Relation is Tree.Relation.
	Relation(from, to string) (relation string, ok bool)
	// Describe is what is shown of workspace id; ok is false for an unknown one.
	Describe(id string) (WorkspaceInfo, bool)
}

// WorkspaceInfo is what a Tree knows of a workspace for showing it.
type WorkspaceInfo struct {
	Name, Parent string
	Hidden       bool
	Runner       string // "claude", "claude-headless" or "ws"
	Ended        bool   // it has exited and can't be started again; never for "claude"
	// Unreadable is a session record that can't be read, so how the agent runs
	// is unknown; Runner is then "claude".
	Unreadable bool
}

// RunnerClaude is WorkspaceInfo.Runner of an agent with a terminal, which ws
// can resume.
const RunnerClaude = "claude"

// Notifier tells the delivery side that mail for workspace was stored or a
// cancel is due.
type Notifier interface{ Notify(workspace string) }

// Interrupter stops the running turn of workspace's session: the hold, the
// interrupt and the cancel frame stay in claudehost (design §6.2).
type Interrupter interface {
	Interrupt(ctx context.Context, workspace string) error
}

// Approver answers a pending approval request of workspace's session with a
// parent's decision, in process (design §6.2, decision 3). The session refuses
// a decision that is not the parent's and one for a request that is no longer
// pending, and a request a deny rule settles was never asked.
type Approver interface {
	Approve(ctx context.Context, workspace string, d session.Decision) error
}

// relations is what askedAncestor needs: a Tree or a TreeView.
type relations interface {
	Relation(from, to string) (relation string, ok bool)
}

// Typer types text into the agent session of a workspace (notifications design
// §9).
type Typer interface {
	Type(ctx context.Context, workspace, text string) error
}

// NotTyped is a Typer's refusal that it can explain. With Retry true nothing
// was typed. With Retry false the text was pasted, and may have arrived or may
// yet be sent from the input box, so another try may type it twice. A Typer's
// error that is neither this nor ErrNoTyping is taken the same way.
type NotTyped interface {
	error
	Reason() string // one line for a person
	Retry() bool
}
