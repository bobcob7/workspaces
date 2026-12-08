package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/claudehost"
	"github.com/bobcob7/workspaces/internal/config"
	"github.com/bobcob7/workspaces/internal/daemon"
	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailsvc"
	"github.com/bobcob7/workspaces/internal/session"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// mailRoot is the root of machineTree: the mailbox the tests read.
const mailRoot = "boss"

// newFileMailApp is a test App run inside workspace plan (parent boss, children
// a and b, a's child a1, sibling other) with a real mailbox file under a temp
// dir and no daemon: for the remote-environment handlers, which R9 moves to the
// daemon.
func newFileMailApp(t *testing.T) *mockedApp {
	t.Helper()
	e := newProgressApp(t)
	store := mail.NewFileStore(e.app.paths.State, nil)
	e.app.mail = store
	e.app.newStores = func(config.Paths, config.Config) stores {
		return stores{cache: e.cache, workspaces: e.store, lifetime: e.lifetime, mail: store}
	}
	return e
}

// newMailApp is a test App run inside workspace plan (parent boss, children a
// and b, a's child a1, sibling other) whose mail verbs talk to a private
// daemon over a socket in a temp dir, serving the mail service over the
// single-writer store. e.app.mail is that store, to seed and to look at.
func newMailApp(t *testing.T) *mockedApp {
	t.Helper()
	e, store := newDaemonlessMailApp(t)
	serveMail(t, e, store)
	return e
}

// newDaemonlessMailApp is newMailApp's app and store with no daemon serving
// them: nothing listens on its socket.
func newDaemonlessMailApp(t *testing.T) (*mockedApp, *mailsvc.NotifyingStore) {
	t.Helper()
	e := newProgressApp(t)
	return e, prepareMail(t, e)
}

// prepareMail gives e a single-writer mailbox in its state directory, a socket
// of its own and no daemon on it, and returns the store.
func prepareMail(t *testing.T, e *mockedApp) *mailsvc.NotifyingStore {
	t.Helper()
	//nolint:usetesting // socket paths are limited to 108 bytes; t.TempDir's names are too long.
	runtimeDir, err := os.MkdirTemp("", "wsm")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(runtimeDir) })
	// WS_DAEMON_AUTOSTART=0: a test must never start the test binary as a daemon.
	e.app.environ = []string{"XDG_RUNTIME_DIR=" + runtimeDir, "WS_DAEMON_AUTOSTART=0"}
	e.app.version = "v0.31.0"
	store := mailsvc.NewNotifyingStore(mail.NewFileStore(e.app.paths.State, nil, mail.WithSingleWriter()))
	e.app.mail = store
	prev := e.app.newStores
	e.app.newStores = func(p config.Paths, c config.Config) stores {
		st := prev(p, c)
		st.mail = store
		return st
	}
	e.app.dialDaemon = func(context.Context) (runnerDaemon, error) { return &runnerDaemonMock{}, nil }
	return store
}

// withMailbox serves e's mail verbs from a private daemon over a single-writer
// mailbox: e.app.mail is that store, to seed and to look at.
func withMailbox(t *testing.T, e *mockedApp) {
	t.Helper()
	serveMail(t, e, prepareMail(t, e))
}

// serveMail serves e's mail service over store on e's daemon socket until the
// test ends.
func serveMail(t *testing.T, e *mockedApp, store *mailsvc.NotifyingStore) {
	t.Helper()
	log := slog.New(slog.DiscardHandler)
	svc := e.app.mailService(store, claudehost.NewManager(nil, 0), log)
	ctx, cancel := context.WithCancel(daemon.WithVersion(t.Context(), e.app.version))
	t.Cleanup(cancel)
	go func() {
		_ = daemon.Serve(ctx, e.app.daemonPaths(), daemon.OriginManaged, daemon.NopSupervisor{}, daemon.NopEnvironments{}, log, daemon.WithMail(svc))
	}()
	require.Eventually(t, func() bool { _, err := daemon.Dial(e.app.daemonPaths()).Status(ctx); return err == nil }, 5*time.Second, 10*time.Millisecond)
}

// runMail runs `ws machine <args>`, returns the exit code and the JSON object
// on stdout (nil for a failure).
func runMail(t *testing.T, e *mockedApp, args ...string) (int, map[string]any) {
	t.Helper()
	e.stdout.Reset()
	e.stderr.Reset()
	code := runMachine(t, e, append([]string{"machine"}, args...)...)
	if code != exitOK {
		return code, nil
	}
	return code, jsonObjectOf(t, e.stdout.String())
}

// seed appends a message to the tree's mailbox, as another party would have.
func seed(t *testing.T, e *mockedApp, m *mail.Message) mail.Message {
	t.Helper()
	out, err := e.app.mail.Append(t.Context(), mailRoot, *m)
	require.NoError(t, err)
	return out
}

func agentParty(ws string) mail.Party {
	return mail.Party{Kind: mail.PartyAgent, Workspace: ws}
}

// storedAll is every message in the mailbox.
func storedAll(t *testing.T, e *mockedApp) []mail.Entry {
	t.Helper()
	entries, err := e.app.mail.Query(t.Context(), mailRoot, mail.Query{})
	require.NoError(t, err)
	return entries
}

// stateOf is the stored state of message id.
func stateOf(t *testing.T, e *mockedApp, id string) mail.State {
	t.Helper()
	entries, err := e.app.mail.Query(t.Context(), mailRoot, mail.Query{ID: id})
	require.NoError(t, err)
	require.Len(t, entries, 1)
	return entries[0].State
}

// errorCodeOf is the code in the JSON error on stderr.
func mailErrCode(t *testing.T, e *mockedApp) string {
	t.Helper()
	var out struct {
		Error struct {
			Code    string         `json:"code"`
			Details map[string]any `json:"details"`
		} `json:"error"`
	}
	require.NoError(t, json.Unmarshal([]byte(strings.TrimSpace(e.stderr.String())), &out), e.stderr.String())
	return out.Error.Code
}

func inboxMessages(t *testing.T, out map[string]any) []map[string]any {
	t.Helper()
	raw, ok := out["messages"].([]any)
	require.True(t, ok, "messages is %v", out["messages"])
	msgs := make([]map[string]any, 0, len(raw))
	for _, m := range raw {
		msgs = append(msgs, jsonObject(t, m))
	}
	return msgs
}

func TestMachineMail_send(t *testing.T) {
	t.Run("down to a child stores an instruction and prints the shape of design 8.1", func(t *testing.T) {
		e := newMailApp(t)
		code, out := runMail(t, e, "send", "a", "do the thing")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.ElementsMatch(t, []string{"id", "seq", "thread", "kind", "to", "state", "duplicate", "answer", "warnings"}, mapKeys(out))
		assert.Equal(t, "instruction", out["kind"])
		assert.Equal(t, "queued", out["state"])
		assert.Equal(t, false, out["duplicate"])
		assert.Nil(t, out["answer"])
		to := jsonObject(t, out["to"])
		assert.Equal(t, "a", to["workspace"])
		assert.Equal(t, "child", to["relation"])
		stored := storedAll(t, e)
		require.Len(t, stored, 1)
		assert.Equal(t, "do the thing", stored[0].Body)
		assert.Equal(t, "plan", stored[0].From.Workspace)
		assert.Equal(t, mail.PartyAgent, stored[0].From.Kind)
		assert.Equal(t, out["id"], stored[0].ID)
	})
	t.Run("up to parent resolves it and defaults to a note", func(t *testing.T) {
		e := newMailApp(t)
		code, out := runMail(t, e, "send", "parent", "progress: half done")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, "note", out["kind"])
		to := jsonObject(t, out["to"])
		assert.Equal(t, "boss", to["workspace"])
		assert.Equal(t, "parent", to["relation"])
	})
	t.Run("parent is the nearest ancestor, and a higher ancestor is named by id", func(t *testing.T) {
		e := newMailApp(t)
		e.store.ContainingFunc = func(string) (workspace.Workspace, error) { return machineTree()[4], nil } // a1
		code, out := runMail(t, e, "send", "parent", "x")
		require.Equal(t, exitOK, code, e.stderr.String())
		to := jsonObject(t, out["to"])
		assert.Equal(t, "a", to["workspace"])
		assert.Equal(t, "parent", to["relation"])
		code, out = runMail(t, e, "send", "boss", "x")
		require.Equal(t, exitOK, code, e.stderr.String())
		to = jsonObject(t, out["to"])
		assert.Equal(t, "boss", to["workspace"])
		assert.Equal(t, "ancestor", to["relation"])
	})
	t.Run("a grandchild is a valid target", func(t *testing.T) {
		e := newMailApp(t)
		code, _ := runMail(t, e, "send", "a1", "hi")
		assert.Equal(t, exitOK, code, e.stderr.String())
	})
	t.Run("a sibling, a stranger and oneself are not_in_tree", func(t *testing.T) {
		for _, target := range []string{"other", "plan", "nobody"} {
			e := newMailApp(t)
			code, _ := runMail(t, e, "send", target, "hi")
			assert.Equal(t, exitRefused, code, target)
			assert.Equal(t, "not_in_tree", mailErrCode(t, e), target)
			assert.Empty(t, storedAll(t, e), target)
		}
	})
	t.Run("parent of a root is no_parent", func(t *testing.T) {
		e := newMailApp(t)
		e.store.ContainingFunc = func(string) (workspace.Workspace, error) { return machineTree()[0], nil }
		code, _ := runMail(t, e, "send", "parent", "hi")
		assert.Equal(t, exitRefused, code)
		assert.Equal(t, "no_parent", mailErrCode(t, e))
	})
	t.Run("instruction and cancel up are refused as wrong_direction", func(t *testing.T) {
		for _, kind := range []string{"instruction", "cancel"} {
			e := newMailApp(t)
			code, _ := runMail(t, e, "send", "parent", "--kind", kind, "x")
			assert.Equal(t, exitUsage, code, kind)
			assert.Equal(t, "wrong_direction", mailErrCode(t, e), kind)
		}
	})
	t.Run("a kind send cannot make is a usage error", func(t *testing.T) {
		for _, kind := range []string{"question", "decision", "approval_request", "bogus"} {
			e := newMailApp(t)
			code, _ := runMail(t, e, "send", "a", "--kind", kind, "x")
			assert.Equal(t, exitUsage, code, kind)
			assert.Equal(t, "usage", mailErrCode(t, e), kind)
		}
	})
	t.Run("a result goes up, never down", func(t *testing.T) {
		e := newMailApp(t)
		code, _ := runMail(t, e, "send", "a", "--kind", "result", "x")
		assert.Equal(t, exitUsage, code)
		assert.Equal(t, "wrong_direction", mailErrCode(t, e))
		assert.Empty(t, storedAll(t, e))
	})
	t.Run("cancel goes down", func(t *testing.T) {
		e := newMailApp(t)
		code, out := runMail(t, e, "send", "a", "--kind", "cancel", "stop")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, "cancel", out["kind"])
	})
	t.Run("--kind answer needs --reply-to", func(t *testing.T) {
		e := newMailApp(t)
		code, _ := runMail(t, e, "send", "a", "--kind", "answer", "x")
		assert.Equal(t, exitUsage, code)
	})
	t.Run("--kind answer with --reply-to answers the question", func(t *testing.T) {
		e := newMailApp(t)
		q := seed(t, e, &mail.Message{Kind: mail.KindQuestion, From: agentParty("a"), To: agentParty("plan"), Body: "which?"})
		code, out := runMail(t, e, "send", "a", "--kind", "answer", "--reply-to", q.ID, "v2")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, "answer", out["kind"])
		assert.Equal(t, mail.StateAnswered, stateOf(t, e, q.ID))
		assert.Equal(t, q.Thread, out["thread"])
		assert.Equal(t, q.ID, storedAll(t, e)[1].ReplyTo)
	})
	t.Run("--kind answer to someone other than the asker is refused and the question stays open", func(t *testing.T) {
		e := newMailApp(t)
		q := seed(t, e, &mail.Message{Kind: mail.KindQuestion, From: agentParty("a"), To: agentParty("plan"), Body: "which?"})
		code, _ := runMail(t, e, "send", "b", "--kind", "answer", "--reply-to", q.ID, "v2")
		assert.NotEqual(t, exitOK, code)
		assert.Equal(t, "wrong_direction", mailErrCode(t, e))
		assert.Equal(t, mail.StateQueued, stateOf(t, e, q.ID))
		assert.Len(t, storedAll(t, e), 1)
	})
	t.Run("--kind answer to a question addressed to someone else is no_message and the question stays open", func(t *testing.T) {
		e := newMailApp(t)
		q := seed(t, e, &mail.Message{Kind: mail.KindQuestion, From: agentParty("plan"), To: agentParty("a"), Body: "which?"})
		code, _ := runMail(t, e, "send", "a", "--kind", "answer", "--reply-to", q.ID, "me too")
		assert.Equal(t, exitNotFound, code)
		assert.Equal(t, "no_message", mailErrCode(t, e))
		assert.Equal(t, mail.StateQueued, stateOf(t, e, q.ID))
		assert.Len(t, storedAll(t, e), 1)
	})
	t.Run("--reply-to a message between two other workspaces is no_message and does not join the thread", func(t *testing.T) {
		e := newMailApp(t)
		other := seed(t, e, &mail.Message{Kind: mail.KindNote, From: agentParty("a"), To: agentParty("a1"), Body: "private"})
		code, _ := runMail(t, e, "send", "a", "--reply-to", other.ID, "probe")
		assert.Equal(t, exitNotFound, code)
		assert.Equal(t, "no_message", mailErrCode(t, e))
		assert.Len(t, storedAll(t, e), 1)
	})
	t.Run("--reply-to an unknown message is no_message", func(t *testing.T) {
		e := newMailApp(t)
		code, _ := runMail(t, e, "send", "a", "--reply-to", "m-nope", "x")
		assert.Equal(t, exitNotFound, code)
		assert.Equal(t, "no_message", mailErrCode(t, e))
	})
	t.Run("the body comes from --file, from stdin with --file -, or the argument", func(t *testing.T) {
		e := newMailApp(t)
		path := filepath.Join(t.TempDir(), "body.txt")
		require.NoError(t, os.WriteFile(path, []byte("from a file"), 0o600))
		code, _ := runMail(t, e, "send", "a", "--file", path)
		require.Equal(t, exitOK, code, e.stderr.String())
		e.app.stdin = strings.NewReader("from stdin")
		code, _ = runMail(t, e, "send", "a", "--file", "-")
		require.Equal(t, exitOK, code, e.stderr.String())
		var bodies []string
		for _, s := range storedAll(t, e) {
			bodies = append(bodies, s.Body)
		}
		assert.Equal(t, []string{"from a file", "from stdin"}, bodies)
	})
	t.Run("no body, or two bodies, is a usage error", func(t *testing.T) {
		e := newMailApp(t)
		code, _ := runMail(t, e, "send", "a")
		assert.Equal(t, exitUsage, code)
		code, _ = runMail(t, e, "send", "a", "--file", "x", "text")
		assert.Equal(t, exitUsage, code)
		code, _ = runMail(t, e, "send", "a", "   ")
		assert.Equal(t, exitUsage, code)
		code, _ = runMail(t, e, "send", "a", "--file", "-", "--data", "-")
		assert.Equal(t, exitUsage, code)
	})
	t.Run("a body over 32 KiB is message_too_large and nothing is stored", func(t *testing.T) {
		e := newMailApp(t)
		code, _ := runMail(t, e, "send", "a", strings.Repeat("x", mail.MaxBodyBytes+1))
		assert.Equal(t, exitUsage, code)
		assert.Equal(t, "message_too_large", mailErrCode(t, e))
		assert.Empty(t, storedAll(t, e))
	})
	t.Run("--data is stored, and bad or oversized data is refused", func(t *testing.T) {
		e := newMailApp(t)
		path := filepath.Join(t.TempDir(), "d.json")
		require.NoError(t, os.WriteFile(path, []byte(`{"k":1}`), 0o600))
		code, _ := runMail(t, e, "send", "a", "--data", path, "x")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.JSONEq(t, `{"k":1}`, string(storedAll(t, e)[0].Data))
		require.NoError(t, os.WriteFile(path, []byte(`{nope`), 0o600))
		code, _ = runMail(t, e, "send", "a", "--data", path, "x")
		assert.Equal(t, exitUsage, code)
		assert.Equal(t, "usage", mailErrCode(t, e))
		require.NoError(t, os.WriteFile(path, []byte(`"`+strings.Repeat("x", mail.MaxDataBytes)+`"`), 0o600))
		code, _ = runMail(t, e, "send", "a", "--data", path, "x")
		assert.Equal(t, exitUsage, code)
		assert.Equal(t, "message_too_large", mailErrCode(t, e))
	})
	t.Run("--idempotency-key makes a retry a no-op", func(t *testing.T) {
		e := newMailApp(t)
		code, first := runMail(t, e, "send", "a", "--idempotency-key", "k1", "x")
		require.Equal(t, exitOK, code, e.stderr.String())
		code, second := runMail(t, e, "send", "a", "--idempotency-key", "k1", "x")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, first["id"], second["id"])
		assert.Equal(t, true, second["duplicate"])
		assert.Len(t, storedAll(t, e), 1)
	})
	t.Run("a subject is stored", func(t *testing.T) {
		e := newMailApp(t)
		code, _ := runMail(t, e, "send", "a", "--subject", "Plan", "x")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, "Plan", storedAll(t, e)[0].Subject)
	})
	t.Run("the 31st send in a minute is rate_limited with retry_after_s", func(t *testing.T) {
		e := newMailApp(t)
		for range mail.RateLimitPerMinute {
			code, _ := runMail(t, e, "send", "a", "x")
			require.Equal(t, exitOK, code, e.stderr.String())
		}
		code, _ := runMail(t, e, "send", "a", "x")
		assert.Equal(t, exitFailed, code)
		assert.Equal(t, "rate_limited", mailErrCode(t, e))
		assert.Contains(t, e.stderr.String(), "retry_after_s")
	})
	t.Run("outside a workspace is outside_workspace", func(t *testing.T) {
		e := newMailApp(t)
		e.outside()
		code, _ := runMail(t, e, "send", "a", "x")
		assert.Equal(t, exitUsage, code)
		assert.Equal(t, "outside_workspace", mailErrCode(t, e))
	})
}

func TestMachineMail_callerMismatch(t *testing.T) {
	for _, verb := range [][]string{{"send", "a", "x"}, {"ask", "a", "x"}, {"reply", "m-1", "x"}, {"inbox"}} {
		t.Run(verb[0]+" refuses when WS_AGENT_WORKSPACE names another workspace", func(t *testing.T) {
			e := newMailApp(t)
			e.app.environ = append(e.app.environ, "WS_AGENT_WORKSPACE=other")
			code, _ := runMail(t, e, verb...)
			assert.Equal(t, exitRefused, code)
			assert.Equal(t, "caller_mismatch", mailErrCode(t, e))
			assert.Empty(t, storedAll(t, e))
		})
	}
	t.Run("the variable naming the caller is fine", func(t *testing.T) {
		e := newMailApp(t)
		e.app.environ = append(e.app.environ, "WS_AGENT_WORKSPACE=plan")
		code, _ := runMail(t, e, "send", "a", "x")
		assert.Equal(t, exitOK, code, e.stderr.String())
	})
}

func TestMachineMail_ask(t *testing.T) {
	t.Run("stores a question and returns at once without --wait", func(t *testing.T) {
		e := newMailApp(t)
		code, out := runMail(t, e, "ask", "parent", "--subject", "Which?", "--option", "v1", "--option", "v2", "v1 or v2?")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, "question", out["kind"])
		assert.Nil(t, out["answer"])
		assert.NotContains(t, out, "timed_out")
		stored := storedAll(t, e)
		require.Len(t, stored, 1)
		assert.Equal(t, []string{"v1", "v2"}, stored[0].Options)
		assert.Equal(t, "Which?", stored[0].Subject)
	})
	t.Run("--expires sets expires_at", func(t *testing.T) {
		e := newMailApp(t)
		before := time.Now()
		code, _ := runMail(t, e, "ask", "a", "--expires", "2h", "x?")
		require.Equal(t, exitOK, code, e.stderr.String())
		exp := storedAll(t, e)[0].ExpiresAt
		require.NotNil(t, exp)
		assert.WithinRange(t, *exp, before.Add(2*time.Hour), time.Now().Add(2*time.Hour), "the daemon's clock sets the expiry")
	})
	t.Run("a sibling is not_in_tree", func(t *testing.T) {
		e := newMailApp(t)
		code, _ := runMail(t, e, "ask", "other", "x?")
		assert.Equal(t, exitRefused, code)
		assert.Equal(t, "not_in_tree", mailErrCode(t, e))
	})
	t.Run("the sixth open question is too_many_open", func(t *testing.T) {
		e := newMailApp(t)
		for range mail.MaxOpenAsks {
			code, _ := runMail(t, e, "ask", "parent", "x?")
			require.Equal(t, exitOK, code, e.stderr.String())
		}
		code, _ := runMail(t, e, "ask", "parent", "x?")
		assert.Equal(t, exitRefused, code)
		assert.Equal(t, "too_many_open", mailErrCode(t, e))
		assert.Len(t, storedAll(t, e), mail.MaxOpenAsks)
	})
	t.Run("--wait returns the answer when it arrives", func(t *testing.T) {
		e := newMailApp(t)
		done := make(chan struct{})
		go func() {
			defer close(done)
			for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
				qs, err := e.app.mail.Query(context.Background(), mailRoot, mail.Query{Kinds: []mail.Kind{mail.KindQuestion}})
				if err == nil && len(qs) == 1 {
					_, err = e.app.mail.Append(context.Background(), mailRoot, mail.Message{
						Kind: mail.KindAnswer, From: agentParty("boss"), To: agentParty("plan"), ReplyTo: qs[0].ID, Thread: qs[0].Thread, Body: "v2",
					})
					assert.NoError(t, err)
					return
				}
				time.Sleep(5 * time.Millisecond)
			}
		}()
		code, out := runMail(t, e, "ask", "parent", "--wait", "30s", "v1 or v2?")
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("the question was never stored")
		}
		require.Equal(t, exitOK, code, e.stderr.String())
		answer := jsonObject(t, out["answer"])
		assert.Equal(t, "v2", answer["body"])
		assert.Equal(t, "answer", answer["kind"])
		assert.NotContains(t, out, "timed_out")
		assert.Equal(t, "answered", out["state"])
	})
	t.Run("--wait that times out prints answer null and timed_out true with exit 0", func(t *testing.T) {
		e := newMailApp(t)
		code, out := runMail(t, e, "ask", "parent", "--wait", "40ms", "x?")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Nil(t, out["answer"])
		assert.Equal(t, true, out["timed_out"])
	})
	t.Run("--wait over 9m30s is a usage error and nothing is stored", func(t *testing.T) {
		e := newMailApp(t)
		code, _ := runMail(t, e, "ask", "parent", "--wait", "9m31s", "x?")
		assert.Equal(t, exitUsage, code)
		assert.Equal(t, "usage", mailErrCode(t, e))
		assert.Empty(t, storedAll(t, e))
	})
}

func TestMachineMail_reply(t *testing.T) {
	question := func(t *testing.T, e *mockedApp) mail.Message {
		t.Helper()
		return seed(t, e, &mail.Message{Kind: mail.KindQuestion, From: agentParty("a"), To: agentParty("plan"), Body: "which?", Subject: "S"})
	}
	t.Run("answers a question addressed to the caller", func(t *testing.T) {
		e := newMailApp(t)
		q := question(t, e)
		code, out := runMail(t, e, "reply", q.ID, "use v2")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, "answer", out["kind"])
		assert.Equal(t, q.Thread, out["thread"])
		assert.Equal(t, "a", jsonObject(t, out["to"])["workspace"])
		assert.Equal(t, mail.StateAnswered, stateOf(t, e, q.ID))
		stored := storedAll(t, e)
		require.Len(t, stored, 2)
		assert.Equal(t, q.ID, stored[1].ReplyTo)
		assert.Equal(t, "plan", stored[1].From.Workspace)
	})
	t.Run("a second reply is already_answered", func(t *testing.T) {
		e := newMailApp(t)
		q := question(t, e)
		code, _ := runMail(t, e, "reply", q.ID, "one")
		require.Equal(t, exitOK, code, e.stderr.String())
		code, _ = runMail(t, e, "reply", q.ID, "two")
		assert.Equal(t, exitRefused, code)
		assert.Equal(t, "already_answered", mailErrCode(t, e))
		assert.Len(t, storedAll(t, e), 2)
	})
	t.Run("a question addressed to someone else is refused", func(t *testing.T) {
		e := newMailApp(t)
		q := seed(t, e, &mail.Message{Kind: mail.KindQuestion, From: agentParty("a"), To: agentParty("boss"), Body: "?"})
		code, _ := runMail(t, e, "reply", q.ID, "sneaky")
		assert.Equal(t, exitNotFound, code)
		assert.Equal(t, "no_message", mailErrCode(t, e))
		assert.Len(t, storedAll(t, e), 1)
	})
	t.Run("a note addressed to someone else is no_message, not a hint that it exists", func(t *testing.T) {
		e := newMailApp(t)
		n := seed(t, e, &mail.Message{Kind: mail.KindNote, From: agentParty("a"), To: agentParty("boss"), Body: "fyi"})
		code, _ := runMail(t, e, "reply", n.ID, "x")
		assert.Equal(t, exitNotFound, code)
		assert.Equal(t, "no_message", mailErrCode(t, e))
	})
	t.Run("an unknown id is no_message", func(t *testing.T) {
		e := newMailApp(t)
		code, _ := runMail(t, e, "reply", "m-nope", "x")
		assert.Equal(t, exitNotFound, code)
		assert.Equal(t, "no_message", mailErrCode(t, e))
	})
	t.Run("a message that is not a question is not_a_question", func(t *testing.T) {
		e := newMailApp(t)
		n := seed(t, e, &mail.Message{Kind: mail.KindNote, From: agentParty("a"), To: agentParty("plan"), Body: "fyi"})
		code, _ := runMail(t, e, "reply", n.ID, "x")
		assert.Equal(t, exitRefused, code)
		assert.Equal(t, "not_a_question", mailErrCode(t, e))
	})
	t.Run("--allow and --deny need an approval_request", func(t *testing.T) {
		e := newMailApp(t)
		q := question(t, e)
		for _, flag := range []string{"--allow", "--deny"} {
			code, _ := runMail(t, e, "reply", q.ID, flag)
			assert.Equal(t, exitRefused, code, flag)
			assert.Equal(t, "not_a_question", mailErrCode(t, e), flag)
		}
		assert.Len(t, storedAll(t, e), 1)
	})
	t.Run("an approval_request is answered with a decision", func(t *testing.T) {
		e := newMailApp(t)
		req := seed(t, e, &mail.Message{Kind: mail.KindApprovalRequest, From: agentParty("a"), To: agentParty("plan"), Body: "run rm?"})
		code, out := runMail(t, e, "reply", req.ID, "--deny", "too risky")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, "decision", out["kind"])
		stored := storedAll(t, e)
		require.Len(t, stored, 2)
		require.NotNil(t, stored[1].Decision)
		assert.Equal(t, mail.Decision{RequestID: req.ID, Allow: false, Message: "too risky"}, *stored[1].Decision)
		assert.Equal(t, mail.StateAnswered, stateOf(t, e, req.ID))
	})
	t.Run("a decision on an approval_request of a child calls Approve with the child's request id", func(t *testing.T) {
		for _, tc := range []struct {
			flag, text string
			want       session.Decision
		}{
			{"--allow", "", session.Decision{RequestID: "req-7", Allow: true, By: "parent:plan"}},
			{"--deny", "too risky", session.Decision{RequestID: "req-7", Allow: false, Message: "too risky", By: "parent:plan"}},
		} {
			e := newMailApp(t)
			dm := &runnerDaemonMock{ApproveRunnerFunc: func(context.Context, string, session.Decision) error { return nil }}
			e.app.dialDaemon = func(context.Context) (runnerDaemon, error) { return dm, nil }
			req := seed(t, e, &mail.Message{
				Kind: mail.KindApprovalRequest, From: agentParty("a"), To: agentParty("plan"), Body: "run touch?",
				Data: []byte(`{"tool":"Bash","input":"{}","request_id":"req-7"}`),
			})
			args := []string{"reply", req.ID, tc.flag}
			if tc.text != "" {
				args = append(args, tc.text)
			}
			code, out := runMail(t, e, args...)
			require.Equal(t, exitOK, code, e.stderr.String())
			assert.Empty(t, out["warnings"], tc.flag)
			calls := dm.ApproveRunnerCalls()
			require.Len(t, calls, 1, tc.flag)
			assert.Equal(t, "a", calls[0].ID)
			assert.Equal(t, tc.want, calls[0].D)
		}
	})
	t.Run("an approval_request addressed to someone else is refused and Approve is not called", func(t *testing.T) {
		e := newMailApp(t)
		dm := &runnerDaemonMock{ApproveRunnerFunc: func(context.Context, string, session.Decision) error { return nil }}
		e.app.dialDaemon = func(context.Context) (runnerDaemon, error) { return dm, nil }
		req := seed(t, e, &mail.Message{
			Kind: mail.KindApprovalRequest, From: agentParty("a"), To: agentParty("boss"), Body: "?",
			Data: []byte(`{"request_id":"req-7"}`),
		})
		code, _ := runMail(t, e, "reply", req.ID, "--allow")
		assert.Equal(t, exitNotFound, code)
		assert.Equal(t, "no_message", mailErrCode(t, e))
		assert.Empty(t, dm.ApproveRunnerCalls())
		assert.Len(t, storedAll(t, e), 1)
	})
	t.Run("a request the child no longer waits on is a warning, the decision stays stored", func(t *testing.T) {
		e := newMailApp(t)
		dm := &runnerDaemonMock{ApproveRunnerFunc: func(context.Context, string, session.Decision) error {
			return &daemon.RemoteError{Code: "no_approval", Message: "none pending"}
		}}
		e.app.dialDaemon = func(context.Context) (runnerDaemon, error) { return dm, nil }
		req := seed(t, e, &mail.Message{
			Kind: mail.KindApprovalRequest, From: agentParty("a"), To: agentParty("plan"), Body: "?",
			Data: []byte(`{"request_id":"req-7"}`),
		})
		code, out := runMail(t, e, "reply", req.ID, "--allow")
		require.Equal(t, exitOK, code, e.stderr.String())
		warnings, ok := out["warnings"].([]any)
		require.True(t, ok)
		require.Len(t, warnings, 1)
		assert.Contains(t, warnings[0], "no longer waiting")
		assert.Len(t, storedAll(t, e), 2)
	})
	t.Run("an approval_request needs --allow or --deny, and not both", func(t *testing.T) {
		e := newMailApp(t)
		req := seed(t, e, &mail.Message{Kind: mail.KindApprovalRequest, From: agentParty("a"), To: agentParty("plan"), Body: "?"})
		code, _ := runMail(t, e, "reply", req.ID, "text")
		assert.Equal(t, exitUsage, code)
		code, _ = runMail(t, e, "reply", req.ID, "--allow", "--deny")
		assert.Equal(t, exitUsage, code)
		code, _ = runMail(t, e, "reply", req.ID, "--allow")
		assert.Equal(t, exitOK, code, e.stderr.String())
		assert.True(t, storedAll(t, e)[1].Decision.Allow)
	})
	t.Run("an answer needs a body", func(t *testing.T) {
		e := newMailApp(t)
		q := question(t, e)
		code, _ := runMail(t, e, "reply", q.ID)
		assert.Equal(t, exitUsage, code)
	})
	t.Run("--idempotency-key is a no-op the second time", func(t *testing.T) {
		e := newMailApp(t)
		q := question(t, e)
		code, first := runMail(t, e, "reply", q.ID, "--idempotency-key", "r1", "x")
		require.Equal(t, exitOK, code, e.stderr.String())
		code, second := runMail(t, e, "reply", q.ID, "--idempotency-key", "r1", "x")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, true, second["duplicate"])
		assert.Equal(t, first["id"], second["id"])
	})
	t.Run("an expired question is not_a_question", func(t *testing.T) {
		e := newMailApp(t)
		past := e.app.now().Add(-time.Hour)
		q := seed(t, e, &mail.Message{Kind: mail.KindQuestion, From: agentParty("a"), To: agentParty("plan"), Body: "?", ExpiresAt: &past})
		code, _ := runMail(t, e, "reply", q.ID, "late")
		assert.Equal(t, exitRefused, code)
		assert.Equal(t, "not_a_question", mailErrCode(t, e))
	})
}

func TestMachineMail_inbox(t *testing.T) {
	t.Run("lists unread messages to the caller, marks them read, and prints the shape", func(t *testing.T) {
		e := newMailApp(t)
		m := seed(t, e, &mail.Message{Kind: mail.KindQuestion, From: agentParty("a"), To: agentParty("plan"), Body: "v1 or v2?", Subject: "Which?", Options: []string{"v1", "v2"}})
		seed(t, e, &mail.Message{Kind: mail.KindNote, From: agentParty("a"), To: agentParty("boss"), Body: "not mine"})
		code, out := runMail(t, e, "inbox")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.ElementsMatch(t, []string{"messages", "more", "next_seq", "warnings"}, mapKeys(out))
		msgs := inboxMessages(t, out)
		require.Len(t, msgs, 1)
		assert.Equal(t, m.ID, msgs[0]["id"])
		assert.Equal(t, "question", msgs[0]["kind"])
		assert.Equal(t, "v1 or v2?", msgs[0]["body"])
		assert.Equal(t, "read", msgs[0]["state"])
		from := jsonObject(t, msgs[0]["from"])
		assert.Equal(t, "a", from["workspace"])
		assert.Equal(t, "child", from["relation"])
		assert.Equal(t, []any{"v1", "v2"}, msgs[0]["options"])
		assert.Equal(t, false, out["more"])
		assert.InDelta(t, float64(m.Seq), out["next_seq"], 0)
		assert.Equal(t, mail.StateRead, stateOf(t, e, m.ID))
		_, again := runMail(t, e, "inbox")
		assert.Empty(t, inboxMessages(t, again), "read messages are not listed again")
	})
	t.Run("--no-mark-read leaves the message unread but delivered", func(t *testing.T) {
		e := newMailApp(t)
		m := seed(t, e, &mail.Message{Kind: mail.KindNote, From: agentParty("a"), To: agentParty("plan"), Body: "x"})
		code, out := runMail(t, e, "inbox", "--no-mark-read")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, "delivered", inboxMessages(t, out)[0]["state"])
		assert.Equal(t, mail.StateDelivered, stateOf(t, e, m.ID))
		_, again := runMail(t, e, "inbox")
		assert.Len(t, inboxMessages(t, again), 1)
	})
	t.Run("--all lists what the caller sent too, and not other people's mail", func(t *testing.T) {
		e := newMailApp(t)
		seed(t, e, &mail.Message{Kind: mail.KindNote, From: agentParty("plan"), To: agentParty("a"), Body: "sent"})
		seed(t, e, &mail.Message{Kind: mail.KindNote, From: agentParty("a"), To: agentParty("plan"), Body: "got"})
		seed(t, e, &mail.Message{Kind: mail.KindNote, From: agentParty("a"), To: agentParty("a1"), Body: "between others"})
		code, out := runMail(t, e, "inbox", "--all")
		require.Equal(t, exitOK, code, e.stderr.String())
		var bodies []any
		for _, m := range inboxMessages(t, out) {
			bodies = append(bodies, m["body"])
		}
		assert.Equal(t, []any{"sent", "got"}, bodies)
	})
	t.Run("--all does not mark what the caller sent as read", func(t *testing.T) {
		e := newMailApp(t)
		sent := seed(t, e, &mail.Message{Kind: mail.KindNote, From: agentParty("plan"), To: agentParty("a"), Body: "sent"})
		code, _ := runMail(t, e, "inbox", "--all")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, mail.StateQueued, stateOf(t, e, sent.ID))
	})
	t.Run("--from, --kind, --id, --thread, --since-seq and --limit filter", func(t *testing.T) {
		e := newMailApp(t)
		m1 := seed(t, e, &mail.Message{Kind: mail.KindNote, From: agentParty("a"), To: agentParty("plan"), Body: "one"})
		m2 := seed(t, e, &mail.Message{Kind: mail.KindQuestion, From: agentParty("b"), To: agentParty("plan"), Body: "two"})
		m3 := seed(t, e, &mail.Message{Kind: mail.KindNote, From: agentParty("b"), To: agentParty("plan"), Body: "three"})
		ids := func(args ...string) []any {
			code, out := runMail(t, e, append([]string{"inbox", "--no-mark-read", "--all"}, args...)...)
			require.Equal(t, exitOK, code, e.stderr.String())
			var got []any
			for _, m := range inboxMessages(t, out) {
				got = append(got, m["id"])
			}
			return got
		}
		assert.Equal(t, []any{m2.ID, m3.ID}, ids("--from", "b"))
		assert.Equal(t, []any{m2.ID}, ids("--kind", "question"))
		assert.Equal(t, []any{m1.ID, m2.ID}, ids("--kind", "question", "--kind", "note", "--limit", "2"))
		assert.Equal(t, []any{m2.ID}, ids("--id", m2.ID))
		assert.Equal(t, []any{m3.ID}, ids("--thread", m3.Thread))
		assert.Equal(t, []any{m3.ID}, ids("--since-seq", "2"))
		_, out := runMail(t, e, "inbox", "--no-mark-read", "--all", "--limit", "2")
		assert.Equal(t, true, out["more"])
		assert.InDelta(t, float64(m2.Seq), out["next_seq"], 0)
	})
	t.Run("--open lists the open questions to the caller, read or not", func(t *testing.T) {
		e := newMailApp(t)
		open := seed(t, e, &mail.Message{Kind: mail.KindQuestion, From: agentParty("a"), To: agentParty("plan"), Body: "open"})
		done := seed(t, e, &mail.Message{Kind: mail.KindQuestion, From: agentParty("a"), To: agentParty("plan"), Body: "done"})
		seed(t, e, &mail.Message{Kind: mail.KindNote, From: agentParty("a"), To: agentParty("plan"), Body: "note"})
		code, _ := runMail(t, e, "reply", done.ID, "ok")
		require.Equal(t, exitOK, code, e.stderr.String())
		code, _ = runMail(t, e, "inbox")
		require.Equal(t, exitOK, code, e.stderr.String())
		code, out := runMail(t, e, "inbox", "--open")
		require.Equal(t, exitOK, code, e.stderr.String())
		msgs := inboxMessages(t, out)
		require.Len(t, msgs, 1)
		assert.Equal(t, open.ID, msgs[0]["id"])
	})
	t.Run("--child lists a descendant's mail, and only a descendant's", func(t *testing.T) {
		e := newMailApp(t)
		seed(t, e, &mail.Message{Kind: mail.KindNote, From: agentParty("a1"), To: agentParty("a"), Body: "child to its parent"})
		seed(t, e, &mail.Message{Kind: mail.KindNote, From: agentParty("a"), To: agentParty("boss"), Body: "a to boss"})
		seed(t, e, &mail.Message{Kind: mail.KindNote, From: agentParty("b"), To: agentParty("plan"), Body: "b to me"})
		code, out := runMail(t, e, "inbox", "--child", "a")
		require.Equal(t, exitOK, code, e.stderr.String())
		var bodies []any
		for _, m := range inboxMessages(t, out) {
			bodies = append(bodies, m["body"])
		}
		assert.Equal(t, []any{"child to its parent", "a to boss"}, bodies)
		for _, id := range []string{"other", "boss", "plan", "nobody"} {
			code, _ = runMail(t, e, "inbox", "--child", id)
			assert.Equal(t, exitRefused, code, id)
			assert.Equal(t, "not_in_tree", mailErrCode(t, e), id)
		}
	})
	t.Run("--child does not mark the child's mail read", func(t *testing.T) {
		e := newMailApp(t)
		m := seed(t, e, &mail.Message{Kind: mail.KindNote, From: agentParty("a1"), To: agentParty("a"), Body: "x"})
		code, _ := runMail(t, e, "inbox", "--child", "a")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, mail.StateQueued, stateOf(t, e, m.ID))
	})
	t.Run("--child leaves a message the child sent to the caller unread too", func(t *testing.T) {
		e := newMailApp(t)
		m := seed(t, e, &mail.Message{Kind: mail.KindNote, From: agentParty("a"), To: agentParty("plan"), Body: "x"})
		code, out := runMail(t, e, "inbox", "--child", "a")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Len(t, inboxMessages(t, out), 1)
		assert.Equal(t, mail.StateQueued, stateOf(t, e, m.ID))
	})
	t.Run("a thread or id of someone else's mail is not listed", func(t *testing.T) {
		e := newMailApp(t)
		m := seed(t, e, &mail.Message{Kind: mail.KindNote, From: agentParty("a"), To: agentParty("a1"), Body: "private"})
		_, out := runMail(t, e, "inbox", "--all", "--id", m.ID)
		assert.Empty(t, inboxMessages(t, out))
		_, out = runMail(t, e, "inbox", "--all", "--thread", m.Thread)
		assert.Empty(t, inboxMessages(t, out))
	})
	t.Run("an empty inbox prints an empty list", func(t *testing.T) {
		e := newMailApp(t)
		code, out := runMail(t, e, "inbox")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, []any{}, out["messages"])
		assert.Equal(t, false, out["more"])
		assert.InDelta(t, 0, out["next_seq"], 0)
		assert.Equal(t, []any{}, out["warnings"])
	})
	t.Run("--wait returns as soon as a message arrives", func(t *testing.T) {
		e := newMailApp(t)
		go func() {
			time.Sleep(60 * time.Millisecond)
			_, err := e.app.mail.Append(context.Background(), mailRoot, mail.Message{Kind: mail.KindNote, From: agentParty("a"), To: agentParty("plan"), Body: "late"})
			assert.NoError(t, err)
		}()
		start := time.Now()
		code, out := runMail(t, e, "inbox", "--wait", "30s")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Less(t, time.Since(start), 10*time.Second)
		msgs := inboxMessages(t, out)
		require.Len(t, msgs, 1)
		assert.Equal(t, "late", msgs[0]["body"])
	})
	t.Run("--wait that times out prints an empty list with exit 0", func(t *testing.T) {
		e := newMailApp(t)
		code, out := runMail(t, e, "inbox", "--wait", "40ms")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Empty(t, inboxMessages(t, out))
	})
	t.Run("--wait over an hour is a usage error", func(t *testing.T) {
		e := newMailApp(t)
		code, _ := runMail(t, e, "inbox", "--wait", "61m")
		assert.Equal(t, exitUsage, code)
		assert.Equal(t, "usage", mailErrCode(t, e))
	})
	t.Run("a negative --limit or --since-seq is a usage error", func(t *testing.T) {
		e := newMailApp(t)
		code, _ := runMail(t, e, "inbox", "--limit", "-1")
		assert.Equal(t, exitUsage, code)
		code, _ = runMail(t, e, "inbox", "--since-seq", "-1")
		assert.Equal(t, exitUsage, code)
	})
}

func TestMachineMail_registered(t *testing.T) {
	app, _, _ := newTestApp()
	var names []string
	for _, sub := range app.newMachineCmd().Commands() {
		names = append(names, sub.Name())
	}
	for _, want := range []string{"send", "ask", "reply", "inbox"} {
		assert.Contains(t, names, want)
	}
}

// pagedMail is a mailStore holding n messages, which answers a query like the
// real store: the oldest 1000 after AfterSeq.
type pagedMail struct {
	mailStore
	n int
}

func (p pagedMail) Query(_ context.Context, _ string, q mail.Query) ([]mail.Entry, error) { //nolint:gocritic // hugeParam: the mailStore signature.
	var out []mail.Entry
	for seq := q.AfterSeq + 1; seq <= int64(p.n) && len(out) < q.Limit; seq++ {
		var e mail.Entry
		e.ID, e.Seq = fmt.Sprintf("m-%d", seq), seq
		out = append(out, e)
	}
	return out, nil
}

func TestMachineMail_queryAll(t *testing.T) {
	t.Run("asks again after the last of each page of 1000", func(t *testing.T) {
		app, _, _ := newTestApp()
		app.mail = pagedMail{n: 2500}
		got, err := app.queryAll(t.Context(), "boss", &mail.Query{})
		require.NoError(t, err)
		require.Len(t, got, 2500)
		assert.Equal(t, int64(2500), got[2499].Seq)
	})
	t.Run("a page of exactly 1000 is followed by an empty one", func(t *testing.T) {
		app, _, _ := newTestApp()
		app.mail = pagedMail{n: 1000}
		got, err := app.queryAll(t.Context(), "boss", &mail.Query{})
		require.NoError(t, err)
		assert.Len(t, got, 1000)
	})
}
