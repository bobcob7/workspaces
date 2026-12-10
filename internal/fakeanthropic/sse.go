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
//
// u is the request's token usage. message_start carries it with no output
// yet and message_delta repeats it with the output, as the API does, so a
// client may read either. A reply with a preface sends the preface as a
// text block first and the tool_use as a second block of the same message.
func streamEvents(msgID, model string, rep reply, u usage) []event {
	block, delta := contentOf(msgID, rep)
	start := map[string]any{
		"id":            msgID,
		"type":          "message",
		"role":          "assistant",
		"model":         model,
		"content":       []any{},
		"stop_reason":   nil,
		"stop_sequence": nil,
		"usage":         u.wire(1),
	}
	events := []event{{"message_start", map[string]any{"type": "message_start", "message": start}}}
	index := 0
	if rep.preface != "" && rep.tool != "" {
		events = append(events, blockEvents(index, map[string]any{"type": "text", "text": ""}, map[string]any{"type": "text_delta", "text": rep.preface})...)
		index++
	}
	events = append(events, blockEvents(index, block, delta)...)
	return append(events,
		event{"message_delta", map[string]any{
			"type":  "message_delta",
			"delta": map[string]any{"stop_reason": stopReason(rep), "stop_sequence": nil},
			"usage": u.wire(outputTokens(rep)),
		}},
		event{"message_stop", map[string]any{"type": "message_stop"}},
	)
}

// blockEvents is the start, delta and stop of one content block.
func blockEvents(index int, block, delta map[string]any) []event {
	return []event{
		{"content_block_start", map[string]any{"type": "content_block_start", "index": index, "content_block": block}},
		{"content_block_delta", map[string]any{"type": "content_block_delta", "index": index, "delta": delta}},
		{"content_block_stop", map[string]any{"type": "content_block_stop", "index": index}},
	}
}

// usage is the input side of one request's tokens. The fake bills a request
// as the real API bills a cached one: a few uncached input tokens, the part
// of the prompt an earlier request already wrote as cache reads, the rest as
// cache creation.
type usage struct {
	input, cacheCreation, cacheRead int
}

// wire is the usage object of a message with output output tokens.
func (u usage) wire(output int) map[string]any {
	return map[string]any{
		"input_tokens":                u.input,
		"cache_creation_input_tokens": u.cacheCreation,
		"cache_read_input_tokens":     u.cacheRead,
		"output_tokens":               output,
	}
}

// uncachedInput is how many input tokens of a request are never cached: the
// newest user message and the cache marker.
const uncachedInput = 3

// usageFor bills a request of total prompt tokens when the previous request
// of the model had previous: what it had is read from the cache, the rest is
// created.
func usageFor(total, previous int) usage {
	body := max(total-uncachedInput, 0)
	read := min(previous, body)
	return usage{input: min(total, uncachedInput), cacheCreation: body - read, cacheRead: read}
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
func messageJSON(msgID, model string, rep reply, u usage) map[string]any {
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
		"usage":         u.wire(outputTokens(rep)),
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
