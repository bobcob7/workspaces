package cli

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
)

func TestNormalizeWait(t *testing.T) {
	ask := func(rest ...string) []string { return append([]string{"machine", "ask", "parent"}, rest...) }
	for _, tc := range []struct {
		name     string
		in, want []string
	}{
		{"--wait last", ask("x", "--wait"), ask("x", "--wait=forever")},
		{"--wait 5m", ask("--wait", "5m", "x"), ask("--wait=5m", "x")},
		{"--wait=5m", ask("--wait=5m", "x"), ask("--wait=5m", "x")},
		{"--wait Text", ask("--wait", "Text"), ask("--wait=forever", "Text")},
		{"--wait --option Yes", ask("--wait", "--option", "Yes"), ask("--wait=forever", "--option", "Yes")},
		{"--option --wait", ask("--option", "--wait"), ask("--option", "--wait")},
		{"--subject --wait x", ask("--subject", "--wait", "x"), ask("--subject", "--wait", "x")},
		{"-- --wait", ask("--", "--wait"), ask("--", "--wait")},
		{
			"global flags before and between",
			[]string{"--config-dir", "d", "machine", "--json", "ask", "a", "--wait"},
			[]string{"--config-dir", "d", "machine", "--json", "ask", "a", "--wait=forever"},
		},
		{"another command", []string{"machine", "inbox", "--wait"}, []string{"machine", "inbox", "--wait"}},
		{"ask as a target", []string{"machine", "send", "ask", "--wait"}, []string{"machine", "send", "ask", "--wait"}},
		{"no arguments", nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, normalizeWait(tc.in))
		})
	}
}

// fakeWait is an app whose daemon is a mock: MailAsk stores nothing and
// MailWait is wait. Pauses advance its clock instead of sleeping.
type fakeWait struct {
	*mockedApp
	client  *mailClientMock
	elapsed time.Duration
	// downUntil is the elapsed time before which the daemon can't be dialed.
	downUntil time.Duration
}

func newFakeWait(t *testing.T, wait func(context.Context, mailapi.WaitRequest) (mailapi.Waited, error)) *fakeWait {
	t.Helper()
	e, _ := newDaemonlessMailApp(t)
	f := &fakeWait{mockedApp: e}
	f.client = &mailClientMock{
		MailAskFunc: func(context.Context, mailapi.AskRequest) (mailapi.Sent, error) {
			return mailapi.Sent{ID: "m-1", Kind: mail.KindQuestion, State: mail.StateQueued}, nil
		},
		MailWaitFunc: wait,
		MailInboxFunc: func(context.Context, mailapi.InboxRequest) (mailapi.Inbox, error) {
			return mailapi.Inbox{}, nil
		},
	}
	start := time.Now()
	e.app.now = func() time.Time { return start.Add(f.elapsed) }
	e.app.pause = func(_ context.Context, d time.Duration) { f.elapsed += d }
	e.app.dialMail = func(context.Context, bool) (mailClient, error) {
		if f.elapsed < f.downUntil {
			return nil, newError(codeDaemonUnavailable, errors.New("down"))
		}
		return f.client, nil
	}
	return f
}

func TestMailWait_forever(t *testing.T) {
	answered := mailapi.Waited{Entry: &mailapi.Entry{ID: "m-2", Kind: mail.KindAnswer, Body: "v2"}}
	t.Run("asks again after each call that times out", func(t *testing.T) {
		calls := 0
		f := newFakeWait(t, func(_ context.Context, r mailapi.WaitRequest) (mailapi.Waited, error) {
			assert.Equal(t, mail.MaxAskWait.Milliseconds(), r.WaitMS)
			calls++
			if calls < 3 {
				return mailapi.Waited{TimedOut: true}, nil
			}
			return answered, nil
		})
		code, out := runMail(t, f.mockedApp, "ask", "parent", "--wait", "x?")
		require.Equal(t, exitOK, code, f.stderr.String())
		assert.Equal(t, "v2", jsonObject(t, out["answer"])["body"])
		assert.Equal(t, false, out["timed_out"])
		assertNullFields(t, out, "closed")
		assert.Equal(t, 3, calls)
	})
	for _, closed := range []string{"withdrawn", "expired"} {
		t.Run("a "+closed+" question ends the wait after one call", func(t *testing.T) {
			var f *fakeWait
			f = newFakeWait(t, func(context.Context, mailapi.WaitRequest) (mailapi.Waited, error) {
				if len(f.client.MailWaitCalls()) > 1 {
					return mailapi.Waited{}, errors.New("asked twice")
				}
				return mailapi.Waited{TimedOut: true, Closed: closed}, nil
			})
			code, out := runMail(t, f.mockedApp, "ask", "parent", "--wait", "x?")
			require.Equal(t, exitOK, code, f.stderr.String())
			assert.Equal(t, closed, out["closed"])
			assert.Nil(t, out["answer"])
			assert.Equal(t, false, out["timed_out"])
			assert.Len(t, f.client.MailWaitCalls(), 1)
		})
	}
	for _, closed := range []string{"withdrawn", "expired"} {
		t.Run("a "+closed+" question has not timed out before --wait DUR passed", func(t *testing.T) {
			f := newFakeWait(t, func(context.Context, mailapi.WaitRequest) (mailapi.Waited, error) {
				return mailapi.Waited{TimedOut: true, Closed: closed}, nil
			})
			code, out := runMail(t, f.mockedApp, "ask", "parent", "--wait=5m", "x?")
			require.Equal(t, exitOK, code, f.stderr.String())
			assert.Equal(t, closed, out["closed"])
			assert.Nil(t, out["answer"])
			assert.Equal(t, false, out["timed_out"])
		})
	}
	t.Run("the daemon going away for 30 s, then answering, prints the answer", func(t *testing.T) {
		var f *fakeWait
		f = newFakeWait(t, func(context.Context, mailapi.WaitRequest) (mailapi.Waited, error) {
			if f.downUntil == 0 {
				f.downUntil = 30 * time.Second
				return mailapi.Waited{}, errors.New("connection reset")
			}
			return answered, nil
		})
		code, out := runMail(t, f.mockedApp, "ask", "parent", "--wait", "x?")
		require.Equal(t, exitOK, code, f.stderr.String())
		assert.Equal(t, "v2", jsonObject(t, out["answer"])["body"])
		assert.Equal(t, 30*time.Second, f.elapsed)
	})
	t.Run("the 10 minutes are for each outage, not the whole wait", func(t *testing.T) {
		var f *fakeWait
		calls := 0
		f = newFakeWait(t, func(context.Context, mailapi.WaitRequest) (mailapi.Waited, error) {
			calls++
			switch calls {
			case 1, 3:
				f.downUntil = f.elapsed + 6*time.Minute
				return mailapi.Waited{}, errors.New("connection reset")
			case 2:
				return mailapi.Waited{TimedOut: true}, nil
			}
			return answered, nil
		})
		code, out := runMail(t, f.mockedApp, "ask", "parent", "--wait", "x?")
		require.Equal(t, exitOK, code, f.stderr.String())
		assert.Equal(t, "v2", jsonObject(t, out["answer"])["body"])
		assert.Equal(t, 12*time.Minute, f.elapsed)
	})
	t.Run("a daemon gone for 10 minutes is daemon_unavailable", func(t *testing.T) {
		var f *fakeWait
		f = newFakeWait(t, func(context.Context, mailapi.WaitRequest) (mailapi.Waited, error) {
			f.downUntil = time.Hour
			return mailapi.Waited{}, errors.New("connection reset")
		})
		code, _ := runMail(t, f.mockedApp, "ask", "parent", "--wait", "x?")
		assert.Equal(t, exitFailed, code)
		assert.Equal(t, "daemon_unavailable", mailErrCode(t, f.mockedApp))
		assert.Contains(t, f.stderr.String(), "m-1")
		assert.Equal(t, 10*time.Minute, f.elapsed)
	})
}

// waitForQuestion is the one question in e's mailbox, once it is there.
func waitForQuestion(t *testing.T, e *mockedApp) mail.Entry {
	t.Helper()
	var out mail.Entry
	require.Eventually(t, func() bool {
		qs, err := e.mail.Query(context.Background(), mailRoot, mail.Query{Kinds: []mail.Kind{mail.KindQuestion}})
		if err != nil || len(qs) != 1 {
			return false
		}
		out = qs[0]
		return true
	}, 5*time.Second, 5*time.Millisecond)
	return out
}

func TestMailWait_daemon(t *testing.T) {
	t.Run("a bare --wait returns the answer when it arrives", func(t *testing.T) {
		e := newMailApp(t)
		done := make(chan int, 1)
		go func() {
			done <- runMachine(t, e, "machine", "ask", "parent", "--wait", "v1 or v2?")
		}()
		q := waitForQuestion(t, e)
		seed(t, e, &mail.Message{Kind: mail.KindAnswer, From: agentParty("boss"), To: agentParty("plan"), ReplyTo: q.ID, Thread: q.Thread, Body: "v2"})
		select {
		case code := <-done:
			require.Equal(t, exitOK, code, e.stderr.String())
		case <-time.After(5 * time.Second):
			t.Fatal("the wait didn't end")
		}
		out := jsonObjectOf(t, e.stdout.String())
		assert.Equal(t, "v2", jsonObject(t, out["answer"])["body"])
		assert.Equal(t, "answered", out["state"])
	})
	t.Run("Ctrl-C ends the wait at once and the question stays open", func(t *testing.T) {
		e := newMailApp(t)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan int, 1)
		go func() {
			done <- e.app.execute(ctx, e.app.newRootCmd(), []string{"machine", "ask", "parent", "--wait", "x?"}) //nolint:contextcheck // commands read ctx from cmd.Context().
		}()
		q := waitForQuestion(t, e)
		cancel()
		select {
		case code := <-done:
			assert.Equal(t, exitFailed, code)
		case <-time.After(5 * time.Second):
			t.Fatal("the wait didn't end")
		}
		assert.Equal(t, mail.StateQueued, stateOf(t, e, q.ID))
	})
}

func TestMailWait_flag(t *testing.T) {
	t.Run("--wait=Text is still a usage error", func(t *testing.T) {
		e := newMailApp(t)
		code, _ := runMail(t, e, "ask", "parent", "--wait=Text", "x?")
		assert.Equal(t, exitUsage, code)
		assert.Empty(t, storedAll(t, e))
	})
}
