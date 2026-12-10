package claudehost

import (
	"bufio"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/agent"
)

// readLines returns the transcript's lines, each decoded.
func readLines(t *testing.T, path string) []map[string]any {
	t.Helper()
	f, err := os.Open(path)
	require.NoError(t, err)
	defer f.Close()
	var out []map[string]any
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		var m map[string]any
		require.NoError(t, json.Unmarshal(sc.Bytes(), &m))
		out = append(out, m)
	}
	require.NoError(t, sc.Err())
	return out
}

func TestNewEventWriter(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	ev := func(kind string, payload map[string]any) agent.Event {
		return agent.Event{Time: now, Step: 2, Kind: kind, Payload: payload}
	}
	t.Run("a new file is 0600 and its lines carry v:1 and gapless seq", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "transcript.jsonl")
		w, err := newEventWriter(path, nil)
		require.NoError(t, err)
		for range 3 {
			require.NoError(t, w.write(ev("response", map[string]any{"content": "hi"})))
		}
		require.NoError(t, w.Close())
		info, err := os.Stat(path)
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
		lines := readLines(t, path)
		require.Len(t, lines, 3)
		for i, l := range lines {
			assert.EqualValues(t, 1, l["v"])
			assert.EqualValues(t, i+1, l["seq"])
			assert.Equal(t, "response", l["kind"])
			assert.Equal(t, "hi", l["content"])
		}
	})
	t.Run("reopening continues the seq", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "transcript.jsonl")
		w, err := newEventWriter(path, nil)
		require.NoError(t, err)
		require.NoError(t, w.write(ev("start", nil)))
		require.NoError(t, w.write(ev("exit", nil)))
		require.NoError(t, w.Close())
		w, err = newEventWriter(path, nil)
		require.NoError(t, err)
		require.NoError(t, w.write(ev("start", nil)))
		require.NoError(t, w.Close())
		lines := readLines(t, path)
		require.Len(t, lines, 3)
		assert.EqualValues(t, 3, lines[2]["seq"])
	})
	t.Run("a v0 file starts at its line count plus one", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "transcript.jsonl")
		old := `{"time":"2026-12-06T10:00:00Z","step":0,"kind":"start"}` + "\n" +
			`{"time":"2026-12-06T10:00:01Z","step":0,"kind":"exit"}` + "\n"
		require.NoError(t, os.WriteFile(path, []byte(old), 0o600))
		w, err := newEventWriter(path, nil)
		require.NoError(t, err)
		require.NoError(t, w.write(ev("start", nil)))
		require.NoError(t, w.Close())
		lines := readLines(t, path)
		assert.EqualValues(t, 3, lines[2]["seq"])
	})
	t.Run("strings, nested ones too, are redacted", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "transcript.jsonl")
		w, err := newEventWriter(path, canaryRedact)
		require.NoError(t, err)
		require.NoError(t, w.write(ev("response", map[string]any{
			"content":    "CANARY text",
			"tool_calls": []map[string]any{{"arguments": "CANARY"}},
		})))
		require.NoError(t, w.Close())
		raw, err := os.ReadFile(path)
		require.NoError(t, err)
		assert.NotContains(t, string(raw), "CANARY")
		assert.Contains(t, string(raw), "[redacted] text")
	})
	t.Run("a line over the cap is cut and marked truncated", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "transcript.jsonl")
		w, err := newEventWriter(path, nil)
		require.NoError(t, err)
		require.NoError(t, w.write(ev("response", map[string]any{"content": strings.Repeat("x", agent.LineCap*2)})))
		require.NoError(t, w.Close())
		raw, err := os.ReadFile(path)
		require.NoError(t, err)
		assert.LessOrEqual(t, len(raw), agent.LineCap)
		lines := readLines(t, path)
		require.Len(t, lines, 1)
		assert.Equal(t, true, lines[0]["truncated"])
	})
	t.Run("past the file cap one size marker is written, then only the kept kinds", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "transcript.jsonl")
		f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o600)
		require.NoError(t, err)
		require.NoError(t, f.Truncate(agent.FileCap)) // a sparse file at the cap
		require.NoError(t, f.Close())
		w, err := newEventWriter(path, nil)
		require.NoError(t, err)
		require.NoError(t, w.write(ev("response", map[string]any{"content": "dropped"})))
		require.NoError(t, w.write(ev("usage", map[string]any{"input_tokens": 1})))
		require.NoError(t, w.write(ev("tool_result", map[string]any{"text": "dropped"})))
		require.NoError(t, w.write(ev("message_in", map[string]any{"id": "m-1", "body": "secret body"})))
		require.NoError(t, w.write(ev("exit", nil)))
		require.NoError(t, w.Close())
		raw, err := os.ReadFile(path)
		require.NoError(t, err)
		tail := string(raw[agent.FileCap:])
		assert.Equal(t, 1, strings.Count(tail, `"reason":"size"`))
		assert.NotContains(t, tail, "dropped")
		assert.NotContains(t, tail, "secret body")
		var kinds []string
		for l := range strings.SplitSeq(strings.TrimSpace(tail), "\n") {
			var m map[string]any
			require.NoError(t, json.Unmarshal([]byte(l), &m))
			kinds = append(kinds, asString(t, m["kind"]))
		}
		assert.Equal(t, []string{"truncated", "usage", "message_in", "exit"}, kinds)
	})
	t.Run("reopening a capped file does not write a second marker", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "transcript.jsonl")
		f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o600)
		require.NoError(t, err)
		require.NoError(t, f.Truncate(agent.FileCap))
		require.NoError(t, f.Close())
		for range 2 {
			w, openErr := newEventWriter(path, nil)
			require.NoError(t, openErr)
			require.NoError(t, w.write(ev("exit", nil)))
			require.NoError(t, w.Close())
		}
		raw, err := os.ReadFile(path)
		require.NoError(t, err)
		assert.Equal(t, 1, strings.Count(string(raw[agent.FileCap:]), `"reason":"size"`))
	})
	t.Run("a structured_result appended by another handle between two writes keeps seq gapless", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "transcript.jsonl")
		w, err := newEventWriter(path, nil)
		require.NoError(t, err)
		require.NoError(t, w.write(ev("usage", map[string]any{"input_tokens": 1})))
		other, err := agent.OpenTranscript(path, nil)
		require.NoError(t, err)
		require.NoError(t, other.Write(ev(agent.KindStructuredResult, map[string]any{"verdict": "PASS"})))
		require.NoError(t, other.Close())
		require.NoError(t, w.write(ev("usage", map[string]any{"input_tokens": 2})))
		require.NoError(t, w.Close())
		lines := readLines(t, path)
		require.Len(t, lines, 3)
		for i, l := range lines {
			assert.EqualValues(t, i+1, l["seq"])
		}
		assert.Equal(t, "structured_result", lines[1]["kind"])
	})
	t.Run("an event that cannot be capped leaves a placeholder and a seq, not a gap", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "transcript.jsonl")
		w, err := newEventWriter(path, nil)
		require.NoError(t, err)
		huge := make([]any, 40000)
		for i := range huge {
			huge[i] = i
		}
		require.NoError(t, w.write(ev("usage", map[string]any{"nums": huge})))
		require.NoError(t, w.write(ev("exit", nil)))
		require.NoError(t, w.Close())
		lines := readLines(t, path)
		require.Len(t, lines, 2)
		assert.Equal(t, "truncated", lines[0]["kind"])
		assert.Equal(t, "line", lines[0]["reason"])
		assert.Equal(t, "usage", lines[0]["dropped_kind"])
		assert.EqualValues(t, 2, lines[1]["seq"])
	})
	t.Run("an unopenable path is an error", func(t *testing.T) {
		t.Parallel()
		_, err := newEventWriter(filepath.Join(t.TempDir(), "missing", "t.jsonl"), nil)
		require.Error(t, err)
	})
}
