package claudehost

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/bobcob7/workspaces/internal/agent"
)

// eventWriter appends events to the headless transcript with the rules of
// agent.Transcript (design §3.3): v and seq on every line, every string
// redacted, a line capped at agent.LineCap, and past agent.FileCap one size
// marker and then only the kinds that section keeps.
type eventWriter struct {
	file   *os.File
	red    func(string) string
	seq    int64 // the next event's seq
	size   int64 // bytes in the file, including what was there at open
	capped bool  // FileCap was reached and the size marker written
}

// sizeMarker is how the size marker starts after the line head; see
// agent.Transcript, which writes the same line.
const sizeMarker = `"kind":"truncated","reason":"size"`

// newEventWriter opens path for appending, mode 0o600. The next event
// continues the file's seq (agent.NextSeq). red redacts every string; nil
// leaves them as they are.
func newEventWriter(path string, red func(string) string) (*eventWriter, error) {
	seq, err := agent.NextSeq(path)
	if err != nil {
		return nil, fmt.Errorf("reading the transcript's seq: %w", err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, fmt.Errorf("opening the transcript: %w", err)
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("opening the transcript: %w", err)
	}
	w := &eventWriter{file: f, red: redactor(red), seq: seq, size: info.Size()}
	if w.size >= agent.FileCap {
		w.capped, err = hasSizeMarker(path, w.size)
		if err != nil {
			_ = f.Close()
			return nil, err
		}
	}
	return w, nil
}

// hasSizeMarker reports whether the file holds the size marker. It is
// written at the first write once the file is at FileCap, so only the bytes
// from that offset are read.
func hasSizeMarker(path string, size int64) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, fmt.Errorf("reading the transcript tail: %w", err)
	}
	defer func() { _ = f.Close() }()
	tail := make([]byte, size-agent.FileCap)
	if _, err := f.ReadAt(tail, agent.FileCap); err != nil && !errors.Is(err, io.EOF) {
		return false, fmt.Errorf("reading the transcript tail: %w", err)
	}
	return bytes.Contains(tail, []byte(sizeMarker)), nil
}

// write appends ev.
func (w *eventWriter) write(ev agent.Event) error { //nolint:gocritic // hugeParam: Event is passed by value, as design section 3.4 states.
	if !w.capped && w.size >= agent.FileCap {
		w.capped = true
		marker := agent.Event{Time: ev.Time, Step: ev.Step, Kind: agent.KindTruncated, Payload: map[string]any{"reason": "size"}}
		if err := w.writeLine(marker); err != nil {
			return err
		}
	}
	if w.capped && !keptWhenCapped(ev.Kind) {
		return nil
	}
	return w.writeLine(ev)
}

// keptWhenCapped reports whether a transcript past agent.FileCap still takes
// the kind (design §3.3).
func keptWhenCapped(kind string) bool {
	switch kind {
	case agent.KindStart, agent.KindUsage, agent.KindResult, agent.KindStructuredResult, agent.KindBlocked,
		agent.KindInterrupted, agent.KindRestart, agent.KindExit, agent.KindMessageIn, agent.KindMessageOut:
		return true
	}
	return false
}

// writeLine encodes ev with the next seq and appends it as one line.
func (w *eventWriter) writeLine(ev agent.Event) error { //nolint:gocritic // hugeParam: Event is passed by value, as design section 3.4 states.
	ev.V = agent.SchemaVersion
	ev.Seq = w.seq
	line, err := w.encode(ev)
	if err != nil {
		return err
	}
	line = append(line, '\n')
	if _, err := w.file.Write(line); err != nil {
		return fmt.Errorf("writing the transcript: %w", err)
	}
	w.seq++
	w.size += int64(len(line))
	return nil
}

// encode redacts ev, then caps it: a cut through a secret would leave a
// fragment the redactor no longer recognises.
func (w *eventWriter) encode(ev agent.Event) ([]byte, error) { //nolint:gocritic // hugeParam: Event is passed by value, as design section 3.4 states.
	raw, err := json.Marshal(ev.Payload)
	if err != nil {
		return nil, fmt.Errorf("encoding %s: %w", ev.Kind, err)
	}
	var body map[string]any
	if err = json.Unmarshal(raw, &body); err != nil {
		return nil, fmt.Errorf("decoding the payload of %s: %w", ev.Kind, err)
	}
	if body == nil {
		body = map[string]any{}
	}
	if w.capped && (ev.Kind == agent.KindMessageIn || ev.Kind == agent.KindMessageOut) {
		delete(body, "body")
	}
	ev.Payload = w.redact(body)
	if err = agent.CapEvent(&ev); err != nil {
		return nil, fmt.Errorf("capping %s: %w", ev.Kind, err)
	}
	line, err := json.Marshal(ev)
	if err != nil {
		return nil, fmt.Errorf("encoding %s: %w", ev.Kind, err)
	}
	return line, nil
}

// redact replaces the strings in a decoded JSON value, recursively.
func (w *eventWriter) redact(v any) any {
	switch x := v.(type) {
	case string:
		return w.red(x)
	case []any:
		for i := range x {
			x[i] = w.redact(x[i])
		}
	case map[string]any:
		for k, val := range x {
			x[k] = w.redact(val)
		}
	}
	return v
}

// Close closes the file.
func (w *eventWriter) Close() error {
	return w.file.Close()
}
