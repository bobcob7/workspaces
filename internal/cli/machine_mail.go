package cli

import (
	"cmp"
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/bobcob7/workspaces/internal/daemon"
	"github.com/bobcob7/workspaces/internal/envscope"
	"github.com/bobcob7/workspaces/internal/machine"
	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/session"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// defaultMailPoll is how often ask --wait and inbox --wait read the mailbox
// (design §8.1: every second).
const defaultMailPoll = time.Second

// agentWorkspaceEnv is the variable the daemon sets in a headless child's
// environment, naming its workspace (design §4.5).
const agentWorkspaceEnv = "WS_AGENT_WORKSPACE"

// Relations of a workspace to the caller, as design §4.6 and §8.1 name them.
const (
	relationParent   = "parent"
	relationAncestor = "ancestor"
	relationChild    = "child"
)

// mailInterval is how often a --wait reads the mailbox.
func (a *App) mailInterval() time.Duration {
	if a.mailPoll <= 0 {
		return defaultMailPoll
	}
	return a.mailPoll
}

// mailActor is the workspace a mail verb acts for and its tree.
type mailActor struct {
	id   string
	root string
	list []workspace.Workspace
}

// mailPartyJSON is a party in the output of the mail verbs.
type mailPartyJSON struct {
	Kind        string `json:"kind"`
	Workspace   string `json:"workspace"`
	Environment string `json:"environment"`
	Relation    string `json:"relation,omitempty"`
}

// mailItemJSON is one message in the output of inbox, and an answer in ask's.
type mailItemJSON struct {
	ID        string          `json:"id"`
	Seq       int64           `json:"seq"`
	Thread    string          `json:"thread"`
	ReplyTo   *string         `json:"reply_to"`
	Kind      mail.Kind       `json:"kind"`
	From      mailPartyJSON   `json:"from"`
	To        mailPartyJSON   `json:"to"`
	Subject   string          `json:"subject"`
	Body      string          `json:"body"`
	Data      json.RawMessage `json:"data"`
	Options   []string        `json:"options"`
	Decision  *mail.Decision  `json:"decision,omitempty"`
	State     mail.State      `json:"state"`
	CreatedAt time.Time       `json:"created_at"`
	ExpiresAt *time.Time      `json:"expires_at"`
}

// mailSentJSON is the output of send, ask and reply.
type mailSentJSON struct {
	ID        string        `json:"id"`
	Seq       int64         `json:"seq"`
	Thread    string        `json:"thread"`
	Kind      mail.Kind     `json:"kind"`
	To        mailPartyJSON `json:"to"`
	State     mail.State    `json:"state"`
	Duplicate bool          `json:"duplicate"`
	Answer    *mailItemJSON `json:"answer"`
	TimedOut  bool          `json:"timed_out,omitempty"`
	Warnings  []string      `json:"warnings"`
}

// mailInboxJSON is the output of inbox.
type mailInboxJSON struct {
	Messages []mailItemJSON `json:"messages"`
	More     bool           `json:"more"`
	NextSeq  int64          `json:"next_seq"`
	Warnings []string       `json:"warnings"`
}

// mailTarget is who a send or ask goes to.
type mailTarget struct {
	party mail.Party
	// relation is the target's relation to the caller.
	relation string
	// up is whether the target is an ancestor of the caller.
	up bool
}

// remoteParent is the target of the workspace on another machine that granted
// the caller's tree: its parent when the tree's root is the caller's own, else an ancestor.
func remoteParent(p *envscope.Parent, relation string) mailTarget {
	return mailTarget{party: mail.Party{Kind: mail.PartyAgent, Workspace: p.Workspace, Environment: p.Environment}, relation: relation, up: true}
}

// mailBody is the text and data of a message, as the flags gave them.
type mailBody struct {
	text string
	data jsontext.Value
}

// mailInputOptions are the flags and argument that carry a message's text.
type mailInputOptions struct {
	file string
	data string
	text string
	// hasText is whether the TEXT argument was given at all.
	hasText bool
}

// mailActor is the caller, checked against WS_AGENT_WORKSPACE, with its tree.
// The check catches a stale or wrong shell; it is not authentication, since a
// shell can unset the variable (design §4.5 "Open question").
func (a *App) mailActor() (mailActor, error) {
	caller, err := a.caller()
	if err != nil {
		return mailActor{}, err
	}
	for _, kv := range a.environ {
		if v, ok := strings.CutPrefix(kv, agentWorkspaceEnv+"="); ok && v != caller {
			return mailActor{}, newError(codeCallerMismatch, fmt.Errorf("%s names another workspace than the working directory's: this shell is not %s's; cd back into your own workspace", agentWorkspaceEnv, v))
		}
	}
	list, err := a.workspaces.List()
	if err != nil {
		return mailActor{}, fmt.Errorf("listing workspaces: %w", err)
	}
	return mailActor{id: caller, root: machine.Root(list, caller), list: list}, nil
}

func (m *mailActor) party() mail.Party {
	return mail.Party{Kind: mail.PartyAgent, Workspace: m.id}
}

// relationOf is workspace id's relation to the actor: parent, ancestor,
// child (any descendant), or "" for anything else.
func (m *mailActor) relationOf(id string) string {
	ancestors := machine.Ancestors(m.list, m.id)
	switch i := slices.Index(ancestors, id); {
	case i == 0:
		return relationParent
	case i > 0:
		return relationAncestor
	}
	if descendants(m.list, m.id)[id] {
		return relationChild
	}
	return ""
}

// partyJSON is p with its relation to the actor.
func (m *mailActor) partyJSON(p *mail.Party) mailPartyJSON {
	out := mailPartyJSON{Kind: p.Kind, Workspace: p.Workspace, Environment: p.Environment}
	if p.Kind == mail.PartyAgent && p.Environment == "" {
		out.Relation = m.relationOf(p.Workspace)
	}
	return out
}

// resolveTarget is who arg names: parent, or an ancestor or descendant of the
// actor, here or on an environment of the ledger (design §4.5). Anything else
// is not_in_tree.
func (a *App) resolveTarget(ctx context.Context, m *mailActor, arg string) (mailTarget, error) {
	ancestors := machine.Ancestors(m.list, m.id)
	granter := a.scopeParent(m)
	if arg == relationParent && len(ancestors) == 0 && granter != nil {
		return remoteParent(granter, relationParent), nil
	}
	if arg == relationParent {
		if len(ancestors) == 0 {
			return mailTarget{}, newError(codeNoParent, fmt.Errorf("%s has no parent: nothing started it", m.id))
		}
		arg = ancestors[0]
	}
	if ws, err := a.workspaces.Find(arg); err == nil {
		arg = ws.ID
	}
	switch rel := m.relationOf(arg); rel {
	case relationParent, relationAncestor:
		return mailTarget{party: mail.Party{Kind: mail.PartyAgent, Workspace: arg}, relation: rel, up: true}, nil
	case relationChild:
		return mailTarget{party: mail.Party{Kind: mail.PartyAgent, Workspace: arg}, relation: rel}, nil
	}
	if granter != nil && arg == granter.Workspace {
		return remoteParent(granter, relationAncestor), nil
	}
	live, _ := a.listRemoteChildren(ctx, m.id, descendantIDs(m.list, m.id))
	if rc, ok := remoteByID(live, arg); ok {
		return mailTarget{party: mail.Party{Kind: mail.PartyAgent, Workspace: arg, Environment: rc.env}, relation: relationChild}, nil
	}
	return mailTarget{}, newError(codeNotInTree, fmt.Errorf("%s is not your parent, an ancestor or a descendant of %s; only those can be messaged", arg, m.id))
}

// readMailBody reads the text and data a verb was given. A body is required
// unless needText is false.
func (a *App) readMailBody(in *mailInputOptions, needText bool) (mailBody, error) {
	if in.file == "-" && in.data == "-" {
		return mailBody{}, usageErrorf("--file - and --data - can't both read stdin")
	}
	if in.file != "" && in.hasText {
		return mailBody{}, usageErrorf("give the text as an argument or with --file, not both")
	}
	var out mailBody
	switch {
	case in.file != "":
		raw, err := a.readLimited(in.file, mail.MaxBodyBytes)
		if err != nil {
			return mailBody{}, usageErrorf("reading --file: %v", err)
		}
		if len(raw) > mail.MaxBodyBytes {
			return mailBody{}, newError(codeMessageTooLarge, fmt.Errorf("the body is over %d bytes: %w", mail.MaxBodyBytes, mail.ErrTooLarge))
		}
		out.text = string(raw)
	case in.hasText:
		out.text = in.text
	}
	if needText && strings.TrimSpace(out.text) == "" {
		return mailBody{}, usageErrorf("give the message text as an argument, with --file PATH, or with --file - (stdin)")
	}
	if in.data != "" {
		raw, err := a.readLimited(in.data, mail.MaxDataBytes)
		if err != nil {
			return mailBody{}, usageErrorf("reading --data: %v", err)
		}
		if len(raw) > mail.MaxDataBytes {
			return mailBody{}, newError(codeMessageTooLarge, fmt.Errorf("the data is over %d bytes: %w", mail.MaxDataBytes, mail.ErrTooLarge))
		}
		out.data = raw
	}
	return out, nil
}

// readLimited reads source (- is stdin) up to limit+1 bytes, so the store can
// refuse what is over the limit without ws reading all of it.
func (a *App) readLimited(source string, limit int) ([]byte, error) {
	src := a.stdin
	if source != "-" {
		f, err := os.Open(source)
		if err != nil {
			return nil, fmt.Errorf("opening %s: %w", source, err)
		}
		defer func() { _ = f.Close() }()
		src = f
	}
	raw, err := io.ReadAll(io.LimitReader(src, int64(limit)+1))
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", source, err)
	}
	return raw, nil
}

// mailError gives a store error its code (design §8.1).
func mailError(err error) error {
	switch {
	case errors.Is(err, mail.ErrTooLarge):
		return newError(codeMessageTooLarge, err)
	case errors.Is(err, mail.ErrUsage):
		return newError(codeUsage, err)
	case errors.Is(err, mail.ErrRateLimited):
		ce := newError(codeRateLimited, err)
		if rl, ok := errors.AsType[*mail.RateLimitError](err); ok {
			ce.details = map[string]any{"retry_after_s": int(math.Ceil(rl.RetryAfter.Seconds()))}
		}
		return ce
	case errors.Is(err, mail.ErrTooManyOpen):
		return newError(codeTooManyOpen, err)
	case errors.Is(err, mail.ErrFull):
		return newError(codeMailboxFull, err)
	case errors.Is(err, mail.ErrNoMessage):
		return newError(codeNoMessage, err)
	case errors.Is(err, mail.ErrAlreadyAnswered):
		return newError(codeAlreadyAnswered, err)
	}
	return err
}

// append stores m, and prints what the store made of it. A repeated
// idempotency key is the stored message, with duplicate true.
func (a *App) appendMail(ctx context.Context, m *mailActor, msg *mail.Message) (stored mail.Entry, duplicate bool, err error) {
	got, err := a.mail.Append(ctx, m.root, *msg)
	if errors.Is(err, mail.ErrDuplicate) {
		duplicate = true
	} else if err != nil {
		return mail.Entry{}, false, mailError(err)
	}
	entry, err := a.mailEntry(ctx, m.root, got.ID)
	if err != nil {
		return mail.Entry{}, false, err
	}
	if toOtherEnvironment(&entry) {
		a.flushRemoteMail(ctx, m, &entry)
		if entry, err = a.mailEntry(ctx, m.root, got.ID); err != nil {
			return mail.Entry{}, false, err
		}
	} else if !duplicate && entry.To.Kind == mail.PartyAgent && a.nudgeDelivery != nil {
		a.nudgeDelivery(ctx, entry.To.Workspace) // stored first: the daemon reads the log
	}
	return entry, duplicate, nil
}

// mailEntry is the message id with its state, or no_message.
func (a *App) mailEntry(ctx context.Context, root, id string) (mail.Entry, error) {
	entries, err := a.mail.Query(ctx, root, mail.Query{ID: id, Limit: 1})
	if err != nil {
		return mail.Entry{}, fmt.Errorf("reading the mailbox: %w", err)
	}
	if len(entries) == 0 {
		return mail.Entry{}, newError(codeNoMessage, fmt.Errorf("no message %s: %w", id, mail.ErrNoMessage))
	}
	return entries[0], nil
}

// sentJSON is the output of a send, ask or reply that stored e.
func (a *App) sentJSON(m *mailActor, e *mail.Entry, duplicate bool) mailSentJSON {
	return mailSentJSON{
		ID: e.ID, Seq: e.Seq, Thread: e.Thread, Kind: e.Kind, To: m.partyJSON(&e.To),
		State: e.State, Duplicate: duplicate, Warnings: a.warnings(),
	}
}

// itemJSON is e as an inbox item.
func (m *mailActor) itemJSON(e *mail.Entry) mailItemJSON {
	item := mailItemJSON{
		ID: e.ID, Seq: e.Seq, Thread: e.Thread, Kind: e.Kind, From: m.partyJSON(&e.From), To: m.partyJSON(&e.To),
		Subject: e.Subject, Body: e.Body, Options: e.Options, Decision: e.Decision, State: e.State,
		CreatedAt: e.CreatedAt, ExpiresAt: e.ExpiresAt,
	}
	if e.ReplyTo != "" {
		item.ReplyTo = &e.ReplyTo
	}
	if len(e.Data) > 0 {
		item.Data = e.Data
	}
	if item.Options == nil {
		item.Options = []string{}
	}
	return item
}

// markPulled writes the receipts of a pull read: delivered, and read unless
// markRead is false, for each entry addressed to the actor. It updates the
// entries' state to match.
func (a *App) markPulled(ctx context.Context, m *mailActor, entries []mail.Entry, markRead bool) error {
	for i := range entries {
		e := &entries[i]
		if e.To.Workspace != m.id || e.To.Kind != mail.PartyAgent || e.To.Environment != "" {
			continue
		}
		if e.State == mail.StateQueued || e.State == mail.StateWritten {
			if err := a.mail.Receipt(ctx, m.root, mail.Receipt{ID: e.ID, State: mail.StateDelivered, By: "ws machine"}); err != nil {
				return fmt.Errorf("recording that %s was delivered: %w", e.ID, mailError(err))
			}
			e.State = mail.StateDelivered
		}
		if markRead && (e.State == mail.StateDelivered || e.State == mail.StateHeld) {
			if err := a.mail.Receipt(ctx, m.root, mail.Receipt{ID: e.ID, State: mail.StateRead, By: "ws machine"}); err != nil {
				return fmt.Errorf("recording that %s was read: %w", e.ID, mailError(err))
			}
			e.State = mail.StateRead
		}
	}
	return nil
}

// ---- send ----

type mailSendOptions struct {
	mailInputOptions
	kind           string
	subject        string
	replyTo        string
	idempotencyKey string
}

func (a *App) newMachineSendCmd() *cobra.Command {
	var opts mailSendOptions
	cmd := &cobra.Command{
		Use:   "send <parent|WORKSPACE> [--kind instruction|note|cancel|answer] [--subject S] [--file PATH | --file - | TEXT] [--data PATH|-] [--reply-to ID] [--idempotency-key K]",
		Short: "Send a message to your parent or a descendant",
		Args:  mailTargetArgs(&opts.mailInputOptions),
		RunE: runE(a.withConfig(func(cmd *cobra.Command, args []string) error {
			return a.runMachineSend(cmd.Context(), args[0], &opts)
		})),
	}
	f := cmd.Flags()
	f.StringVar(&opts.kind, "kind", "", "instruction, note, cancel or answer; default: instruction to a descendant, note to an ancestor")
	f.StringVar(&opts.subject, "subject", "", "a one-line subject, up to 200 characters")
	f.StringVar(&opts.file, "file", "", "read the text from this file, or from stdin with -")
	f.StringVar(&opts.data, "data", "", "JSON to attach (up to 64 KiB): a file, or - for stdin")
	f.StringVar(&opts.replyTo, "reply-to", "", "the id of the message this one answers or follows; needed for --kind answer")
	f.StringVar(&opts.idempotencyKey, "idempotency-key", "", "a retry with the same key stores nothing and prints the first message with duplicate true")
	return cmd
}

// mailTargetArgs is a target and, optionally, the message text.
func mailTargetArgs(in *mailInputOptions) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if len(args) < 1 || len(args) > 2 {
			return usageErrorf("%s takes a target (parent or a workspace id) and the text, or --file; got %d arguments", commandName(cmd), len(args))
		}
		in.hasText = len(args) == 2
		if in.hasText {
			in.text = args[1]
		}
		return nil
	}
}

func (a *App) runMachineSend(ctx context.Context, targetArg string, opts *mailSendOptions) error {
	m, err := a.mailActor()
	if err != nil {
		return err
	}
	target, err := a.resolveTarget(ctx, &m, targetArg)
	if err != nil {
		return err
	}
	kind, err := sendKind(opts.kind, target.up)
	if err != nil {
		return err
	}
	if kind == mail.KindAnswer && opts.replyTo == "" {
		return usageErrorf("--kind answer needs --reply-to; prefer ws machine reply")
	}
	body, err := a.readMailBody(&opts.mailInputOptions, true)
	if err != nil {
		return err
	}
	msg := mail.Message{
		Kind: kind, From: m.party(), To: target.party, Subject: opts.subject, Body: body.text, Data: body.data,
		IdempotencyKey: opts.idempotencyKey,
	}
	if opts.replyTo != "" {
		if err = a.linkReply(ctx, &m, &msg, opts.replyTo); err != nil {
			return err
		}
	}
	entry, dup, err := a.appendMail(ctx, &m, &msg)
	if err != nil {
		return err
	}
	return a.writeJSON(a.sentJSON(&m, &entry, dup))
}

// approveChild hands the parent's decision on approval request q to the child's
// session, which answers claude with it (design §6.2, decision 3). The decision
// is already stored; a failure here is a warning, since a request that timed
// out was denied by the child already.
func (a *App) approveChild(ctx context.Context, q *mail.Entry, d *mail.Decision) string {
	var data struct {
		RequestID string `json:"request_id"`
	}
	if q.From.Kind != mail.PartyAgent || q.From.Environment != "" || json.Unmarshal(q.Data, &data) != nil || data.RequestID == "" {
		return ""
	}
	client, err := a.dialDaemon(ctx)
	if err == nil {
		err = client.ApproveRunner(ctx, q.From.Workspace, session.Decision{
			RequestID: data.RequestID, Allow: d.Allow, Message: d.Message, By: "parent:" + q.To.Workspace,
		})
	}
	if err == nil {
		return ""
	}
	if remote, ok := errors.AsType[*daemon.RemoteError](err); ok && (remote.Code == "no_approval" || remote.Code == "session_not_running") {
		return q.From.Workspace + " is no longer waiting on this request (it timed out and was denied, or the session ended); the decision is stored"
	}
	return fmt.Sprintf("the decision is stored but %s could not be told: %v", q.From.Workspace, err)
}

// linkReply makes msg follow message replyTo: it joins the thread, and an
// answer must be to an open question addressed to the sender.
func (a *App) linkReply(ctx context.Context, m *mailActor, msg *mail.Message, replyTo string) error {
	prior, err := a.mailEntryFor(ctx, m, replyTo)
	if err != nil {
		return err
	}
	msg.ReplyTo, msg.Thread = prior.ID, prior.Thread
	if msg.Kind != mail.KindAnswer {
		return nil
	}
	if err = checkAnswerable(m, &prior, a.now()); err != nil {
		return err
	}
	if prior.Kind != mail.KindQuestion {
		return newError(codeNotAQuestion, fmt.Errorf("%s is a %s, not a question; only a question takes an answer", prior.ID, prior.Kind))
	}
	if msg.To != prior.From {
		return newError(codeWrongDirection, fmt.Errorf("%s was asked by %s; an answer goes back to the asker (use reply)", prior.ID, prior.From.Workspace))
	}
	return nil
}

// sendKind is the kind send makes for the --kind flag and direction.
func sendKind(flag string, up bool) (mail.Kind, error) {
	kind := mail.Kind(flag)
	if flag == "" {
		kind = mail.KindInstruction
		if up {
			kind = mail.KindNote
		}
	}
	if !slices.Contains([]mail.Kind{mail.KindInstruction, mail.KindNote, mail.KindCancel, mail.KindAnswer}, kind) {
		return "", usageErrorf("--kind %q: send makes instruction, note, cancel or answer; use ask for a question and reply for an answer or a decision", flag)
	}
	if up && (kind == mail.KindInstruction || kind == mail.KindCancel) {
		return "", newError(codeWrongDirection, fmt.Errorf("a %s goes down to a descendant, not up to an ancestor; send a note or ask a question instead", kind))
	}
	return kind, nil
}

// mailEntryFor is message id when the actor sent it or it was sent to the
// actor; any other message is no_message, so ids of other mail aren't probed.
func (a *App) mailEntryFor(ctx context.Context, m *mailActor, id string) (mail.Entry, error) {
	e, err := a.mailEntry(ctx, m.root, id)
	if err != nil {
		return mail.Entry{}, err
	}
	if !involves(&e, m.id) {
		return mail.Entry{}, newError(codeNoMessage, fmt.Errorf("no message %s: %w", id, mail.ErrNoMessage))
	}
	return e, nil
}

// involves is whether the agent id is the sender or the recipient of e.
func involves(e *mail.Entry, id string) bool {
	return (e.From.Kind == mail.PartyAgent && e.From.Workspace == id) || (e.To.Kind == mail.PartyAgent && e.To.Workspace == id)
}

// checkAnswerable refuses an answer to a message that isn't addressed to the
// actor (no_message), is answered (already_answered) or is closed
// (not_a_question).
func checkAnswerable(m *mailActor, q *mail.Entry, now time.Time) error {
	if q.To.Kind != mail.PartyAgent || q.To.Workspace != m.id {
		return newError(codeNoMessage, fmt.Errorf("no message %s addressed to you: %w", q.ID, mail.ErrNoMessage))
	}
	if q.State == mail.StateAnswered || q.Answer != "" {
		return newError(codeAlreadyAnswered, fmt.Errorf("%s is already answered: %w", q.ID, mail.ErrAlreadyAnswered))
	}
	if q.State == mail.StateExpired || q.State == mail.StateCancelled || (q.ExpiresAt != nil && !q.ExpiresAt.After(now)) {
		return newError(codeNotAQuestion, fmt.Errorf("%s is %s: it no longer takes an answer", q.ID, closedWord(q)))
	}
	return nil
}

func closedWord(q *mail.Entry) string {
	if q.State == mail.StateCancelled {
		return "cancelled"
	}
	return "expired"
}

// ---- ask ----

type mailAskOptions struct {
	mailInputOptions
	subject        string
	options        []string
	expires        time.Duration
	wait           time.Duration
	idempotencyKey string
}

func (a *App) newMachineAskCmd() *cobra.Command {
	var opts mailAskOptions
	cmd := &cobra.Command{
		Use:   "ask <parent|WORKSPACE> [--subject S] [--option O]... [--expires DUR] [--wait DUR] [--file PATH | --file - | TEXT] [--data PATH|-]",
		Short: "Ask your parent or a descendant a question",
		Args:  mailTargetArgs(&opts.mailInputOptions),
		RunE: runE(a.withConfig(func(cmd *cobra.Command, args []string) error {
			return a.runMachineAsk(cmd.Context(), args[0], &opts)
		})),
	}
	f := cmd.Flags()
	f.StringVar(&opts.subject, "subject", "", "a one-line subject, up to 200 characters")
	f.StringArrayVar(&opts.options, "option", nil, "an answer you expect; repeatable, up to 10 of up to 100 characters; free text is still accepted")
	f.DurationVar(&opts.expires, "expires", 0, "the question expires after this long and no longer counts as open; default: never")
	f.DurationVar(&opts.wait, "wait", 0, "block until an answer arrives or this long passes (at most 9m30s); default: return at once")
	f.StringVar(&opts.file, "file", "", "read the text from this file, or from stdin with -")
	f.StringVar(&opts.data, "data", "", "JSON to attach (up to 64 KiB): a file, or - for stdin")
	f.StringVar(&opts.idempotencyKey, "idempotency-key", "", "a retry with the same key stores nothing and prints the first question with duplicate true")
	return cmd
}

func (a *App) runMachineAsk(ctx context.Context, targetArg string, opts *mailAskOptions) error {
	if opts.wait < 0 || opts.wait > mail.MaxAskWait {
		return usageErrorf("--wait must be from 0 to %s, got %s", mail.MaxAskWait, opts.wait)
	}
	if opts.expires < 0 {
		return usageErrorf("--expires must not be negative, got %s", opts.expires)
	}
	m, err := a.mailActor()
	if err != nil {
		return err
	}
	target, err := a.resolveTarget(ctx, &m, targetArg)
	if err != nil {
		return err
	}
	body, err := a.readMailBody(&opts.mailInputOptions, true)
	if err != nil {
		return err
	}
	msg := mail.Message{
		Kind: mail.KindQuestion, From: m.party(), To: target.party, Subject: opts.subject, Body: body.text, Data: body.data,
		Options: opts.options, IdempotencyKey: opts.idempotencyKey,
	}
	if opts.expires > 0 {
		exp := a.now().UTC().Add(opts.expires)
		msg.ExpiresAt = &exp
	}
	entry, dup, err := a.appendMail(ctx, &m, &msg)
	if err != nil {
		return err
	}
	out := a.sentJSON(&m, &entry, dup)
	if opts.wait > 0 {
		if err = a.finishAsk(ctx, &m, &out, opts.wait); err != nil {
			return err
		}
	}
	return a.writeJSON(out)
}

// finishAsk waits for the answer to the question out describes, and puts it,
// or the timeout, and the question's new state in out.
func (a *App) finishAsk(ctx context.Context, m *mailActor, out *mailSentJSON, wait time.Duration) error {
	answer, err := a.waitAnswer(ctx, m, out.ID, wait)
	if err != nil {
		return err
	}
	if answer == nil {
		out.TimedOut = true
	} else {
		item := m.itemJSON(answer)
		out.Answer = &item
	}
	if cur, err := a.mailEntry(ctx, m.root, out.ID); err == nil {
		out.State = cur.State
	}
	return nil
}

// waitAnswer polls the mailbox every a.mailPoll until the question id has an
// answer, which it marks delivered and read and returns, or wait passes
// (nil). A canceled ctx is an error.
func (a *App) waitAnswer(ctx context.Context, m *mailActor, id string, wait time.Duration) (*mail.Entry, error) {
	waitCtx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	for {
		q, err := a.mailEntry(ctx, m.root, id)
		if err != nil {
			return nil, err
		}
		if q.Answer != "" {
			return a.pullAnswer(ctx, m, q.Answer)
		}
		if err = ctx.Err(); err != nil {
			return nil, fmt.Errorf("waiting for an answer: %w", err)
		}
		if waitCtx.Err() != nil {
			return nil, nil //nolint:nilnil // nil is the timeout.
		}
		a.pause(waitCtx, a.mailInterval())
	}
}

// pullAnswer reads answer id and marks it delivered and read.
func (a *App) pullAnswer(ctx context.Context, m *mailActor, id string) (*mail.Entry, error) {
	ans, err := a.mailEntry(ctx, m.root, id)
	if err != nil {
		return nil, err
	}
	one := []mail.Entry{ans}
	if err = a.markPulled(ctx, m, one, true); err != nil {
		return nil, err
	}
	return &one[0], nil
}

// ---- reply ----

type mailReplyOptions struct {
	mailInputOptions
	allow          bool
	deny           bool
	idempotencyKey string
}

func (a *App) newMachineReplyCmd() *cobra.Command {
	var opts mailReplyOptions
	cmd := &cobra.Command{
		Use:   "reply <MESSAGE-ID> [--file PATH | --file - | TEXT] [--data PATH|-] [--allow | --deny] [--idempotency-key K]",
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
			return a.runMachineReply(cmd.Context(), args[0], &opts)
		})),
	}
	f := cmd.Flags()
	f.StringVar(&opts.file, "file", "", "read the text from this file, or from stdin with -")
	f.StringVar(&opts.data, "data", "", "JSON to attach (up to 64 KiB): a file, or - for stdin")
	f.BoolVar(&opts.allow, "allow", false, "allow the approval request; only for an approval request")
	f.BoolVar(&opts.deny, "deny", false, "deny the approval request; only for an approval request")
	f.StringVar(&opts.idempotencyKey, "idempotency-key", "", "a retry with the same key stores nothing and prints the first reply with duplicate true")
	return cmd
}

func (a *App) runMachineReply(ctx context.Context, id string, opts *mailReplyOptions) error {
	if opts.allow && opts.deny {
		return usageErrorf("--allow and --deny can't both be given")
	}
	m, err := a.mailActor()
	if err != nil {
		return err
	}
	if opts.idempotencyKey != "" {
		prior, ok, perr := a.priorReply(ctx, &m, opts.idempotencyKey)
		if perr != nil {
			return perr
		}
		if ok {
			return a.writeJSON(a.sentJSON(&m, &prior, true))
		}
	}
	q, err := a.mailEntry(ctx, m.root, id)
	if err != nil {
		return err
	}
	if q.To.Kind != mail.PartyAgent || q.To.Workspace != m.id {
		return newError(codeNoMessage, fmt.Errorf("no message %s addressed to you: %w", id, mail.ErrNoMessage))
	}
	msg, err := a.replyMessage(&m, &q, opts)
	if err != nil {
		return err
	}
	entry, dup, err := a.appendMail(ctx, &m, &msg)
	if err != nil {
		return err
	}
	out := a.sentJSON(&m, &entry, dup)
	if msg.Kind == mail.KindDecision && !dup {
		if warning := a.approveChild(ctx, &q, msg.Decision); warning != "" {
			out.Warnings = append(out.Warnings, warning)
		}
	}
	return a.writeJSON(out)
}

// replyMessage is the answer or decision to q, checked against q's state.
func (a *App) replyMessage(m *mailActor, q *mail.Entry, opts *mailReplyOptions) (mail.Message, error) {
	var kind mail.Kind
	switch q.Kind {
	case mail.KindQuestion:
		kind = mail.KindAnswer
	case mail.KindApprovalRequest:
		kind = mail.KindDecision
	default:
		return mail.Message{}, newError(codeNotAQuestion, fmt.Errorf("%s is a %s, not a question or an approval request", q.ID, q.Kind))
	}
	if kind == mail.KindAnswer && (opts.allow || opts.deny) {
		return mail.Message{}, newError(codeNotAQuestion, fmt.Errorf("%s is a question: --allow and --deny are for an approval request; answer with text", q.ID))
	}
	if kind == mail.KindDecision && !opts.allow && !opts.deny {
		return mail.Message{}, usageErrorf("%s is an approval request: give --allow or --deny", q.ID)
	}
	if err := checkAnswerable(m, q, a.now()); err != nil {
		return mail.Message{}, err
	}
	body, err := a.readMailBody(&opts.mailInputOptions, kind == mail.KindAnswer)
	if err != nil {
		return mail.Message{}, err
	}
	msg := mail.Message{
		Kind: kind, From: m.party(), To: q.From, ReplyTo: q.ID, Thread: q.Thread, Body: body.text, Data: body.data,
		IdempotencyKey: opts.idempotencyKey,
	}
	if kind == mail.KindDecision {
		msg.Decision = &mail.Decision{RequestID: q.ID, Allow: opts.allow, Message: strings.TrimSpace(body.text)}
	}
	return msg, nil
}

// priorReply is the actor's earlier message with idempotency key, if any.
func (a *App) priorReply(ctx context.Context, m *mailActor, key string) (mail.Entry, bool, error) {
	entries, err := a.mail.Query(ctx, m.root, mail.Query{From: m.id, Limit: 1000})
	if err != nil {
		return mail.Entry{}, false, fmt.Errorf("reading the mailbox: %w", err)
	}
	for i := range entries {
		if entries[i].IdempotencyKey == key {
			return entries[i], true, nil
		}
	}
	return mail.Entry{}, false, nil
}

// ---- inbox ----

type mailInboxOptions struct {
	from       string
	child      string
	kinds      []string
	open       bool
	all        bool
	id         string
	thread     string
	sinceSeq   int64
	limit      int
	wait       time.Duration
	noMarkRead bool
}

func (a *App) newMachineInboxCmd() *cobra.Command {
	var opts mailInboxOptions
	cmd := &cobra.Command{
		Use:   "inbox [--from WORKSPACE] [--child WORKSPACE] [--kind K]... [--open] [--all] [--id ID] [--thread ID] [--since-seq N] [--limit N] [--wait DUR] [--no-mark-read]",
		Short: "Read the messages sent to you",
		Args:  noArgs,
		RunE: runE(a.withConfig(func(cmd *cobra.Command, _ []string) error {
			return a.runMachineInbox(cmd.Context(), &opts)
		})),
	}
	f := cmd.Flags()
	f.StringVar(&opts.from, "from", "", "only messages from this workspace")
	f.StringVar(&opts.child, "child", "", "list this descendant's mail, to and from it, instead of yours; marks nothing read")
	f.StringArrayVar(&opts.kinds, "kind", nil, "only messages of this kind; repeatable")
	f.BoolVar(&opts.open, "open", false, "only the questions and approval requests to you that are still open")
	f.BoolVar(&opts.all, "all", false, "every message to or from you, read or not")
	f.StringVar(&opts.id, "id", "", "only this message")
	f.StringVar(&opts.thread, "thread", "", "only this thread")
	f.Int64Var(&opts.sinceSeq, "since-seq", 0, "only messages with a greater seq, as next_seq of an earlier call")
	f.IntVar(&opts.limit, "limit", 0, "at most this many messages, up to 1000; default 200")
	f.DurationVar(&opts.wait, "wait", 0, "block until at least one message arrives or this long passes (at most 60m); default: return at once")
	f.BoolVar(&opts.noMarkRead, "no-mark-read", false, "leave what you list unread (it is still delivered)")
	return cmd
}

// check validates the flags of opts.
func (o *mailInboxOptions) check() ([]mail.Kind, error) {
	switch {
	case o.limit < 0:
		return nil, usageErrorf("--limit must not be negative, got %d", o.limit)
	case o.sinceSeq < 0:
		return nil, usageErrorf("--since-seq must not be negative, got %d", o.sinceSeq)
	case o.wait < 0 || o.wait > mail.MaxInboxWait:
		return nil, usageErrorf("--wait must be from 0 to %s, got %s", mail.MaxInboxWait, o.wait)
	}
	kinds := make([]mail.Kind, 0, len(o.kinds))
	for _, k := range o.kinds {
		if !mail.Kind(k).Valid() {
			return nil, usageErrorf("--kind %q is not a kind of message", k)
		}
		kinds = append(kinds, mail.Kind(k))
	}
	return kinds, nil
}

func (a *App) runMachineInbox(ctx context.Context, opts *mailInboxOptions) error {
	kinds, err := opts.check()
	if err != nil {
		return err
	}
	m, err := a.mailActor()
	if err != nil {
		return err
	}
	subject := m.id
	if opts.child != "" {
		subject = opts.child
		if !descendants(m.list, m.id)[subject] {
			return newError(codeNotInTree, fmt.Errorf("%s is not a descendant of %s; only a descendant's mail can be read", subject, m.id))
		}
	}
	waitCtx, cancel := context.WithTimeout(ctx, opts.wait)
	defer cancel()
	for {
		entries, more, err := a.selectInbox(ctx, &m, subject, opts, kinds)
		if err != nil {
			return err
		}
		if len(entries) > 0 || opts.wait <= 0 || waitCtx.Err() != nil {
			if opts.child == "" {
				if err = a.markPulled(ctx, &m, entries, !opts.noMarkRead); err != nil {
					return err
				}
			}
			return a.writeJSON(a.inboxJSON(&m, entries, more, opts.sinceSeq))
		}
		if err = ctx.Err(); err != nil {
			return fmt.Errorf("waiting for a message: %w", err)
		}
		a.pause(waitCtx, a.mailInterval())
	}
}

// selectInbox is the entries opts selects for subject, oldest first, and
// whether more were left out by --limit.
func (a *App) selectInbox(ctx context.Context, m *mailActor, subject string, opts *mailInboxOptions, kinds []mail.Kind) (entries []mail.Entry, more bool, err error) {
	merged, err := a.gatherInbox(ctx, m, subject, opts, kinds)
	if err != nil {
		return nil, false, err
	}
	now := a.now()
	unreadOnly := !opts.all && opts.child == "" && !opts.open && opts.id == "" && opts.thread == ""
	for i := range merged {
		if inboxWants(&merged[i], opts, unreadOnly, now) {
			entries = append(entries, merged[i])
		}
	}
	limit := opts.limit
	if limit == 0 {
		limit = 200
	}
	limit = min(limit, 1000)
	if len(entries) > limit {
		entries, more = entries[:limit], true
	}
	return entries, more, nil
}

// gatherInbox is every message to subject, and with --all or --child the ones
// it sent too, that match the flags the store can filter, oldest first.
func (a *App) gatherInbox(ctx context.Context, m *mailActor, subject string, opts *mailInboxOptions, kinds []mail.Kind) ([]mail.Entry, error) {
	base := mail.Query{Kinds: kinds, Thread: opts.thread, ID: opts.id, AfterSeq: opts.sinceSeq}
	toQ, fromQ := base, base
	toQ.To, toQ.From = subject, opts.from
	fromQ.From = subject
	queries := []mail.Query{toQ}
	if (opts.all || opts.child != "") && !opts.open && (opts.from == "" || opts.from == subject) {
		queries = append(queries, fromQ)
	}
	var merged []mail.Entry
	for i := range queries {
		got, err := a.queryAll(ctx, m.root, &queries[i])
		if err != nil {
			return nil, err
		}
		merged = append(merged, got...)
	}
	slices.SortFunc(merged, func(x, y mail.Entry) int { return cmp.Compare(x.Seq, y.Seq) })
	return slices.CompactFunc(merged, func(x, y mail.Entry) bool { return x.ID == y.ID }), nil
}

// queryAll is every match of q: the store returns at most 1000 of the oldest,
// so it asks again after the last one it got.
func (a *App) queryAll(ctx context.Context, root string, query *mail.Query) ([]mail.Entry, error) {
	const page = 1000
	q := *query
	q.Limit = page
	var all []mail.Entry
	for {
		got, err := a.mail.Query(ctx, root, q)
		if err != nil {
			return nil, fmt.Errorf("reading the mailbox: %w", err)
		}
		all = append(all, got...)
		if len(got) < page {
			return all, nil
		}
		q.AfterSeq = got[len(got)-1].Seq
	}
}

// inboxWants is whether e passes the open and unread filters.
func inboxWants(e *mail.Entry, opts *mailInboxOptions, unreadOnly bool, now time.Time) bool {
	if opts.open {
		isAsk := e.Kind == mail.KindQuestion || e.Kind == mail.KindApprovalRequest
		return isAsk && !isClosed(e, now)
	}
	if unreadOnly {
		return e.State == mail.StateQueued || e.State == mail.StateWritten || e.State == mail.StateDelivered || e.State == mail.StateHeld
	}
	return true
}

// inboxJSON is the output of inbox for entries.
func (a *App) inboxJSON(m *mailActor, entries []mail.Entry, more bool, sinceSeq int64) mailInboxJSON {
	items := make([]mailItemJSON, 0, len(entries))
	next := sinceSeq
	for i := range entries {
		items = append(items, m.itemJSON(&entries[i]))
		next = max(next, entries[i].Seq)
	}
	return mailInboxJSON{Messages: items, More: more, NextSeq: next, Warnings: a.warnings()}
}
