package mailsvc

import (
	"context"
	"fmt"

	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
)

// Cancel is a down cancel: the sender's undelivered messages to the recipient
// are dropped, the recipient's turn is interrupted, and the cancel is stored
// for delivery. The hold and the frame stay in claudehost (design §6.2).
func (s *Service) Cancel(ctx context.Context, c Identity, r mailapi.CancelRequest) (mailapi.Sent, error) {
	f, err := s.resolveSender(c)
	if err != nil {
		return mailapi.Sent{}, err
	}
	tgt, err := s.resolve(ctx, &f, r.To)
	if err != nil {
		return mailapi.Sent{}, err
	}
	if tgt.up {
		return mailapi.Sent{}, mailapi.Errorf(mailapi.CodeUsage, "a cancel goes down to a descendant, not up to an ancestor")
	}
	return s.cancel(ctx, &f, &tgt, r.Body)
}

func (s *Service) cancel(ctx context.Context, f *sender, tgt *target, body string) (mailapi.Sent, error) {
	if err := s.dropUndelivered(ctx, f, tgt); err != nil {
		return mailapi.Sent{}, err
	}
	var warnings []string
	local := tgt.party.Environment == ""
	if local && s.interrupt != nil {
		if err := s.interrupt.Interrupt(ctx, tgt.party.Workspace); err != nil {
			s.log.WarnContext(ctx, "interrupting for a cancel failed", "workspace", tgt.party.Workspace, "error", err)
			warnings = append(warnings, fmt.Sprintf("could not interrupt %s: %v; the cancel is stored", tgt.party.Workspace, err))
		}
	}
	msg := mail.Message{Kind: mail.KindCancel, From: f.party, To: tgt.party, Body: body}
	entry, dup, err := s.put(ctx, tgt.root, &msg)
	if err != nil {
		return mailapi.Sent{}, err
	}
	sent := s.sentOf(f, &entry, dup, tgt.relation)
	sent.Warnings = warnings
	return sent, nil
}

// dropUndelivered cancels the queued and held messages from the sender to the
// target: a cancel that arrives must not be followed by what it replaced.
func (s *Service) dropUndelivered(ctx context.Context, f *sender, tgt *target) error {
	defer s.lockRoot(tgt.root)() // or a reply to a message it drops could slip between the read and the receipt
	q := mail.Query{To: tgt.party.Workspace, States: []mail.State{mail.StateQueued, mail.StateHeld}, Limit: 1000}
	if f.isAgent() {
		q.From = f.party.Workspace
	} else {
		q.Party = mail.PartyPerson
	}
	entries, err := s.store.Query(ctx, tgt.root, q)
	if err != nil {
		return s.readError(err)
	}
	for i := range entries {
		e := &entries[i]
		if !partyIs(&e.From, &f.party) || !partyIs(&e.To, &tgt.party) {
			continue
		}
		rc := mail.Receipt{ID: e.ID, State: mail.StateCancelled, At: s.clock().UTC(), By: f.party.Workspace, Detail: "dropped by a cancel"}
		if f.party.Workspace == "" {
			rc.By = f.party.Kind
		}
		if err = s.store.Receipt(ctx, tgt.root, rc); err != nil {
			return s.storeError(err)
		}
	}
	return nil
}
