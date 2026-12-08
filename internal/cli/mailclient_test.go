package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// downMailApp is a mail app with no daemon: nothing listens on its socket and
// autostart is off.
func downMailApp(t *testing.T) *mockedApp {
	t.Helper()
	e, _ := newDaemonlessMailApp(t)
	return e
}

// mailErrBody is the details of the JSON error on stderr.
func mailErrBody(t *testing.T, e *mockedApp) map[string]any {
	t.Helper()
	out := jsonObjectOf(t, e.stderr.String())
	return jsonObject(t, jsonObject(t, out)["error"])
}

func TestMailclient_daemonDown(t *testing.T) {
	verbs := map[string][]string{
		"send":       {"send", "a", "hello"},
		"ask":        {"ask", "a", "which one?"},
		"ask --wait": {"ask", "a", "which one?", "--wait", "1s"},
		"reply":      {"reply", "m-1", "yes"},
		"inbox":      {"inbox"},
		"inbox wait": {"inbox", "--wait", "1s"},
	}
	for name, args := range verbs {
		t.Run(name+" fails with daemon_unavailable, the hint, and writes no mail directory", func(t *testing.T) {
			e := downMailApp(t)
			code, _ := runMail(t, e, args...)
			require.Equal(t, exitFailed, code, e.stderr.String())
			assert.Equal(t, "daemon_unavailable", mailErrCode(t, e))
			assert.Contains(t, e.stderr.String(), "the ws daemon is not running; ask the person to start it (the desktop app does), then retry; nothing was stored")
			details := mailErrBody(t, e)["details"]
			assert.Contains(t, jsonObject(t, details), "socket")
			assert.Contains(t, jsonObject(t, details), "log")
			_, err := os.Stat(filepath.Join(e.app.paths.State, "mail"))
			assert.ErrorIs(t, err, os.ErrNotExist, "nothing may be written when the daemon is down")
		})
	}
}
