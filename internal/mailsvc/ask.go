package mailsvc

import (
	"context"
	"time"

	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
)

// Ask stores a question to parent or a member of the caller's tree.
func (s *Service) Ask(ctx context.Context, c Identity, r mailapi.AskRequest) (mailapi.Sent, error) { //nolint:gocritic // hugeParam: the request is passed by value (design §4.9).
	f, err := s.resolveSender(c)
	if err != nil {
		return mailapi.Sent{}, err
	}
	tgt, err := s.resolve(ctx, &f, r.To)
	if err != nil {
		return mailapi.Sent{}, err
	}
	if err = needText(r.Body); err != nil {
		return mailapi.Sent{}, err
	}
	msg := mail.Message{
		Kind: mail.KindQuestion, From: f.party, To: tgt.party, Subject: r.Subject, Body: r.Body, Data: r.Data,
		Options: r.Options, IdempotencyKey: r.IdempotencyKey,
	}
	if r.ExpiresIn != "" {
		d, perr := time.ParseDuration(r.ExpiresIn)
		if perr != nil || d <= 0 {
			return mailapi.Sent{}, mailapi.Errorf(mailapi.CodeUsage, "expires_in %q must be a positive duration such as 2h", r.ExpiresIn)
		}
		exp := s.clock().UTC().Add(d)
		msg.ExpiresAt = &exp
	}
	entry, dup, err := s.put(ctx, &f, tgt.root, &msg)
	if err != nil {
		return mailapi.Sent{}, err
	}
	return s.sentOf(&f, &entry, dup, tgt.relation), nil
}
