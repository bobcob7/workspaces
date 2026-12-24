package mail

import (
	"bufio"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newSingleStore(t *testing.T, clock func() time.Time) (*FileStore, string) {
	t.Helper()
	dir := t.TempDir()
	return NewFileStore(dir, clock), dir
}

func steppingClock() func() time.Time { return steppingClockBy(time.Second) }

func steppingClockBy(step time.Duration) func() time.Time {
	var n atomic.Int64
	return func() time.Time { return t0.Add(time.Duration(n.Add(1)) * step) }
}

func TestSingleWriterConcurrentAppends(t *testing.T) {
	const writers, each = 64, 50
	// A minute a tick keeps every sender under the rate limit however the
	// writers interleave, even one that runs alone.
	s, dir := newSingleStore(t, steppingClockBy(time.Minute))
	ctx := t.Context()
	var wg sync.WaitGroup
	errs := make(chan error, writers*each)
	for w := range writers {
		wg.Go(func() {
			from := fmt.Sprintf("w%02d", w)
			for i := range each {
				if _, err := s.Append(ctx, root, agentMsg(from, "root-1", KindNote, fmt.Sprintf("%s-%d", from, i))); err != nil {
					errs <- err
				}
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	f, err := os.Open(logPath(dir))
	require.NoError(t, err)
	defer func() { _ = f.Close() }()
	ids := map[string]bool{}
	var seqs []int64
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		var l logLine
		require.NoError(t, json.Unmarshal(sc.Bytes(), &l))
		require.NotNil(t, l.Message)
		ids[l.Message.ID] = true
		seqs = append(seqs, l.Message.Seq)
	}
	require.NoError(t, sc.Err())
	assert.Len(t, ids, writers*each)
	for i, seq := range seqs {
		require.Equal(t, int64(i+1), seq, "seqs are gapless and in file order")
	}
	liveAll := queryAll(t, s)
	require.Len(t, liveAll, writers*each)
	reloaded := NewFileStore(dir, nil)
	assert.Equal(t, liveAll, queryAll(t, reloaded), "a reload gives the same folded view")
}

// queryAll pages through the whole mailbox.
func queryAll(t *testing.T, s *FileStore) []Entry {
	t.Helper()
	var out []Entry
	var after int64
	for {
		page, err := s.Query(t.Context(), root, Query{AfterSeq: after, Limit: maxLimit})
		require.NoError(t, err)
		if len(page) == 0 {
			return out
		}
		out = append(out, page...)
		after = page[len(page)-1].Seq
	}
}

func TestSingleWriterTornLastLine(t *testing.T) {
	seed := func(t *testing.T, tail string) (string, string) {
		t.Helper()
		s, dir := newSingleStore(t, steppingClock())
		_, err := s.Append(t.Context(), root, agentMsg("a", "b", KindNote, "one"))
		require.NoError(t, err)
		f, err := os.OpenFile(logPath(dir), os.O_APPEND|os.O_WRONLY, 0o600)
		require.NoError(t, err)
		_, err = f.WriteString(tail)
		require.NoError(t, err)
		require.NoError(t, f.Close())
		raw, err := os.ReadFile(logPath(dir))
		require.NoError(t, err)
		return dir, strings.TrimSuffix(string(raw), tail)
	}
	for name, tail := range map[string]string{
		"cut mid-JSON":                `{"message":{"id":"m-x","bo`,
		"a complete line, no newline": `{"message":{"id":"m-y"}}`,
		"not JSON, with newline":      "garbage\n",
	} {
		t.Run(name, func(t *testing.T) {
			dir, good := seed(t, tail)
			s := NewFileStore(dir, steppingClock())
			got, err := s.Query(t.Context(), root, Query{})
			require.NoError(t, err)
			require.Len(t, got, 1)
			raw, err := os.ReadFile(logPath(dir))
			require.NoError(t, err)
			assert.Equal(t, good, string(raw), "the torn line is truncated off the file")
			assert.NotEmpty(t, s.Warnings())
			next, err := s.Append(t.Context(), root, agentMsg("a", "b", KindNote, "two"))
			require.NoError(t, err)
			assert.Equal(t, int64(2), next.Seq)
		})
	}
}

func TestSingleWriterQueryReadsNoFile(t *testing.T) {
	s, _ := newSingleStore(t, steppingClock())
	_, err := s.Append(t.Context(), root, agentMsg("a", "b", KindNote, "one"))
	require.NoError(t, err)
	s.readFile = func(string) ([]byte, error) {
		t.Error("the log was read after the view was loaded")
		return nil, errors.New("read")
	}
	got, err := s.Query(t.Context(), root, Query{})
	require.NoError(t, err)
	require.Len(t, got, 1)
	_, err = s.Append(t.Context(), root, agentMsg("a", "b", KindNote, "two"))
	require.NoError(t, err)
	require.NoError(t, s.Receipt(t.Context(), root, Receipt{ID: got[0].ID, State: StateRead}))
	got, err = s.Query(t.Context(), root, Query{})
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, StateRead, got[0].State)
}

func TestSingleWriterQueryDoesNotTouchLoadedLog(t *testing.T) {
	s, dir := newSingleStore(t, steppingClock())
	_, err := s.Append(t.Context(), root, agentMsg("a", "b", KindNote, "one"))
	require.NoError(t, err)
	require.NoError(t, os.Remove(logPath(dir)))
	got, err := s.Query(t.Context(), root, Query{})
	require.NoError(t, err)
	require.Len(t, got, 1, "a loaded view answers without touching the log file")
}

func TestSingleWriterNoLockFile(t *testing.T) {
	s, dir := newSingleStore(t, steppingClock())
	_, err := s.Append(t.Context(), root, agentMsg("a", "b", KindNote, "one"))
	require.NoError(t, err)
	mailDir := filepath.Dir(logPath(dir))
	entries, err := os.ReadDir(mailDir)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	assert.Equal(t, "log.jsonl", entries[0].Name())
}

func TestSingleWriterModes(t *testing.T) {
	s, dir := newSingleStore(t, steppingClock())
	_, err := s.Append(t.Context(), root, agentMsg("a", "b", KindNote, "one"))
	require.NoError(t, err)
	di, err := os.Stat(filepath.Dir(logPath(dir)))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o700), di.Mode().Perm())
	fi, err := os.Stat(logPath(dir))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), fi.Mode().Perm())
}

func TestSingleWriterQueryDoesNotCreate(t *testing.T) {
	s, dir := newSingleStore(t, nil)
	got, err := s.Query(t.Context(), root, Query{})
	require.NoError(t, err)
	assert.Empty(t, got)
	_, err = os.Stat(filepath.Join(dir, root))
	assert.ErrorIs(t, err, os.ErrNotExist)
}

func TestSingleWriterLimitsUnderConcurrency(t *testing.T) {
	const writers = 64
	fixed := func() time.Time { return t0 }
	run := func(t *testing.T, msg func(i int) Message) (stored, limited, dup int) {
		t.Helper()
		s, _ := newSingleStore(t, fixed)
		var ok, rl, du atomic.Int64
		var wg sync.WaitGroup
		for i := range writers {
			wg.Go(func() {
				_, err := s.Append(t.Context(), root, msg(i))
				var rle *RateLimitError
				switch {
				case err == nil:
					ok.Add(1)
				case errors.As(err, &rle):
					rl.Add(1)
				case errors.Is(err, ErrDuplicate):
					du.Add(1)
				default:
					t.Errorf("unexpected error: %v", err)
				}
			})
		}
		wg.Wait()
		return int(ok.Load()), int(rl.Load()), int(du.Load())
	}
	t.Run("the rate limit stops at exactly 30 a minute", func(t *testing.T) {
		stored, limited, _ := run(t, func(i int) Message {
			return agentMsg("a", "b", KindNote, strconv.Itoa(i))
		})
		assert.Equal(t, RateLimitPerMinute, stored)
		assert.Equal(t, writers-RateLimitPerMinute, limited)
	})
	t.Run("one idempotency key stores once", func(t *testing.T) {
		stored, _, dup := run(t, func(int) Message {
			m := agentMsg("a", "b", KindNote, "same")
			m.IdempotencyKey = "k1"
			return m
		})
		assert.Equal(t, 1, stored)
		assert.Equal(t, writers-1, dup)
	})
}
