package claude

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"strings"
)

// maxSettingsBytes is the longest inline --settings value ws accepts.
const maxSettingsBytes = 65536

// ErrSettingsArg means the caller's --settings isn't one inline JSON object
// (ADR 0024).
var ErrSettingsArg = errors.New("--settings through ws takes one inline JSON object; a settings file isn't accepted: put it in .claude/settings.json instead")

// settingsErr is ErrSettingsArg with the reason, so errors.Is still matches.
func settingsErr(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrSettingsArg, fmt.Sprintf(format, args...))
}

// SplitSettings removes the one --settings (as "--settings v" or "--settings=v")
// before any "--" from args, and returns its decoded object (nil when absent)
// and the rest of args in order.
func SplitSettings(args []string) (map[string]any, []string, error) {
	var caller map[string]any
	found, wantValue := false, false
	rest := make([]string, 0, len(args))
	for i, arg := range args {
		var value string
		switch {
		case wantValue:
			wantValue, value = false, arg
		case arg == "--":
			rest = append(rest, args[i:]...)
			return caller, rest, nil
		case arg == "--settings":
			wantValue = true
			continue
		case strings.HasPrefix(arg, "--settings="):
			value = strings.TrimPrefix(arg, "--settings=")
		default:
			rest = append(rest, arg)
			continue
		}
		if found {
			return nil, nil, settingsErr("given more than once")
		}
		obj, err := decodeSettings(value)
		if err != nil {
			return nil, nil, err
		}
		caller, found = obj, true
	}
	if wantValue {
		return nil, nil, settingsErr("no value after --settings")
	}
	return caller, rest, nil
}

// decodeSettings decodes one inline JSON object value.
func decodeSettings(value string) (map[string]any, error) {
	value = strings.TrimSpace(value)
	if len(value) > maxSettingsBytes {
		return nil, settingsErr("over %d bytes", maxSettingsBytes)
	}
	if !strings.HasPrefix(value, "{") {
		return nil, settingsErr("not a JSON object")
	}
	dec := json.NewDecoder(strings.NewReader(value))
	dec.UseNumber()
	var obj map[string]any
	if err := dec.Decode(&obj); err != nil {
		return nil, settingsErr("%v", err)
	}
	if obj == nil {
		return nil, settingsErr("not a JSON object")
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, settingsErr("text after the JSON object")
	}
	return obj, nil
}

// MergeSettings returns the --settings value Start passes: noWorktreeSettings
// unchanged when caller is nil, else ws's {"worktree":{"bgIsolation":"none"}}
// deep-merged over caller (objects recurse; otherwise ws's value wins), as
// compact JSON with sorted keys.
func MergeSettings(caller map[string]any) (string, error) {
	if caller == nil {
		return noWorktreeSettings, nil
	}
	var ours map[string]any
	if err := json.Unmarshal([]byte(noWorktreeSettings), &ours); err != nil {
		return "", err
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(mergeMaps(caller, ours)); err != nil {
		return "", err
	}
	return strings.TrimSpace(buf.String()), nil
}

// mergeMaps returns base with over merged on top: objects recurse, any other
// value in over wins.
func mergeMaps(base, over map[string]any) map[string]any {
	out := make(map[string]any, len(base)+len(over))
	maps.Copy(out, base)
	for k, v := range over {
		bm, bok := out[k].(map[string]any)
		om, ook := v.(map[string]any)
		if bok && ook {
			out[k] = mergeMaps(bm, om)
			continue
		}
		out[k] = v
	}
	return out
}
