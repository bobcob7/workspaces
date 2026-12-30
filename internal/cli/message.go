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
	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
)

// watchPage is how many messages one watch call reads for ws message list.
const watchPage = 1000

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
	cmd.AddCommand(a.newMessageSendCmd(), a.newMessageListCmd(), a.newMessageReplyCmd(), a.newMessageWatchCmd(),
		a.newMessageFeedCmd(), a.newMessageItemCmd(), a.newMessageReadCmd(), a.newMessageAllowCmd())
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
	target, err := a.workspaces.Find(workspaceArg)
	if err != nil {
		return domainError(err)
	}
	body, err := a.readMailBody(&opts.mailInputOptions, true)
	if err != nil {
		return err
	}
	key, err := newIdempotencyKey()
	if err != nil {
		return newError(codeInternal, err)
	}
	var sent mailapi.Sent
	if kind == mail.KindQuestion {
		req := mailapi.AskRequest{Caller: personCaller(), To: target.ID, Body: body.text, IdempotencyKey: key}
		sent, err = callMail(ctx, a, mailCall{key: key}, func(c mailClient) (mailapi.Sent, error) { return c.MailAsk(ctx, req) })
	} else {
		req := mailapi.SendRequest{Caller: personCaller(), To: target.ID, Kind: string(kind), Body: body.text, IdempotencyKey: key}
		sent, err = callMail(ctx, a, mailCall{key: key}, func(c mailClient) (mailapi.Sent, error) { return c.MailSend(ctx, req) })
	}
	if err != nil {
		return err
	}
	return a.printPersonSent(&sent)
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
func (a *App) printPersonSent(sent *mailapi.Sent) error {
	if a.global.json {
		return a.writeJSON(a.sentJSON(sent))
	}
	if _, err := fmt.Fprintf(a.stdout, "%s %s to %s: %s\n", sent.ID, sent.Kind, sent.To.Workspace, sent.State); err != nil {
		return fmt.Errorf("writing the message: %w", err)
	}
	a.printWarnings()
	return nil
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
	found, err := a.personMessages(ctx, args, opts.open, a.now())
	if err != nil {
		return err
	}
	if !a.global.json {
		return a.printMessageLines(found)
	}
	out := messageListJSON{Messages: make([]mailItemJSON, 0, len(found)), Warnings: a.warnings()}
	for i := range found {
		out.Messages = append(out.Messages, itemJSON(&found[i]))
	}
	return a.writeJSON(out)
}

// personMessages is the messages to or from the person, oldest first: those
// of the workspace in args when there is one, else of every workspace on this
// machine, and, when open is set, only those still awaiting the person's
// answer. The daemon has no mailbox for a person, so it reads each workspace's
// watch and keeps what the person sent or was sent.
func (a *App) personMessages(ctx context.Context, args []string, open bool, now time.Time) ([]mailapi.Entry, error) {
	scope, peer, err := a.personScope(args)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var found []mailapi.Entry
	for _, id := range scope {
		entries, err := a.watchWorkspace(ctx, id)
		if err != nil {
			return nil, err
		}
		for i := range entries {
			e := &entries[i]
			if seen[e.ID] || (e.From.Kind != mail.PartyPerson && e.To.Kind != mail.PartyPerson) {
				continue
			}
			seen[e.ID] = true
			if (peer == "" || personPeer(e) == peer) && (!open || awaitsPerson(e, now)) {
				found = append(found, *e)
			}
		}
	}
	slices.SortFunc(found, func(x, y mailapi.Entry) int {
		return cmp.Or(x.CreatedAt.Compare(y.CreatedAt), strings.Compare(x.ID, y.ID))
	})
	return found, nil
}

// personScope is the workspaces a list reads, and the workspace it is limited
// to ("" for all), from the workspace argument if there is one.
func (a *App) personScope(args []string) ([]string, string, error) {
	if len(args) > 0 {
		ws, err := a.workspaces.Find(args[0])
		if err != nil {
			return nil, "", domainError(err)
		}
		return []string{ws.ID}, ws.ID, nil
	}
	list, err := a.workspaces.List()
	if err != nil {
		return nil, "", fmt.Errorf("listing workspaces: %w", err)
	}
	ids := make([]string, 0, len(list))
	for i := range list {
		ids = append(ids, list[i].ID)
	}
	return ids, "", nil
}

// watchWorkspace is every message to or from workspace id, oldest first, read
// in pages of watchPage.
func (a *App) watchWorkspace(ctx context.Context, id string) ([]mailapi.Entry, error) {
	var all []mailapi.Entry
	after := int64(0)
	for {
		req := mailapi.WatchRequest{Caller: personCaller(), Workspace: id, AfterSeq: after, Limit: watchPage}
		got, err := callMail(ctx, a, mailCall{}, func(c mailClient) (mailapi.Watched, error) { return c.MailWatch(ctx, req) })
		if err != nil {
			return nil, err
		}
		all = append(all, got.Messages...)
		if len(got.Messages) < watchPage {
			return all, nil
		}
		after = got.NextSeq
	}
}

// printMessageLines prints one line of text per message: its id, kind, state,
// the workspace on the other end, and the body.
func (a *App) printMessageLines(found []mailapi.Entry) error {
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
func personPeer(e *mailapi.Entry) string {
	switch {
	case e.From.Kind == mailapi.KindAgent:
		return e.From.Workspace
	case e.To.Kind == mailapi.KindAgent:
		return e.To.Workspace
	}
	return ""
}

// awaitsPerson is whether e is a question or approval request to the person
// that nobody has answered, and that is neither closed nor expired.
func awaitsPerson(e *mailapi.Entry, now time.Time) bool {
	if e.To.Kind != mail.PartyPerson {
		return false
	}
	if e.Kind != mail.KindQuestion && e.Kind != mail.KindApprovalRequest {
		return false
	}
	if e.State == mail.StateAnswered || e.State == mail.StateCancelled || e.State == mail.StateExpired {
		return false
	}
	return e.ExpiresAt == nil || e.ExpiresAt.After(now)
}

// oneLine is s with its runs of white space made single spaces.
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// ---- watch ----

// maxMessageWait is the longest ws message watch --wait may block (design §4.9).
const maxMessageWait = 30 * time.Second

type messageWatchOptions struct {
	afterSeq int64
	wait     time.Duration
}

// messageWatchJSON is the output of ws message watch --json: the messages
// after the seq, and the seq to continue from.
type messageWatchJSON struct {
	Messages []mailItemJSON `json:"messages"`
	NextSeq  int64          `json:"next_seq"`
	Warnings []string       `json:"warnings"`
}

func (a *App) newMessageWatchCmd() *cobra.Command {
	var opts messageWatchOptions
	cmd := &cobra.Command{
		Use:   "watch <WORKSPACE> [--after-seq N] [--wait DUR]",
		Short: "Read the messages to or from a workspace after a seq, optionally waiting for one",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) != 1 {
				return usageErrorf("%s takes one workspace, got %d arguments", commandName(cmd), len(args))
			}
			return nil
		},
		RunE: runE(a.withConfig(func(cmd *cobra.Command, args []string) error {
			return a.runMessageWatch(cmd.Context(), args[0], &opts)
		})),
	}
	f := cmd.Flags()
	f.Int64Var(&opts.afterSeq, "after-seq", 0, "only the messages whose seq is greater than this")
	f.DurationVar(&opts.wait, "wait", 0, "block up to this long for a message to arrive, at most 30s")
	return cmd
}

// runMessageWatch is one Mail.Watch call for WORKSPACE: the daemon answers at
// once, or after --wait when nothing has arrived. The next seq is what to pass
// as --after-seq next time.
func (a *App) runMessageWatch(ctx context.Context, arg string, opts *messageWatchOptions) error {
	if err := a.checkPerson(ctx); err != nil {
		return err
	}
	if opts.afterSeq < 0 {
		return usageErrorf("--after-seq must not be negative, got %d", opts.afterSeq)
	}
	if opts.wait < 0 || opts.wait > maxMessageWait {
		return usageErrorf("--wait must be from 0 to %s, got %s", maxMessageWait, opts.wait)
	}
	target, err := a.workspaces.Find(arg)
	if err != nil {
		return domainError(err)
	}
	req := mailapi.WatchRequest{Caller: personCaller(), Workspace: target.ID, AfterSeq: opts.afterSeq, WaitMS: opts.wait.Milliseconds()}
	got, err := callMail(ctx, a, mailCall{}, func(c mailClient) (mailapi.Watched, error) { return c.MailWatch(ctx, req) })
	if err != nil {
		return err
	}
	if !a.global.json {
		return a.printMessageLines(got.Messages)
	}
	out := messageWatchJSON{Messages: make([]mailItemJSON, 0, len(got.Messages)), NextSeq: got.NextSeq, Warnings: a.warnings()}
	for i := range got.Messages {
		out.Messages = append(out.Messages, itemJSON(&got.Messages[i]))
	}
	return a.writeJSON(out)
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
	q, err := a.replyTarget(ctx, id)
	if err != nil {
		return err
	}
	decide := opts.allow || opts.deny
	body, err := a.readMailBody(&opts.mailInputOptions, !decide && q.question)
	if err != nil {
		return err
	}
	key, err := newIdempotencyKey()
	if err != nil {
		return newError(codeInternal, err)
	}
	req := mailapi.ReplyRequest{Caller: personCaller(), Workspace: q.workspace, ID: q.id, Body: body.text, IdempotencyKey: key}
	if decide {
		req.Allow = &opts.allow
	}
	sent, err := callMail(ctx, a, mailCall{key: key}, func(c mailClient) (mailapi.Sent, error) { return c.MailReply(ctx, req) })
	if err != nil {
		return err
	}
	return a.printPersonSent(&sent)
}

// replyPlace is where a reply to a message goes: the message's id, the workspace
// that holds it, and whether it is a question, which takes text.
type replyPlace struct {
	id, workspace string
	question      bool
}

// replyTarget finds message id in the feed first, so a reply to a child's
// question past 10 minutes works too. An id that isn't in the feed is looked
// for among the messages to the person and the approval requests of agents.
func (a *App) replyTarget(ctx context.Context, id string) (replyPlace, error) {
	item, err := a.feedItem(ctx, id)
	switch {
	case err == nil:
		return replyPlace{id: item.ID, workspace: item.Workspace, question: item.Type == mailapi.ItemQuestion}, nil
	case !hasErrorCode(err, codeNoMessage):
		return replyPlace{}, err
	}
	q, err := a.answerable(ctx, id)
	if err != nil {
		return replyPlace{}, err
	}
	return replyPlace{id: q.ID, workspace: q.From.Workspace, question: q.Kind == mail.KindQuestion}, nil
}

// answerable is message id when it is addressed to the person, or is an approval
// request between agents: the daemon says whether the person may decide it. Any
// other message is no_message, so ids of other mail aren't probed.
func (a *App) answerable(ctx context.Context, id string) (mailapi.Entry, error) {
	scope, _, err := a.personScope(nil)
	if err != nil {
		return mailapi.Entry{}, err
	}
	for _, ws := range scope {
		entries, err := a.watchWorkspace(ctx, ws)
		if err != nil {
			return mailapi.Entry{}, err
		}
		for i := range entries {
			e := &entries[i]
			if e.ID == id && (e.To.Kind == mail.PartyPerson || e.Kind == mail.KindApprovalRequest) {
				return *e, nil
			}
		}
	}
	return mailapi.Entry{}, newError(codeNoMessage, fmt.Errorf("no message %s addressed to you: %w", id, mail.ErrNoMessage))
}
