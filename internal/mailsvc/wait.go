package mailsvc

import (
	"context"
	"time"

	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
)

// Wait blocks until the question r.ID, which the caller asked, has an answer
// (it is returned, marked delivered and read) or wait_ms passes: no entry and
// timed_out. A question that can no longer be answered (cancelled or expired)
// times out at once.
func (s *Service) Wait(ctx context.Context, c Identity, r mailapi.WaitRequest) (mailapi.Waited, error) {
	f, err := s.agentSender(c)
	if err != nil {
		return mailapi.Waited{}, err
	}
	if r.WaitMS < 0 || r.WaitMS > mail.MaxAskWait.Milliseconds() {
		return mailapi.Waited{}, mailapi.Errorf(mailapi.CodeUsage, "wait_ms must be from 0 to %d, got %d", mail.MaxAskWait.Milliseconds(), r.WaitMS)
	}
	wait := time.Duration(r.WaitMS) * time.Millisecond
	poll := s.newPoll(c, wait)
	defer poll.done()
	defer s.changes.Await(f.root, r.ID)()
	for {
		changed := s.changes.Changed(f.root)
		q, err := s.entryByID(ctx, f.root, r.ID)
		if err != nil {
			return mailapi.Waited{}, err
		}
		if q.From != f.party {
			return mailapi.Waited{}, mailapi.Errorf(mailapi.CodeNoMessage, "no message %s sent by you", r.ID)
		}
		if !isAsk(&q) {
			return mailapi.Waited{}, mailapi.Errorf(mailapi.CodeNotAQuestion, "%s is a %s, not a question or an approval request", q.ID, q.Kind)
		}
		if q.Answer != "" {
			return s.pullAnswer(ctx, &f, q.Answer)
		}
		if isClosed(&q, s.clock()) || wait <= 0 {
			return mailapi.Waited{TimedOut: true}, nil
		}
		timedOut, err := poll.block(ctx, changed)
		if err != nil {
			return mailapi.Waited{}, err
		}
		if timedOut {
			return mailapi.Waited{TimedOut: true}, nil
		}
	}
}

// pullAnswer reads answer id and marks it delivered and read.
func (s *Service) pullAnswer(ctx context.Context, f *sender, id string) (mailapi.Waited, error) {
	ans, err := s.entryByID(ctx, f.root, id)
	if err != nil {
		return mailapi.Waited{}, err
	}
	one := []mail.Entry{ans}
	if err = s.markPulled(ctx, f, one, true); err != nil {
		return mailapi.Waited{}, err
	}
	item := mailapi.EntryOf(&one[0], s.relationFunc(f))
	return mailapi.Waited{Entry: &item}, nil
}
