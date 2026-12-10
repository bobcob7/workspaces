package claudehost

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/bobcob7/workspaces/internal/agent"
	"github.com/bobcob7/workspaces/internal/claude"
	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/session"
)

// Transcript event kinds (design §5.4).
const (
	kindStart            = "start"
	kindUser             = "user"
	kindResponse         = "response"
	kindToolResult       = "tool_result"
	kindPermissionDenied = "permission_denied"
	kindApprovalRequest  = "approval_request"
	kindApproval         = "approval"
	kindRetry            = "retry"
	kindResult           = "result"
	kindBlocked          = "blocked"
	kindInterrupted      = "interrupted"
	kindRestart          = "restart"
	kindExit             = "exit"
)

// Truncation limits in bytes (design §5.4).
const (
	textLimit    = 2 << 10
	contentLimit = 8 << 10
)

// kindPayload is one transcript event before its time and step are set.
type kindPayload struct {
	kind    string
	payload map[string]any
}

// Events maps one stream event to transcript events (design §5.4);
// red redacts every string. step is the number of results so far.
// It maps one line on its own, so a usage event is written for any assistant
// line with tokens; a stream goes through a Mapper, which writes one per
// request.
func Events(ev claude.StreamEvent, step int, now time.Time, red func(string) string) []agent.Event { //nolint:gocritic // hugeParam: ev is passed by value, as the Events contract in design §5.4 states.
	var m Mapper
	return m.Events(ev, step, now, red)
}

// Mapper maps the lines of one stream. It remembers which requests it has
// reported, because Claude repeats a request's message id and tokens on
// every content block's line (design §3.2). The zero value is ready.
type Mapper struct {
	// requests holds the ids of the requests seen since the last result.
	requests map[string]struct{}
}

// Events is Events for a stream: an assistant line adds a usage event for
// its request the first time that request's id is seen, and a later line
// with the same id adds none.
func (m *Mapper) Events(ev claude.StreamEvent, step int, now time.Time, red func(string) string) []agent.Event { //nolint:gocritic // hugeParam: ev is passed by value, as the Events contract in design §5.4 states.
	red = redactor(red)
	var out []agent.Event
	for _, p := range mapped(&ev, red) {
		out = append(out, agent.Event{Time: now, Step: step, Kind: p.kind, Payload: p.payload})
	}
	if ev.Result != nil {
		clear(m.requests)
	}
	if p := m.usage(&ev, red); p != nil {
		out = append(out, agent.Event{Time: now, Step: step, Kind: agent.KindUsage, Payload: p})
	}
	return out
}

// usage is the payload of the usage event for ev, or nil when ev is not an
// assistant line with tokens or its request was already reported.
func (m *Mapper) usage(ev *claude.StreamEvent, red func(string) string) map[string]any {
	msg := ev.Message
	if msg == nil || ev.Type != "assistant" || msg.Usage == nil {
		return nil
	}
	u := msg.Usage
	if u.InputTokens+u.OutputTokens+u.CacheCreationInputTokens+u.CacheReadInputTokens == 0 {
		return nil
	}
	if msg.ID != "" {
		if _, seen := m.requests[msg.ID]; seen {
			return nil
		}
		if m.requests == nil {
			m.requests = map[string]struct{}{}
		}
		m.requests[msg.ID] = struct{}{}
	}
	return map[string]any{
		"input_tokens":                u.InputTokens,
		"output_tokens":               u.OutputTokens,
		"cache_creation_input_tokens": u.CacheCreationInputTokens,
		"cache_read_input_tokens":     u.CacheReadInputTokens,
		"model":                       field(red, msg.Model),
		"request":                     field(red, msg.ID),
	}
}

// mapped builds the transcript events of one stream event, with every string
// redacted by red.
func mapped(ev *claude.StreamEvent, red func(string) string) []kindPayload {
	switch {
	case ev.Init != nil:
		return []kindPayload{{kindStart, startPayload(ev, red)}}
	case ev.Message != nil && ev.Type == "assistant":
		return []kindPayload{{kindResponse, responsePayload(ev.Message, red)}}
	case ev.Message != nil && ev.Type == "user":
		return toolResults(ev.Message, red)
	case ev.Denied != nil:
		return []kindPayload{{kindPermissionDenied, deniedPayload(ev.Denied, red)}}
	case ev.Control != nil && ev.Control.Subtype == "can_use_tool":
		return []kindPayload{{kindApprovalRequest, approvalPayload(ev.Control, red)}}
	case ev.Retry != nil:
		return []kindPayload{{kindRetry, retryPayload(ev.Retry, red)}}
	case ev.Result != nil:
		return []kindPayload{{kindResult, resultPayload(ev.Result, red)}}
	}
	return nil
}

func startPayload(ev *claude.StreamEvent, red func(string) string) map[string]any {
	in := ev.Init
	return map[string]any{
		"provider":        "claude",
		"model":           field(red, in.Model),
		"conversation":    field(red, ev.SessionID),
		"resume":          false,
		"tools":           strs(in.Tools, red),
		"mcp_servers":     strs(in.MCPServers, red),
		"permission_mode": field(red, in.PermissionMode),
		"claude_version":  field(red, in.Version),
	}
}

// responsePayload is an assistant turn: its text blocks joined, and its tool
// calls.
func responsePayload(msg *claude.StreamMessage, red func(string) string) map[string]any {
	var texts []string
	var calls []map[string]any
	for i := range msg.Blocks {
		b := &msg.Blocks[i]
		switch b.Type {
		case "text":
			texts = append(texts, b.Text)
		case "tool_use":
			calls = append(calls, map[string]any{
				"id":        field(red, b.ID),
				"name":      field(red, b.Name),
				"arguments": field(red, string(b.Input)),
			})
		}
	}
	return map[string]any{
		"content":    clip(red(strings.Join(texts, "\n")), contentLimit),
		"tool_calls": calls,
	}
}

// toolResults is one kindToolResult event per tool_result block of a user
// turn.
func toolResults(msg *claude.StreamMessage, red func(string) string) []kindPayload {
	var out []kindPayload
	for i := range msg.Blocks {
		b := &msg.Blocks[i]
		if b.Type != "tool_result" {
			continue
		}
		out = append(out, kindPayload{kindToolResult, map[string]any{
			"id":    field(red, b.ToolUseID),
			"ok":    !b.IsError,
			"bytes": len(b.Content),
			"text":  field(red, b.Content),
		}})
	}
	return out
}

func deniedPayload(d *claude.StreamDenied, red func(string) string) map[string]any {
	return map[string]any{
		"tool":    field(red, d.Tool),
		"id":      field(red, d.ToolUseID),
		"message": field(red, d.Message),
	}
}

func approvalPayload(c *claude.StreamControl, red func(string) string) map[string]any {
	return map[string]any{
		"request_id":   field(red, c.RequestID),
		"tool":         field(red, c.Tool),
		"input":        field(red, string(c.Input)),
		"blocked_path": field(red, c.BlockedPath),
	}
}

func retryPayload(r *claude.StreamRetry, red func(string) string) map[string]any {
	return map[string]any{
		"attempt": r.Attempt,
		"max":     r.MaxRetries,
		"status":  r.Status,
		"error":   field(red, r.Error),
		"wait_ms": r.DelayMS,
	}
}

func resultPayload(r *claude.StreamResult, red func(string) string) map[string]any {
	return map[string]any{
		"subtype":          field(red, r.Subtype),
		"is_error":         r.IsError,
		"num_turns":        r.NumTurns,
		"stop_reason":      field(red, r.StopReason),
		"terminal_reason":  field(red, r.TerminalReason),
		"api_error_status": r.APIErrorStatus,
		"api_error_type":   field(red, r.APIErrorType),
		"usage": map[string]any{
			"input_tokens":                r.Usage.InputTokens,
			"output_tokens":               r.Usage.OutputTokens,
			"cache_creation_input_tokens": r.Usage.CacheCreationInputTokens,
			"cache_read_input_tokens":     r.Usage.CacheReadInputTokens,
		},
		"cost_usd": r.CostUSD,
		"denials":  r.Denials,
		"text":     field(red, r.Text),
	}
}

// UserEvent is a user turn the daemon wrote.
func UserEvent(text string, step int, now time.Time, red func(string) string) agent.Event {
	return agent.Event{Time: now, Step: step, Kind: kindUser, Payload: map[string]any{
		"text": field(redactor(red), text),
	}}
}

// NoticeEvent is a ws notice written to a parent: about names the subject, ids
// the messages it names and text the notice itself. Nothing in it comes from a
// child's message (design §3.2).
func NoticeEvent(about string, ids []string, text string, step int, now time.Time, red func(string) string) agent.Event {
	return agent.Event{Time: now, Step: step, Kind: agent.KindNotice, Payload: map[string]any{
		"about": about,
		"ids":   ids,
		"text":  field(redactor(red), text),
	}}
}

// MessageInEvent is a mailbox message that claude took, recorded when its
// replay echo arrives: the body is redacted and cut at 8 KiB (design §3.2).
func MessageInEvent(e *mail.Entry, step int, now time.Time, red func(string) string) agent.Event {
	red = redactor(red)
	body := red(e.Body)
	return agent.Event{Time: now, Step: step, Kind: agent.KindMessageIn, Payload: map[string]any{
		"id":        e.ID,
		"msg_kind":  string(e.Kind),
		"from":      map[string]any{"kind": e.From.Kind, "workspace": e.From.Workspace, "relation": relation(&e.From)},
		"reply_to":  e.ReplyTo,
		"thread":    e.Thread,
		"subject":   clip(red(e.Subject), textLimit),
		"body":      clip(body, contentLimit),
		"truncated": len(body) > contentLimit,
	}}
}

// relation is what a party is to the agent that reads its message: only a
// person is known here.
func relation(p *mail.Party) string {
	if p.Kind == mail.PartyPerson {
		return mail.PartyPerson
	}
	return ""
}

// ApprovalEvent is the daemon's answer to an approval request.
func ApprovalEvent(requestID string, allow bool, by string, step int, now time.Time) agent.Event {
	return agent.Event{Time: now, Step: step, Kind: kindApproval, Payload: map[string]any{
		"request_id": requestID,
		"allow":      allow,
		"by":         by,
	}}
}

// ExitEvent is the daemon's record of the claude process ending.
func ExitEvent(reason string, code int, message string, step int, now time.Time, red func(string) string) agent.Event {
	red = redactor(red)
	return agent.Event{Time: now, Step: step, Kind: kindExit, Payload: map[string]any{
		"reason":  field(red, reason),
		"code":    code,
		"message": field(red, message),
	}}
}

// RestartEvent is the daemon's record of a supervisor resume.
func RestartEvent(restarts int, reason string, step int, now time.Time) agent.Event {
	return agent.Event{Time: now, Step: step, Kind: kindRestart, Payload: map[string]any{
		"restarts": restarts,
		"reason":   reason,
	}}
}

// InterruptedEvent records a turn cut off without its result (design §8).
func InterruptedEvent(step int, since time.Time, reason string, now time.Time) agent.Event {
	return agent.Event{Time: now, Step: step, Kind: kindInterrupted, Payload: map[string]any{
		"since":  since.UTC().Format(time.RFC3339),
		"reason": reason,
	}}
}

// BlockedEvent records the session becoming blocked (design §7).
func BlockedEvent(st session.State, detail string, step int, now time.Time) agent.Event {
	return agent.Event{Time: now, Step: step, Kind: kindBlocked, Payload: map[string]any{
		"state":  string(st),
		"detail": detail,
	}}
}

// field redacts s and cuts it to the transcript's text limit.
func field(red func(string) string, s string) string {
	return clip(red(s), textLimit)
}

// redactor returns red, or the identity when red is nil.
func redactor(red func(string) string) func(string) string {
	if red == nil {
		return func(s string) string { return s }
	}
	return red
}

// strs redacts and cuts each string of list.
func strs(list []string, red func(string) string) []string {
	var out []string
	for _, s := range list {
		out = append(out, field(red, s))
	}
	return out
}

// clip cuts s to at most limit bytes without splitting a rune.
func clip(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}
