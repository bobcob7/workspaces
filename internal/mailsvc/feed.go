package mailsvc

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
)

// The limits of the feed (notifications design §8).
const (
	maxFeedWait      = 30 * time.Second
	maxVersionChars  = 64
	versionChars     = 32
	maxTitleChars    = 120
	maxFeedBodyBytes = 4 << 10
	maxClosedItems   = 200
	closedKept       = 7 * 24 * time.Hour
	// The sizes of the encoded items. Past maxFeedBytes a closed item is left
	// out and an open one is cut to its title; past hardFeedBytes nothing more
	// is listed. The apps refuse more than 16 MiB of output.
	maxFeedBytes  = 8 << 20
	hardFeedBytes = 12 << 20
)

// Feed lists what the person is told and asked, over every tree: each open
// item, and the newest closed ones. With wait_ms it blocks while the feed's
// version is r.Version.
func (s *Service) Feed(ctx context.Context, c Identity, r mailapi.FeedRequest) (mailapi.Feed, error) {
	if err := s.personOnly(c); err != nil {
		return mailapi.Feed{}, err
	}
	switch {
	case utf8.RuneCountInString(r.Version) > maxVersionChars:
		return mailapi.Feed{}, mailapi.Errorf(mailapi.CodeUsage, "version is at most %d characters", maxVersionChars)
	case r.WaitMS < 0 || r.WaitMS > maxFeedWait.Milliseconds():
		return mailapi.Feed{}, mailapi.Errorf(mailapi.CodeUsage, "wait_ms must be from 0 to %d, got %d", maxFeedWait.Milliseconds(), r.WaitMS)
	}
	wait := time.Duration(r.WaitMS) * time.Millisecond
	poll := s.newPoll(c, wait)
	defer poll.done()
	for {
		changed := s.changes.ChangedAny()
		snap, err := s.snapshot(ctx)
		if err != nil {
			return mailapi.Feed{}, err
		}
		out, err := snap.feed()
		if err != nil {
			return mailapi.Feed{}, s.readError(err)
		}
		if wait <= 0 || out.Version != r.Version {
			return out, nil
		}
		wake, stop := s.wakeAt(changed, snap.next)
		timedOut, err := poll.block(ctx, wake)
		stop()
		if err != nil {
			return mailapi.Feed{}, err
		}
		if timedOut {
			return out, nil
		}
	}
}

// Item is one item of the feed with its whole body, however long it has been
// closed. When it isn't found and a tree couldn't be read, the error says that
// rather than that there is no such item.
func (s *Service) Item(ctx context.Context, c Identity, r mailapi.ItemRequest) (mailapi.FeedItem, error) {
	if err := s.personOnly(c); err != nil {
		return mailapi.FeedItem{}, err
	}
	snap, err := s.snapshot(ctx)
	if err != nil {
		return mailapi.FeedItem{}, err
	}
	for i := range snap.found {
		if f := &snap.found[i]; f.entry.ID == r.ID {
			return f.item(), nil
		}
	}
	if len(snap.warnings) > 0 {
		return mailapi.FeedItem{}, mailapi.Errorf(mailapi.CodeInternal, "item %s wasn't found, but %s", r.ID, strings.Join(snap.warnings, "; "))
	}
	return mailapi.FeedItem{}, mailapi.Errorf(mailapi.CodeNoMessage, "no item %s", r.ID)
}

// personOnly refuses any caller but the person.
func (s *Service) personOnly(c Identity) error {
	f, err := s.resolveSender(c)
	if err != nil {
		return err
	}
	if f.isAgent() {
		return mailapi.Errorf(mailapi.CodePersonOnly, "only a person may read the feed")
	}
	return nil
}

// wakeAt is changed, but also closed at the moment next, unless next is zero.
// Call stop when done with it.
func (s *Service) wakeAt(changed <-chan struct{}, next time.Time) (wake <-chan struct{}, stop func()) {
	if next.IsZero() {
		return changed, func() {}
	}
	out, done := make(chan struct{}), make(chan struct{})
	timer := time.NewTimer(next.Sub(s.clock()))
	go func() {
		defer timer.Stop()
		select {
		case <-changed:
		case <-timer.C:
		case <-done:
			return
		}
		close(out)
	}()
	return out, func() { close(done) }
}

// found is a message that is an item of the feed, before it is rendered.
type found struct {
	entry    *mail.Entry
	answer   *mail.Entry
	info     WorkspaceInfo
	parent   string // the name of info's parent, for via child
	via      string
	open     bool
	closed   string
	closedAt time.Time
	// For a blocked action: the workspace's last question to the person before
	// it, with its answer, and the approval that waits to be typed.
	asked, askedAnswer *mail.Entry
	pending            *pendingApproval
}

// snapshot is the feed as it is at one time.
type snapshot struct {
	tree     TreeView
	now      time.Time
	found    []found
	warnings []string
	// next is when the next child's question turns personAfter old; zero if none.
	next time.Time
}

// snapshot reads every tree. One whose mail can't be read is a warning. A
// failed listing of the workspaces is an error: an empty feed would say that
// every item is gone.
func (s *Service) snapshot(ctx context.Context) (*snapshot, error) {
	tree, err := s.tree.Snapshot()
	if err != nil {
		s.log.ErrorContext(ctx, "listing workspaces for the feed failed", "error", err)
		return nil, &mailapi.Error{Code: mailapi.CodeInternal, Message: "the workspaces could not be listed", Err: err}
	}
	snap := &snapshot{tree: tree, now: s.clock().UTC(), warnings: []string{}}
	for _, root := range tree.Roots() {
		if err := s.collect(ctx, root, snap); err != nil {
			snap.warnings = append(snap.warnings, "the mail of "+root+" could not be read")
		}
	}
	slices.SortFunc(snap.found, func(x, y found) int {
		if x.open != y.open {
			if x.open {
				return -1
			}
			return 1
		}
		return cmp.Or(y.entry.CreatedAt.Compare(x.entry.CreatedAt), strings.Compare(x.entry.ID, y.entry.ID))
	})
	return snap, nil
}

// collect adds root's items to snap.
func (s *Service) collect(ctx context.Context, root string, snap *snapshot) error {
	mine, err := s.queryAll(ctx, root, &mail.Query{Party: mail.PartyPerson})
	if err != nil {
		return err
	}
	asks, err := s.queryAll(ctx, root, &mail.Query{Kinds: []mail.Kind{mail.KindQuestion, mail.KindAnswer, mail.KindDecision}})
	if err != nil {
		return err
	}
	byID := make(map[string]*mail.Entry, len(mine)+len(asks))
	for _, list := range [][]mail.Entry{mine, asks} {
		for i := range list {
			byID[list[i].ID] = &list[i]
		}
	}
	for i := range mine {
		e := &mine[i]
		if e.To.Kind != mail.PartyPerson || (!isAsk(e) && e.Kind != mail.KindNote) {
			continue
		}
		added := len(snap.found)
		snap.add(e, byID, mailapi.ViaPerson)
		if len(snap.found) > added {
			s.decorate(root, &snap.found[added], mine, byID)
		}
	}
	for i := range asks {
		if e := &asks[i]; e.To.Kind == mail.PartyAgent && e.Kind == mail.KindQuestion {
			snap.add(e, byID, mailapi.ViaChild)
		}
	}
	return nil
}

// decorate gives a blocked action of root what its item shows beside it.
func (s *Service) decorate(root string, f *found, mine []mail.Entry, byID map[string]*mail.Entry) {
	if _, ok := blockedData(f.entry); !ok {
		return
	}
	if f.asked = lastQuestion(mine, f.entry); f.asked != nil {
		f.askedAnswer = byID[f.asked.Answer]
	}
	if p, waiting := s.changes.approvalOf(root, f.entry.ID); waiting && f.open {
		f.pending = &p
	}
}

// lastQuestion is the newest question the workspace of item asked the person
// before item, among mine.
func lastQuestion(mine []mail.Entry, item *mail.Entry) *mail.Entry {
	var last *mail.Entry
	for i := range mine {
		e := &mine[i]
		if e.Kind == mail.KindQuestion && e.From.Kind == mail.PartyAgent && e.From.Workspace == item.From.Workspace &&
			e.To.Kind == mail.PartyPerson && e.Seq < item.Seq && (last == nil || e.Seq > last.Seq) {
			last = e
		}
	}
	return last
}

// add adds e, unless its workspace is gone, or it is a child's question that
// is not the person's to answer. How long it has been closed is feed's to
// judge.
func (snap *snapshot) add(e *mail.Entry, byID map[string]*mail.Entry, via string) {
	f := found{entry: e, via: via, answer: byID[e.Answer]}
	f.closed, f.closedAt = closing(e, f.answer, snap.now)
	f.open = f.closed == ""
	due := e.CreatedAt.Add(personAfter)
	if via == mailapi.ViaChild {
		if !f.open && f.closedAt.Before(due) {
			return // closed before the person could see it
		}
		if !askedAncestor(snap.tree, e) {
			return
		}
	}
	info, ok := snap.tree.Describe(e.From.Workspace)
	if !ok {
		return
	}
	if info.Ended && !f.endedAsker() {
		return
	}
	if via == mailapi.ViaChild && f.open && snap.now.Before(due) {
		if snap.next.IsZero() || due.Before(snap.next) {
			snap.next = due
		}
		return
	}
	f.info = info
	if via == mailapi.ViaChild {
		parent, _ := snap.tree.Describe(info.Parent)
		f.parent = parent.Name
	}
	snap.found = append(snap.found, f)
}

// endedAsker settles f, an item of an agent that has ended, and says whether it
// is still listed. Nobody will see an answer to its open question: a child's
// stops nobody, and the person's reading their own is the end of it.
func (f *found) endedAsker() bool {
	if !f.open || f.entry.Kind != mail.KindQuestion {
		return true
	}
	if f.via == mailapi.ViaChild {
		return false
	}
	if f.entry.State == mail.StateRead {
		f.open, f.closed, f.closedAt = false, mailapi.ClosedRead, f.entry.StateAt
	}
	return true
}

// closing says why and when e stopped being open; "" while it is. A question
// closes by its answer, a message by being read.
func closing(e, answer *mail.Entry, now time.Time) (why string, at time.Time) {
	switch {
	case e.State == mail.StateRead && e.From.Kind == mail.PartyWS && e.Detail == allowedDetail:
		return mailapi.ClosedAllowed, e.StateAt
	case e.State == mail.StateAnswered:
		if answer != nil {
			return mailapi.ClosedAnswered, answer.CreatedAt
		}
		return mailapi.ClosedAnswered, e.StateAt
	case e.State == mail.StateCancelled:
		return mailapi.ClosedWithdrawn, e.StateAt
	case e.State == mail.StateExpired:
		return mailapi.ClosedExpired, e.StateAt
	case e.State == mail.StateRead && !isAsk(e):
		return mailapi.ClosedRead, e.StateAt
	case e.ExpiresAt != nil && !e.ExpiresAt.After(now):
		return mailapi.ClosedExpired, *e.ExpiresAt
	}
	return "", time.Time{}
}

// feed renders the open items and the newest closed ones, with their version.
func (snap *snapshot) feed() (mailapi.Feed, error) {
	items := []mailapi.FeedItem{}
	closed, size, unlisted := 0, 0, 0
	for i := range snap.found {
		f := &snap.found[i]
		if !f.open && (closed == maxClosedItems || snap.now.Sub(f.closedAt) > closedKept) {
			continue
		}
		item := f.item()
		cutItem(&item)
		n, err := fit(&item, maxFeedBytes-size, hardFeedBytes-size)
		switch {
		case err != nil:
			return mailapi.Feed{}, err
		case n == 0:
			if f.open {
				unlisted++
			}
			continue
		}
		if !f.open {
			closed++
		}
		size += n
		items = append(items, item)
	}
	b, err := json.Marshal(items, json.Deterministic(true))
	if err != nil {
		return mailapi.Feed{}, err //nolint:wrapcheck // the caller logs it.
	}
	warnings := snap.warnings
	if unlisted > 0 {
		warnings = append(warnings, fmt.Sprintf("%d open items don't fit in the feed and aren't listed", unlisted))
	}
	sum := sha256.Sum256(b)
	return mailapi.Feed{Version: hex.EncodeToString(sum[:])[:versionChars], Items: items, Warnings: warnings}, nil
}

// fit is the size item adds to the feed; 0 leaves it out. One past room is left
// out when closed, and cut to its title when open, within hard.
func fit(item *mailapi.FeedItem, room, hard int) (int, error) {
	n, err := encodedLen(item)
	switch {
	case err != nil || n <= room:
		return n, err
	case !item.Open:
		return 0, nil
	}
	item.Body, item.Truncated, item.Options, item.Blocked, item.Untrusted = "", true, nil, nil, nil
	if n, err = encodedLen(item); err != nil || n > hard {
		return 0, err
	}
	return n, nil
}

// cutItem cuts the body and the answer's text of an item of the feed.
func cutItem(item *mailapi.FeedItem) {
	item.Body, item.Truncated = cutBytes(item.Body, maxFeedBodyBytes)
	if item.Answer != nil {
		text, cut := cutBytes(item.Answer.Text, maxFeedBodyBytes)
		item.Answer.Text, item.Truncated = text, item.Truncated || cut
	}
	if b := item.Blocked; b != nil {
		// The command stays whole: the person approves what they are shown.
		var cutQuestion, cutAnswer bool
		b.Question, cutQuestion = cutBytes(b.Question, maxFeedBodyBytes)
		b.Answer, cutAnswer = cutBytes(b.Answer, maxFeedBodyBytes)
		item.Truncated = item.Truncated || cutQuestion || cutAnswer
	}
}

// encodedLen is the size of item as JSON.
func encodedLen(item *mailapi.FeedItem) (int, error) {
	b, err := json.Marshal(item)
	if err != nil {
		return 0, err //nolint:wrapcheck // the caller logs it.
	}
	return len(b) + 1, nil // and its comma
}

// item is f as the feed shows it, with its whole body.
func (f *found) item() mailapi.FeedItem {
	e := f.entry
	out := mailapi.FeedItem{
		ID: e.ID, Workspace: e.From.Workspace, WorkspaceName: f.info.Name, Runner: f.info.Runner, AgentEnded: f.info.Ended,
		ParentName: f.parent, Type: mailapi.ItemMessage, Via: f.via,
		Title: titleOf(e), Body: e.Body, Options: e.Options, Quiet: f.info.Hidden, Open: f.open, CreatedAt: e.CreatedAt.UTC(),
	}
	switch e.Kind {
	case mail.KindQuestion:
		out.Type = mailapi.ItemQuestion
	case mail.KindApprovalRequest:
		out.Type = mailapi.ItemApproval
	default: // a note stays a message
	}
	if !f.open {
		at := f.closedAt.UTC()
		out.Closed, out.ClosedAt = &f.closed, &at
	}
	if f.answer != nil {
		out.Answer = answerOf(f.answer, f.info.Runner)
	}
	if e.From.Kind == mail.PartyWS {
		readData(e, &out)
	}
	if out.Blocked != nil {
		f.fillBlocked(out.Blocked)
	}
	return out
}

// fillBlocked sets what a blocked action's item takes from outside its message.
func (f *found) fillBlocked(b *mailapi.FeedBlocked) {
	if f.asked != nil {
		b.Question = f.asked.Body
	}
	if f.askedAnswer != nil {
		b.Answer = f.askedAnswer.Body
	}
	refused := untypable(&f.info)
	switch {
	case refused == refusedNoTerminal:
		b.Allow, b.AllowRefused = false, refused
		return
	case refused == "":
	case f.pending != nil:
		// The record may read again, and the approval be typed then.
		b.Allow = false
	default:
		b.Allow, b.AllowRefused = false, refused
	}
	if f.pending == nil {
		if isSpent(f.entry) {
			b.Allow, b.AllowRefused = false, refusedMaybeSent
			if f.open {
				b.Delivery, b.HeldReason = mailapi.DeliveryHeld, f.entry.Detail
			}
		}
		return
	}
	b.Delivery, b.HeldReason = mailapi.DeliveryWaiting, f.pending.reason
	if f.pending.reason != "" {
		b.Delivery = mailapi.DeliveryHeld
	}
}

// readData gives out the type and details of a message ws wrote. The data of
// anyone else is theirs, and says nothing about the item.
func readData(e *mail.Entry, out *mailapi.FeedItem) {
	var d mailapi.WSData
	if json.Unmarshal(e.Data, &d) != nil {
		return
	}
	switch d.Type {
	case mailapi.ItemLoopBlocked:
		out.Loop = d.Loop
	case mailapi.ItemBlockedAction:
		out.Blocked = &mailapi.FeedBlocked{
			Tool: d.Tool, Command: e.Body, CommandSHA256: d.CommandSHA256,
			Reason: d.Reason, Allow: d.Allow, AllowRefused: d.AllowRefused,
		}
		out.Body = "" // it is the command, which Blocked has whole
	case mailapi.ItemUntrusted:
		out.Untrusted = &mailapi.FeedUntrusted{Directory: d.Directory, Reason: d.Reason}
	default:
		return
	}
	out.Type = d.Type
}

// answerOf is the answer or decision a, to an agent of runner, as the feed
// shows it.
func answerOf(a *mail.Entry, runner string) *mailapi.FeedAnswer {
	out := &mailapi.FeedAnswer{Text: a.Body, At: a.CreatedAt.UTC(), By: a.From.Workspace, Delivery: mailapi.DeliveryWaiting}
	if a.From.Kind == mail.PartyPerson {
		out.By = mail.PartyPerson
	}
	switch a.State {
	case mail.StateHeld:
		out.Delivery, out.HeldReason = mailapi.DeliveryHeld, a.Detail
	case mail.StateDelivered:
		// A claude session is only told of its mail. The others have the text
		// in the model's input once it is delivered.
		out.Delivery = mailapi.DeliveryNotified
		if runner != RunnerClaude {
			out.Delivery = mailapi.DeliveryRead
		}
	case mail.StateRead:
		out.Delivery = mailapi.DeliveryRead
	default: // not picked up yet
	}
	return out
}

// titleOf is e's subject, else the first line of its body that says something.
func titleOf(e *mail.Entry) string {
	title := strings.TrimSpace(e.Subject)
	for line := range strings.Lines(e.Body) {
		if title != "" {
			break
		}
		title = strings.TrimSpace(line)
	}
	n := 0
	for i := range title {
		if n == maxTitleChars {
			return title[:i]
		}
		n++
	}
	return title
}

// cutBytes is s cut to at most limit bytes on a character boundary, and
// whether it was cut.
func cutBytes(s string, limit int) (string, bool) {
	if len(s) <= limit {
		return s, false
	}
	for limit > 0 && !utf8.RuneStart(s[limit]) {
		limit--
	}
	return s[:limit], true
}
