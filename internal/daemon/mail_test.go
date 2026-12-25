package daemon

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
	"github.com/bobcob7/workspaces/internal/mailsvc"
	"github.com/bobcob7/workspaces/internal/peerid"
)

// startMailDaemon starts a daemon serving svc on a private socket.
func startMailDaemon(t *testing.T, svc MailService, opts ...ServeOption) Paths {
	t.Helper()
	p := testPaths(t)
	startDaemon(t, p, daemonRun{origin: OriginManaged, sup: NopSupervisor{}, opts: fastOptions(), mail: svc, serve: opts})
	return p
}

// postRaw posts body to path on p's socket and returns the status and the body.
//
//nolint:gocritic // hugeParam: Paths is passed by value, as the daemon API takes it.
func postRaw(t *testing.T, p Paths, path string, body []byte) (int, []byte) {
	t.Helper()
	client := &http.Client{Transport: &http.Transport{DialContext: dialSocket(p.Socket)}}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://ws-daemon"+path, bytes.NewReader(body))
	require.NoError(t, err)
	resp, err := client.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	out, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp.StatusCode, out
}

func mailErrorCode(t *testing.T, body []byte) string {
	t.Helper()
	var env errorEnvelope
	require.NoError(t, json.Unmarshal(body, &env), string(body))
	return env.Error.Code
}

// awaitSignal fails the test if ch isn't closed within a few seconds.
func awaitSignal(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(3 * time.Second):
		t.Fatal("the service was never called")
	}
}

var kidCaller = mailapi.Caller{Kind: mailapi.KindAgent, Workspace: "kid"}

func TestMailRoutes(t *testing.T) {
	t.Parallel()
	t.Run("each route round trips the request and the answer", func(t *testing.T) {
		t.Parallel()
		sent := mailapi.Sent{ID: "m-1", Seq: 7, Thread: "m-1", Kind: mail.KindNote, State: mail.StateQueued}
		var seen []mailsvc.Identity
		var mu sync.Mutex
		note := func(id mailsvc.Identity) { mu.Lock(); seen = append(seen, id); mu.Unlock() }
		svc := &MailServiceMock{
			SendFunc: func(_ context.Context, id mailsvc.Identity, r mailapi.SendRequest) (mailapi.Sent, error) {
				note(id)
				assert.Equal(t, "parent", r.To)
				assert.Equal(t, "hello", r.Body)
				assert.Equal(t, "k-1", r.IdempotencyKey)
				assert.JSONEq(t, `{"a":1}`, string(r.Data))
				return sent, nil
			},
			AskFunc: func(_ context.Context, id mailsvc.Identity, r mailapi.AskRequest) (mailapi.Sent, error) {
				note(id)
				assert.Equal(t, []string{"v1", "v2"}, r.Options)
				return mailapi.Sent{ID: "m-2", Kind: mail.KindQuestion}, nil
			},
			ReplyFunc: func(_ context.Context, id mailsvc.Identity, r mailapi.ReplyRequest) (mailapi.Sent, error) {
				note(id)
				require.NotNil(t, r.Allow)
				assert.True(t, *r.Allow)
				return mailapi.Sent{ID: "m-3", Duplicate: true}, nil
			},
			CancelFunc: func(_ context.Context, id mailsvc.Identity, r mailapi.CancelRequest) (mailapi.Sent, error) {
				note(id)
				assert.Equal(t, "grand", r.To)
				return mailapi.Sent{ID: "m-4", Kind: mail.KindCancel}, nil
			},
			InboxFunc: func(_ context.Context, id mailsvc.Identity, r mailapi.InboxRequest) (mailapi.Inbox, error) {
				note(id)
				assert.True(t, r.MarkRead)
				assert.False(t, r.CountOnly)
				return mailapi.Inbox{Messages: []mailapi.Entry{{ID: "m-5"}}, NextSeq: 9}, nil
			},
			CountFunc: func(_ context.Context, id mailsvc.Identity, _ mailapi.InboxRequest) (mailapi.Counts, error) {
				note(id)
				return mailapi.Counts{Unread: 2, Questions: 1}, nil
			},
			WaitFunc: func(_ context.Context, id mailsvc.Identity, r mailapi.WaitRequest) (mailapi.Waited, error) {
				note(id)
				assert.Equal(t, int64(500), r.WaitMS)
				return mailapi.Waited{TimedOut: true}, nil
			},
			ReceiptFunc: func(_ context.Context, id mailsvc.Identity, r mailapi.ReceiptRequest) (int, error) {
				note(id)
				assert.Equal(t, []string{"m-1", "m-2"}, r.IDs)
				return 2, nil
			},
			WatchFunc: func(_ context.Context, id mailsvc.Identity, r mailapi.WatchRequest) (mailapi.Watched, error) {
				note(id)
				assert.Equal(t, int64(40), r.AfterSeq)
				return mailapi.Watched{NextSeq: 44}, nil
			},
			AppendRemoteFunc: func(_ context.Context, id mailsvc.Identity, r mailapi.RemoteRequest) (mailapi.RemoteResult, error) {
				note(id)
				assert.True(t, r.Up)
				assert.JSONEq(t, `{"id":"m-9"}`, string(r.Message))
				return mailapi.RemoteResult{ID: "m-9", Duplicate: true}, nil
			},
		}
		c := Dial(startMailDaemon(t, svc))
		ctx := t.Context()
		got, err := c.MailSend(ctx, mailapi.SendRequest{Caller: kidCaller, To: "parent", Body: "hello", IdempotencyKey: "k-1", Data: jsontext.Value(`{"a":1}`)})
		require.NoError(t, err)
		assert.Equal(t, sent, got)
		ask, err := c.MailAsk(ctx, mailapi.AskRequest{Caller: kidCaller, To: "parent", Body: "v1?", Options: []string{"v1", "v2"}})
		require.NoError(t, err)
		assert.Equal(t, "m-2", ask.ID)
		yes := true
		rep, err := c.MailReply(ctx, mailapi.ReplyRequest{Caller: kidCaller, ID: "m-1", Allow: &yes})
		require.NoError(t, err)
		assert.True(t, rep.Duplicate)
		can, err := c.MailCancel(ctx, mailapi.CancelRequest{Caller: kidCaller, To: "grand"})
		require.NoError(t, err)
		assert.Equal(t, mail.KindCancel, can.Kind)
		inbox, err := c.MailInbox(ctx, mailapi.InboxRequest{Caller: kidCaller, MarkRead: true, CountOnly: true})
		require.NoError(t, err)
		assert.Equal(t, int64(9), inbox.NextSeq)
		require.Len(t, inbox.Messages, 1)
		counts, err := c.MailCount(ctx, mailapi.InboxRequest{Caller: kidCaller})
		require.NoError(t, err)
		assert.Equal(t, mailapi.Counts{Unread: 2, Questions: 1}, counts)
		waited, err := c.MailWait(ctx, mailapi.WaitRequest{Caller: kidCaller, ID: "m-2", WaitMS: 500})
		require.NoError(t, err)
		assert.True(t, waited.TimedOut)
		n, err := c.MailReceipt(ctx, mailapi.ReceiptRequest{Caller: kidCaller, IDs: []string{"m-1", "m-2"}, State: "read"})
		require.NoError(t, err)
		assert.Equal(t, 2, n)
		watched, err := c.MailWatch(ctx, mailapi.WatchRequest{Caller: mailapi.Caller{Kind: mailapi.KindPerson}, Workspace: "kid", AfterSeq: 40})
		require.NoError(t, err)
		assert.Equal(t, int64(44), watched.NextSeq)
		remote, err := c.MailRemote(ctx, mailapi.RemoteRequest{Up: true, Message: jsontext.Value(`{"id":"m-9"}`)})
		require.NoError(t, err)
		assert.Equal(t, mailapi.RemoteResult{ID: "m-9", Duplicate: true}, remote)
		// The caller the service saw is the claim, unbound; remote has none.
		require.Len(t, seen, 10)
		for _, id := range seen[:8] {
			assert.False(t, id.Bound)
		}
		assert.Equal(t, mailsvc.Identity{Kind: "agent", Workspace: "kid"}, seen[0])
		assert.Equal(t, mailsvc.Identity{Kind: "person"}, seen[8])
		assert.Equal(t, mailsvc.Identity{}, seen[9])
	})
	t.Run("a refusal of the service keeps its code, status and details; other failures are internal and say nothing of the cause", func(t *testing.T) {
		t.Parallel()
		svc := &MailServiceMock{SendFunc: func(_ context.Context, _ mailsvc.Identity, r mailapi.SendRequest) (mailapi.Sent, error) {
			switch r.Body {
			case "limit":
				e := mailapi.Errorf(mailapi.CodeRateLimited, "slow down")
				e.Details = map[string]any{"retry_after_s": 12}
				return mailapi.Sent{}, e
			case "tree":
				return mailapi.Sent{}, fmt.Errorf("wrapped: %w", mailapi.Errorf(mailapi.CodeNotInTree, "not yours"))
			}
			return mailapi.Sent{}, errors.New("open /secret/path: disk on fire")
		}}
		p := startMailDaemon(t, svc)
		for _, tc := range []struct {
			body   string
			status int
			code   string
		}{
			{"limit", http.StatusTooManyRequests, "rate_limited"},
			{"tree", http.StatusForbidden, "not_in_tree"},
			{"boom", http.StatusInternalServerError, "internal"},
		} {
			data, err := json.Marshal(mailapi.SendRequest{Caller: kidCaller, To: "parent", Body: tc.body})
			require.NoError(t, err)
			status, out := postRaw(t, p, "/v1/mail/send", data)
			assert.Equal(t, tc.status, status, tc.body)
			assert.Equal(t, tc.code, mailErrorCode(t, out), tc.body)
			assert.NotContains(t, string(out), "secret", tc.body)
		}
		_, err := Dial(p).MailSend(t.Context(), mailapi.SendRequest{Caller: kidCaller, To: "parent", Body: "limit"})
		remote, ok := errors.AsType[*RemoteError](err)
		require.True(t, ok)
		assert.Equal(t, "rate_limited", remote.Code)
		assert.InDelta(t, 12, remote.Details["retry_after_s"], 0)
	})
	t.Run("a body over the bound is 413 message_too_large: 128 KiB for a message, 16 KiB for the others", func(t *testing.T) {
		t.Parallel()
		p := startMailDaemon(t, &MailServiceMock{})
		big := func(n int) []byte {
			return []byte(`{"caller":{"kind":"agent","workspace":"kid"},"to":"parent","body":"` + strings.Repeat("x", n) + `"}`)
		}
		for _, op := range []string{"send", "ask", "reply", "remote"} {
			status, out := postRaw(t, p, "/v1/mail/"+op, big(129<<10))
			assert.Equal(t, http.StatusRequestEntityTooLarge, status, op)
			assert.Equal(t, "message_too_large", mailErrorCode(t, out), op)
		}
		for _, op := range []string{"cancel", "inbox", "wait", "receipt", "watch"} {
			status, out := postRaw(t, p, "/v1/mail/"+op, big(17<<10))
			assert.Equal(t, http.StatusRequestEntityTooLarge, status, op)
			assert.Equal(t, "message_too_large", mailErrorCode(t, out), op)
		}
	})
	t.Run("a message route takes a body just under 128 KiB, a small route refuses one over 16 KiB", func(t *testing.T) {
		t.Parallel()
		svc := &MailServiceMock{SendFunc: func(context.Context, mailsvc.Identity, mailapi.SendRequest) (mailapi.Sent, error) {
			return mailapi.Sent{ID: "m-1"}, nil
		}}
		p := startMailDaemon(t, svc)
		body := []byte(`{"caller":{"kind":"agent","workspace":"kid"},"to":"parent","body":"` + strings.Repeat("x", 120<<10) + `"}`)
		status, _ := postRaw(t, p, "/v1/mail/send", body)
		assert.Equal(t, http.StatusOK, status)
	})
	t.Run("an unknown member, a from, a root or trailing data is 400 usage and the service is not called", func(t *testing.T) {
		t.Parallel()
		svc := &MailServiceMock{}
		p := startMailDaemon(t, svc)
		for _, body := range []string{
			`{"caller":{"kind":"agent","workspace":"kid"},"from":"boss","to":"parent","body":"x"}`,
			`{"caller":{"kind":"agent","workspace":"kid"},"to":"parent","body":"x","root":"boss"}`,
			`{"caller":{"kind":"agent","workspace":"kid"},"to":"parent","body":"x"} {}`,
			`{"caller":{"kind":"agent","workspace":"kid"},"to":"parent","body":`,
			`[]`,
		} {
			status, out := postRaw(t, p, "/v1/mail/send", []byte(body))
			assert.Equal(t, http.StatusBadRequest, status, body)
			assert.Equal(t, "usage", mailErrorCode(t, out), body)
		}
		status, out := postRaw(t, p, "/v1/mail/inbox", []byte(`{"caller":{"kind":"agent","workspace":"kid"},"root":"boss","mark_read":false}`))
		assert.Equal(t, http.StatusBadRequest, status)
		assert.Equal(t, "usage", mailErrorCode(t, out))
		assert.Empty(t, svc.SendCalls())
		assert.Empty(t, svc.InboxCalls())
	})
	t.Run("an unknown operation is 404", func(t *testing.T) {
		t.Parallel()
		p := startMailDaemon(t, &MailServiceMock{})
		status, _ := postRaw(t, p, "/v1/mail/bogus", []byte(`{}`))
		assert.Equal(t, http.StatusNotFound, status)
	})
	t.Run("a daemon without a mail service answers 501", func(t *testing.T) {
		t.Parallel()
		p := startMailDaemon(t, nil)
		status, out := postRaw(t, p, "/v1/mail/send", []byte(`{"caller":{"kind":"person"},"to":"kid","body":"x"}`))
		assert.Equal(t, http.StatusNotImplemented, status)
		assert.Equal(t, "unavailable", mailErrorCode(t, out))
	})
	t.Run("the resolved identity, not the claim, reaches the service; a failing resolver refuses the request", func(t *testing.T) {
		t.Parallel()
		var got mailsvc.Identity
		svc := &MailServiceMock{SendFunc: func(_ context.Context, id mailsvc.Identity, _ mailapi.SendRequest) (mailapi.Sent, error) {
			got = id
			return mailapi.Sent{}, nil
		}}
		resolve := func(_ *http.Request, claim mailapi.Caller) (mailsvc.Identity, error) {
			if claim.Workspace == "forged" {
				return mailsvc.Identity{}, mailapi.Errorf(mailapi.CodeCallerMismatch, "not you")
			}
			return mailsvc.Identity{Kind: claim.Kind, Workspace: "bound-ws", Bound: true}, nil
		}
		c := Dial(startMailDaemon(t, svc, WithMailIdentity(resolve)))
		_, err := c.MailSend(t.Context(), mailapi.SendRequest{Caller: kidCaller, To: "parent", Body: "x"})
		require.NoError(t, err)
		assert.Equal(t, mailsvc.Identity{Kind: "agent", Workspace: "bound-ws", Bound: true}, got)
		_, err = c.MailSend(t.Context(), mailapi.SendRequest{Caller: mailapi.Caller{Kind: "agent", Workspace: "forged"}, To: "parent", Body: "x"})
		remote, ok := errors.AsType[*RemoteError](err)
		require.True(t, ok)
		assert.Equal(t, "caller_mismatch", remote.Code)
		assert.Len(t, svc.SendCalls(), 1)
	})
	t.Run("the client returns ErrNotRunning when nothing listens", func(t *testing.T) {
		t.Parallel()
		c := Dial(testPaths(t))
		_, err := c.MailSend(t.Context(), mailapi.SendRequest{Caller: kidCaller, To: "parent", Body: "x"})
		require.ErrorIs(t, err, ErrNotRunning)
		_, err = c.MailInbox(t.Context(), mailapi.InboxRequest{Caller: kidCaller})
		require.ErrorIs(t, err, ErrNotRunning)
	})
}

func TestMailLongPoll(t *testing.T) {
	t.Parallel()
	t.Run("a transient daemon does not exit idle under a blocked request", func(t *testing.T) {
		t.Parallel()
		release := make(chan struct{})
		started := make(chan struct{})
		svc := &MailServiceMock{WaitFunc: func(ctx context.Context, _ mailsvc.Identity, _ mailapi.WaitRequest) (mailapi.Waited, error) {
			close(started)
			select {
			case <-release:
			case <-ctx.Done():
			}
			return mailapi.Waited{TimedOut: true}, nil
		}}
		p := testPaths(t)
		done := startDaemon(t, p, daemonRun{origin: OriginTransient, sup: NopSupervisor{}, opts: dialIdleOptions(), mail: svc})
		result := make(chan error, 1)
		go func() {
			_, err := Dial(p).MailWait(t.Context(), mailapi.WaitRequest{Caller: kidCaller, ID: "m-1", WaitMS: 5000})
			result <- err
		}()
		awaitSignal(t, started)
		select {
		case err := <-done:
			t.Fatalf("the daemon exited under a blocked request: %v", err)
		case <-time.After(dialIdleOptions().idle * 3 / 2): // past the idle limit
		}
		close(release)
		require.NoError(t, <-result)
		require.NoError(t, awaitExit(t, done))
	})
	t.Run("a shutdown ends a blocked request", func(t *testing.T) {
		t.Parallel()
		started := make(chan struct{})
		svc := &MailServiceMock{InboxFunc: func(ctx context.Context, _ mailsvc.Identity, _ mailapi.InboxRequest) (mailapi.Inbox, error) {
			close(started)
			<-ctx.Done()
			return mailapi.Inbox{}, fmt.Errorf("waiting: %w", ctx.Err())
		}}
		p := startMailDaemon(t, svc)
		c := Dial(p)
		result := make(chan error, 1)
		go func() {
			_, err := c.MailInbox(t.Context(), mailapi.InboxRequest{Caller: kidCaller, WaitMS: 60000})
			result <- err
		}()
		awaitSignal(t, started)
		_, err := c.Shutdown(t.Context(), false)
		require.NoError(t, err)
		select {
		case err := <-result:
			require.Error(t, err)
		case <-time.After(3 * time.Second):
			t.Fatal("the blocked request outlived the shutdown")
		}
	})
}

// fakeTree is a two-level tree: boss > k1..k8 for the concurrency test, and
// boss > kid for the rest.
type fakeTree struct{ kids map[string]bool }

func (f fakeTree) Root(id string) (string, bool) {
	if id == "boss" || f.kids[id] {
		return "boss", true
	}
	return "", false
}

func (f fakeTree) Relation(from, to string) (string, bool) {
	switch {
	case f.kids[from] && to == "boss":
		return "parent", true
	case from == "boss" && f.kids[to]:
		return "child", true
	}
	return "", false
}

func (f fakeTree) Ancestors(id string) []string {
	if f.kids[id] {
		return []string{"boss"}
	}
	return nil
}
func (f fakeTree) Snapshot() (mailsvc.TreeView, error)         { return f, nil }
func (fakeTree) Roots() []string                               { return nil }
func (fakeTree) LoopRun(string) bool                           { return false }
func (fakeTree) Describe(string) (mailsvc.WorkspaceInfo, bool) { return mailsvc.WorkspaceInfo{}, false }
func (fakeTree) Environment(string) string                     { return "" }
func (fakeTree) Granter(string) (string, string, bool)         { return "", "", false }

type nopNotifier struct{}

func (nopNotifier) Notify(string) {}

// realMail is a mailsvc.Service over a single-writer FileStore in a temp dir.
func realMail(t *testing.T, kids ...string) (svc *mailsvc.Service, stateDir string) {
	t.Helper()
	stateDir = t.TempDir()
	var tick atomic.Int64
	clock := func() time.Time {
		// Every reading is three seconds after the last, so no sender nears a rate limit.
		return time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC).Add(time.Duration(tick.Add(1)) * 3 * time.Second)
	}
	store := mail.NewFileStore(stateDir, clock)
	tree := fakeTree{kids: map[string]bool{}}
	for _, k := range kids {
		tree.kids[k] = true
	}
	return mailsvc.New(store, tree, nopNotifier{}, clock), stateDir
}

func TestMailThroughTheSocket(t *testing.T) {
	t.Parallel()
	t.Run("8 clients sending 100 messages each store 800 messages with distinct seqs and a valid log", func(t *testing.T) {
		t.Parallel()
		kids := []string{"k1", "k2", "k3", "k4", "k5", "k6", "k7", "k8"}
		svc, stateDir := realMail(t, kids...)
		p := startMailDaemon(t, svc)
		var wg sync.WaitGroup
		var mu sync.Mutex
		seqs := map[int64]bool{}
		ids := map[string]bool{}
		errs := make(chan error, 800)
		for _, k := range kids {
			wg.Go(func() {
				c := Dial(p)
				for i := range 100 {
					sent, err := c.MailSend(t.Context(), mailapi.SendRequest{
						Caller: mailapi.Caller{Kind: mailapi.KindAgent, Workspace: k}, To: "parent", Kind: "note", Body: fmt.Sprintf("%s-%d", k, i),
					})
					if err != nil {
						errs <- err
						return
					}
					mu.Lock()
					seqs[sent.Seq] = true
					ids[sent.ID] = true
					mu.Unlock()
				}
			})
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			require.NoError(t, err)
		}
		assert.Len(t, seqs, 800)
		assert.Len(t, ids, 800)
		for seq := int64(1); seq <= 800; seq++ {
			assert.True(t, seqs[seq], "seq %d is missing", seq)
		}
		// The log has 800 well-formed lines and a fresh store reads them all.
		logPath := filepath.Join(stateDir, "boss", "mail", "log.jsonl")
		data, err := os.ReadFile(logPath)
		require.NoError(t, err)
		lines := bytes.Split(bytes.TrimRight(data, "\n"), []byte("\n"))
		require.Len(t, lines, 800)
		for _, line := range lines {
			require.NoError(t, json.Unmarshal(line, new(map[string]any)), string(line))
		}
		entries, err := mail.NewFileStore(stateDir, nil).Query(t.Context(), "boss", mail.Query{Limit: 1000})
		require.NoError(t, err)
		assert.Len(t, entries, 800)
	})
	t.Run("a blocked wait returns when the answer is stored through another connection", func(t *testing.T) {
		t.Parallel()
		svc, _ := realMail(t, "kid")
		p := startMailDaemon(t, svc)
		kid := mailapi.Caller{Kind: mailapi.KindAgent, Workspace: "kid"}
		boss := mailapi.Caller{Kind: mailapi.KindAgent, Workspace: "boss"}
		asked, err := Dial(p).MailAsk(t.Context(), mailapi.AskRequest{Caller: kid, To: "parent", Body: "v1 or v2?"})
		require.NoError(t, err)
		type result struct {
			w   mailapi.Waited
			err error
		}
		got := make(chan result, 1)
		go func() {
			w, waitErr := Dial(p).MailWait(t.Context(), mailapi.WaitRequest{Caller: kid, ID: asked.ID, WaitMS: 60000})
			got <- result{w, waitErr}
		}()
		select {
		case r := <-got:
			t.Fatalf("the wait returned before the answer: %+v", r)
		case <-time.After(200 * time.Millisecond):
		}
		_, err = Dial(p).MailReply(t.Context(), mailapi.ReplyRequest{Caller: boss, ID: asked.ID, Body: "v2"})
		require.NoError(t, err)
		select {
		case r := <-got:
			require.NoError(t, r.err)
			assert.False(t, r.w.TimedOut)
			require.NotNil(t, r.w.Entry)
			assert.Equal(t, "v2", r.w.Entry.Body)
		case <-time.After(2 * time.Second):
			t.Fatal("the wait did not return after the answer")
		}
	})
	t.Run("a request naming a from is refused and nothing is stored", func(t *testing.T) {
		t.Parallel()
		svc, stateDir := realMail(t, "kid")
		p := startMailDaemon(t, svc)
		status, out := postRaw(t, p, "/v1/mail/send", []byte(`{"caller":{"kind":"agent","workspace":"kid"},"from":"boss","to":"parent","body":"x"}`))
		assert.Equal(t, http.StatusBadRequest, status)
		assert.Equal(t, "usage", mailErrorCode(t, out))
		_, err := os.Stat(filepath.Join(stateDir, "boss", "mail", "log.jsonl"))
		assert.ErrorIs(t, err, os.ErrNotExist, "a log was written")
	})
	t.Run("a sibling outside the tree is refused through the socket", func(t *testing.T) {
		t.Parallel()
		svc, _ := realMail(t, "kid")
		c := Dial(startMailDaemon(t, svc))
		_, err := c.MailSend(t.Context(), mailapi.SendRequest{Caller: kidCaller, To: "stranger", Body: "x"})
		remote, ok := errors.AsType[*RemoteError](err)
		require.True(t, ok)
		assert.True(t, slices.Contains([]string{"not_in_tree", "workspace_not_found"}, remote.Code), remote.Code)
	})
}

func TestMailReportAndAllowRoutes(t *testing.T) {
	t.Parallel()
	blocked := mailapi.Blocked{Tool: "Bash", Command: strings.Repeat("\x01", 40<<10), ToolUseID: "toolu_1"}
	svc := &MailServiceMock{
		ReportFunc: func(_ context.Context, id mailsvc.Identity, r mailapi.ReportRequest) (mailapi.Sent, error) {
			assert.Equal(t, mailsvc.Identity{Kind: "agent", Workspace: "kid"}, id)
			assert.Equal(t, &blocked, r.Blocked)
			return mailapi.Sent{ID: "m-1"}, nil
		},
		AllowFunc: func(_ context.Context, id mailsvc.Identity, r mailapi.AllowRequest) (mailapi.Sent, error) {
			assert.Equal(t, mailsvc.Identity{Kind: "person"}, id)
			assert.Equal(t, "m-1", r.ID)
			assert.Equal(t, "abc", r.SHA256)
			return mailapi.Sent{ID: "m-1", Duplicate: true}, nil
		},
	}
	c := Dial(startMailDaemon(t, svc))
	sent, err := c.MailReport(t.Context(), mailapi.ReportRequest{Caller: kidCaller, Type: mailapi.ItemBlockedAction, Blocked: &blocked})
	require.NoError(t, err)
	assert.Equal(t, "m-1", sent.ID)
	sent, err = c.MailAllow(t.Context(), mailapi.AllowRequest{Caller: mailapi.Caller{Kind: mailapi.KindPerson}, ID: "m-1", SHA256: "abc"})
	require.NoError(t, err)
	assert.True(t, sent.Duplicate)
}

func TestMailFeedRoutes(t *testing.T) {
	t.Parallel()
	person := mailapi.Caller{Kind: mailapi.KindPerson}
	t.Run("feed, item and withdraw round-trip the request and the answer", func(t *testing.T) {
		t.Parallel()
		feed := mailapi.Feed{Version: "5f2c", Items: []mailapi.FeedItem{{ID: "m-1", Type: mailapi.ItemQuestion, Open: true, Options: []string{"Yes", "Wait"}}}, Warnings: []string{}}
		item := mailapi.FeedItem{ID: "m-1", Body: "the whole body", Options: []string{}}
		svc := &MailServiceMock{
			FeedFunc: func(_ context.Context, id mailsvc.Identity, r mailapi.FeedRequest) (mailapi.Feed, error) {
				assert.Equal(t, mailsvc.Identity{Kind: "person"}, id)
				assert.Equal(t, "old", r.Version)
				assert.Equal(t, int64(25000), r.WaitMS)
				return feed, nil
			},
			ItemFunc: func(_ context.Context, id mailsvc.Identity, r mailapi.ItemRequest) (mailapi.FeedItem, error) {
				assert.Equal(t, mailsvc.Identity{Kind: "person"}, id)
				assert.Equal(t, "m-1", r.ID)
				return item, nil
			},
			WithdrawFunc: func(_ context.Context, id mailsvc.Identity, r mailapi.WithdrawRequest) (mailapi.Sent, error) {
				assert.Equal(t, mailsvc.Identity{Kind: "agent", Workspace: "kid"}, id)
				assert.Equal(t, "m-2", r.ID)
				return mailapi.Sent{ID: "m-3", Kind: mail.KindCancel}, nil
			},
		}
		c := Dial(startMailDaemon(t, svc))
		got, err := c.MailFeed(t.Context(), mailapi.FeedRequest{Caller: person, Version: "old", WaitMS: 25000})
		require.NoError(t, err)
		assert.Equal(t, feed, got)
		gotItem, err := c.MailItem(t.Context(), mailapi.ItemRequest{Caller: person, ID: "m-1"})
		require.NoError(t, err)
		assert.Equal(t, item, gotItem)
		withdrawn, err := c.MailWithdraw(t.Context(), mailapi.WithdrawRequest{Caller: kidCaller, ID: "m-2"})
		require.NoError(t, err)
		assert.Equal(t, mailapi.Sent{ID: "m-3", Kind: mail.KindCancel}, withdrawn)
	})
	t.Run("an unknown member is 400 usage and the service is not called", func(t *testing.T) {
		t.Parallel()
		svc := &MailServiceMock{}
		p := startMailDaemon(t, svc)
		for _, path := range []string{"feed", "item", "withdraw"} {
			status, out := postRaw(t, p, "/v1/mail/"+path, []byte(`{"caller":{"kind":"person"},"id":"m-1","from":"boss"}`))
			assert.Equal(t, http.StatusBadRequest, status, path)
			assert.Equal(t, "usage", mailErrorCode(t, out), path)
		}
		assert.Empty(t, svc.FeedCalls())
		assert.Empty(t, svc.ItemCalls())
		assert.Empty(t, svc.WithdrawCalls())
	})
	t.Run("a body over 16 KiB is 413 message_too_large", func(t *testing.T) {
		t.Parallel()
		p := startMailDaemon(t, &MailServiceMock{})
		for _, path := range []string{"feed", "item", "withdraw"} {
			status, out := postRaw(t, p, "/v1/mail/"+path, []byte(`{"caller":{"kind":"person"},"id":"`+strings.Repeat("x", 17<<10)+`"}`))
			assert.Equal(t, http.StatusRequestEntityTooLarge, status, path)
			assert.Equal(t, "message_too_large", mailErrorCode(t, out), path)
		}
	})
	t.Run("an agent may withdraw its own question; the feed and an item are person_only for it", func(t *testing.T) {
		t.Parallel()
		refused := func(context.Context, mailsvc.Identity, mailapi.FeedRequest) (mailapi.Feed, error) {
			return mailapi.Feed{}, mailapi.Errorf(mailapi.CodePersonOnly, "only a person may read the feed")
		}
		svc := &MailServiceMock{
			FeedFunc: refused,
			ItemFunc: func(context.Context, mailsvc.Identity, mailapi.ItemRequest) (mailapi.FeedItem, error) {
				return mailapi.FeedItem{}, mailapi.Errorf(mailapi.CodePersonOnly, "only a person may read the feed")
			},
			WithdrawFunc: func(_ context.Context, _ mailsvc.Identity, r mailapi.WithdrawRequest) (mailapi.Sent, error) {
				return mailapi.Sent{ID: r.ID}, nil
			},
		}
		p := startMailDaemon(t, svc)
		status, out := postRaw(t, p, "/v1/mail/feed", []byte(`{"caller":{"kind":"agent","workspace":"kid"}}`))
		assert.Equal(t, mailapi.Status(mailapi.CodePersonOnly), status)
		assert.Equal(t, mailapi.CodePersonOnly, mailErrorCode(t, out))
		status, out = postRaw(t, p, "/v1/mail/item", []byte(`{"caller":{"kind":"agent","workspace":"kid"},"id":"m-1"}`))
		assert.Equal(t, mailapi.Status(mailapi.CodePersonOnly), status)
		assert.Equal(t, mailapi.CodePersonOnly, mailErrorCode(t, out))
		require.Len(t, svc.FeedCalls(), 1)
		assert.Equal(t, mailsvc.Identity{Kind: "agent", Workspace: "kid"}, svc.FeedCalls()[0].C)
		withdrawn, err := Dial(p).MailWithdraw(t.Context(), mailapi.WithdrawRequest{Caller: kidCaller, ID: "m-9"})
		require.NoError(t, err)
		assert.Equal(t, mailapi.Sent{ID: "m-9"}, withdrawn)
		require.Len(t, svc.WithdrawCalls(), 1)
		assert.Equal(t, mailsvc.Identity{Kind: "agent", Workspace: "kid"}, svc.WithdrawCalls()[0].C)
	})
	t.Run("a feed from a connection bound to a session is person_only, and the service is not called", func(t *testing.T) {
		t.Parallel()
		sessions := []Session{{Workspace: "kid", PID: 200, PGID: 200}}
		lineage := []peerid.Proc{{PID: 210, PPID: 200, PGID: 200, SID: 7}}
		bound := func(_ *http.Request, claim mailapi.Caller) (mailsvc.Identity, error) {
			return resolve(lineage, sessions, claim)
		}
		svc := &MailServiceMock{}
		c := Dial(startMailDaemon(t, svc, WithMailIdentity(bound)))
		_, err := c.MailFeed(t.Context(), mailapi.FeedRequest{Caller: person})
		remote, ok := errors.AsType[*RemoteError](err)
		require.True(t, ok, "%v", err)
		assert.Equal(t, mailapi.CodePersonOnly, remote.Code)
		assert.Empty(t, svc.FeedCalls())
	})
	t.Run("a shutdown ends a blocked feed", func(t *testing.T) {
		t.Parallel()
		started := make(chan struct{})
		svc := &MailServiceMock{FeedFunc: func(ctx context.Context, _ mailsvc.Identity, _ mailapi.FeedRequest) (mailapi.Feed, error) {
			close(started)
			<-ctx.Done()
			return mailapi.Feed{}, fmt.Errorf("waiting: %w", ctx.Err())
		}}
		c := Dial(startMailDaemon(t, svc))
		result := make(chan error, 1)
		go func() {
			_, err := c.MailFeed(t.Context(), mailapi.FeedRequest{Caller: person, WaitMS: 25000})
			result <- err
		}()
		awaitSignal(t, started)
		_, err := c.Shutdown(t.Context(), false)
		require.NoError(t, err)
		select {
		case err := <-result:
			require.Error(t, err)
		case <-time.After(3 * time.Second):
			t.Fatal("the blocked feed outlived the shutdown")
		}
	})
}

func TestClient_MailFeed_unresponsive(t *testing.T) {
	// hung is a client of a daemon that takes a call and never answers it.
	hung := func(t *testing.T) *Client {
		t.Helper()
		//nolint:usetesting // socket paths are limited to 108 bytes; t.TempDir's names are too long.
		dir, err := os.MkdirTemp("", "wsh")
		require.NoError(t, err)
		t.Cleanup(func() { _ = os.RemoveAll(dir) })
		l, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", filepath.Join(dir, "s"))
		require.NoError(t, err)
		release := make(chan struct{})
		srv := &http.Server{ReadHeaderTimeout: time.Second, Handler: http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release })}
		go func() { _ = srv.Serve(l) }()
		t.Cleanup(func() {
			close(release)
			_ = srv.Close()
		})
		c := Dial(Paths{Socket: filepath.Join(dir, "s")})
		assert.Equal(t, mailFeedCallSlack, c.feedSlack)
		c.feedSlack = 50 * time.Millisecond
		return c
	}
	t.Run("a feed call gives up after its wait and the slack", func(t *testing.T) {
		t.Parallel()
		c := hung(t)
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		start := time.Now()
		_, err := c.MailFeed(ctx, mailapi.FeedRequest{WaitMS: 100})
		require.ErrorIs(t, err, ErrUnresponsive)
		require.NotErrorIs(t, err, context.DeadlineExceeded)
		assert.GreaterOrEqual(t, time.Since(start), 150*time.Millisecond)
		assert.NoError(t, ctx.Err())
	})
	t.Run("the caller giving up is not an unresponsive daemon", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
		defer cancel()
		_, err := hung(t).MailFeed(ctx, mailapi.FeedRequest{WaitMS: 30000})
		require.ErrorIs(t, err, context.DeadlineExceeded)
		require.NotErrorIs(t, err, ErrUnresponsive)
	})
}
