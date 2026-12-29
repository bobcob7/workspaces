package tools

import (
	"context"
	"time"

	"github.com/bobcob7/workspaces/internal/gate"
)

//go:generate go tool moq -out moq_test.go . recorder shellRunner mailer

// recorder records a verdict and its report, as ws machine result does.
type recorder interface {
	Record(ctx context.Context, verdict string, report []byte) error
}

// shellRunner runs a script through internal/gate.
type shellRunner interface {
	Run(ctx context.Context, req gate.Request) (gate.Result, error)
}

// mailer is how a run reaches the person or its parent.
type mailer interface {
	// Ask asks the run's parent, or the person, and returns when any message
	// for the run has arrived. waited is how long it blocked, also on an error.
	Ask(ctx context.Context, question string, options []string) (waited time.Duration, err error)
	Send(ctx context.Context, text string) error
}
