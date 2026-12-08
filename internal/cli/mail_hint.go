package cli

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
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
// machine verb and the caller has unread messages. It asks the daemon with
// count_only, without starting one and for no longer than a second: a daemon
// that is down, slow or older adds nothing, silently (design §4.11). The mail
// verbs report their own mail.
func (a *App) addMailHint(ctx context.Context, cmd *cobra.Command) {
	if a.dialMail == nil || !hintApplies(cmd) {
		return
	}
	caller, err := a.mailCaller()
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, mailHintTimeout)
	defer cancel()
	client, err := a.dialMail(ctx, false)
	if err != nil {
		return
	}
	counts, err := client.MailCount(ctx, mailapi.InboxRequest{Caller: caller})
	if err != nil || counts.Unread == 0 {
		return
	}
	a.warned = append(a.warned, unreadHint(counts))
}

// unreadHint is the hint for counts: how many messages are unread, and how
// many of those are questions or approval requests still open.
func unreadHint(counts mailapi.Counts) string {
	hint := plural(counts.Unread, "unread message")
	if counts.Questions > 0 {
		hint += fmt.Sprintf(" (%d to answer)", counts.Questions)
	}
	return hint + "; run ws machine inbox"
}

// openAsks is the open questions and approval requests to the caller, oldest
// first, from the daemon: without starting one.
func (a *App) openAsks(ctx context.Context) ([]mailapi.Entry, error) {
	caller, err := a.mailCaller()
	if err != nil {
		return nil, err
	}
	client, err := a.dialMail(ctx, false)
	if err != nil {
		return nil, err
	}
	got, err := client.MailInbox(ctx, mailapi.InboxRequest{Caller: caller, Open: true, Limit: maxOpenAsks})
	if err != nil {
		return nil, fmt.Errorf("reading the open questions: %w", err)
	}
	return got.Messages, nil
}

// maxOpenAsks is how many open asks wait and children read: the most a call returns.
const maxOpenAsks = 1000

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
func asksFrom(entries []mailapi.Entry, from map[string]bool) []askMessageJSON {
	var out []askMessageJSON
	for i := range entries {
		e := &entries[i]
		if e.From.Kind != mailapi.KindAgent || (from != nil && !from[e.From.Workspace]) {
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
func askDetail(e *mailapi.Entry) string {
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
// mailbox that can't be read is one warning, not a failure, and a daemon that
// isn't running has none.
func (a *App) childAsks(ctx context.Context) []mailapi.Entry {
	if a.dialMail == nil {
		return nil
	}
	asks, err := a.openAsks(ctx)
	if err != nil {
		if !isDaemonDown(err) {
			a.warned = append(a.warned, fmt.Sprintf("couldn't read the mailbox for questions: %v", err))
		}
		return nil
	}
	return asks
}

// isDaemonDown is whether err is the daemon not running, which wait and
// children treat as no questions rather than a failure (design §4.11).
func isDaemonDown(err error) bool {
	return hasErrorCode(err, codeDaemonUnavailable)
}
