package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"time"

	"github.com/bobcob7/workspaces/internal/agent"
	"github.com/bobcob7/workspaces/internal/lifetime"
	"github.com/bobcob7/workspaces/internal/machine"
	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
	"github.com/bobcob7/workspaces/internal/runner"
)

// followEvent is a --follow line for one event in the json format.
type followEvent struct {
	Event agent.Event `json:"event"`
}

// followText is a --follow line for rendered events.
type followText struct {
	Text string `json:"text"`
}

// followEnd is --follow's last line.
type followEnd struct {
	End string `json:"end"`
}

// followMailLine is a --follow line for a message to or from the child that
// the child has not taken yet (design §7.3).
type followMailLine struct {
	Mail followMessage `json:"mail"`
}

// followMessage is the message of a followMailLine.
type followMessage struct {
	ID    string        `json:"id"`
	Kind  mail.Kind     `json:"kind"`
	State mail.State    `json:"state"`
	From  mailapi.Party `json:"from"`
	To    mailapi.Party `json:"to"`
}

// followWarning is a --follow line for a problem that does not end the follow.
type followWarning struct {
	Warning string `json:"warning"`
}

// followLogs prints the events of child's transcript that pass f, then each
// new one, one JSON object per line, until the child has finished or
// opts.followTimeout passes (design §8.2). The last line is
// {"end":"finished"|"timeout"}. Only ws runner and headless children have a
// transcript to follow.
//
// Alongside the events it prints {"mail": {…}} for each message to or from the
// child that is queued, held or cancelled and that its transcript does not yet
// show as taken, from Mail.Watch. The mailbox is never opened directly. With
// the daemon down the follow goes on with its events, and says so once.
func (a *App) followLogs(ctx context.Context, child *logChild, root string, f *logFilter, opts *machineLogsOptions) error {
	if child.entry != nil && child.entry.Session != nil && child.entry.Session.Runner == lifetime.RunnerClaude {
		return usageErrorf("--follow reads a transcript, which a --bg child has none of; use ws machine logs without it")
	}
	caller, err := a.mailCaller()
	if err != nil {
		return err
	}
	fl := &follower{app: a, files: runner.FilesFor(a.paths.State, child.id), filter: f, tail: opts.tail}
	mf := &followMail{app: a, caller: caller, child: child.id, printed: map[string]bool{}, deadline: time.Now().Add(opts.followTimeout)}
	store := machine.NewStore(a.paths.State)
	target := waitTarget{id: child.id, gone: child.entry == nil}
	timer := time.NewTimer(opts.followTimeout)
	defer timer.Stop()
	ticker := time.NewTicker(a.followPoll)
	defer ticker.Stop()
	var (
		finished    bool
		lastChecked time.Time
	)
	for {
		if err := fl.step(); err != nil {
			return err
		}
		if finished {
			return a.writeLine(followEnd{End: "finished"})
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("following %s: %w", child.id, ctx.Err())
		case <-timer.C:
			return a.writeLine(followEnd{End: "timeout"})
		case <-ticker.C:
		}
		if err := mf.poll(ctx, fl.delivered); err != nil {
			return err
		}
		if time.Since(lastChecked) >= a.machinePoll {
			lastChecked = time.Now()
			var err error
			if finished, err = a.childFinished(ctx, &target, root, store); err != nil {
				return err
			}
		}
	}
}

// followMail is the mail side of --follow: the messages to or from the child
// that are queued, held or cancelled, each printed once, and only while the
// child's transcript has no message_in event for them.
type followMail struct {
	app    *App
	caller mailapi.Caller
	child  string
	// after is the seq Mail.Watch continues from.
	after int64
	// printed is the ids of the messages already printed.
	printed map[string]bool
	// client is the daemon client, dialled on the first poll and again after a
	// connection error.
	client mailClient
	// callTimeout bounds each Mail.Watch (and dial); zero means defaultMailCallTimeout.
	callTimeout time.Duration
	// deadline is when the follow ends at the latest; no call outlasts it. Zero for none.
	deadline time.Time
	// warned is whether the daemon's absence has been reported and not yet cleared.
	warned bool
}

// poll prints the mail rows of the messages that appeared since the last poll.
// A daemon that does not answer is one warning, not an error: the events go
// on, and the next poll dials again. An answer that refuses the call (a
// permission or a bad request) is an error, since the follow would never show
// mail rows. delivered is the ids the transcript shows as taken.
func (m *followMail) poll(ctx context.Context, delivered map[string]bool) error {
	for {
		if ctx.Err() != nil {
			return fmt.Errorf("following %s: %w", m.child, ctx.Err())
		}
		got, err := m.watch(ctx)
		if err != nil {
			return err
		}
		if got == nil {
			return nil
		}
		m.warned = false
		if err := m.lines(got.Messages, delivered); err != nil {
			return err
		}
		advanced := got.NextSeq > m.after
		if advanced {
			m.after = got.NextSeq
		}
		if len(got.Messages) == 0 || !advanced {
			return nil
		}
	}
}

// lines prints the entries of a watch that are mail to or from the child. The
// watch also carries the decisions on requests to the child, which are neither.
func (m *followMail) lines(entries []mailapi.Entry, delivered map[string]bool) error {
	for i := range entries {
		if e := &entries[i]; e.From.Workspace != m.child && e.To.Workspace != m.child {
			continue
		}
		if err := m.line(&entries[i], delivered); err != nil {
			return err
		}
	}
	return nil
}

// watch is one Mail.Watch from m.after, or nil when the daemon did not answer
// (after the warning). A refusal is an error.
func (m *followMail) watch(ctx context.Context) (*mailapi.Watched, error) {
	timeout := m.callTimeout
	if timeout <= 0 {
		timeout = defaultMailCallTimeout
	}
	if !m.deadline.IsZero() {
		timeout = min(timeout, max(time.Until(m.deadline), time.Millisecond))
	}
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if m.client == nil {
		client, err := m.app.dialMail(callCtx, false)
		if err != nil {
			return nil, m.warn(ctx, err)
		}
		m.client = client
	}
	got, err := m.client.MailWatch(callCtx, mailapi.WatchRequest{Caller: m.caller, Workspace: m.child, AfterSeq: m.after})
	if err == nil {
		return &got, nil
	}
	if ctx.Err() == nil && callCtx.Err() != nil {
		// The daemon took the call and did not answer in time: no answer, as
		// when it is down. Dial again next time.
		m.client = nil
		return nil, m.warn(ctx, fmt.Errorf("the ws daemon did not answer within %s", timeout))
	}
	if !isConnectionError(err) {
		return nil, remoteRunnerError(err)
	}
	m.client = nil
	return nil, m.warn(ctx, err)
}

// line prints e as a mail row when it is a message the child has not taken.
func (m *followMail) line(e *mailapi.Entry, delivered map[string]bool) error {
	if m.printed[e.ID] || delivered[e.ID] || !pendingMailState(e.State) {
		return nil
	}
	m.printed[e.ID] = true
	return m.app.writeLine(followMailLine{Mail: followMessage{ID: e.ID, Kind: e.Kind, State: e.State, From: e.From, To: e.To}})
}

// warn reports err once for as long as the daemon stays unanswering. A cancelled
// follow is an error, since it stops the follow.
func (m *followMail) warn(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return fmt.Errorf("following %s: %w", m.child, ctx.Err())
	}
	if m.warned {
		return nil
	}
	m.warned = true
	return m.app.writeLine(followWarning{Warning: "mail rows are not followed: " + err.Error()})
}

// pendingMailState is whether a message in state is one the child has not
// taken yet, and so is shown as a mail row.
func pendingMailState(state mail.State) bool {
	return state == mail.StateQueued || state == mail.StateHeld || state == mail.StateCancelled
}

// follower prints what a transcript gained since its last step.
type follower struct {
	app    *App
	files  runner.Files
	filter *logFilter
	// delivered is the mail ids of the message_in events read so far.
	delivered map[string]bool
	// tail limits the first batch, 0 for no limit.
	tail     int
	offset   int64 // bytes of the transcript already read, filtered out or printed
	started  bool
	failures int
}

// step prints the new events that pass the filter. A line may be half
// written, so only a read that keeps failing is an error.
func (fl *follower) step() error {
	events, offset, err := agent.ReadFrom(fl.files.Transcript(), fl.offset)
	if err != nil {
		fl.failures++
		if fl.failures >= maxFollowReadFailures {
			return fmt.Errorf("reading %s's transcript: %w", fl.files.ID, err)
		}
		return nil
	}
	fl.failures = 0
	fl.offset = offset
	if len(events) == 0 {
		fl.started = true
		return nil
	}
	fl.noteDelivered(events)
	fresh := fl.filter.apply(events)
	if !fl.started && fl.tail > 0 && len(fresh) > fl.tail {
		fresh = fresh[len(fresh)-fl.tail:]
	}
	fl.started = true
	return fl.app.writeFollow(fresh, fl.filter.format)
}

// noteDelivered records the mail ids of the message_in events in events, so
// that their messages are not printed as mail rows as well.
func (fl *follower) noteDelivered(events []agent.Event) {
	for i := range events {
		if events[i].Kind != agent.KindMessageIn {
			continue
		}
		fields, ok := events[i].Payload.(*map[string]any)
		if !ok || fields == nil {
			continue
		}
		if id, ok := (*fields)["id"].(string); ok {
			if fl.delivered == nil {
				fl.delivered = map[string]bool{}
			}
			fl.delivered[id] = true
		}
	}
}

// childFinished is whether the child target names is done: it's gone, or
// quiet with a result recorded.
func (a *App) childFinished(ctx context.Context, target *waitTarget, root string, store *machine.Store) (bool, error) {
	listing, err := a.lifetime.List(ctx)
	if err != nil {
		return false, err
	}
	rec, err := store.Read(root, target.id)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, fmt.Errorf("reading %s's machine record: %w", target.id, err)
	}
	st := pollChild(target, listing.Workspaces, rec)
	// Unlike wait, a quiet child with no result yet is still going: it may
	// be between turns.
	return st.status == waitGone || (st.quiet && rec.Result != nil), nil
}

// writeFollow prints events as follow lines: one per event for json, one
// text object for the rendered batch otherwise.
func (a *App) writeFollow(events []agent.Event, format agent.Format) error {
	if len(events) == 0 {
		return nil
	}
	if format == agent.FormatJSON {
		for i := range events {
			if err := a.writeLine(followEvent{Event: events[i]}); err != nil {
				return err
			}
		}
		return nil
	}
	var b strings.Builder
	if err := agent.Render(&b, events, format); err != nil {
		return fmt.Errorf("rendering events: %w", err)
	}
	return a.writeLine(followText{Text: stripTerminalControls(b.String())})
}

// stripTerminalControls removes what could drive a terminal from s: escape
// sequences (CSI, OSC, and a lone ESC with the byte after it), and C0, DEL
// and C1 control characters, but not newline or tab. Transcripts carry text
// that other agents and remote senders wrote.
func stripTerminalControls(s string) string {
	var b strings.Builder
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case r == 0x1b:
			i = skipEscape(rs, i)
		case r == '\n' || r == '\t':
			b.WriteRune(r)
		case r < 0x20 || (r >= 0x7f && r <= 0x9f):
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// skipEscape is the index of the last rune of the escape sequence that starts
// with the ESC at rs[i]; a sequence cut off by the end of rs ends there.
func skipEscape(rs []rune, i int) int {
	if i+1 >= len(rs) {
		return i
	}
	switch rs[i+1] {
	case '[': // CSI: parameters, then a final byte 0x40-0x7e
		for j := i + 2; j < len(rs); j++ {
			if rs[j] >= 0x40 && rs[j] <= 0x7e {
				return j
			}
		}
		return len(rs) - 1
	case ']': // OSC: up to BEL or ST (ESC \)
		for j := i + 2; j < len(rs); j++ {
			if rs[j] == 0x07 {
				return j
			}
			if rs[j] == 0x1b && j+1 < len(rs) && rs[j+1] == '\\' {
				return j + 1
			}
		}
		return len(rs) - 1
	}
	return i + 1
}

// writeLine prints v as one compact JSON line, whatever the terminal.
func (a *App) writeLine(v any) error {
	if err := json.NewEncoder(a.stdout).Encode(v); err != nil {
		return fmt.Errorf("writing JSON output: %w", err)
	}
	return nil
}
