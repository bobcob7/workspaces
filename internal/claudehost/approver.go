package claudehost

import (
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

// approvalData is the data of an approval_request. InputClipped says Input is
// only the start of what would run, so the mail service refuses an allow.
type approvalData struct {
	Tool         string `json:"tool"`
	Input        string `json:"input"`
	RequestID    string `json:"request_id"`
	InputClipped bool   `json:"input_clipped,omitzero"`
}

// askParent stores an approval_request for c to the parent and returns its id.
// The request id is claude's.
func (l *loop) askParent(c *claude.StreamControl, parent string) (string, error) {
	data, err := l.encodeApproval(c)
	if err != nil {
		return "", fmt.Errorf("encoding the approval request: %w", err)
	}
	cfg := &l.s.cfg
	m, err := cfg.Mail.Append(l.ctx, cfg.Root, mail.Message{
		Kind:    mail.KindApprovalRequest,
		From:    mail.Party{Kind: mail.PartyAgent, Workspace: cfg.Files.ID, Role: cfg.Run.Role},
		To:      mail.Party{Kind: mail.PartyAgent, Workspace: parent},
		Subject: approvalSubject + ": " + field(l.redact, c.Tool),
		Body:    "Approve or deny the " + field(l.redact, c.Tool) + " call with: ws machine reply <this id> --allow|--deny",
		Data:    data,
	})
	if err != nil {
		return "", fmt.Errorf("storing the approval request: %w", err)
	}
	return m.ID, nil
}

// encodeApproval is the data of the request for c: the whole redacted input,
// which the approver must see to allow it, or as much of it as the mail data
// limit takes, marked as clipped.
func (l *loop) encodeApproval(c *claude.StreamControl) ([]byte, error) {
	d := approvalData{Tool: field(l.redact, c.Tool), RequestID: c.RequestID}
	input := l.redact(string(c.Input))
	for n := len(input); ; {
		d.Input = clip(input, n)
		d.InputClipped = len(d.Input) < len(input)
		data, err := json.Marshal(d)
		if err != nil || len(data) <= mail.MaxDataBytes || n == 0 {
			return data, err
		}
		// Escaping makes the data longer than the input: cut in proportion.
		n = min(n-1, n*mail.MaxDataBytes/len(data))
	}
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
