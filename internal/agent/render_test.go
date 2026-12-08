package agent

import (
	"bytes"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const renderFixture = "testdata/render/all-kinds.jsonl"

// renderFixtureEvents reads the all-kinds fixture: one line of each kind of
// design section 3.2, a v0 line and an unknown kind.
func renderFixtureEvents(t *testing.T) []Event {
	t.Helper()
	events, more, err := Tail(renderFixture, 1000)
	require.NoError(t, err)
	require.False(t, more)
	return events
}

// renderTo is Render's output as a string, failing the test on an error.
func renderTo(t *testing.T, events []Event, f Format) string {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, Render(&buf, events, f))
	return buf.String()
}

// readRenderGolden reads a golden file under testdata/render.
func readRenderGolden(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile("testdata/render/" + name)
	require.NoError(t, err)
	return string(raw)
}

func TestRender(t *testing.T) {
	t.Parallel()
	events := renderFixtureEvents(t)
	t.Run("text writes one line per event as the golden text says", func(t *testing.T) {
		assert.Equal(t, readRenderGolden(t, "all-kinds.text.golden"), renderTo(t, events, FormatText))
	})
	t.Run("markdown writes a heading per turn as the golden markdown says", func(t *testing.T) {
		assert.Equal(t, readRenderGolden(t, "all-kinds.md.golden"), renderTo(t, events, FormatMarkdown))
	})
	t.Run("json writes each event as its transcript line, in order", func(t *testing.T) {
		out := renderTo(t, events, FormatJSON)
		lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
		require.Len(t, lines, len(events))
		for i, line := range lines {
			ev, err := decodeEvent([]byte(line))
			require.NoError(t, err)
			assert.Equal(t, events[i].Kind, ev.Kind)
			assert.Equal(t, events[i].Seq, ev.Seq)
			want, err := withoutHead(&events[i])
			require.NoError(t, err)
			got, err := withoutHead(&ev)
			require.NoError(t, err)
			assert.Equal(t, want, got, "payload of %s seq %d", ev.Kind, ev.Seq)
		}
	})
	t.Run("an unknown format is an error and writes nothing", func(t *testing.T) {
		var buf bytes.Buffer
		err := Render(&buf, events, Format("yaml"))
		require.Error(t, err)
		assert.Empty(t, buf.String())
	})
	t.Run("a tool result past 20 lines is collapsed to 20 and says how many were cut", func(t *testing.T) {
		lines := make([]string, 25)
		for i := range lines {
			lines[i] = "line " + strconv.Itoa(i+1)
		}
		toolResult := []Event{{Kind: KindToolResult, Payload: map[string]any{"name": "Bash", "text": strings.Join(lines, "\n")}}}
		out := renderTo(t, toolResult, FormatMarkdown)
		assert.Contains(t, out, "line 20\n… 5 more lines\n```")
		assert.NotContains(t, out, "line 21")
	})
	t.Run("a tool call that is not a shell command shows its name and arguments, with the time in UTC", func(t *testing.T) {
		at := time.Date(2026, 12, 8, 15, 4, 5, 0, time.FixedZone("UTC+5", 5*60*60))
		response := []Event{{Time: at, Kind: KindResponse, Payload: map[string]any{
			"tool_calls": []any{map[string]any{"id": "t9", "name": "ListAgents", "arguments": "{}"}},
		}}}
		assert.Equal(t, "[0] 10:04:05 response  ListAgents {}\n", renderTo(t, response, FormatText))
	})
}

func TestParseFormat(t *testing.T) {
	t.Run("parses each of the three formats", func(t *testing.T) {
		for _, want := range []Format{FormatJSON, FormatText, FormatMarkdown} {
			got, err := ParseFormat(string(want))
			require.NoError(t, err)
			assert.Equal(t, want, got)
		}
	})
	t.Run("an unknown name is an error that names the three formats", func(t *testing.T) {
		_, err := ParseFormat("yaml")
		require.Error(t, err)
		assert.Contains(t, err.Error(), `"yaml"`)
		for _, name := range []string{"json", "text", "markdown"} {
			assert.Contains(t, err.Error(), name)
		}
	})
}
