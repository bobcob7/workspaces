package cli

import (
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"

	"github.com/bobcob7/workspaces/internal/environment"
	"github.com/bobcob7/workspaces/internal/envproto"
	"github.com/bobcob7/workspaces/internal/envscope"
	"github.com/bobcob7/workspaces/internal/machine"
	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// mailAppend runs mail.append: it appends a message that a workspace on the
// controller sent down to a workspace here. The target must be here, and the
// sender must be the workspace elsewhere that granted the target's tree: that
// is the ancestor this machine knows of beyond its own root (security check 1,
// across machines). The message's own ids are kept, so a retry adds nothing.
func (o *agentOperations) mailAppend(ctx context.Context, a *envproto.MailAppendArgs) (json.RawMessage, error) {
	var msg mail.Message
	if err := jsonv2.Unmarshal(a.Message, &msg); err != nil {
		return nil, mailUsage("the message isn't a mail message")
	}
	if err := checkRemoteEnds(&msg); err != nil {
		return nil, err
	}
	list, err := o.app.workspaces.List()
	if err != nil {
		return nil, fmt.Errorf("listing workspaces: %w", err)
	}
	if !slices.ContainsFunc(list, func(w workspace.Workspace) bool { return w.ID == msg.To.Workspace }) {
		return nil, &envproto.ReplyError{Code: string(codeWorkspaceNotFound), Message: fmt.Sprintf("no workspace %q on this environment", msg.To.Workspace)}
	}
	chain := append([]string{msg.To.Workspace}, machine.Ancestors(list, msg.To.Workspace)...)
	if !slices.Contains(chain, a.Root) {
		return nil, notInTreeReply(msg.To.Workspace, "isn't below the root the message names")
	}
	root := chain[len(chain)-1]
	_, file, err := envscope.Read(o.app.paths.State, root, o.self)
	if err != nil || file == nil || file.Parent == nil || file.Parent.Workspace != msg.From.Workspace {
		return nil, notInTreeReply(msg.To.Workspace, "isn't below "+msg.From.Workspace+": it didn't start this tree")
	}
	msg.From.Environment = file.Parent.Environment
	msg.To.Environment = ""
	if err := checkRemoteMail(ctx, o.app.mail, root, &msg, false); err != nil {
		return nil, err
	}
	return storeMail(ctx, o.app.mail, root, &msg)
}

// checkRemoteEnds refuses a message that is not from one agent workspace to
// another, or whose workspace ids are not plain tokens: an id from another
// environment reaches a model's input in frames and notices.
func checkRemoteEnds(msg *mail.Message) error {
	if msg.From.Kind != mail.PartyAgent || msg.From.Workspace == "" || msg.To.Kind != mail.PartyAgent || msg.To.Workspace == "" {
		return mailUsage("a message between environments goes from one workspace to another")
	}
	if !mail.ValidID(msg.From.Workspace) || !mail.ValidID(msg.To.Workspace) {
		return mailUsage("a workspace id in a message must be 1 to 80 letters, digits, or . _ : -")
	}
	return nil
}

// mailIDPattern is what a message id may be (design C10).
var mailIDPattern = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,80}$`)

// remoteKinds is the kinds a message between environments may be going up or down.
func remoteKinds(up bool) []mail.Kind {
	if up {
		return []mail.Kind{mail.KindNote, mail.KindAnswer, mail.KindQuestion, mail.KindApprovalRequest}
	}
	return []mail.Kind{mail.KindInstruction, mail.KindNote, mail.KindCancel, mail.KindAnswer, mail.KindQuestion, mail.KindDecision}
}

// checkRemoteMail applies to a message from another environment the rules a
// local send goes through: the kind must be one its direction carries, the id
// a plain token, an answer or decision must close an open question or approval
// request that msg.From was asked by msg.To, and the thread comes from the
// message it follows. Fields ws owns are cleared. A message already stored
// (a retry) passes untouched, so Append reports it as a duplicate.
func checkRemoteMail(ctx context.Context, store mailStore, root string, msg *mail.Message, up bool) error {
	if !slices.Contains(remoteKinds(up), msg.Kind) {
		way := "down"
		if up {
			way = "up"
		}
		return mailRefusal(codeWrongDirection, fmt.Errorf("a %q message can't go %s between environments", msg.Kind, way))
	}
	if msg.ID != "" && !mailIDPattern.MatchString(msg.ID) {
		return mailUsage("the message id must be 1 to 80 letters, digits, or . _ : -")
	}
	msg.Seq, msg.Thread = 0, ""
	if msg.ID != "" {
		stored, err := store.Query(ctx, root, mail.Query{ID: msg.ID, Limit: 1})
		if err != nil {
			return fmt.Errorf("reading the mailbox: %w", err)
		}
		if len(stored) > 0 {
			return nil
		}
	}
	return checkReplyTo(ctx, store, root, msg)
}

// checkReplyTo links msg to the message it follows and, for an answer or
// decision, checks it closes that message.
func checkReplyTo(ctx context.Context, store mailStore, root string, msg *mail.Message) error {
	closing := msg.Kind == mail.KindAnswer || msg.Kind == mail.KindDecision
	if msg.ReplyTo == "" {
		if closing {
			return mailUsage("an " + string(msg.Kind) + " needs reply_to")
		}
		return nil
	}
	found, err := store.Query(ctx, root, mail.Query{ID: msg.ReplyTo, Limit: 1})
	if err != nil {
		return fmt.Errorf("reading the mailbox: %w", err)
	}
	if len(found) == 0 {
		return mailRefusal(codeNoMessage, fmt.Errorf("no message %s: %w", msg.ReplyTo, mail.ErrNoMessage))
	}
	prior := &found[0]
	if prior.From.Workspace != msg.To.Workspace || prior.To.Workspace != msg.From.Workspace {
		return mailUsage("message " + prior.ID + " wasn't sent between these two workspaces")
	}
	msg.Thread = prior.Thread
	if !closing {
		return nil
	}
	return checkOpenRequest(msg, prior)
}

// checkOpenRequest is whether reply closes prior: an answer closes a question, a decision an
// approval request, once.
func checkOpenRequest(reply *mail.Message, prior *mail.Entry) error {
	want := mail.KindQuestion
	if reply.Kind == mail.KindDecision {
		want = mail.KindApprovalRequest
		if reply.Decision == nil || reply.Decision.RequestID != prior.ID {
			return mailUsage("a decision names the request it decides")
		}
	}
	if prior.Kind != want || prior.To.Kind != mail.PartyAgent {
		return mailRefusal(codeNotAQuestion, fmt.Errorf("%s is a %s, not a %s", prior.ID, prior.Kind, want))
	}
	if prior.State == mail.StateAnswered || prior.Answer != "" {
		return mailRefusal(codeAlreadyAnswered, fmt.Errorf("%s is already answered: %w", prior.ID, mail.ErrAlreadyAnswered))
	}
	if prior.State == mail.StateExpired || prior.State == mail.StateCancelled {
		return mailRefusal(codeNotAQuestion, fmt.Errorf("%s is %s: it no longer takes an answer", prior.ID, closedWord(prior)))
	}
	return nil
}

// storeMail appends msg to root's log in store and returns the result of mail.append.
func storeMail(ctx context.Context, store mailStore, root string, msg *mail.Message) (json.RawMessage, error) {
	got, err := store.Append(ctx, root, *msg)
	duplicate := errors.Is(err, mail.ErrDuplicate)
	if err != nil && !duplicate {
		return nil, replyError(mailError(err))
	}
	out, err := json.Marshal(envproto.MailResult{ID: got.ID, Duplicate: duplicate})
	if err != nil {
		return nil, fmt.Errorf("encoding the result: %w", err)
	}
	return out, nil
}

// mailRefusal is a refusal of code made of err, as a reply.
func mailRefusal(code errorCode, err error) error {
	return &envproto.ReplyError{Code: string(code), Message: err.Error()}
}

func mailUsage(message string) error {
	return &envproto.ReplyError{Code: string(codeUsage), Message: message}
}

func notInTreeReply(ws, why string) error {
	return &envproto.ReplyError{Code: string(codeNotInTree), Message: "workspace " + ws + " " + why}
}

// localMail is the controller's mailboxes: where scope.mail appends and where
// the controller's sweep finds the messages still queued for environments.
type localMail struct{ app *App }

// Ancestors is local workspace id's ancestors, nearest first.
func (l localMail) Ancestors(id string) ([]string, error) {
	list, err := l.app.workspaces.List()
	if err != nil {
		return nil, fmt.Errorf("listing workspaces: %w", err)
	}
	if !slices.ContainsFunc(list, func(w workspace.Workspace) bool { return w.ID == id }) {
		return nil, environment.ErrWorkspaceNotFound
	}
	return machine.Ancestors(list, id), nil
}

// Append stores raw, from a workspace of environment from, in the log of local workspace id's tree.
func (l localMail) Append(ctx context.Context, id, from string, raw json.RawMessage) (envproto.MailResult, error) {
	var msg mail.Message
	if err := jsonv2.Unmarshal(raw, &msg); err != nil {
		return envproto.MailResult{}, mailUsage("the message isn't a mail message")
	}
	list, err := l.app.workspaces.List()
	if err != nil {
		return envproto.MailResult{}, fmt.Errorf("listing workspaces: %w", err)
	}
	if msg.To.Workspace != id || !slices.ContainsFunc(list, func(w workspace.Workspace) bool { return w.ID == id }) {
		return envproto.MailResult{}, environment.ErrWorkspaceNotFound
	}
	msg.From.Environment, msg.To.Environment = from, ""
	root := machine.Root(list, id)
	if err = checkRemoteMail(ctx, l.app.mail, root, &msg, true); err != nil {
		return envproto.MailResult{}, err
	}
	out, err := storeMail(ctx, l.app.mail, root, &msg)
	if err != nil {
		return envproto.MailResult{}, err
	}
	var res envproto.MailResult
	if err := json.Unmarshal(out, &res); err != nil {
		return envproto.MailResult{}, fmt.Errorf("decoding the result: %w", err)
	}
	return res, nil
}

// Outbox lists the queued messages from local workspaces to other environments.
func (l localMail) Outbox(ctx context.Context, limit int) ([]environment.MailOut, error) {
	if l.app.mail == nil {
		return nil, nil
	}
	list, err := l.app.workspaces.List()
	if err != nil {
		return nil, fmt.Errorf("listing workspaces: %w", err)
	}
	var out []environment.MailOut
	for i := range list {
		if list[i].Parent != "" {
			continue
		}
		queued, err := l.app.queryAll(ctx, list[i].ID, &mail.Query{States: []mail.State{mail.StateQueued}})
		if err != nil {
			return nil, err
		}
		for j := range queued {
			if !toOtherEnvironment(&queued[j]) {
				continue
			}
			raw, err := jsonv2.Marshal(&queued[j].Message)
			if err != nil {
				return nil, fmt.Errorf("encoding the message: %w", err)
			}
			out = append(out, environment.MailOut{
				Root: list[i].ID, ID: queued[j].ID, Sender: queued[j].From.Workspace,
				To: queued[j].To.Workspace, Environment: queued[j].To.Environment, Message: raw,
			})
			if len(out) >= limit {
				return out, nil
			}
		}
	}
	return out, nil
}

// Sent marks message id of root's log written, appended on environment.
func (l localMail) Sent(ctx context.Context, root, id, env string) error {
	err := l.app.mail.Receipt(ctx, root, mail.Receipt{
		ID: id, State: mail.StateWritten, At: l.app.now().UTC(), By: remoteMailBy, Detail: "appended on " + env,
	})
	if err != nil {
		return fmt.Errorf("marking %s written: %w", id, err)
	}
	return nil
}

// What follows is the file-backed mail helpers of the remote-environment handlers
// above; R9 moves them to the daemon and deletes it.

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

func closedWord(q *mail.Entry) string {
	if q.State == mail.StateCancelled {
		return "cancelled"
	}
	return "expired"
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
