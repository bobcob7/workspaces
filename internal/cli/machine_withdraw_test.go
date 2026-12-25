package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/mail"
)

func TestMachineWithdraw(t *testing.T) {
	ask := func(t *testing.T, e *mockedApp) string {
		t.Helper()
		code, out := runMail(t, e, "ask", "parent", "x?")
		require.Equal(t, exitOK, code, e.stderr.String())
		id, ok := out["id"].(string)
		require.True(t, ok)
		return id
	}
	t.Run("cancels an open question", func(t *testing.T) {
		e := newMailApp(t)
		id := ask(t, e)
		code, out := runMail(t, e, "withdraw", id)
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, id, out["id"])
		assert.Equal(t, "cancelled", out["state"])
		assert.Equal(t, mail.StateCancelled, stateOf(t, e, id))
	})
	t.Run("an answered question is already_answered", func(t *testing.T) {
		e := newMailApp(t)
		id := ask(t, e)
		seed(t, e, &mail.Message{Kind: mail.KindAnswer, From: agentParty("boss"), To: agentParty("plan"), ReplyTo: id, Thread: id, Body: "v2"})
		code, _ := runMail(t, e, "withdraw", id)
		assert.Equal(t, exitRefused, code)
		assert.Equal(t, "already_answered", mailErrCode(t, e))
	})
	t.Run("takes exactly one id", func(t *testing.T) {
		e := newMailApp(t)
		code, _ := runMail(t, e, "withdraw")
		assert.Equal(t, exitUsage, code)
	})
	t.Run("refuses when WS_AGENT_WORKSPACE names another workspace", func(t *testing.T) {
		e := newMailApp(t)
		e.app.environ = append(e.app.environ, "WS_AGENT_WORKSPACE=other")
		code, _ := runMail(t, e, "withdraw", "m-1")
		assert.Equal(t, exitRefused, code)
		assert.Equal(t, "caller_mismatch", mailErrCode(t, e))
	})
}

func TestPersonErrorCodes(t *testing.T) {
	for _, code := range []errorCode{codeUseParent, codeLoopRun, codePersonUnavailable} {
		t.Run(string(code), func(t *testing.T) {
			assert.True(t, code.known())
			assert.Equal(t, exitRefused, code.exitCode())
		})
	}
}
