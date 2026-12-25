package mailsvc

import (
	"context"

	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
)

// Withdraw cancels an open question or approval request the calling agent
// asked, so that it takes no answer.
func (s *Service) Withdraw(ctx context.Context, c Identity, r mailapi.WithdrawRequest) (mailapi.Sent, error) {
	f, err := s.agentSender(c)
	if err != nil {
		return mailapi.Sent{}, err
	}
	defer s.lockRoot(f.root)()
	q, err := s.entryByID(ctx, f.root, r.ID)
	if err != nil {
		return mailapi.Sent{}, err
	}
	switch {
	case !partyIs(&q.From, &f.party):
		return mailapi.Sent{}, mailapi.Errorf(mailapi.CodeNoMessage, "no message %s sent by you", r.ID)
	case !isAsk(&q):
		return mailapi.Sent{}, mailapi.Errorf(mailapi.CodeNotAQuestion, "%s is a %s, not a question or an approval request", q.ID, q.Kind)
	case q.State == mail.StateAnswered:
		return mailapi.Sent{}, mailapi.Errorf(mailapi.CodeAlreadyAnswered, "%s is already answered", q.ID)
	case isClosed(&q, s.clock()):
		return mailapi.Sent{}, mailapi.Errorf(mailapi.CodeNotAQuestion, "%s is %s: there is nothing to withdraw", q.ID, closedWord(&q))
	}
	rc := mail.Receipt{ID: q.ID, State: mail.StateCancelled, At: s.clock().UTC(), By: f.party.Workspace, Detail: "withdrawn"}
	if err = s.store.Receipt(ctx, f.root, rc); err != nil {
		return mailapi.Sent{}, s.storeError(err)
	}
	q.State = mail.StateCancelled
	return s.sentOf(&f, &q, false, ""), nil
}
