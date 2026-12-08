package agent

import (
	json "encoding/json/v2"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// Format is a way Render writes events (design §3.5).
type Format string

// The formats Render writes.
const (
	FormatJSON     Format = "json"
	FormatText     Format = "text"
	FormatMarkdown Format = "markdown"
)

// consoleLines is how many lines of a tool result the markdown shows before
// it collapses the rest.
const consoleLines = 20

// ParseFormat returns the Format named s, or an error naming the three formats.
func ParseFormat(s string) (Format, error) {
	switch f := Format(s); f {
	case FormatJSON, FormatText, FormatMarkdown:
		return f, nil
	}
	return "", unknownFormat(s)
}

func unknownFormat(s string) error {
	return fmt.Errorf("unknown format %q: want json, text or markdown", s)
}

// Render writes events to w in format f. Every format reads a payload through
// one generic object, so a kind this package does not know still renders.
func Render(w io.Writer, events []Event, f Format) error {
	switch f {
	case FormatJSON:
		return renderJSON(w, events)
	case FormatText:
		return renderText(w, events)
	case FormatMarkdown:
		return renderMarkdown(w, events)
	}
	return unknownFormat(string(f))
}

func renderJSON(w io.Writer, events []Event) error {
	var b strings.Builder
	for i := range events {
		fields, err := withoutHead(&events[i])
		if err != nil {
			return fmt.Errorf("rendering %s: %w", events[i].Kind, err)
		}
		ev := events[i]
		ev.Payload = fields
		line, err := ev.MarshalJSON()
		if err != nil {
			return fmt.Errorf("rendering %s: %w", ev.Kind, err)
		}
		b.Write(line)
		b.WriteByte('\n')
	}
	return writeAll(w, b.String())
}

// rendered is an event with its payload as the generic object a kind's
// summary reads.
type rendered struct {
	ev     *Event
	fields map[string]any
}

func decodeAll(events []Event) ([]rendered, error) {
	out := make([]rendered, 0, len(events))
	for i := range events {
		fields, err := withoutHead(&events[i])
		if err != nil {
			return nil, fmt.Errorf("rendering %s: %w", events[i].Kind, err)
		}
		out = append(out, rendered{ev: &events[i], fields: fields})
	}
	return out, nil
}

// withoutHead is ev's payload as an object without the line's own fields. A
// kind with no payload struct is decoded as a map of the whole line, so its
// payload holds v, seq, time, step and kind too.
func withoutHead(ev *Event) (map[string]any, error) {
	obj, err := payloadObject(ev.Payload)
	if err != nil {
		return nil, err
	}
	for _, k := range []string{"v", "seq", "time", "step", "kind"} {
		delete(obj, k)
	}
	return obj, nil
}

func renderText(w io.Writer, events []Event) error {
	rs, err := decodeAll(events)
	if err != nil {
		return err
	}
	var b strings.Builder
	for _, r := range rs {
		b.WriteString(textLine(r))
		b.WriteByte('\n')
	}
	return writeAll(w, b.String())
}

// textLine is "[seq] HH:MM:SS kind  summary", one line whatever the payload.
func textLine(r rendered) string {
	head := "[" + strconv.FormatInt(r.ev.Seq, 10) + "] " + hhmmss(r.ev) + " " + r.ev.Kind
	if s := oneLine(summary(r.ev.Kind, r.fields)); s != "" {
		return head + "  " + s
	}
	return head
}

func renderMarkdown(w io.Writer, events []Event) error {
	rs, err := decodeAll(events)
	if err != nil {
		return err
	}
	var b strings.Builder
	for _, turn := range turnsOf(rs) {
		b.WriteString("## Turn " + strconv.Itoa(turn[0].ev.Step) + "\n\n")
		for _, r := range turn {
			b.WriteString(markdownBlock(r))
		}
		b.WriteString(turnFooter(turn))
	}
	return writeAll(w, b.String())
}

// turnsOf groups events into runs of one step: a turn is the events of one
// step, in order.
func turnsOf(rs []rendered) [][]rendered {
	var turns [][]rendered
	for _, r := range rs {
		if n := len(turns); n > 0 && turns[n-1][0].ev.Step == r.ev.Step {
			turns[n-1] = append(turns[n-1], r)
			continue
		}
		turns = append(turns, []rendered{r})
	}
	return turns
}

func markdownBlock(r rendered) string {
	switch r.ev.Kind {
	case KindUser:
		return quote("user", str(r.fields, "text"))
	case KindMessageIn:
		return quote(messageHead("←", "from", r.fields), str(r.fields, "body"))
	case KindMessageOut:
		return quote(messageHead("→", "to", r.fields), str(r.fields, "body"))
	case KindResponse:
		return responseBlock(r.fields)
	case KindToolResult:
		return console(collapse(str(r.fields, "text")))
	}
	return bullet(r)
}

// bullet is a kind the markdown has no block for: "- [seq] HH:MM:SS **kind** summary".
func bullet(r rendered) string {
	s := oneLine(summary(r.ev.Kind, r.fields))
	line := "- [" + strconv.FormatInt(r.ev.Seq, 10) + "] " + hhmmss(r.ev) + " **" + r.ev.Kind + "**"
	if s != "" {
		line += " " + s
	}
	return line + "\n\n"
}

// quote is a block quote headed by label, the sender of body.
func quote(label, body string) string {
	var b strings.Builder
	b.WriteString("> **" + label + "**\n")
	for line := range strings.SplitSeq(body, "\n") {
		b.WriteString("> " + line + "\n")
	}
	b.WriteByte('\n')
	return b.String()
}

func responseBlock(f map[string]any) string {
	var b strings.Builder
	if c := str(f, "content"); c != "" {
		b.WriteString(c + "\n\n")
	}
	for _, tc := range toolCalls(f) {
		b.WriteString(console(toolCallLine(tc)))
	}
	return b.String()
}

// console is a fenced console block.
func console(body string) string {
	return "```console\n" + body + "\n```\n\n"
}

// collapse keeps the first consoleLines lines of text and says how many it cut.
func collapse(text string) string {
	lines := strings.Split(text, "\n")
	if len(lines) <= consoleLines {
		return text
	}
	return strings.Join(lines[:consoleLines], "\n") + "\n… " + strconv.Itoa(len(lines)-consoleLines) + " more lines"
}

// turnFooter is a turn's usage and cost: the sum of its usage events and its
// result cost.
func turnFooter(turn []rendered) string {
	var in, out, cost float64
	for _, r := range turn {
		switch r.ev.Kind {
		case KindUsage:
			in += number(r.fields, "input_tokens")
			out += number(r.fields, "output_tokens")
		case KindResult:
			cost += number(r.fields, "cost_usd")
		}
	}
	return fmt.Sprintf("_usage: %.0f in, %.0f out tokens; cost $%.4f_\n\n", in, out, cost)
}

// summary is the one-line description of a payload, by kind. A kind with no
// description of its own shows its first non-empty string field.
func summary(kind string, f map[string]any) string {
	var s string
	switch kind {
	case KindStart:
		s = "model " + str(f, "model")
	case KindUser:
		s = str(f, "text")
	case KindMessageIn:
		s = messageHead("←", "from", f) + ": " + str(f, "body")
	case KindMessageOut:
		s = messageHead("→", "to", f) + ": " + str(f, "body")
	case KindNotice:
		s = str(f, "about") + ": " + str(f, "text")
	case KindRequest:
		s = scalar(f, "messages") + " messages, " + scalar(f, "tools") + " tools"
	case KindResponse:
		s = responseSummary(f)
	case KindToolResult:
		s = str(f, "name") + ": " + str(f, "text")
	case KindUsage:
		s = scalar(f, "input_tokens") + " in, " + scalar(f, "output_tokens") + " out (" + str(f, "model") + ")"
	case KindRetry:
		s = "attempt " + scalar(f, "attempt") + ": " + str(f, "error")
	case KindApprovalRequest:
		s = str(f, "tool") + ": " + str(f, "reason")
	case KindApproval:
		s = str(f, "decision") + " by " + str(f, "by")
	case KindStructuredResult:
		s = "verdict " + str(f, "verdict")
	default:
		s = firstString(f)
	}
	return strings.TrimSpace(s)
}

// messageHead is "← parent (answer m-…)": the party on the other end, the
// message kind and its id.
func messageHead(arrow, party string, f map[string]any) string {
	who, _ := f[party].(map[string]any)
	return arrow + " " + str(who, "relation") + " (" + str(f, "msg_kind") + " " + str(f, "id") + ")"
}

func responseSummary(f map[string]any) string {
	var parts []string
	if c := str(f, "content"); c != "" {
		parts = append(parts, c)
	}
	for _, tc := range toolCalls(f) {
		parts = append(parts, toolCallLine(tc))
	}
	return strings.Join(parts, " ")
}

// toolCalls is the tool_calls of a response payload.
func toolCalls(f map[string]any) []map[string]any {
	raw, _ := f["tool_calls"].([]any)
	var calls []map[string]any
	for _, v := range raw {
		if tc, ok := v.(map[string]any); ok {
			calls = append(calls, tc)
		}
	}
	return calls
}

// toolCallLine shows a shell command as "$ cmd" and any other call as its name
// and its arguments.
func toolCallLine(tc map[string]any) string {
	var in map[string]any
	if err := json.Unmarshal([]byte(str(tc, "arguments")), &in); err == nil {
		if cmd := str(in, "command"); cmd != "" {
			return "$ " + cmd
		}
	}
	return strings.TrimSpace(str(tc, "name") + " " + str(tc, "arguments"))
}

// firstString is the first non-empty string field, in key order. Writers store
// keys sorted, so this is also the first one in the line.
func firstString(f map[string]any) string {
	for _, k := range slices.Sorted(maps.Keys(f)) {
		if s, ok := f[k].(string); ok && s != "" {
			return s
		}
	}
	return ""
}

func str(f map[string]any, key string) string {
	s, _ := f[key].(string)
	return s
}

func number(f map[string]any, key string) float64 {
	n, _ := f[key].(float64)
	return n
}

// scalar is a field's value as text, or "" when it is absent or null.
func scalar(f map[string]any, key string) string {
	if v, ok := f[key]; ok && v != nil {
		return fmt.Sprint(v)
	}
	return ""
}

// oneLine keeps a summary on one line for the text format.
func oneLine(s string) string {
	return strings.ReplaceAll(strings.TrimSpace(s), "\n", `\n`)
}

// hhmmss is the event's time as HH:MM:SS, UTC.
func hhmmss(ev *Event) string {
	return ev.Time.UTC().Format("15:04:05")
}

func writeAll(w io.Writer, s string) error {
	if _, err := io.WriteString(w, s); err != nil {
		return fmt.Errorf("writing render: %w", err)
	}
	return nil
}
