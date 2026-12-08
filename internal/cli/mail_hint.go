package cli

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"github.com/bobcob7/workspaces/internal/mail"
)

// maxAskDetail is how many characters of a message's body name it in a
// blocked detail when it has no subject (design §6.3).
const maxAskDetail = 80

// isMailVerb is whether name is a ws machine verb that reads or writes the
// mailbox itself, and so doesn't add the unread hint (design §6.4).
func isMailVerb(name string) bool {
	switch name {
	case "send", "ask", "reply", "inbox":
		return true
	}
	return false
}

// unreadStates are the states of a message its recipient has not read yet.
func unreadStates() []mail.State {
	return []mail.State{mail.StateQueued, mail.StateWritten, mail.StateDelivered, mail.StateHeld}
}

// isClosed is whether a question or approval request no longer takes an
// answer: answered, expired, cancelled, or past its expiry.
func isClosed(e *mail.Entry, now time.Time) bool {
	return e.State == mail.StateAnswered || e.State == mail.StateExpired || e.State == mail.StateCancelled ||
		(e.ExpiresAt != nil && !e.ExpiresAt.After(now))
}

// hintApplies is whether cmd is a ws machine verb that adds the unread hint.
func hintApplies(cmd *cobra.Command) bool {
	for c := cmd; c != nil && c.Parent() != nil; c = c.Parent() {
		if c.Name() == "machine" && c.Parent().Parent() == nil {
			return !isMailVerb(cmd.Name()) || cmd.Parent() != c
		}
	}
	return false
}

// addMailHint appends the unread hint to the warnings when cmd is a ws
// machine verb and the caller has unread messages. Reading the mailbox is
// best effort: a failure adds nothing, the mail verbs report their own.
func (a *App) addMailHint(ctx context.Context, cmd *cobra.Command) {
	if a.mail == nil || !hintApplies(cmd) {
		return
	}
	m, err := a.mailActor()
	if err != nil {
		return
	}
	entries, err := a.queryAll(ctx, m.root, &mail.Query{To: m.id, States: unreadStates()})
	if err != nil {
		return
	}
	now := a.now()
	var unread []mail.Entry
	for i := range entries {
		e := &entries[i]
		if e.To.Kind == mail.PartyAgent && e.To.Environment == "" && (e.ExpiresAt == nil || e.ExpiresAt.After(now)) {
			unread = append(unread, *e)
		}
	}
	if len(unread) == 0 {
		return
	}
	a.warned = append(a.warned, unreadHint(&m, unread))
}

// unreadHint is the hint for entries: how many, grouped by kind and sender.
func unreadHint(m *mailActor, entries []mail.Entry) string {
	type group struct{ kind, from string }
	var order []group
	counts := map[group]int{}
	for i := range entries {
		g := group{kindWord(entries[i].Kind), senderWord(m, &entries[i].From)}
		if counts[g] == 0 {
			order = append(order, g)
		}
		counts[g]++
	}
	parts := make([]string, 0, len(order))
	for _, g := range order {
		parts = append(parts, fmt.Sprintf("%s from %s", plural(counts[g], g.kind), g.from))
	}
	return fmt.Sprintf("%s (%s); run ws machine inbox", plural(len(entries), "unread message"), strings.Join(parts, ", "))
}

// kindWord is a kind as a person says it.
func kindWord(k mail.Kind) string {
	return strings.ReplaceAll(string(k), "_", " ")
}

// senderWord is who sent a message, relative to the actor.
func senderWord(m *mailActor, p *mail.Party) string {
	switch p.Kind {
	case mail.PartyPerson:
		return "a person"
	case mail.PartyWS:
		return "ws"
	}
	switch m.relationOf(p.Workspace) {
	case relationParent:
		return "your parent"
	case relationAncestor:
		return "an ancestor"
	case relationChild:
		return "a child"
	}
	return "another workspace"
}

// openAsks is the open questions and approval requests to workspace id, oldest first.
func (a *App) openAsks(ctx context.Context, root, id string) ([]mail.Entry, error) {
	entries, err := a.queryAll(ctx, root, &mail.Query{To: id, Kinds: []mail.Kind{mail.KindQuestion, mail.KindApprovalRequest}})
	if err != nil {
		return nil, err
	}
	now := a.now()
	open := entries[:0]
	for i := range entries {
		if e := &entries[i]; e.To.Kind == mail.PartyAgent && e.To.Environment == "" && !isClosed(e, now) {
			open = append(open, *e)
		}
	}
	return open, nil
}

// askMessageJSON is an open question or approval request in ws machine wait
// and children: its subject and options only, never its body (design §6.3).
type askMessageJSON struct {
	ID        string    `json:"id"`
	Kind      mail.Kind `json:"kind"`
	From      string    `json:"from"`
	Subject   string    `json:"subject"`
	Options   []string  `json:"options"`
	CreatedAt time.Time `json:"created_at"`
}

// asksFrom is the entries sent by a workspace in from (any when nil), as
// message items.
func asksFrom(entries []mail.Entry, from map[string]bool) []askMessageJSON {
	var out []askMessageJSON
	for i := range entries {
		e := &entries[i]
		if e.From.Kind != mail.PartyAgent || (from != nil && !from[e.From.Workspace]) {
			continue
		}
		out = append(out, askMessageJSON{
			ID: e.ID, Kind: e.Kind, From: e.From.Workspace, Subject: e.Subject, Options: nonNil(e.Options), CreatedAt: e.CreatedAt,
		})
	}
	return out
}

// askDetail names an ask in a blocked detail: its kind and id, then its
// subject or the first characters of its body.
func askDetail(e *mail.Entry) string {
	text := e.Subject
	if text == "" {
		text = strings.Join(strings.Fields(e.Body), " ")
		if utf8.RuneCountInString(text) > maxAskDetail {
			text = string([]rune(text)[:maxAskDetail])
		}
	}
	return fmt.Sprintf("%s %s: %s", e.Kind, e.ID, text)
}

// childAsks is the open asks to the caller for ws machine children; a
// mailbox that can't be read is one warning, not a failure.
func (a *App) childAsks(ctx context.Context, root, caller string) []mail.Entry {
	if a.mail == nil {
		return nil
	}
	asks, err := a.openAsks(ctx, root, caller)
	if err != nil {
		a.warned = append(a.warned, fmt.Sprintf("couldn't read the mailbox for questions: %v", err))
		return nil
	}
	return asks
}
