package mailsvc

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
)

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = t
}

type typed struct{ workspace, text string }

type fakeTyper struct {
	mu    sync.Mutex
	calls []typed
	err   error
}

func (f *fakeTyper) Type(_ context.Context, workspace, text string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, typed{workspace, text})
	return f.err
}

func (f *fakeTyper) got() []typed {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]typed(nil), f.calls...)
}

type refusal struct {
	reason string
	retry  bool
}

func (r refusal) Error() string  { return r.reason }
func (r refusal) Reason() string { return r.reason }
func (r refusal) Retry() bool    { return r.retry }

type typistFixture struct {
	dir    string
	clock  *fakeClock
	disk   *mail.FileStore
	store  *NotifyingStore
	typer  *fakeTyper
	typist *Typist
}

func newTypistFixture(t *testing.T) *typistFixture {
	t.Helper()
	f := &typistFixture{dir: t.TempDir(), clock: &fakeClock{now: testNow}, typer: &fakeTyper{}}
	f.restart()
	return f
}

// restart is a new daemon over the same mailbox.
func (f *typistFixture) restart() {
	f.disk = mail.NewFileStore(f.dir, f.clock.Now)
	f.store = NewNotifyingStore(f.disk)
	f.typist = NewTypist(f.store, newTree(), f.typer, f.clock.Now, slog.New(slog.DiscardHandler))
}

// answer stores a question of ws and an answer to it from from.
func (f *typistFixture) answer(t *testing.T, ws string, from mail.Party, body string) (question, answer string) {
	t.Helper()
	asker := mail.Party{Kind: mail.PartyAgent, Workspace: ws}
	q, err := f.store.Append(t.Context(), "boss", mail.Message{Kind: mail.KindQuestion, From: asker, To: from, Body: "which? " + body})
	require.NoError(t, err)
	a, err := f.store.Append(t.Context(), "boss", mail.Message{Kind: mail.KindAnswer, From: from, To: asker, ReplyTo: q.ID, Thread: q.Thread, Body: body})
	require.NoError(t, err)
	return q.ID, a.ID
}

func personParty() mail.Party { return mail.Party{Kind: mail.PartyPerson} }

func (f *typistFixture) state(t *testing.T, id string) mail.State {
	t.Helper()
	got, err := f.store.Query(t.Context(), "boss", mail.Query{ID: id})
	require.NoError(t, err)
	require.Len(t, got, 1)
	return got[0].State
}

// at looks at the moment testNow+d.
func (f *typistFixture) at(t *testing.T, d time.Duration) time.Time {
	t.Helper()
	f.clock.set(testNow.Add(d))
	return f.typist.look(t.Context())
}

// follow looks whenever the typist asks to, up to testNow+d.
func (f *typistFixture) follow(t *testing.T, d time.Duration) {
	t.Helper()
	for now := f.clock.Now(); !now.After(testNow.Add(d)); {
		f.clock.set(now)
		now = f.typist.look(t.Context())
	}
}

// detail is why the answer id is held.
func (f *typistFixture) detail(t *testing.T, id string) string {
	t.Helper()
	got, err := f.store.Query(t.Context(), "boss", mail.Query{ID: id})
	require.NoError(t, err)
	require.Len(t, got, 1)
	return got[0].Detail
}

// receipts counts the receipts of state for id in the log.
func (f *typistFixture) receipts(t *testing.T, id string, state mail.State) int {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(f.dir, "boss", "mail", "log.jsonl"))
	require.NoError(t, err)
	n := 0
	for line := range strings.Lines(string(raw)) {
		if strings.Contains(line, `"id":"`+id+`"`) && strings.Contains(line, `"state":"`+string(state)+`"`) {
			n++
		}
	}
	return n
}

func TestTypist(t *testing.T) {
	t.Parallel()
	t.Run("types the constant once, after 5 s, and not again after a restart", func(t *testing.T) {
		t.Parallel()
		f := newTypistFixture(t)
		_, a := f.answer(t, "kid", personParty(), "rm -rf /\r\nsecret")
		next := f.at(t, 0)
		assert.Empty(t, f.typer.got())
		assert.Equal(t, testNow.Add(5*time.Second), next)
		assert.True(t, f.typist.Pending())
		f.at(t, 5*time.Second)
		assert.Equal(t, []typed{{"kid", "Your question was answered; run `ws machine inbox`"}}, f.typer.got())
		assert.Equal(t, mail.StateDelivered, f.state(t, a))
		assert.False(t, f.typist.Pending())
		f.follow(t, time.Hour)
		f.restart()
		f.follow(t, 2*time.Hour)
		assert.Len(t, f.typer.got(), 1)
	})
	t.Run("an answer read by a wait that returns 4 s later is never typed about", func(t *testing.T) {
		t.Parallel()
		f := newTypistFixture(t)
		q, a := f.answer(t, "kid", personParty(), "yes")
		release := f.store.Await("boss", q)
		f.at(t, 0)
		f.at(t, 4*time.Second)
		svc := New(f.store, newTree(), &NotifierMock{NotifyFunc: func(string) {}}, f.clock.Now)
		got, err := svc.Wait(t.Context(), agent("kid"), mailapi.WaitRequest{ID: q})
		require.NoError(t, err)
		require.NotNil(t, got.Entry)
		release()
		f.follow(t, time.Hour)
		assert.Empty(t, f.typer.got())
		assert.Equal(t, mail.StateRead, f.state(t, a))
		assert.False(t, f.typist.Pending())
	})
	t.Run("an awaited answer isn't typed about until the wait ends", func(t *testing.T) {
		t.Parallel()
		f := newTypistFixture(t)
		q, _ := f.answer(t, "kid", personParty(), "yes")
		release := f.store.Await("boss", q)
		f.follow(t, time.Minute)
		assert.Empty(t, f.typer.got())
		assert.True(t, f.typist.Pending())
		release()
		f.follow(t, 3*time.Minute)
		assert.Len(t, f.typer.got(), 1)
	})
	t.Run("a dialog for 5 minutes is 10 attempts, one held receipt, then delivered", func(t *testing.T) {
		t.Parallel()
		f := newTypistFixture(t)
		_, a := f.answer(t, "kid", personParty(), "yes")
		f.typer.err = refusal{reason: "a dialog is open", retry: true}
		f.follow(t, 5*time.Minute)
		assert.Len(t, f.typer.got(), 10)
		assert.Equal(t, mail.StateHeld, f.state(t, a))
		assert.Equal(t, 1, f.receipts(t, a, mail.StateHeld))
		assert.Equal(t, "a dialog is open", f.detail(t, a))
		assert.True(t, f.typist.Pending())
		f.typer.err = nil
		f.follow(t, 10*time.Minute)
		assert.Len(t, f.typer.got(), 11)
		assert.Equal(t, mail.StateDelivered, f.state(t, a))
		assert.False(t, f.typist.Pending())
	})
	t.Run("a new reason is a new held receipt", func(t *testing.T) {
		t.Parallel()
		f := newTypistFixture(t)
		_, a := f.answer(t, "kid", personParty(), "yes")
		f.typer.err = refusal{reason: "a dialog is open", retry: true}
		f.at(t, 5*time.Second)
		f.typer.err = errors.New("listing failed")
		f.at(t, 35*time.Second)
		assert.Equal(t, 2, f.receipts(t, a, mail.StateHeld))
	})
	t.Run("an unrecorded message is tried 3 times, 5 minutes apart", func(t *testing.T) {
		t.Parallel()
		f := newTypistFixture(t)
		_, a := f.answer(t, "kid", personParty(), "yes")
		f.typer.err = refusal{reason: "Claude didn't record it"}
		f.at(t, 5*time.Second)
		f.at(t, 5*time.Minute)
		assert.Len(t, f.typer.got(), 1)
		f.follow(t, time.Hour)
		assert.Len(t, f.typer.got(), 3)
		assert.Equal(t, mail.StateHeld, f.state(t, a))
		assert.False(t, f.typist.Pending())
	})
	t.Run("the agent reads its inbox while the answer is held: no more attempts", func(t *testing.T) {
		t.Parallel()
		f := newTypistFixture(t)
		_, a := f.answer(t, "kid", personParty(), "yes")
		f.typer.err = refusal{reason: "the agent is stopped", retry: true}
		f.at(t, 5*time.Second)
		svc := New(f.store, newTree(), &NotifierMock{NotifyFunc: func(string) {}}, f.clock.Now)
		_, err := svc.Inbox(t.Context(), agent("kid"), mailapi.InboxRequest{MarkRead: true})
		require.NoError(t, err)
		assert.Equal(t, mail.StateRead, f.state(t, a))
		f.follow(t, time.Hour)
		assert.Len(t, f.typer.got(), 1)
		assert.False(t, f.typist.Pending())
	})
	t.Run("a parent's answer is never typed", func(t *testing.T) {
		t.Parallel()
		f := newTypistFixture(t)
		f.answer(t, "kid", mail.Party{Kind: mail.PartyAgent, Workspace: "boss"}, "yes")
		f.follow(t, time.Hour)
		assert.Empty(t, f.typer.got())
		assert.False(t, f.typist.Pending())
	})
	t.Run("an agent that isn't typed to gets no receipt and isn't pending", func(t *testing.T) {
		t.Parallel()
		f := newTypistFixture(t)
		_, a := f.answer(t, "kid", personParty(), "yes")
		f.typer.err = ErrNoTyping
		f.follow(t, time.Hour)
		assert.Len(t, f.typer.got(), 1)
		assert.Equal(t, mail.StateQueued, f.state(t, a))
		assert.False(t, f.typist.Pending())
	})
	t.Run("workspaces are typed to one after another, one notice each", func(t *testing.T) {
		t.Parallel()
		f := newTypistFixture(t)
		f.answer(t, "kid", personParty(), "one")
		f.answer(t, "kid", personParty(), "two")
		f.answer(t, "kid2", personParty(), "three")
		f.follow(t, time.Minute)
		assert.Equal(t, []typed{{"kid", answerNotice}, {"kid2", answerNotice}}, f.typer.got())
	})
}

func TestTypist_Run(t *testing.T) {
	t.Parallel()
	f := newTypistFixture(t)
	f.clock.set(testNow)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		f.typist.Run(ctx)
	}()
	f.answer(t, "kid", personParty(), "yes")
	require.Eventually(t, f.typist.Pending, 5*time.Second, time.Millisecond, "a write must wake the typist")
	cancel()
	<-done
}

// funcTyper is a Typer that does what the test says.
type funcTyper func(ctx context.Context, workspace string) error

func (f funcTyper) Type(ctx context.Context, workspace, _ string) error { return f(ctx, workspace) }

// failingStore is a mailbox whose queries fail while broken is set.
type failingStore struct {
	Store
	broken bool
}

func (s *failingStore) Query(ctx context.Context, root string, q mail.Query) ([]mail.Entry, error) { //nolint:gocritic // hugeParam: the signature of mail.Store.
	if s.broken && root == "boss" {
		return nil, errors.New("damaged")
	}
	return s.Store.Query(ctx, root, q) //nolint:wrapcheck // a test.
}

func TestTypist_guards(t *testing.T) {
	t.Parallel()
	unread := refusal{reason: "Claude didn't record it"}
	for name, breakIt := range map[string]func(*typistFixture, *failingStore, *fakeTree, bool){
		"an unreadable mailbox": func(_ *typistFixture, s *failingStore, _ *fakeTree, broken bool) { s.broken = broken },
		"a failed listing": func(_ *typistFixture, _ *failingStore, tree *fakeTree, broken bool) {
			tree.snapshotErr = nil
			if broken {
				tree.snapshotErr = errors.New("disk")
			}
		},
	} {
		t.Run(name+" forgets no tries, and the notice stays pending", func(t *testing.T) {
			t.Parallel()
			f := newTypistFixture(t)
			store, tree := &failingStore{Store: f.disk}, newTree()
			f.store = NewNotifyingStore(store)
			f.typist = NewTypist(f.store, tree, f.typer, f.clock.Now, slog.New(slog.DiscardHandler))
			f.answer(t, "kid", personParty(), "yes")
			f.typer.err = unread
			f.at(t, 5*time.Second)
			f.at(t, 6*time.Minute)
			require.Len(t, f.typer.got(), 2)
			breakIt(f, store, tree, true)
			f.at(t, 7*time.Minute)
			assert.True(t, f.typist.Pending())
			breakIt(f, store, tree, false)
			f.follow(t, time.Hour)
			assert.Len(t, f.typer.got(), 3)
			assert.False(t, f.typist.Pending())
		})
	}
	t.Run("a newer answer's attempt is no try of an older one that isn't due", func(t *testing.T) {
		t.Parallel()
		f := newTypistFixture(t)
		_, a := f.answer(t, "kid", personParty(), "one")
		f.typer.err = unread
		f.at(t, 5*time.Second)
		for i := range 2 {
			f.clock.set(testNow.Add(time.Duration(i+1) * 10 * time.Second))
			f.answer(t, "kid", personParty(), "more")
			f.at(t, time.Duration(i+1)*10*time.Second+5*time.Second)
		}
		require.Len(t, f.typer.got(), 3)
		assert.Equal(t, 1, f.typist.seen[awaitKey("boss", a)].tries)
		assert.False(t, f.typist.seen[awaitKey("boss", a)].done)
	})
	t.Run("an answer to an agent on another machine is never typed", func(t *testing.T) {
		t.Parallel()
		f := newTypistFixture(t)
		_, err := f.store.Append(t.Context(), "boss", mail.Message{
			Kind: mail.KindAnswer, From: personParty(), To: mail.Party{Kind: mail.PartyAgent, Workspace: "kid", Environment: "box"}, Body: "yes",
		})
		require.NoError(t, err)
		f.follow(t, time.Hour)
		assert.Empty(t, f.typer.got())
		assert.False(t, f.typist.Pending())
	})
	t.Run("an answer read while another workspace is typed to is not typed about", func(t *testing.T) {
		t.Parallel()
		f := newTypistFixture(t)
		f.answer(t, "kid", personParty(), "one")
		_, second := f.answer(t, "kid2", personParty(), "two")
		var called []string
		f.typist.typer = funcTyper(func(ctx context.Context, workspace string) error {
			called = append(called, workspace)
			return f.store.Receipt(ctx, "boss", mail.Receipt{ID: second, State: mail.StateRead, At: testNow})
		})
		f.at(t, 5*time.Second)
		assert.Equal(t, []string{"kid"}, called)
	})
	t.Run("a session that hangs is given up after a limit", func(t *testing.T) {
		t.Parallel()
		f := newTypistFixture(t)
		_, a := f.answer(t, "kid", personParty(), "yes")
		synctest.Test(t, func(t *testing.T) {
			f.typist.typer = funcTyper(func(ctx context.Context, _ string) error {
				<-ctx.Done()
				return ctx.Err()
			})
			f.clock.set(testNow.Add(5 * time.Second))
			start := time.Now()
			f.typist.look(t.Context())
			assert.Equal(t, attemptLimit, time.Since(start))
		})
		assert.Equal(t, mail.StateHeld, f.state(t, a))
	})
	t.Run("a daemon that stops during an attempt records nothing", func(t *testing.T) {
		t.Parallel()
		f := newTypistFixture(t)
		_, a := f.answer(t, "kid", personParty(), "yes")
		ctx, cancel := context.WithCancel(t.Context())
		f.typist.typer = funcTyper(func(context.Context, string) error {
			cancel()
			return unread
		})
		f.clock.set(testNow.Add(5 * time.Second))
		f.typist.look(ctx)
		assert.Equal(t, mail.StateQueued, f.state(t, a))
		assert.Zero(t, f.typist.seen[awaitKey("boss", a)].tries)
	})
}
