package cli

import (
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/bobcob7/workspaces/internal/daemon"
	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
	"github.com/bobcob7/workspaces/internal/session"
)

// agentWorkspaceEnv is the variable the daemon sets in a headless child's
// environment, naming its workspace (design §4.5).
const agentWorkspaceEnv = "WS_AGENT_WORKSPACE"

// defaultInboxLimit is how many messages inbox lists without --limit.
const defaultInboxLimit = 200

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

func partyJSON(p *mailapi.Party) mailPartyJSON {
	return mailPartyJSON{Kind: p.Kind, Workspace: p.Workspace, Environment: p.Environment, Relation: p.Relation}
}

// itemJSON is the daemon's entry e as an inbox item.
func itemJSON(e *mailapi.Entry) mailItemJSON {
	item := mailItemJSON{
		ID: e.ID, Seq: e.Seq, Thread: e.Thread, ReplyTo: e.ReplyTo, Kind: e.Kind, From: partyJSON(&e.From), To: partyJSON(&e.To),
		Subject: e.Subject, Body: e.Body, Options: nonNil(e.Options), Decision: e.Decision, State: e.State,
		CreatedAt: e.CreatedAt, ExpiresAt: e.ExpiresAt,
	}
	if len(e.Data) > 0 {
		item.Data = json.RawMessage(e.Data)
	}
	return item
}

// sentJSON is the output of a send, ask or reply the daemon answered with s:
// the warnings the daemon gave join this command's own.
func (a *App) sentJSON(s *mailapi.Sent) mailSentJSON {
	return mailSentJSON{
		ID: s.ID, Seq: s.Seq, Thread: s.Thread, Kind: s.Kind, To: partyJSON(&s.To),
		State: s.State, Duplicate: s.Duplicate, Warnings: append(a.warnings(), s.Warnings...),
	}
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
		if !jsontext.Value(raw).IsValid() {
			return mailBody{}, usageErrorf("--data is not valid JSON")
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
	if opts.kind == string(mail.KindAnswer) && opts.replyTo == "" {
		return usageErrorf("--kind answer needs --reply-to; prefer ws machine reply")
	}
	caller, err := a.mailCaller()
	if err != nil {
		return err
	}
	body, err := a.readMailBody(&opts.mailInputOptions, true)
	if err != nil {
		return err
	}
	key, err := keyOr(opts.idempotencyKey)
	if err != nil {
		return newError(codeInternal, err)
	}
	req := mailapi.SendRequest{
		Caller: caller, To: targetArg, Kind: opts.kind, Subject: opts.subject, Body: body.text, Data: body.data,
		ReplyTo: opts.replyTo, IdempotencyKey: key,
	}
	sent, err := callMail(ctx, a, mailCall{key: key}, func(c mailClient) (mailapi.Sent, error) { return c.MailSend(ctx, req) })
	if err != nil {
		return err
	}
	return a.writeJSON(a.sentJSON(&sent))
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
	caller, err := a.mailCaller()
	if err != nil {
		return err
	}
	body, err := a.readMailBody(&opts.mailInputOptions, true)
	if err != nil {
		return err
	}
	key, err := keyOr(opts.idempotencyKey)
	if err != nil {
		return newError(codeInternal, err)
	}
	req := mailapi.AskRequest{
		Caller: caller, To: targetArg, Subject: opts.subject, Body: body.text, Data: body.data, Options: opts.options,
		IdempotencyKey: key,
	}
	if opts.expires > 0 {
		req.ExpiresIn = opts.expires.String()
	}
	sent, err := callMail(ctx, a, mailCall{key: key}, func(c mailClient) (mailapi.Sent, error) { return c.MailAsk(ctx, req) })
	if err != nil {
		return err
	}
	out := a.sentJSON(&sent)
	if opts.wait > 0 {
		if err = a.finishAsk(ctx, caller, &out, opts.wait); err != nil {
			return err
		}
	}
	return a.writeJSON(out)
}

// finishAsk waits for the answer to the question out describes, and puts it,
// or the timeout, and the question's new state in out. A daemon that goes away
// meanwhile is daemon_unavailable naming the question, which stays stored.
func (a *App) finishAsk(ctx context.Context, caller mailapi.Caller, out *mailSentJSON, wait time.Duration) error {
	req := mailapi.WaitRequest{Caller: caller, ID: out.ID, WaitMS: wait.Milliseconds()}
	waited, err := callMail(ctx, a, mailCall{id: out.ID}, func(c mailClient) (mailapi.Waited, error) { return c.MailWait(ctx, req) })
	if err != nil {
		return err
	}
	if waited.Entry == nil {
		out.TimedOut = true
	} else {
		item := itemJSON(waited.Entry)
		out.Answer = &item
	}
	look := mailapi.InboxRequest{Caller: caller, ID: out.ID, All: true}
	cur, err := callMail(ctx, a, mailCall{}, func(c mailClient) (mailapi.Inbox, error) { return c.MailInbox(ctx, look) })
	if err == nil && len(cur.Messages) == 1 {
		out.State = cur.Messages[0].State
	}
	return nil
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
	caller, err := a.mailCaller()
	if err != nil {
		return err
	}
	decide := opts.allow || opts.deny
	body, err := a.readMailBody(&opts.mailInputOptions, !decide)
	if err != nil {
		return err
	}
	key, err := keyOr(opts.idempotencyKey)
	if err != nil {
		return newError(codeInternal, err)
	}
	req := mailapi.ReplyRequest{Caller: caller, ID: id, Body: body.text, Data: body.data, IdempotencyKey: key}
	var asked *mailapi.Entry
	if decide {
		req.Allow = &opts.allow
		asked = a.askedEntry(ctx, caller, id)
	}
	sent, err := callMail(ctx, a, mailCall{key: key}, func(c mailClient) (mailapi.Sent, error) { return c.MailReply(ctx, req) })
	if err != nil {
		return err
	}
	out := a.sentJSON(&sent)
	if sent.Kind == mail.KindDecision && !sent.Duplicate && asked != nil {
		d := session.Decision{Allow: opts.allow, Message: strings.TrimSpace(body.text)}
		if warning := a.approveChild(ctx, asked, &d); warning != "" {
			out.Warnings = append(out.Warnings, warning)
		}
	}
	return a.writeJSON(out)
}

// askedEntry is message id as the caller sees it, or nil when it can't be read:
// the reply that follows reports what is wrong with it.
func (a *App) askedEntry(ctx context.Context, caller mailapi.Caller, id string) *mailapi.Entry {
	req := mailapi.InboxRequest{Caller: caller, ID: id, All: true}
	got, err := callMail(ctx, a, mailCall{}, func(c mailClient) (mailapi.Inbox, error) { return c.MailInbox(ctx, req) })
	if err != nil || len(got.Messages) != 1 {
		return nil
	}
	return &got.Messages[0]
}

// approveChild hands the parent's decision on approval request q to the child's
// session, which answers claude with it (design §6.2, decision 3). The decision
// is already stored; a failure here is a warning, since a request that timed
// out was denied by the child already.
func (a *App) approveChild(ctx context.Context, q *mailapi.Entry, d *session.Decision) string {
	var data struct {
		RequestID string `json:"request_id"`
	}
	if q.Kind != mail.KindApprovalRequest || q.From.Kind != mailapi.KindAgent || q.From.Environment != "" || json.Unmarshal(q.Data, &data) != nil || data.RequestID == "" {
		return ""
	}
	d.RequestID, d.By = data.RequestID, "parent:"+q.To.Workspace
	client, err := a.dialDaemon(ctx)
	if err == nil {
		err = client.ApproveRunner(ctx, q.From.Workspace, *d)
	}
	if err == nil {
		return ""
	}
	if remote, ok := errors.AsType[*daemon.RemoteError](err); ok && (remote.Code == "no_approval" || remote.Code == "session_not_running") {
		return q.From.Workspace + " is no longer waiting on this request (it timed out and was denied, or the session ended); the decision is stored"
	}
	return fmt.Sprintf("the decision is stored but %s could not be told: %v", q.From.Workspace, err)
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
	if _, err := opts.check(); err != nil {
		return err
	}
	caller, err := a.mailCaller()
	if err != nil {
		return err
	}
	limit := opts.limit
	if limit == 0 {
		limit = defaultInboxLimit
	}
	req := mailapi.InboxRequest{
		Caller: caller, From: opts.from, Child: opts.child, Kinds: opts.kinds, Open: opts.open, All: opts.all, ID: opts.id,
		Thread: opts.thread, SinceSeq: opts.sinceSeq, Limit: limit, MarkRead: !opts.noMarkRead, WaitMS: opts.wait.Milliseconds(),
	}
	got, err := callMail(ctx, a, mailCall{}, func(c mailClient) (mailapi.Inbox, error) { return c.MailInbox(ctx, req) })
	if err != nil {
		return err
	}
	return a.writeJSON(a.inboxJSON(&got, opts.sinceSeq))
}

// inboxJSON is the output of inbox for the daemon's answer.
func (a *App) inboxJSON(in *mailapi.Inbox, sinceSeq int64) mailInboxJSON {
	items := make([]mailItemJSON, 0, len(in.Messages))
	next := max(sinceSeq, in.NextSeq)
	for i := range in.Messages {
		items = append(items, itemJSON(&in.Messages[i]))
		next = max(next, in.Messages[i].Seq)
	}
	return mailInboxJSON{Messages: items, More: in.More, NextSeq: next, Warnings: a.warnings()}
}
