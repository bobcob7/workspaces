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
	unlock, err := lockfile.Exclusive(ctx, filepath.Join(a.paths.State, ws.ID, "send.lock"))
	if err != nil {
		return fmt.Errorf("locking the session of %s: %w", ws.ID, err)
	}
	defer unlock()
	if err := a.claude.Send(ctx, found, text); err != nil {
		if errors.Is(err, claude.ErrNotDelivered) {
			return newError(codeClaudeFailed, err)
		}
		if de, ok := errors.AsType[*claude.DialogError](err); ok {
			return newError(codeSessionDialogOpen, errors.New(dialogMessage(de)))
		}
		return err
	}
	if a.global.json {
		return a.writeJSON(sendResult{Workspace: ws.ID, Session: session, Sent: true})
	}
	if _, err := fmt.Fprintf(a.stdout, "sent to %s\n", ws.ID); err != nil {
		return fmt.Errorf("writing the result: %w", err)
	}
	return nil
}

// dialogMessage is what ws says of a session it didn't see at its input box.
func dialogMessage(e *claude.DialogError) string {
	return fmt.Sprintf("Claude isn't at an empty prompt (%s); nothing was typed. Open the session, or try again", e.Waiting)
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
