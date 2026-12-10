package fakeanthropic

import (
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// event is one server-sent event of a streamed reply.
type event struct {
	name string
	data map[string]any
}

// streamEvents returns the events of a streamed reply, in the order Anthropic
// sends them: a text reply has one text delta, a tool reply one JSON delta.
// The tool_use id is the message id with the "toolu_" prefix.
func streamEvents(msgID, model string, rep reply, inputTokens int) []event {
	block, delta := contentOf(msgID, rep)
	start := map[string]any{
		"id":            msgID,
		"type":          "message",
		"role":          "assistant",
		"model":         model,
		"content":       []any{},
		"stop_reason":   nil,
		"stop_sequence": nil,
		"usage":         map[string]any{"input_tokens": inputTokens, "output_tokens": 0},
	}
	return []event{
		{"message_start", map[string]any{"type": "message_start", "message": start}},
		{"content_block_start", map[string]any{"type": "content_block_start", "index": 0, "content_block": block}},
		{"content_block_delta", map[string]any{"type": "content_block_delta", "index": 0, "delta": delta}},
		{"content_block_stop", map[string]any{"type": "content_block_stop", "index": 0}},
		{"message_delta", map[string]any{
			"type":  "message_delta",
			"delta": map[string]any{"stop_reason": stopReason(rep), "stop_sequence": nil},
			"usage": map[string]any{"output_tokens": outputTokens(rep)},
		}},
		{"message_stop", map[string]any{"type": "message_stop"}},
	}
}

// contentOf is the content block a streamed reply starts with, and the delta
// that fills it.
func contentOf(msgID string, rep reply) (block, delta map[string]any) {
	if rep.tool == "" {
		return map[string]any{"type": "text", "text": ""}, map[string]any{"type": "text_delta", "text": rep.text}
	}
	input, _ := json.Marshal(rep.input)
	block = map[string]any{"type": "tool_use", "id": toolUseID(msgID), "name": rep.tool, "input": map[string]any{}}
	delta = map[string]any{"type": "input_json_delta", "partial_json": string(input)}
	return block, delta
}

// messageJSON is the body of a non-streamed reply.
func messageJSON(msgID, model string, rep reply, inputTokens int) map[string]any {
	content := map[string]any{"type": "text", "text": rep.text}
	if rep.tool != "" {
		content = map[string]any{"type": "tool_use", "id": toolUseID(msgID), "name": rep.tool, "input": rep.input}
	}
	return map[string]any{
		"id":            msgID,
		"type":          "message",
		"role":          "assistant",
		"model":         model,
		"content":       []any{content},
		"stop_reason":   stopReason(rep),
		"stop_sequence": nil,
		"usage":         map[string]any{"input_tokens": inputTokens, "output_tokens": outputTokens(rep)},
	}
}

func toolUseID(msgID string) string {
	return "toolu_" + strings.TrimPrefix(msgID, "msg_")
}

func stopReason(rep reply) string {
	if rep.tool != "" {
		return "tool_use"
	}
	return "end_turn"
}

// outputTokens approximates the reply's length in tokens as a quarter of
// its characters, at least one.
func outputTokens(rep reply) int {
	text := rep.text
	if rep.tool != "" {
		text = fmt.Sprint(rep.input)
	}
	return max(1, len(text)/4)
}

// writeStream writes events as a text/event-stream. With dropAfter > 0 it
// aborts the connection after that many events, so the client sees a
// truncated stream.
func writeStream(w http.ResponseWriter, events []event, dropAfter int) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	rc := http.NewResponseController(w)
	for i, ev := range events {
		if err := writeEvent(w, ev); err != nil {
			return
		}
		_ = rc.Flush()
		if dropAfter > 0 && i+1 >= dropAfter {
			panic(http.ErrAbortHandler)
		}
	}
}

func writeEvent(w io.Writer, ev event) error {
	data, err := json.Marshal(ev.data)
	if err != nil {
		return fmt.Errorf("encoding %s event: %w", ev.name, err)
	}
	if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.name, data); err != nil {
		return fmt.Errorf("writing %s event: %w", ev.name, err)
	}
	return nil
}
