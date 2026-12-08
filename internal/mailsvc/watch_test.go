package mailsvc

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/mailapi"
)

var person = Identity{Kind: mailapi.KindPerson}

func watchIDs(w mailapi.Watched) []string {
	out := make([]string, 0, len(w.Messages))
	for i := range w.Messages {
		out = append(out, w.Messages[i].ID)
	}
	return out
}

func TestServiceWatch(t *testing.T) {
	t.Run("a person sees the mail to and from any workspace after a seq", func(t *testing.T) {
		f := newFixture(t)
		a := f.note(t, "kid", "parent", "up")
		b := f.note(t, "boss", "kid", "down")
		f.note(t, "kid2", "parent", "elsewhere")
		got, err := f.svc.Watch(t.Context(), person, mailapi.WatchRequest{Workspace: "kid"})
		require.NoError(t, err)
		assert.Equal(t, []string{a, b}, watchIDs(got))
		assert.Equal(t, int64(2), got.NextSeq)
		got, err = f.svc.Watch(t.Context(), person, mailapi.WatchRequest{Workspace: "kid", AfterSeq: 1})
		require.NoError(t, err)
		assert.Equal(t, []string{b}, watchIDs(got))
		got, err = f.svc.Watch(t.Context(), person, mailapi.WatchRequest{Workspace: "other"})
		require.NoError(t, err)
		assert.Empty(t, got.Messages)
		assert.NotNil(t, got.Messages)
		assert.Equal(t, int64(0), got.NextSeq)
	})
	t.Run("watching reads only: no receipt is written", func(t *testing.T) {
		f := newFixture(t)
		f.note(t, "kid", "parent", "up")
		_, err := f.svc.Watch(t.Context(), person, mailapi.WatchRequest{Workspace: "boss"})
		require.NoError(t, err)
		assert.Empty(t, f.store.ReceiptCalls())
	})
	t.Run("an ancestor watches a descendant", func(t *testing.T) {
		f := newFixture(t)
		a := f.note(t, "grand", "parent", "x")
		_ = a
		f.note(t, "kid", "grand", "down")
		got, err := f.svc.Watch(t.Context(), agent("boss"), mailapi.WatchRequest{Workspace: "grand"})
		require.NoError(t, err)
		assert.Len(t, got.Messages, 2)
		got, err = f.svc.Watch(t.Context(), agent("kid"), mailapi.WatchRequest{Workspace: "grand"})
		require.NoError(t, err)
		assert.Len(t, got.Messages, 2)
	})
	t.Run("a child of another workspace, a sibling, the parent, itself and another tree are not in the tree", func(t *testing.T) {
		for _, c := range [][2]string{{"kid", "kid2"}, {"kid", "cousin"}, {"kid", "boss"}, {"kid", "kid"}, {"boss", "other"}, {"kid2", "grand"}, {"grand", "kid"}} {
			f := newFixture(t)
			f.note(t, "boss", "kid", "secret")
			_, err := f.svc.Watch(t.Context(), agent(c[0]), mailapi.WatchRequest{Workspace: c[1]})
			assertCode(t, err, mailapi.CodeNotInTree)
		}
	})
	t.Run("a person watching an unknown workspace, a bound person and a ghost agent are refused", func(t *testing.T) {
		f := newFixture(t)
		_, err := f.svc.Watch(t.Context(), person, mailapi.WatchRequest{Workspace: "ghost"})
		assertCode(t, err, mailapi.CodeWorkspaceNotFound)
		_, err = f.svc.Watch(t.Context(), Identity{Kind: mailapi.KindPerson, Bound: true}, mailapi.WatchRequest{Workspace: "kid"})
		assertCode(t, err, mailapi.CodePersonOnly)
		_, err = f.svc.Watch(t.Context(), agent("ghost"), mailapi.WatchRequest{Workspace: "kid"})
		assertCode(t, err, mailapi.CodeNotInTree)
		_, err = f.svc.Watch(t.Context(), person, mailapi.WatchRequest{})
		assertCode(t, err, mailapi.CodeUsage)
	})
	t.Run("bad numbers are usage errors", func(t *testing.T) {
		for name, r := range map[string]mailapi.WatchRequest{
			"negative after": {Workspace: "kid", AfterSeq: -1},
			"negative wait":  {Workspace: "kid", WaitMS: -1},
			"wait over 30 s": {Workspace: "kid", WaitMS: 30001},
			"negative limit": {Workspace: "kid", Limit: -1},
		} {
			t.Run(name, func(t *testing.T) {
				f := newFixture(t)
				_, err := f.svc.Watch(t.Context(), person, r)
				assertCode(t, err, mailapi.CodeUsage)
			})
		}
	})
	t.Run("limit cuts the list and next_seq continues from the last returned", func(t *testing.T) {
		f := newFixture(t)
		for range 5 {
			f.note(t, "kid", "parent", "n")
		}
		got, err := f.svc.Watch(t.Context(), person, mailapi.WatchRequest{Workspace: "kid", Limit: 2})
		require.NoError(t, err)
		assert.Len(t, got.Messages, 2)
		assert.Equal(t, int64(2), got.NextSeq)
		rest, err := f.svc.Watch(t.Context(), person, mailapi.WatchRequest{Workspace: "kid", AfterSeq: got.NextSeq})
		require.NoError(t, err)
		assert.Len(t, rest.Messages, 3)
	})
	t.Run("exactly limit plus one messages are cut to the limit", func(t *testing.T) {
		f := newFixture(t)
		f.note(t, "kid", "parent", "from 1")
		f.note(t, "boss", "kid", "to 2")
		f.note(t, "kid", "parent", "from 3")
		got, err := f.svc.Watch(t.Context(), person, mailapi.WatchRequest{Workspace: "kid", Limit: 2})
		require.NoError(t, err)
		assert.Len(t, got.Messages, 2)
		assert.Equal(t, int64(2), got.NextSeq)
	})
	t.Run("wait_ms returns within 50 ms of a message to or from the workspace", func(t *testing.T) {
		f := newFixture(t)
		type res struct {
			w  mailapi.Watched
			at time.Time
		}
		done := make(chan res, 1)
		go func() {
			w, err := f.svc.Watch(t.Context(), person, mailapi.WatchRequest{Workspace: "kid", WaitMS: 10000})
			if err != nil {
				t.Error(err)
			}
			done <- res{w, time.Now()}
		}()
		time.Sleep(100 * time.Millisecond)
		f.note(t, "kid2", "parent", "not for kid, must not end the wait")
		time.Sleep(60 * time.Millisecond)
		select {
		case <-done:
			t.Fatal("an unrelated message ended the long-poll")
		default:
		}
		sent := time.Now()
		f.note(t, "kid", "parent", "for kid")
		r := <-done
		assert.Len(t, r.w.Messages, 1)
		assert.Less(t, r.at.Sub(sent), 50*time.Millisecond)
	})
	t.Run("without news the long-poll times out empty and keeps after_seq", func(t *testing.T) {
		f := newFixture(t)
		start := time.Now()
		got, err := f.svc.Watch(t.Context(), person, mailapi.WatchRequest{Workspace: "kid", AfterSeq: 7, WaitMS: 60})
		require.NoError(t, err)
		assert.Empty(t, got.Messages)
		assert.Equal(t, int64(7), got.NextSeq)
		assert.GreaterOrEqual(t, time.Since(start), 55*time.Millisecond)
	})
	t.Run("a cancelled context unblocks a long-poll, and long-polls are capped per identity", func(t *testing.T) {
		f := newFixture(t)
		ctx, cancel := context.WithCancel(t.Context())
		errs := make(chan error, 4)
		for range 4 {
			go func() {
				_, err := f.svc.Watch(ctx, person, mailapi.WatchRequest{Workspace: "kid", WaitMS: 30000})
				errs <- err
			}()
		}
		require.Eventually(t, func() bool { return f.svc.polls.active("person") == 4 }, 2*time.Second, 5*time.Millisecond)
		_, err := f.svc.Watch(ctx, person, mailapi.WatchRequest{Workspace: "kid", WaitMS: 30000})
		assertCode(t, err, mailapi.CodeRateLimited)
		cancel()
		for range 4 {
			select {
			case err := <-errs:
				require.ErrorIs(t, err, context.Canceled)
			case <-time.After(time.Second):
				t.Fatal("a cancelled context did not unblock the watch")
			}
		}
	})
}
