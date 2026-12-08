package runner

import (
	"context"
	"fmt"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/bobcob7/workspaces/internal/agent"
	"github.com/bobcob7/workspaces/internal/mail"
)

// messageInLimit is how many bytes of a body a message_in event keeps (design
// §3.2). The body is redacted before it is cut.
const messageInLimit = 8 << 10

// inbox returns the frames of the messages queued to this run's workspace,
// which the agent appends as user messages before its next request (design
// §6.1, the ws runner child). Each frame it returns gets a delivered receipt
// and a message_in event.
//
// Only messages from the person, ws, or this workspace's ancestors are
// delivered. A message from a child stays queued for `ws machine inbox`: an
// up message is never framed into a parent's input (design §4.6, security
// check 2). A failed receipt is logged and the frame is still returned, so a
// message can be delivered twice but is not lost.
func (s *session) inbox(ctx context.Context) ([]string, error) {
	if s.in.Mail == nil {
		return nil, nil
	}
	id := s.in.Files.ID
	root, ancestors, err := s.in.Store.Lineage(id)
	if err != nil {
		return nil, fmt.Errorf("finding the lineage of %s: %w", id, err)
	}
	entries, err := s.in.Mail.Query(ctx, root, mail.Query{To: id, States: []mail.State{mail.StateQueued}})
	if err != nil {
		return nil, fmt.Errorf("reading the queued messages of %s: %w", id, err)
	}
	var frames []string
	for i := range entries {
		e := &entries[i]
		if e.To.Kind != mail.PartyAgent || e.To.Environment != "" {
			continue
		}
		rel, ok := relationOf(&e.From, ancestors)
		if !ok {
			continue
		}
		frame, err := mail.Frame(&e.Message, rel)
		if err != nil {
			s.log.WarnContext(ctx, "framing a queued message failed", "message", e.ID, "error", err.Error())
			continue
		}
		frames = append(frames, frame)
		s.markDelivered(ctx, root, e.ID)
		s.writeEvent(s.step, agent.KindMessageIn, messageInPayload(e, rel, s.redactor.Redact))
	}
	return frames, nil
}

// relationOf is how a sender stands to this workspace, for the frame: the
// person, ws, or an ancestor (its parent first). A sender that is not an
// ancestor, a child included, is not delivered to this run.
func relationOf(from *mail.Party, ancestors []string) (string, bool) {
	switch from.Kind {
	case mail.PartyPerson:
		return mail.PartyPerson, true
	case mail.PartyWS:
		return mail.PartyWS, true
	case mail.PartyAgent:
		if len(ancestors) > 0 && from.Workspace == ancestors[0] {
			return "parent", true
		}
		if slices.Contains(ancestors, from.Workspace) {
			return "ancestor", true
		}
	}
	return "", false
}

// markDelivered records the delivered receipt of message id; a failure is
// logged, since the frame is already on its way to the model.
func (s *session) markDelivered(ctx context.Context, root, id string) {
	r := mail.Receipt{ID: id, State: mail.StateDelivered, At: time.Now().UTC(), By: "ws runner"}
	if err := s.in.Mail.Receipt(ctx, root, r); err != nil {
		s.log.WarnContext(ctx, "recording a receipt failed", "message", id, "state", string(mail.StateDelivered), "error", err.Error())
	}
}

// messageInPayload is the message_in event for e, delivered as relation rel.
// The subject and body are redacted; the body is cut to messageInLimit.
func messageInPayload(e *mail.Entry, rel string, redact func(string) string) map[string]any {
	body := redact(e.Body)
	truncated := len(body) > messageInLimit
	if truncated {
		body = body[:cutPoint(body, messageInLimit)]
	}
	return map[string]any{
		"id":        e.ID,
		"msg_kind":  string(e.Kind),
		"from":      map[string]any{"kind": e.From.Kind, "workspace": e.From.Workspace, "relation": rel},
		"reply_to":  e.ReplyTo,
		"thread":    e.Thread,
		"subject":   redact(e.Subject),
		"body":      body,
		"truncated": truncated,
	}
}

// cutPoint is the largest n ≤ limit where s[:n] ends on a whole character.
func cutPoint(s string, limit int) int {
	if limit >= len(s) {
		return len(s)
	}
	n := limit
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return n
}
