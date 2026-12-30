package runner

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/bobcob7/workspaces/internal/agent"
	"github.com/bobcob7/workspaces/internal/llm"
	"github.com/bobcob7/workspaces/internal/mail"
)

const (
	// askPollWait is how long one poll of the inbox may block.
	askPollWait = 60 * time.Second
	// askRetryFirst and askRetryMax bound the pause after a failed poll.
	askRetryFirst = time.Second
	askRetryMax   = 10 * time.Second
	// askMaxRefusals is how many polls in a row the daemon may refuse before
	// the wait gives up. More than one, as a daemon that is shutting down fails
	// the poll it cuts off.
	askMaxRefusals = 3
	// askMaxStores is how many closed questions of the same text a run steps
	// over before it gives up.
	askMaxStores = 20
)

// mails is whether the run has the mail tools.
func (s *session) mails() bool {
	return s.in.AsksThroughWS && s.in.Mail != nil
}

// asks is whether the run has the ask tool: nobody answers a loop run.
func (s *session) asks() bool {
	return s.mails() && s.run.Loop == ""
}

// addressee is who the run asks and tells: ws picks it, so the model can't
// pick a wrong one.
func (s *session) addressee() string {
	if s.run.Parent != "" {
		return "parent"
	}
	return "person"
}

// mailTo names the addressee to the model.
func (s *session) mailTo() string {
	if s.run.Parent != "" {
		return "your parent agent"
	}
	return "the user"
}

// Send is the send_message tool: it tells the addressee text without waiting.
func (s *session) Send(ctx context.Context, text string) error {
	if err := s.in.Mail.Send(ctx, s.addressee(), text, "send:"+rand.Text()); err != nil {
		return fmt.Errorf("sending the message: %w", err)
	}
	return nil
}

// Ask is the ask tool: it stores question and blocks until the inbox has a
// message to frame, which the loop's next inbox read puts in the
// conversation. Mail that is already there is returned at once, and nothing
// is asked. waited is how long the call took, also on an error.
func (s *session) Ask(ctx context.Context, question string, options []string) (waited time.Duration, err error) {
	start := time.Now()
	defer func() { waited = time.Since(start) }()
	id := s.in.Files.ID
	_, ancestors, err := s.in.Store.Lineage(id)
	if err != nil {
		return 0, fmt.Errorf("finding the lineage of %s: %w", id, err)
	}
	entries, err := s.in.Mail.Inbox(ctx, s.mailSeq, 0)
	if err != nil {
		// The question is still worth storing; the poll reads the inbox again.
		s.log.WarnContext(ctx, "reading the inbox before asking", "error", err.Error())
	} else if s.hasMessage(ctx, entries, ancestors) {
		return 0, nil
	}
	if err := s.storeQuestion(ctx, question, options); err != nil {
		return 0, err
	}
	return 0, s.awaitMessage(ctx, ancestors)
}

// storeQuestion stores question under a key made from its text, so asking it
// again joins the open one, also after a resume. A key that names a closed
// question is stepped over, and the question is asked anew.
func (s *session) storeQuestion(ctx context.Context, question string, options []string) error {
	sum := sha256.Sum256([]byte(s.run.Session + "\x00" + question))
	for n := 1; n <= askMaxStores; n++ {
		open, err := s.in.Mail.Ask(ctx, s.addressee(), question, fmt.Sprintf("ask:%x:%d", sum, n), options)
		if err != nil {
			return fmt.Errorf("asking the question: %w", err)
		}
		if open {
			return nil
		}
	}
	return errors.New("this question was asked and closed too often; ask a different one")
}

// awaitMessage polls the inbox until it lists a message to frame. A daemon
// that is away (ErrMailAway) is tried again until ctx ends. One that keeps
// refusing ends the wait with its refusal.
func (s *session) awaitMessage(ctx context.Context, ancestors []string) error {
	clock := runClock{sleep: s.in.Sleep}
	pause, logged, refusals := askRetryFirst, "", 0
	for {
		entries, err := s.in.Mail.Inbox(ctx, s.mailSeq, askPollWait)
		if ctx.Err() != nil {
			return fmt.Errorf("waiting for a message: %w", ctx.Err())
		}
		if err == nil {
			if s.hasMessage(ctx, entries, ancestors) {
				return nil
			}
			pause, refusals = askRetryFirst, 0
			continue
		}
		if errors.Is(err, ErrMailAway) {
			refusals = 0
		} else {
			refusals++
		}
		if refusals >= askMaxRefusals {
			return fmt.Errorf("waiting for a message: %w", err)
		}
		if text := err.Error(); text != logged {
			s.log.WarnContext(ctx, "waiting for a message", "error", text)
			logged = text
		}
		if err := clock.Sleep(ctx, pause); err != nil {
			return fmt.Errorf("waiting for a message: %w", err)
		}
		pause = min(2*pause, askRetryMax)
	}
}

// hasMessage is whether entries hold one that inbox will frame. It moves
// mailSeq past those before it that inbox never will, so a poll doesn't list
// them again and again; the one to frame is left for inbox.
func (s *session) hasMessage(ctx context.Context, entries []mail.Entry, ancestors []string) bool {
	for i := range entries {
		if s.framable(ctx, &entries[i], ancestors) {
			return true
		}
		s.mailSeq = max(s.mailSeq, entries[i].Seq)
	}
	return false
}

// framable is whether frameEntry would frame e. A message that can't be framed
// is logged here, as hasMessage moves past it and inbox never sees it.
func (s *session) framable(ctx context.Context, e *mail.Entry, ancestors []string) bool {
	if s.seen[e.ID] {
		return false
	}
	rel, ok := mail.FramedDown(&e.Message, ancestors)
	if !ok {
		return false
	}
	if _, err := mail.Frame(&e.Message, rel); err != nil {
		s.log.WarnContext(ctx, "framing a queued message failed", "message", e.ID, "error", err.Error())
		return false
	}
	return true
}

// takenMessages are the ids of the transcript's message_in events whose
// frames history holds, so a resumed run doesn't take them in twice. One that
// was dropped with an unanswered turn is left out, and framed again.
func takenMessages(transcript string, history []llm.Message) (map[string]bool, error) {
	events, _, err := agent.ReadFrom(transcript, 0)
	if err != nil {
		return nil, fmt.Errorf("reading transcript: %w", err)
	}
	taken := make(map[string]bool)
	for _, ev := range events {
		fields, ok := ev.Payload.(*map[string]any)
		if ev.Kind != agent.KindMessageIn || !ok {
			continue
		}
		id, _ := (*fields)["id"].(string)
		open := `<ws-message id="` + id + `"`
		if slices.ContainsFunc(history, func(m llm.Message) bool { return strings.HasPrefix(m.Content, open) }) {
			taken[id] = true
		}
	}
	return taken, nil
}
