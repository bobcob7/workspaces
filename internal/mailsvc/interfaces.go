package mailsvc

import (
	"context"

	"github.com/bobcob7/workspaces/internal/mail"
)

//go:generate go tool moq -out moq_test.go . Store Tree Notifier Interrupter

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
}

// Notifier tells the delivery side that mail for workspace was stored or a
// cancel is due.
type Notifier interface{ Notify(workspace string) }

// Interrupter stops the running turn of workspace's session: the hold, the
// interrupt and the cancel frame stay in claudehost (design §6.2).
type Interrupter interface {
	Interrupt(ctx context.Context, workspace string) error
}
