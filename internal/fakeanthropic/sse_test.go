package fakeanthropic

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var textEventNames = []string{
	"message_start",
	"content_block_start",
	"content_block_delta",
	"content_block_stop",
	"message_delta",
	"message_stop",
}

// eventNames returns the names of the event lines in a stream body.
func eventNames(body string) []string {
	var names []string
	for line := range strings.SplitSeq(body, "\n") {
		if name, ok := strings.CutPrefix(line, "event: "); ok {
			names = append(names, name)
		}
	}
	return names
}

// dataLines returns the data payloads of a stream body, in order.
func dataLines(body string) []string {
	var data []string
	for line := range strings.SplitSeq(body, "\n") {
		if d, ok := strings.CutPrefix(line, "data: "); ok {
			data = append(data, d)
		}
	}
	return data
}

func TestStreamEvents(t *testing.T) {
	t.Run("a text reply sends the message events in Anthropic's order", func(t *testing.T) {
		events := streamEvents("msg_fake_1", "claude-haiku-5-5", reply{text: "ok"}, usage{input: 3})
		var names []string
		for _, ev := range events {
			names = append(names, ev.name)
		}
		assert.Equal(t, textEventNames, names)
		assert.Equal(t, map[string]any{"type": "text", "text": ""}, events[1].data["content_block"])
		assert.Equal(t, map[string]any{"type": "text_delta", "text": "ok"}, events[2].data["delta"])
		assert.Equal(t, map[string]any{"stop_reason": "end_turn", "stop_sequence": nil}, events[4].data["delta"])
	})
	t.Run("a tool_use reply streams its input as one JSON delta", func(t *testing.T) {
		rep := reply{tool: "Bash", input: map[string]string{"command": "echo hi"}}
		events := streamEvents("msg_fake_1", "claude-haiku-5-5", rep, usage{input: 3})
		var names []string
		for _, ev := range events {
			names = append(names, ev.name)
		}
		assert.Equal(t, textEventNames, names)
		assert.Equal(t, map[string]any{"type": "tool_use", "id": "toolu_fake_1", "name": "Bash", "input": map[string]any{}}, events[1].data["content_block"])
		assert.Equal(t, map[string]any{"type": "input_json_delta", "partial_json": `{"command":"echo hi"}`}, events[2].data["delta"])
		delta, _ := events[4].data["delta"].(map[string]any)
		assert.Equal(t, "tool_use", delta["stop_reason"])
	})
}

func TestWriteStream(t *testing.T) {
	t.Run("frames each event with an event line and a data line", func(t *testing.T) {
		rec := httptest.NewRecorder()
		writeStream(rec, streamEvents("msg_fake_1", "m", reply{text: "ok"}, usage{input: 1}), 0)
		assert.Equal(t, "text/event-stream", rec.Header().Get("Content-Type"))
		assert.Equal(t, http.StatusOK, rec.Code)
		assert.Equal(t, textEventNames, eventNames(rec.Body.String()))
		data := dataLines(rec.Body.String())
		require.Len(t, data, len(textEventNames))
		assert.JSONEq(t, `{"type":"message_stop"}`, data[len(data)-1])
		assert.True(t, strings.HasSuffix(rec.Body.String(), "\n\n"))
	})
	t.Run("drops the connection after the given events", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			writeStream(w, streamEvents("msg_fake_1", "m", reply{text: "ok"}, usage{input: 1}), 2)
		}))
		t.Cleanup(srv.Close)
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL, http.NoBody)
		require.NoError(t, err)
		res, err := srv.Client().Do(req)
		require.NoError(t, err)
		defer func() { _ = res.Body.Close() }()
		body, err := io.ReadAll(res.Body)
		require.Error(t, err)
		assert.Equal(t, []string{"message_start", "content_block_start"}, eventNames(string(body)))
	})
}

func TestStreamEventsUsage(t *testing.T) {
	u := usage{input: 3, cacheCreation: 3300, cacheRead: 6600}
	t.Run("message_start carries the request's tokens and message_delta repeats them with the output", func(t *testing.T) {
		events := streamEvents("msg_fake_1", "m", reply{text: "ok"}, u)
		start, _ := events[0].data["message"].(map[string]any)
		assert.Equal(t, map[string]any{"input_tokens": 3, "cache_creation_input_tokens": 3300, "cache_read_input_tokens": 6600, "output_tokens": 1}, start["usage"])
		assert.Equal(t, map[string]any{"input_tokens": 3, "cache_creation_input_tokens": 3300, "cache_read_input_tokens": 6600, "output_tokens": 1}, events[4].data["usage"])
	})
	t.Run("a reply with a preface streams a text block and then the tool_use", func(t *testing.T) {
		rep := reply{preface: "Running it.", tool: "Bash", input: map[string]string{"command": "ls"}}
		events := streamEvents("msg_fake_1", "m", rep, u)
		var names []string
		for _, ev := range events {
			names = append(names, ev.name)
		}
		assert.Equal(t, []string{
			"message_start",
			"content_block_start", "content_block_delta", "content_block_stop",
			"content_block_start", "content_block_delta", "content_block_stop",
			"message_delta", "message_stop",
		}, names)
		assert.Equal(t, map[string]any{"type": "text_delta", "text": "Running it."}, events[2].data["delta"])
		assert.EqualValues(t, 1, events[4].data["index"])
		block, ok := events[4].data["content_block"].(map[string]any)
		require.True(t, ok, "content_block is an object")
		assert.Equal(t, "tool_use", block["type"])
	})
}

func TestUsageFor(t *testing.T) {
	tests := []struct {
		name            string
		total, previous int
		want            usage
	}{
		{"a first request creates its whole prompt", 10000, 0, usage{input: 3, cacheCreation: 9997}},
		{"a later request reads what the last one had", 10500, 10000, usage{input: 3, cacheCreation: 497, cacheRead: 10000}},
		{"a smaller prompt reads at most itself", 5000, 10000, usage{input: 3, cacheRead: 4997}},
		{"a tiny prompt is all input", 2, 0, usage{input: 2}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, usageFor(tt.total, tt.previous))
		})
	}
}

func TestMessageJSON(t *testing.T) {
	t.Run("answers a text reply", func(t *testing.T) {
		msg := messageJSON("msg_fake_1", "m", reply{text: "ok"}, usage{input: 3})
		assert.Equal(t, map[string]any{
			"id":            "msg_fake_1",
			"type":          "message",
			"role":          "assistant",
			"model":         "m",
			"content":       []any{map[string]any{"type": "text", "text": "ok"}},
			"stop_reason":   "end_turn",
			"stop_sequence": nil,
			"usage":         map[string]any{"input_tokens": 3, "cache_creation_input_tokens": 0, "cache_read_input_tokens": 0, "output_tokens": 1},
		}, msg)
	})
	t.Run("answers a tool_use reply with its input object", func(t *testing.T) {
		rep := reply{tool: "Bash", input: map[string]string{"command": "ls"}}
		msg := messageJSON("msg_fake_1", "m", rep, usage{input: 3})
		assert.Equal(t, []any{map[string]any{"type": "tool_use", "id": "toolu_fake_1", "name": "Bash", "input": map[string]string{"command": "ls"}}}, msg["content"])
		assert.Equal(t, "tool_use", msg["stop_reason"])
	})
}
