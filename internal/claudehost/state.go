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
	state         session.State
	detail        string
	turns         int
	pending       *session.Approval
	usage         session.Usage
	profileTokens int
	resetsAt      *time.Time
	updated       time.Time
}

// NewTracker returns a Tracker that starts in the starting state; now gives
// the time of each change.
func NewTracker(now func() time.Time) *Tracker {
	if now == nil {
		now = time.Now
	}
	return &Tracker{now: now, state: session.StateStarting, updated: now()}
}

// Observe applies one event and reports whether the state changed.
func (t *Tracker) Observe(ev claude.StreamEvent) bool { //nolint:gocritic // hugeParam: ev is passed by value, as the Observe contract in design §7 states.
	before := t.state
	t.apply(&ev)
	if t.state == before {
		return false
	}
	t.updated = t.now()
	return true
}

// Wrote records a user turn the host wrote: an idle session is working now.
func (t *Tracker) Wrote() {
	if t.state == session.StateIdle {
		t.setState(session.StateWorking, "")
	}
}

// Answered clears a pending approval. An answer to another request is
// ignored.
func (t *Tracker) Answered(requestID string) {
	if t.pending == nil || t.pending.RequestID != requestID {
		return
	}
	t.pending = nil
	t.setState(session.StateWorking, "")
	t.updated = t.now()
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
		t.turnStarted()
	case ev.Result != nil:
		t.result(ev.Result, ev.Raw)
	case ev.Control != nil && ev.Control.Subtype == "can_use_tool":
		t.askApproval(ev.Control)
	}
}

// askApproval parks the session until the approval is answered.
func (t *Tracker) askApproval(c *claude.StreamControl) {
	t.pending = &session.Approval{
		RequestID: c.RequestID,
		Tool:      c.Tool,
		Input:     controlInput(c.Input),
		Since:     t.now(),
	}
	t.setState(session.StateNeedsApproval, "")
}

// turnStarted marks the session working unless it waits on a person or on
// the network: signed_out, limited and needs_approval clear only on their
// own events.
func (t *Tracker) turnStarted() {
	if t.state == session.StateStarting || t.state == session.StateIdle || t.state == session.StateWorking {
		t.setState(session.StateWorking, "")
	}
}

// result ends a turn. It counts the turn, adds its usage, fixes the profile
// size on the first turn that used tokens, and sets the state from the
// turn's outcome. raw is the result line, for the usage limit's reset time.
func (t *Tracker) result(r *claude.StreamResult, raw []byte) {
	t.turns++
	t.usage.InputTokens += r.Usage.InputTokens
	t.usage.OutputTokens += r.Usage.OutputTokens
	t.usage.CacheCreationTokens += r.Usage.CacheCreationInputTokens
	t.usage.CacheReadTokens += r.Usage.CacheReadInputTokens
	t.usage.CostUSD += r.CostUSD
	if t.profileTokens == 0 {
		t.profileTokens = r.Usage.InputTokens + r.Usage.CacheCreationInputTokens + r.Usage.CacheReadInputTokens
	}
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

// setState sets the state and its detail; Observe reports a change of state
// only.
func (t *Tracker) setState(state session.State, detail string) {
	if t.state == state && t.detail == detail {
		return
	}
	t.state = state
	t.detail = detail
}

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
