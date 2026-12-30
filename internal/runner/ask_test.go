package runner

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/llm"
	"github.com/bobcob7/workspaces/internal/mail"
)

var (
	askBoss = mail.Party{Kind: mail.PartyAgent, Workspace: "boss-1"}
	askKid  = mail.Party{Kind: mail.PartyAgent, Workspace: "kid-1"}
)

// askMail is a mailClientMock whose Inbox lists nothing on the first look and
// arrives on every poll after it; Ask stores an open question.
func askMail(arrives ...mail.Entry) *mailClientMock {
	return &mailClientMock{
		InboxFunc: func(_ context.Context, _ int64, wait time.Duration) ([]mail.Entry, error) {
			if wait == 0 {
				return nil, nil
			}
			return arrives, nil
		},
		AskFunc:       func(context.Context, string, string, string, []string) (bool, error) { return true, nil },
		SendFunc:      func(context.Context, string, string, string) error { return nil },
		DeliveredFunc: func(context.Context, string) error { return nil },
	}
}

func askSession(t *testing.T, client mailClient, mutate func(*Run)) *session {
	t.Helper()
	files, workspace := newRunFixture(t, "http://gpu.example", mutate)
	return inboxSession(t, files, workspace, client)
}

func askKey(s *session, question string, n int) string {
	return fmt.Sprintf("ask:%x:%d", sha256.Sum256([]byte(s.run.Session+"\x00"+question)), n)
}

func TestSession_Ask(t *testing.T) {
	t.Parallel()
	for _, kind := range []mail.Kind{mail.KindAnswer, mail.KindInstruction} {
		t.Run("stores the question and returns when an "+string(kind)+" arrives, leaving it for the inbox", func(t *testing.T) {
			t.Parallel()
			client := askMail(fakeEntry(4, askBoss, kind))
			s := askSession(t, client, nil)
			waited, err := s.Ask(t.Context(), "which?", []string{"a", "b"})
			require.NoError(t, err)
			assert.Positive(t, waited)
			require.Len(t, client.AskCalls(), 1)
			got := client.AskCalls()[0]
			assert.Equal(t, "person", got.To)
			assert.Equal(t, "which?", got.Question)
			assert.Equal(t, []string{"a", "b"}, got.Options)
			assert.Equal(t, askKey(s, "which?", 1), got.Key)
			polls := client.InboxCalls()
			require.Len(t, polls, 2)
			assert.Equal(t, 60*time.Second, polls[1].Wait)
			assert.Zero(t, s.mailSeq, "the message is still to be framed")
		})
	}
	t.Run("returns at once and asks nothing when mail is already there", func(t *testing.T) {
		t.Parallel()
		client := askMail()
		client.InboxFunc = func(context.Context, int64, time.Duration) ([]mail.Entry, error) {
			return []mail.Entry{fakeEntry(1, askBoss, mail.KindNote)}, nil
		}
		s := askSession(t, client, nil)
		_, err := s.Ask(t.Context(), "which?", nil)
		require.NoError(t, err)
		assert.Empty(t, client.AskCalls())
		assert.Len(t, client.InboxCalls(), 1)
	})
	t.Run("a child asks its parent", func(t *testing.T) {
		t.Parallel()
		client := askMail(fakeEntry(1, askBoss, mail.KindAnswer))
		s := askSession(t, client, func(r *Run) { r.Parent = "boss-1" })
		_, err := s.Ask(t.Context(), "which?", nil)
		require.NoError(t, err)
		require.Len(t, client.AskCalls(), 1)
		assert.Equal(t, "parent", client.AskCalls()[0].To)
	})
	t.Run("moves past mail it will not frame and goes on waiting", func(t *testing.T) {
		t.Parallel()
		client := askMail()
		client.InboxFunc = func(_ context.Context, after int64, wait time.Duration) ([]mail.Entry, error) {
			switch {
			case wait == 0:
				return nil, nil
			case after < 3:
				return []mail.Entry{fakeEntry(3, askKid, mail.KindNote)}, nil
			}
			return []mail.Entry{fakeEntry(5, askBoss, mail.KindAnswer)}, nil
		}
		s := askSession(t, client, nil)
		_, err := s.Ask(t.Context(), "which?", nil)
		require.NoError(t, err)
		polls := client.InboxCalls()
		require.Len(t, polls, 3)
		assert.Equal(t, int64(3), polls[2].AfterSeq)
		assert.Equal(t, int64(3), s.mailSeq)
	})
	t.Run("a closed question of the same text is asked anew", func(t *testing.T) {
		t.Parallel()
		client := askMail(fakeEntry(1, askBoss, mail.KindAnswer))
		client.AskFunc = func(_ context.Context, _, _, key string, _ []string) (bool, error) {
			return key[len(key)-2:] == ":3", nil
		}
		s := askSession(t, client, nil)
		_, err := s.Ask(t.Context(), "which?", nil)
		require.NoError(t, err)
		calls := client.AskCalls()
		require.Len(t, calls, 3)
		assert.Equal(t, askKey(s, "which?", 1), calls[0].Key)
		assert.Equal(t, askKey(s, "which?", 3), calls[2].Key)
	})
	t.Run("gives up after 20 closed questions", func(t *testing.T) {
		t.Parallel()
		client := askMail()
		client.AskFunc = func(context.Context, string, string, string, []string) (bool, error) { return false, nil }
		s := askSession(t, client, nil)
		_, err := s.Ask(t.Context(), "which?", nil)
		require.ErrorContains(t, err, "too often")
		assert.Len(t, client.AskCalls(), 20)
	})
	t.Run("returns a refusal without waiting", func(t *testing.T) {
		t.Parallel()
		refused := errors.New("too_many_open")
		client := askMail()
		client.AskFunc = func(context.Context, string, string, string, []string) (bool, error) { return false, refused }
		s := askSession(t, client, nil)
		_, err := s.Ask(t.Context(), "which?", nil)
		require.ErrorIs(t, err, refused)
		assert.Len(t, client.InboxCalls(), 1)
	})
	t.Run("retries a daemon that is away, with a longer pause each time up to 10 s", func(t *testing.T) {
		t.Parallel()
		polls := 0
		client := askMail()
		client.InboxFunc = func(context.Context, int64, time.Duration) ([]mail.Entry, error) {
			polls++
			// The first look and six polls fail, one succeeds empty, one fails.
			switch {
			case polls <= 7 || polls == 9:
				return nil, fmt.Errorf("%w: the ws daemon is not running", ErrMailAway)
			case polls == 8:
				return nil, nil
			}
			return []mail.Entry{fakeEntry(1, askBoss, mail.KindAnswer)}, nil
		}
		s := askSession(t, client, nil)
		var pauses []time.Duration
		s.in.Sleep = func(_ context.Context, d time.Duration) error {
			pauses = append(pauses, d)
			return nil
		}
		_, err := s.Ask(t.Context(), "which?", nil)
		require.NoError(t, err)
		sec := time.Second
		assert.Equal(t, []time.Duration{sec, 2 * sec, 4 * sec, 8 * sec, 10 * sec, 10 * sec, sec}, pauses)
		assert.Len(t, client.AskCalls(), 1)
	})
	// refusingSession is a session whose poll number n, from 1, fails with
	// polled(n); nil lists the answer.
	refusingSession := func(t *testing.T, polled func(n int) error) (*session, *int) {
		t.Helper()
		polls := 0
		client := askMail()
		client.InboxFunc = func(_ context.Context, _ int64, wait time.Duration) ([]mail.Entry, error) {
			if wait == 0 {
				return nil, nil
			}
			polls++
			if err := polled(polls); err != nil {
				return nil, err
			}
			return []mail.Entry{fakeEntry(1, askBoss, mail.KindAnswer)}, nil
		}
		s := askSession(t, client, nil)
		s.in.Sleep = func(context.Context, time.Duration) error { return nil }
		return s, &polls
	}
	t.Run("returns a refusal the daemon keeps answering with while it waits", func(t *testing.T) {
		t.Parallel()
		refused := errors.New("not_in_tree")
		s, polls := refusingSession(t, func(n int) error {
			if n > 20 {
				return nil
			}
			return refused
		})
		_, err := s.Ask(t.Context(), "which?", nil)
		require.ErrorIs(t, err, refused)
		assert.Equal(t, 3, *polls)
	})
	t.Run("counts only refusals in a row, so one cut off by a restart is waited out", func(t *testing.T) {
		t.Parallel()
		s, polls := refusingSession(t, func(n int) error {
			switch {
			case n == 3 || n == 6:
				return fmt.Errorf("%w: restarting", ErrMailAway)
			case n < 9:
				return errors.New("internal")
			}
			return nil
		})
		_, err := s.Ask(t.Context(), "which?", nil)
		require.NoError(t, err)
		assert.Equal(t, 9, *polls)
	})
	t.Run("the context ends the wait, and the wait is still reported", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(t.Context())
		client := askMail()
		client.InboxFunc = func(_ context.Context, _ int64, wait time.Duration) ([]mail.Entry, error) {
			if wait > 0 {
				time.Sleep(time.Millisecond)
				cancel()
			}
			return nil, nil
		}
		s := askSession(t, client, nil)
		waited, err := s.Ask(ctx, "which?", nil)
		require.ErrorIs(t, err, context.Canceled)
		assert.GreaterOrEqual(t, waited, time.Millisecond)
	})
}

func TestSession_hasMessage_unframable(t *testing.T) {
	t.Parallel()
	bad := fakeEntry(3, askBoss, mail.KindAnswer)
	bad.ID = "not an id"
	s := askSession(t, askMail(), nil)
	var logged bytes.Buffer
	s.log = slog.New(slog.NewTextHandler(&logged, nil))
	assert.False(t, s.hasMessage(t.Context(), []mail.Entry{bad}, []string{"boss-1"}))
	assert.Equal(t, int64(3), s.mailSeq, "it isn't listed again")
	assert.Contains(t, logged.String(), "framing a queued message failed")
	assert.Contains(t, logged.String(), "not an id")
}

func TestSession_Send(t *testing.T) {
	t.Parallel()
	t.Run("sends to the addressee with a new key each time", func(t *testing.T) {
		t.Parallel()
		client := askMail()
		s := askSession(t, client, func(r *Run) { r.Parent = "boss-1" })
		require.NoError(t, s.Send(t.Context(), "half done"))
		require.NoError(t, s.Send(t.Context(), "half done"))
		calls := client.SendCalls()
		require.Len(t, calls, 2)
		assert.Equal(t, "parent", calls[0].To)
		assert.Equal(t, "half done", calls[0].Text)
		assert.NotEqual(t, calls[0].Key, calls[1].Key)
	})
	t.Run("returns a refusal", func(t *testing.T) {
		t.Parallel()
		refused := errors.New("use_parent")
		client := askMail()
		client.SendFunc = func(context.Context, string, string, string) error { return refused }
		require.ErrorIs(t, askSession(t, client, nil).Send(t.Context(), "x"), refused)
	})
}

func TestSession_resumeSkipsTakenMessages(t *testing.T) {
	t.Parallel()
	files, workspace := newRunFixture(t, "http://gpu.example", nil)
	f := &fakeMail{}
	first := f.add(askBoss, mail.KindInstruction, "read once")
	before := inboxSession(t, files, workspace, f)
	frames, err := before.inbox(t.Context())
	require.NoError(t, err)
	require.Len(t, frames, 1)
	s := inboxSession(t, files, workspace, f)
	s.in.Resume = true
	history, _, err := s.resumeHistory()
	require.NoError(t, err)
	require.Len(t, history, 1)
	assert.True(t, s.seen[first.ID])
	assert.False(t, s.framable(t.Context(), &first, []string{"boss-1"}), "ask must not return for it")
	frames, err = s.inbox(t.Context())
	require.NoError(t, err)
	assert.Empty(t, frames)
	assert.Equal(t, first.Seq, s.mailSeq)
}

func TestTakenMessages(t *testing.T) {
	t.Parallel()
	files, workspace := newRunFixture(t, "http://gpu.example", nil)
	f := &fakeMail{}
	first := f.add(askBoss, mail.KindInstruction, "x")
	_, err := inboxSession(t, files, workspace, f).inbox(t.Context())
	require.NoError(t, err)
	t.Run("leaves out a message the history dropped", func(t *testing.T) {
		taken, err := takenMessages(files.Transcript(), []llm.Message{{Role: llm.RoleUser, Content: "task"}})
		require.NoError(t, err)
		assert.NotContains(t, taken, first.ID)
	})
}

func TestExecute_mailTools(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		asks    bool
		parent  string
		mailTo  string
		offered bool
	}{
		{name: "a top-level run asks the user", asks: true, mailTo: "It waits for the user;", offered: true},
		{name: "a child asks its parent", asks: true, parent: "boss-1", mailTo: "It waits for your parent agent;", offered: true},
		{name: "a run of another machine has neither tool", asks: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			model := newModelServer(t, script(recordPass))
			files, workspace := newRunFixture(t, model.URL, func(r *Run) { r.Parent = tc.parent })
			in := testInput(t, files, workspace, false)
			in.Store = childOfBoss(stateDir(files))
			in.Mail, in.AsksThroughWS = askMail(), tc.asks
			require.NoError(t, Execute(t.Context(), in))
			body := model.lastBody()
			if !tc.offered {
				assert.NotContains(t, body, `"name":"ask"`)
				assert.NotContains(t, body, `"name":"send_message"`)
				assert.NotContains(t, body, "call ask")
				return
			}
			assert.Contains(t, body, `"name":"ask"`)
			assert.Contains(t, body, `"name":"send_message"`)
			assert.Contains(t, body, "run, ask, send_message, record_result")
			assert.Contains(t, body, tc.mailTo)
		})
	}
}
