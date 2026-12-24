package mailsvc

import (
	"context"
	"slices"

	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
)

// Send stores an instruction, note or answer to parent or a member of the
// caller's tree, or hands a cancel to Cancel. `from` is the identity's.
func (s *Service) Send(ctx context.Context, c Identity, r mailapi.SendRequest) (mailapi.Sent, error) { //nolint:gocritic // hugeParam: the request is passed by value (design §4.9).
	f, err := s.resolveSender(c)
	if err != nil {
		return mailapi.Sent{}, err
	}
	tgt, err := s.resolve(ctx, &f, r.To)
	if err != nil {
		return mailapi.Sent{}, err
	}
	kind, err := sendKindTo(&tgt, r.Kind)
	if err != nil {
		return mailapi.Sent{}, err
	}
	if kind == mail.KindCancel {
		return s.cancel(ctx, &f, &tgt, r.Body)
	}
	if kind != mail.KindResult { // a result is its subject and data
		if err = needText(r.Body); err != nil {
			return mailapi.Sent{}, err
		}
	}
	if kind == mail.KindAnswer && r.ReplyTo == "" {
		return mailapi.Sent{}, mailapi.Errorf(mailapi.CodeUsage, "an answer needs reply_to; prefer reply")
	}
	if kind == mail.KindAnswer {
		defer s.lockRoot(tgt.root)() // a second way to reply: see storeReply
		prior, ok, perr := s.priorByKey(ctx, &f, tgt.root, r.IdempotencyKey)
		if perr != nil {
			return mailapi.Sent{}, perr
		}
		if ok {
			return s.sentOf(&f, &prior, true, tgt.relation), nil
		}
	}
	msg := mail.Message{
		Kind: kind, From: f.party, To: tgt.party, Subject: r.Subject, Body: r.Body, Data: r.Data,
		IdempotencyKey: r.IdempotencyKey,
	}
	if r.ReplyTo != "" {
		if err = s.linkReply(ctx, &f, tgt.root, &msg, r.ReplyTo); err != nil {
			return mailapi.Sent{}, err
		}
	}
	entry, dup, err := s.put(ctx, tgt.root, &msg)
	if err != nil {
		return mailapi.Sent{}, err
	}
	return s.sentOf(&f, &entry, dup, tgt.relation), nil
}

// sendKindTo is sendKind for target t; the person takes only a note.
func sendKindTo(t *target, kind string) (mail.Kind, error) {
	if t.party.Kind == mail.PartyPerson && kind != "" && kind != string(mail.KindNote) {
		return "", mailapi.Errorf(mailapi.CodeUsage, "only a note can be sent to the person, not %q; use ask for a question", kind)
	}
	return sendKind(kind, t.up)
}

// sendKind is the kind send makes for the kind in the request and the direction.
func sendKind(kind string, up bool) (mail.Kind, error) {
	k := mail.Kind(kind)
	if kind == "" {
		k = mail.KindInstruction
		if up {
			k = mail.KindNote
		}
	}
	if !slices.Contains([]mail.Kind{mail.KindInstruction, mail.KindNote, mail.KindCancel, mail.KindAnswer, mail.KindResult}, k) {
		return "", mailapi.Errorf(mailapi.CodeUsage, "kind %q: send makes instruction, note, cancel or answer; use ask for a question and reply for an answer or a decision", kind)
	}
	if up && (k == mail.KindInstruction || k == mail.KindCancel) {
		return "", mailapi.Errorf(mailapi.CodeWrongDirection, "a %s goes down to a descendant, not up to an ancestor; send a note or ask a question instead", k)
	}
	if !up && k == mail.KindResult {
		return "", mailapi.Errorf(mailapi.CodeWrongDirection, "a result goes up to an ancestor, not down")
	}
	return k, nil
}

// linkReply makes msg follow message replyTo: it joins the thread, and an
// answer must be to an open question addressed to the sender.
func (s *Service) linkReply(ctx context.Context, f *sender, root string, msg *mail.Message, replyTo string) error {
	prior, err := s.entryByID(ctx, root, replyTo)
	if err != nil {
		return err
	}
	if !involves(f, &prior) {
		return mailapi.Errorf(mailapi.CodeNoMessage, "no message %s", replyTo)
	}
	msg.ReplyTo, msg.Thread = prior.ID, prior.Thread
	if msg.Kind != mail.KindAnswer {
		return nil
	}
	if err = s.checkAnswerable(f, &prior); err != nil {
		return err
	}
	if prior.Kind != mail.KindQuestion {
		return mailapi.Errorf(mailapi.CodeNotAQuestion, "%s is a %s, not a question; only a question takes an answer", prior.ID, prior.Kind)
	}
	if msg.To != prior.From {
		return mailapi.Errorf(mailapi.CodeWrongDirection, "%s was asked by %s; an answer goes back to the asker (use reply)", prior.ID, prior.From.Workspace)
	}
	return nil
}
