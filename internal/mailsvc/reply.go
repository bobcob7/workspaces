package mailsvc

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
	"github.com/bobcob7/workspaces/internal/session"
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
	q, sent, decision, err := s.storeReply(ctx, &f, &r)
	if err != nil {
		return mailapi.Sent{}, err
	}
	// Outside the root's lock: a session may take its time.
	if decision != nil {
		if w := s.approve(ctx, &q, decision, &f.party); w != "" {
			sent.Warnings = append(sent.Warnings, w)
		}
	}
	return sent, nil
}

// storeReply checks and stores r under the root's lock. decision is the one
// stored just now, and q its request, for the caller to hand on; it is nil for
// an answer and for a repeat.
func (s *Service) storeReply(ctx context.Context, f *sender, r *mailapi.ReplyRequest) (q mail.Entry, sent mailapi.Sent, decision *mail.Decision, err error) {
	defer s.lockRoot(f.root)()
	prior, ok, err := s.priorByKey(ctx, f, f.root, r.IdempotencyKey)
	if err != nil {
		return q, sent, nil, err
	}
	if ok {
		return q, s.sentOf(f, &prior, true, ""), nil, nil
	}
	if q, err = s.entryByID(ctx, f.root, r.ID); err != nil {
		return q, sent, nil, err
	}
	asked := q
	if !f.isAgent() && s.lateForPerson(&q, s.clock()) {
		asked.To = f.party // the one exception: the person may answer it too
	}
	if !partyIs(&asked.To, &f.party) {
		return q, sent, nil, mailapi.Errorf(mailapi.CodeNoMessage, "no message %s addressed to you", r.ID)
	}
	msg, err := s.replyMessage(f, &asked, r)
	if err != nil {
		return q, sent, nil, err
	}
	entry, dup, err := s.put(ctx, f.root, &msg)
	if err != nil {
		return q, sent, nil, err
	}
	if !dup && msg.Kind == mail.KindDecision {
		decision = msg.Decision
	}
	return q, s.sentOf(f, &entry, dup, ""), decision, nil
}

// personAfter is how long a child's question waits for its parent before the
// person may answer it.
const personAfter = 10 * time.Minute

// lateForPerson reports whether the person may answer q, which an agent asked
// an ancestor on this machine at least personAfter ago. Whether it still takes
// an answer is checkAnswerable's to say, so that the second of two answers is
// already_answered.
func (s *Service) lateForPerson(q *mail.Entry, now time.Time) bool {
	return !now.Before(q.CreatedAt.Add(personAfter)) && askedAncestor(s.tree, q)
}

// relations is what askedAncestor needs: a Tree or a TreeView.
type relations interface {
	Relation(from, to string) (relation string, ok bool)
}

// askedAncestor is whether q is a question between agents of this machine that
// went up the tree.
func askedAncestor(tree relations, q *mail.Entry) bool {
	if q.Kind != mail.KindQuestion || q.From.Kind != mail.PartyAgent || q.To.Kind != mail.PartyAgent || q.From.Environment != "" || q.To.Environment != "" {
		return false
	}
	rel, ok := tree.Relation(q.From.Workspace, q.To.Workspace)
	return ok && (rel == relationParent || rel == relationAncestor)
}

// approve hands the parent's decision d on approval request q to the child's
// session, which answers claude with it (design §6.2, decision 3). The decision
// is already stored, so a failure is a warning: a request that timed out was
// denied by the child already. A child on another environment is answered by
// that machine's own service.
func (s *Service) approve(ctx context.Context, q *mail.Entry, d *mail.Decision, by *mail.Party) string {
	var data struct {
		RequestID string `json:"request_id"`
	}
	if s.approver == nil || q.From.Kind != mail.PartyAgent || q.From.Environment != "" || json.Unmarshal(q.Data, &data) != nil || data.RequestID == "" {
		return ""
	}
	child := q.From.Workspace
	err := s.approver.Approve(ctx, child, session.Decision{
		RequestID: data.RequestID, Allow: d.Allow, Message: d.Message, By: "parent:" + by.Workspace,
	})
	switch {
	case err == nil:
		return ""
	case errors.Is(err, session.ErrNoApproval), errors.Is(err, session.ErrNoSession), errors.Is(err, session.ErrNotRunning):
		return child + " is no longer waiting on this request (it timed out and was denied, or the session ended); the decision is stored"
	default:
		return fmt.Sprintf("the decision is stored but %s could not be told: %v", child, err)
	}
}

// personRoot is the mailbox that holds a person's message, from a workspace of
// its tree: a person has no tree of its own.
func (s *Service) personRoot(workspace string) (string, error) {
	if workspace == "" {
		return "", mailapi.Errorf(mailapi.CodeUsage, "a person names a workspace of the tree that holds the message")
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
