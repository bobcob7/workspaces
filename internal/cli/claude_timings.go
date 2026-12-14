package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/bobcob7/workspaces/internal/atomicfile"
)

// claudeTimings are the marks ws claude records for a started session
// (Ask Phase 0, S6), in Unix milliseconds.
type claudeTimings struct {
	WSStarted      int64 `json:"ws_started"`
	WorkspaceReady int64 `json:"workspace_ready"`
	SessionStarted int64 `json:"session_started"`
}

// timingsDoc is state/<id>/timings.json as ws writes it.
type timingsDoc struct {
	V         int           `json:"v"`
	Workspace string        `json:"workspace"`
	WS        claudeTimings `json:"ws"`
}

const timingsFileName = "timings.json"

// writeTimings writes state/<id>/timings.json through atomicfile.Write
// (mode 0o600, creating state/<id> with 0o700 if needed). A failure is a
// warning (a.warnOnce), never an error: the session has already started.
func (a *App) writeTimings(id string, t claudeTimings) {
	dir := filepath.Join(a.paths.State, id)
	data, err := json.Marshal(timingsDoc{V: 1, Workspace: id, WS: t})
	if err == nil {
		err = os.MkdirAll(dir, 0o700)
	}
	if err == nil {
		err = atomicfile.Write(filepath.Join(dir, timingsFileName), data, 0o600)
	}
	if err != nil {
		a.warnOnce(fmt.Sprintf("recording timings: %v", err))
	}
}
