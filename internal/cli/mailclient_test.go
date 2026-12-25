package cli

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/daemon"
	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// downMailApp is a mail app with no daemon: nothing listens on its socket and
// autostart is off.
func downMailApp(t *testing.T) *mockedApp {
	t.Helper()
	e, _ := newDaemonlessMailApp(t)
	return e
}

// requireNoMailStore fails when anything under root is a mail directory or a
// mail log: the mailbox lives at <state>/<root>/mail/log.jsonl, so a plain
// stat of <state>/mail would pass whatever the code wrote.
func requireNoMailStore(t *testing.T, root string) {
	t.Helper()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if (d.IsDir() && d.Name() == "mail") || d.Name() == "log.jsonl" {
			t.Errorf("nothing may be written when the daemon is down, found %s", path)
		}
		return nil
	})
	require.NoError(t, err)
}

// mailErrBody is the details of the JSON error on stderr.
func mailErrBody(t *testing.T, e *mockedApp) map[string]any {
	t.Helper()
	out := jsonObjectOf(t, e.stderr.String())
	return jsonObject(t, out["error"])
}

func TestMailclient_daemonDown(t *testing.T) {
	verbs := map[string][]string{
		"send":       {"send", "a", "hello"},
		"ask":        {"ask", "a", "which one?"},
		"ask --wait": {"ask", "a", "which one?", "--wait", "1s"},
		"reply":      {"reply", "m-1", "yes"},
		"inbox":      {"inbox"},
		"inbox wait": {"inbox", "--wait", "1s"},
	}
	for name, args := range verbs {
		t.Run(name+" fails with daemon_unavailable, the hint, and writes no mail directory", func(t *testing.T) {
			e := downMailApp(t)
			code, _ := runMail(t, e, args...)
			require.Equal(t, exitFailed, code, e.stderr.String())
			assert.Equal(t, "daemon_unavailable", mailErrCode(t, e))
			assert.Contains(t, e.stderr.String(), "the ws daemon is not running; ask the person to start it (the desktop app does), then retry; nothing was stored")
			details := mailErrBody(t, e)["details"]
			assert.Contains(t, jsonObject(t, details), "socket")
			assert.Contains(t, jsonObject(t, details), "log")
			requireNoMailStore(t, e.app.paths.State)
		})
	}
}

// flakyMail is the daemon's client with its connection cut: the first drops
// calls reach the daemon, which stores what they carry, and then fail as a
// daemon that died before it answered would.
type flakyMail struct {
	mailClient
	drops int
	waits bool // cut MailWait too
	calls int
}

var errDropped = errors.New("calling the daemon: EOF")

func (f *flakyMail) MailSend(ctx context.Context, r mailapi.SendRequest) (mailapi.Sent, error) { //nolint:gocritic // hugeParam: the mailClient signature.
	f.calls++
	sent, err := f.mailClient.MailSend(ctx, r)
	if err == nil && f.calls <= f.drops {
		return mailapi.Sent{}, errDropped
	}
	return sent, err
}

func (f *flakyMail) MailWait(ctx context.Context, r mailapi.WaitRequest) (mailapi.Waited, error) {
	if f.waits {
		return mailapi.Waited{}, errDropped
	}
	return f.mailClient.MailWait(ctx, r)
}

// flaky makes e's verbs go through a flakyMail over the real daemon, and
// records each pause the retry makes.
func flaky(t *testing.T, e *mockedApp, f *flakyMail) *[]time.Duration {
	t.Helper()
	dialReal := e.app.dialMail
	e.app.dialMail = func(ctx context.Context, autostart bool) (mailClient, error) {
		c, err := dialReal(ctx, autostart)
		if err != nil {
			return nil, err
		}
		f.mailClient = c
		return f, nil
	}
	var pauses []time.Duration
	e.app.pause = func(_ context.Context, d time.Duration) { pauses = append(pauses, d) }
	return &pauses
}

func TestMailclient_retryByKey(t *testing.T) {
	t.Run("a connection lost after the request is retried with the same key: one message, duplicate true", func(t *testing.T) {
		e := newMailApp(t)
		f := &flakyMail{drops: 1}
		pauses := flaky(t, e, f)
		code, out := runMail(t, e, "send", "a", "hello")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, true, out["duplicate"])
		assert.Len(t, storedAll(t, e), 1)
		assert.Equal(t, 2, f.calls)
		assert.Equal(t, []time.Duration{time.Second}, *pauses)
	})
	t.Run("three drops are survived", func(t *testing.T) {
		e := newMailApp(t)
		f := &flakyMail{drops: 3}
		pauses := flaky(t, e, f)
		code, out := runMail(t, e, "send", "a", "hello")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, true, out["duplicate"])
		assert.Len(t, storedAll(t, e), 1)
		assert.Equal(t, []time.Duration{time.Second, time.Second, time.Second}, *pauses, "three retries over three seconds")
	})
	t.Run("a daemon that stays away is daemon_unavailable with the key and the may-have-been-stored hint", func(t *testing.T) {
		e := newMailApp(t)
		f := &flakyMail{drops: 99}
		flaky(t, e, f)
		code, _ := runMail(t, e, "send", "a", "hello", "--idempotency-key", "k-1")
		require.Equal(t, exitFailed, code)
		assert.Equal(t, "daemon_unavailable", mailErrCode(t, e))
		assert.Equal(t, 4, f.calls, "the request and three retries")
		body := mailErrBody(t, e)
		assert.Equal(t, "k-1", jsonObject(t, body["details"])["idempotency_key"])
		assert.Contains(t, body["message"], "the message may have been stored; run ws machine inbox --all or retry with --idempotency-key k-1")
		assert.Len(t, storedAll(t, e), 1, "stored once, whatever the retries")
	})
	t.Run("a send with no key gets one of its own, the same on every retry", func(t *testing.T) {
		var keys []string
		e := newMailApp(t)
		dialReal := e.app.dialMail
		e.app.pause = func(context.Context, time.Duration) {}
		e.app.dialMail = func(ctx context.Context, autostart bool) (mailClient, error) {
			c, err := dialReal(ctx, autostart)
			if err != nil {
				return nil, err
			}
			return &mailClientMock{
				MailSendFunc: func(ctx context.Context, r mailapi.SendRequest) (mailapi.Sent, error) {
					keys = append(keys, r.IdempotencyKey)
					if len(keys) == 1 {
						return mailapi.Sent{}, errDropped
					}
					return c.MailSend(ctx, r)
				},
			}, nil
		}
		code, _ := runMail(t, e, "send", "a", "hello")
		require.Equal(t, exitOK, code, e.stderr.String())
		require.Len(t, keys, 2)
		assert.NotEmpty(t, keys[0])
		assert.Equal(t, keys[0], keys[1])
	})
	t.Run("an answer from the daemon is not retried", func(t *testing.T) {
		e := newMailApp(t)
		var calls int
		dialReal := e.app.dialMail
		e.app.dialMail = func(ctx context.Context, autostart bool) (mailClient, error) {
			c, err := dialReal(ctx, autostart)
			if err != nil {
				return nil, err
			}
			return &mailClientMock{MailSendFunc: func(ctx context.Context, r mailapi.SendRequest) (mailapi.Sent, error) {
				calls++
				return c.MailSend(ctx, r)
			}}, nil
		}
		code, _ := runMail(t, e, "send", "other", "hello")
		assert.Equal(t, exitRefused, code)
		assert.Equal(t, "not_in_tree", mailErrCode(t, e))
		assert.Equal(t, 1, calls)
	})
	for name, giveUp := range map[string]error{"context.DeadlineExceeded": context.DeadlineExceeded, "context.Canceled": context.Canceled} {
		t.Run("a caller that gave up with "+name+" is not retried and is not daemon_unavailable", func(t *testing.T) {
			e := newMailApp(t)
			var calls int
			e.app.pause = func(context.Context, time.Duration) {}
			e.app.dialMail = func(context.Context, bool) (mailClient, error) {
				return &mailClientMock{MailSendFunc: func(context.Context, mailapi.SendRequest) (mailapi.Sent, error) {
					calls++
					return mailapi.Sent{}, giveUp
				}}, nil
			}
			code, _ := runMail(t, e, "send", "a", "hello")
			assert.NotEqual(t, exitOK, code)
			assert.NotEqual(t, "daemon_unavailable", mailErrCode(t, e))
			assert.Equal(t, 1, calls)
		})
	}
	t.Run("a reply and an ask are retried by key too", func(t *testing.T) {
		e := newMailApp(t)
		q := seed(t, e, &mail.Message{Kind: mail.KindQuestion, From: agentParty("a"), To: agentParty("plan"), Body: "which?"})
		var replies, asks []string
		dialReal := e.app.dialMail
		e.app.pause = func(context.Context, time.Duration) {}
		e.app.dialMail = func(ctx context.Context, autostart bool) (mailClient, error) {
			c, err := dialReal(ctx, autostart)
			if err != nil {
				return nil, err
			}
			return &mailClientMock{
				MailReplyFunc: func(ctx context.Context, r mailapi.ReplyRequest) (mailapi.Sent, error) {
					replies = append(replies, r.IdempotencyKey)
					if len(replies) == 1 {
						_, _ = c.MailReply(ctx, r)
						return mailapi.Sent{}, errDropped
					}
					return c.MailReply(ctx, r)
				},
				MailAskFunc: func(ctx context.Context, r mailapi.AskRequest) (mailapi.Sent, error) {
					asks = append(asks, r.IdempotencyKey)
					if len(asks) == 1 {
						_, _ = c.MailAsk(ctx, r)
						return mailapi.Sent{}, errDropped
					}
					return c.MailAsk(ctx, r)
				},
			}, nil
		}
		code, out := runMail(t, e, "reply", q.ID, "this one")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, true, out["duplicate"])
		code, out = runMail(t, e, "ask", "a", "again?")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, true, out["duplicate"])
		require.Len(t, replies, 2)
		assert.NotEmpty(t, replies[0])
		assert.Equal(t, replies[0], replies[1])
		require.Len(t, asks, 2)
		assert.Equal(t, asks[0], asks[1])
	})
}

func TestMailclient_waitLosesTheDaemon(t *testing.T) {
	t.Run("ask --wait prints the id of the stored question when the daemon goes away", func(t *testing.T) {
		e := newMailApp(t)
		flaky(t, e, &flakyMail{waits: true})
		code, _ := runMail(t, e, "ask", "a", "which?", "--wait", "1m")
		require.Equal(t, exitFailed, code)
		assert.Equal(t, "daemon_unavailable", mailErrCode(t, e))
		stored := storedAll(t, e)
		require.Len(t, stored, 1)
		body := mailErrBody(t, e)
		assert.Equal(t, stored[0].ID, jsonObject(t, body["details"])["id"])
		assert.Contains(t, body["message"], stored[0].ID)
	})
	t.Run("inbox --wait that loses the daemon is daemon_unavailable and is not retried", func(t *testing.T) {
		e := newMailApp(t)
		var calls int
		dialReal := e.app.dialMail
		e.app.dialMail = func(ctx context.Context, autostart bool) (mailClient, error) {
			c, err := dialReal(ctx, autostart)
			if err != nil {
				return nil, err
			}
			return &mailClientMock{MailInboxFunc: func(context.Context, mailapi.InboxRequest) (mailapi.Inbox, error) {
				calls++
				_ = c
				return mailapi.Inbox{}, errDropped
			}}, nil
		}
		code, _ := runMail(t, e, "inbox", "--wait", "1m")
		require.Equal(t, exitFailed, code)
		assert.Equal(t, "daemon_unavailable", mailErrCode(t, e))
		assert.Equal(t, 1, calls)
	})
	for name, giveUp := range map[string]error{"context.DeadlineExceeded": context.DeadlineExceeded, "context.Canceled": context.Canceled} {
		t.Run("inbox --wait that gives up with "+name+" is not daemon_unavailable and is not retried", func(t *testing.T) {
			e := newMailApp(t)
			var calls int
			e.app.dialMail = func(context.Context, bool) (mailClient, error) {
				return &mailClientMock{MailInboxFunc: func(context.Context, mailapi.InboxRequest) (mailapi.Inbox, error) {
					calls++
					return mailapi.Inbox{}, giveUp
				}}, nil
			}
			runMail(t, e, "inbox", "--wait", "1m")
			assert.NotEqual(t, "daemon_unavailable", mailErrCode(t, e))
			assert.Equal(t, 1, calls)
		})
	}
}

func TestMailclient_personVerbsDaemonDown(t *testing.T) {
	for name, args := range map[string][]string{
		"send":  {"message", "send", "a", "hello"},
		"list":  {"message", "list"},
		"reply": {"message", "reply", "m-1", "yes"},
	} {
		t.Run("ws message "+name+" fails with daemon_unavailable and writes nothing", func(t *testing.T) {
			e, _ := newDaemonlessMailApp(t)
			e.stdout.Reset()
			e.stderr.Reset()
			e.app.getwd = func() (string, error) { return "/elsewhere", nil }
			e.store.ContainingFunc = func(string) (workspace.Workspace, error) { return workspace.Workspace{}, workspace.ErrNotFound }
			code := runMachine(t, e, append(args, "--json")...)
			require.Equal(t, exitFailed, code, e.stderr.String())
			assert.Equal(t, "daemon_unavailable", mailErrCode(t, e))
			assert.Contains(t, e.stderr.String(), "nothing was stored")
			requireNoMailStore(t, e.app.paths.State)
		})
	}
}

func TestMailclient_requests(t *testing.T) {
	t.Run("inbox asks for 200 messages by default, as it always listed, and marks them read", func(t *testing.T) {
		e := newMailApp(t)
		var got mailapi.InboxRequest
		e.app.dialMail = func(context.Context, bool) (mailClient, error) {
			return &mailClientMock{MailInboxFunc: func(_ context.Context, r mailapi.InboxRequest) (mailapi.Inbox, error) {
				got = r
				return mailapi.Inbox{}, nil
			}}, nil
		}
		code, _ := runMail(t, e, "inbox")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, 200, got.Limit)
		assert.True(t, got.MarkRead)
		assert.Equal(t, mailapi.Caller{Kind: mailapi.KindAgent, Workspace: "plan"}, got.Caller)
		code, _ = runMail(t, e, "inbox", "--limit", "7", "--no-mark-read", "--wait", "2s")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, 7, got.Limit)
		assert.False(t, got.MarkRead)
		assert.Equal(t, int64(2000), got.WaitMS)
	})
}

// TestMailclient_dialAutostartGate runs the real dial with no daemon: it must
// not start one when WS_DAEMON_AUTOSTART=0 or when the caller asks for none,
// and it must fail with daemon_unavailable.
func TestMailclient_dialAutostartGate(t *testing.T) {
	for name, autostart := range map[string]bool{
		"WS_DAEMON_AUTOSTART=0 with autostart asked for": true,
		"autostart not asked for (the unread hint)":      false,
	} {
		t.Run(name+" is daemon_unavailable and spawns nothing", func(t *testing.T) {
			e := downMailApp(t) // its environ has WS_DAEMON_AUTOSTART=0
			if !autostart {
				e.app.environ = e.app.environ[:1] // XDG_RUNTIME_DIR only: the argument alone gates
			}
			client, err := e.app.dialMailDaemon(t.Context(), autostart)
			require.Nil(t, client)
			ce, ok := errors.AsType[*cliError](err)
			require.True(t, ok, "%v", err)
			assert.Equal(t, codeDaemonUnavailable, ce.code)
			paths := e.app.daemonPaths()
			assert.Equal(t, paths.Socket, ce.details["socket"])
			assert.Equal(t, paths.Log, ce.details["log"])
			assert.Contains(t, err.Error(), "the ws daemon is not running; ask the person to start it")
			assert.NoFileExists(t, paths.Socket)
			assert.NoFileExists(t, paths.Log)
			requireNoMailStore(t, e.app.paths.State)
		})
	}
}

// TestMailclient_feedCall is the feed's read through callMail: a read is never
// sent again, and a refusal keeps its code.
func TestMailclient_feedCall(t *testing.T) {
	t.Run("a feed read that loses the daemon is daemon_unavailable after one call", func(t *testing.T) {
		e := newMailApp(t)
		var calls int
		e.app.dialMail = func(context.Context, bool) (mailClient, error) {
			return &mailClientMock{MailFeedFunc: func(context.Context, mailapi.FeedRequest) (mailapi.Feed, error) {
				calls++
				return mailapi.Feed{}, errDropped
			}}, nil
		}
		_, err := callMail(t.Context(), e.app, mailCall{}, func(c mailClient) (mailapi.Feed, error) {
			return c.MailFeed(t.Context(), mailapi.FeedRequest{Caller: personCaller(), WaitMS: 25000})
		})
		ce, ok := errors.AsType[*cliError](err)
		require.True(t, ok, "%v", err)
		assert.Equal(t, codeDaemonUnavailable, ce.code)
		assert.Equal(t, 1, calls)
	})
	t.Run("a refusal of the daemon keeps its code and is not retried", func(t *testing.T) {
		e := newMailApp(t)
		var calls int
		e.app.dialMail = func(context.Context, bool) (mailClient, error) {
			return &mailClientMock{MailItemFunc: func(context.Context, mailapi.ItemRequest) (mailapi.FeedItem, error) {
				calls++
				return mailapi.FeedItem{}, &daemon.RemoteError{Code: mailapi.CodePersonOnly, Message: "only a person may read the feed"}
			}}, nil
		}
		_, err := callMail(t.Context(), e.app, mailCall{}, func(c mailClient) (mailapi.FeedItem, error) {
			return c.MailItem(t.Context(), mailapi.ItemRequest{Caller: personCaller(), ID: "m-1"})
		})
		require.Error(t, err)
		assert.Equal(t, 1, calls)
		assert.Contains(t, err.Error(), "only a person may read the feed")
	})
}
