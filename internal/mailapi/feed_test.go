package mailapi

import (
	"encoding/json/v2"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFeedRequest(t *testing.T) {
	t.Run("decodes the design's request", func(t *testing.T) {
		var r FeedRequest
		require.NoError(t, Decode([]byte(`{"caller":{"kind":"person"},"version":"","wait_ms":25000}`), &r))
		assert.Equal(t, FeedRequest{Caller: Caller{Kind: KindPerson}, WaitMS: 25000}, r)
	})
	t.Run("refuses an unknown member", func(t *testing.T) {
		var r ItemRequest
		require.Error(t, Decode([]byte(`{"caller":{"kind":"person"},"id":"m-1","from":"x"}`), &r))
	})
}

func TestFeedItem(t *testing.T) {
	t.Run("an open item writes every member, with null for what it lacks", func(t *testing.T) {
		b, err := json.Marshal(FeedItem{ID: "m-1", Type: ItemQuestion, Via: ViaPerson, Open: true})
		require.NoError(t, err)
		assert.JSONEq(t, `{"id":"m-1","workspace":"","workspace_name":"","runner":"","agent_ended":false,"parent_name":"","loop":"","type":"question","via":"person","title":"","body":"","truncated":false,"options":[],"quiet":false,"open":true,"closed":null,"created_at":"0001-01-01T00:00:00Z","closed_at":null,"answer":null,"blocked":null,"untrusted":null}`, string(b))
	})
	t.Run("the members of an answer, a blocked action and an untrusted folder", func(t *testing.T) {
		b, err := json.Marshal(FeedItem{
			Answer:    &FeedAnswer{Text: "t", By: "person", Delivery: DeliveryHeld, HeldReason: "h"},
			Blocked:   &FeedBlocked{Tool: "Bash", Command: "c", Reason: "r", Allow: true, AllowRefused: "n", Delivery: "d", HeldReason: "h", Question: "q", Answer: "a"},
			Untrusted: &FeedUntrusted{Directory: "/d", Reason: "r"},
		})
		require.NoError(t, err)
		var got map[string]any
		require.NoError(t, json.Unmarshal(b, &got))
		assert.Equal(t, map[string]any{"text": "t", "at": "0001-01-01T00:00:00Z", "by": "person", "delivery": "held", "held_reason": "h"}, got["answer"])
		assert.Equal(t, map[string]any{"tool": "Bash", "command": "c", "reason": "r", "allow": true, "allow_refused": "n", "delivery": "d", "held_reason": "h", "question": "q", "answer": "a"}, got["blocked"])
		assert.Equal(t, map[string]any{"directory": "/d", "reason": "r"}, got["untrusted"])
	})
}
