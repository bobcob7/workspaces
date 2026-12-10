package mailsvc

import (
	"context"

	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
)

// Receipt records, for the messages r.IDs, that the caller took them
// (delivered) or read them. Only the recipient may; one id that is not the
// caller's refuses the whole request, and nothing is written. The store
// applies a receipt only if it moves the message forward, so a repeat or a
// late one is harmless. It returns the number of ids it accepted (len of
// r.IDs), not the number that advanced a message: the store does not say.
func (s *Service) Receipt(ctx context.Context, c Identity, r mailapi.ReceiptRequest) (int, error) {
	f, err := s.agentSender(c)
	if err != nil {
		return 0, err
	}
	state := mail.State(r.State)
	switch {
	case state != mail.StateDelivered && state != mail.StateRead:
		return 0, mailapi.Errorf(mailapi.CodeUsage, "state must be delivered or read, got %q", r.State)
	case len(r.IDs) == 0:
		return 0, mailapi.Errorf(mailapi.CodeUsage, "give the ids of the messages")
	case len(r.IDs) > maxListLimit:
		return 0, mailapi.Errorf(mailapi.CodeUsage, "at most %d ids at once, got %d", maxListLimit, len(r.IDs))
	}
	for _, id := range r.IDs {
		e, eerr := s.entryByID(ctx, f.root, id)
		if eerr != nil {
			return 0, eerr
		}
		if !forMe(&f, &e) {
			return 0, mailapi.Errorf(mailapi.CodeNotInTree, "%s is not addressed to you; only the recipient may record a receipt", id)
		}
	}
	for _, id := range r.IDs {
		if err = s.store.Receipt(ctx, f.root, mail.Receipt{ID: id, State: state, At: s.clock().UTC(), By: receiptBy}); err != nil {
			return 0, s.storeError(err)
		}
	}
	return len(r.IDs), nil
}
