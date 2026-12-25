package claude

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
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
// unchanged when caller and hooks are nil, else ws's
// {"worktree":{"bgIsolation":"none"}} deep-merged over caller (objects
// recurse; otherwise ws's value wins), as compact JSON with sorted keys. hooks
// is the "hooks" object to add: each event's entries go after the caller's,
// and a caller's hooks that ws can't add to is ErrSettingsArg.
func MergeSettings(caller, hooks map[string]any) (string, error) {
	if caller == nil && hooks == nil {
		return noWorktreeSettings, nil
	}
	var ours map[string]any
	if err := json.Unmarshal([]byte(noWorktreeSettings), &ours); err != nil {
		return "", err
	}
	merged := mergeMaps(caller, ours)
	if hooks != nil {
		// ws's own are checked too: an entry that isn't a list would be lost.
		for _, settings := range []map[string]any{caller, {"hooks": hooks}} {
			if err := checkHooks(settings); err != nil {
				return "", err
			}
		}
		merged["hooks"] = appendHooks(caller, hooks)
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(merged); err != nil {
		return "", err
	}
	return strings.TrimSpace(buf.String()), nil
}

// checkHooks refuses a "hooks" in the caller's settings that isn't an object
// of lists, one per event: ws adds its own entries to those lists.
func checkHooks(caller map[string]any) error {
	value, ok := caller["hooks"]
	if !ok {
		return nil
	}
	events, ok := value.(map[string]any)
	if !ok {
		return settingsErr("hooks is not an object")
	}
	for event, entries := range events {
		if _, ok := entries.([]any); !ok {
			return settingsErr("hooks.%q is not a list", event)
		}
	}
	return nil
}

// appendHooks is the caller's hooks, which checkHooks accepted, with each
// event's entries of hooks after them. Neither map is changed.
func appendHooks(caller, hooks map[string]any) map[string]any {
	theirs, _ := caller["hooks"].(map[string]any)
	out := make(map[string]any, len(theirs)+len(hooks))
	maps.Copy(out, theirs)
	for event, entries := range hooks {
		have, _ := out[event].([]any)
		add, _ := entries.([]any) // checked by MergeSettings
		out[event] = append(slices.Clone(have), add...)
	}
	return out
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
