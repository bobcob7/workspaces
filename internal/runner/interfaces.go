package runner

import (
	"context"
	"errors"
	"time"

	"github.com/bobcob7/workspaces/internal/machine"
	"github.com/bobcob7/workspaces/internal/mail"
)

//go:generate go tool moq -out moq_test.go . processReader resultStore mailClient

// ErrMailAway marks a mailClient.Inbox failure that can pass by itself, such as
// a daemon that is restarting: a wait for mail tries again. Any other failure
// is the daemon refusing.
var ErrMailAway = errors.New("the mail service can't be reached for now")

// processReader reads a process's start time, to tell a live runner from a
// reused pid.
type processReader interface {
	StartTime(pid int) (time.Time, error)
}

// mailClient is the daemon's mail service as a run uses it: the run asks the
// daemon for its mail and never opens the mailbox itself (design §4.4). The
// daemon identifies the run by its pid. The ws CLI's adapter over the daemon
// client is the implementation.
type mailClient interface {
	// Inbox returns the messages to this run's workspace with a seq above
	// afterSeq that may be framed into its input (the down kinds), oldest
	// first, every page of them. The daemon marks what it lists delivered.
	// With wait > 0 it blocks up to wait for something to list.
	Inbox(ctx context.Context, afterSeq int64, wait time.Duration) ([]mail.Entry, error)
	// Ask stores a question. open is false when key names one that is closed.
	Ask(ctx context.Context, to, question, key string, options []string) (open bool, err error)
	// Send stores a message.
	Send(ctx context.Context, to, text, key string) error
	// ReportBlocked tells the person that this run of loop is blocked, and its question.
	ReportBlocked(ctx context.Context, loop, question string) error
	// Delivered records that message id was appended to the model's input.
	Delivered(ctx context.Context, id string) error
}

// resultStore is the part of machine.Store a runner records through, plus
// the lineage ws machine result computes for its caller.
type resultStore interface {
	Dir(root, child string) string
	Read(root, child string) (machine.Record, error)
	WriteResult(root, child string, r *machine.Result, report []byte) error
	// Lineage returns child's root and its ancestors, as ws machine result does.
	Lineage(child string) (root string, ancestors []string, err error)
}
