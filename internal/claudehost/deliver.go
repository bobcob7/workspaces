package claudehost

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/bobcob7/workspaces/internal/claude"
	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/session"
)

const (
	// deliverEvery bounds how often the tick reads the mailbox.
	deliverEvery = time.Second
	// cancelHoldMax is the longest a cancel holds the queue while it waits for
	// the interrupted turn's result.
	cancelHoldMax = 10 * time.Second
	// holdDetail is the receipt detail of a message a cancel holds.
	holdDetail = "a cancel is in progress"
)

// downKinds are the kinds ws frames into a session's input; up kinds (result,
// approval_request) never are (design §4.2, §4.6).
var downKinds = []mail.Kind{ //nolint:gochecknoglobals // a read-only table.
	mail.KindInstruction, mail.KindQuestion, mail.KindAnswer, mail.KindNote, mail.KindDecision, mail.KindCancel,
}

// deliverQuiet runs the delivery loop for a trigger that has no caller to
// answer: a failure is logged and the next trigger tries again.
func (l *loop) deliverQuiet() {
	if _, err := l.deliver(); err != nil {
		l.s.log.Warn("delivering messages failed", "error", err.Error())
	}
}

// deliver is the delivery loop of design §6.2: the messages queued to this
// workspace from its ancestors or a person, in seq order, each framed and
// written once with its own uuid. It holds while a cancel is in progress or
// the session is stopping, and while claude's stdin is closing (the tick
// writes then).
func (l *loop) deliver() (session.Delivery, error) {
	var d session.Delivery
	cfg := &l.s.cfg
	now := l.s.clock()
	l.lastDeliver = now
	if cfg.Mail == nil || l.stopping {
		return d, nil
	}
	if !l.holdUntil.IsZero() && !now.Before(l.holdUntil) {
		l.holdUntil = time.Time{}
	}
	entries, err := cfg.Mail.Query(l.ctx, cfg.Root, mail.Query{
		To: cfg.Files.ID, States: []mail.State{mail.StateQueued, mail.StateHeld}, Kinds: downKinds, Limit: 1000,
	})
	if err != nil {
		return d, fmt.Errorf("reading the queued messages: %w", err)
	}
	due := l.dueEntries(entries, now)
	if len(due) == 0 {
		return d, nil
	}
	if l.child != nil && l.child.stdinClosed || l.retry != nil {
		d.Queued = len(due)
		return d, nil
	}
	due, d.Written = l.runCancels(due)
	for i := range due {
		e := &due[i]
		if !l.holdUntil.IsZero() {
			l.holdEntry(e)
			d.Queued++
			continue
		}
		if e.State == mail.StateHeld {
			l.receipt(e.ID, mail.StateQueued, "the cancel is over")
		}
		if err = l.writeEntry(e); err != nil {
			l.s.log.Warn("writing a message failed", "message", e.ID, "error", err.Error())
			d.Queued += len(due) - i
			return d, nil
		}
		d.Written++
	}
	return d, nil
}

// dueEntries keeps the entries that are to be framed now: from a person, ws or
// an ancestor on this machine (never a descendant: up messages are not framed
// into a parent's input), not expired, and not already on their way.
func (l *loop) dueEntries(entries []mail.Entry, now time.Time) []mail.Entry {
	onTheWay := map[string]struct{}{}
	for _, id := range l.pending {
		onTheWay[id] = struct{}{}
	}
	for i := range l.queue {
		onTheWay[l.queue[i].id] = struct{}{}
	}
	var due []mail.Entry
	for i := range entries {
		e := &entries[i]
		if _, ok := onTheWay[e.ID]; ok || (e.ExpiresAt != nil && !e.ExpiresAt.After(now)) || !l.fromAbove(&e.From) {
			continue
		}
		due = append(due, *e)
	}
	return due
}

// fromAbove reports whether p may be framed into this session's input.
func (l *loop) fromAbove(p *mail.Party) bool {
	switch p.Kind {
	case mail.PartyPerson, mail.PartyWS:
		return true
	case mail.PartyAgent:
		return p.Environment == "" && slices.Contains(l.s.cfg.Ancestors, p.Workspace)
	}
	return false
}

// relationOf is what a frame says the sender is to this session.
func (l *loop) relationOf(p *mail.Party) string {
	switch p.Kind {
	case mail.PartyPerson:
		return "person"
	case mail.PartyWS:
		return "ws"
	}
	if len(l.s.cfg.Ancestors) > 0 && l.s.cfg.Ancestors[0] == p.Workspace {
		return "parent"
	}
	return "ancestor"
}

// textOf is the framed text of e; false (and a log line) when it cannot be framed.
func (l *loop) textOf(e *mail.Entry) (string, bool) {
	text, err := mail.Frame(&e.Message, l.relationOf(&e.From))
	if err != nil {
		l.s.log.Warn("a message cannot be framed", "message", e.ID, "error", err.Error())
		return "", false
	}
	return text, true
}

// writeEntry frames e and writes it as a user turn, starting claude first when
// none runs. A message that cannot be framed is cancelled, so it does not
// block the queue behind it every tick.
func (l *loop) writeEntry(e *mail.Entry) error {
	text, ok := l.textOf(e)
	if !ok {
		l.receipt(e.ID, mail.StateCancelled, "the message cannot be framed")
		return nil
	}
	return l.send1(l.ctx, turn{text: text, id: e.ID})
}

// holdEntry marks e held, once.
func (l *loop) holdEntry(e *mail.Entry) {
	if e.State != mail.StateHeld {
		l.receipt(e.ID, mail.StateHeld, holdDetail)
	}
}

// runCancels handles each queued cancel (design §6.2): it holds the queue,
// marks the sender's earlier undelivered messages cancelled, interrupts the
// turn (C4: an interrupt does not drop lines already written, which is why the
// hold comes first), then writes the framed cancel. It returns the entries
// left to deliver and how many cancels it wrote.
func (l *loop) runCancels(due []mail.Entry) (rest []mail.Entry, written int) {
	for {
		i := slices.IndexFunc(due, func(e mail.Entry) bool { return e.Kind == mail.KindCancel })
		if i < 0 {
			return due, written
		}
		c := due[i]
		turnRuns := l.turnInFlight()
		if turnRuns {
			l.holdUntil = l.s.clock().Add(cancelHoldMax) // the turn's result ends it; with none in flight no result will
		}
		rest = l.dropCancelled(due, i)
		if turnRuns {
			if err := l.interruptTurn("ws-cancel"); err != nil {
				l.s.log.Warn("interrupting claude for a cancel failed", "error", err.Error())
			}
		}
		if err := l.writeEntry(&c); err != nil {
			l.s.log.Warn("writing a cancel failed", "message", c.ID, "error", err.Error())
		} else {
			written++
		}
		due = rest
	}
}

// dropCancelled marks the earlier undelivered messages of cancel due[i]'s sender
// cancelled and returns the entries that remain, the cancel itself left out.
func (l *loop) dropCancelled(due []mail.Entry, i int) []mail.Entry {
	c := &due[i]
	var rest []mail.Entry
	for j := range due {
		e := &due[j]
		switch {
		case j == i:
		case e.From == c.From && e.Seq < c.Seq:
			l.receipt(e.ID, mail.StateCancelled, "cancelled by "+c.ID)
		default:
			rest = append(rest, *e)
		}
	}
	return rest
}

// turnInFlight reports whether claude runs a turn a result will end.
func (l *loop) turnInFlight() bool {
	if l.child == nil || l.child.stdinClosed {
		return false
	}
	st := l.tracker.Status().State
	return st == session.StateWorking || st == session.StateNeedsApproval
}

// interruptTurn writes the stream-json interrupt control_request. A session with
// no claude to take it is session.ErrNotRunning.
func (l *loop) interruptTurn(prefix string) error {
	c := l.child
	if c == nil || c.stdinClosed {
		return session.ErrNotRunning
	}
	l.interrupts++
	if err := l.writeLine(claude.InterruptRequest(fmt.Sprintf("%s-%d", prefix, l.interrupts))); err != nil {
		return errors.Join(session.ErrNotRunning, err)
	}
	return nil
}
