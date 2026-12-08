package cli

import (
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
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
	if msg.From.Kind != mail.PartyAgent || msg.From.Workspace == "" || msg.To.Kind != mail.PartyAgent || msg.To.Workspace == "" {
		return nil, mailUsage("a message between environments goes from one workspace to another")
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
	return storeMail(ctx, o.app.mail, root, msg)
}

// storeMail appends msg to root's log in store and returns the result of mail.append.
func storeMail(ctx context.Context, store mailStore, root string, msg mail.Message) (json.RawMessage, error) {
	got, err := store.Append(ctx, root, msg)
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
	out, err := storeMail(ctx, l.app.mail, machine.Root(list, id), msg)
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
func (l localMail) Sent(ctx context.Context, root, id, environment string) error {
	err := l.app.mail.Receipt(ctx, root, mail.Receipt{
		ID: id, State: mail.StateWritten, At: l.app.now().UTC(), By: remoteMailBy, Detail: "appended on " + environment,
	})
	if err != nil {
		return fmt.Errorf("marking %s written: %w", id, err)
	}
	return nil
}
