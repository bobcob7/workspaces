package cli

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/bobcob7/workspaces/internal/lifetime"
	"github.com/bobcob7/workspaces/internal/machine"
	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// ws message is the person's side of the mailbox (design §8.3). A person, or
// the desktop, writes to any workspace on this machine, and answers what was
// sent to the person. Every subcommand is refused (person_only) inside an
// agent's workspace and with WS_AGENT_WORKSPACE set (design §4.5). That is
// guidance, not authentication: an agent's shell controls its own env and
// working directory. What keeps an agent from running it is the strict
// policy's deny list (Bash(ws message *)); see design §4.5 "Open question".

func (a *App) newMessageCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "message",
		Short: "Send, list and answer messages as a person",
		Long: "Send a message to a workspace on this machine, list the messages you sent and received, " +
			"and answer a question or decide an approval request sent to you.\n\n" +
			"Agents can't use this: inside an agent's workspace every subcommand is refused with person_only.",
	}
	cmd.AddCommand(a.newMessageSendCmd(), a.newMessageListCmd(), a.newMessageReplyCmd())
	return cmd
}

// ---- send ----

type messageSendOptions struct {
	mailInputOptions
	kind string
}

func (a *App) newMessageSendCmd() *cobra.Command {
	var opts messageSendOptions
	cmd := &cobra.Command{
		Use:   "send <WORKSPACE> [--kind instruction|note|cancel|question] [--file PATH | --file - | TEXT]",
		Short: "Send a message to a workspace on this machine",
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
			return a.runMessageSend(cmd.Context(), args[0], &opts)
		})),
	}
	f := cmd.Flags()
	f.StringVar(&opts.kind, "kind", "", "instruction, note, cancel or question; default: instruction")
	f.StringVar(&opts.file, "file", "", "read the text from this file, or from stdin with -")
	return cmd
}

func (a *App) runMessageSend(ctx context.Context, workspaceArg string, opts *messageSendOptions) error {
	if err := a.checkPerson(ctx); err != nil {
		return err
	}
	kind, err := personKind(opts.kind)
	if err != nil {
		return err
	}
	target, list, err := a.personWorkspace(workspaceArg)
	if err != nil {
		return err
	}
	body, err := a.readMailBody(&opts.mailInputOptions, true)
	if err != nil {
		return err
	}
	msg := mail.Message{
		Kind: kind, From: mail.Party{Kind: mail.PartyPerson},
		To:   mail.Party{Kind: mail.PartyAgent, Workspace: target.ID},
		Body: body.text,
	}
	entry, dup, err := a.appendMail(ctx, &mailActor{root: machine.Root(list, target.ID)}, &msg)
	if err != nil {
		return err
	}
	return a.printPersonSent(&entry, dup)
}

// personKind is the kind a person's send makes: an instruction, unless --kind
// names another one a person may send (design §4.2).
func personKind(flag string) (mail.Kind, error) {
	kind := mail.Kind(flag)
	if flag == "" {
		kind = mail.KindInstruction
	}
	if !slices.Contains([]mail.Kind{mail.KindInstruction, mail.KindNote, mail.KindCancel, mail.KindQuestion}, kind) {
		return "", usageErrorf("--kind %q: a person sends an instruction, note, cancel or question; use reply to answer or decide", flag)
	}
	return kind, nil
}

// personWorkspace is the workspace arg names, and the workspaces on this
// machine, which give the tree whose mailbox holds its messages.
func (a *App) personWorkspace(arg string) (workspace.Workspace, []workspace.Workspace, error) {
	ws, err := a.workspaces.Find(arg)
	if err != nil {
		return workspace.Workspace{}, nil, domainError(err)
	}
	list, err := a.workspaces.List()
	if err != nil {
		return workspace.Workspace{}, nil, fmt.Errorf("listing workspaces: %w", err)
	}
	return ws, list, nil
}

// checkPerson refuses (person_only) when the caller looks like an agent: with
// WS_AGENT_WORKSPACE set, or in a workspace that has an agent session (design
// §4.5). Outside a workspace, or in one with no agent, a person may write.
// It is a guard against mistakes, not a security boundary: both tests read
// state an agent's shell can change (unset the variable, cd elsewhere), so it
// relies on the strict deny list for the real barrier.
func (a *App) checkPerson(ctx context.Context) error {
	for _, kv := range a.environ {
		if strings.HasPrefix(kv, agentWorkspaceEnv+"=") {
			return newError(codePersonOnly, fmt.Errorf("%s is set: this shell is an agent's, and an agent speaks with ws machine send, ask, reply and inbox", agentWorkspaceEnv))
		}
	}
	id, err := a.enclosingOr("")
	if err != nil {
		return err
	}
	if id == "" {
		return nil
	}
	listing, err := a.lifetime.List(ctx)
	if err != nil {
		return fmt.Errorf("listing sessions: %w", err)
	}
	for i := range listing.Workspaces {
		e := &listing.Workspaces[i]
		if e.Workspace.ID == id && e.Session != nil && e.Session.Kind == lifetime.KindAgent {
			return newError(codePersonOnly, fmt.Errorf("%s has an agent: run ws message from outside its workspace, and the agent speaks with ws machine send, ask, reply and inbox", id))
		}
	}
	return nil
}

// printPersonSent prints the message a person's send or reply stored.
func (a *App) printPersonSent(e *mail.Entry, duplicate bool) error {
	if a.global.json {
		return a.writeJSON(mailSentJSON{
			ID: e.ID, Seq: e.Seq, Thread: e.Thread, Kind: e.Kind, To: plainParty(&e.To),
			State: e.State, Duplicate: duplicate, Warnings: a.warnings(),
		})
	}
	if _, err := fmt.Fprintf(a.stdout, "%s %s to %s: %s\n", e.ID, e.Kind, e.To.Workspace, e.State); err != nil {
		return fmt.Errorf("writing the message: %w", err)
	}
	a.printWarnings()
	return nil
}

// plainParty is p as a party in ws message's output. A person has no tree, so
// no relation is printed.
func plainParty(p *mail.Party) mailPartyJSON {
	return mailPartyJSON{Kind: p.Kind, Workspace: p.Workspace, Environment: p.Environment}
}

// ---- list ----

type messageListOptions struct {
	open bool
}

// messageListJSON is the output of ws message list.
type messageListJSON struct {
	Messages []mailItemJSON `json:"messages"`
	Warnings []string       `json:"warnings"`
}

func (a *App) newMessageListCmd() *cobra.Command {
	var opts messageListOptions
	cmd := &cobra.Command{
		Use:   "list [<WORKSPACE>] [--open]",
		Short: "List the messages you sent and received",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) > 1 {
				return usageErrorf("%s takes at most one workspace, got %d arguments", commandName(cmd), len(args))
			}
			return nil
		},
		RunE: runE(a.withConfig(func(cmd *cobra.Command, args []string) error {
			return a.runMessageList(cmd.Context(), args, &opts)
		})),
	}
	cmd.Flags().BoolVar(&opts.open, "open", false, "only the questions and approval requests to you that nobody has answered")
	return cmd
}

// runMessageList lists the messages to or from the person: those with
// WORKSPACE on the other end, or all of them with no workspace.
func (a *App) runMessageList(ctx context.Context, args []string, opts *messageListOptions) error {
	if err := a.checkPerson(ctx); err != nil {
		return err
	}
	list, err := a.workspaces.List()
	if err != nil {
		return fmt.Errorf("listing workspaces: %w", err)
	}
	roots, peer, err := a.personScope(list, args)
	if err != nil {
		return err
	}
	found, err := a.personMessages(ctx, roots, peer, opts.open, a.now())
	if err != nil {
		return err
	}
	if !a.global.json {
		return a.printMessageLines(found)
	}
	out := messageListJSON{Messages: make([]mailItemJSON, 0, len(found)), Warnings: a.warnings()}
	for i := range found {
		// A person has no tree, so the parties carry no relation.
		out.Messages = append(out.Messages, (&mailActor{}).itemJSON(&found[i]))
	}
	return a.writeJSON(out)
}

// personScope is the mailbox roots a list reads, and the workspace it is
// limited to ("" for all), from the workspace argument if there is one.
func (a *App) personScope(list []workspace.Workspace, args []string) ([]string, string, error) {
	if len(args) == 0 {
		return personRoots(list), "", nil
	}
	ws, err := a.workspaces.Find(args[0])
	if err != nil {
		return nil, "", domainError(err)
	}
	return []string{machine.Root(list, ws.ID)}, ws.ID, nil
}

// personMessages is the messages in roots to or from the person, oldest first:
// those with peer on the other end when peer isn't "", and, when open is set,
// only those still awaiting the person's answer.
func (a *App) personMessages(ctx context.Context, roots []string, peer string, open bool, now time.Time) ([]mail.Entry, error) {
	var found []mail.Entry
	for _, root := range roots {
		entries, err := a.queryAll(ctx, root, &mail.Query{Party: mail.PartyPerson})
		if err != nil {
			return nil, err
		}
		for i := range entries {
			e := &entries[i]
			if (peer == "" || personPeer(e) == peer) && (!open || awaitsPerson(e, now)) {
				found = append(found, *e)
			}
		}
	}
	slices.SortFunc(found, func(x, y mail.Entry) int {
		return cmp.Or(x.CreatedAt.Compare(y.CreatedAt), strings.Compare(x.ID, y.ID))
	})
	return found, nil
}

// printMessageLines prints one line of text per message: its id, kind, state,
// the workspace on the other end, and the body.
func (a *App) printMessageLines(found []mail.Entry) error {
	for i := range found {
		e := &found[i]
		if _, err := fmt.Fprintf(a.stdout, "%s\t%s\t%s\t%s\t%s\n", e.ID, e.Kind, e.State, personPeer(e), oneLine(e.Body)); err != nil {
			return fmt.Errorf("writing the messages: %w", err)
		}
	}
	a.printWarnings()
	return nil
}

// personPeer is the workspace on the other end of a message to or from the
// person, or "" when there is none.
func personPeer(e *mail.Entry) string {
	switch {
	case e.From.Kind == mail.PartyAgent:
		return e.From.Workspace
	case e.To.Kind == mail.PartyAgent:
		return e.To.Workspace
	}
	return ""
}

// awaitsPerson is whether e is a question or approval request to the person
// that nobody has answered, and that is neither closed nor expired.
func awaitsPerson(e *mail.Entry, now time.Time) bool {
	if e.To.Kind != mail.PartyPerson {
		return false
	}
	if e.Kind != mail.KindQuestion && e.Kind != mail.KindApprovalRequest {
		return false
	}
	if e.Answer != "" || e.State == mail.StateAnswered || e.State == mail.StateCancelled || e.State == mail.StateExpired {
		return false
	}
	return e.ExpiresAt == nil || e.ExpiresAt.After(now)
}

// personRoots is the mailbox root of each tree on this machine, once each.
func personRoots(list []workspace.Workspace) []string {
	seen := map[string]bool{}
	var roots []string
	for i := range list {
		root := machine.Root(list, list[i].ID)
		if !seen[root] {
			seen[root] = true
			roots = append(roots, root)
		}
	}
	return roots
}

// oneLine is s with its runs of white space made single spaces.
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// ---- reply ----

type messageReplyOptions struct {
	mailInputOptions
	allow bool
	deny  bool
}

func (a *App) newMessageReplyCmd() *cobra.Command {
	var opts messageReplyOptions
	cmd := &cobra.Command{
		Use:   "reply <MESSAGE-ID> [--file PATH | --file - | TEXT] [--allow | --deny]",
		Short: "Answer a question, or decide an approval request, sent to you",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) < 1 || len(args) > 2 {
				return usageErrorf("%s takes the message id and the text, or --file; got %d arguments", commandName(cmd), len(args))
			}
			opts.hasText = len(args) == 2
			if opts.hasText {
				opts.text = args[1]
			}
			return nil
		},
		RunE: runE(a.withConfig(func(cmd *cobra.Command, args []string) error {
			return a.runMessageReply(cmd.Context(), args[0], &opts)
		})),
	}
	f := cmd.Flags()
	f.StringVar(&opts.file, "file", "", "read the text from this file, or from stdin with -")
	f.BoolVar(&opts.allow, "allow", false, "allow the approval request; only for an approval request")
	f.BoolVar(&opts.deny, "deny", false, "deny the approval request; only for an approval request")
	return cmd
}

func (a *App) runMessageReply(ctx context.Context, id string, opts *messageReplyOptions) error {
	if err := a.checkPerson(ctx); err != nil {
		return err
	}
	if opts.allow && opts.deny {
		return usageErrorf("--allow and --deny can't both be given")
	}
	list, err := a.workspaces.List()
	if err != nil {
		return fmt.Errorf("listing workspaces: %w", err)
	}
	q, root, err := a.personMessage(ctx, list, id)
	if err != nil {
		return err
	}
	msg, err := a.personReply(&q, opts)
	if err != nil {
		return err
	}
	entry, dup, err := a.appendMail(ctx, &mailActor{root: root}, &msg)
	if err != nil {
		return err
	}
	return a.printPersonSent(&entry, dup)
}

// personMessage is message id, and the root of the tree that holds it, when
// it is addressed to the person. Any other message is no_message, so ids of
// other mail aren't probed.
func (a *App) personMessage(ctx context.Context, list []workspace.Workspace, id string) (mail.Entry, string, error) {
	for _, root := range personRoots(list) {
		entries, err := a.mail.Query(ctx, root, mail.Query{ID: id, Limit: 1})
		if err != nil {
			return mail.Entry{}, "", fmt.Errorf("reading the mailbox: %w", err)
		}
		if len(entries) == 0 {
			continue
		}
		if entries[0].To.Kind != mail.PartyPerson {
			break
		}
		return entries[0], root, nil
	}
	return mail.Entry{}, "", newError(codeNoMessage, fmt.Errorf("no message %s addressed to you: %w", id, mail.ErrNoMessage))
}

// personReply is the answer or decision to q, which is addressed to the
// person, checked against q's state.
func (a *App) personReply(q *mail.Entry, opts *messageReplyOptions) (mail.Message, error) {
	kind, err := personReplyKind(q, opts)
	if err != nil {
		return mail.Message{}, err
	}
	if err = a.checkPersonAnswerable(q); err != nil {
		return mail.Message{}, err
	}
	body, err := a.readMailBody(&opts.mailInputOptions, kind == mail.KindAnswer)
	if err != nil {
		return mail.Message{}, err
	}
	msg := mail.Message{
		Kind: kind, From: mail.Party{Kind: mail.PartyPerson}, To: q.From,
		ReplyTo: q.ID, Thread: q.Thread, Body: body.text,
	}
	if kind == mail.KindDecision {
		msg.Decision = &mail.Decision{RequestID: q.ID, Allow: opts.allow, Message: strings.TrimSpace(body.text)}
	}
	return msg, nil
}

// personReplyKind is the kind of the reply to q: an answer to a question, or a
// decision on an approval request, which takes --allow or --deny.
func personReplyKind(q *mail.Entry, opts *messageReplyOptions) (mail.Kind, error) {
	if q.Kind == mail.KindQuestion {
		if opts.allow || opts.deny {
			return "", newError(codeNotAQuestion, fmt.Errorf("%s is a question: --allow and --deny are for an approval request; answer with text", q.ID))
		}
		return mail.KindAnswer, nil
	}
	if q.Kind == mail.KindApprovalRequest {
		if !opts.allow && !opts.deny {
			return "", usageErrorf("%s is an approval request: give --allow or --deny", q.ID)
		}
		return mail.KindDecision, nil
	}
	return "", newError(codeNotAQuestion, fmt.Errorf("%s is a %s, not a question or an approval request", q.ID, q.Kind))
}

// checkPersonAnswerable refuses a reply to q once it is answered, cancelled or
// expired.
func (a *App) checkPersonAnswerable(q *mail.Entry) error {
	if q.State == mail.StateAnswered || q.Answer != "" {
		return newError(codeAlreadyAnswered, fmt.Errorf("%s is already answered: %w", q.ID, mail.ErrAlreadyAnswered))
	}
	if q.State == mail.StateExpired || q.State == mail.StateCancelled || (q.ExpiresAt != nil && !q.ExpiresAt.After(a.now())) {
		return newError(codeNotAQuestion, fmt.Errorf("%s is %s: it no longer takes an answer", q.ID, closedWord(q)))
	}
	return nil
}
