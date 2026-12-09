package mail

import "context"

//go:generate go tool moq -out moq_test.go . Store

// Store is the mailbox. FileStore is the only implementation; the daemon
// builds it and is the only process that opens the log (design §4.4); ADR 0094 turns
// it into two tables without changing callers.
type Store interface {
	// Append assigns ID (when empty), Seq, UUID, Thread (when empty), V and
	// CreatedAt, and appends. A repeated idempotency key from the same
	// sender, or a repeated ID, returns the stored message and ErrDuplicate.
	// A message that breaks a limit of design §4.7 is refused and nothing is
	// stored: ErrTooLarge, ErrUsage, ErrRateLimited, ErrTooManyOpen, ErrFull.
	Append(ctx context.Context, root string, m Message) (Message, error)
	// Receipt appends a state change; a receipt for an unknown id is ErrNoMessage.
	Receipt(ctx context.Context, root string, r Receipt) error
	// Query returns the messages that match, folded with their state, in seq order.
	Query(ctx context.Context, root string, q Query) ([]Entry, error)
}
