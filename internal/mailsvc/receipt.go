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
// late one is harmless. The person may only mark a message to them read, and
// names a workspace of its tree. It returns the number of ids it accepted (len of
// r.IDs), not the number that advanced a message: the store does not say.
func (s *Service) Receipt(ctx context.Context, c Identity, r mailapi.ReceiptRequest) (int, error) { //nolint:gocritic // hugeParam: the request is passed by value (design §4.9).
	f, err := s.resolveSender(c)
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
	by, err := s.receiptAs(&f, state, r.Workspace)
	if err != nil {
		return 0, err
	}
	for _, id := range r.IDs {
		e, eerr := s.entryByID(ctx, f.root, id)
		if eerr != nil {
			return 0, eerr
		}
		if (f.isAgent() && !forMe(&f, &e)) || (!f.isAgent() && e.To.Kind != mail.PartyPerson) {
			return 0, mailapi.Errorf(mailapi.CodeNotInTree, "%s is not addressed to you; only the recipient may record a receipt", id)
		}
	}
	if err = s.writeReceipts(ctx, f.root, r.IDs, state, by); err != nil {
		return 0, err
	}
	return len(r.IDs), nil
}

// writeReceipts records state for each of ids. A read one keeps that an item's
// approval may have been typed.
func (s *Service) writeReceipts(ctx context.Context, root string, ids []string, state mail.State, by string) error {
	s.changes.items.Lock()
	defer s.changes.items.Unlock()
	for _, id := range ids {
		e, err := s.entryByID(ctx, root, id)
		if err != nil {
			return err
		}
		receipt := mail.Receipt{ID: id, State: state, At: s.clock().UTC(), By: by}
		if state == mail.StateRead {
			receipt.Detail = keptDetail(&e)
		}
		if err := s.store.Receipt(ctx, root, receipt); err != nil {
			return s.storeError(err)
		}
	}
	return nil
}

// receiptAs is who a receipt of state is recorded by. The person may only mark
// read, and gets the root of the tree that workspace names as f's mailbox.
func (s *Service) receiptAs(f *sender, state mail.State, workspace string) (by string, err error) {
	if f.isAgent() {
		return receiptBy, nil
	}
	if state != mail.StateRead {
		return "", mailapi.Errorf(mailapi.CodeUsage, "a person marks a message read, not %q", state)
	}
	if f.root, err = s.personRoot(workspace); err != nil {
		return "", err
	}
	return mail.PartyPerson, nil
}
