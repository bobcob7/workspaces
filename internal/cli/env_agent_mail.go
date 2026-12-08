package cli

import (
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"slices"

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
	return o.storeMail(ctx, root, msg)
}

// storeMail appends msg to root's log and returns the result of mail.append.
func (o *agentOperations) storeMail(ctx context.Context, root string, msg mail.Message) (json.RawMessage, error) {
	got, err := o.app.mail.Append(ctx, root, msg)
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
