package claudehost

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/config"
	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/runner"
	"github.com/bobcob7/workspaces/internal/session"
)

// parentRig is an ask-policy rig whose role names the parent as approver.
func parentRig(t *testing.T, approver string) *rig {
	t.Helper()
	r := newRig(t, "ask")
	r.cfg.Run.Parent = "parent-1"
	r.cfg.Ancestors = []string{"parent-1"}
	r.cfg.Run.Claude.Approver = approver
	return r
}

// requests are the approval_request messages in the mailbox.
func (r *rig) requests(t *testing.T) []mail.Entry {
	t.Helper()
	got, err := r.store.Query(t.Context(), "ws-1", mail.Query{Kinds: []mail.Kind{mail.KindApprovalRequest}})
	require.NoError(t, err)
	return got
}

func TestApprover_request(t *testing.T) {
	t.Parallel()
	t.Run("a request no rule settles becomes an approval_request to the parent", func(t *testing.T) {
		t.Parallel()
		r := parentRig(t, config.ApproverParent)
		r.cfg.Run.Prompt = "ask touch x"
		r.open(t)
		r.awaitStatus(t, "needs approval", needsApproval)
		got := r.requests(t)
		require.Len(t, got, 1)
		e := got[0]
		assert.Equal(t, mail.PartyAgent, e.From.Kind)
		assert.Equal(t, "ws-1", e.From.Workspace)
		assert.Equal(t, mail.PartyAgent, e.To.Kind)
		assert.Equal(t, "parent-1", e.To.Workspace)
		var data struct {
			Tool      string `json:"tool"`
			Input     string `json:"input"`
			RequestID string `json:"request_id"`
		}
		require.NoError(t, json.Unmarshal(e.Data, &data))
		assert.Equal(t, "Bash", data.Tool)
		assert.Equal(t, "req-1", data.RequestID)
		assert.Contains(t, data.Input, "touch x")
		assert.NotContains(t, string(e.Data), "input_truncated", "a whole input is not marked")
	})
	t.Run("the tool input is redacted and clipped before it reaches the parent", func(t *testing.T) {
		t.Parallel()
		r := parentRig(t, config.ApproverParent)
		r.cfg.Run.Prompt = "ask echo " + testAPIKey + " " + strings.Repeat("x", 3*textLimit)
		r.open(t)
		r.awaitStatus(t, "needs approval", needsApproval)
		got := r.requests(t)
		require.Len(t, got, 1)
		var data struct {
			Input     string `json:"input"`
			Truncated bool   `json:"input_truncated"`
		}
		require.NoError(t, json.Unmarshal(got[0].Data, &data))
		assert.True(t, data.Truncated, "a clipped input is marked")
		assert.Contains(t, got[0].Body, "--deny")
		assert.NotContains(t, got[0].Body, "--allow")
		assert.NotContains(t, data.Input, testAPIKey)
		assert.Contains(t, data.Input, "echo ")
		assert.LessOrEqual(t, len(data.Input), textLimit)
		assert.NotContains(t, string(got[0].Data), testAPIKey)
		assert.NotContains(t, got[0].Body, testAPIKey)
	})
	t.Run("with no ancestors the request goes to the run's parent", func(t *testing.T) {
		t.Parallel()
		r := parentRig(t, config.ApproverParent)
		r.cfg.Ancestors = nil
		r.cfg.Run.Prompt = "ask touch x"
		r.open(t)
		r.awaitStatus(t, "needs approval", needsApproval)
		got := r.requests(t)
		require.Len(t, got, 1)
		assert.Equal(t, "parent-1", got[0].To.Workspace)
	})
	t.Run("the default role keeps the person as approver and sends nothing", func(t *testing.T) {
		t.Parallel()
		for _, approver := range []string{"", config.ApproverPerson} {
			r := parentRig(t, approver)
			r.cfg.Run.Prompt = "ask touch x"
			r.open(t)
			r.awaitStatus(t, "needs approval", needsApproval)
			assert.Empty(t, r.requests(t), approver)
		}
	})
	t.Run("a command the deny list matches is denied and no request is sent", func(t *testing.T) {
		t.Parallel()
		r := parentRig(t, config.ApproverParent)
		r.cfg.Run.Prompt = "ask rm -rf x"
		r.cfg.Run.Claude.Deny = []string{"Bash(rm *)"}
		r.open(t)
		r.awaitStatus(t, "idle", idleWithTurns(1))
		assert.Empty(t, r.requests(t))
		approvals := r.events(t, "approval")
		require.Len(t, approvals, 1)
		assert.Equal(t, "policy", approvals[0]["by"])
		assert.Equal(t, false, approvals[0]["allow"])
	})
	t.Run("an allow rule settles it without a request", func(t *testing.T) {
		t.Parallel()
		r := parentRig(t, config.ApproverParent)
		r.cfg.Run.Prompt = "ask go test ./..."
		r.cfg.Run.Claude.Allow = []string{"Bash(go *)"}
		r.open(t)
		r.awaitStatus(t, "idle", idleWithTurns(1))
		assert.Empty(t, r.requests(t))
	})
	t.Run("without a parent the person stays the approver", func(t *testing.T) {
		t.Parallel()
		r := parentRig(t, config.ApproverParent)
		r.cfg.Run.Parent, r.cfg.Ancestors = "", nil
		r.cfg.Run.Prompt = "ask touch x"
		s := r.open(t)
		r.awaitStatus(t, "needs approval", needsApproval)
		assert.Empty(t, r.requests(t))
		require.NoError(t, s.Approve(t.Context(), session.Decision{RequestID: "req-1", Allow: true}))
	})
}

func TestApprover_decision(t *testing.T) {
	t.Parallel()
	t.Run("an allow from the parent approves once and the event names the parent", func(t *testing.T) {
		t.Parallel()
		r := parentRig(t, config.ApproverParent)
		r.cfg.Run.Prompt = "ask touch x"
		s := r.open(t)
		r.awaitStatus(t, "needs approval", needsApproval)
		d := session.Decision{RequestID: "req-1", Allow: true, By: "parent:parent-1"}
		require.NoError(t, s.Approve(t.Context(), d))
		r.awaitStatus(t, "idle", idleWithTurns(1))
		approvals := r.events(t, "approval")
		require.Len(t, approvals, 1)
		assert.Equal(t, "parent:parent-1", approvals[0]["by"])
		assert.Equal(t, true, approvals[0]["allow"])
		assert.Equal(t, "allowed touch x", r.events(t, "result")[0]["text"])
		require.ErrorIs(t, s.Approve(t.Context(), d), session.ErrNoApproval, "once")
	})
	t.Run("a deny from the parent denies", func(t *testing.T) {
		t.Parallel()
		r := parentRig(t, config.ApproverParent)
		r.cfg.Run.Prompt = "ask touch x"
		s := r.open(t)
		r.awaitStatus(t, "needs approval", needsApproval)
		require.NoError(t, s.Approve(t.Context(), session.Decision{RequestID: "req-1", By: "parent:parent-1"}))
		r.awaitStatus(t, "idle", idleWithTurns(1))
		approvals := r.events(t, "approval")
		require.Len(t, approvals, 1)
		assert.Equal(t, false, approvals[0]["allow"])
		assert.Equal(t, "parent:parent-1", approvals[0]["by"])
		assert.Equal(t, "denied: denied by the parent", r.events(t, "result")[0]["text"])
	})
	t.Run("a person's deny with no message says so", func(t *testing.T) {
		t.Parallel()
		r := parentRig(t, config.ApproverParent)
		r.cfg.Run.Prompt = "ask touch x"
		s := r.open(t)
		r.awaitStatus(t, "needs approval", needsApproval)
		require.NoError(t, s.Approve(t.Context(), session.Decision{RequestID: "req-1"}))
		r.awaitStatus(t, "idle", idleWithTurns(1))
		assert.Equal(t, "denied: denied by a person", r.events(t, "result")[0]["text"])
	})
	t.Run("a decision from anyone but the parent is refused and the request stays open", func(t *testing.T) {
		t.Parallel()
		r := parentRig(t, config.ApproverParent)
		r.cfg.Run.Prompt = "ask touch x"
		s := r.open(t)
		r.awaitStatus(t, "needs approval", needsApproval)
		for _, by := range []string{"parent:sibling-1", "parent:", "parent-1"} {
			err := s.Approve(t.Context(), session.Decision{RequestID: "req-1", Allow: true, By: by})
			require.ErrorIs(t, err, session.ErrNotApprover, by)
		}
		assert.Equal(t, "needs_approval", r.status(t).State)
		assert.Empty(t, r.events(t, "approval"))
	})
	t.Run("a parent decision for a role whose approver is the person is refused", func(t *testing.T) {
		t.Parallel()
		r := parentRig(t, config.ApproverPerson)
		r.cfg.Run.Prompt = "ask touch x"
		s := r.open(t)
		r.awaitStatus(t, "needs approval", needsApproval)
		err := s.Approve(t.Context(), session.Decision{RequestID: "req-1", Allow: true, By: "parent:parent-1"})
		require.ErrorIs(t, err, session.ErrNotApprover)
		assert.Equal(t, "needs_approval", r.status(t).State)
	})
	t.Run("a person may still answer when the parent has not", func(t *testing.T) {
		t.Parallel()
		r := parentRig(t, config.ApproverParent)
		r.cfg.Run.Prompt = "ask touch x"
		s := r.open(t)
		r.awaitStatus(t, "needs approval", needsApproval)
		require.NoError(t, s.Approve(t.Context(), session.Decision{RequestID: "req-1", Allow: true}))
		assert.Equal(t, "person", r.events(t, "approval")[0]["by"])
	})
	t.Run("an input too long to show is never allowed, whoever decides, and may be denied", func(t *testing.T) {
		t.Parallel()
		for name, tc := range map[string]struct{ approver, by string }{
			"the person":         {config.ApproverPerson, ""},
			"the parent":         {config.ApproverParent, "parent:parent-1"},
			"the person for one": {config.ApproverParent, ""},
		} {
			r := parentRig(t, tc.approver)
			r.cfg.Run.Prompt = "ask echo " + strings.Repeat("x", 3*textLimit)
			s := r.open(t)
			r.awaitStatus(t, "needs approval", needsApproval)
			err := s.Approve(t.Context(), session.Decision{RequestID: "req-1", Allow: true, By: tc.by})
			require.ErrorIs(t, err, session.ErrInputNotShown, name)
			assert.Equal(t, "needs_approval", r.status(t).State, name)
			assert.Empty(t, r.events(t, "approval"), name)
			require.NoError(t, s.Approve(t.Context(), session.Decision{RequestID: "req-1", By: tc.by}), name)
			r.awaitStatus(t, "idle", idleWithTurns(1))
			assert.Equal(t, false, r.events(t, "approval")[0]["allow"], name)
		}
	})
	t.Run("an unanswered request is denied after approval_timeout", func(t *testing.T) {
		t.Parallel()
		r := parentRig(t, config.ApproverParent)
		r.cfg.Run.Prompt = "ask touch x"
		r.cfg.Run.Claude.ApprovalTimeout = 100 * time.Millisecond
		r.open(t)
		r.awaitStatus(t, "idle after the timeout", idleWithTurns(1))
		approvals := r.events(t, "approval")
		require.Len(t, approvals, 1)
		assert.Equal(t, "timeout", approvals[0]["by"])
		assert.Equal(t, false, approvals[0]["allow"])
	})
}

// failingAppend is a mailbox that cannot store a message.
type failingAppend struct{ mailbox }

func (failingAppend) Append(context.Context, string, mail.Message) (mail.Message, error) {
	return mail.Message{}, mail.ErrFull
}

func TestApprover_requestNotStored(t *testing.T) {
	t.Parallel()
	r := parentRig(t, config.ApproverParent)
	r.cfg.Mail = failingAppend{r.store}
	r.cfg.Run.Prompt = "ask touch x"
	s := r.open(t)
	r.awaitStatus(t, "needs approval", needsApproval)
	err := s.Approve(t.Context(), session.Decision{RequestID: "req-1", Allow: true, By: "parent:parent-1"})
	require.ErrorIs(t, err, session.ErrNotApprover, "the parent was never asked")
	require.NoError(t, s.Approve(t.Context(), session.Decision{RequestID: "req-1", Allow: true}), "the person decides")
	assert.Equal(t, "person", r.events(t, "approval")[0]["by"])
}

func TestLoop_parentID(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		policy, approver string
		ancestors        []string
		want             string
	}{
		"ask with a parent approver":       {PolicyAsk, config.ApproverParent, []string{"p", "g"}, "p"},
		"the person approver":              {PolicyAsk, config.ApproverPerson, []string{"p"}, ""},
		"no approver set":                  {PolicyAsk, "", []string{"p"}, ""},
		"another policy never asks":        {PolicyStrict, config.ApproverParent, []string{"p"}, ""},
		"a parent approver with no parent": {PolicyAsk, config.ApproverParent, nil, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			l := &loop{
				s:         &Session{cfg: SessionConfig{Mail: failingAppend{}, Ancestors: tc.ancestors}},
				claudeRun: runner.ClaudeRun{Policy: tc.policy, Approver: tc.approver},
			}
			assert.Equal(t, tc.want, l.parentID())
		})
	}
}

func TestLoop_inputClipped(t *testing.T) {
	const secret = "s3cretval"
	shrink := strings.NewReplacer(strings.Repeat(secret, 10), "[redacted]").Replace
	grow := strings.NewReplacer("k", "[redacted]").Replace
	for name, tc := range map[string]struct {
		redact func(string) string
		input  string
		want   bool
	}{
		"exactly the limit is shown whole":            {shrink, strings.Repeat("x", textLimit), false},
		"one byte over the limit is clipped":          {shrink, strings.Repeat("x", textLimit+1), true},
		"redaction brings a long input within limits": {shrink, strings.Repeat("x", textLimit-20) + strings.Repeat(secret, 10), false},
		"redaction takes a short input over them":     {grow, strings.Repeat("x", textLimit-1) + "k", true},
	} {
		t.Run(name, func(t *testing.T) {
			l := &loop{redact: tc.redact}
			assert.Equal(t, tc.want, l.inputClipped(jsontext.Value(tc.input)))
		})
	}
}
