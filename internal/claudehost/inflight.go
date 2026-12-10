package claudehost

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/bobcob7/workspaces/internal/atomicfile"
)

const inflightFile = "inflight.json"

// InFlight is the marker of a turn that started and has no result yet
// (design §8). It holds no message text. Message is the mailbox id of the
// message that started the turn, when a streamed message did.
type InFlight struct {
	Step    int       `json:"step"`
	Since   time.Time `json:"since"`
	Message string    `json:"message,omitempty"`
}

// WriteInFlight writes the marker in dir, atomically, mode 0600.
func WriteInFlight(dir string, f InFlight) error {
	data, err := json.Marshal(f)
	if err != nil {
		return fmt.Errorf("encoding the in-flight marker: %w", err)
	}
	if err = atomicfile.Write(filepath.Join(dir, inflightFile), data, 0o600); err != nil {
		return fmt.Errorf("writing the in-flight marker: %w", err)
	}
	return nil
}

// ReadInFlight reads the marker in dir; it returns nil, nil when there is none.
func ReadInFlight(dir string) (*InFlight, error) {
	data, err := os.ReadFile(filepath.Join(dir, inflightFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil //nolint:nilnil // no marker is not an error: it means no turn is in flight.
	}
	if err != nil {
		return nil, fmt.Errorf("reading the in-flight marker: %w", err)
	}
	var f InFlight
	if err = json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("decoding the in-flight marker: %w", err)
	}
	return &f, nil
}

// ClearInFlight removes the marker; none is fine.
func ClearInFlight(dir string) error {
	if err := os.Remove(filepath.Join(dir, inflightFile)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("removing the in-flight marker: %w", err)
	}
	return nil
}
