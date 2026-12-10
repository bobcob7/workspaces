package claudehost

import (
	"fmt"

	"github.com/bobcob7/workspaces/internal/agent"
)

// eventWriter appends events to the headless transcript through
// agent.Transcript, so the seq, caps, redaction, size marker and the file lock
// that guards against another handle (ws machine result) are the ones every
// transcript has (design §3.3).
type eventWriter struct {
	tr *agent.Transcript
}

// newEventWriter opens path for appending, mode 0o600. The next event
// continues the file's seq. red redacts every string; nil leaves them as
// they are.
func newEventWriter(path string, red func(string) string) (*eventWriter, error) {
	tr, err := agent.OpenTranscriptFunc(path, red)
	if err != nil {
		return nil, fmt.Errorf("opening the transcript: %w", err)
	}
	return &eventWriter{tr: tr}, nil
}

// write appends ev.
func (w *eventWriter) write(ev agent.Event) error { //nolint:gocritic // hugeParam: Event is passed by value, as design section 3.4 states.
	return w.tr.Write(ev)
}

// Close closes the file. Writes are unbuffered, so there is nothing to flush.
func (w *eventWriter) Close() error {
	return w.tr.Close()
}
