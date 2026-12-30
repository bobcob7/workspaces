package mailsvc

import (
	"context"
	"encoding/json/v2"
	"slices"
	"strings"

	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
)

// The limits of what a report carries.
const (
	maxOpenBlocked    = 20
	maxToolBytes      = 200
	maxBlockReason    = 2000
	maxSessionBytes   = 200
	maxDirectoryBytes = 4096
	maxTrustChars     = 500
	cutMark           = "\n[cut by ws]"
	blockedSubject    = "Claude Code blocked this action"
	untrustedSubject  = "ws couldn't record trust for the agent's folder"
)

// Report stores what ws found out about a workspace for the person: a loop run
// that ended BLOCKED with its question (notifications design §7), an action
// Claude Code blocked (§10), or a folder that couldn't be trusted (§11).
func (s *Service) Report(ctx context.Context, c Identity, r mailapi.ReportRequest) (mailapi.Sent, error) { //nolint:gocritic // hugeParam: the request is passed by value, as the other calls do (design §4.9).
	f, err := s.resolveSender(c)
	if err != nil {
		return mailapi.Sent{}, err
	}
	switch {
	case r.Type == mailapi.ItemUntrusted:
		return s.reportUntrusted(ctx, &f, r.Untrusted)
	case !f.isAgent():
		return mailapi.Sent{}, mailapi.Errorf(mailapi.CodeUsage, "only a workspace reports this")
	case r.Type == mailapi.ItemBlockedAction:
		return s.reportBlocked(ctx, &f, r.Blocked)
	case r.Type == mailapi.ItemLoopBlocked:
		return s.reportLoopBlocked(ctx, &f, &r)
	}
	return mailapi.Sent{}, mailapi.Errorf(mailapi.CodeUsage, "report type %q is not %s, %s or %s", r.Type, mailapi.ItemLoopBlocked, mailapi.ItemBlockedAction, mailapi.ItemUntrusted)
}

// reportLoopBlocked stores a loop run's question. The same question, while its
// item is still open, is the stored one. A different one, or one asked again
// after the person read it, is a new item, and closes the run's other open
// ones: the run has moved past them.
func (s *Service) reportLoopBlocked(ctx context.Context, f *sender, r *mailapi.ReportRequest) (mailapi.Sent, error) {
	ws := f.party.Workspace
	if !s.tree.LoopRun(ws) {
		return mailapi.Sent{}, mailapi.Errorf(mailapi.CodeUsage, "%s is not a scheduled loop run's root: only one reports a blocked loop", ws)
	}
	if strings.TrimSpace(r.Loop) == "" {
		return mailapi.Sent{}, mailapi.Errorf(mailapi.CodeUsage, "name the loop that is blocked")
	}
	if err := needText(r.Body); err != nil {
		return mailapi.Sent{}, err
	}
	data, err := loopBlockedData(r.Loop)
	if err != nil {
		return mailapi.Sent{}, err
	}
	defer s.lockRoot(f.root)()
	items, err := s.itemsOf(ctx, f.root, ws, mailapi.ItemLoopBlocked)
	if err != nil {
		return mailapi.Sent{}, err
	}
	for i := range items {
		if openItem(&items[i]) && items[i].Body == r.Body {
			return s.sentOf(f, &items[i], true, ""), nil
		}
	}
	msg := mail.Message{
		Kind: mail.KindNote, From: mail.Party{Kind: mail.PartyWS, Workspace: ws}, To: mail.Party{Kind: mail.PartyPerson},
		Subject: r.Title, Body: r.Body, Data: data,
	}
	entry, dup, err := s.put(ctx, f.root, &msg)
	if err != nil {
		return mailapi.Sent{}, err
	}
	for i := range items {
		if openItem(&items[i]) {
			_ = s.closeItem(ctx, f.root, &items[i]) // logged; the report is stored already
		}
	}
	return s.sentOf(f, &entry, dup, ""), nil
}

// reportBlocked stores a blocked action. Its command is the body; the service
// decides whether it may be allowed. Two reports of one tool use are one item,
// and at most maxOpenBlocked of a workspace stay open.
func (s *Service) reportBlocked(ctx context.Context, f *sender, b *mailapi.Blocked) (mailapi.Sent, error) {
	ws := f.party.Workspace
	if b == nil || strings.TrimSpace(b.Tool) == "" || strings.TrimSpace(b.Command) == "" {
		return mailapi.Sent{}, mailapi.Errorf(mailapi.CodeUsage, "a blocked action names its tool and command")
	}
	defer s.lockRoot(f.root)()
	s.changes.items.Lock()
	defer s.changes.items.Unlock()
	before, err := s.itemsOf(ctx, f.root, ws, mailapi.ItemBlockedAction)
	if err != nil {
		return mailapi.Sent{}, err
	}
	refused := allowRefused(b, before)
	command := b.Command
	if len(command) > maxCommandBytes {
		command, _ = cutBytes(command, maxCommandBytes-len(cutMark))
		command += cutMark
	}
	tool, _ := cutBytes(b.Tool, maxToolBytes)
	reason, _ := cutBytes(b.Reason, maxBlockReason)
	session, _ := cutBytes(b.Session, maxSessionBytes)
	data, err := json.Marshal(mailapi.WSData{
		Type: mailapi.ItemBlockedAction, Tool: tool, Reason: reason, Session: session,
		CommandSHA256: commandHash(command), Allow: refused == "", AllowRefused: refused,
	})
	if err != nil {
		return mailapi.Sent{}, mailapi.Wrap(mailapi.CodeInternal, err)
	}
	msg := mail.Message{
		Kind: mail.KindNote, From: mail.Party{Kind: mail.PartyWS, Workspace: ws}, To: mail.Party{Kind: mail.PartyPerson},
		Subject: blockedSubject, Body: command, Data: data,
	}
	if b.ToolUseID != "" {
		msg.IdempotencyKey = "blocked:" + commandHash(b.ToolUseID)
	}
	entry, dup, err := s.put(ctx, f.root, &msg)
	if err != nil {
		return mailapi.Sent{}, err
	}
	if !dup {
		s.closeOldBlocked(ctx, f.root, before)
	}
	return s.sentOf(f, &entry, dup, ""), nil
}

// closeOldBlocked marks read all but the newest of before, so that with the
// one just stored at most maxOpenBlocked are open.
func (s *Service) closeOldBlocked(ctx context.Context, root string, before []mail.Entry) {
	open := 0
	for i := len(before) - 1; i >= 0; i-- {
		if !openItem(&before[i]) {
			continue
		}
		open++
		if open < maxOpenBlocked {
			continue
		}
		_ = s.closeItem(ctx, root, &before[i]) // logged; the report is stored already
	}
}

// closeItem marks an item ws wrote as read, keeping that its approval may have
// been typed. A failure is logged.
func (s *Service) closeItem(ctx context.Context, root string, e *mail.Entry) error {
	r := mail.Receipt{ID: e.ID, State: mail.StateRead, At: s.clock().UTC(), By: receiptBy, Detail: keptDetail(e)}
	err := s.store.Receipt(ctx, root, r)
	if err != nil {
		s.log.ErrorContext(ctx, "closing an item failed", "id", e.ID, "error", err)
	}
	return err //nolint:wrapcheck // the caller gives it its code.
}

// keptDetail is what a read receipt of e must keep of its detail.
func keptDetail(e *mail.Entry) string {
	if isSpent(e) {
		return e.Detail
	}
	return ""
}

// resolveUntrusted closes the open items of a folder that is trusted now.
// With none open there is nothing to do. A failure to close one is returned, so
// that the caller reports it again.
func (s *Service) resolveUntrusted(ctx context.Context, f *sender, root string, open []mail.Entry) (mailapi.Sent, error) {
	for i := range open {
		if err := s.closeItem(ctx, root, &open[i]); err != nil {
			return mailapi.Sent{}, s.storeError(err)
		}
	}
	if len(open) == 0 {
		return mailapi.Sent{Duplicate: true}, nil
	}
	e, err := s.entryByID(ctx, root, open[len(open)-1].ID)
	if err != nil {
		return mailapi.Sent{}, err
	}
	return s.sentOf(f, &e, false, ""), nil
}

// untrustedOf is the workspace a report about an untrusted folder is about,
// and its tree's root: the caller's own, or the one the person names.
func (s *Service) untrustedOf(f *sender, u *mailapi.Untrusted) (workspace, root string, err error) {
	if f.isAgent() {
		if u.Workspace != "" && u.Workspace != f.party.Workspace {
			return "", "", mailapi.Errorf(mailapi.CodeUsage, "a workspace reports only its own folder")
		}
		return f.party.Workspace, f.root, nil
	}
	root, ok := s.tree.Root(u.Workspace)
	if !ok {
		return "", "", mailapi.Errorf(mailapi.CodeWorkspaceNotFound, "no workspace %q", u.Workspace)
	}
	return u.Workspace, root, nil
}

// reportUntrusted keeps one open item per workspace whose folder can't be
// trusted, and closes it when u is resolved.
func (s *Service) reportUntrusted(ctx context.Context, f *sender, u *mailapi.Untrusted) (mailapi.Sent, error) {
	if u == nil {
		return mailapi.Sent{}, mailapi.Errorf(mailapi.CodeUsage, "say which folder isn't trusted")
	}
	ws, root, err := s.untrustedOf(f, u)
	if err != nil {
		return mailapi.Sent{}, err
	}
	if !u.Resolved && (strings.TrimSpace(u.Directory) == "" || strings.TrimSpace(u.Reason) == "") {
		return mailapi.Sent{}, mailapi.Errorf(mailapi.CodeUsage, "give the folder and the reason")
	}
	defer s.lockRoot(root)()
	items, err := s.itemsOf(ctx, root, ws, mailapi.ItemUntrusted)
	if err != nil {
		return mailapi.Sent{}, err
	}
	items = slices.DeleteFunc(items, func(e mail.Entry) bool { return !openItem(&e) })
	if u.Resolved {
		return s.resolveUntrusted(ctx, f, root, items)
	}
	if len(items) > 0 {
		return s.sentOf(f, &items[0], true, ""), nil
	}
	directory, _ := cutBytes(u.Directory, maxDirectoryBytes)
	reason := u.Reason
	if runes := []rune(reason); len(runes) > maxTrustChars {
		reason = string(runes[:maxTrustChars])
	}
	data, err := json.Marshal(mailapi.WSData{Type: mailapi.ItemUntrusted, Directory: directory, Reason: reason})
	if err != nil {
		return mailapi.Sent{}, mailapi.Wrap(mailapi.CodeInternal, err)
	}
	msg := mail.Message{
		Kind: mail.KindNote, From: mail.Party{Kind: mail.PartyWS, Workspace: ws}, To: mail.Party{Kind: mail.PartyPerson},
		Subject: untrustedSubject, Body: reason, Data: data,
	}
	entry, dup, err := s.put(ctx, root, &msg)
	if err != nil {
		return mailapi.Sent{}, err
	}
	return s.sentOf(f, &entry, dup, ""), nil
}

// loopBlockedData is the data of a loop_blocked item: the loop's name (notifications design §7).
func loopBlockedData(loop string) ([]byte, error) {
	data, err := json.Marshal(mailapi.WSData{Type: mailapi.ItemLoopBlocked, Loop: loop})
	if err != nil {
		return nil, mailapi.Wrap(mailapi.CodeInternal, err)
	}
	return data, nil
}
