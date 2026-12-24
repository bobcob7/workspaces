package cli

import (
	"context"
	"errors"
	"fmt"

	"github.com/bobcob7/workspaces/internal/claude"
	"github.com/bobcob7/workspaces/internal/mailsvc"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// The reasons a notice wasn't typed, as the answer's held receipt says them.
const (
	reasonStopped   = "the agent is stopped"
	reasonBusy      = "the agent is busy"
	reasonUntrusted = "Claude Code doesn't trust the folder"
	reasonUnread    = "Claude didn't record it"
	reasonDialog    = "the agent isn't at its prompt"
)

// notTypedError is the mailsvc.NotTyped of sessionTyper.
type notTypedError struct {
	reason string
	retry  bool
	cause  error
}

var _ mailsvc.NotTyped = (*notTypedError)(nil)

func (e *notTypedError) Error() string {
	if e.cause != nil {
		return e.reason + ": " + e.cause.Error()
	}
	return e.reason
}

func (e *notTypedError) Unwrap() error  { return e.cause }
func (e *notTypedError) Reason() string { return e.reason }
func (e *notTypedError) Retry() bool    { return e.retry }

// sessionTyper is the daemon's mailsvc.Typer: it types into a background
// Claude Code session, as ws send does. It starts none.
type sessionTyper struct{ app *App }

var _ mailsvc.Typer = sessionTyper{}

// Type types text into the session of workspace id. A workspace that is gone,
// or whose agent isn't a background Claude Code session, is ErrNoTyping.
func (t sessionTyper) Type(ctx context.Context, id, text string) error {
	a := t.app
	ws, err := a.workspaces.Find(id)
	if errors.Is(err, workspace.ErrNotFound) {
		return mailsvc.ErrNoTyping
	}
	if err != nil {
		return fmt.Errorf("finding workspace %s: %w", id, err)
	}
	unlock, err := a.lockSend(ctx, ws.ID)
	if err != nil {
		return err
	}
	defer unlock()
	found, err := t.session(ctx, ws.ID)
	if err != nil {
		return err
	}
	// The daemon has no command to print warnings for: they are logged.
	warn := func(msgs ...string) {
		for _, msg := range msgs {
			a.log.WarnContext(ctx, "typing a notice", "workspace", ws.ID, "warning", msg)
		}
	}
	return typingError(a.typeWith(ctx, &ws, found, text, warn))
}

// session is the running, idle background session of workspace id. It reads the
// record rather than listing with lifetime, which also removes workspaces.
func (t sessionTyper) session(ctx context.Context, id string) (*claude.Session, error) {
	stopped := &notTypedError{reason: reasonStopped, retry: true}
	record, err := t.app.workspaces.Session(id)
	switch {
	case errors.Is(err, workspace.ErrNoSession):
		return nil, stopped
	case err != nil:
		return nil, fmt.Errorf("reading the session record of %s: %w", id, err)
	case record.Kind == workspace.SessionRunner:
		return nil, mailsvc.ErrNoTyping
	case record.Kind != workspace.SessionClaude:
		return nil, stopped
	}
	sessions, err := t.app.claude.Agents(ctx, claude.ListOptions{All: true})
	if err != nil {
		return nil, fmt.Errorf("listing Claude Code sessions: %w", err)
	}
	found := findAgent(sessions, record.ClaudeSessionID)
	switch {
	case found == nil || !found.HasProcess():
		return nil, stopped
	case found.Working():
		return nil, &notTypedError{reason: reasonBusy, retry: true}
	}
	return found, nil
}

// typingError gives an error of Send its reason.
func typingError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, claude.ErrNotDelivered):
		return &notTypedError{reason: reasonUnread, cause: err}
	case errors.Is(err, claude.ErrDialogOpen):
		return &notTypedError{reason: reasonDialog, retry: true, cause: err}
	case errors.Is(err, claude.ErrUntrusted):
		return &notTypedError{reason: reasonUntrusted, retry: true, cause: err}
	case errors.Is(err, claude.ErrNoSession):
		return &notTypedError{reason: reasonStopped, retry: true, cause: err}
	}
	return err
}
