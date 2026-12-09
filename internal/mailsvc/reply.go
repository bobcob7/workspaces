package mailsvc

import (
	"context"
	"strings"

	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
)

// Reply stores the answer to a question, or the decision on an approval
// request, addressed to the caller (an agent or the person). A repeat with
// the same idempotency key is the stored reply; a second reply to the same
// message is already_answered.
func (s *Service) Reply(ctx context.Context, c Identity, r mailapi.ReplyRequest) (mailapi.Sent, error) { //nolint:gocritic // hugeParam: the request is passed by value (design §4.9).
	f, err := s.resolveSender(c)
	if err != nil {
		return mailapi.Sent{}, err
	}
	if !f.isAgent() {
		root, rerr := s.personRoot(r.Workspace)
		if rerr != nil {
			return mailapi.Sent{}, rerr
		}
		f.root = root
	}
	prior, ok, err := s.priorByKey(ctx, &f, f.root, r.IdempotencyKey)
	if err != nil {
		return mailapi.Sent{}, err
	}
	if ok {
		return s.sentOf(&f, &prior, true, ""), nil
	}
	q, err := s.entryByID(ctx, f.root, r.ID)
	if err != nil {
		return mailapi.Sent{}, err
	}
	if !partyIs(&q.To, &f.party) {
		return mailapi.Sent{}, mailapi.Errorf(mailapi.CodeNoMessage, "no message %s addressed to you", r.ID)
	}
	msg, err := s.replyMessage(&f, &q, &r)
	if err != nil {
		return mailapi.Sent{}, err
	}
	entry, dup, err := s.put(ctx, f.root, &msg)
	if err != nil {
		return mailapi.Sent{}, err
	}
	return s.sentOf(&f, &entry, dup, ""), nil
}

// personRoot is the mailbox that holds a person's message, from a workspace of
// its tree: a person has no tree of its own.
func (s *Service) personRoot(workspace string) (string, error) {
	if workspace == "" {
		return "", mailapi.Errorf(mailapi.CodeUsage, "a person's reply names a workspace of the tree that holds the message")
	}
	root, ok := s.tree.Root(workspace)
	if !ok {
		return "", mailapi.Errorf(mailapi.CodeWorkspaceNotFound, "%s is not a workspace of this machine", workspace)
	}
	return root, nil
}

// replyMessage is the answer or decision to q, checked against q's state.
func (s *Service) replyMessage(f *sender, q *mail.Entry, r *mailapi.ReplyRequest) (mail.Message, error) {
	var kind mail.Kind
	switch q.Kind {
	case mail.KindQuestion:
		kind = mail.KindAnswer
	case mail.KindApprovalRequest:
		kind = mail.KindDecision
	default:
		return mail.Message{}, mailapi.Errorf(mailapi.CodeNotAQuestion, "%s is a %s, not a question or an approval request", q.ID, q.Kind)
	}
	if kind == mail.KindAnswer && r.Allow != nil {
		return mail.Message{}, mailapi.Errorf(mailapi.CodeNotAQuestion, "%s is a question: allow and deny are for an approval request; answer with text", q.ID)
	}
	if kind == mail.KindDecision && r.Allow == nil {
		return mail.Message{}, mailapi.Errorf(mailapi.CodeUsage, "%s is an approval request: give allow or deny", q.ID)
	}
	if err := s.checkAnswerable(f, q); err != nil {
		return mail.Message{}, err
	}
	if kind == mail.KindAnswer {
		if err := needText(r.Body); err != nil {
			return mail.Message{}, err
		}
	}
	msg := mail.Message{
		Kind: kind, From: f.party, To: q.From, ReplyTo: q.ID, Thread: q.Thread, Body: r.Body, Data: r.Data,
		IdempotencyKey: r.IdempotencyKey,
	}
	if kind == mail.KindDecision {
		msg.Decision = &mail.Decision{RequestID: q.ID, Allow: *r.Allow, Message: strings.TrimSpace(r.Body)}
	}
	return msg, nil
}
