package session

import (
	"encoding/json/v2"
	"reflect"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/agent"
)

func TestState_Blocked(t *testing.T) {
	t.Parallel()
	blocked := map[State]bool{
		StateStarting:      false,
		StateWorking:       false,
		StateIdle:          false,
		StateNeedsApproval: true,
		StateSignedOut:     true,
		StateLimited:       true,
		StateStopped:       false,
		StateFailed:        true,
	}
	for state, want := range blocked {
		t.Run(string(state), func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, want, state.Blocked())
		})
	}
}

func TestEvent_IsAgentEvent(t *testing.T) {
	t.Parallel()
	assert.Equal(t, reflect.TypeFor[agent.Event](), reflect.TypeFor[Event]())
}

func TestErrors_Distinct(t *testing.T) {
	t.Parallel()
	errs := []error{ErrNoSession, ErrNotRunning, ErrNoApproval, ErrUnsupported}
	for i, a := range errs {
		for j, b := range errs {
			if i == j {
				continue
			}
			assert.NotErrorIs(t, a, b)
		}
	}
}

func TestStatus_JSONKeys(t *testing.T) {
	t.Parallel()
	resets := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	st := Status{
		Ref:           Ref{Provider: "claude-headless", ID: "x"},
		State:         StateLimited,
		ProfileTokens: 21552,
		TokenSource:   "env",
		ResetsAt:      &resets,
		UpdatedAt:     time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC),
	}
	data, err := json.Marshal(st)
	require.NoError(t, err)
	var keys map[string]any
	require.NoError(t, json.Unmarshal(data, &keys))
	for _, key := range []string{"ref", "state", "detail", "pid", "child_pid", "interrupted", "turns", "pending", "usage", "profile_tokens", "token_source", "resets_at", "updated_at"} {
		assert.Contains(t, keys, key)
	}
	assert.Equal(t, "limited", keys["state"])
}

func TestInterrupted_JSONKeys(t *testing.T) {
	t.Parallel()
	t.Run("uses the design's keys", func(t *testing.T) {
		t.Parallel()
		data, err := json.Marshal(Interrupted{Step: 2, Since: time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC), Reason: InterruptedDaemonRestart})
		require.NoError(t, err)
		var keys map[string]any
		require.NoError(t, json.Unmarshal(data, &keys))
		assert.Equal(t, "daemon_restart", keys["reason"])
		assert.InDelta(t, 2, keys["step"], 0)
		assert.Contains(t, keys, "since")
	})
}
