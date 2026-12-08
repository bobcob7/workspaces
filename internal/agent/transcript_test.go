package agent

import (
	json "encoding/json/v2"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/agent/tools"
	"github.com/bobcob7/workspaces/internal/llm"
)

func TestTranscript_Write(t *testing.T) {
	t.Parallel()
	writeChangedLine := func(t *testing.T, payload EndpointChangedEvent) string {
		t.Helper()
		path := filepath.Join(t.TempDir(), "transcript.jsonl")
		tr, err := OpenTranscript(path, nil)
		require.NoError(t, err)
		require.NoError(t, tr.Write(Event{Time: time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC), Step: 1, Kind: KindEndpointChanged, Payload: payload}))
		require.NoError(t, tr.Close())
		raw, err := os.ReadFile(path)
		require.NoError(t, err)
		return strings.TrimSpace(string(raw))
	}
	t.Run("redacts a registered secret in a tool result and in reasoning", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "transcript.jsonl")
		tr, err := OpenTranscript(path, tools.NewRedactor("sk-live-secret-value"))
		require.NoError(t, err)
		now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
		require.NoError(t, tr.Write(Event{Time: now, Step: 1, Kind: KindToolResult, Payload: ToolResultEvent{
			ID: "1", Name: "run", OK: true, Text: "token sk-live-secret-value printed",
		}}))
		require.NoError(t, tr.Write(Event{Time: now, Step: 1, Kind: KindResponse, Payload: ResponseEvent{
			Reasoning: "use sk-live-secret-value", ToolCalls: []toolCallView{},
		}}))
		require.NoError(t, tr.Close())
		raw, err := os.ReadFile(path)
		require.NoError(t, err)
		assert.NotContains(t, string(raw), "sk-live-secret-value")
		assert.Equal(t, 2, strings.Count(string(raw), "[redacted]"))
	})
	t.Run("writes one object per line with time, step and kind first", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "transcript.jsonl")
		tr, err := OpenTranscript(path, nil)
		require.NoError(t, err)
		require.NoError(t, tr.Write(Event{Time: time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC), Step: 2, Kind: KindNudge, Payload: NudgeEvent{Reason: "repeat"}}))
		require.NoError(t, tr.Close())
		raw, err := os.ReadFile(path)
		require.NoError(t, err)
		assert.JSONEq(t, `{"v":1,"seq":1,"time":"2026-11-14T12:00:00Z","step":2,"kind":"nudge","reason":"repeat"}`, strings.TrimSpace(string(raw)))
	})
	t.Run("writes version and capabilities as null for an endpoint_changed without a probe", func(t *testing.T) {
		line := writeChangedLine(t, EndpointChangedEvent{Reason: "retry", Changed: []string{}})
		assert.Contains(t, line, `"version":null`)
		assert.Contains(t, line, `"capabilities":null`)
	})
	t.Run("writes version and capabilities from the probe for an endpoint_changed", func(t *testing.T) {
		version := "0.9.0"
		capabilities := []string{"completion", "tools"}
		line := writeChangedLine(t, EndpointChangedEvent{Reason: "retry", Changed: []string{}, Version: &version, Capabilities: &capabilities})
		assert.Contains(t, line, `"version":"0.9.0"`)
		assert.Contains(t, line, `"capabilities":["completion","tools"]`)
	})
	t.Run("creates the file with mode 0o600", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "transcript.jsonl")
		tr, err := OpenTranscript(path, nil)
		require.NoError(t, err)
		require.NoError(t, tr.Close())
		info, err := os.Stat(path)
		require.NoError(t, err)
		if runtime.GOOS == "windows" {
			t.Skip("Windows has no unix permission bits to assert")
		}
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	})
	t.Run("stamps v 1 and seq 1, 2, 3 on a new transcript", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "transcript.jsonl")
		tr, err := OpenTranscript(path, nil)
		require.NoError(t, err)
		for range 3 {
			require.NoError(t, tr.Write(Event{Kind: KindNudge, Payload: NudgeEvent{Reason: nudgeRepeat}}))
		}
		require.NoError(t, tr.Close())
		lines := readJSONLines(t, path)
		require.Len(t, lines, 3)
		for i, line := range lines {
			assert.InDelta(t, 1, line["v"], 0)
			assert.InDelta(t, i+1, line["seq"], 0)
		}
	})
	t.Run("continues the seq when the transcript is reopened", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "transcript.jsonl")
		tr, err := OpenTranscript(path, nil)
		require.NoError(t, err)
		require.NoError(t, tr.Write(Event{Kind: KindNudge, Payload: NudgeEvent{Reason: nudgeRepeat}}))
		require.NoError(t, tr.Write(Event{Kind: KindNudge, Payload: NudgeEvent{Reason: nudgeRepeat}}))
		require.NoError(t, tr.Close())
		tr, err = OpenTranscript(path, nil)
		require.NoError(t, err)
		require.NoError(t, tr.Write(Event{Kind: KindNudge, Payload: NudgeEvent{Reason: nudgeRepeat}}))
		require.NoError(t, tr.Close())
		lines := readJSONLines(t, path)
		require.Len(t, lines, 3)
		assert.InDelta(t, 3, lines[2]["seq"], 0)
	})
	t.Run("continues a v0 file at its line count plus one", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "transcript.jsonl")
		v0 := `{"time":"2026-11-14T12:00:00Z","step":1,"kind":"nudge","reason":"repeat"}` + "\n" +
			`{"time":"2026-11-14T12:00:01Z","step":2,"kind":"nudge","reason":"repeat"}` + "\n"
		require.NoError(t, os.WriteFile(path, []byte(v0), 0o600))
		tr, err := OpenTranscript(path, nil)
		require.NoError(t, err)
		require.NoError(t, tr.Write(Event{Step: 3, Kind: KindNudge, Payload: NudgeEvent{Reason: nudgeRepeat}}))
		require.NoError(t, tr.Close())
		lines := readJSONLines(t, path)
		require.Len(t, lines, 3)
		assert.InDelta(t, 1, lines[2]["v"], 0)
		assert.InDelta(t, 3, lines[2]["seq"], 0)
	})
	t.Run("caps a 100 KiB tool result on write to a line of at most LineCap", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "transcript.jsonl")
		tr, err := OpenTranscript(path, nil)
		require.NoError(t, err)
		require.NoError(t, tr.Write(Event{Kind: KindToolResult, Payload: ToolResultEvent{
			ID: "1", Name: "run", OK: true, Text: strings.Repeat("x", 100<<10),
		}}))
		require.NoError(t, tr.Close())
		raw, err := os.ReadFile(path)
		require.NoError(t, err)
		assert.LessOrEqual(t, len(strings.TrimSuffix(string(raw), "\n")), LineCap)
		lines := readJSONLines(t, path)
		require.Len(t, lines, 1)
		assert.Equal(t, true, lines[0]["truncated"])
	})
	t.Run("redacts a secret before it caps, so no part of it survives a cut through it", func(t *testing.T) {
		const secret = "sk-live-secret-value"
		// The cut lands somewhere in this window, so one offset straddles it.
		for offset := LineCap - 200; offset <= LineCap-120; offset++ {
			path := filepath.Join(t.TempDir(), "transcript.jsonl")
			tr, err := OpenTranscript(path, tools.NewRedactor(secret))
			require.NoError(t, err)
			text := strings.Repeat("a", offset) + secret + strings.Repeat("b", 100<<10)
			require.NoError(t, tr.Write(Event{Kind: KindToolResult, Payload: ToolResultEvent{ID: "1", Name: "run", OK: true, Text: text}}))
			require.NoError(t, tr.Close())
			raw, err := os.ReadFile(path)
			require.NoError(t, err)
			for _, fragment := range []string{"sk-", "live", "secret", "value"} {
				assert.NotContains(t, string(raw), fragment, "offset %d", offset)
			}
		}
	})
	t.Run("past FileCap writes one size truncated event, then only the kinds of design 3.3 with bodies dropped", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "transcript.jsonl")
		full := `{"v":1,"seq":1,"time":"2026-12-08T10:00:00Z","step":0,"kind":"start","pad":"` +
			strings.Repeat("x", FileCap) + `"}` + "\n"
		require.NoError(t, os.WriteFile(path, []byte(full), 0o600))
		tr, err := OpenTranscript(path, nil)
		require.NoError(t, err)
		require.NoError(t, tr.Write(Event{Kind: KindMessageIn, Payload: map[string]any{"id": "m-1", "body": "hello"}}))
		require.NoError(t, tr.Write(Event{Kind: KindNudge, Payload: NudgeEvent{Reason: nudgeRepeat}}))
		require.NoError(t, tr.Write(Event{Kind: KindUsage, Payload: tokenUsage{InputTokens: 3}}))
		require.NoError(t, tr.Write(Event{Kind: KindMessageOut, Payload: map[string]any{"id": "m-2", "body": "reply"}}))
		require.NoError(t, tr.Close())
		lines := readJSONLines(t, path)
		require.Len(t, lines, 5)
		assert.Equal(t, KindTruncated, lines[1]["kind"])
		assert.Equal(t, "size", lines[1]["reason"])
		assert.InDelta(t, 2, lines[1]["seq"], 0)
		assert.Equal(t, KindMessageIn, lines[2]["kind"])
		assert.Equal(t, "m-1", lines[2]["id"])
		assert.NotContains(t, lines[2], "body")
		assert.Equal(t, KindUsage, lines[3]["kind"])
		assert.Equal(t, KindMessageOut, lines[4]["kind"])
		assert.Equal(t, "m-2", lines[4]["id"])
		assert.NotContains(t, lines[4], "body")
	})
	t.Run("reopening a capped transcript twice leaves exactly one size marker", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "transcript.jsonl")
		full := `{"v":1,"seq":1,"time":"2026-12-08T10:00:00Z","step":0,"kind":"start","pad":"` +
			strings.Repeat("x", FileCap) + `"}` + "\n"
		require.NoError(t, os.WriteFile(path, []byte(full), 0o600))
		for range 3 {
			tr, err := OpenTranscript(path, nil)
			require.NoError(t, err)
			require.NoError(t, tr.Write(Event{Kind: KindUsage, Payload: tokenUsage{InputTokens: 1}}))
			require.NoError(t, tr.Close())
		}
		var markers, usages int
		for i, line := range readJSONLines(t, path) {
			assert.InDelta(t, i+1, line["seq"], 0)
			switch line["kind"] {
			case KindTruncated:
				markers++
			case KindUsage:
				usages++
			}
		}
		assert.Equal(t, 1, markers)
		assert.Equal(t, 3, usages)
	})
	t.Run("keeps exactly the kinds of design 3.3 past FileCap", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "transcript.jsonl")
		full := `{"v":1,"seq":1,"time":"2026-12-08T10:00:00Z","step":0,"kind":"start","pad":"` +
			strings.Repeat("x", FileCap) + `"}` + "\n"
		require.NoError(t, os.WriteFile(path, []byte(full), 0o600))
		tr, err := OpenTranscript(path, nil)
		require.NoError(t, err)
		kept := []string{
			KindStart, KindUsage, KindResult, KindStructuredResult, KindBlocked,
			KindInterrupted, KindRestart, KindExit, KindMessageIn, KindMessageOut,
		}
		dropped := []string{KindResponse, KindToolResult, KindNotice}
		for _, kind := range append(append([]string{}, kept...), dropped...) {
			require.NoError(t, tr.Write(Event{Kind: kind, Payload: map[string]any{"id": kind}}))
		}
		require.NoError(t, tr.Close())
		got := map[string]bool{}
		for _, line := range readJSONLines(t, path) {
			kind, ok := line["kind"].(string)
			require.True(t, ok)
			got[kind] = true
		}
		for _, kind := range kept {
			assert.True(t, got[kind], "kept kind %s is present", kind)
		}
		for _, kind := range dropped {
			assert.False(t, got[kind], "dropped kind %s is absent", kind)
		}
	})
	t.Run("crossing FileCap while writing adds exactly one size marker, then drops the other kinds", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "transcript.jsonl")
		const head = `{"v":1,"seq":1,"time":"2026-12-08T10:00:00Z","step":0,"kind":"start","pad":"`
		const tail = `"}` + "\n"
		pad := strings.Repeat("x", FileCap-200-len(head)-len(tail))
		require.NoError(t, os.WriteFile(path, []byte(head+pad+tail), 0o600))
		tr, err := OpenTranscript(path, nil)
		require.NoError(t, err)
		for range 8 {
			require.NoError(t, tr.Write(Event{Kind: KindUsage, Payload: tokenUsage{InputTokens: 3}}))
		}
		for range 3 {
			require.NoError(t, tr.Write(Event{Kind: KindNudge, Payload: NudgeEvent{Reason: nudgeRepeat}}))
		}
		require.NoError(t, tr.Close())
		var markers, nudges, usages int
		var markerIdx, firstUsage int
		for i, line := range readJSONLines(t, path) {
			switch line["kind"] {
			case KindTruncated:
				markers++
				markerIdx = i
			case KindNudge:
				nudges++
			case KindUsage:
				if usages == 0 {
					firstUsage = i
				}
				usages++
			}
		}
		assert.Equal(t, 1, markers)
		assert.Equal(t, 0, nudges)
		assert.Equal(t, 8, usages)
		assert.Equal(t, 1, firstUsage, "the first usage lands before the cap")
		assert.Greater(t, markerIdx, firstUsage, "the marker comes only once the writer crosses the cap")
	})
}

// readJSONLines decodes each line of a transcript file as a JSON object.
func readJSONLines(t *testing.T, path string) []map[string]any {
	t.Helper()
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	var out []map[string]any
	for line := range strings.SplitSeq(strings.TrimSuffix(string(raw), "\n"), "\n") {
		if line == "" {
			continue
		}
		var obj map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &obj))
		out = append(out, obj)
	}
	return out
}

func TestReadHistory(t *testing.T) {
	t.Parallel()
	t.Run("equals the messages of the next request", func(t *testing.T) {
		chat := scripted(t,
			reply(call("1", "write_file", `{"path":"a.go","content":"x"}`)),
			reply(call("2", "run", `{"command":"go test"}`)),
			fail(&llm.NoToolsError{Model: "qwen/qwen3.5-9b"}),
		)
		path := filepath.Join(t.TempDir(), "transcript.jsonl")
		tr, err := OpenTranscript(path, nil)
		require.NoError(t, err)
		t.Cleanup(func() { _ = tr.Close() })
		New(advancingClock(), tr, testConfig(chat), discardLog()).Run(t.Context(), nil, 0, nil)
		history, step, err := ReadHistory(path)
		require.NoError(t, err)
		assert.Equal(t, 3, step)
		require.Len(t, chat.ChatCalls(), 3)
		assert.Equal(t, chat.ChatCalls()[2].Req.Messages, history)
	})
}

func TestTail(t *testing.T) {
	t.Parallel()
	t.Run("returns the last events and whether more came before", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "transcript.jsonl")
		tr, err := OpenTranscript(path, nil)
		require.NoError(t, err)
		for i := range 3 {
			require.NoError(t, tr.Write(Event{Step: i, Kind: KindNudge, Payload: NudgeEvent{Reason: nudgeRepeat}}))
		}
		require.NoError(t, tr.Close())
		events, more, err := Tail(path, 2)
		require.NoError(t, err)
		assert.True(t, more)
		require.Len(t, events, 2)
		assert.Equal(t, 1, events[0].Step)
		assert.Equal(t, nudgeRepeat, payloadOf[*NudgeEvent](t, events[1]).Reason)
	})
}

func TestTail_Version(t *testing.T) {
	t.Parallel()
	t.Run("returns each event's v and seq, and v 0 for a v0 line", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "transcript.jsonl")
		v0 := `{"time":"2026-11-14T12:00:00Z","step":1,"kind":"nudge","reason":"repeat"}` + "\n"
		require.NoError(t, os.WriteFile(path, []byte(v0), 0o600))
		tr, err := OpenTranscript(path, nil)
		require.NoError(t, err)
		require.NoError(t, tr.Write(Event{Step: 2, Kind: KindNudge, Payload: NudgeEvent{Reason: nudgeRepeat}}))
		require.NoError(t, tr.Close())
		events, _, err := Tail(path, 2)
		require.NoError(t, err)
		require.Len(t, events, 2)
		assert.Equal(t, 0, events[0].V)
		assert.Equal(t, int64(0), events[0].Seq)
		assert.Equal(t, SchemaVersion, events[1].V)
		assert.Equal(t, int64(2), events[1].Seq)
	})
}

func TestEvent_MarshalJSON(t *testing.T) {
	t.Parallel()
	ev := Event{Step: 2, Kind: KindNudge, Payload: NudgeEvent{Reason: nudgeRepeat}}
	raw, err := json.Marshal(ev)
	require.NoError(t, err)
	var got map[string]any
	require.NoError(t, json.Unmarshal(raw, &got))
	assert.Equal(t, KindNudge, got["kind"])
	assert.InDelta(t, 2, got["step"], 0)
	assert.Equal(t, nudgeRepeat, got["reason"])
}

func TestTranscript_twoWritersKeepSeqUnique(t *testing.T) {
	path := filepath.Join(t.TempDir(), "transcript.jsonl")
	live, err := OpenTranscript(path, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = live.Close() })
	now := time.Now()
	require.NoError(t, live.Write(Event{Time: now, Kind: KindStart, Payload: map[string]any{}}))
	// A second handle, as ws machine result opens, writes between the live
	// writer's events.
	other, err := OpenTranscript(path, nil)
	require.NoError(t, err)
	require.NoError(t, other.Write(Event{Time: now, Kind: KindStructuredResult, Payload: map[string]any{"verdict": "PASS"}}))
	require.NoError(t, other.Close())
	require.NoError(t, live.Write(Event{Time: now, Kind: KindExit, Payload: map[string]any{}}))
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	var seqs []int64
	for line := range strings.SplitSeq(strings.TrimSpace(string(raw)), "\n") {
		var head struct {
			Seq int64 `json:"seq"`
		}
		require.NoError(t, json.Unmarshal([]byte(line), &head))
		seqs = append(seqs, head.Seq)
	}
	assert.Equal(t, []int64{1, 2, 3}, seqs)
}

func TestReadFrom(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "transcript.jsonl")
	t.Run("a missing file has no events", func(t *testing.T) {
		evs, off, err := ReadFrom(path, 0)
		require.NoError(t, err)
		assert.Empty(t, evs)
		assert.Zero(t, off)
	})
	tr, err := OpenTranscript(path, nil)
	require.NoError(t, err)
	require.NoError(t, tr.Write(Event{Step: 1, Kind: KindNudge, Payload: NudgeEvent{Reason: "a"}}))
	require.NoError(t, tr.Write(Event{Step: 2, Kind: KindNudge, Payload: NudgeEvent{Reason: "b"}}))
	evs, off, err := ReadFrom(path, 0)
	require.NoError(t, err)
	require.Len(t, evs, 2)
	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, info.Size(), off)
	t.Run("a second read starts where the first stopped", func(t *testing.T) {
		require.NoError(t, tr.Write(Event{Step: 3, Kind: KindNudge, Payload: NudgeEvent{Reason: "c"}}))
		more, off2, err := ReadFrom(path, off)
		require.NoError(t, err)
		require.Len(t, more, 1)
		assert.EqualValues(t, 3, more[0].Seq)
		assert.Greater(t, off2, off)
	})
	t.Run("a half-written last line waits for its newline", func(t *testing.T) {
		info, err := os.Stat(path)
		require.NoError(t, err)
		f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
		require.NoError(t, err)
		_, err = f.WriteString(`{"v":1,"seq":4,`)
		require.NoError(t, err)
		require.NoError(t, f.Close())
		evs, off3, err := ReadFrom(path, info.Size())
		require.NoError(t, err)
		assert.Empty(t, evs)
		assert.Equal(t, info.Size(), off3)
	})
	t.Run("a file shorter than the offset is read from its start", func(t *testing.T) {
		again, _, err := ReadFrom(path, 1<<30)
		require.NoError(t, err)
		assert.GreaterOrEqual(t, len(again), 3)
	})
}

func TestTranscript_Write_uncappableLine(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "transcript.jsonl")
	tr, err := OpenTranscript(path, nil)
	require.NoError(t, err)
	// No string to cut: the payload is a long list of numbers.
	big := make([]int, 40000)
	require.NoError(t, tr.Write(Event{Step: 1, Kind: KindStructuredResult, Payload: map[string]any{"data": big}}))
	require.NoError(t, tr.Write(Event{Step: 2, Kind: KindNudge, Payload: NudgeEvent{Reason: "repeat"}}))
	require.NoError(t, tr.Close())
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	require.Len(t, lines, 2)
	var first map[string]any
	require.NoError(t, json.Unmarshal([]byte(lines[0]), &first))
	assert.Equal(t, "truncated", first["kind"])
	assert.Equal(t, "line", first["reason"])
	assert.Equal(t, KindStructuredResult, first["dropped_kind"])
	assert.EqualValues(t, 1, first["seq"])
	assert.Contains(t, lines[1], `"seq":2`)
}
