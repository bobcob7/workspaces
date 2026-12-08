package mail

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestKindValid(t *testing.T) {
	for _, k := range []Kind{KindInstruction, KindQuestion, KindAnswer, KindNote, KindApprovalRequest, KindDecision, KindCancel, KindResult} {
		assert.True(t, k.Valid(), k)
	}
	assert.False(t, Kind("").Valid())
	assert.False(t, Kind("shout").Valid())
}

func TestStateValid(t *testing.T) {
	for _, s := range []State{StateQueued, StateWritten, StateDelivered, StateRead, StateAnswered, StateHeld, StateCancelled, StateExpired} {
		assert.True(t, s.Valid(), s)
	}
	assert.False(t, State("").Valid())
	assert.False(t, State("lost").Valid())
}

func TestMessageJSON(t *testing.T) {
	t.Run("uses the design's field names", func(t *testing.T) {
		at := time.Date(2026, 12, 8, 10, 2, 9, 114_000_000, time.UTC)
		m := Message{
			V: 1, ID: "m-1", Seq: 17, Thread: "m-0", ReplyTo: "m-0", Kind: KindAnswer,
			From:      Party{Kind: PartyAgent, Workspace: "plan-1", Role: "orchestrator"},
			To:        Party{Kind: PartyAgent, Workspace: "fix-1"},
			Body:      "Use v2.",
			Options:   []string{"a", "b"},
			Decision:  &Decision{RequestID: "m-9", Allow: true, Message: "ok"},
			UUID:      "u",
			CreatedAt: at,
			ExpiresAt: &at,
		}
		b, err := json.Marshal(m)
		require.NoError(t, err)
		var got map[string]any
		require.NoError(t, json.Unmarshal(b, &got))
		for _, k := range []string{"v", "id", "seq", "thread", "reply_to", "kind", "from", "to", "subject", "body", "options", "decision", "idempotency_key", "uuid", "created_at", "expires_at"} {
			assert.Contains(t, got, k)
		}
		assert.Equal(t, "2026-12-08T10:02:09.114Z", got["created_at"])
		from, ok := got["from"].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "orchestrator", from["role"])
		decision, ok := got["decision"].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "m-9", decision["request_id"])
		var back Message
		require.NoError(t, json.Unmarshal(b, &back))
		assert.Equal(t, m, back)
	})

	t.Run("keeps data as raw JSON", func(t *testing.T) {
		m := Message{ID: "m-1", Data: []byte(`{"a":[1,2]}`)}
		b, err := json.Marshal(m)
		require.NoError(t, err)
		assert.Contains(t, string(b), `"data":{"a":[1,2]}`)
		var back Message
		require.NoError(t, json.Unmarshal(b, &back))
		assert.JSONEq(t, `{"a":[1,2]}`, string(back.Data))
	})

	t.Run("flattens the message into an entry", func(t *testing.T) {
		b, err := json.Marshal(Entry{ID: "m-1", State: StateRead, Answer: "m-2"})
		require.NoError(t, err)
		var got map[string]any
		require.NoError(t, json.Unmarshal(b, &got))
		assert.Equal(t, "m-1", got["id"])
		assert.Equal(t, "read", got["state"])
		assert.Equal(t, "m-2", got["answer_id"])
		assert.Contains(t, got, "state_at")
	})
}

func TestErrors(t *testing.T) {
	t.Run("rate limit error is ErrRateLimited and carries RetryAfter", func(t *testing.T) {
		err := fmt.Errorf("sending: %w", &RateLimitError{RetryAfter: 12 * time.Second})
		require.ErrorIs(t, err, ErrRateLimited)
		var rl *RateLimitError
		require.ErrorAs(t, err, &rl)
		assert.Equal(t, 12*time.Second, rl.RetryAfter)
		assert.Contains(t, rl.Error(), "12s")
	})

	t.Run("sentinels are distinct", func(t *testing.T) {
		all := []error{ErrDuplicate, ErrNoMessage, ErrTooLarge, ErrRateLimited, ErrTooManyOpen, ErrFull, ErrAlreadyAnswered}
		for i, a := range all {
			for j, b := range all {
				assert.Equal(t, i == j, errors.Is(a, b))
			}
		}
	})
}
