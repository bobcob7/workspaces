package mail

import (
	"encoding/json/jsontext"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// limitNow is the send time the limit tests use.
var limitNow = t0.Add(time.Hour)

var (
	limitFrom = Party{Kind: PartyAgent, Workspace: "a"}
	limitTo   = Party{Kind: PartyAgent, Workspace: "b"}
)

func limitMsg() *Message {
	return &Message{Kind: KindNote, Body: "hi", From: limitFrom, To: limitTo, CreatedAt: limitNow}
}

// sentBy returns n entries from party, sent at first and then every step.
func sentBy(party Party, n int, first time.Time, step time.Duration, kind Kind, state State) []Entry {
	out := make([]Entry, 0, n)
	for i := range n {
		at := first.Add(time.Duration(i) * step)
		e := Entry{State: state, StateAt: at}
		e.Kind, e.From, e.To, e.CreatedAt = kind, party, limitTo, at
		out = append(out, e)
	}
	return out
}

func TestCheck(t *testing.T) {
	t.Run("accepts a message inside every limit", func(t *testing.T) {
		require.NoError(t, check(limitMsg(), nil, limitNow))
	})
	t.Run("body: 32 KiB is allowed, one byte more is too large", func(t *testing.T) {
		m := limitMsg()
		m.Body = strings.Repeat("x", 32*1024)
		require.NoError(t, check(m, nil, limitNow))
		m.Body += "x"
		require.ErrorIs(t, check(m, nil, limitNow), ErrTooLarge)
	})
	t.Run("data: valid JSON of 64 KiB is allowed, one byte more is too large, invalid JSON is usage", func(t *testing.T) {
		m := limitMsg()
		m.Data = jsontext.Value(`"` + strings.Repeat("d", 64*1024-2) + `"`)
		require.Len(t, m.Data, 64*1024)
		require.NoError(t, check(m, nil, limitNow))
		m.Data = jsontext.Value(`"` + strings.Repeat("d", 64*1024-1) + `"`)
		require.ErrorIs(t, check(m, nil, limitNow), ErrTooLarge)
		m.Data = jsontext.Value(`{"a":`)
		require.ErrorIs(t, check(m, nil, limitNow), ErrUsage)
	})
	t.Run("subject: 200 characters are allowed, 201 are usage, a line break is usage", func(t *testing.T) {
		m := limitMsg()
		m.Subject = strings.Repeat("é", 200)
		require.NoError(t, check(m, nil, limitNow), "characters, not bytes")
		m.Subject = strings.Repeat("é", 201)
		require.ErrorIs(t, check(m, nil, limitNow), ErrUsage)
		m.Subject = "one\ntwo"
		require.ErrorIs(t, check(m, nil, limitNow), ErrUsage)
	})
	t.Run("options: ten of up to 100 characters are allowed, more are usage", func(t *testing.T) {
		m := limitMsg()
		m.Kind = KindQuestion
		m.Options = make([]string, 10)
		for i := range m.Options {
			m.Options[i] = strings.Repeat("o", 100)
		}
		require.NoError(t, check(m, nil, limitNow))
		m.Options = append(m.Options, "eleventh")
		require.ErrorIs(t, check(m, nil, limitNow), ErrUsage)
		m.Options = []string{strings.Repeat("o", 101)}
		require.ErrorIs(t, check(m, nil, limitNow), ErrUsage)
	})
	t.Run("idempotency key: 128 characters are allowed, 129 are usage", func(t *testing.T) {
		m := limitMsg()
		m.IdempotencyKey = strings.Repeat("k", 128)
		require.NoError(t, check(m, nil, limitNow))
		m.IdempotencyKey = strings.Repeat("k", 129)
		require.ErrorIs(t, check(m, nil, limitNow), ErrUsage)
	})
	t.Run("30 messages in a minute are allowed; the 31st is rate limited with retry_after", func(t *testing.T) {
		// 30 sent from 50 s before now, one per second: the window holds 30.
		log := sentBy(limitFrom, 30, limitNow.Add(-50*time.Second), time.Second, KindNote, StateQueued)
		err := check(limitMsg(), log[:29], limitNow)
		require.NoError(t, err)
		err = check(limitMsg(), log, limitNow)
		require.ErrorIs(t, err, ErrRateLimited)
		var rl *RateLimitError
		require.ErrorAs(t, err, &rl)
		// The first one leaves the minute 10 s from now.
		assert.Equal(t, 10*time.Second, rl.RetryAfter)
	})
	t.Run("300 messages in an hour are allowed; the 301st is rate limited with retry_after", func(t *testing.T) {
		// 300 sent over the hour, none in the last minute.
		log := sentBy(limitFrom, 300, limitNow.Add(-3599*time.Second), 11*time.Second, KindNote, StateQueued)
		require.NoError(t, check(limitMsg(), log[:299], limitNow))
		err := check(limitMsg(), log, limitNow)
		require.ErrorIs(t, err, ErrRateLimited)
		var rl *RateLimitError
		require.ErrorAs(t, err, &rl)
		// The first one leaves the hour 1 s from now.
		assert.Equal(t, time.Second, rl.RetryAfter)
	})
	t.Run("a sender over the minute limit waits for its 30th newest message to leave, not the oldest", func(t *testing.T) {
		// 35 sent from 50 s before now, one per second: the sixth oldest, sent
		// 45 s before now, is the 30th newest.
		log := sentBy(limitFrom, 35, limitNow.Add(-50*time.Second), time.Second, KindNote, StateQueued)
		var rl *RateLimitError
		require.ErrorAs(t, check(limitMsg(), log, limitNow), &rl)
		assert.Equal(t, 15*time.Second, rl.RetryAfter)
	})
	t.Run("a sender over the hour limit waits for its 300th newest message to leave, not the oldest", func(t *testing.T) {
		// 305 sent over the hour, none in the last minute: the sixth oldest,
		// sent 3544 s before now, is the 300th newest.
		log := sentBy(limitFrom, 305, limitNow.Add(-3599*time.Second), 11*time.Second, KindNote, StateQueued)
		var rl *RateLimitError
		require.ErrorAs(t, check(limitMsg(), log, limitNow), &rl)
		assert.Equal(t, 56*time.Second, rl.RetryAfter)
	})
	t.Run("the rate counts only the sender's own messages", func(t *testing.T) {
		other := Party{Kind: PartyAgent, Workspace: "c"}
		log := sentBy(other, 30, limitNow.Add(-50*time.Second), time.Second, KindNote, StateQueued)
		require.NoError(t, check(limitMsg(), log, limitNow))
	})
	t.Run("five open questions and approval requests are the most; more are too many", func(t *testing.T) {
		m := limitMsg()
		m.Kind = KindQuestion
		open := sentBy(limitFrom, 4, limitNow.Add(-time.Minute), time.Second, KindQuestion, StateWritten)
		require.NoError(t, check(m, open, limitNow), "four open is under the limit")
		open = append(open, sentBy(limitFrom, 1, limitNow.Add(-time.Minute), time.Second, KindApprovalRequest, StateQueued)...)
		require.ErrorIs(t, check(m, open, limitNow), ErrTooManyOpen)
	})
	// Each kind of ask that is no longer open is given five entries: a limit
	// of five would refuse the sixth question if any of them were counted.
	past := limitNow.Add(-time.Second)
	closed := map[string]func() []Entry{
		"answered": func() []Entry {
			return sentBy(limitFrom, 5, limitNow.Add(-time.Minute), time.Second, KindQuestion, StateAnswered)
		},
		"expired": func() []Entry {
			return sentBy(limitFrom, 5, limitNow.Add(-time.Minute), time.Second, KindQuestion, StateExpired)
		},
		"cancelled": func() []Entry {
			return sentBy(limitFrom, 5, limitNow.Add(-time.Minute), time.Second, KindQuestion, StateCancelled)
		},
		"past its expiry": func() []Entry {
			es := sentBy(limitFrom, 5, limitNow.Add(-time.Minute), time.Second, KindApprovalRequest, StateQueued)
			for i := range es {
				es[i].ExpiresAt = &past
			}
			return es
		},
	}
	for name, entries := range closed {
		t.Run("asks that are "+name+" are not open", func(t *testing.T) {
			m := limitMsg()
			m.Kind = KindQuestion
			require.NoError(t, check(m, entries(), limitNow))
		})
	}
	t.Run("only a question or approval request is counted against the open limit", func(t *testing.T) {
		m := limitMsg()
		m.Kind = KindNote
		log := sentBy(limitFrom, 5, limitNow.Add(-time.Minute), time.Second, KindQuestion, StateQueued)
		require.NoError(t, check(m, log, limitNow))
	})
	t.Run("a log of 50 000 messages is full", func(t *testing.T) {
		require.NoError(t, check(limitMsg(), make([]Entry, 49999), limitNow))
		require.ErrorIs(t, check(limitMsg(), make([]Entry, 50000), limitNow), ErrFull)
	})
	t.Run("a log of 64 MiB is full", func(t *testing.T) {
		big := strings.Repeat("x", 4<<20)
		bigEntry := func() Entry {
			var e Entry
			e.Message = Message{Kind: KindNote, Body: big, From: Party{Kind: PartyPerson}, To: limitTo}
			return e
		}
		log := make([]Entry, 0, 16)
		for range 15 {
			log = append(log, bigEntry())
		}
		require.NoError(t, check(limitMsg(), log, limitNow), "60 MiB and a small message fit")
		log = append(log, bigEntry())
		require.ErrorIs(t, check(limitMsg(), log, limitNow), ErrFull)
	})
}
