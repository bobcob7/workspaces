package mail

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/bobcob7/workspaces/internal/lockfile"
	"github.com/bobcob7/workspaces/internal/privfile"
)

const (
	mailDir  = "mail"
	logFile  = "log.jsonl"
	lockFile = "lock"

	defaultLimit = 200
	maxLimit     = 1000
	// maxWarnings bounds the warnings a FileStore keeps.
	maxWarnings = 100
)

// logLine is one line of log.jsonl: a message or a receipt.
type logLine struct {
	Message *Message `json:"message,omitempty"`
	Receipt *Receipt `json:"receipt,omitempty"`
}

// FileStore is the Store over CONFIG_DIR/state/<root>/mail/log.jsonl, under
// the lock beside it (design §4.4). Several processes may use one log.
type FileStore struct {
	stateDir string
	clock    func() time.Time

	mu       sync.Mutex
	warnings []string
	seen     map[string]bool
}

var _ Store = (*FileStore)(nil)

// NewFileStore returns a FileStore over stateDir, normally config.Paths.State.
// clock gives the time of messages and receipts; nil means time.Now.
func NewFileStore(stateDir string, clock func() time.Time) *FileStore {
	if clock == nil {
		clock = time.Now
	}
	return &FileStore{stateDir: stateDir, clock: clock, seen: map[string]bool{}}
}

// Warnings returns the log lines the store skipped, each with its root and
// line number: a line that did not parse, had no message or receipt, or was a
// receipt for no message. Reading never fails on them.
func (s *FileStore) Warnings() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.warnings)
}

func (s *FileStore) warn(msg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.seen[msg] || len(s.warnings) >= maxWarnings {
		return
	}
	s.seen[msg] = true
	s.warnings = append(s.warnings, msg)
}

func (s *FileStore) dir(root string) (string, error) {
	if root == "" || root == "." || root == ".." || strings.ContainsAny(root, `/\`) {
		return "", fmt.Errorf("mailbox root %q is not a workspace id", root)
	}
	return filepath.Join(s.stateDir, root, mailDir), nil
}

// Append stores m under the mailbox's exclusive file lock, so processes sharing the log
// see one seq order.
func (s *FileStore) Append(ctx context.Context, root string, m Message) (Message, error) { //nolint:gocritic // hugeParam: Store takes Message by value (design §4.4).
	if !m.Kind.Valid() {
		return Message{}, fmt.Errorf("appending a message: unknown kind %q", m.Kind)
	}
	dir, err := s.dir(root)
	if err != nil {
		return Message{}, err
	}
	unlock, err := lockMailbox(ctx, dir)
	if err != nil {
		return Message{}, err
	}
	defer unlock()
	lg, err := s.load(root, dir)
	if err != nil {
		return Message{}, err
	}
	if i, ok := lg.byID[m.ID]; ok && m.ID != "" {
		return lg.entries[i].Message, fmt.Errorf("message %s: %w", m.ID, ErrDuplicate)
	}
	if m.IdempotencyKey != "" {
		for i := range lg.entries {
			if e := &lg.entries[i]; e.IdempotencyKey == m.IdempotencyKey && sameSender(&e.From, &m.From) {
				return e.Message, fmt.Errorf("idempotency key %q: %w", m.IdempotencyKey, ErrDuplicate)
			}
		}
	}
	if err := stamp(root, &m, lg, s.clock().UTC()); err != nil {
		return Message{}, fmt.Errorf("appending a message: %w", err)
	}
	if err := writeLine(dir, logLine{Message: &m}); err != nil {
		return Message{}, err
	}
	return m, nil
}

// stamp assigns the fields Append owns (id, seq, uuid, version, time, thread)
// and checks the limits of design §4.7 against the folded log lg.
func stamp(root string, m *Message, lg *folded, now time.Time) error {
	if m.ID == "" {
		id, err := NewID(now, rand.Reader)
		if err != nil {
			return err
		}
		m.ID = id
	}
	m.V = Version
	m.Seq = lg.lastSeq + 1
	m.UUID = UUIDFor(m.ID)
	m.CreatedAt = now
	if m.Thread == "" {
		m.Thread = m.ID
	}
	if err := check(m, lg.entries, now); err != nil {
		return err
	}
	return checkShare(root, m, lg.entries)
}

// Receipt appends r under the exclusive file lock; the fold applies it only if it advances the message.
func (s *FileStore) Receipt(ctx context.Context, root string, r Receipt) error { //nolint:gocritic // hugeParam: Store takes Receipt by value (design §4.4).
	if !r.State.Valid() {
		return fmt.Errorf("appending a receipt: unknown state %q", r.State)
	}
	dir, err := s.dir(root)
	if err != nil {
		return err
	}
	unlock, err := lockMailbox(ctx, dir)
	if err != nil {
		return err
	}
	defer unlock()
	lg, err := s.load(root, dir)
	if err != nil {
		return err
	}
	if _, ok := lg.byID[r.ID]; !ok {
		return fmt.Errorf("receipt for %q: %w", r.ID, ErrNoMessage)
	}
	if r.At.IsZero() {
		r.At = s.clock()
	}
	r.At = r.At.UTC()
	return writeLine(dir, logLine{Receipt: &r})
}

// Query reads and folds the whole log under a shared file lock.
func (s *FileStore) Query(ctx context.Context, root string, q Query) ([]Entry, error) { //nolint:gocritic // hugeParam: Store takes Query by value (design §4.4).
	dir, err := s.dir(root)
	if err != nil {
		return nil, err
	}
	if _, statErr := os.Stat(filepath.Join(dir, logFile)); errors.Is(statErr, fs.ErrNotExist) {
		return nil, nil
	}
	unlock, err := lockfile.Shared(ctx, filepath.Join(dir, lockFile))
	if err != nil {
		return nil, fmt.Errorf("locking the mailbox: %w", err)
	}
	defer unlock()
	lg, err := s.load(root, dir)
	if err != nil {
		return nil, err
	}
	limit := q.Limit
	if limit <= 0 {
		limit = defaultLimit
	}
	limit = min(limit, maxLimit)
	out := []Entry{}
	for i := range lg.entries {
		if len(out) == limit {
			break
		}
		if q.matches(&lg.entries[i]) {
			out = append(out, lg.entries[i])
		}
	}
	return out, nil
}

func (q *Query) matches(e *Entry) bool {
	switch {
	case e.Seq <= q.AfterSeq,
		q.ID != "" && e.ID != q.ID,
		q.Thread != "" && e.Thread != q.Thread,
		q.To != "" && e.To.Workspace != q.To,
		q.From != "" && e.From.Workspace != q.From,
		q.Party != "" && e.From.Kind != q.Party && e.To.Kind != q.Party,
		len(q.Kinds) > 0 && !slices.Contains(q.Kinds, e.Kind),
		len(q.States) > 0 && !slices.Contains(q.States, e.State):
		return false
	}
	return true
}

func sameSender(a, b *Party) bool {
	return a.Kind == b.Kind && a.Workspace == b.Workspace && a.Environment == b.Environment
}

// lockMailbox creates the mailbox directory (0700) and takes its exclusive lock.
func lockMailbox(ctx context.Context, dir string) (func(), error) {
	if err := os.MkdirAll(dir, 0o700); err != nil { //nolint:gosec // G703: dir comes from FileStore.dir, which validates the root.
		return nil, fmt.Errorf("creating the mailbox directory: %w", err)
	}
	if err := privfile.RestrictDir(dir); err != nil {
		return nil, fmt.Errorf("restricting the mailbox directory: %w", err)
	}
	unlock, err := lockfile.Exclusive(ctx, filepath.Join(dir, lockFile))
	if err != nil {
		return nil, fmt.Errorf("locking the mailbox: %w", err)
	}
	return unlock, nil
}

// folded is a log read and folded.
type folded struct {
	entries []Entry
	byID    map[string]int
	lastSeq int64
}

// load reads the log of dir and folds receipts onto messages. The caller
// holds the lock. A line that does not make sense is skipped and warned about.
func (s *FileStore) load(root, dir string) (*folded, error) {
	lg := &folded{byID: map[string]int{}}
	f, err := os.Open(filepath.Join(dir, logFile)) //nolint:gosec // G703: dir comes from FileStore.dir.
	if errors.Is(err, fs.ErrNotExist) {
		return lg, nil
	}
	if err != nil {
		return nil, fmt.Errorf("opening the mailbox log: %w", err)
	}
	defer func() { _ = f.Close() }()
	r := bufio.NewReader(f)
	for n := 1; ; n++ {
		raw, err := r.ReadBytes('\n')
		if len(bytes.TrimSpace(raw)) > 0 {
			s.fold(lg, root, n, raw)
		}
		if errors.Is(err, io.EOF) {
			return lg, nil
		}
		if err != nil {
			return nil, fmt.Errorf("reading the mailbox log: %w", err)
		}
	}
}

func (s *FileStore) fold(lg *folded, root string, n int, raw []byte) {
	skip := func(why string) { s.warn(fmt.Sprintf("mailbox %s: log line %d skipped: %s", root, n, why)) }
	var l logLine
	if err := json.Unmarshal(raw, &l); err != nil {
		skip("not valid JSON")
		return
	}
	switch {
	case l.Message != nil:
		m := *l.Message
		if m.ID == "" {
			skip("message without an id")
			return
		}
		if _, dup := lg.byID[m.ID]; dup {
			skip("message id " + m.ID + " repeated")
			return
		}
		lg.byID[m.ID] = len(lg.entries)
		lg.entries = append(lg.entries, Entry{Message: m, State: StateQueued, StateAt: m.CreatedAt})
		lg.lastSeq = max(lg.lastSeq, m.Seq)
		lg.answer(&m)
	case l.Receipt != nil:
		r := l.Receipt
		i, ok := lg.byID[r.ID]
		switch {
		case !ok:
			skip("receipt for unknown message " + r.ID)
		case !r.State.Valid():
			skip(fmt.Sprintf("receipt with unknown state %q", r.State))
		case advances(lg.entries[i].State, r.State):
			lg.entries[i].State, lg.entries[i].StateAt = r.State, r.At
		}
	default:
		skip("neither a message nor a receipt")
	}
}

// stateRank orders the states of design §4.3 by how far along a message is.
// queued and held are one rank: a cancel's hold and its release go both ways.
func stateRank(s State) int {
	return stateRanks[s] // queued, held and any other state rank 0
}

var stateRanks = map[State]int{ //nolint:gochecknoglobals // a read-only table.
	StateWritten: 1, StateDelivered: 2, StateRead: 3, StateCancelled: 4, StateExpired: 4, StateAnswered: 5,
}

// advances reports whether a receipt of state next moves a message that is in
// state cur. A receipt is applied only if it moves the message forward, so a
// late or repeated one (two runners, a delivery retried) can't undo a later
// state. The exceptions are the two moves ws makes on purpose: a written
// message is queued again when its process stopped, and a queued one is held
// and released by a cancel.
func advances(cur, next State) bool {
	if cur == StateAnswered {
		return false
	}
	if next == StateQueued || next == StateHeld {
		return stateRank(cur) <= stateRank(StateWritten)
	}
	return stateRank(next) > stateRank(cur)
}

// answer marks the question or approval request m answers, the first time.
func (lg *folded) answer(m *Message) {
	var want Kind
	switch m.Kind {
	case KindAnswer:
		want = KindQuestion
	case KindDecision:
		want = KindApprovalRequest
	default:
		return
	}
	i, ok := lg.byID[m.ReplyTo]
	if !ok || lg.entries[i].Kind != want || lg.entries[i].Answer != "" {
		return
	}
	e := &lg.entries[i]
	e.State, e.StateAt, e.Answer = StateAnswered, m.CreatedAt, m.ID
}

// writeLine appends l to the log and fsyncs it. A log that ends in a partial
// line (a crash) gets a newline first, so the new line stands alone.
func writeLine(dir string, l logLine) error {
	b, err := json.Marshal(l)
	if err != nil {
		return fmt.Errorf("encoding a mailbox line: %w", err)
	}
	path := filepath.Join(dir, logFile)
	_, statErr := os.Stat(path) //nolint:gosec // G703: path is inside a validated mailbox directory.
	created := errors.Is(statErr, fs.ErrNotExist)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o600) //nolint:gosec // G703: path is inside a validated mailbox directory.
	if err != nil {
		return fmt.Errorf("opening the mailbox log: %w", err)
	}
	defer func() { _ = f.Close() }()
	if created {
		if err := privfile.RestrictFile(path); err != nil {
			return fmt.Errorf("restricting the mailbox log: %w", err)
		}
	}
	if fi, err := f.Stat(); err == nil && fi.Size() > 0 {
		var last [1]byte
		if _, err := f.ReadAt(last[:], fi.Size()-1); err == nil && last[0] != '\n' {
			b = append([]byte{'\n'}, b...)
		}
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		return fmt.Errorf("writing the mailbox log: %w", err)
	}
	if err := f.Sync(); err != nil {
		return fmt.Errorf("syncing the mailbox log: %w", err)
	}
	if created {
		syncDir(dir)
	}
	return nil
}

// syncDir makes a new file's directory entry durable; it is best effort,
// because some systems can't fsync a directory.
func syncDir(dir string) {
	d, err := os.Open(dir) //nolint:gosec // G703: dir is a validated mailbox directory.
	if err != nil {
		return
	}
	_ = d.Sync()
	_ = d.Close()
}
