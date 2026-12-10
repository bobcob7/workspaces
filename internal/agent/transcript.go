package agent

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/bobcob7/workspaces/internal/agent/tools"
	"github.com/bobcob7/workspaces/internal/llm"
	"github.com/bobcob7/workspaces/internal/mail"
)

// Transcript appends redacted events to a run's transcript.jsonl.
type Transcript struct {
	file   *os.File
	path   string
	red    func(string) string
	log    *slog.Logger
	seq    int64 // the next event's seq
	size   int64 // bytes in the file, including what was there at open
	capped bool  // FileCap was reached and the size marker written
}

// Event is one transcript line. Payload is one of the kind's structs; Tail
// and ReadHistory return pointers to them.
type Event struct {
	V       int // 0 when read from a v0 line; the writer always writes SchemaVersion
	Seq     int64
	Time    time.Time
	Step    int
	Kind    string
	Payload any
}

// OpenTranscript opens path for appending, mode 0o600. The next event
// continues the file's seq (see NextSeq).
func OpenTranscript(path string, r *tools.Redactor) (*Transcript, error) {
	if r == nil {
		r = tools.NewRedactor()
	}
	return OpenTranscriptFunc(path, r.Redact)
}

// OpenTranscriptFunc is OpenTranscript for a writer whose redaction is a
// function; nil leaves strings as they are.
func OpenTranscriptFunc(path string, red func(string) string) (*Transcript, error) {
	seq, err := NextSeq(path)
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, fmt.Errorf("opening transcript: %w", err)
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("opening transcript: %w", err)
	}
	if red == nil {
		red = func(s string) string { return s }
	}
	t := &Transcript{file: f, path: path, red: red, log: slog.Default(), seq: seq, size: info.Size()}
	if t.size >= FileCap {
		t.capped, err = hasSizeMarker(path, t.size)
		if err != nil {
			_ = f.Close()
			return nil, fmt.Errorf("opening transcript: %w", err)
		}
	}
	return t, nil
}

// sizeMarker is how the writer's size marker starts after the line head. A
// quote inside a string value is escaped, so no payload text matches it. It
// relies on the marker's payload being only reason, so its bytes stay
// adjacent to "kind":"truncated".
const sizeMarker = `"kind":"truncated","reason":"size"`

// hasSizeMarker reports whether the file holds the size marker. The writer
// writes it at the first write once the file is at FileCap, so it always
// starts at or after offset FileCap; only that tail is read.
func hasSizeMarker(path string, size int64) (bool, error) {
	rf, err := os.Open(path)
	if err != nil {
		return false, fmt.Errorf("reading transcript tail: %w", err)
	}
	defer func() { _ = rf.Close() }()
	tail := make([]byte, size-FileCap)
	if _, err := rf.ReadAt(tail, FileCap); err != nil && !errors.Is(err, io.EOF) {
		return false, fmt.Errorf("reading transcript tail: %w", err)
	}
	return bytes.Contains(tail, []byte(sizeMarker)), nil
}

// Write appends ev, with every string field redacted and capped (design
// §3.3). Past FileCap it writes one size marker, then only the kinds that
// design section keeps, with message bodies dropped.
func (t *Transcript) Write(ev Event) error { //nolint:gocritic // hugeParam: Event is passed by value, as design section 3.4 states.
	if !t.capped && t.size >= FileCap {
		t.capped = true
		marker := Event{Time: ev.Time, Step: ev.Step, Kind: KindTruncated, Payload: map[string]any{"reason": "size"}}
		if err := t.writeLine(marker); err != nil {
			return err
		}
	}
	if t.capped && !keptWhenCapped(ev.Kind) {
		return nil
	}
	return t.writeLine(ev)
}

// keptWhenCapped reports whether a transcript past FileCap still takes the
// kind (design §3.3).
func keptWhenCapped(kind string) bool {
	switch kind {
	case KindStart, KindUsage, KindResult, KindStructuredResult, KindBlocked,
		KindInterrupted, KindRestart, KindExit, KindMessageIn, KindMessageOut:
		return true
	}
	return false
}

// writeLine encodes ev with the next seq and writes it as one line.
func (t *Transcript) writeLine(ev Event) error { //nolint:gocritic // hugeParam: Event is passed by value, as design section 3.4 states.
	// Another handle (ws machine result) may append to the same file, so the
	// seq is taken under an exclusive lock: when the file is not the size this
	// handle left it, the next seq is read from the file again.
	unlock, err := lockFile(t.file)
	if err != nil {
		return fmt.Errorf("locking transcript: %w", err)
	}
	defer unlock()
	if err = t.resync(); err != nil {
		return err
	}
	ev.V = SchemaVersion
	ev.Seq = t.seq
	line, err := t.encode(ev)
	if err != nil {
		return err
	}
	line = append(line, '\n')
	if _, err := t.file.Write(line); err != nil {
		return fmt.Errorf("writing transcript: %w", err)
	}
	t.seq++
	t.size += int64(len(line))
	return nil
}

// resync re-reads the next seq and size when the file grew past what this
// handle wrote. The caller holds the file lock.
func (t *Transcript) resync() error {
	info, err := t.file.Stat()
	if err != nil {
		return fmt.Errorf("checking transcript: %w", err)
	}
	if info.Size() == t.size {
		return nil
	}
	seq, err := NextSeq(t.path)
	if err != nil {
		return err
	}
	t.seq, t.size = seq, info.Size()
	return nil
}

// SetLogger sets where a dropped event is logged; the default logger until then.
func (t *Transcript) SetLogger(l *slog.Logger) { t.log = l }

// Close closes the file. Writes are unbuffered, so there is nothing to flush.
func (t *Transcript) Close() error {
	return t.file.Close()
}

type eventHead struct {
	V    int       `json:"v"`
	Seq  int64     `json:"seq"`
	Time time.Time `json:"time"`
	Step int       `json:"step"`
	Kind string    `json:"kind"`
}

// encode redacts ev, then caps it. Redacting first matters: a cut through a
// secret would leave a fragment the redactor no longer recognises.
func (t *Transcript) encode(ev Event) ([]byte, error) { //nolint:gocritic // hugeParam: Event is passed by value, as design section 3.4 states.
	body, err := payloadObject(ev.Payload)
	if err != nil {
		return nil, fmt.Errorf("encoding %s: %w", ev.Kind, err)
	}
	redacted, ok := t.redact(body).(map[string]any)
	if !ok {
		return nil, fmt.Errorf("redacting %s: not an object", ev.Kind)
	}
	if t.capped && (ev.Kind == KindMessageIn || ev.Kind == KindMessageOut) {
		delete(redacted, "body")
	}
	ev.Payload = redacted
	if err := CapEvent(&ev); err != nil {
		// An event that cannot be cut to a line is replaced by a small marker
		// that keeps its place in the seq, so the transcript shows the gap.
		t.log.Warn("transcript event dropped", "kind", ev.Kind, "error", err.Error())
		ev.Payload = map[string]any{"reason": "line", "dropped_kind": ev.Kind}
		ev.Kind = KindTruncated
	}
	return encodeEvent(ev)
}

// payloadObject is a payload as a decoded JSON object. A nil payload is the
// empty object.
func payloadObject(payload any) (map[string]any, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encoding payload: %w", err)
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, fmt.Errorf("decoding payload: %w", err)
	}
	if obj == nil {
		obj = map[string]any{}
	}
	return obj, nil
}

// encodeEvent is ev as one transcript object: the head, then the payload's
// fields. It does not redact or cap; the writer does that first.
func encodeEvent(ev Event) ([]byte, error) { //nolint:gocritic // hugeParam: Event is passed by value, as design section 3.4 states.
	head, err := json.Marshal(eventHead{V: ev.V, Seq: ev.Seq, Time: ev.Time, Step: ev.Step, Kind: ev.Kind})
	if err != nil {
		return nil, fmt.Errorf("encoding event head: %w", err)
	}
	obj, err := payloadObject(ev.Payload)
	if err != nil {
		return nil, fmt.Errorf("encoding %s: %w", ev.Kind, err)
	}
	body, err := json.Marshal(obj)
	if err != nil {
		return nil, fmt.Errorf("encoding %s: %w", ev.Kind, err)
	}
	return joinObjects(head, body), nil
}

// MarshalJSON is ev as one transcript object, the head then the payload's
// fields. Events are redacted when they are written, so this doesn't again.
func (ev Event) MarshalJSON() ([]byte, error) { //nolint:gocritic // hugeParam: Event is passed by value, as design section 3.4 states.
	return encodeEvent(ev)
}

// redact replaces the strings in a decoded JSON value, recursively.
func (t *Transcript) redact(v any) any {
	switch x := v.(type) {
	case string:
		return t.red(x)
	case []any:
		for i := range x {
			x[i] = t.redact(x[i])
		}
		return x
	case map[string]any:
		for k, val := range x {
			x[k] = t.redact(val)
		}
		return x
	}
	return v
}

// joinObjects merges two JSON objects into one.
func joinObjects(head, body []byte) []byte {
	if len(body) <= 2 {
		return head
	}
	merged := append([]byte{}, head[:len(head)-1]...)
	merged = append(merged, ',')
	return append(merged, body[1:]...)
}

// ReadHistory rebuilds the conversation from a transcript, for --resume, and
// returns the last step. Compaction is not replayed. The transcript never
// stores ReasoningOpaque, so a resumed run sends its history without it.
func ReadHistory(path string) ([]llm.Message, int, error) {
	events, err := readEvents(path)
	if err != nil {
		return nil, 0, err
	}
	var history []llm.Message
	step := 0
	for _, ev := range events {
		step = ev.Step
		history = replay(history, ev)
	}
	return history, step, nil
}

func replay(history []llm.Message, ev Event) []llm.Message { //nolint:gocritic // hugeParam: Event is passed by value, as design section 3.4 states.
	if ev.Kind == KindMessageIn {
		if m, ok := messageInMessage(ev.Payload); ok {
			history = append(history, m)
		}
		return history
	}
	switch p := ev.Payload.(type) {
	case *StartEvent:
		if len(history) == 0 && len(p.Messages) > 1 {
			history = append(history, llm.Message{Role: llm.RoleUser, Content: p.Messages[1].Content})
		}
	case *ResponseEvent:
		history = append(history, responseMessage(p))
	case *ToolResultEvent:
		history = append(history, llm.Message{Role: llm.RoleTool, Content: p.Text, ToolCallID: p.ID, ToolName: p.Name})
	case *InvalidCallEvent:
		history = append(history, llm.Message{Role: llm.RoleTool, Content: p.Error, ToolCallID: p.ID, ToolName: p.Name})
	case *NudgeEvent:
		history = append(history, llm.Message{Role: llm.RoleUser, Content: nudgeMessage(p.Reason)})
	}
	return history
}

// messageInMessage is the user message a message_in event replays: the frame
// the message was delivered in, rebuilt from the event's fields. The body is
// the redacted one the event holds. An event that does not frame is skipped.
func messageInMessage(payload any) (llm.Message, bool) {
	fields, ok := payload.(*map[string]any)
	if !ok || fields == nil {
		return llm.Message{}, false
	}
	from, _ := (*fields)["from"].(map[string]any)
	m := mail.Message{
		ID:      str(*fields, "id"),
		Kind:    mail.Kind(str(*fields, "msg_kind")),
		From:    mail.Party{Kind: str(from, "kind"), Workspace: str(from, "workspace")},
		Thread:  str(*fields, "thread"),
		ReplyTo: str(*fields, "reply_to"),
		Subject: str(*fields, "subject"),
		Body:    str(*fields, "body"),
	}
	frame, err := mail.Frame(&m, str(from, "relation"))
	if err != nil {
		return llm.Message{}, false
	}
	return llm.Message{Role: llm.RoleUser, Content: frame}, true
}

func responseMessage(p *ResponseEvent) llm.Message {
	msg := llm.Message{Role: llm.RoleAssistant, Content: p.Content, Reasoning: p.Reasoning}
	for _, tc := range p.ToolCalls {
		msg.ToolCalls = append(msg.ToolCalls, llm.ToolCall{ID: tc.ID, Name: tc.Name, Arguments: tc.Arguments})
	}
	return msg
}

// Tail returns the last n events, and whether there were more before them.
func Tail(path string, n int) ([]Event, bool, error) {
	events, err := readEvents(path)
	if err != nil {
		return nil, false, err
	}
	if len(events) <= n {
		return events, false, nil
	}
	return events[len(events)-n:], true, nil
}

// ReadFrom returns the events of path's complete lines from byte offset on,
// and the offset after the last of them, to pass to the next call. A last
// line with no newline yet is left for a later call. A file shorter than
// offset is read from its start. A missing file has no events.
func ReadFrom(path string, offset int64) ([]Event, int64, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, offset, fmt.Errorf("reading transcript: %w", err)
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, offset, fmt.Errorf("reading transcript: %w", err)
	}
	if info.Size() < offset {
		offset = 0
	}
	raw, err := io.ReadAll(io.NewSectionReader(f, offset, info.Size()-offset))
	if err != nil {
		return nil, offset, fmt.Errorf("reading transcript: %w", err)
	}
	complete, _, ok := bytes.CutLast(raw, []byte{'\n'})
	if !ok {
		return nil, offset, nil
	}
	var events []Event
	for line := range bytes.SplitSeq(complete, []byte{'\n'}) {
		if len(line) == 0 {
			continue
		}
		ev, err := decodeEvent(line)
		if err != nil {
			return nil, offset, err
		}
		events = append(events, ev)
	}
	return events, offset + int64(len(complete)) + 1, nil
}

func readEvents(path string) ([]Event, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading transcript: %w", err)
	}
	var events []Event
	for line := range strings.SplitSeq(string(raw), "\n") {
		if line == "" {
			continue
		}
		ev, err := decodeEvent([]byte(line))
		if err != nil {
			return nil, err
		}
		events = append(events, ev)
	}
	return events, nil
}

func decodeEvent(line []byte) (Event, error) {
	var head eventHead
	if err := json.Unmarshal(line, &head); err != nil {
		return Event{}, fmt.Errorf("decoding transcript line: %w", err)
	}
	payload := newPayload(head.Kind)
	if err := json.Unmarshal(line, payload); err != nil {
		return Event{}, fmt.Errorf("decoding %s: %w", head.Kind, err)
	}
	return Event{V: head.V, Seq: head.Seq, Time: head.Time, Step: head.Step, Kind: head.Kind, Payload: payload}, nil
}

func newPayload(kind string) any {
	switch kind {
	case KindStart:
		return new(StartEvent)
	case KindRequest:
		return new(RequestEvent)
	case KindResponse:
		return new(ResponseEvent)
	case KindToolResult:
		return new(ToolResultEvent)
	case KindInvalidCall:
		return new(InvalidCallEvent)
	case KindNudge:
		return new(NudgeEvent)
	case KindCompaction:
		return new(CompactionEvent)
	case KindTruncated:
		return new(TruncatedEvent)
	case KindRetry:
		return new(RetryEvent)
	case KindEndpointChanged:
		return new(EndpointChangedEvent)
	case KindEndpointRejected:
		return new(EndpointRejectedEvent)
	case KindConfigWarning:
		return new(ConfigWarningEvent)
	case KindExit:
		return new(ExitEvent)
	}
	return new(map[string]any)
}

type messageView struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type toolCallView struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type tokenUsage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
}

// StartEvent is the transcript's start line.
type StartEvent struct {
	Model         string        `json:"model"`
	ModelAlias    string        `json:"model_alias"`
	Endpoint      string        `json:"endpoint"`
	API           string        `json:"api"`
	ContextTokens int           `json:"context_tokens"`
	Reasoning     string        `json:"reasoning"`
	Resume        bool          `json:"resume"`
	TraceID       string        `json:"trace_id"`
	Messages      []messageView `json:"messages"`
	Tools         []string      `json:"tools"`
}

// RequestEvent is one request, with counts.
type RequestEvent struct {
	Messages        int `json:"messages"`
	Tools           int `json:"tools"`
	EstimatedTokens int `json:"estimated_tokens"`
}

// ResponseEvent is one model reply.
type ResponseEvent struct {
	Content    string         `json:"content"`
	Reasoning  string         `json:"reasoning"`
	ToolCalls  []toolCallView `json:"tool_calls"`
	StopReason string         `json:"stop_reason"`
	Usage      *tokenUsage    `json:"usage"`
	DurationMS int64          `json:"duration_ms"`
	SpanID     *string        `json:"span_id"`
}

// ToolResultEvent is one tool's answer, as sent to the model.
type ToolResultEvent struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	OK        bool   `json:"ok"`
	Bytes     int    `json:"bytes"`
	Truncated bool   `json:"truncated"`
	Text      string `json:"text"`
}

// InvalidCallEvent is a tool call the loop refused, with the error sent back.
type InvalidCallEvent struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Error string `json:"error"`
}

// NudgeEvent is a user message the loop added to steer the model.
type NudgeEvent struct {
	Reason string `json:"reason"`
}

// TruncatedEvent is a prompt the server counted much shorter than estimated.
type TruncatedEvent struct {
	EstimatedTokens int `json:"estimated_tokens"`
	PromptTokens    int `json:"prompt_tokens"`
}

// RetryEvent is one failed attempt and its wait.
type RetryEvent struct {
	Attempt  int    `json:"attempt"`
	Error    string `json:"error"`
	WaitMS   int64  `json:"wait_ms"`
	Endpoint string `json:"endpoint"`
}

// EndpointChangedEvent is a switch to another endpoint or model.
type EndpointChangedEvent struct {
	Reason            string    `json:"reason"`
	Attempt           *int      `json:"attempt"`
	FromEndpoint      string    `json:"from_endpoint"`
	ToEndpoint        string    `json:"to_endpoint"`
	FromModel         string    `json:"from_model"`
	ToModel           string    `json:"to_model"`
	FromContextTokens int       `json:"from_context_tokens"`
	ToContextTokens   int       `json:"to_context_tokens"`
	API               string    `json:"api"`
	Changed           []string  `json:"changed"`
	Version           *string   `json:"version"`
	Capabilities      *[]string `json:"capabilities"`
}

// EndpointRejectedEvent is a switch the check refused, or a resume that
// could not reach its endpoint.
type EndpointRejectedEvent struct {
	Reason       string `json:"reason"`
	Attempt      *int   `json:"attempt"`
	Endpoint     string `json:"endpoint"`
	Model        string `json:"model"`
	Code         string `json:"code"`
	Message      string `json:"message"`
	KeptEndpoint string `json:"kept_endpoint"`
}

// ConfigWarningEvent is a configuration the loop could not use.
type ConfigWarningEvent struct {
	Code         string `json:"code"`
	Message      string `json:"message"`
	KeptEndpoint string `json:"kept_endpoint"`
}

// ExitEvent is the run's last line.
type ExitEvent struct {
	Reason  string  `json:"reason"`
	Message string  `json:"message"`
	Verdict *string `json:"verdict"`
}
