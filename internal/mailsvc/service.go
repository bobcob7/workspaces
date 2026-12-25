// Package mailsvc is the logic of the daemon's mail service (design §4.9): who
// may message whom, what a message must look like, and what is stored. It
// knows no HTTP and touches no file: the store, the workspace tree, the
// delivery wake-up and the interrupt come in as interfaces.
package mailsvc

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
)

// Identity is what the HTTP layer resolved from the connection (design §4.10).
type Identity struct {
	Kind      string // "agent" or "person"
	Workspace string // verified when Bound, else claimed
	Bound     bool   // the peer pid belongs to this workspace's daemon-held session
}

// Service is the mail service. Its methods take the resolved Identity and the
// request; a request has no `from`, the service writes it.
type Service struct {
	store     Store
	tree      Tree
	notify    Notifier
	clock     func() time.Time
	interrupt Interrupter
	approver  Approver
	log       *slog.Logger
	polls     *pollSet
	changes   *NotifyingStore
	person    bool
	// rootLocks is a lock per mailbox root, guarded by locksMu; see lockRoot.
	locksMu   sync.Mutex
	rootLocks map[string]*sync.Mutex
}

// Option customizes a Service.
type Option func(*Service)

// WithInterrupter sets what Cancel calls to stop the recipient's turn. Without
// it a cancel is stored and the recipient is notified, nothing more.
func WithInterrupter(i Interrupter) Option { return func(s *Service) { s.interrupt = i } }

// WithApprover sets what Reply calls to hand a parent's decision on an approval
// request to the child's session. Without it a decision is only stored.
func WithApprover(a Approver) Option { return func(s *Service) { s.approver = a } }

// WithLogger sets the logger; the default discards.
func WithLogger(l *slog.Logger) Option { return func(s *Service) { s.log = l } }

// WithPerson lets agents message the person; without it, person is refused
// with person_unavailable.
func WithPerson() Option { return func(s *Service) { s.person = true } }

// New returns a Service over store. clock gives the time of a send. The store
// is wrapped in a NotifyingStore unless it is one already, so that what the
// service writes wakes its own long-polls; the daemon passes the same
// NotifyingStore to delivery (design §4.8).
func New(store Store, tree Tree, notify Notifier, clock func() time.Time, opts ...Option) *Service {
	changes, ok := store.(*NotifyingStore)
	if !ok {
		changes = NewNotifyingStore(store)
	}
	s := &Service{store: changes, changes: changes, tree: tree, notify: notify, clock: clock, log: slog.New(slog.DiscardHandler), polls: newPollSet(), rootLocks: map[string]*sync.Mutex{}}
	for _, o := range opts {
		o(s)
	}
	return s
}

// lockRoot takes root's lock, which makes "read a question's state, then
// close it" one step. Nothing that blocks may run under it.
func (s *Service) lockRoot(root string) (unlock func()) {
	s.locksMu.Lock()
	mu, ok := s.rootLocks[root]
	if !ok {
		mu = &sync.Mutex{}
		s.rootLocks[root] = mu
	}
	s.locksMu.Unlock()
	mu.Lock()
	return mu.Unlock
}

// sender is a resolved caller: its party in a message and the root of the
// mailbox it writes (agents: their own tree; a person: the tree of the target).
type sender struct {
	id    Identity
	party mail.Party
	root  string // "" for a person until a target is known
}

// resolveSender checks the identity and returns who the messages are from.
func (s *Service) resolveSender(c Identity) (sender, error) {
	switch c.Kind {
	case mailapi.KindAgent:
		root, ok := s.tree.Root(c.Workspace)
		if !ok {
			return sender{}, mailapi.Errorf(mailapi.CodeNotInTree, "%q is not a workspace of this machine", c.Workspace)
		}
		return sender{id: c, party: mail.Party{Kind: mail.PartyAgent, Workspace: c.Workspace}, root: root}, nil
	case mailapi.KindPerson:
		if c.Bound {
			return sender{}, mailapi.Errorf(mailapi.CodePersonOnly, "this connection belongs to an agent session; only a person may act as the person")
		}
		return sender{id: c, party: mail.Party{Kind: mail.PartyPerson}}, nil
	}
	return sender{}, mailapi.Errorf(mailapi.CodeUsage, "caller kind %q is not agent or person", c.Kind)
}

// isAgent is whether the sender is a workspace.
func (f *sender) isAgent() bool { return f.party.Kind == mail.PartyAgent }

// relationFunc gives a workspace's relation to the sender, for the answers.
func (s *Service) relationFunc(f *sender) func(*mail.Party) string {
	return func(p *mail.Party) string {
		if !f.isAgent() {
			return ""
		}
		rel, _ := s.tree.Relation(f.party.Workspace, p.Workspace)
		return rel
	}
}

// storeError gives an error of the store its code (design §4.9).
func (s *Service) storeError(err error) error {
	switch {
	case errors.Is(err, mail.ErrTooLarge):
		return mailapi.Wrap(mailapi.CodeMessageTooLarge, err)
	case errors.Is(err, mail.ErrUsage):
		return mailapi.Wrap(mailapi.CodeUsage, err)
	case errors.Is(err, mail.ErrRateLimited):
		e := mailapi.Wrap(mailapi.CodeRateLimited, err)
		if rl, ok := errors.AsType[*mail.RateLimitError](err); ok {
			e.Details = map[string]any{"retry_after_s": int(math.Ceil(rl.RetryAfter.Seconds()))}
		}
		return e
	case errors.Is(err, mail.ErrTooManyOpen):
		return mailapi.Wrap(mailapi.CodeTooManyOpen, err)
	case errors.Is(err, mail.ErrFull):
		return mailapi.Wrap(mailapi.CodeMailboxFull, err)
	case errors.Is(err, mail.ErrNoMessage):
		return mailapi.Wrap(mailapi.CodeNoMessage, err)
	case errors.Is(err, mail.ErrAlreadyAnswered):
		return mailapi.Wrap(mailapi.CodeAlreadyAnswered, err)
	}
	// Anything else is ours: log the cause, tell the caller nothing of it.
	s.log.Error("mail store failed", "error", err)
	return &mailapi.Error{Code: mailapi.CodeInternal, Message: "the mailbox could not be written", Err: err}
}

// readError is the internal error for a mailbox that could not be read.
func (s *Service) readError(err error) error {
	s.log.Error("mail store read failed", "error", err)
	return &mailapi.Error{Code: mailapi.CodeInternal, Message: "the mailbox could not be read", Err: err}
}

// entryByID is message id of root's log, or no_message.
func (s *Service) entryByID(ctx context.Context, root, id string) (mail.Entry, error) {
	entries, err := s.store.Query(ctx, root, mail.Query{ID: id, Limit: 1})
	if err != nil {
		return mail.Entry{}, s.readError(err)
	}
	if len(entries) == 0 {
		return mail.Entry{}, mailapi.Wrap(mailapi.CodeNoMessage, fmt.Errorf("no message %s: %w", id, mail.ErrNoMessage))
	}
	return entries[0], nil
}

// put stores msg in root's log and wakes the recipient. A repeated message
// (idempotency key or id) is the stored one, with duplicate true and no wake-up.
func (s *Service) put(ctx context.Context, root string, msg *mail.Message) (mail.Entry, bool, error) {
	got, err := s.store.Append(ctx, root, *msg)
	duplicate := errors.Is(err, mail.ErrDuplicate)
	if err != nil && !duplicate {
		return mail.Entry{}, false, s.storeError(err)
	}
	entry := mail.Entry{Message: got, State: mail.StateQueued}
	stored, qerr := s.store.Query(ctx, root, mail.Query{ID: got.ID, Limit: 1})
	if qerr != nil {
		// The message is stored; only its current state could not be read.
		// Log it rather than hide a failing store behind a made-up entry.
		s.log.ErrorContext(ctx, "mail store read failed after append", "id", got.ID, "error", qerr)
	}
	if len(stored) > 0 {
		entry = stored[0]
	}
	if !duplicate {
		s.wake(&got.To)
	}
	return entry, duplicate, nil
}

// wake tells the delivery side that mail for p is stored; only an agent on
// this machine has a session here.
func (s *Service) wake(p *mail.Party) {
	if p.Kind == mail.PartyAgent && p.Environment == "" {
		s.notify.Notify(p.Workspace)
	}
}

// sentOf is the answer for a stored entry.
func (s *Service) sentOf(f *sender, e *mail.Entry, duplicate bool, relation string) mailapi.Sent {
	to := mailapi.PartyOf(&e.To, s.relationFunc(f))
	if relation != "" {
		to.Relation = relation
	}
	return mailapi.Sent{ID: e.ID, Seq: e.Seq, Thread: e.Thread, Kind: e.Kind, To: to, State: e.State, Duplicate: duplicate}
}

// priorByKey is the sender's earlier message with idempotency key, if any.
func (s *Service) priorByKey(ctx context.Context, f *sender, root, key string) (mail.Entry, bool, error) {
	if key == "" {
		return mail.Entry{}, false, nil
	}
	q := mail.Query{IdempotencyKey: key, Limit: maxListLimit}
	if f.isAgent() {
		q.From = f.party.Workspace
	} else {
		q.Party = mail.PartyPerson
	}
	// The store filters by key, so a page is short unless the key is reused
	// more than maxListLimit times; page on until one comes back short.
	for {
		entries, err := s.store.Query(ctx, root, q)
		if err != nil {
			return mail.Entry{}, false, s.readError(err)
		}
		for i := range entries {
			if entries[i].From == f.party {
				return entries[i], true, nil
			}
		}
		if len(entries) < maxListLimit {
			return mail.Entry{}, false, nil
		}
		q.AfterSeq = entries[len(entries)-1].Seq
	}
}

// needText refuses a blank body.
func needText(body string) error {
	if strings.TrimSpace(body) == "" {
		return mailapi.Errorf(mailapi.CodeUsage, "give the message text")
	}
	return nil
}

// closedWord says why q no longer takes an answer.
func closedWord(q *mail.Entry) string {
	if q.State == mail.StateCancelled {
		return "cancelled"
	}
	return "expired"
}

// checkAnswerable refuses an answer to a message that isn't addressed to the
// sender (no_message), is answered (already_answered) or is closed
// (not_a_question).
func (s *Service) checkAnswerable(f *sender, q *mail.Entry) error {
	if q.To.Kind != f.party.Kind || q.To.Workspace != f.party.Workspace || q.To.Environment != "" {
		return mailapi.Wrap(mailapi.CodeNoMessage, fmt.Errorf("no message %s addressed to you: %w", q.ID, mail.ErrNoMessage))
	}
	if q.State == mail.StateAnswered {
		return mailapi.Wrap(mailapi.CodeAlreadyAnswered, fmt.Errorf("%s is already answered: %w", q.ID, mail.ErrAlreadyAnswered))
	}
	if q.State == mail.StateExpired || q.State == mail.StateCancelled || (q.ExpiresAt != nil && !q.ExpiresAt.After(s.clock())) {
		return mailapi.Errorf(mailapi.CodeNotAQuestion, "%s is %s: it no longer takes an answer", q.ID, closedWord(q))
	}
	return nil
}

// involves is whether f sent or was sent e.
func involves(f *sender, e *mail.Entry) bool {
	return partyIs(&e.From, &f.party) || partyIs(&e.To, &f.party)
}

func partyIs(a, b *mail.Party) bool {
	return a.Kind == b.Kind && a.Workspace == b.Workspace && a.Environment == b.Environment
}
