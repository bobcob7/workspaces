package mail

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// The limits of design §4.7. The store enforces the ones it can see (check,
// called by FileStore.Append); the CLI enforces the wait bounds itself.
const (
	MaxBodyBytes           = 32 << 10 // body, UTF-8
	MaxDataBytes           = 64 << 10 // data, valid JSON
	MaxSubjectChars        = 200      // subject, one line
	MaxOptions             = 10       // options of a question
	MaxOptionChars         = 100      // each option
	MaxIdempotencyKeyChars = 128      // idempotency key
	RateLimitPerMinute     = 30       // messages per sender
	RateLimitPerHour       = 300      // messages per sender
	MaxOpenAsks            = 5        // open questions and approval requests per sender
	MaxLogMessages         = 50000    // messages per tree
	MaxLogBytes            = 64 << 20 // encoded messages per tree
	MaxAskWait             = 9*time.Minute + 30*time.Second
	MaxInboxWait           = time.Hour
	MaxFrameBytes          = 40 << 10 // one framed line written to a provider
)

// ErrUsage is a message whose shape breaks a limit of §4.7 (the "usage" error
// of the CLI), as opposed to one that is too large or too frequent.
var ErrUsage = errors.New("usage")

// check returns the first limit m breaks, given the log of its tree as it is
// now and the time of the send. m must already carry its From, Kind and
// CreatedAt. A nil error means m may be appended.
func check(m *Message, log []Entry, now time.Time) error {
	if err := checkShape(m); err != nil {
		return err
	}
	if err := checkLogSize(m, log); err != nil {
		return err
	}
	if err := checkRate(&m.From, log, now); err != nil {
		return err
	}
	if (m.Kind == KindQuestion || m.Kind == KindApprovalRequest) && openAsks(&m.From, log, now) >= MaxOpenAsks {
		return fmt.Errorf("%d open questions and approval requests already: %w", MaxOpenAsks, ErrTooManyOpen)
	}
	return nil
}

// checkShape checks the size and form of m's own fields.
func checkShape(m *Message) error {
	if n := len(m.Body); n > MaxBodyBytes {
		return fmt.Errorf("body is %d bytes, the limit is %d: %w", n, MaxBodyBytes, ErrTooLarge)
	}
	if len(m.Data) > 0 {
		if !m.Data.IsValid() {
			return fmt.Errorf("data is not valid JSON: %w", ErrUsage)
		}
		if n := len(m.Data); n > MaxDataBytes {
			return fmt.Errorf("data is %d bytes, the limit is %d: %w", n, MaxDataBytes, ErrTooLarge)
		}
	}
	if n := utf8.RuneCountInString(m.Subject); n > MaxSubjectChars {
		return fmt.Errorf("subject is %d characters, the limit is %d: %w", n, MaxSubjectChars, ErrUsage)
	}
	if strings.ContainsAny(m.Subject, "\r\n") {
		return fmt.Errorf("subject must be one line: %w", ErrUsage)
	}
	if n := len(m.Options); n > MaxOptions {
		return fmt.Errorf("%d options, the limit is %d: %w", n, MaxOptions, ErrUsage)
	}
	for _, o := range m.Options {
		if n := utf8.RuneCountInString(o); n > MaxOptionChars {
			return fmt.Errorf("option is %d characters, the limit is %d: %w", n, MaxOptionChars, ErrUsage)
		}
	}
	if n := utf8.RuneCountInString(m.IdempotencyKey); n > MaxIdempotencyKeyChars {
		return fmt.Errorf("idempotency key is %d characters, the limit is %d: %w", n, MaxIdempotencyKeyChars, ErrUsage)
	}
	return nil
}

// checkLogSize refuses m when the tree's log has reached its message count or
// its encoded size (messages only, receipts not counted).
func checkLogSize(m *Message, log []Entry) error {
	if len(log) >= MaxLogMessages {
		return fmt.Errorf("the log has %d messages, the limit is %d: %w", len(log), MaxLogMessages, ErrFull)
	}
	size, err := encodedSize(m)
	if err != nil {
		return err
	}
	for i := range log {
		n, err := entrySize(&log[i])
		if err != nil {
			return err
		}
		size += n
	}
	if size > MaxLogBytes {
		return fmt.Errorf("the log is %d bytes, the limit is %d: %w", size, MaxLogBytes, ErrFull)
	}
	return nil
}

// entrySize is the encoded size of e's message, from the size the store
// remembered when it folded the message, so a limit check is not a re-encode
// of the whole log.
func entrySize(e *Entry) (int, error) {
	if e.size > 0 {
		return e.size, nil
	}
	return encodedSize(&e.Message)
}

// encodedSize is the length of m as one JSON object.
func encodedSize(m *Message) (int, error) {
	b, err := json.Marshal(m)
	if err != nil {
		return 0, fmt.Errorf("encoding a message to size it: %w", err)
	}
	return len(b), nil
}

// checkRate refuses a send from from when it has sent RateLimitPerMinute
// messages in the last minute or RateLimitPerHour in the last hour. The error
// carries the longer wait.
func checkRate(from *Party, log []Entry, now time.Time) error {
	wait := max(
		sentWithin(from, log, now, time.Minute, RateLimitPerMinute),
		sentWithin(from, log, now, time.Hour, RateLimitPerHour),
	)
	if wait > 0 {
		return &RateLimitError{RetryAfter: wait}
	}
	return nil
}

// sentWithin returns how long from must wait to send under limit messages in
// window, or 0 when it may send now. Once the oldest of its newest limit
// messages leaves the window, one more is allowed.
func sentWithin(from *Party, log []Entry, now time.Time, window time.Duration, limit int) time.Duration {
	var times []time.Time
	for i := range log {
		if sameSender(&log[i].From, from) && log[i].CreatedAt.After(now.Add(-window)) {
			times = append(times, log[i].CreatedAt)
		}
	}
	if len(times) < limit {
		return 0
	}
	slices.SortFunc(times, time.Time.Compare)
	return times[len(times)-limit].Add(window).Sub(now)
}

// openAsks counts the questions and approval requests from from that are
// still open: not answered, expired, cancelled, or past their expiry.
func openAsks(from *Party, log []Entry, now time.Time) int {
	n := 0
	for i := range log {
		e := &log[i]
		if !sameSender(&e.From, from) || (e.Kind != KindQuestion && e.Kind != KindApprovalRequest) {
			continue
		}
		if e.State == StateAnswered || e.State == StateExpired || e.State == StateCancelled {
			continue
		}
		if e.ExpiresAt != nil && !e.ExpiresAt.After(now) {
			continue
		}
		n++
	}
	return n
}

// The share of a tree's log (messages and bytes) that agents other than the
// root may use: each one up to a quarter, all together up to three quarters.
// The rest is for the person, ws and the root workspace, so a child can't fill
// the log and lock out a cancel or an instruction.
const (
	senderShareDiv = 4
	agentsShareNum = 3
)

// checkShare refuses m when its sender, an agent other than root, would use
// more than its share of the log, or the agents other than root more than
// theirs. The person, ws and root are never refused here; check's overall
// limits still apply to them.
func checkShare(root string, m *Message, log []Entry) error {
	if m.From.Kind != PartyAgent || isRoot(&m.From, root) {
		return nil
	}
	size, err := encodedSize(m)
	if err != nil {
		return err
	}
	mine, all, mineBytes, allBytes := 1, 1, size, size
	for i := range log {
		e := &log[i]
		if e.From.Kind != PartyAgent || isRoot(&e.From, root) {
			continue
		}
		n, err := entrySize(e)
		if err != nil {
			return err
		}
		all++
		allBytes += n
		if sameSender(&e.From, &m.From) {
			mine++
			mineBytes += n
		}
	}
	switch {
	case mine > MaxLogMessages/senderShareDiv, mineBytes > MaxLogBytes/senderShareDiv:
		return fmt.Errorf("%s has used its share of the log: %w", m.From.Workspace, ErrFull)
	case all > MaxLogMessages*agentsShareNum/senderShareDiv, allBytes > MaxLogBytes*agentsShareNum/senderShareDiv:
		return fmt.Errorf("the agents' share of the log is used: %w", ErrFull)
	}
	return nil
}

// isRoot reports whether p is the root workspace itself, on this machine.
func isRoot(p *Party, root string) bool { return p.Workspace == root && p.Environment == "" }
