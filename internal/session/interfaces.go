package session

import "context"

//go:generate go tool moq -out moq_test.go . runnerDaemon

// runnerDaemon is what ClaudeHeadless uses of the ws daemon's client: the
// routes of a claude-headless runner (design 5.6). id is the workspace's id.
type runnerDaemon interface {
	StartRunner(ctx context.Context, id string, resume bool) (int, error)
	StopRunner(ctx context.Context, id string) (bool, error)
	SendRunner(ctx context.Context, id, text string) (Sent, error)
	ApproveRunner(ctx context.Context, id string, d Decision) error
	DeliverRunner(ctx context.Context, id string) (Delivery, error)
	InterruptRunner(ctx context.Context, id string) error
}
