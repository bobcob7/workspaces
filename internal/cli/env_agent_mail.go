package cli

import (
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/bobcob7/workspaces/internal/daemon"
	"github.com/bobcob7/workspaces/internal/environment"
	"github.com/bobcob7/workspaces/internal/envproto"
	"github.com/bobcob7/workspaces/internal/machine"
	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
	"github.com/bobcob7/workspaces/internal/mailsvc"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// mailAppend runs mail.append: a message that a workspace on the controller
// sent down to a workspace here. It holds no mailbox: it hands the message, with
// the args of the op unchanged, to this machine's daemon (POST /v1/mail/remote),
// which checks the ends against the tree and the workspace that granted it
// (security check 1, across machines) and stores it under its id, so a retry
// adds nothing. With no daemon running the answer is daemon_unavailable; the
// controller keeps the message queued and pushes it again.
func (o *agentOperations) mailAppend(ctx context.Context, a *envproto.MailAppendArgs) (json.RawMessage, error) {
	// autostart is false on purpose: no daemon means no write, and the
	// controller retries the push, so starting one here would gain nothing.
	client, err := o.app.dialMail(ctx, false)
	if err != nil {
		return nil, mailAppendError(err)
	}
	res, err := client.MailRemote(ctx, mailapi.RemoteRequest{Root: a.Root, Message: a.Message})
	if err != nil {
		return nil, mailAppendError(err)
	}
	out, err := json.Marshal(envproto.MailResult{ID: res.ID, Duplicate: res.Duplicate})
	if err != nil {
		return nil, fmt.Errorf("encoding the result: %w", err)
	}
	return out, nil
}

// mailAppendError is err of the daemon call as the reply of mail.append: a
// refusal of the service keeps its code, and a daemon that can't be reached is
// daemon_unavailable.
func mailAppendError(err error) error {
	if remote, ok := errors.AsType[*daemon.RemoteError](err); ok {
		return &envproto.ReplyError{Code: remote.Code, Message: remote.Message, Details: remote.Details}
	}
	if ce, ok := errors.AsType[*cliError](err); ok {
		return &envproto.ReplyError{Code: string(ce.code), Message: ce.Error(), Details: ce.details}
	}
	return &envproto.ReplyError{Code: string(codeDaemonUnavailable), Message: daemonLostHint + ": " + err.Error()}
}

// remoteMail is what the controller's mailboxes use of the daemon's mail
// service: the append of a message that crossed environments.
type remoteMail interface {
	AppendRemote(ctx context.Context, c mailsvc.Identity, r mailapi.RemoteRequest) (mailapi.RemoteResult, error)
}

// localMail is the controller's mailboxes, inside the controller machine's
// daemon: scope.mail appends through the daemon's mail service in process, and
// the controller's sweep finds the messages still queued for environments in
// the daemon's own store.
type localMail struct {
	workspaces workspaceStore
	service    remoteMail
	store      mailsvc.Store
	now        func() time.Time
}

// Ancestors is local workspace id's ancestors, nearest first.
func (l localMail) Ancestors(id string) ([]string, error) {
	list, err := l.workspaces.List()
	if err != nil {
		return nil, fmt.Errorf("listing workspaces: %w", err)
	}
	if !slices.ContainsFunc(list, func(w workspace.Workspace) bool { return w.ID == id }) {
		return nil, environment.ErrWorkspaceNotFound
	}
	return machine.Ancestors(list, id), nil
}

// Append stores raw, from a workspace of environment from, in the log of local
// workspace id's tree, by the service's AppendRemote: the checks of a local
// send apply, and a refusal keeps its code.
func (l localMail) Append(ctx context.Context, id, from string, raw json.RawMessage) (envproto.MailResult, error) {
	var msg mail.Message
	if err := jsonv2.Unmarshal(raw, &msg); err != nil {
		return envproto.MailResult{}, &envproto.ReplyError{Code: string(codeUsage), Message: "the message isn't a mail message"}
	}
	if msg.To.Workspace != id {
		return envproto.MailResult{}, environment.ErrWorkspaceNotFound
	}
	res, err := l.service.AppendRemote(ctx, mailsvc.Identity{}, mailapi.RemoteRequest{Up: true, Environment: from, Message: raw})
	if err != nil {
		return envproto.MailResult{}, remoteAppendError(err)
	}
	return envproto.MailResult{ID: res.ID, Duplicate: res.Duplicate}, nil
}

// remoteAppendError is a refusal of the service as the controller's error: an
// unknown workspace is environment.ErrWorkspaceNotFound, any other refusal a
// reply error with its code.
func remoteAppendError(err error) error {
	me, ok := errors.AsType[*mailapi.Error](err)
	if !ok {
		return err
	}
	if me.Code == mailapi.CodeWorkspaceNotFound {
		return fmt.Errorf("%s: %w", me.Message, environment.ErrWorkspaceNotFound)
	}
	return &envproto.ReplyError{Code: me.Code, Message: me.Message, Details: me.Details}
}

// Outbox lists the queued messages from local workspaces to other environments.
func (l localMail) Outbox(ctx context.Context, limit int) ([]environment.MailOut, error) {
	list, err := l.workspaces.List()
	if err != nil {
		return nil, fmt.Errorf("listing workspaces: %w", err)
	}
	var out []environment.MailOut
	for i := range list {
		if list[i].Parent != "" {
			continue
		}
		queued, err := l.queued(ctx, list[i].ID)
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

// queued is every queued message of root's log: the store returns at most
// 1000 of the oldest, so it asks again after the last one it got.
func (l localMail) queued(ctx context.Context, root string) ([]mail.Entry, error) {
	const page = 1000
	q := mail.Query{States: []mail.State{mail.StateQueued}, Limit: page}
	var all []mail.Entry
	for {
		got, err := l.store.Query(ctx, root, q)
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

// Sent marks message id of root's log written, appended on environment.
func (l localMail) Sent(ctx context.Context, root, id, env string) error {
	err := l.store.Receipt(ctx, root, mail.Receipt{
		ID: id, State: mail.StateWritten, At: l.now().UTC(), By: remoteMailBy, Detail: "appended on " + env,
	})
	if err != nil {
		return fmt.Errorf("marking %s written: %w", id, err)
	}
	return nil
}
