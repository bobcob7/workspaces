package mail

import (
	"bufio"
	"context"
	"encoding/json/v2"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/exectest"
	"github.com/bobcob7/workspaces/internal/lockfile"
)

const root = "root-1"

var t0 = time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)

func newStore(t *testing.T) (*FileStore, string) {
	t.Helper()
	dir := t.TempDir()
	var n atomic.Int64
	s := NewFileStore(dir, func() time.Time { return t0.Add(time.Duration(n.Add(1)) * time.Second) })
	return s, dir
}

func agentMsg(from, to string, kind Kind, body string) Message {
	return Message{
		Kind: kind, Body: body,
		From: Party{Kind: PartyAgent, Workspace: from},
		To:   Party{Kind: PartyAgent, Workspace: to},
	}
}

func logPath(dir string) string { return filepath.Join(dir, root, "mail", "log.jsonl") }

func TestFileStoreAppend(t *testing.T) {
	ctx := t.Context()
	t.Run("assigns id, seq, uuid, version, thread and time", func(t *testing.T) {
		s, _ := newStore(t)
		got, err := s.Append(ctx, root, agentMsg("a", "b", KindNote, "hi"))
		require.NoError(t, err)
		assert.Regexp(t, idPattern, got.ID)
		assert.Equal(t, int64(1), got.Seq)
		assert.Equal(t, UUIDFor(got.ID), got.UUID)
		assert.Equal(t, 1, got.V)
		assert.Equal(t, got.ID, got.Thread)
		assert.Equal(t, t0.Add(time.Second), got.CreatedAt)
		second, err := s.Append(ctx, root, agentMsg("a", "b", KindNote, "again"))
		require.NoError(t, err)
		assert.Equal(t, int64(2), second.Seq)
		assert.NotEqual(t, got.ID, second.ID)
	})
	t.Run("keeps a given id and thread", func(t *testing.T) {
		s, _ := newStore(t)
		m := agentMsg("a", "b", KindNote, "x")
		m.ID, m.Thread = "m-GIVEN", "m-T"
		got, err := s.Append(ctx, root, m)
		require.NoError(t, err)
		assert.Equal(t, "m-GIVEN", got.ID)
		assert.Equal(t, "m-T", got.Thread)
		assert.Equal(t, UUIDFor("m-GIVEN"), got.UUID)
	})
	t.Run("a repeated id is a duplicate", func(t *testing.T) {
		s, _ := newStore(t)
		m := agentMsg("a", "b", KindNote, "x")
		m.ID = "m-SAME"
		first, err := s.Append(ctx, root, m)
		require.NoError(t, err)
		m.Body = "other"
		again, err := s.Append(ctx, root, m)
		require.ErrorIs(t, err, ErrDuplicate)
		assert.Equal(t, first, again)
	})
	t.Run("creates the directory 0700 and the files 0600", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("modes are POSIX")
		}
		s, dir := newStore(t)
		_, err := s.Append(ctx, root, agentMsg("a", "b", KindNote, "x"))
		require.NoError(t, err)
		for p, want := range map[string]os.FileMode{
			filepath.Join(dir, root, "mail"):              0o700,
			filepath.Join(dir, root, "mail", "log.jsonl"): 0o600,
			filepath.Join(dir, root, "mail", "lock"):      0o600,
		} {
			fi, err := os.Stat(p)
			require.NoError(t, err, p)
			assert.Equal(t, want, fi.Mode().Perm(), p)
		}
	})
	t.Run("writes one JSON line tagged message", func(t *testing.T) {
		s, dir := newStore(t)
		got, err := s.Append(ctx, root, agentMsg("a", "b", KindNote, "x"))
		require.NoError(t, err)
		raw, err := os.ReadFile(logPath(dir))
		require.NoError(t, err)
		assert.True(t, strings.HasSuffix(string(raw), "\n"))
		var line struct {
			Message *Message `json:"message"`
		}
		require.NoError(t, json.Unmarshal(raw, &line))
		require.NotNil(t, line.Message)
		assert.Equal(t, got, *line.Message)
	})
	t.Run("a repeated idempotency key from the same sender returns the stored message", func(t *testing.T) {
		s, dir := newStore(t)
		m := agentMsg("a", "b", KindNote, "x")
		m.IdempotencyKey = "k1"
		first, err := s.Append(ctx, root, m)
		require.NoError(t, err)
		m.Body = "retry"
		again, err := s.Append(ctx, root, m)
		require.ErrorIs(t, err, ErrDuplicate)
		assert.Equal(t, first, again)
		assert.Equal(t, "x", again.Body)
		raw, err := os.ReadFile(logPath(dir))
		require.NoError(t, err)
		assert.Equal(t, 1, strings.Count(string(raw), "\n"))
	})
	t.Run("the same key from another sender or an empty key is no duplicate", func(t *testing.T) {
		s, _ := newStore(t)
		m := agentMsg("a", "b", KindNote, "x")
		m.IdempotencyKey = "k1"
		_, err := s.Append(ctx, root, m)
		require.NoError(t, err)
		other := agentMsg("c", "b", KindNote, "x")
		other.IdempotencyKey = "k1"
		_, err = s.Append(ctx, root, other)
		require.NoError(t, err)
		remote := agentMsg("a", "b", KindNote, "x")
		remote.From.Environment = "env-2"
		remote.IdempotencyKey = "k1"
		_, err = s.Append(ctx, root, remote)
		require.NoError(t, err)
		for range 2 {
			_, err = s.Append(ctx, root, agentMsg("a", "b", KindNote, "x"))
			require.NoError(t, err)
		}
	})
	t.Run("a person's key is scoped to the person party", func(t *testing.T) {
		s, _ := newStore(t)
		m := Message{Kind: KindNote, From: Party{Kind: PartyPerson}, To: Party{Kind: PartyAgent, Workspace: "b"}, IdempotencyKey: "k"}
		_, err := s.Append(ctx, root, m)
		require.NoError(t, err)
		_, err = s.Append(ctx, root, m)
		require.ErrorIs(t, err, ErrDuplicate)
		m.From = Party{Kind: PartyWS}
		_, err = s.Append(ctx, root, m)
		require.NoError(t, err)
	})
	t.Run("refuses a message over a limit and stores nothing", func(t *testing.T) {
		s, dir := newStore(t)
		_, err := s.Append(ctx, root, agentMsg("a", "b", KindNote, strings.Repeat("x", 32*1024+1)))
		require.ErrorIs(t, err, ErrTooLarge)
		_, err = os.Stat(logPath(dir))
		assert.ErrorIs(t, err, os.ErrNotExist)
	})
	t.Run("refuses the 31st message of a minute from one sender with retry_after", func(t *testing.T) {
		s, _ := newStore(t)
		for i := range 30 {
			_, err := s.Append(ctx, root, agentMsg("a", "b", KindNote, strconv.Itoa(i)))
			require.NoError(t, err)
		}
		_, err := s.Append(ctx, root, agentMsg("a", "b", KindNote, "31"))
		require.ErrorIs(t, err, ErrRateLimited)
		var rl *RateLimitError
		require.ErrorAs(t, err, &rl)
		// newStore's clock ticks a second per append: the first leaves the minute 30 s after the 31st.
		assert.Equal(t, 30*time.Second, rl.RetryAfter)
	})
	t.Run("refuses a sixth open question", func(t *testing.T) {
		s, _ := newStore(t)
		for range 5 {
			_, err := s.Append(ctx, root, agentMsg("a", "b", KindQuestion, "?"))
			require.NoError(t, err)
		}
		_, err := s.Append(ctx, root, agentMsg("a", "b", KindQuestion, "six"))
		require.ErrorIs(t, err, ErrTooManyOpen)
	})
	t.Run("rejects an unknown kind and a bad root", func(t *testing.T) {
		s, _ := newStore(t)
		_, err := s.Append(ctx, root, agentMsg("a", "b", Kind("shout"), "x"))
		require.Error(t, err)
		for _, bad := range []string{"", "..", "a/b", `a\b`, "."} {
			_, err = s.Append(ctx, bad, agentMsg("a", "b", KindNote, "x"))
			require.Error(t, err, bad)
		}
	})
	t.Run("a log that does not end in a newline gets one first", func(t *testing.T) {
		s, dir := newStore(t)
		require.NoError(t, os.MkdirAll(filepath.Dir(logPath(dir)), 0o700))
		require.NoError(t, os.WriteFile(logPath(dir), []byte(`{"message":{"id":"m-torn","seq":1`), 0o600))
		got, err := s.Append(ctx, root, agentMsg("a", "b", KindNote, "x"))
		require.NoError(t, err)
		assert.Equal(t, int64(1), got.Seq)
		entries, err := s.Query(ctx, root, Query{})
		require.NoError(t, err)
		require.Len(t, entries, 1)
		assert.Equal(t, got.ID, entries[0].ID)
		assert.Len(t, s.Warnings(), 1)
	})
	t.Run("gives up when the lock is held and the context ends", func(t *testing.T) {
		s, dir := newStore(t)
		unlock, err := lockfile.Exclusive(ctx, filepath.Join(dir, root, "mail", "lock"))
		require.NoError(t, err)
		defer unlock()
		cctx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
		defer cancel()
		_, err = s.Append(cctx, root, agentMsg("a", "b", KindNote, "x"))
		require.ErrorIs(t, err, context.DeadlineExceeded)
	})
}

func TestFileStoreReceipt(t *testing.T) {
	ctx := t.Context()
	t.Run("folds written then delivered then read to read", func(t *testing.T) {
		s, _ := newStore(t)
		m, err := s.Append(ctx, root, agentMsg("a", "b", KindNote, "x"))
		require.NoError(t, err)
		es, err := s.Query(ctx, root, Query{ID: m.ID})
		require.NoError(t, err)
		require.Len(t, es, 1)
		assert.Equal(t, StateQueued, es[0].State)
		assert.Equal(t, m.CreatedAt, es[0].StateAt)
		var last time.Time
		for _, st := range []State{StateWritten, StateDelivered, StateRead} {
			last = t0.Add(time.Hour).Add(time.Duration(len(st)) * time.Minute)
			require.NoError(t, s.Receipt(ctx, root, Receipt{ID: m.ID, State: st, At: last, By: "claude-headless"}))
		}
		es, err = s.Query(ctx, root, Query{ID: m.ID})
		require.NoError(t, err)
		assert.Equal(t, StateRead, es[0].State)
		assert.Equal(t, last, es[0].StateAt)
	})
	t.Run("a later receipt wins in log order", func(t *testing.T) {
		s, _ := newStore(t)
		m, _ := s.Append(ctx, root, agentMsg("a", "b", KindNote, "x"))
		require.NoError(t, s.Receipt(ctx, root, Receipt{ID: m.ID, State: StateWritten}))
		require.NoError(t, s.Receipt(ctx, root, Receipt{ID: m.ID, State: StateQueued, Detail: "process stopped"}))
		es, _ := s.Query(ctx, root, Query{ID: m.ID})
		assert.Equal(t, StateQueued, es[0].State)
	})
	t.Run("stamps the time from the clock when At is zero", func(t *testing.T) {
		s, _ := newStore(t)
		m, _ := s.Append(ctx, root, agentMsg("a", "b", KindNote, "x")) // clock tick 1
		require.NoError(t, s.Receipt(ctx, root, Receipt{ID: m.ID, State: StateRead}))
		es, _ := s.Query(ctx, root, Query{ID: m.ID})
		assert.Equal(t, t0.Add(2*time.Second), es[0].StateAt)
	})
	t.Run("an unknown id is ErrNoMessage and writes nothing", func(t *testing.T) {
		s, dir := newStore(t)
		_, err := s.Append(ctx, root, agentMsg("a", "b", KindNote, "x"))
		require.NoError(t, err)
		before, _ := os.ReadFile(logPath(dir))
		err = s.Receipt(ctx, root, Receipt{ID: "m-nope", State: StateRead})
		require.ErrorIs(t, err, ErrNoMessage)
		after, _ := os.ReadFile(logPath(dir))
		assert.Equal(t, before, after)
	})
	t.Run("an unknown state is refused", func(t *testing.T) {
		s, _ := newStore(t)
		m, _ := s.Append(ctx, root, agentMsg("a", "b", KindNote, "x"))
		require.Error(t, s.Receipt(ctx, root, Receipt{ID: m.ID, State: State("lost")}))
	})
	t.Run("an answer marks its question answered, and the state sticks", func(t *testing.T) {
		s, _ := newStore(t)
		q, err := s.Append(ctx, root, agentMsg("a", "b", KindQuestion, "which?"))
		require.NoError(t, err)
		ans := agentMsg("b", "a", KindAnswer, "this one")
		ans.ReplyTo, ans.Thread = q.ID, q.Thread
		a, err := s.Append(ctx, root, ans)
		require.NoError(t, err)
		require.NoError(t, s.Receipt(ctx, root, Receipt{ID: q.ID, State: StateRead}))
		es, err := s.Query(ctx, root, Query{ID: q.ID})
		require.NoError(t, err)
		assert.Equal(t, StateAnswered, es[0].State)
		assert.Equal(t, a.ID, es[0].Answer)
		assert.Equal(t, a.CreatedAt, es[0].StateAt)
	})
	t.Run("a decision marks its approval request answered", func(t *testing.T) {
		s, _ := newStore(t)
		req, _ := s.Append(ctx, root, Message{Kind: KindApprovalRequest, From: Party{Kind: PartyWS}, To: Party{Kind: PartyAgent, Workspace: "p"}})
		dec := agentMsg("p", "c", KindDecision, "")
		dec.ReplyTo = req.ID
		d, err := s.Append(ctx, root, dec)
		require.NoError(t, err)
		es, _ := s.Query(ctx, root, Query{ID: req.ID})
		assert.Equal(t, StateAnswered, es[0].State)
		assert.Equal(t, d.ID, es[0].Answer)
	})
	t.Run("the first answer wins", func(t *testing.T) {
		s, _ := newStore(t)
		q, _ := s.Append(ctx, root, agentMsg("a", "b", KindQuestion, "?"))
		first := agentMsg("b", "a", KindAnswer, "one")
		first.ReplyTo = q.ID
		f, err := s.Append(ctx, root, first)
		require.NoError(t, err)
		second := agentMsg("c", "a", KindAnswer, "two")
		second.ReplyTo = q.ID
		_, err = s.Append(ctx, root, second)
		require.NoError(t, err)
		es, _ := s.Query(ctx, root, Query{ID: q.ID})
		assert.Equal(t, f.ID, es[0].Answer)
		assert.Equal(t, f.CreatedAt, es[0].StateAt)
	})
	t.Run("stores a receipt time in UTC", func(t *testing.T) {
		s, _ := newStore(t)
		m, _ := s.Append(ctx, root, agentMsg("a", "b", KindNote, "x"))
		at := time.Date(2026, 12, 8, 12, 0, 0, 0, time.FixedZone("x", 2*3600))
		require.NoError(t, s.Receipt(ctx, root, Receipt{ID: m.ID, State: StateRead, At: at}))
		es, _ := s.Query(ctx, root, Query{ID: m.ID})
		assert.Equal(t, at.UTC(), es[0].StateAt)
	})
	t.Run("a note with reply_to does not answer anything", func(t *testing.T) {
		s, _ := newStore(t)
		q, _ := s.Append(ctx, root, agentMsg("a", "b", KindQuestion, "?"))
		n := agentMsg("b", "a", KindNote, "thinking")
		n.ReplyTo = q.ID
		_, err := s.Append(ctx, root, n)
		require.NoError(t, err)
		es, _ := s.Query(ctx, root, Query{ID: q.ID})
		assert.Equal(t, StateQueued, es[0].State)
		assert.Empty(t, es[0].Answer)
	})
}

func TestFileStoreQuery(t *testing.T) {
	ctx := t.Context()
	seed := func(t *testing.T) (*FileStore, []Message) {
		t.Helper()
		s, _ := newStore(t)
		var ms []Message
		add := func(m Message) Message {
			t.Helper()
			got, err := s.Append(ctx, root, m)
			require.NoError(t, err)
			ms = append(ms, got)
			return got
		}
		add(agentMsg("a", "b", KindInstruction, "1"))
		add(agentMsg("b", "a", KindQuestion, "2"))
		add(Message{Kind: KindNote, Body: "3", From: Party{Kind: PartyPerson}, To: Party{Kind: PartyAgent, Workspace: "b"}})
		add(Message{Kind: KindResult, Body: "4", From: Party{Kind: PartyWS}, To: Party{Kind: PartyAgent, Workspace: "a"}})
		return s, ms
	}
	bodies := func(es []Entry) []string {
		out := make([]string, 0, len(es))
		for _, e := range es {
			out = append(out, e.Body)
		}
		return out
	}
	t.Run("empty log and missing root give nothing", func(t *testing.T) {
		s, dir := newStore(t)
		es, err := s.Query(ctx, root, Query{})
		require.NoError(t, err)
		assert.Empty(t, es)
		_, err = os.Stat(filepath.Join(dir, root))
		assert.True(t, os.IsNotExist(err), "a read must not create the root's state")
	})
	t.Run("returns everything in seq order", func(t *testing.T) {
		s, _ := seed(t)
		es, err := s.Query(ctx, root, Query{})
		require.NoError(t, err)
		assert.Equal(t, []string{"1", "2", "3", "4"}, bodies(es))
	})
	t.Run("filters", func(t *testing.T) {
		s, ms := seed(t)
		cases := []struct {
			name string
			q    Query
			want []string
		}{
			{"to", Query{To: "a"}, []string{"2", "4"}},
			{"from", Query{From: "a"}, []string{"1"}},
			{"to and from", Query{To: "b", From: "a"}, []string{"1"}},
			{"party person", Query{Party: "person"}, []string{"3"}},
			{"party ws", Query{Party: "ws"}, []string{"4"}},
			{"kinds", Query{Kinds: []Kind{KindQuestion, KindResult}}, []string{"2", "4"}},
			{"thread", Query{Thread: ms[1].Thread}, []string{"2"}},
			{"id", Query{ID: ms[2].ID}, []string{"3"}},
			{"after seq", Query{AfterSeq: 2}, []string{"3", "4"}},
			{"limit", Query{Limit: 2}, []string{"1", "2"}},
			{"limit with after", Query{AfterSeq: 1, Limit: 2}, []string{"2", "3"}},
			{"nothing", Query{To: "zz"}, []string{}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				es, err := s.Query(ctx, root, tc.q)
				require.NoError(t, err)
				assert.Equal(t, tc.want, bodies(es))
			})
		}
	})
	t.Run("filters by state", func(t *testing.T) {
		s, ms := seed(t)
		require.NoError(t, s.Receipt(ctx, root, Receipt{ID: ms[0].ID, State: StateDelivered}))
		require.NoError(t, s.Receipt(ctx, root, Receipt{ID: ms[2].ID, State: StateRead}))
		es, err := s.Query(ctx, root, Query{States: []State{StateDelivered, StateRead}})
		require.NoError(t, err)
		assert.Equal(t, []string{"1", "3"}, bodies(es))
		es, err = s.Query(ctx, root, Query{States: []State{StateQueued}})
		require.NoError(t, err)
		assert.Equal(t, []string{"2", "4"}, bodies(es))
	})
	t.Run("party matches messages to the party as well as from it", func(t *testing.T) {
		s, _ := newStore(t)
		_, err := s.Append(ctx, root, Message{Kind: KindQuestion, Body: "up", From: Party{Kind: PartyAgent, Workspace: "a"}, To: Party{Kind: PartyPerson}})
		require.NoError(t, err)
		_, err = s.Append(ctx, root, Message{Kind: KindNote, Body: "down", From: Party{Kind: PartyPerson}, To: Party{Kind: PartyAgent, Workspace: "a"}})
		require.NoError(t, err)
		_, err = s.Append(ctx, root, agentMsg("a", "b", KindNote, "other"))
		require.NoError(t, err)
		es, err := s.Query(ctx, root, Query{Party: "person"})
		require.NoError(t, err)
		assert.Equal(t, []string{"up", "down"}, bodies(es))
	})
	t.Run("limit defaults to 200 and is capped at 1000", func(t *testing.T) {
		s, dir := newStore(t)
		require.NoError(t, os.MkdirAll(filepath.Dir(logPath(dir)), 0o700))
		var b strings.Builder
		for i := 1; i <= 1100; i++ {
			fmt.Fprintf(&b, `{"message":{"v":1,"id":"m-%04d","seq":%d,"kind":"note","from":{"kind":"person"},"to":{"kind":"agent","workspace":"b"}}}`+"\n", i, i)
		}
		require.NoError(t, os.WriteFile(logPath(dir), []byte(b.String()), 0o600))
		es, err := s.Query(ctx, root, Query{})
		require.NoError(t, err)
		assert.Len(t, es, 200)
		es, err = s.Query(ctx, root, Query{Limit: 5000})
		require.NoError(t, err)
		assert.Len(t, es, 1000)
		assert.Equal(t, int64(1000), es[len(es)-1].Seq)
		es, err = s.Query(ctx, root, Query{Limit: -3})
		require.NoError(t, err)
		assert.Len(t, es, 200)
		got, err := s.Append(ctx, root, agentMsg("a", "b", KindNote, "next"))
		require.NoError(t, err)
		assert.Equal(t, int64(1101), got.Seq)
	})
}

func TestFileStoreWarnings(t *testing.T) {
	ctx := t.Context()
	s, dir := newStore(t)
	require.NoError(t, os.MkdirAll(filepath.Dir(logPath(dir)), 0o700))
	good1 := `{"message":{"v":1,"id":"m-1","seq":1,"kind":"note","from":{"kind":"person"},"to":{"kind":"agent","workspace":"b"}}}`
	good2 := `{"message":{"v":1,"id":"m-2","seq":2,"kind":"note","from":{"kind":"person"},"to":{"kind":"agent","workspace":"b"}}}`
	content := strings.Join([]string{good1, `not json`, `{"neither":true}`, ``, `{"receipt":{"id":"m-1","state":"read","at":"2026-12-08T10:00:00Z"}}`, `{"receipt":{"id":"m-gone","state":"read"}}`, good2}, "\n") + "\n"
	require.NoError(t, os.WriteFile(logPath(dir), []byte(content), 0o600))
	es, err := s.Query(ctx, root, Query{})
	require.NoError(t, err, "a bad line is never fatal")
	require.Len(t, es, 2)
	assert.Equal(t, StateRead, es[0].State)
	assert.Equal(t, StateQueued, es[1].State)
	w := s.Warnings()
	require.Len(t, w, 3, "bad json, unknown line shape, receipt for an unknown message: %v", w)
	assert.Contains(t, w[0], "line 2")
	assert.Contains(t, w[1], "line 3")
	assert.Contains(t, w[2], "line 6")
	assert.Contains(t, w[0], root)
	t.Run("appending still works and returns a copy of the warnings", func(t *testing.T) {
		got, err := s.Append(ctx, root, agentMsg("a", "b", KindNote, "x"))
		require.NoError(t, err)
		assert.Equal(t, int64(3), got.Seq)
		w := s.Warnings()
		w[0] = "mutated"
		assert.NotEqual(t, "mutated", s.Warnings()[0])
	})
}

func TestFileStoreSeqFollowsTheHighest(t *testing.T) {
	s, dir := newStore(t)
	require.NoError(t, os.MkdirAll(filepath.Dir(logPath(dir)), 0o700))
	line := func(id string, seq int) string {
		return fmt.Sprintf(`{"message":{"v":1,"id":%q,"seq":%d,"kind":"note","from":{"kind":"person"},"to":{"kind":"agent","workspace":"b"}}}`+"\n", id, seq)
	}
	require.NoError(t, os.WriteFile(logPath(dir), []byte(line("m-1", 5)+line("m-2", 3)), 0o600))
	got, err := s.Append(t.Context(), root, agentMsg("a", "b", KindNote, "x"))
	require.NoError(t, err)
	assert.Equal(t, int64(6), got.Seq)
}

// TestFileStoreProcesses runs this test binary twice, as separate processes,
// each appending 500 messages to the same log.
func TestFileStoreProcesses(t *testing.T) {
	dir := t.TempDir()
	const per = 500
	script := filepath.Join(t.TempDir(), "append.sh")
	exectest.WriteScript(t, script, "#!/bin/sh\nexec \"$MAIL_TEST_BIN\" -test.run '^TestHelperAppend$' -test.count=1\n")
	var cmds []*exec.Cmd
	var outs []*strings.Builder
	for _, who := range []string{"p1", "p2"} {
		var out strings.Builder
		cmd := exec.CommandContext(t.Context(), script)
		cmd.Env = append(os.Environ(), "MAIL_TEST_BIN="+os.Args[0], "MAIL_HELPER_DIR="+dir, "MAIL_HELPER_WHO="+who, "MAIL_HELPER_N="+strconv.Itoa(per))
		cmd.Stdout, cmd.Stderr = &out, &out
		require.NoError(t, cmd.Start())
		cmds = append(cmds, cmd)
		outs = append(outs, &out)
	}
	for i, cmd := range cmds {
		require.NoError(t, cmd.Wait(), outs[i].String())
	}
	s := NewFileStore(dir, time.Now)
	es, err := s.Query(t.Context(), root, Query{Limit: 1000})
	require.NoError(t, err)
	require.Len(t, es, 2*per)
	ids := map[string]bool{}
	counts := map[string]int{}
	lastSeq := map[string]int64{}
	for i, e := range es {
		assert.Equal(t, int64(i+1), e.Seq, "seqs are gapless")
		ids[e.ID] = true
		counts[e.From.Workspace]++
		assert.Greater(t, e.Seq, lastSeq[e.From.Workspace])
		lastSeq[e.From.Workspace] = e.Seq
	}
	assert.Len(t, ids, 2*per)
	assert.Equal(t, map[string]int{"p1": per, "p2": per}, counts)
	assert.Empty(t, s.Warnings())
	f, err := os.Open(logPath(dir))
	require.NoError(t, err)
	defer func() { _ = f.Close() }()
	lines := 0
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		lines++
	}
	assert.Equal(t, 2*per, lines)
}

// TestHelperAppend is the child of TestFileStoreProcesses, not a test.
func TestHelperAppend(t *testing.T) {
	dir := os.Getenv("MAIL_HELPER_DIR")
	if dir == "" {
		t.Skip("helper for TestFileStoreProcesses")
	}
	n, err := strconv.Atoi(os.Getenv("MAIL_HELPER_N"))
	require.NoError(t, err)
	who := os.Getenv("MAIL_HELPER_WHO")
	// A sender may send 30 a minute and 300 an hour (design §4.7), so the
	// helper spaces its messages 13 s apart: 500 of them fit the hour limit.
	var ticks int64
	s := NewFileStore(dir, func() time.Time {
		ticks++
		return t0.Add(time.Duration(ticks) * 13 * time.Second)
	})
	for i := range n {
		_, err := s.Append(t.Context(), root, agentMsg(who, "x", KindNote, strconv.Itoa(i)))
		require.NoError(t, err)
	}
}

func TestFileStoreReceiptNeverRegresses(t *testing.T) {
	ctx := t.Context()
	state := func(t *testing.T, s *FileStore, id string) State {
		t.Helper()
		es, err := s.Query(ctx, root, Query{ID: id})
		require.NoError(t, err)
		require.Len(t, es, 1)
		return es[0].State
	}
	tests := []struct {
		name   string
		states []State
		want   State
	}{
		{"a late delivered does not undo read", []State{StateRead, StateDelivered}, StateRead},
		{"a late written does not undo delivered", []State{StateDelivered, StateWritten}, StateDelivered},
		{"a late delivered does not undo cancelled", []State{StateCancelled, StateDelivered}, StateCancelled},
		{"a late read does not undo expired", []State{StateExpired, StateRead}, StateExpired},
		{"queued does not undo delivered", []State{StateDelivered, StateQueued}, StateDelivered},
		{"held does not undo read", []State{StateRead, StateHeld}, StateRead},
		{"a resend resets written to queued", []State{StateWritten, StateQueued}, StateQueued},
		{"a hold and its release move both ways", []State{StateHeld, StateQueued, StateHeld}, StateHeld},
		{"delivered advances held", []State{StateHeld, StateDelivered}, StateDelivered},
		{"read advances delivered", []State{StateDelivered, StateRead}, StateRead},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, _ := newStore(t)
			m, err := s.Append(ctx, root, agentMsg("a", "b", KindNote, "x"))
			require.NoError(t, err)
			for _, st := range tt.states {
				require.NoError(t, s.Receipt(ctx, root, Receipt{ID: m.ID, State: st}))
			}
			assert.Equal(t, tt.want, state(t, s, m.ID))
		})
	}
	t.Run("the receipt that does not advance leaves the state time", func(t *testing.T) {
		s, _ := newStore(t)
		m, _ := s.Append(ctx, root, agentMsg("a", "b", KindNote, "x"))
		at := t0.Add(time.Hour)
		require.NoError(t, s.Receipt(ctx, root, Receipt{ID: m.ID, State: StateRead, At: at}))
		require.NoError(t, s.Receipt(ctx, root, Receipt{ID: m.ID, State: StateDelivered, At: at.Add(time.Hour)}))
		es, _ := s.Query(ctx, root, Query{ID: m.ID})
		assert.Equal(t, at, es[0].StateAt)
	})
}

func TestFileStoreAppendKeepsRoomForTheTop(t *testing.T) {
	ctx := t.Context()
	s, dir := newStore(t)
	var b strings.Builder
	for i := range MaxLogMessages / senderShareDiv {
		line, err := json.Marshal(logLine{Message: &Message{
			V: Version, ID: fmt.Sprintf("m-seed-%d", i), Seq: int64(i + 1), Kind: KindNote, Thread: "t",
			From: Party{Kind: PartyAgent, Workspace: "kid"}, To: Party{Kind: PartyAgent, Workspace: root},
			CreatedAt: t0.Add(-48 * time.Hour),
		}})
		require.NoError(t, err)
		b.Write(line)
		b.WriteByte('\n')
	}
	require.NoError(t, os.MkdirAll(filepath.Dir(logPath(dir)), 0o700))
	require.NoError(t, os.WriteFile(logPath(dir), []byte(b.String()), 0o600))
	_, err := s.Append(ctx, root, agentMsg("kid", root, KindNote, "one more"))
	require.ErrorIs(t, err, ErrFull, "a child at its share is refused")
	_, err = s.Append(ctx, root, agentMsg(root, "kid", KindCancel, "stop"))
	require.NoError(t, err, "the root can still cancel")
	_, err = s.Append(ctx, root, Message{Kind: KindInstruction, From: Party{Kind: PartyPerson}, To: Party{Kind: PartyAgent, Workspace: "kid"}, Body: "hi"})
	require.NoError(t, err, "a person can still write")
}
