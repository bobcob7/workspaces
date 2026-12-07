package claudehost

import (
	"encoding/json/v2"
	"strings"
	"time"

	"github.com/bobcob7/workspaces/internal/claude"
	"github.com/bobcob7/workspaces/internal/session"
)

// Tracker turns stream events into the session's status (design §7).
type Tracker struct {
	now           func() time.Time
	red           func(string) string
	state         session.State
	detail        string
	turns         int
	pending       *session.Approval
	usage         session.Usage
	profileTokens int
	profileFixed  bool
	// profileID is the message id of the request the profile is read from
	// while it is still open: its lines may yet grow.
	profileID string
	resetsAt  *time.Time
	updated   time.Time
}

// NewTracker returns a Tracker that starts in the starting state; now gives
// the time of each change.
func NewTracker(now func() time.Time) *Tracker {
	if now == nil {
		now = time.Now
	}
	return &Tracker{now: now, red: identity, state: session.StateStarting, updated: now()}
}

// SetRedactor sets the redactor for every string the status keeps: the detail
// and the pending approval's tool and input (design §5.4). Call it before the
// first Observe; until then strings are kept as they arrived.
func (t *Tracker) SetRedactor(red func(string) string) {
	if red == nil {
		red = identity
	}
	t.red = red
}

// Observe applies one event and reports whether the state changed.
func (t *Tracker) Observe(ev claude.StreamEvent) bool { //nolint:gocritic // hugeParam: ev is passed by value, as the Observe contract in design §7 states.
	before := t.state
	t.apply(&ev)
	return t.state != before
}

// Wrote records a user turn the daemon wrote: an idle session is working now.
func (t *Tracker) Wrote() {
	if t.state == session.StateIdle {
		t.setState(session.StateWorking, "")
	}
}

// Waiting records a session whose claude is resumed (or has exited when idle)
// with nothing written: it waits for a message, so it is idle.
func (t *Tracker) Waiting() {
	if t.state == session.StateStarting {
		t.setState(session.StateIdle, "")
	}
}

// Resume records a session recovered from disk: turns results were seen
// before, nothing runs, and it waits for a message. prior is the usage those
// turns added: it is the base the next results add to, so the totals keep
// growing across a restart. status.json keeps the prompt side as one number,
// so it comes back as input tokens.
func (t *Tracker) Resume(turns, profileTokens int, prior session.Usage) {
	t.turns = turns
	t.usage = prior
	t.profileTokens = profileTokens
	t.profileFixed = turns > 0
	t.profileID = ""
	t.pending = nil
	t.setState(session.StateIdle, "")
}

// Halted records claude gone mid-turn: nothing runs and nothing waits on a
// person, so the session is idle until the next message. A session that is
// signed out or limited keeps that state.
func (t *Tracker) Halted() {
	t.pending = nil
	if t.state == session.StateSignedOut || t.state == session.StateLimited {
		return
	}
	t.setState(session.StateIdle, "")
}

// Answered clears a pending approval. An answer to another request is
// ignored.
func (t *Tracker) Answered(requestID string) {
	if t.pending == nil || t.pending.RequestID != requestID {
		return
	}
	t.pending = nil
	t.setState(session.StateWorking, "")
}

// Status is the session's state now.
func (t *Tracker) Status() session.Status {
	st := session.Status{
		State:         t.state,
		Detail:        t.detail,
		Turns:         t.turns,
		Usage:         t.usage,
		ProfileTokens: t.profileTokens,
		UpdatedAt:     t.updated,
	}
	if t.pending != nil {
		p := *t.pending
		st.Pending = &p
	}
	if t.resetsAt != nil {
		r := *t.resetsAt
		st.ResetsAt = &r
	}
	return st
}

// apply moves the state for one event. Each case is one row of design §7.
func (t *Tracker) apply(ev *claude.StreamEvent) {
	switch {
	case ev.Init != nil:
		t.turnStarted()
	case ev.Retry != nil:
		if ev.Retry.Status == 401 || ev.Retry.Status == 403 {
			t.setState(session.StateSignedOut, ev.Retry.Error)
		}
	case ev.Message != nil && ev.Message.Error == "authentication_failed":
		t.setState(session.StateSignedOut, ev.Message.Error)
	case ev.Message != nil:
		t.fixProfile(ev.Message)
		t.turnStarted()
	case ev.Result != nil:
		t.result(ev.Result, ev.Raw)
	case ev.Control != nil && ev.Control.Subtype == "can_use_tool":
		t.askApproval(ev.Control)
	}
}

// askApproval parks the session until the approval is answered.
func (t *Tracker) askApproval(c *claude.StreamControl) {
	now := t.now()
	t.pending = &session.Approval{
		RequestID: c.RequestID,
		Tool:      t.red(c.Tool),
		Input:     t.redactInput(controlInput(c.Input)),
		Since:     now,
	}
	t.setState(session.StateNeedsApproval, "")
	t.updated = now
}

// turnStarted marks the session working unless it waits on a person or on
// the network: signed_out, limited and needs_approval clear only on their
// own events.
func (t *Tracker) turnStarted() {
	if t.state == session.StateStarting || t.state == session.StateIdle || t.state == session.StateWorking {
		t.setState(session.StateWorking, "")
	}
}

// fixProfile follows the profile size: input, cache creation and cache read
// tokens of the first API request of the session (design §6.3). Claude Code
// writes one assistant line per content block, each with the request's
// message id and usage, so lines are told apart by id: the first main-thread
// id with tokens is the profile, its last line gives the size, and the first
// line of another id, a tool result or a result closes it. A result's usage
// sums every request of the turn, so it would over-report whenever a turn
// uses a tool; a subagent's lines and lines with no tokens are not the
// session's request.
func (t *Tracker) fixProfile(m *claude.StreamMessage) {
	if t.profileFixed {
		return
	}
	switch {
	case m.Role == "user":
		// A subagent's tool result comes after the main request's lines
		// anyway; only the main thread's closes the profile.
		if !m.Sidechain {
			t.closeProfile()
		}
	case m.Role != "assistant" || m.Sidechain || m.Usage == nil:
	case t.profileID != "" && m.ID == t.profileID:
		t.profileTokens = promptTokens(m.Usage)
	case t.profileID != "":
		t.closeProfile()
	case promptTokens(m.Usage) > 0:
		t.profileTokens = promptTokens(m.Usage)
		t.profileID = m.ID
		t.profileFixed = m.ID == ""
	}
}

// closeProfile ends the first request: the profile is final once a request
// was seen.
func (t *Tracker) closeProfile() {
	t.profileFixed = t.profileFixed || t.profileTokens > 0
}

func promptTokens(u *claude.StreamUsage) int {
	return u.InputTokens + u.CacheCreationInputTokens + u.CacheReadInputTokens
}

// result ends a turn. It counts the turn, adds its usage, fixes the profile
// size from the first result's usage when no assistant message did (even when
// that is zero), clears any
// pending approval, and sets the state from the turn's outcome. raw is the
// result line, for the usage limit's reset time.
func (t *Tracker) result(r *claude.StreamResult, raw []byte) {
	t.turns++
	t.usage.InputTokens += r.Usage.InputTokens
	t.usage.OutputTokens += r.Usage.OutputTokens
	t.usage.CacheCreationTokens += r.Usage.CacheCreationInputTokens
	t.usage.CacheReadTokens += r.Usage.CacheReadInputTokens
	t.usage.CostUSD += r.CostUSD
	if !t.profileFixed {
		t.profileFixed = true
		t.profileID = ""
		if t.profileTokens == 0 {
			t.profileTokens = r.Usage.InputTokens + r.Usage.CacheCreationInputTokens + r.Usage.CacheReadInputTokens
		}
	}
	t.pending = nil
	switch {
	case hasPrefixAny(r.Text, "Not logged in", "Invalid API key"):
		t.setState(session.StateSignedOut, r.Text)
	case r.APIErrorStatus == 429 || strings.Contains(r.Text, "usage_limit_reached") || strings.Contains(r.Text, "usage limit reached"):
		t.setState(session.StateLimited, r.Text)
		t.resetsAt = resetsAt(raw)
	case !r.IsError:
		t.resetsAt = nil
		t.setState(session.StateIdle, "")
	case t.state != session.StateSignedOut && t.state != session.StateLimited:
		t.setState(session.StateIdle, "")
	}
}

// setState sets the state and its redacted detail, and stamps the change.
// Observe reports a change of state only.
func (t *Tracker) setState(state session.State, detail string) {
	detail = t.red(detail)
	if t.state == state && t.detail == detail {
		return
	}
	t.state = state
	t.detail = detail
	t.updated = t.now()
}

// redactInput copies input with every string value redacted, nested ones too.
// Keys are kept: they name the tool's parameters.
func (t *Tracker) redactInput(input map[string]any) map[string]any {
	if input == nil {
		return nil
	}
	out := make(map[string]any, len(input))
	for k, v := range input {
		out[k] = t.redactValue(v)
	}
	return out
}

func (t *Tracker) redactValue(v any) any {
	switch x := v.(type) {
	case string:
		return t.red(x)
	case map[string]any:
		return t.redactInput(x)
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = t.redactValue(e)
		}
		return out
	default:
		return v
	}
}

// identity returns s unchanged; it is the redactor until SetRedactor sets one.
func identity(s string) string { return s }

func hasPrefixAny(s string, prefixes ...string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// resetsAt reads a usage limit's reset time, a unix time in seconds under
// resetsAt or resets_at, at the top level or in rate_limit_info. It returns nil
// when the line has none.
func resetsAt(raw []byte) *time.Time {
	var w struct {
		ResetsAt      int64 `json:"resetsAt"` //nolint:tagliatelle // the wire name is camelCase.
		ResetsAtSnake int64 `json:"resets_at"`
		RateLimit     struct {
			ResetsAt      int64 `json:"resetsAt"` //nolint:tagliatelle // the wire name is camelCase.
			ResetsAtSnake int64 `json:"resets_at"`
		} `json:"rate_limit_info"`
	}
	if err := json.Unmarshal(raw, &w); err != nil {
		return nil
	}
	for _, unix := range []int64{w.ResetsAt, w.ResetsAtSnake, w.RateLimit.ResetsAt, w.RateLimit.ResetsAtSnake} {
		if unix > 0 {
			at := time.Unix(unix, 0)
			return &at
		}
	}
	return nil
}

// controlInput reads a can_use_tool request's input object, or nil.
func controlInput(raw []byte) map[string]any {
	var input map[string]any
	if err := json.Unmarshal(raw, &input); err != nil {
		return nil
	}
	return input
}
