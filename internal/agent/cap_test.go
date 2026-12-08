package agent

import (
	"fmt"
	json "encoding/json/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCapEvent(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	t.Run("leaves an event that fits LineCap as it is", func(t *testing.T) {
		payload := ToolResultEvent{ID: "1", Name: "run", OK: true, Text: "short"}
		ev := Event{Time: at, Step: 1, Kind: KindToolResult, Payload: payload}
		require.NoError(t, CapEvent(&ev))
		assert.Equal(t, payload, ev.Payload)
	})
	t.Run("leaves a line of exactly LineCap alone and cuts one of LineCap+1", func(t *testing.T) {
		build := func(n int) Event {
			return Event{Time: at, Step: 1, Kind: KindToolResult, Payload: map[string]any{"text": strings.Repeat("x", n)}}
		}
		base, err := encodeEvent(build(0))
		require.NoError(t, err)
		fill := LineCap - 1 - len(base)
		exact := build(fill)
		require.NoError(t, CapEvent(&exact))
		raw, err := encodeEvent(exact)
		require.NoError(t, err)
		assert.Equal(t, LineCap, len(raw)+1)
		assert.NotContains(t, string(raw), `"truncated"`)
		over := build(fill + 1)
		require.NoError(t, CapEvent(&over))
		raw, err = encodeEvent(over)
		require.NoError(t, err)
		assert.LessOrEqual(t, len(raw)+1, LineCap)
		assert.Contains(t, string(raw), `"truncated":true`)
	})
	t.Run("cuts a 100 KiB tool result to a line of at most LineCap with truncated true", func(t *testing.T) {
		ev := Event{Time: at, Step: 1, Kind: KindToolResult, Payload: ToolResultEvent{
			ID: "1", Name: "run", OK: true, Text: strings.Repeat("x", 100<<10),
		}}
		require.NoError(t, CapEvent(&ev))
		raw, err := json.Marshal(ev)
		require.NoError(t, err)
		assert.LessOrEqual(t, len(raw)+1, LineCap)
		var got map[string]any
		require.NoError(t, json.Unmarshal(raw, &got))
		assert.Equal(t, true, got["truncated"])
		assert.Equal(t, "run", got["name"], "a short field is not cut")
	})
	t.Run("cuts the largest string field first", func(t *testing.T) {
		ev := Event{Time: at, Step: 1, Kind: KindToolResult, Payload: ToolResultEvent{
			ID: "1", Name: strings.Repeat("n", 10), OK: true, Text: strings.Repeat("x", 100<<10),
		}}
		require.NoError(t, CapEvent(&ev))
		raw, err := json.Marshal(ev)
		require.NoError(t, err)
		var got map[string]any
		require.NoError(t, json.Unmarshal(raw, &got))
		assert.LessOrEqual(t, len(raw)+1, LineCap)
		assert.Equal(t, strings.Repeat("n", 10), got["name"])
	})
	t.Run("cuts two equal strings until one of them is shorter and the line fits", func(t *testing.T) {
		a := strings.Repeat("a", 40<<10)
		b := strings.Repeat("b", 40<<10)
		ev := Event{Time: at, Step: 1, Kind: KindNudge, Payload: map[string]any{"a": a, "b": b}}
		require.NoError(t, CapEvent(&ev))
		raw, err := json.Marshal(ev)
		require.NoError(t, err)
		assert.LessOrEqual(t, len(raw)+1, LineCap)
		var got map[string]any
		require.NoError(t, json.Unmarshal(raw, &got))
		ga, okA := got["a"].(string)
		gb, okB := got["b"].(string)
		require.True(t, okA && okB)
		assert.True(t, (len(ga) == len(a) && len(gb) < len(b)) || (len(gb) == len(b) && len(ga) < len(a)),
			"exactly the cut field must shrink: a=%d b=%d", len(ga), len(gb))
	})
	t.Run("never splits a multi-byte rune", func(t *testing.T) {
		text := strings.Repeat("日", 30000) // 3 bytes each: 90 KB
		ev := Event{Time: at, Step: 1, Kind: KindToolResult, Payload: ToolResultEvent{ID: "1", Name: "run", Text: text}}
		require.NoError(t, CapEvent(&ev))
		raw, err := json.Marshal(ev)
		require.NoError(t, err)
		var got map[string]any
		require.NoError(t, json.Unmarshal(raw, &got))
		cut, ok := got["text"].(string)
		require.True(t, ok)
		assert.Less(t, len(cut), len(text), "the text must be cut for the rune check to mean anything")
		assert.True(t, utf8.ValidString(cut))
		assert.Equal(t, strings.Repeat("日", utf8.RuneCountInString(cut)), cut)
	})
}

func TestNextSeq(t *testing.T) {
	t.Parallel()
	t.Run("is 1 for a missing file", func(t *testing.T) {
		seq, err := NextSeq(filepath.Join(t.TempDir(), "absent.jsonl"))
		require.NoError(t, err)
		assert.Equal(t, int64(1), seq)
	})
	t.Run("is 1 for an empty file", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "transcript.jsonl")
		require.NoError(t, os.WriteFile(path, nil, 0o600))
		seq, err := NextSeq(path)
		require.NoError(t, err)
		assert.Equal(t, int64(1), seq)
	})
	t.Run("is the last seq plus one for a v1 file", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "transcript.jsonl")
		body := `{"v":1,"seq":1,"time":"2026-12-08T10:00:00Z","step":0,"kind":"nudge","reason":"a"}` + "\n" +
			`{"v":1,"seq":2,"time":"2026-12-08T10:00:01Z","step":0,"kind":"nudge","reason":"b"}` + "\n"
		require.NoError(t, os.WriteFile(path, []byte(body), 0o600))
		seq, err := NextSeq(path)
		require.NoError(t, err)
		assert.Equal(t, int64(3), seq)
	})
	t.Run("is the line count plus one for a v0 file", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "transcript.jsonl")
		body := `{"time":"2026-12-08T10:00:00Z","step":0,"kind":"nudge","reason":"a"}` + "\n" +
			`{"time":"2026-12-08T10:00:01Z","step":0,"kind":"nudge","reason":"b"}` + "\n" +
			`{"time":"2026-12-08T10:00:02Z","step":0,"kind":"nudge","reason":"c"}` + "\n"
		require.NoError(t, os.WriteFile(path, []byte(body), 0o600))
		seq, err := NextSeq(path)
		require.NoError(t, err)
		assert.Equal(t, int64(4), seq)
	})
	t.Run("counts a last line that is not JSON as a v0 line, so the open still works", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "transcript.jsonl")
		require.NoError(t, os.WriteFile(path, []byte("not json\n"), 0o600))
		seq, err := NextSeq(path)
		require.NoError(t, err)
		assert.Equal(t, int64(2), seq)
	})
	t.Run("a large file, a line near LineCap and a long v0 file all give the right seq", func(t *testing.T) {
		dir := t.TempDir()
		v1 := func(seq int, pad int) string {
			return fmt.Sprintf(`{"v":1,"seq":%d,"time":"2026-12-08T10:00:00Z","step":0,"kind":"nudge","reason":"%s"}`+"\n", seq, strings.Repeat("x", pad))
		}
		var big strings.Builder
		for i := 1; i <= 3000; i++ {
			big.WriteString(v1(i, 100))
		}
		big.WriteString(v1(3001, LineCap-200))
		path := filepath.Join(dir, "big.jsonl")
		require.NoError(t, os.WriteFile(path, []byte(big.String()), 0o600))
		seq, err := NextSeq(path)
		require.NoError(t, err)
		assert.Equal(t, int64(3002), seq)
		var v0 strings.Builder
		for range 3000 {
			v0.WriteString(`{"time":"2026-12-08T10:00:00Z","step":0,"kind":"nudge","reason":"` + strings.Repeat("y", 100) + `"}` + "\n\n")
		}
		path = filepath.Join(dir, "v0.jsonl")
		require.NoError(t, os.WriteFile(path, []byte(v0.String()), 0o600))
		seq, err = NextSeq(path)
		require.NoError(t, err)
		assert.Equal(t, int64(3001), seq)
	})
	t.Run("ignores a torn last line with no newline", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "transcript.jsonl")
		body := `{"v":1,"seq":1,"time":"2026-12-08T10:00:00Z","step":0,"kind":"nudge","reason":"a"}` + "\n" +
			`{"v":1,"seq":2,"ti`
		require.NoError(t, os.WriteFile(path, []byte(body), 0o600))
		seq, err := NextSeq(path)
		require.NoError(t, err)
		assert.Equal(t, int64(2), seq)
	})
}
