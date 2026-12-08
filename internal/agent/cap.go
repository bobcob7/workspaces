package agent

import (
	"bytes"
	json "encoding/json/v2"
	"errors"
	"fmt"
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
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return 1, nil
	}
	if err != nil {
		return 0, fmt.Errorf("reading transcript seq: %w", err)
	}
	lines := completeLines(raw)
	if len(lines) == 0 {
		return 1, nil
	}
	var last struct {
		V   int   `json:"v"`
		Seq int64 `json:"seq"`
	}
	// A last line that does not decode is read as v0, so a corrupt file still
	// opens; the reader reports the corruption when it reads the file.
	if err := json.Unmarshal(lines[len(lines)-1], &last); err != nil || last.V == 0 {
		return int64(len(lines)) + 1, nil //nolint:nilerr // a line that does not decode is v0; the reader reports it.
	}
	return last.Seq + 1, nil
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
