package claudehost

import (
	"errors"
	"io/fs"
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
	for line := range strings.SplitSeq(string(data), "\n") {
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
		uuids := filepath.Join(t.TempDir(), "uuids")
		r.cfg.RunnerEnv["FAKECLAUDE_UUIDS"] = uuids
		s := r.open(t)
		r.awaitStatus(t, "first result", idleWithTurns(1))
		sent, err := s.Send(t.Context(), "again")
		require.NoError(t, err)
		assert.Contains(t, []string{"written", "delivered"}, sent.State)
		r.awaitStatus(t, "second result", idleWithTurns(2))
		require.Eventually(t, func() bool { return r.entry(t).State == mail.StateDelivered }, waitFor, 10*time.Millisecond)
		time.Sleep(200 * time.Millisecond)
		assert.Equal(t, 1, r.countInLog(t, `"state":"delivered"`))
		in := r.awaitEvents(t, "message_in")
		require.Len(t, in, 1)
		assert.Equal(t, sent.ID, in[0]["id"])
		assert.Equal(t, "again", in[0]["body"])
		assert.Equal(t, "instruction", in[0]["msg_kind"])
		assert.NotContains(t, r.logs.String(), "unknown uuid", "a late second echo of a known uuid is not a warning")
		wire, err := os.ReadFile(uuids)
		require.NoError(t, err)
		lines := strings.Fields(string(wire))
		require.Len(t, lines, 2, "the prompt and the message each carry a uuid")
		assert.Equal(t, mail.UUIDFor(sent.ID), lines[1], "the line on the wire carries the uuid derived from the message id")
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

func TestMessageInEvent_redactsAndClips(t *testing.T) {
	t.Parallel()
	red := func(s string) string { return strings.ReplaceAll(s, "SECRET", "[x]") }
	now := time.Unix(1, 0)
	t.Run("a long body is redacted and cut at 8 KiB", func(t *testing.T) {
		t.Parallel()
		e := &mail.Entry{ID: "m1", Kind: mail.KindInstruction, Body: "SECRET " + strings.Repeat("a", 9000), Subject: "SECRET"}
		ev := MessageInEvent(e, 1, now, red)
		pl, _ := ev.Payload.(map[string]any)
		body, _ := pl["body"].(string)
		assert.LessOrEqual(t, len(body), 8<<10)
		assert.True(t, strings.HasPrefix(body, "[x] "), "the secret is masked: %q", body[:10])
		assert.NotContains(t, body, "SECRET")
		assert.Equal(t, true, pl["truncated"])
		assert.Equal(t, "[x]", pl["subject"])
	})
	t.Run("a short body is whole and not truncated", func(t *testing.T) {
		t.Parallel()
		e := &mail.Entry{ID: "m2", Kind: mail.KindInstruction, Body: "hi"}
		ev := MessageInEvent(e, 1, now, red)
		pl, _ := ev.Payload.(map[string]any)
		assert.Equal(t, "hi", pl["body"])
		assert.Equal(t, false, pl["truncated"])
	})
}

func TestSession_Send_queuedBehindAClosingClaude(t *testing.T) {
	t.Parallel()
	r := newRig(t, "auto")
	r.cfg.Run.Claude.IdleExit = 100 * time.Millisecond
	r.cfg.RunnerEnv["FAKECLAUDE_LINGER_MS"] = "3000" // claude is slow to exit after its stdin closes
	eof := filepath.Join(t.TempDir(), "eof")
	r.cfg.RunnerEnv["FAKECLAUDE_EOF"] = eof
	r.cfg.RunnerEnv["FAKECLAUDE_ECHO"] = "1"
	s := r.open(t)
	r.awaitStatus(t, "first result", idleWithTurns(1))
	// idle_exit closes stdin 100 ms after the turn; the fake then lingers.
	require.Eventually(t, func() bool { _, statErr := os.Stat(eof); return statErr == nil }, waitFor, 5*time.Millisecond, "claude's stdin was never closed")
	sent, err := s.Send(t.Context(), "wait for me")
	require.NoError(t, err)
	assert.Equal(t, "queued", sent.State)
	assert.Equal(t, mail.StateQueued, r.entry(t).State)
	assert.Equal(t, 0, r.countInLog(t, `"state":"written"`), "nothing is written while claude closes")
	require.Eventually(t, func() bool { return r.entry(t).State == mail.StateDelivered }, waitFor, 10*time.Millisecond)
	assert.Equal(t, 1, r.countInLog(t, `"state":"written"`))
	assert.Equal(t, 1, r.countInLog(t, `"state":"delivered"`))
	assert.Len(t, r.awaitEvents(t, "message_in"), 1)
}

func TestSession_Send_retryAfterDeathBeforeInitKeepsTheMessageID(t *testing.T) {
	t.Parallel()
	r := newRig(t, "auto")
	r.cfg.Run.Claude.IdleExit = 100 * time.Millisecond
	r.cfg.RunnerEnv["FAKECLAUDE_ECHO"] = "1"
	r.cfg.RunnerEnv["FAKECLAUDE_DIE_ONCE"] = filepath.Join(t.TempDir(), "died")
	uuids := filepath.Join(t.TempDir(), "uuids")
	r.cfg.RunnerEnv["FAKECLAUDE_UUIDS"] = uuids
	s := r.open(t)
	r.awaitStatus(t, "first result", idleWithTurns(1))
	// idle_exit closes stdin and claude exits, so the send starts a new claude.
	r.awaitEvents(t, "exit")
	sent, err := s.Send(t.Context(), "dieonce")
	require.NoError(t, err)
	require.NotEmpty(t, sent.ID)
	require.Eventually(t, func() bool { return r.entry(t).State == mail.StateDelivered }, waitFor, 10*time.Millisecond)
	r.awaitEvents(t, "message_in")
	time.Sleep(200 * time.Millisecond)
	assert.Equal(t, sent.ID, r.entry(t).ID)
	assert.Equal(t, 1, r.countInLog(t, `"state":"delivered"`))
	assert.Len(t, r.events(t, "message_in"), 1)
	wire, err := os.ReadFile(uuids)
	require.NoError(t, err)
	lines := strings.Fields(string(wire))
	require.Len(t, lines, 3, "the prompt, the message, and the message again after the retry")
	assert.Equal(t, mail.UUIDFor(sent.ID), lines[1])
	assert.Equal(t, mail.UUIDFor(sent.ID), lines[2], "the retry keeps the message's uuid")
}

// uuidsOf reads the uuids the fake claude saw on the wire, in order.
func uuidsOf(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	require.NoError(t, err)
	return strings.Fields(string(data))
}

func TestSession_inFlightMarkerNamesTheMessage(t *testing.T) {
	t.Parallel()
	t.Run("a message written to an idle session starts a turn whose marker names it", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "auto")
		r.cfg.RunnerEnv["FAKECLAUDE_ECHO"] = "1"
		s := r.open(t)
		r.awaitStatus(t, "first result", idleWithTurns(1))
		sent, err := s.Send(t.Context(), "hold")
		require.NoError(t, err)
		require.Eventually(t, func() bool { m := r.marker(t); return m != nil && m.Message == sent.ID }, waitFor, 10*time.Millisecond)
		assert.Positive(t, r.marker(t).Step)
	})
	t.Run("an echo that starts a turn by itself after a result writes the marker", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "auto")
		r.cfg.RunnerEnv["FAKECLAUDE_ECHO"] = "1"
		s := r.open(t)
		r.awaitStatus(t, "first result", idleWithTurns(1))
		sent, err := s.Send(t.Context(), "late")
		require.NoError(t, err)
		require.Eventually(t, func() bool { return r.entry(t).State == mail.StateDelivered }, waitFor, 10*time.Millisecond)
		// the result of the first answer cleared the marker; the echo put it back.
		require.Eventually(t, func() bool { m := r.marker(t); return m != nil && m.Message == sent.ID }, waitFor, 10*time.Millisecond)
	})
	t.Run("the result clears the marker with its message", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "auto")
		r.cfg.RunnerEnv["FAKECLAUDE_ECHO"] = "1"
		s := r.open(t)
		r.awaitStatus(t, "first result", idleWithTurns(1))
		_, err := s.Send(t.Context(), "again")
		require.NoError(t, err)
		r.awaitStatus(t, "second result", idleWithTurns(2))
		assert.Nil(t, r.marker(t))
	})
}

func TestSession_inFlightMarkerSurvivesAMessageInsideARunningTurn(t *testing.T) {
	t.Parallel()
	// gated starts a turn for message A that stays open, then writes B into it.
	gated := func(t *testing.T) (r *rig, a, b string, before *InFlight, gate string) {
		t.Helper()
		r = newRig(t, "auto")
		r.cfg.RunnerEnv["FAKECLAUDE_ECHO"] = "1"
		gate = filepath.Join(t.TempDir(), "gate")
		r.cfg.RunnerEnv["FAKECLAUDE_GATE"] = gate
		s := r.open(t)
		r.awaitStatus(t, "first result", idleWithTurns(1))
		sentA, err := s.Send(t.Context(), "gate")
		require.NoError(t, err)
		require.Eventually(t, func() bool { m := r.marker(t); return m != nil && m.Message == sentA.ID }, waitFor, 10*time.Millisecond)
		sentB, err := s.Send(t.Context(), "second")
		require.NoError(t, err)
		before = r.marker(t) // B's write may refresh it; the echo of B must not change it
		require.NotNil(t, before)
		return r, sentA.ID, sentB.ID, before, gate
	}
	t.Run("the marker still names the running turn's message after a second write", func(t *testing.T) {
		t.Parallel()
		r, a, b, before, gate := gated(t)
		require.NotEqual(t, a, b)
		m := r.marker(t)
		require.NotNil(t, m)
		assert.Equal(t, a, m.Message, "B was written into A's turn")
		assert.Equal(t, before.Step, m.Step)
		require.NoError(t, os.WriteFile(gate, nil, 0o600))
		require.Eventually(t, func() bool { return r.marker(t) == nil }, waitFor, 10*time.Millisecond, "the result clears the marker")
	})
	t.Run("an echo inside a running turn keeps the marker as it was", func(t *testing.T) {
		t.Parallel()
		r, a, b, before, gate := gated(t)
		require.Eventually(t, func() bool {
			got, err := r.store.Query(t.Context(), "ws-1", mail.Query{ID: b})
			return err == nil && len(got) == 1 && got[0].State == mail.StateDelivered
		}, waitFor, 10*time.Millisecond, "B's echo arrived while A's turn is open")
		m := r.marker(t)
		require.NotNil(t, m)
		assert.Equal(t, a, m.Message)
		assert.Equal(t, before.Step, m.Step)
		assert.True(t, before.Since.Equal(m.Since), "Since is unchanged: %v vs %v", before.Since, m.Since)
		require.NoError(t, os.WriteFile(gate, nil, 0o600))
		require.Eventually(t, func() bool { return r.marker(t) == nil }, waitFor, 10*time.Millisecond)
	})
}

func TestSession_Reconcile_resendsUnechoedMessagesOnce(t *testing.T) {
	t.Parallel()
	t.Run("a message written and never echoed is queued again and written once after the resume, with its uuid", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "auto")
		uuids := filepath.Join(t.TempDir(), "uuids")
		r.cfg.RunnerEnv["FAKECLAUDE_UUIDS"] = uuids
		s := r.open(t)
		r.awaitStatus(t, "first result", idleWithTurns(1))
		sent, err := s.Send(t.Context(), "lost")
		require.NoError(t, err)
		require.Equal(t, mail.StateWritten, r.entry(t).State)
		require.Eventually(t, func() bool { return len(uuidsOf(t, uuids)) == 2 }, waitFor, 10*time.Millisecond, "claude read the line before the shutdown")
		shutdown(t, s) // the daemon goes down with the line not taken (C5)
		r.cfg.RunnerEnv["FAKECLAUDE_ECHO"] = "1"
		s = r.open(t) // the restart reconciles
		require.Eventually(t, func() bool { return r.entry(t).State == mail.StateDelivered }, waitFor, 10*time.Millisecond)
		r.awaitEvents(t, "message_in")
		time.Sleep(200 * time.Millisecond)
		assert.Equal(t, 1, r.countInLog(t, `"state":"queued"`))
		assert.Equal(t, 1, r.countInLog(t, `"state":"delivered"`))
		assert.Len(t, r.events(t, "message_in"), 1)
		want := mail.UUIDFor(sent.ID)
		assert.Equal(t, []string{uuidsOf(t, uuids)[0], want, want}, uuidsOf(t, uuids), "written once before the restart and once after, one uuid")
		shutdown(t, s)
		r.open(t) // a second restart, after the echo
		time.Sleep(300 * time.Millisecond)
		assert.Equal(t, []string{uuidsOf(t, uuids)[0], want, want}, uuidsOf(t, uuids), "the second restart writes nothing")
		assert.Equal(t, 1, r.countInLog(t, `"state":"delivered"`))
	})
	t.Run("an echo in stream.jsonl with no receipt makes the message delivered and it is not written again", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "auto")
		uuids := filepath.Join(t.TempDir(), "uuids")
		r.cfg.RunnerEnv["FAKECLAUDE_UUIDS"] = uuids
		s := r.open(t)
		r.awaitStatus(t, "first result", idleWithTurns(1))
		sent, err := s.Send(t.Context(), "taken")
		require.NoError(t, err)
		require.Eventually(t, func() bool { return len(uuidsOf(t, uuids)) == 2 }, waitFor, 10*time.Millisecond, "the queued line is written before the shutdown")
		shutdown(t, s)
		before := uuidsOf(t, uuids)
		require.Len(t, before, 2)
		// the daemon saw the echo and died before the receipt.
		echo := `{"type":"user","uuid":"` + mail.UUIDFor(sent.ID) + `","isReplay":true,"message":{"role":"user","content":"taken"}}` + "\n"
		f, err := os.OpenFile(filepath.Join(r.files.Dir, "stream.jsonl"), os.O_APPEND|os.O_WRONLY, 0o600)
		require.NoError(t, err)
		_, err = f.WriteString(echo)
		require.NoError(t, err)
		require.NoError(t, f.Close())
		// a late second echo of the same uuid arrives after the restart.
		late := filepath.Join(t.TempDir(), "late.jsonl")
		require.NoError(t, os.WriteFile(late, []byte(echo), 0o600))
		r.cfg.RunnerEnv["FAKECLAUDE_REPLAY"] = late
		s = r.open(t)
		require.Eventually(t, func() bool { return r.entry(t).State == mail.StateDelivered }, waitFor, 10*time.Millisecond)
		assert.Equal(t, before, uuidsOf(t, uuids), "nothing is written for it again")
		_, err = s.Send(t.Context(), "replay")
		require.NoError(t, err)
		require.Eventually(t, func() bool { return len(uuidsOf(t, uuids)) == 3 }, waitFor, 10*time.Millisecond)
		r.awaitEvents(t, "message_in")
		time.Sleep(300 * time.Millisecond)
		assert.Equal(t, 1, r.countInLog(t, sent.ID, `"state":"delivered"`), "the late echo adds no receipt")
		assert.Len(t, r.events(t, "message_in"), 1, "and no second message_in")
		assert.Equal(t, 0, r.countInLog(t, `"state":"queued"`))
		assert.NotContains(t, r.logs.String(), "unknown uuid", "the echo found in stream.jsonl is known to the late one")
	})
	t.Run("an echo only in the rotated stream.1.jsonl makes the message delivered and it is not written again", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "auto")
		uuids := filepath.Join(t.TempDir(), "uuids")
		r.cfg.RunnerEnv["FAKECLAUDE_UUIDS"] = uuids
		s := r.open(t)
		r.awaitStatus(t, "first result", idleWithTurns(1))
		sent, err := s.Send(t.Context(), "rotated")
		require.NoError(t, err)
		require.Eventually(t, func() bool { return len(uuidsOf(t, uuids)) == 2 }, waitFor, 10*time.Millisecond, "the queued line is written before the shutdown")
		shutdown(t, s)
		before := uuidsOf(t, uuids)
		require.Len(t, before, 2)
		echo := `{"type":"user","uuid":"` + mail.UUIDFor(sent.ID) + `","isReplay":true,"message":{"role":"user","content":"rotated"}}` + "\n"
		require.NoError(t, os.WriteFile(filepath.Join(r.files.Dir, "stream.1.jsonl"), []byte(echo), 0o600))
		r.open(t)
		require.Eventually(t, func() bool { return r.entry(t).State == mail.StateDelivered }, waitFor, 10*time.Millisecond)
		time.Sleep(200 * time.Millisecond)
		assert.Equal(t, before, uuidsOf(t, uuids), "nothing is written for it again")
		assert.Equal(t, 0, r.countInLog(t, `"state":"queued"`))
	})
	t.Run("two unechoed messages are resent in seq order, each once", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "auto")
		uuids := filepath.Join(t.TempDir(), "uuids")
		r.cfg.RunnerEnv["FAKECLAUDE_UUIDS"] = uuids
		s := r.open(t)
		r.awaitStatus(t, "first result", idleWithTurns(1))
		one, err := s.Send(t.Context(), "one")
		require.NoError(t, err)
		two, err := s.Send(t.Context(), "two")
		require.NoError(t, err)
		require.Eventually(t, func() bool { return len(uuidsOf(t, uuids)) == 3 }, waitFor, 10*time.Millisecond, "claude read both lines before the shutdown")
		shutdown(t, s)
		r.cfg.RunnerEnv["FAKECLAUDE_ECHO"] = "1"
		r.open(t)
		require.Eventually(t, func() bool { return len(uuidsOf(t, uuids)) >= 5 }, waitFor, 10*time.Millisecond)
		require.Eventually(t, func() bool { return r.countInLog(t, `"state":"delivered"`) == 2 }, waitFor, 10*time.Millisecond)
		time.Sleep(200 * time.Millisecond)
		got := uuidsOf(t, uuids)
		require.Len(t, got, 5)
		assert.Equal(t, []string{mail.UUIDFor(one.ID), mail.UUIDFor(two.ID)}, got[1:3])
		assert.Equal(t, []string{mail.UUIDFor(one.ID), mail.UUIDFor(two.ID)}, got[3:], "resent in seq order")
		assert.Equal(t, 2, r.countInLog(t, `"state":"delivered"`))
	})
}
