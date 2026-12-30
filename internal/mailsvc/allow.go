package mailsvc

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/bobcob7/workspaces/internal/claude"
	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
)

// Why a blocked action can't be allowed from the apps (notifications design §10).
const (
	refusedNotBash      = "not_bash"
	refusedSubagent     = "subagent"
	refusedTooLong      = "too_long"
	refusedHidden       = "hidden_characters"
	refusedNoReviewer   = "no_reviewer"
	refusedBlockedAgain = "blocked_again"
	refusedNoTerminal   = "no_terminal"
	refusedUnreadable   = "unreadable_record"
)

const (
	bashTool        = "Bash"
	maxCommandBytes = 32 << 10
	approvalPrefix  = "I approve the action that was just blocked. Run it once:\n"
	// approvalLife is how long a tap waits to be typed: it says "just blocked".
	approvalLife = 10 * time.Minute
	// allowedDetail is the detail of the read receipt of a typed approval.
	allowedDetail = "allowed"
)

// spentPrefix starts the detail of an item whose approval may have been typed.
// It is in the mailbox, so neither time nor a restart makes ws forget it.
const spentPrefix = "it may have been typed already"

// refusedMaybeSent is allow_refused of such an item.
const refusedMaybeSent = "maybe_sent"

func spentDetail(why string) string { return spentPrefix + ": " + why }

// isSpent is whether e's approval may have been typed without ws knowing.
func isSpent(e *mail.Entry) bool {
	return (e.State == mail.StateHeld || e.State == mail.StateRead) && strings.HasPrefix(e.Detail, spentPrefix)
}

// pendingApproval is a tap on "Allow" that is not typed yet. Its root, id,
// workspace, command and made never change; the rest is guarded by the
// NotifyingStore's lock.
type pendingApproval struct {
	root, id, workspace, command string
	made                         time.Time

	next   time.Time // no attempt before this
	reason string    // why it is held; empty before the first attempt
}

// allowRefused is the first reason b can't be allowed, or "". before are the
// workspace's earlier blocked actions, by seq: the command approved last, and
// any whose approval may have been typed, are not offered again.
func allowRefused(b *mailapi.Blocked, before []mail.Entry) string {
	switch {
	case b.Tool != bashTool:
		return refusedNotBash
	case b.Subagent:
		return refusedSubagent
	case len(b.Command) > maxCommandBytes:
		return refusedTooLong
	case hasHidden(b.Command):
		return refusedHidden
	case strings.HasPrefix(b.Reason, "Auto mode could not evaluate") || strings.Contains(b.Reason, "Classifier unavailable"):
		return refusedNoReviewer
	case approvedBefore(before, b.Command):
		return refusedBlockedAgain
	}
	return ""
}

// approvedBefore is whether command is that of the approval typed last among
// items, or of one that may have been typed. Only the newest item can be
// approved, so the last approval is that of the highest seq.
func approvedBefore(items []mail.Entry, command string) bool {
	last := true
	for i := len(items) - 1; i >= 0; i-- {
		e := &items[i]
		typed := e.State == mail.StateRead && e.Detail == allowedDetail
		if !typed && !isSpent(e) {
			continue
		}
		if e.Body == command && (last || isSpent(e)) {
			return true
		}
		last = false
	}
	return false
}

// approvalText is what is typed to approve command.
func approvalText(command string) string { return approvalPrefix + command }

// hasHidden is whether command holds anything that wouldn't be shown as it
// runs, or that typing would change: what Send removes or composes, a control
// character other than newline and tab, a space other than U+0020, or a
// character that draws nothing.
func hasHidden(command string) bool {
	if !utf8.ValidString(command) || claude.Sanitize(command) != command {
		return true
	}
	return strings.ContainsFunc(command, func(r rune) bool {
		return r != '\n' && r != '\t' && r != ' ' && (unicode.IsSpace(r) || claude.IsUnseen(r))
	})
}

// commandHash is the hex SHA-256 of command.
func commandHash(command string) string {
	sum := sha256.Sum256([]byte(command))
	return hex.EncodeToString(sum[:])
}

// untypable is why nothing can be typed into the agent info describes, or "".
func untypable(info *WorkspaceInfo) string {
	switch {
	case info.Unreadable:
		return refusedUnreadable
	case info.Runner != RunnerClaude:
		return refusedNoTerminal
	}
	return ""
}

// stopsAllow is whether refused, from untypable, is what Allow of e answers. An
// unreadable record leaves a spent item to say it is spent, as the feed does.
func stopsAllow(refused string, e *mail.Entry, pending bool) bool {
	return refused != "" && (pending || !isSpent(e))
}

// Allow takes the person's approval of the blocked action r.ID. It is typed by
// the Typist; a second call while it waits does nothing.
func (s *Service) Allow(ctx context.Context, c Identity, r mailapi.AllowRequest) (mailapi.Sent, error) {
	f, err := s.resolveSender(c)
	if err != nil {
		return mailapi.Sent{}, err
	}
	if f.isAgent() {
		return mailapi.Sent{}, mailapi.Errorf(mailapi.CodePersonOnly, "only a person may allow a blocked action")
	}
	tree, err := s.tree.Snapshot()
	if err != nil {
		return mailapi.Sent{}, &mailapi.Error{Code: mailapi.CodeInternal, Message: "the workspaces could not be listed", Err: err}
	}
	root, e, err := s.findItem(ctx, tree, r.ID)
	if err != nil {
		return mailapi.Sent{}, err
	}
	info, _ := tree.Describe(e.From.Workspace)
	refused := untypable(&info)
	refusal := mailapi.Errorf(mailapi.CodeUsage, "%s can't be allowed from here (%s): send the agent a message instead", e.ID, refused)
	if refused == refusedNoTerminal {
		return mailapi.Sent{}, refusal
	}
	defer s.lockRoot(root)()
	if e, err = s.entryByID(ctx, root, e.ID); err != nil {
		return mailapi.Sent{}, err
	}
	s.changes.items.Lock()
	defer s.changes.items.Unlock()
	if e, err = s.entryByID(ctx, root, e.ID); err != nil {
		return mailapi.Sent{}, err
	}
	_, pending := s.changes.approvalOf(root, e.ID)
	if stopsAllow(refused, &e, pending) {
		return mailapi.Sent{}, refusal
	}
	data, err := allowable(&e, pending)
	if err != nil {
		return mailapi.Sent{}, err
	}
	items, err := s.itemsOf(ctx, root, e.From.Workspace, mailapi.ItemBlockedAction)
	if err != nil {
		return mailapi.Sent{}, err
	}
	if !newestIs(items, e.ID) {
		return mailapi.Sent{}, mailapi.Errorf(mailapi.CodeNotAQuestion, "a newer action of %s was blocked since %s", e.From.Workspace, e.ID)
	}
	command := e.Body
	if hash := commandHash(command); r.SHA256 != hash || data.CommandSHA256 != hash {
		return mailapi.Sent{}, mailapi.Errorf(mailapi.CodeUsage, "the hash is not that of %s's command", e.ID)
	}
	added := s.changes.addApproval(&pendingApproval{root: root, id: e.ID, workspace: e.From.Workspace, command: command, made: s.clock()})
	return s.sentOf(&f, &e, !added, ""), nil
}

// allowable is the data of e, if it can be approved as far as it says itself.
// pending is whether an approval of it already waits.
func allowable(e *mail.Entry, pending bool) (mailapi.WSData, error) {
	data, ok := blockedData(e)
	switch {
	case !ok:
		return data, mailapi.Errorf(mailapi.CodeUsage, "%s is not a blocked action", e.ID)
	case !openItem(e):
		return data, mailapi.Errorf(mailapi.CodeNotAQuestion, "%s is no longer open", e.ID)
	case !pending && isSpent(e):
		return data, mailapi.Errorf(mailapi.CodeUsage, "%s was approved already and %s: open the session", e.ID, spentPrefix)
	case !data.Allow:
		return data, mailapi.Errorf(mailapi.CodeUsage, "%s can't be allowed from here (%s): open the session", e.ID, data.AllowRefused)
	}
	return data, nil
}

// findItem is the message id and the root of the tree that holds it. A tree
// that can't be read is skipped, and named only when id isn't found.
func (s *Service) findItem(ctx context.Context, tree TreeView, id string) (string, mail.Entry, error) {
	var unread error
	for _, root := range tree.Roots() {
		entries, err := s.store.Query(ctx, root, mail.Query{ID: id, Limit: 1})
		if err != nil {
			unread = s.readError(err)
			continue
		}
		if id == "" || len(entries) == 0 {
			continue
		}
		if _, ok := tree.Describe(entries[0].From.Workspace); ok {
			return root, entries[0], nil
		}
	}
	return "", mail.Entry{}, cmp.Or(unread, error(mailapi.Errorf(mailapi.CodeNoMessage, "no item %s", id)))
}

// itemsOf are the items of type kind that ws wrote about workspace, by seq.
func (s *Service) itemsOf(ctx context.Context, root, workspace, kind string) ([]mail.Entry, error) {
	items, err := itemsOf(ctx, s.store, root, workspace, kind)
	if err != nil {
		return nil, s.readError(err)
	}
	return items, nil
}

func itemsOf(ctx context.Context, store Store, root, workspace, kind string) ([]mail.Entry, error) {
	entries, err := queryAll(ctx, store, root, &mail.Query{From: workspace, Kinds: []mail.Kind{mail.KindNote}})
	if err != nil {
		return nil, err
	}
	out := slices.DeleteFunc(entries, func(e mail.Entry) bool {
		var d mailapi.WSData
		return e.From.Kind != mail.PartyWS || e.From.Workspace != workspace || json.Unmarshal(e.Data, &d) != nil || d.Type != kind
	})
	slices.SortFunc(out, func(x, y mail.Entry) int { return cmp.Compare(x.Seq, y.Seq) })
	return out, nil
}

// newestIs is whether id is the newest of a workspace's blocked actions: only
// that one can be approved.
func newestIs(items []mail.Entry, id string) bool {
	return len(items) > 0 && items[len(items)-1].ID == id
}

// openItem is whether an item ws wrote is still open.
func openItem(e *mail.Entry) bool {
	return e.State == mail.StateQueued || e.State == mail.StateHeld
}

// blockedData is the data of e, if it is a blocked action ws wrote.
func blockedData(e *mail.Entry) (mailapi.WSData, bool) {
	var d mailapi.WSData
	ok := e.From.Kind == mail.PartyWS && json.Unmarshal(e.Data, &d) == nil && d.Type == mailapi.ItemBlockedAction
	return d, ok
}

// addApproval records p and wakes everyone waiting, or does nothing and says
// false when one already waits for the same item.
func (n *NotifyingStore) addApproval(p *pendingApproval) bool {
	key := awaitKey(p.root, p.id)
	n.mu.Lock()
	_, waiting := n.approvals[key]
	if !waiting {
		n.approvals[key] = p
	}
	n.mu.Unlock()
	if !waiting {
		n.broadcast(p.root)
	}
	return !waiting
}

// dropApproval forgets p and wakes everyone waiting.
func (n *NotifyingStore) dropApproval(p *pendingApproval) {
	n.mu.Lock()
	delete(n.approvals, awaitKey(p.root, p.id))
	n.mu.Unlock()
	n.broadcast(p.root)
}

// pendingApprovals are copies of the approvals that wait, oldest first.
func (n *NotifyingStore) pendingApprovals() []pendingApproval {
	n.mu.Lock()
	out := make([]pendingApproval, 0, len(n.approvals))
	for _, p := range n.approvals {
		out = append(out, *p)
	}
	n.mu.Unlock()
	slices.SortFunc(out, func(x, y pendingApproval) int { return cmp.Or(x.made.Compare(y.made), strings.Compare(x.id, y.id)) })
	return out
}

// approvalOf is a copy of the approval that waits for item id of root.
func (n *NotifyingStore) approvalOf(root, id string) (pendingApproval, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	p, ok := n.approvals[awaitKey(root, id)]
	if !ok {
		return pendingApproval{}, false
	}
	return *p, true
}

// holdApproval records why p was not typed, and when to try it again.
func (n *NotifyingStore) holdApproval(p *pendingApproval, reason string, next time.Time) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if have, ok := n.approvals[awaitKey(p.root, p.id)]; ok {
		have.reason, have.next = reason, next
	}
}
