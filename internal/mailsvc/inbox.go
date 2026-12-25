package mailsvc

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
)

// The limits of a list (design §4.9).
const (
	defaultListLimit = 50
	maxListLimit     = 1000
	receiptBy        = "ws machine"
)

// unreadStates are the states of a message its recipient has not read.
var unreadStates = []mail.State{mail.StateQueued, mail.StateWritten, mail.StateDelivered, mail.StateHeld} //nolint:gochecknoglobals // a read-only table.

// agentSender resolves c, which must be an agent: a person has no mailbox of
// their own to read, only the watch.
func (s *Service) agentSender(c Identity) (sender, error) {
	f, err := s.resolveSender(c)
	if err != nil {
		return sender{}, err
	}
	if !f.isAgent() {
		return sender{}, mailapi.Errorf(mailapi.CodeUsage, "this is for agents; a person follows a workspace with watch")
	}
	return f, nil
}

// inboxPlan is a checked InboxRequest.
type inboxPlan struct {
	subject string // whose mail: the caller's, or a descendant's with child
	own     bool   // the caller's own mail: listing it delivers it
	kinds   []mail.Kind
	limit   int
	wait    time.Duration
}

// planInbox checks r for f.
func (s *Service) planInbox(f *sender, r *mailapi.InboxRequest) (inboxPlan, error) {
	p := inboxPlan{subject: f.party.Workspace, own: true, limit: r.Limit}
	switch {
	case r.CountOnly:
		return p, mailapi.Errorf(mailapi.CodeUsage, "count_only is answered by Count, not Inbox")
	case r.Limit < 0:
		return p, mailapi.Errorf(mailapi.CodeUsage, "limit must not be negative, got %d", r.Limit)
	case r.SinceSeq < 0:
		return p, mailapi.Errorf(mailapi.CodeUsage, "since_seq must not be negative, got %d", r.SinceSeq)
	case r.WaitMS < 0 || r.WaitMS > mail.MaxInboxWait.Milliseconds():
		return p, mailapi.Errorf(mailapi.CodeUsage, "wait_ms must be from 0 to %d, got %d", mail.MaxInboxWait.Milliseconds(), r.WaitMS)
	}
	p.wait = time.Duration(r.WaitMS) * time.Millisecond
	if p.limit == 0 {
		p.limit = defaultListLimit
	}
	p.limit = min(p.limit, maxListLimit)
	for _, k := range r.Kinds {
		if !mail.Kind(k).Valid() {
			return p, mailapi.Errorf(mailapi.CodeUsage, "%q is not a kind of message", k)
		}
		p.kinds = append(p.kinds, mail.Kind(k))
	}
	if r.From != "" && r.From != f.party.Workspace {
		// from only filters the caller's own mail, but naming a workspace
		// outside the tree must not even answer "nothing" (design §4.10).
		if _, ok := s.tree.Relation(f.party.Workspace, r.From); !ok {
			return p, mailapi.Errorf(mailapi.CodeNotInTree, "%s is not in the tree of %s", r.From, f.party.Workspace)
		}
	}
	if r.Child != "" {
		if rel, ok := s.tree.Relation(f.party.Workspace, r.Child); !ok || rel != relationChild {
			return p, mailapi.Errorf(mailapi.CodeNotInTree, "%s is not a descendant of %s; only a descendant's mail can be read", r.Child, f.party.Workspace)
		}
		p.subject, p.own = r.Child, false
	}
	return p, nil
}

// Inbox lists the messages to the caller that match r, oldest first, and
// delivers them (and marks them read with mark_read). With child it lists a
// descendant's mail, to and from it, and changes nothing. With wait_ms it
// blocks until there is something to list. The mailbox is the caller's tree's:
// there is no root input.
func (s *Service) Inbox(ctx context.Context, c Identity, r mailapi.InboxRequest) (mailapi.Inbox, error) { //nolint:gocritic // hugeParam: the request is passed by value (design §4.9).
	f, err := s.agentSender(c)
	if err != nil {
		return mailapi.Inbox{}, err
	}
	p, err := s.planInbox(&f, &r)
	if err != nil {
		return mailapi.Inbox{}, err
	}
	poll := s.newPoll(c, p.wait)
	defer poll.done()
	for {
		changed := s.changes.Changed(f.root)
		entries, more, err := s.selectInbox(ctx, &f, &p, &r)
		if err != nil {
			return mailapi.Inbox{}, err
		}
		if len(entries) > 0 || p.wait <= 0 {
			if p.own {
				if err = s.markPulled(ctx, &f, entries, r.MarkRead); err != nil {
					return mailapi.Inbox{}, err
				}
			}
			return s.inboxOf(&f, entries, more, r.SinceSeq), nil
		}
		timedOut, err := poll.block(ctx, changed)
		if err != nil {
			return mailapi.Inbox{}, err
		}
		if timedOut {
			return s.inboxOf(&f, nil, false, r.SinceSeq), nil
		}
	}
}

// Count is the answer to an inbox request with count_only: how many unread
// messages the caller has and how many of them are open questions or approval
// requests. It marks nothing and does not block.
func (s *Service) Count(ctx context.Context, c Identity, _ mailapi.InboxRequest) (mailapi.Counts, error) { //nolint:gocritic // hugeParam: the request is passed by value (design §4.9).
	f, err := s.agentSender(c)
	if err != nil {
		return mailapi.Counts{}, err
	}
	entries, err := s.queryAll(ctx, f.root, &mail.Query{To: f.party.Workspace, States: unreadStates})
	if err != nil {
		return mailapi.Counts{}, err
	}
	now := s.clock()
	var out mailapi.Counts
	for i := range entries {
		e := &entries[i]
		if !forMe(&f, e) || (e.ExpiresAt != nil && !e.ExpiresAt.After(now)) {
			continue
		}
		out.Unread++
		if isAsk(e) && !isClosed(e, now) {
			out.Questions++
		}
	}
	return out, nil
}

// selectInbox is the entries r selects for p's subject, oldest first, and
// whether more were left out by the limit.
func (s *Service) selectInbox(ctx context.Context, f *sender, p *inboxPlan, r *mailapi.InboxRequest) (entries []mail.Entry, more bool, err error) {
	base := mail.Query{Kinds: p.kinds, Thread: r.Thread, ID: r.ID, AfterSeq: r.SinceSeq}
	unreadOnly := !r.All && p.own && !r.Open && r.ID == "" && r.Thread == ""
	toQ, fromQ := base, base
	toQ.To, toQ.From = p.subject, r.From
	fromQ.From = p.subject
	if unreadOnly {
		toQ.States = unreadStates
	}
	queries := []mail.Query{toQ}
	if (r.All || !p.own) && !r.Open && (r.From == "" || r.From == p.subject) {
		queries = append(queries, fromQ)
	}
	var merged []mail.Entry
	for i := range queries {
		got, qerr := s.queryAll(ctx, f.root, &queries[i])
		if qerr != nil {
			return nil, false, qerr
		}
		merged = append(merged, got...)
	}
	slices.SortFunc(merged, func(x, y mail.Entry) int { return cmp.Compare(x.Seq, y.Seq) })
	merged = slices.CompactFunc(merged, func(x, y mail.Entry) bool { return x.ID == y.ID })
	entries = s.openOnly(merged, r.Open)
	if len(entries) > p.limit {
		entries, more = entries[:p.limit], true
	}
	return entries, more, nil
}

// openOnly is merged, or with open only its open questions and approval requests.
func (s *Service) openOnly(merged []mail.Entry, open bool) []mail.Entry {
	if !open {
		return merged
	}
	now := s.clock()
	return slices.DeleteFunc(merged, func(e mail.Entry) bool { return !isAsk(&e) || isClosed(&e, now) })
}

// queryAll is queryAll over the service's store, with its error for the caller.
func (s *Service) queryAll(ctx context.Context, root string, query *mail.Query) ([]mail.Entry, error) {
	all, err := queryAll(ctx, s.store, root, query)
	if err != nil {
		return nil, s.readError(err)
	}
	return all, nil
}

// queryAll is every match of q in root: the store returns at most 1000 of the
// oldest, so it asks again after the last one it got.
func queryAll(ctx context.Context, store Store, root string, query *mail.Query) ([]mail.Entry, error) {
	q := *query
	q.Limit = maxListLimit
	var all []mail.Entry
	for {
		got, err := store.Query(ctx, root, q)
		if err != nil {
			return nil, err //nolint:wrapcheck // the callers say what failed.
		}
		all = append(all, got...)
		if len(got) < maxListLimit {
			return all, nil
		}
		q.AfterSeq = got[len(got)-1].Seq
	}
}

// inboxOf is the answer for entries; next_seq is the last one's seq, or since.
func (s *Service) inboxOf(f *sender, entries []mail.Entry, more bool, since int64) mailapi.Inbox {
	rel := s.relationFunc(f)
	out := mailapi.Inbox{Messages: make([]mailapi.Entry, 0, len(entries)), More: more, NextSeq: since}
	for i := range entries {
		out.Messages = append(out.Messages, mailapi.EntryOf(&entries[i], rel))
		out.NextSeq = max(out.NextSeq, entries[i].Seq)
	}
	return out
}

// markPulled writes the receipts of a pull read: delivered, and read when
// markRead, for each entry addressed to the sender on this machine. It updates
// the entries' state to match.
func (s *Service) markPulled(ctx context.Context, f *sender, entries []mail.Entry, markRead bool) error {
	for i := range entries {
		e := &entries[i]
		if !forMe(f, e) {
			continue
		}
		if e.State == mail.StateQueued || e.State == mail.StateWritten {
			if err := s.store.Receipt(ctx, f.root, mail.Receipt{ID: e.ID, State: mail.StateDelivered, At: s.clock().UTC(), By: receiptBy}); err != nil {
				return s.storeError(fmt.Errorf("recording that %s was delivered: %w", e.ID, err))
			}
			e.State = mail.StateDelivered
		}
		if markRead && (e.State == mail.StateDelivered || e.State == mail.StateHeld) {
			if err := s.store.Receipt(ctx, f.root, mail.Receipt{ID: e.ID, State: mail.StateRead, At: s.clock().UTC(), By: receiptBy}); err != nil {
				return s.storeError(fmt.Errorf("recording that %s was read: %w", e.ID, err))
			}
			e.State = mail.StateRead
		}
	}
	return nil
}

// forMe is whether e is addressed to the sender, an agent on this machine.
func forMe(f *sender, e *mail.Entry) bool {
	return e.To.Kind == mail.PartyAgent && e.To.Workspace == f.party.Workspace && e.To.Environment == ""
}

// isAsk is whether e is a question or an approval request.
func isAsk(e *mail.Entry) bool {
	return e.Kind == mail.KindQuestion || e.Kind == mail.KindApprovalRequest
}

// isClosed is whether e no longer takes an answer, or has one.
func isClosed(e *mail.Entry, now time.Time) bool {
	return e.State == mail.StateAnswered || e.State == mail.StateExpired || e.State == mail.StateCancelled ||
		(e.ExpiresAt != nil && !e.ExpiresAt.After(now))
}
