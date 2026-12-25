package mailsvc

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
)

// ErrNoTyping is a Typer's answer for a workspace whose agent gets its mail
// some other way, such as headless Claude: nothing is typed or recorded.
var ErrNoTyping = errors.New("the agent isn't typed to")

// answerNotice is all that is ever typed: no text of a question or an answer.
const answerNotice = "Your question was answered; run `ws machine inbox`"

// The timings of the typist (notifications design §9).
const (
	// noticeAge covers the gap between two rounds of ask --wait.
	noticeAge      = 5 * time.Second
	lookInterval   = 30 * time.Second
	notTypedDelay  = 30 * time.Second
	undeliverDelay = 5 * time.Minute
	maxTries       = 3
	attemptLimit   = 60 * time.Second
)

// noReason is the receipt's detail for a failure the Typer didn't explain.
const noReason = "ws couldn't type the notice"

// Typist types a notice into the session of an agent whose question the person
// answered while nothing was waiting for the answer. It runs one goroutine.
type Typist struct {
	store *NotifyingStore
	tree  Tree
	typer Typer
	clock func() time.Time
	log   *slog.Logger
	// pending is read by the daemon's idle check.
	pending atomic.Bool
	// seen is what is remembered of each answer; only Run's goroutine uses it.
	seen map[string]*noticeState
}

// noticeState is what the typist remembers of one answer.
type noticeState struct {
	root   string    // of the mailbox that holds the answer
	next   time.Time // no attempt before this
	reason string    // of the held receipt last written
	tries  int       // attempts Claude didn't record
	done   bool      // never to be typed about again
}

// notice is an answer that may need typing about.
type notice struct {
	root, workspace, id, question string
	made                          time.Time
	state                         *noticeState
}

// NewTypist returns a Typist over store, which must be the one the service
// uses, so that it sees who is waiting for an answer.
func NewTypist(store *NotifyingStore, tree Tree, typer Typer, clock func() time.Time, log *slog.Logger) *Typist {
	return &Typist{store: store, tree: tree, typer: typer, clock: clock, log: log, seen: map[string]*noticeState{}}
}

// Run looks for answers at start, after every write to a mailbox and at least
// every 30 s, until ctx ends.
func (t *Typist) Run(ctx context.Context) {
	for ctx.Err() == nil {
		changed := t.store.ChangedAny()
		next := t.look(ctx)
		timer := time.NewTimer(max(next.Sub(t.clock()), 0))
		select {
		case <-ctx.Done():
		case <-changed:
		case <-timer.C:
		}
		timer.Stop()
	}
}

// Pending reports whether a notice is still to be typed.
func (t *Typist) Pending() bool { return t.pending.Load() }

// look makes the attempts that are due, one workspace after another, and
// returns when to look again.
func (t *Typist) look(ctx context.Context) time.Time {
	found, unread, err := t.find(ctx)
	if err != nil {
		// Nothing is known: forget nothing, and don't let the daemon exit.
		t.log.ErrorContext(ctx, "listing workspaces for late answers", "error", err)
		t.pending.Store(true)
		return t.clock().Add(lookInterval)
	}
	t.forget(found, unread)
	t.setPending()
	// Approvals go first: each says "just blocked".
	approving := t.approve(ctx)
	for _, group := range byWorkspace(found) {
		if approving[group[0].workspace] {
			continue
		}
		if ctx.Err() != nil {
			break
		}
		t.attempt(ctx, group)
	}
	t.setPending()
	now := t.clock()
	next := now.Add(lookInterval)
	approvals := t.store.pendingApprovals()
	for i := range approvals {
		p := &approvals[i]
		due := p.next
		if !due.After(now) {
			due = p.made.Add(approvalLife)
		}
		if due.After(now) && due.Before(next) {
			next = due
		}
	}
	for i := range found {
		due := later(found[i].state.next, found[i].made.Add(noticeAge))
		if !found[i].state.done && due.After(now) && due.Before(next) {
			next = due
		}
	}
	return next
}

// find lists the person's answers to agents of this machine that nobody has
// taken. unread are the roots whose mailbox couldn't be read; err is that the
// workspaces couldn't be listed at all.
func (t *Typist) find(ctx context.Context) (found []notice, unread map[string]bool, err error) {
	view, err := t.tree.Snapshot()
	if err != nil {
		return nil, nil, err //nolint:wrapcheck // the caller logs it.
	}
	unread = map[string]bool{}
	for _, root := range view.Roots() {
		entries, qerr := t.store.Query(ctx, root, mail.Query{
			Party: mail.PartyPerson, Kinds: []mail.Kind{mail.KindAnswer},
			States: []mail.State{mail.StateQueued, mail.StateHeld}, Limit: 1000,
		})
		if qerr != nil {
			t.log.ErrorContext(ctx, "reading the mailbox for late answers", "root", root, "error", qerr)
			unread[root] = true
			continue
		}
		for i := range entries {
			e := &entries[i]
			if e.From.Kind != mail.PartyPerson || e.To.Kind != mail.PartyAgent || e.To.Environment != "" {
				continue
			}
			key := awaitKey(root, e.ID)
			state, ok := t.seen[key]
			if !ok {
				state = &noticeState{root: root}
				t.seen[key] = state
			}
			found = append(found, notice{root: root, workspace: e.To.Workspace, id: e.ID, question: e.ReplyTo, made: e.CreatedAt, state: state})
		}
	}
	return found, unread, nil
}

// setPending counts what is remembered, which includes the answers of a
// mailbox that can't be read now.
func (t *Typist) setPending() {
	if len(t.store.pendingApprovals()) > 0 {
		t.pending.Store(true)
		return
	}
	for _, state := range t.seen {
		if !state.done {
			t.pending.Store(true)
			return
		}
	}
	t.pending.Store(false)
}

// forget drops what is remembered of answers that are no longer open. What is
// in an unread mailbox is kept.
func (t *Typist) forget(found []notice, unread map[string]bool) {
	kept := make(map[string]*noticeState, len(found))
	for key, state := range t.seen {
		if unread[state.root] {
			kept[key] = state
		}
	}
	for i := range found {
		kept[awaitKey(found[i].root, found[i].id)] = found[i].state
	}
	t.seen = kept
}

// byWorkspace groups found by the workspace to type to, in the order found.
func byWorkspace(found []notice) [][]notice {
	var groups [][]notice
	at := map[string]int{}
	for i := range found {
		n := found[i]
		j, ok := at[n.workspace]
		if !ok {
			j = len(groups)
			at[n.workspace] = j
			groups = append(groups, nil)
		}
		groups[j] = append(groups[j], n)
	}
	return groups
}

// open is whether n may be typed about now: old enough, not awaited by an ask
// --wait, and still unread. Awaited is asked first: a wait marks the answer
// read before it lets go.
func (t *Typist) open(ctx context.Context, n *notice) bool {
	if n.state.done || t.clock().Sub(n.made) < noticeAge || t.store.Awaited(n.root, n.question) {
		return false
	}
	entries, err := t.store.Query(ctx, n.root, mail.Query{ID: n.id, Limit: 1})
	if err != nil {
		t.log.ErrorContext(ctx, "reading a late answer", "id", n.id, "error", err)
		return false
	}
	return len(entries) == 1 && (entries[0].State == mail.StateQueued || entries[0].State == mail.StateHeld)
}

// attempt types one notice for the open answers of one workspace, if any of
// them is due, and records what came of it.
func (t *Typist) attempt(ctx context.Context, group []notice) {
	var open []notice
	due := map[string]bool{}
	for i := range group {
		if t.open(ctx, &group[i]) {
			open = append(open, group[i])
			if !group[i].state.next.After(t.clock()) {
				due[group[i].id] = true
			}
		}
	}
	if len(due) == 0 {
		return
	}
	limited, cancel := context.WithTimeout(ctx, attemptLimit)
	defer cancel()
	err := t.typer.Type(limited, open[0].workspace, answerNotice)
	// The daemon is stopping: whatever failed says nothing about the agent.
	if err != nil && ctx.Err() != nil {
		return
	}
	refusal, refused := errors.AsType[NotTyped](err)
	for i := range open {
		n := &open[i]
		switch {
		case err == nil:
			n.state.done = true
			t.receipt(context.WithoutCancel(ctx), n, mail.StateDelivered, "")
		case errors.Is(err, ErrNoTyping):
			n.state.done = true
		case !due[n.id]:
			// Its own delay hasn't passed: a failure now is not a try of it.
		case refused && !refusal.Retry():
			n.state.tries++
			n.state.done = n.state.tries >= maxTries
			n.state.next = t.clock().Add(undeliverDelay)
			t.hold(ctx, n, refusal.Reason())
		case refused:
			n.state.next = t.clock().Add(notTypedDelay)
			t.hold(ctx, n, refusal.Reason())
		default:
			t.log.WarnContext(ctx, "typing a notice", "workspace", n.workspace, "error", err)
			n.state.next = t.clock().Add(notTypedDelay)
			t.hold(ctx, n, noReason)
		}
	}
}

// hold writes a held receipt when the reason is new, so the log doesn't grow
// with every attempt.
func (t *Typist) hold(ctx context.Context, n *notice, reason string) {
	if n.state.reason != reason && t.receipt(ctx, n, mail.StateHeld, reason) {
		n.state.reason = reason
	}
}

func (t *Typist) receipt(ctx context.Context, n *notice, state mail.State, detail string) bool {
	err := t.store.Receipt(ctx, n.root, mail.Receipt{ID: n.id, State: state, At: t.clock().UTC(), By: receiptBy, Detail: detail})
	if err != nil {
		t.log.ErrorContext(ctx, "recording a late answer's notice", "id", n.id, "state", state, "error", err)
	}
	return err == nil
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// approve types the approvals that are due, and returns the workspaces that
// still have one to type.
func (t *Typist) approve(ctx context.Context) map[string]bool {
	waiting := map[string]bool{}
	approvals := t.store.pendingApprovals()
	for i := range approvals {
		p := &approvals[i]
		if ctx.Err() != nil {
			break
		}
		t.approveOne(ctx, p)
		if _, ok := t.store.approvalOf(p.root, p.id); ok {
			waiting[p.workspace] = true
		}
	}
	return waiting
}

// approveOne types p if it is due, and drops it once it is typed, out of date,
// or its item no longer takes it. Only a refusal that says nothing was typed
// is tried again: anything else may have reached Claude, which would then be
// told twice to run the command.
func (t *Typist) approveOne(ctx context.Context, p *pendingApproval) {
	if !t.begin(ctx, p) {
		return
	}
	limited, cancel := context.WithTimeout(ctx, attemptLimit)
	defer cancel()
	err := t.typer.Type(limited, p.workspace, approvalText(p.command))
	t.store.items.Lock()
	defer t.store.items.Unlock()
	// What came of it is recorded even when the daemon is stopping.
	t.finish(context.WithoutCancel(ctx), p, err)
}

// begin is whether to type p now. Before it says so it records that p may have
// been typed, which stays if nothing more is heard: a crash, or a receipt that
// can't be written. Without that record nothing is typed.
func (t *Typist) begin(ctx context.Context, p *pendingApproval) bool {
	t.store.items.Lock()
	defer t.store.items.Unlock()
	now := t.clock()
	if now.Sub(p.made) >= approvalLife {
		t.release(ctx, p)
		return false
	}
	if p.next.After(now) {
		return false
	}
	items, err := itemsOf(ctx, t.store, p.root, p.workspace, mailapi.ItemBlockedAction)
	if err != nil {
		t.log.ErrorContext(ctx, "reading a blocked action to approve", "id", p.id, "error", err)
		return false
	}
	if !newestIs(items, p.id) || !openItem(&items[len(items)-1]) {
		t.release(ctx, p)
		return false
	}
	if !t.receipt(ctx, &notice{root: p.root, id: p.id}, mail.StateHeld, spentDetail("ws was typing it")) {
		t.store.holdApproval(p, p.reason, now.Add(notTypedDelay))
		return false
	}
	return true
}

// finish records what came of typing p.
func (t *Typist) finish(ctx context.Context, p *pendingApproval, err error) {
	item := &notice{root: p.root, id: p.id}
	refusal, refused := errors.AsType[NotTyped](err)
	switch {
	case err == nil:
		t.receipt(ctx, item, mail.StateRead, allowedDetail)
		t.store.dropApproval(p)
	case errors.Is(err, ErrNoTyping):
		t.release(ctx, p)
	case refused && refusal.Retry():
		// Held first: the receipt wakes the feed, which then reads it.
		t.store.holdApproval(p, refusal.Reason(), t.clock().Add(notTypedDelay))
		t.receipt(ctx, item, mail.StateHeld, refusal.Reason())
	default:
		reason := noReason
		if refused {
			reason = refusal.Reason()
		}
		t.log.WarnContext(ctx, "an approval may not have been typed", "workspace", p.workspace, "error", err)
		t.receipt(ctx, item, mail.StateHeld, spentDetail(reason))
		t.store.dropApproval(p)
	}
}

// release drops an approval that was not typed; its item offers it again.
func (t *Typist) release(ctx context.Context, p *pendingApproval) {
	t.receipt(ctx, &notice{root: p.root, id: p.id}, mail.StateQueued, "")
	t.store.dropApproval(p)
}
