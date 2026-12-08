package agent

import (
	"bytes"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"slices"
	"unicode/utf8"
)

// Size limits of a transcript (design §3.3). LineCap is enforced by CapEvent;
// the others are the writers' limits on their own fields.
const (
	TextCap    = 2 << 10
	ContentCap = 8 << 10
	BodyCap    = 8 << 10
	LineCap    = 64 << 10
	FileCap    = 64 << 20
)

// CapEvent cuts ev's string payload fields so its line fits LineCap, the
// largest field first, never inside a rune. When it cuts, it sets
// "truncated": true on the payload. An event that fits is left as it is.
func CapEvent(ev *Event) error {
	line, err := encodeEvent(*ev)
	if err != nil {
		return err
	}
	if len(line)+1 <= LineCap {
		return nil
	}
	obj, err := payloadObject(ev.Payload)
	if err != nil {
		return err
	}
	obj["truncated"] = true
	ev.Payload = obj
	for {
		line, err = encodeEvent(*ev)
		if err != nil {
			return err
		}
		excess := len(line) + 1 - LineCap
		if excess <= 0 {
			return nil
		}
		field, ok := largestString(obj)
		if !ok || field.value == "" {
			return fmt.Errorf("event %s is %d bytes over LineCap with no string left to cut", ev.Kind, excess)
		}
		field.set(prefixAtRune(field.value, len(field.value)-excess))
	}
}

// NextSeq is 1 + the seq of path's last complete line; for a v0 file, or a
// last line that does not decode, 1 + the number of complete lines; 1 for a
// missing or empty file. A last line with no newline is a torn write and is
// not counted.
func NextSeq(path string) (int64, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return 1, nil
	}
	if err != nil {
		return 0, fmt.Errorf("reading transcript seq: %w", err)
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return 0, fmt.Errorf("reading transcript seq: %w", err)
	}
	last, err := lastCompleteLine(f, info.Size())
	if err != nil {
		return 0, fmt.Errorf("reading transcript seq: %w", err)
	}
	if last == nil {
		return 1, nil
	}
	var head struct {
		V   int   `json:"v"`
		Seq int64 `json:"seq"`
	}
	// A last line that does not decode is read as v0, so a corrupt file still
	// opens; the reader reports the corruption when it reads the file.
	if err := json.Unmarshal(last, &head); err != nil || head.V == 0 {
		n, err := countCompleteLines(f, info.Size())
		if err != nil {
			return 0, fmt.Errorf("reading transcript seq: %w", err)
		}
		return n + 1, nil //nolint:nilerr // a line that does not decode is v0; the reader reports it.
	}
	return head.Seq + 1, nil
}

// lastCompleteLine is the last non-empty line of f that ends in a newline, or
// nil when there is none. It reads a window from the end, doubling it until
// the line is whole, so a large file costs the size of its last line.
func lastCompleteLine(f *os.File, size int64) ([]byte, error) {
	window := int64(LineCap) * 2
	for {
		start := max(size-window, 0)
		buf := make([]byte, size-start)
		if _, err := f.ReadAt(buf, start); err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		if start > 0 {
			// The window may begin inside a line: drop up to the first newline.
			_, rest, ok := bytes.Cut(buf, []byte{'\n'})
			if !ok {
				window *= 2
				continue
			}
			buf = rest
		}
		lines := completeLines(buf)
		if len(lines) > 0 {
			return lines[len(lines)-1], nil
		}
		if start == 0 {
			return nil, nil
		}
		window *= 2
	}
}

// countCompleteLines is the number of non-empty lines of f that end in a
// newline, counted in chunks so the file is never held whole.
func countCompleteLines(f *os.File, size int64) (int64, error) {
	var (
		n       int64
		buf     = make([]byte, 64<<10)
		offset  int64
		pending bool // the line since the last newline has content
	)
	for offset < size {
		got, err := f.ReadAt(buf[:min(int64(len(buf)), size-offset)], offset)
		if err != nil && !errors.Is(err, io.EOF) {
			return 0, err
		}
		if got == 0 {
			break
		}
		for _, c := range buf[:got] {
			if c == '\n' {
				if pending {
					n++
				}
				pending = false
			} else {
				pending = true
			}
		}
		offset += int64(got)
	}
	return n, nil
}

// completeLines returns the non-empty lines that end in a newline.
func completeLines(raw []byte) [][]byte {
	complete, _, ok := bytes.CutLast(raw, []byte{'\n'})
	if !ok {
		return nil
	}
	var lines [][]byte
	for line := range bytes.SplitSeq(complete, []byte{'\n'}) {
		if len(line) > 0 {
			lines = append(lines, line)
		}
	}
	return lines
}

// strField is a string inside a decoded JSON value, with a setter.
type strField struct {
	value string
	set   func(string)
}

// largestString is the longest string in obj, at any depth.
func largestString(obj map[string]any) (strField, bool) {
	var best strField
	found := false
	for _, f := range stringFields(obj, nil) {
		if !found || len(f.value) > len(best.value) {
			best, found = f, true
		}
	}
	return best, found
}

// stringFields appends every string in a decoded JSON value, in key order.
func stringFields(v any, out []strField) []strField {
	switch x := v.(type) {
	case map[string]any:
		for _, k := range slices.Sorted(maps.Keys(x)) {
			if s, ok := x[k].(string); ok {
				out = append(out, strField{value: s, set: func(n string) { x[k] = n }})
				continue
			}
			out = stringFields(x[k], out)
		}
	case []any:
		for i := range x {
			if s, ok := x[i].(string); ok {
				out = append(out, strField{value: s, set: func(n string) { x[i] = n }})
				continue
			}
			out = stringFields(x[i], out)
		}
	}
	return out
}

// prefixAtRune is the longest prefix of s of at most n bytes that ends on a
// rune boundary.
func prefixAtRune(s string, n int) string {
	if n >= len(s) {
		return s
	}
	if n <= 0 {
		return ""
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
