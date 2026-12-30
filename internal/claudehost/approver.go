package claudehost

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"

	"github.com/bobcob7/workspaces/internal/claude"
	"github.com/bobcob7/workspaces/internal/config"
	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/session"
)

// approvedByParentPrefix starts the `by` of an approval a parent decided
// (design §6.2): "parent:<workspace id>".
const approvedByParentPrefix = "parent:"

// approvalSubject is the subject of an approval_request message.
const approvalSubject = "approval"

// parentID is the workspace that approves for this session: its parent, when
// the role says claude_approver = "parent", the policy is ask and a mailbox
// can carry the request. "" means the person approves (decision 3).
func (l *loop) parentID() string {
	cfg := &l.s.cfg
	if cfg.Mail == nil || l.claudeRun.Policy != PolicyAsk || l.claudeRun.Approver != config.ApproverParent {
		return ""
	}
	if len(cfg.Ancestors) > 0 {
		return cfg.Ancestors[0]
	}
	return cfg.Run.Parent
}

// inputClipped reports whether input is too long to be shown whole, as the
// approval request and the approval_request event carry it.
func (l *loop) inputClipped(input jsontext.Value) bool {
	return len(l.redact(string(input))) > textLimit
}

// askParent stores an approval_request for c to the parent and returns its id.
// The input is redacted and clipped, and marked when it is clipped; the request
// id is claude's.
func (l *loop) askParent(c *claude.StreamControl, parent string) (string, error) {
	clipped := l.inputClipped(c.Input)
	body := "Approve or deny the " + field(l.redact, c.Tool) + " call with: ws machine reply <this id> --allow|--deny"
	if clipped {
		body = "The " + field(l.redact, c.Tool) + " call's input is too long to show whole, so it can't be allowed. Deny it with: ws machine reply <this id> --deny"
	}
	data, err := json.Marshal(mail.ApprovalData{
		Tool:           field(l.redact, c.Tool),
		Input:          field(l.redact, string(c.Input)),
		InputTruncated: clipped,
		RequestID:      c.RequestID,
	})
	if err != nil {
		return "", fmt.Errorf("encoding the approval request: %w", err)
	}
	cfg := &l.s.cfg
	m, err := cfg.Mail.Append(l.ctx, cfg.Root, mail.Message{
		Kind:    mail.KindApprovalRequest,
		From:    mail.Party{Kind: mail.PartyAgent, Workspace: cfg.Files.ID, Role: cfg.Run.Role},
		To:      mail.Party{Kind: mail.PartyAgent, Workspace: parent},
		Subject: approvalSubject + ": " + field(l.redact, c.Tool),
		Body:    body,
		Data:    data,
	})
	if err != nil {
		return "", fmt.Errorf("storing the approval request: %w", err)
	}
	return m.ID, nil
}

// decider checks who decided the pending request and names them for the
// approval event. A person (By "") may always answer; a parent only when the
// request went to it.
func (l *loop) decider(d *session.Decision) (string, error) {
	if d.By == "" {
		return approvedByPerson, nil
	}
	parent := l.parentID()
	if parent == "" || l.ask == nil || !l.ask.toParent || d.By != approvedByParentPrefix+parent {
		return "", session.ErrNotApprover
	}
	return d.By, nil
}
