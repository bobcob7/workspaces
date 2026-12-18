package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/bobcob7/workspaces/internal/atomicfile"
)

// claudeTimings are the ws marks of a started session, in Unix
// milliseconds. The latency baseline (docs/design/ask-phase0/baseline.md)
// reads them from timings.json.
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

// writeTimings records t. A failure is a warning, not an error: the session
// has already started.
func (a *App) writeTimings(id string, t claudeTimings) {
	if err := a.saveTimings(id, t); err != nil {
		a.warnOnce(fmt.Sprintf("recording timings: %v", err))
	}
}

// saveTimings writes state/<id>/timings.json, naming the step that failed.
func (a *App) saveTimings(id string, t claudeTimings) error {
	dir := filepath.Join(a.paths.State, id)
	data, err := json.Marshal(timingsDoc{V: 1, Workspace: id, WS: t})
	if err != nil {
		return fmt.Errorf("encoding timings: %w", err)
	}
	if err = os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("creating state dir: %w", err)
	}
	if err = atomicfile.Write(filepath.Join(dir, timingsFileName), data, 0o600); err != nil {
		return fmt.Errorf("writing timings.json: %w", err)
	}
	return nil
}
