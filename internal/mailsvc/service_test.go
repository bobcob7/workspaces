package mailsvc

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
	"github.com/bobcob7/workspaces/internal/session"
)

var testNow = time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)

// fakeTree is a Tree over a parent map. "remote" is a granter table.
type fakeTree struct {
	runners    map[string]string // id -> runner; claude when unset
	ended      map[string]bool
	unreadable map[string]bool
	parents    map[string]string // child -> parent; roots are absent values ""
	envs       map[string]string
	granters   map[string][2]string // root -> {workspace, environment}
	loops      map[string]bool
	hidden     map[string]bool
	// snapshots counts Snapshot calls; snapshotErr, when set, fails them.
	snapshots   int
	snapshotErr error
}

func (f *fakeTree) Snapshot() (TreeView, error) {
	f.snapshots++
	if f.snapshotErr != nil {
		return nil, f.snapshotErr
	}
	return f, nil
}

// newTree: boss > kid > grand; boss > kid2 > cousin; other (another tree).
func newTree() *fakeTree {
	return &fakeTree{
		parents: map[string]string{"boss": "", "kid": "boss", "grand": "kid", "kid2": "boss", "cousin": "kid2", "other": ""},
		envs:    map[string]string{},
	}
}

func (f *fakeTree) Ancestors(id string) []string {
	var out []string
	for p := f.parents[id]; p != ""; p = f.parents[p] {
		out = append(out, p)
	}
	return out
}

func (f *fakeTree) Root(id string) (string, bool) {
	if _, ok := f.parents[id]; !ok {
		return "", false
	}
	chain := append([]string{id}, f.Ancestors(id)...)
	return chain[len(chain)-1], true
}

func (f *fakeTree) Relation(from, to string) (string, bool) {
	anc := f.Ancestors(from)
	if len(anc) > 0 && anc[0] == to {
		return "parent", true
	}
	if slices.Contains(anc, to) {
		return "ancestor", true
	}
	if slices.Contains(f.Ancestors(to), from) {
		return "child", true
	}
	return "", false
}

func (f *fakeTree) Roots() []string {
	var out []string
	for id, parent := range f.parents {
		if parent == "" && f.envs[id] == "" {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

func (f *fakeTree) LoopRun(id string) bool { return f.loops[id] }

func (f *fakeTree) Describe(id string) (WorkspaceInfo, bool) {
	parent, ok := f.parents[id]
	return WorkspaceInfo{Name: id, Parent: parent, Hidden: f.hidden[id], Runner: cmp.Or(f.runners[id], RunnerClaude), Ended: f.ended[id], Unreadable: f.unreadable[id]}, ok
}

func (f *fakeTree) Environment(id string) string { return f.envs[id] }

func (f *fakeTree) Granter(root string) (string, string, bool) {
	g, ok := f.granters[root]
	return g[0], g[1], ok
}

// memStore is the log behind a StoreMock.
type memStore struct {
	mu      sync.Mutex
	entries []mail.Entry
	seq     int64
	appends []mail.Message
	// rootOf is the mailbox an entry was stored in; an entry added without
	// one is visible from every root. appendRoots and queryRoots are the root
	// of each Append and Query call, in order.
	rootOf      map[string]string
	appendRoots []string
	queryRoots  []string
	// appendErr, when set, is what Append returns instead of storing.
	appendErr error
	// now, when set, is the time of an Append; else testNow.
	now func() time.Time
}

func (s *memStore) append(_ context.Context, root string, m mail.Message) (mail.Message, error) { //nolint:gocritic // hugeParam: the signature of mail.Store.
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.appendErr != nil {
		return mail.Message{}, s.appendErr
	}
	if m.IdempotencyKey != "" {
		for i := range s.entries {
			if s.entries[i].IdempotencyKey == m.IdempotencyKey && s.entries[i].From == m.From {
				return s.entries[i].Message, mail.ErrDuplicate
			}
		}
	}
	s.seq++
	if m.ID == "" {
		m.ID = fmt.Sprintf("m-%d", s.seq)
	}
	m.Seq = s.seq
	if m.Thread == "" {
		m.Thread = m.ID
	}
	m.V, m.CreatedAt = mail.Version, testNow
	if s.now != nil {
		m.CreatedAt = s.now()
	}
	s.appends = append(s.appends, m)
	s.appendRoots = append(s.appendRoots, root)
	if root != "" {
		if s.rootOf == nil {
			s.rootOf = map[string]string{}
		}
		s.rootOf[m.ID] = root
	}
	if m.ReplyTo != "" && (m.Kind == mail.KindAnswer || m.Kind == mail.KindDecision) {
		for i := range s.entries {
			if s.entries[i].ID == m.ReplyTo && s.entries[i].State != mail.StateAnswered {
				s.entries[i].State, s.entries[i].Answer, s.entries[i].StateAt = mail.StateAnswered, m.ID, m.CreatedAt
			}
		}
	}
	s.entries = append(s.entries, mail.Entry{Message: m, State: mail.StateQueued})
	return m, nil
}

func (s *memStore) receipt(_ context.Context, _ string, r mail.Receipt) error { //nolint:gocritic // hugeParam: the signature of mail.Store.
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.entries {
		if s.entries[i].ID == r.ID {
			s.entries[i].State, s.entries[i].StateAt, s.entries[i].Detail = r.State, r.At, r.Detail
			return nil
		}
	}
	return mail.ErrNoMessage
}

func (s *memStore) query(_ context.Context, root string, q mail.Query) ([]mail.Entry, error) { //nolint:gocritic // hugeParam: the signature of mail.Store.
	s.mu.Lock()
	defer s.mu.Unlock()
	s.queryRoots = append(s.queryRoots, root)
	var out []mail.Entry
	for i := range s.entries {
		e := s.entries[i]
		switch {
		case s.rootOf[e.ID] != "" && s.rootOf[e.ID] != root:
			continue
		case q.ID != "" && e.ID != q.ID,
			q.From != "" && e.From.Workspace != q.From,
			q.To != "" && e.To.Workspace != q.To,
			q.Party != "" && e.From.Kind != q.Party && e.To.Kind != q.Party,
			q.Thread != "" && e.Thread != q.Thread,
			q.IdempotencyKey != "" && e.IdempotencyKey != q.IdempotencyKey,
			e.Seq <= q.AfterSeq,
			len(q.Kinds) > 0 && !slices.Contains(q.Kinds, e.Kind),
			len(q.States) > 0 && !slices.Contains(q.States, e.State):
			continue
		}
		out = append(out, e)
		if q.Limit > 0 && len(out) >= q.Limit {
			break
		}
	}
	return out, nil
}

// add stores an entry directly, as an earlier message.
func (s *memStore) add(m mail.Message, state mail.State) mail.Entry { //nolint:gocritic // hugeParam: a test helper.
	_, _ = s.append(context.Background(), "", m)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.entries[len(s.entries)-1].State = state
	return s.entries[len(s.entries)-1]
}

// addIn stores an entry in the mailbox of root.
func (s *memStore) addIn(root string, m mail.Message, state mail.State) mail.Entry { //nolint:gocritic // hugeParam: a test helper.
	e := s.add(m, state)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.rootOf == nil {
		s.rootOf = map[string]string{}
	}
	s.rootOf[e.ID] = root
	return e
}

type fixture struct {
	svc    *Service
	mem    *memStore
	store  *StoreMock
	notify *NotifierMock
	intr   *InterrupterMock
	appr   *ApproverMock
	tree   *fakeTree
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	mem := &memStore{}
	store := &StoreMock{AppendFunc: mem.append, ReceiptFunc: mem.receipt, QueryFunc: mem.query}
	notify := &NotifierMock{NotifyFunc: func(string) {}}
	intr := &InterrupterMock{InterruptFunc: func(context.Context, string) error { return nil }}
	appr := &ApproverMock{ApproveFunc: func(context.Context, string, session.Decision) error { return nil }}
	tree := newTree()
	svc := New(store, tree, notify, func() time.Time { return testNow }, WithInterrupter(intr), WithApprover(appr))
	return &fixture{svc: svc, mem: mem, store: store, notify: notify, intr: intr, appr: appr, tree: tree}
}

func agent(ws string) Identity { return Identity{Kind: mailapi.KindAgent, Workspace: ws} }

func assertCode(t *testing.T, err error, code string) {
	t.Helper()
	got, ok := errorsAsAPI(err)
	require.True(t, ok, "want a mailapi error, got %v", err)
	assert.Equal(t, code, got.Code, got.Message)
}

func TestNew(t *testing.T) {
	t.Run("a service without an interrupter still cancels", func(t *testing.T) {
		f := newFixture(t)
		svc := New(f.store, f.tree, f.notify, func() time.Time { return testNow })
		_, err := svc.Cancel(t.Context(), agent("boss"), mailapi.CancelRequest{To: "kid", Body: "stop"})
		require.NoError(t, err)
	})
}

func TestIdentity(t *testing.T) {
	t.Run("an unknown identity kind is a usage error", func(t *testing.T) {
		f := newFixture(t)
		_, err := f.svc.Send(t.Context(), Identity{Kind: "robot", Workspace: "kid"}, mailapi.SendRequest{To: "parent", Body: "x"})
		assertCode(t, err, mailapi.CodeUsage)
	})
	t.Run("an agent in no known workspace is not in the tree", func(t *testing.T) {
		f := newFixture(t)
		_, err := f.svc.Send(t.Context(), agent("ghost"), mailapi.SendRequest{To: "parent", Body: "x"})
		assertCode(t, err, mailapi.CodeNotInTree)
		assert.Empty(t, f.mem.appends)
	})
	t.Run("a person on a connection bound to an agent session is person_only", func(t *testing.T) {
		f := newFixture(t)
		_, err := f.svc.Send(t.Context(), Identity{Kind: mailapi.KindPerson, Bound: true}, mailapi.SendRequest{To: "kid", Body: "x"})
		assertCode(t, err, mailapi.CodePersonOnly)
		assert.Empty(t, f.mem.appends)
	})
}
