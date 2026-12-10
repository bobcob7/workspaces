package cli

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/bobcob7/workspaces/internal/envproto"
	"github.com/bobcob7/workspaces/internal/lifetime"
)

func (a *App) newAttachCmd() *cobra.Command {
	var env string
	cmd := &cobra.Command{
		Use:     "attach [OPTIONS] <WORKSPACE>",
		Short:   "Attach this terminal to a workspace's Claude Code agent",
		Long:    "Attach this terminal to a workspace's Claude Code agent.\n\nLocally this runs `claude attach`; with --env it attaches through the daemon to the agent on that environment.",
		Args:    exactArgs(1, "workspace"),
		PreRunE: a.noJSON,
		RunE: runE(a.withConfig(func(cmd *cobra.Command, args []string) error {
			return a.runAttach(cmd.Context(), env, args[0])
		})),
	}
	cmd.Flags().StringVar(&env, "env", "", "attach to the agent on this environment (ws env list); default: local")
	return cmd
}

// runAttach attaches this terminal to the Claude Code agent of workspace id,
// here or on env. It needs a terminal on stdin.
func (a *App) runAttach(ctx context.Context, env, id string) error {
	if !a.stdinTerminal() {
		return usageErrorf("ws attach needs a terminal")
	}
	name, remote, err := a.remoteTarget(env)
	if err != nil {
		return err
	}
	if remote {
		if err := a.refuseLiveView(id, a.remoteRunner(name, id)); err != nil {
			return err
		}
		workspace := id
		_, err := a.runRemoteTerminal(ctx, name, envproto.TerminalOpenArgs{Kind: envproto.TermAttach, Workspace: &workspace, Specs: []string{}})
		return err
	}
	return a.attachLocal(ctx, id)
}

// attachLocal hands the terminal to `claude attach` for the session of
// workspace id, which replaces ws. A headless or ws runner agent has no
// terminal to attach to: it gets the live view's pointers instead.
func (a *App) attachLocal(ctx context.Context, id string) error {
	ws, err := a.workspaces.Find(id)
	if err != nil {
		return domainError(a.withRemoteHint(id, err))
	}
	runner, err := a.agentRunner(ctx, ws.ID)
	if err != nil {
		return domainError(err)
	}
	if err = a.refuseLiveView(ws.ID, runner); err != nil {
		return err
	}
	session, err := a.agentSessionID(ctx, ws.ID)
	if err != nil {
		return domainError(err)
	}
	if session == "" {
		return usageErrorf("workspace %s has no Claude Code agent: only a Claude agent can be attached", ws.ID)
	}
	if err := a.claude.Attach(ctx, session); err != nil {
		return domainError(fmt.Errorf("attaching to session %s: %w", session, err))
	}
	return nil
}

// agentRunner is the runner of workspace id's agent, or "" for no agent.
func (a *App) agentRunner(ctx context.Context, id string) (string, error) {
	listing, err := a.lifetime.List(ctx)
	if err != nil {
		return "", err
	}
	for i := range listing.Workspaces {
		entry := &listing.Workspaces[i]
		if entry.Workspace.ID != id {
			continue
		}
		if s := entry.Session; s != nil && s.Kind == lifetime.KindAgent {
			return s.Runner, nil
		}
		break
	}
	return "", nil
}

// remoteRunner is the runner of workspace id's agent in the last snapshot of
// environment name, or "" when the snapshot has none or can't be read.
func (a *App) remoteRunner(name, id string) string {
	listing, err := a.remoteEntries(name, nil)
	if err != nil {
		return ""
	}
	for i := range listing.entries {
		entry := &listing.entries[i]
		if deref(entry.ID) != id {
			continue
		}
		if entry.Session != nil && entry.Session.Runner != nil {
			return *entry.Session.Runner
		}
		break
	}
	return ""
}

// refuseLiveView is nil for a runner that has a terminal to attach to. For a
// headless or ws runner agent it prints where the live view is (design §7.2)
// to stderr and returns a usage error that is already reported.
func (a *App) refuseLiveView(id, runner string) error {
	var noun string
	switch runner {
	case lifetime.RunnerClaudeHeadless:
		noun = "a headless agent (claude-headless)"
	case lifetime.RunnerWS:
		noun = "a ws runner agent (ws)"
	default:
		return nil
	}
	fmt.Fprintf(a.stderr, "ws attach: %s is %s; there is no terminal to attach to.\n"+
		"  Watch it live:     the desktop's Conversation tab, or  ws machine logs %s --follow --format text\n"+
		"  Talk to it:        the desktop's message box, or  ws message send %s \"...\"   (an agent uses ws machine send)\n",
		id, noun, id, id)
	ce := newError(codeUsage, fmt.Errorf("%s is %s; there is no terminal to attach to", id, noun))
	ce.reported = true
	return ce
}
