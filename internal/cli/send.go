package cli

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/bobcob7/workspaces/internal/claude"
	"github.com/bobcob7/workspaces/internal/lifetime"
	"github.com/bobcob7/workspaces/internal/lockfile"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// maxSendBytes is the longest message ws send types into a session.
const maxSendBytes = 64 * 1024

// sendResult is ws send's JSON.
type sendResult struct {
	Workspace string `json:"workspace"`
	Session   string `json:"session"`
	Sent      bool   `json:"sent"`
}

type sendOptions struct {
	mailInputOptions
}

func (a *App) newSendCmd() *cobra.Command {
	var opts sendOptions
	cmd := &cobra.Command{
		Use:   "send <WORKSPACE> [--file PATH | --file - | TEXT]",
		Short: "Type a message into a workspace's Claude Code session, as a person replying would",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) < 1 || len(args) > 2 {
				return usageErrorf("%s takes a workspace and the text, or --file; got %d arguments", commandName(cmd), len(args))
			}
			opts.hasText = len(args) == 2
			if opts.hasText {
				opts.text = args[1]
			}
			return nil
		},
		RunE: runE(a.withConfig(func(cmd *cobra.Command, args []string) error {
			return a.runSend(cmd.Context(), args[0], &opts)
		})),
	}
	cmd.Flags().StringVar(&opts.file, "file", "", "read the text from this file, or from stdin with -")
	return cmd
}

func (a *App) runSend(ctx context.Context, workspaceArg string, opts *sendOptions) error {
	if err := a.checkPerson(ctx); err != nil {
		return err
	}
	ws, err := a.workspaces.Find(workspaceArg)
	if err != nil {
		return domainError(err)
	}
	text, err := a.sendText(opts)
	if err != nil {
		return err
	}
	session, err := a.claudeSessionOf(ctx, ws.ID)
	if err != nil {
		return err
	}
	sessions, err := a.claude.Agents(ctx, claude.ListOptions{All: true})
	if err != nil {
		return err
	}
	found := findAgent(sessions, session)
	if found == nil {
		return newError(codeClaudeFailed, fmt.Errorf("Claude Code doesn't list session %s", session)) //nolint:staticcheck // ST1005: "Claude Code" is a name.
	}
	unlock, err := a.lockSend(ctx, ws.ID)
	if err != nil {
		return err
	}
	defer unlock()
	err = a.typeInto(ctx, &ws, found, text)
	if !a.global.json {
		a.printWarnings()
	}
	if err != nil {
		return sendError(err)
	}
	if a.global.json {
		return a.writeJSON(sendResult{Workspace: ws.ID, Session: session, Sent: true})
	}
	if _, err := fmt.Fprintf(a.stdout, "sent to %s\n", ws.ID); err != nil {
		return fmt.Errorf("writing the result: %w", err)
	}
	return nil
}

// sendError gives a failure of typeInto ws send's error code.
func sendError(err error) error {
	if de, ok := errors.AsType[*claude.DialogError](err); ok {
		return newError(codeSessionDialogOpen, errors.New(dialogMessage(de)))
	}
	for _, target := range []error{claude.ErrNotDelivered, claude.ErrAttachExited, claude.ErrUntrusted, claude.ErrBlankMessage} {
		if errors.Is(err, target) {
			return domainError(err)
		}
	}
	return err
}

// lockSend takes workspace id's send lock: one typist at a time per session.
func (a *App) lockSend(ctx context.Context, id string) (unlock func(), err error) {
	unlock, err = lockfile.Exclusive(ctx, filepath.Join(a.paths.State, id, "send.lock"))
	if err != nil {
		return nil, fmt.Errorf("locking the session of %s: %w", id, err)
	}
	return unlock, nil
}

// typeInto is typeWith for a command, whose warnings the App keeps.
func (a *App) typeInto(ctx context.Context, ws *workspace.Workspace, s *claude.Session, message string) error {
	return a.typeWith(ctx, ws, s, message, a.warnConcurrently)
}

// typeWith types message into s, the Claude Code session of ws: it writes the
// trust the session needs (ADR 0101), routes the session to its config
// directory (ADR 0085), and sends. Everything that types into a session goes
// through here; the caller holds the session's send lock. A trust that can't
// be written is a warning, as the folder may be trusted already.
func (a *App) typeWith(ctx context.Context, ws *workspace.Workspace, s *claude.Session, message string, warn func(...string)) error {
	trustErr := trustKeeper{app: a, warn: warn}.EnsureTrust(ctx, ws)
	if trustErr != nil {
		warn(fmt.Sprintf("couldn't re-trust %s for session %s: %v", ws.TrustDir(), s.ID, trustErr))
	}
	record, err := a.workspaces.Session(ws.ID)
	switch {
	case errors.Is(err, workspace.ErrNoSession):
	case err != nil:
		warn(fmt.Sprintf("couldn't read the session record of %s: %v", ws.ID, err))
	case record.ConfigDir != "":
		a.claude.Route(s.ID, record.ConfigDir)
	}
	err = a.claude.Send(ctx, s, message)
	if trustErr != nil && errors.Is(err, claude.ErrUntrusted) {
		return fmt.Errorf("%w; ws couldn't trust it: %w", err, trustErr)
	}
	return err
}

// dialogMessage is what ws says of a session it didn't see at its input box.
func dialogMessage(e *claude.DialogError) string {
	if e.Pasted {
		return fmt.Sprintf("Claude isn't at an empty prompt (%s); the message wasn't sent, but the text may be left in the input box. Open the session and send or clear it", e.Waiting)
	}
	return fmt.Sprintf("Claude isn't at an empty prompt (%s); nothing was sent. Open the session, or try again", e.Waiting)
}

// sendText is the message to type: the TEXT or --file contents, not blank
// and at most maxSendBytes.
func (a *App) sendText(opts *sendOptions) (string, error) {
	if opts.file != "" && opts.hasText {
		return "", usageErrorf("give the text as an argument or with --file, not both")
	}
	text := opts.text
	if opts.file != "" {
		raw, err := a.readLimited(opts.file, maxSendBytes)
		if err != nil {
			return "", usageErrorf("reading --file: %v", err)
		}
		text = string(raw)
	}
	if strings.TrimSpace(text) == "" {
		return "", usageErrorf("give the message text as an argument, with --file PATH, or with --file - (stdin)")
	}
	if len(text) > maxSendBytes {
		return "", usageErrorf("the message is over %d bytes", maxSendBytes)
	}
	return text, nil
}

// claudeSessionOf is the Claude Code --bg session id of workspace id, or a
// usage error when it has none.
func (a *App) claudeSessionOf(ctx context.Context, id string) (string, error) {
	listing, err := a.lifetime.List(ctx)
	if err != nil {
		return "", fmt.Errorf("listing sessions: %w", err)
	}
	for i := range listing.Workspaces {
		e := &listing.Workspaces[i]
		if e.Workspace.ID != id {
			continue
		}
		if s := e.Session; s != nil && s.Kind == lifetime.KindAgent && s.Runner != lifetime.RunnerWS && s.ID != "" {
			return s.ID, nil
		}
		break
	}
	return "", usageErrorf("%s has no Claude Code session to send to", id)
}
