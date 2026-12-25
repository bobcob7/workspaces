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

	"golang.org/x/text/unicode/norm"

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

// approval is the last one typed in a workspace.
type approval struct{ command string }

// pendingApproval is a tap on "Allow" that is not typed yet. Its root, id,
// workspace, command and made never change; the rest is guarded by the
// NotifyingStore's lock.
type pendingApproval struct {
	root, id, workspace, command string
	made                         time.Time

	next   time.Time // no attempt before this
	reason string    // why it is held; empty before the first attempt
	stuck  bool      // never to be tried again: it may have been typed
}

// allowRefused is the first reason b can't be allowed, or "".
func allowRefused(b *mailapi.Blocked, last *approval) string {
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
	case last != nil && last.command == b.Command:
		return refusedBlockedAgain
	}
	return ""
}

// approvalText is what is typed to approve command.
func approvalText(command string) string { return approvalPrefix + command }

// hasHidden is whether command holds anything that wouldn't be shown, or that
// typing would change: a control character other than newline and tab, a
// format character (the bidirectional controls and zero-width characters), a
// line or paragraph separator, a character Claude Code drops, or text that is
// not composed (NFC), which Claude Code composes.
func hasHidden(command string) bool {
	if !utf8.ValidString(command) || !norm.NFC.IsNormalString(command) {
		return true
	}
	return strings.ContainsFunc(command, func(r rune) bool {
		switch {
		case r == '\n' || r == '\t':
			return false
		case unicode.IsControl(r) || unicode.Is(unicode.Cf, r):
			return true
		}
		return unicode.Is(dropped, r)
	})
}

// dropped are the line and paragraph separators, and the other characters
// Claude Code drops (claude.Sanitize's list).
var dropped = &unicode.RangeTable{ //nolint:gochecknoglobals // a read-only table.
	R16: []unicode.Range16{
		{Lo: 0x034f, Hi: 0x034f, Stride: 1},
		{Lo: 0x115f, Hi: 0x1160, Stride: 1},
		{Lo: 0x17b4, Hi: 0x17b5, Stride: 1},
		{Lo: 0x180b, Hi: 0x180f, Stride: 1},
		{Lo: 0x2028, Hi: 0x2029, Stride: 1},
		{Lo: 0x2065, Hi: 0x2065, Stride: 1},
		{Lo: 0x3164, Hi: 0x3164, Stride: 1},
		{Lo: 0xffa0, Hi: 0xffa0, Stride: 1},
		{Lo: 0xfff0, Hi: 0xfff8, Stride: 1},
	},
	R32: []unicode.Range32{{Lo: 0x1107f, Hi: 0x1107f, Stride: 1}, {Lo: 0x16fe4, Hi: 0x16fe4, Stride: 1}},
}

// commandHash is the hex SHA-256 of command.
func commandHash(command string) string {
	sum := sha256.Sum256([]byte(command))
	return hex.EncodeToString(sum[:])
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
	defer s.lockRoot(root)()
	if e, err = s.entryByID(ctx, root, e.ID); err != nil {
		return mailapi.Sent{}, err
	}
	data, ok := blockedData(&e)
	switch {
	case !ok:
		return mailapi.Sent{}, mailapi.Errorf(mailapi.CodeUsage, "%s is not a blocked action", e.ID)
	case !openItem(&e):
		return mailapi.Sent{}, mailapi.Errorf(mailapi.CodeNotAQuestion, "%s is no longer open", e.ID)
	case !data.Allow:
		return mailapi.Sent{}, mailapi.Errorf(mailapi.CodeUsage, "%s can't be allowed from here (%s): open the session", e.ID, data.AllowRefused)
	}
	newer, err := s.newerBlocked(ctx, root, &e)
	if err != nil {
		return mailapi.Sent{}, err
	}
	if newer {
		return mailapi.Sent{}, mailapi.Errorf(mailapi.CodeNotAQuestion, "a newer action of %s was blocked since %s", e.From.Workspace, e.ID)
	}
	command := blockedCommand(&e, &data)
	if hash := commandHash(command); r.SHA256 != hash || data.CommandSHA256 != hash {
		return mailapi.Sent{}, mailapi.Errorf(mailapi.CodeUsage, "the hash is not that of %s's command", e.ID)
	}
	added := s.changes.addApproval(&pendingApproval{root: root, id: e.ID, workspace: e.From.Workspace, command: command, made: s.clock()})
	return s.sentOf(&f, &e, !added, ""), nil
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
	entries, err := s.queryAll(ctx, root, &mail.Query{From: workspace, Kinds: []mail.Kind{mail.KindNote}})
	if err != nil {
		return nil, s.readError(err)
	}
	out := slices.DeleteFunc(entries, func(e mail.Entry) bool {
		var d mailapi.WSData
		return e.From.Kind != mail.PartyWS || e.From.Workspace != workspace || json.Unmarshal(e.Data, &d) != nil || d.Type != kind
	})
	slices.SortFunc(out, func(x, y mail.Entry) int { return cmp.Compare(x.Seq, y.Seq) })
	return out, nil
}

// newerBlocked is whether an action was blocked in e's workspace after e.
func (s *Service) newerBlocked(ctx context.Context, root string, e *mail.Entry) (bool, error) {
	items, err := s.itemsOf(ctx, root, e.From.Workspace, mailapi.ItemBlockedAction)
	if err != nil {
		return false, err
	}
	return len(items) > 0 && items[len(items)-1].Seq > e.Seq, nil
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

// blockedCommand is the command of the blocked action e with data d.
func blockedCommand(e *mail.Entry, d *mailapi.WSData) string {
	if commandInBody(d) {
		return e.Body
	}
	return d.Command
}

// commandInBody is whether the message's body is the command, as Report
// stores it: it has the hash, and not the command.
func commandInBody(d *mailapi.WSData) bool { return d.Command == "" && d.CommandSHA256 != "" }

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
func (n *NotifyingStore) holdApproval(p *pendingApproval, reason string, next time.Time, stuck bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if have, ok := n.approvals[awaitKey(p.root, p.id)]; ok {
		have.reason, have.next, have.stuck = reason, next, stuck
	}
}
