package cli

import (
	"context"
	"encoding/json/v2"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/bobcob7/workspaces/internal/envproto"
	"github.com/bobcob7/workspaces/internal/envscope"
	"github.com/bobcob7/workspaces/internal/mail"
)

// maxRemoteMailPushes is how many messages to other environments one ws
// machine call pushes, the new one and the retries together (design §4.4).
const maxRemoteMailPushes = 5

// remoteMailBy is who a mirrored message's receipt names.
const remoteMailBy = "environment"

// toOtherEnvironment reports whether e is a message from a workspace of this
// machine that is waiting to be appended on another environment's log.
func toOtherEnvironment(e *mail.Entry) bool {
	return e.State == mail.StateQueued && e.To.Environment != "" && e.From.Environment == "" && e.From.Kind == mail.PartyAgent
}

// scopeParent is the parent of m's tree on another machine, from the root's
// scope file: nil when the tree was not granted by a workspace elsewhere.
func (a *App) scopeParent(m *mailActor) *envscope.Parent {
	self, err := a.selfRef()
	if err != nil {
		return nil
	}
	_, file, err := envscope.Read(a.paths.State, m.root, self)
	if err != nil || file == nil {
		return nil
	}
	return file.Parent
}

// retryRemoteMail is the retry every ws machine call of a workspace makes.
// It never fails the command: a message that can't go stays queued, with a warning.
func (a *App) retryRemoteMail(ctx context.Context) {
	a.remotePushes = 0
	if a.mail == nil || ctx == nil {
		return
	}
	m, err := a.mailActor()
	if err != nil {
		return
	}
	a.flushRemoteMail(ctx, &m, nil)
}

// retryQueuedMail is the retry of an environment's agent tick: it pushes, up
// to the budget of one pass, the messages any workspace of this machine left
// queued for another environment, so a message going up doesn't wait for its
// sender's next ws machine call. It never fails: a message that can't go stays queued.
func (a *App) retryQueuedMail(ctx context.Context) {
	a.remotePushes = 0
	if a.mail == nil || ctx == nil {
		return
	}
	list, err := a.workspaces.List()
	if err != nil {
		return
	}
	for i := range list {
		if list[i].Parent != "" {
			continue
		}
		queued, err := a.queryAll(ctx, list[i].ID, &mail.Query{States: []mail.State{mail.StateQueued}})
		if err != nil {
			continue
		}
		done := map[string]bool{}
		for j := range queued {
			sender := queued[j].From.Workspace
			if !toOtherEnvironment(&queued[j]) || done[sender] {
				continue
			}
			done[sender] = true
			m := mailActor{id: sender, root: list[i].ID, list: list}
			a.flushRemoteMail(ctx, &m, nil)
		}
	}
}

// flushRemoteMail pushes first, when it waits for another environment, and
// then the other queued messages the actor sent there, up to the budget of the call.
func (a *App) flushRemoteMail(ctx context.Context, m *mailActor, first *mail.Entry) {
	var todo []mail.Entry
	if first != nil && toOtherEnvironment(first) {
		todo = append(todo, *first)
	}
	queued, err := a.queryAll(ctx, m.root, &mail.Query{From: m.id, States: []mail.State{mail.StateQueued}})
	if err != nil {
		return
	}
	for i := range queued {
		if toOtherEnvironment(&queued[i]) && (first == nil || queued[i].ID != first.ID) {
			todo = append(todo, queued[i])
		}
	}
	failed := map[string]bool{}
	for i := range todo {
		e := &todo[i]
		if a.remotePushes >= maxRemoteMailPushes {
			return
		}
		if failed[e.To.Environment] {
			continue
		}
		a.remotePushes++
		if err := a.pushRemoteMail(ctx, m, e); err != nil {
			failed[e.To.Environment] = true
			a.warned = append(a.warned, fmt.Sprintf("message %s to %s on %s stays queued: %v", e.ID, e.To.Workspace, e.To.Environment, remoteMailReason(err)))
		}
	}
}

// remoteMailReason is why a push failed, in words for a warning.
func remoteMailReason(err error) string {
	if hasErrorCode(err, codeEnvironmentOutdated) {
		return "that environment runs a ws older than protocol 6 and can't take messages: " + err.Error()
	}
	return err.Error()
}

// pushRemoteMail appends e on the other environment and, when that worked,
// marks the mirror in this log written. Up, to a parent elsewhere, it goes
// through scope.mail; down, to a child there, through scope.child.
func (a *App) pushRemoteMail(ctx context.Context, m *mailActor, e *mail.Entry) error {
	self, err := a.selfRef()
	if err != nil {
		return newError(codeInternal, err)
	}
	raw, err := json.Marshal(&e.Message)
	if err != nil {
		return fmt.Errorf("encoding the message: %w", err)
	}
	scope := a.workspaceScope(m.id)
	if parent := a.scopeParent(m); parent != nil && parent.Workspace == e.To.Workspace {
		_, err = a.callScope(ctx, self, "mail", envproto.ScopeMailArgs{ScopeCallerArgs: callerArgs(m.id, m.list, scope), Message: raw})
	} else {
		live, _ := a.listRemoteChildren(ctx, m.id, descendantIDs(m.list, m.id))
		rc, ok := remoteByID(live, e.To.Workspace)
		if !ok {
			return fmt.Errorf("%s isn't a child of %s on any environment", e.To.Workspace, m.id)
		}
		_, err = a.callScope(ctx, self, "child", envproto.ScopeChildArgs{
			ScopeCallerArgs: callerArgs(m.id, m.list, scope),
			Environment:     rc.env, Child: rc.id, Parent: rc.parent, Op: "mail", Root: rc.id, Message: raw,
		})
	}
	if err != nil {
		return err
	}
	return a.mail.Receipt(ctx, m.root, mail.Receipt{
		ID: e.ID, State: mail.StateWritten, At: a.now().UTC(), By: remoteMailBy, Detail: "appended on " + e.To.Environment,
	})
}

// isMachineCommand reports whether cmd is `ws machine` or under it.
func isMachineCommand(cmd *cobra.Command) bool {
	for c := cmd; c != nil; c = c.Parent() {
		if c.Name() == "machine" && c.Parent() != nil && c.Parent().Parent() == nil {
			return true
		}
	}
	return false
}
