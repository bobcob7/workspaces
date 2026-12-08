package claudehost

import (
	"fmt"
	"strings"
	"time"

	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/session"
)

// noticeEvery is the least time between two notices to one parent, so a burst
// of messages is one line (design §6.2).
const noticeEvery = time.Minute

// noticeKinds are the up kinds a headless parent is told about (design §6.2,
// decision 1). Other up kinds are read with `ws machine inbox` only.
var noticeKinds = []mail.Kind{mail.KindQuestion, mail.KindApprovalRequest, mail.KindResult} //nolint:gochecknoglobals // a read-only table.

// noticeAbout is the subject of every notice: the mailbox.
const noticeAbout = "mail"

// notifyQuiet runs notify for the tick, which has no caller to answer: a failure
// is logged and the next tick tries again.
func (l *loop) notifyQuiet() {
	if err := l.notify(); err != nil {
		l.s.log.Warn("writing a notice failed", "error", err.Error())
	}
}

// notify writes one ws notice line to this session's parent when the parent is
// idle and claude runs. The line names the new up messages stored for this
// workspace since the last notice, and only those are counted: a message is
// new while it is queued and newer than the last one named. Notices are at
// least a minute apart; a burst in between is named by the next one.
func (l *loop) notify() error {
	cfg := &l.s.cfg
	now := l.s.clock()
	if cfg.Mail == nil || l.stopping || l.retry != nil || l.child == nil || l.child.stdinClosed {
		return nil
	}
	if l.tracker.Status().State != session.StateIdle {
		return nil
	}
	if !l.noticedAt.IsZero() && now.Sub(l.noticedAt) < noticeEvery {
		return nil
	}
	entries, err := cfg.Mail.Query(l.ctx, cfg.Root, mail.Query{
		To: cfg.Files.ID, Kinds: noticeKinds, States: []mail.State{mail.StateQueued}, AfterSeq: l.noticedSeq, Limit: 1000,
	})
	if err != nil {
		return fmt.Errorf("reading the up messages: %w", err)
	}
	if len(entries) == 0 {
		return nil
	}
	ids := make([]string, 0, len(entries))
	var newest int64
	for i := range entries {
		ids = append(ids, entries[i].ID)
		newest = max(newest, entries[i].Seq)
	}
	t := turn{text: mail.Notice(noticeAbout, ids, noticeText(entries)), about: noticeAbout, ids: ids}
	if err = l.writeUser(t); err != nil {
		return fmt.Errorf("writing the notice: %w", err)
	}
	l.noticedAt = now
	l.noticedSeq = newest
	return nil
}

// noticeText is the notice's own words about entries: a count, the kind, and the
// sender's workspace id, when that is a plain token. It never holds a subject or a body (design §4.6).
func noticeText(entries []mail.Entry) string {
	kinds := map[mail.Kind]struct{}{}
	senders := map[string]struct{}{}
	for i := range entries {
		kinds[entries[i].Kind] = struct{}{}
		senders[entries[i].From.Workspace] = struct{}{}
	}
	noun := "messages"
	if len(kinds) == 1 {
		for k := range kinds {
			noun = strings.ReplaceAll(string(k), "_", " ")
		}
		if len(entries) != 1 {
			noun += "s"
		}
	}
	from := entries[0].From.Workspace
	if !mail.ValidID(from) {
		from = "an unnamed workspace" // the id comes from another environment, not ws: never write it
	}
	if len(senders) > 1 {
		from = fmt.Sprintf("%d workspaces", len(senders))
	}
	return fmt.Sprintf("%d new %s from %s. Read it with `ws machine inbox`.", len(entries), noun, from)
}
