package claudehost

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/runner"
)

// entry returns the one message stored for the rig's workspace.
func (r *rig) entry(t *testing.T) mail.Entry {
	t.Helper()
	got, err := r.store.Query(t.Context(), "ws-1", mail.Query{})
	require.NoError(t, err)
	require.Len(t, got, 1)
	return got[0]
}

// countInLog counts the lines of the mailbox log that contain all of parts.
func (r *rig) countInLog(t *testing.T, parts ...string) int {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(filepath.Dir(r.files.Dir), "mail", "log.jsonl"))
	require.NoError(t, err)
	n := 0
	for _, line := range strings.Split(string(data), "\n") {
		ok := true
		for _, p := range parts {
			ok = ok && strings.Contains(line, p)
		}
		if ok {
			n++
		}
	}
	return n
}

func TestSession_Send_acknowledgedDelivery(t *testing.T) {
	t.Parallel()
	t.Run("a line written mid-turn that claude does not echo is written, not delivered", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "auto")
		r.cfg.Run.Prompt = "hold"
		s := r.open(t)
		r.awaitStatus(t, "working", func(st *runner.Status) bool { return st.State == "working" })
		sent, err := s.Send(t.Context(), "later")
		require.NoError(t, err)
		assert.Equal(t, "written", sent.State)
		assert.NotEmpty(t, sent.ID)
		time.Sleep(300 * time.Millisecond)
		e := r.entry(t)
		assert.Equal(t, sent.ID, e.ID)
		assert.Equal(t, mail.StateWritten, e.State)
		assert.Equal(t, mail.KindInstruction, e.Kind)
		assert.Equal(t, mail.PartyPerson, e.From.Kind)
		assert.Equal(t, "ws-1", e.To.Workspace)
		assert.Equal(t, "later", e.Body)
		assert.Equal(t, mail.UUIDFor(sent.ID), e.UUID)
		assert.Empty(t, r.events(t, "message_in"))
		assert.Equal(t, 0, r.countInLog(t, `"delivered"`))
	})
	t.Run("an echo with its uuid gives exactly one delivered receipt and one message_in event", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "auto")
		r.cfg.RunnerEnv["FAKECLAUDE_ECHO"] = "2" // a second echo of the same uuid arrives late
		s := r.open(t)
		r.awaitStatus(t, "first result", idleWithTurns(1))
		sent, err := s.Send(t.Context(), "again")
		require.NoError(t, err)
		assert.Contains(t, []string{"written", "delivered"}, sent.State)
		r.awaitStatus(t, "second result", idleWithTurns(2))
		require.Eventually(t, func() bool { return r.entry(t).State == mail.StateDelivered }, waitFor, 10*time.Millisecond)
		time.Sleep(200 * time.Millisecond)
		assert.Equal(t, 1, r.countInLog(t, `"state":"delivered"`))
		in := r.events(t, "message_in")
		require.Len(t, in, 1)
		assert.Equal(t, sent.ID, in[0]["id"])
		assert.Equal(t, "again", in[0]["body"])
		assert.Equal(t, "instruction", in[0]["msg_kind"])
	})
	t.Run("an echo with an unknown uuid is ignored with one warning", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "auto")
		echo := filepath.Join(t.TempDir(), "echo.jsonl")
		unknown := `{"type":"user","uuid":"00000000-0000-4000-8000-00000000dead","isReplay":true,"message":{"role":"user","content":"x"}}` + "\n"
		require.NoError(t, os.WriteFile(echo, []byte(unknown), 0o600))
		r.cfg.RunnerEnv["FAKECLAUDE_REPLAY"] = echo
		s := r.open(t)
		r.awaitStatus(t, "first result", idleWithTurns(1))
		sent, err := s.Send(t.Context(), "replay")
		require.NoError(t, err)
		require.Eventually(t, func() bool { return strings.Count(r.logs.String(), "unknown uuid") == 1 }, waitFor, 10*time.Millisecond)
		time.Sleep(200 * time.Millisecond)
		assert.Equal(t, 1, strings.Count(r.logs.String(), "unknown uuid"))
		assert.Empty(t, r.events(t, "message_in"))
		e := r.entry(t)
		assert.Equal(t, sent.ID, e.ID)
		assert.Equal(t, mail.StateWritten, e.State)
	})
}
