package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/agent"
	"github.com/bobcob7/workspaces/internal/machine"
	"github.com/bobcob7/workspaces/internal/runner"
)

const findingsSchema = `{"type":"object","required":["verdict","findings"],
"properties":{"verdict":{"type":"string"},
"findings":{"type":"array","items":{"type":"object","required":["line"],"properties":{"line":{"type":"integer"}}}}}}`

// withSchema stores schema as plan's result schema under boss.
func withSchema(t *testing.T, e *mockedApp, schema string) {
	t.Helper()
	_, err := machine.NewStore(e.app.paths.State).WriteSchema("boss", "plan", []byte(schema))
	require.NoError(t, err)
}

// writeDataFile writes data to a temp file and returns its path.
func writeDataFile(t *testing.T, data string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "result.json")
	require.NoError(t, os.WriteFile(path, []byte(data), 0o600))
	return path
}

// recorded reports whether plan has any result under boss.
func recorded(t *testing.T, e *mockedApp) bool {
	t.Helper()
	rec, err := machine.NewStore(e.app.paths.State).Read("boss", "plan")
	require.NoError(t, err)
	return rec.Result != nil
}

// errorsOf is the details.errors of err.
func errorsOf(t *testing.T, err error) []machine.SchemaError {
	t.Helper()
	ce := asCLIError(err)
	got, ok := ce.details["errors"].([]machine.SchemaError)
	require.True(t, ok, "details %v", ce.details)
	return got
}

func TestApp_runMachineResultData(t *testing.T) {
	t.Run("valid data is recorded and shown inline", func(t *testing.T) {
		e := newMachineApp(t)
		withSchema(t, e, findingsSchema)
		data := `{"verdict":"PASS","findings":[{"line":4}]}`
		require.NoError(t, e.app.runMachineResult("pass", "", writeDataFile(t, data)))
		var out struct {
			Result struct {
				Data     json.RawMessage `json:"data"`
				DataFile *string         `json:"data_file"`
			} `json:"result"`
		}
		require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &out))
		assert.JSONEq(t, data, string(out.Result.Data))
		assert.Nil(t, out.Result.DataFile)
		rec, err := machine.NewStore(e.app.paths.State).Read("boss", "plan")
		require.NoError(t, err)
		assert.True(t, rec.Result.Data)
		assert.Len(t, rec.Result.SchemaSHA256, 64)
	})
	t.Run("data from stdin", func(t *testing.T) {
		e := newMachineApp(t)
		withSchema(t, e, findingsSchema)
		e.app.stdin = strings.NewReader(`{"verdict":"PASS","findings":[]}`)
		require.NoError(t, e.app.runMachineResult("PASS", "", "-"))
		assert.True(t, recorded(t, e))
	})
	t.Run("invalid data is result_invalid with errors and records nothing", func(t *testing.T) {
		e := newMachineApp(t)
		withSchema(t, e, findingsSchema)
		err := e.app.runMachineResult("PASS", "", writeDataFile(t, `{"verdict":"PASS","findings":[{"line":"x"}]}`))
		requireCode(t, codeResultInvalid, err)
		got := errorsOf(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, "/findings/0/line", got[0].Path)
		assert.False(t, recorded(t, e))
	})
	t.Run("at most 20 errors", func(t *testing.T) {
		e := newMachineApp(t)
		withSchema(t, e, findingsSchema)
		items := strings.Repeat(`{"line":"x"},`, 30)
		err := e.app.runMachineResult("PASS", "", writeDataFile(t, `{"verdict":"PASS","findings":[`+items+`{"line":"x"}]}`))
		requireCode(t, codeResultInvalid, err)
		assert.Len(t, errorsOf(t, err), 20)
	})
	t.Run("a schema without --data is result_invalid", func(t *testing.T) {
		e := newMachineApp(t)
		withSchema(t, e, findingsSchema)
		err := e.app.runMachineResult("PASS", "", "")
		requireCode(t, codeResultInvalid, err)
		assert.NotEmpty(t, errorsOf(t, err))
		assert.False(t, recorded(t, e))
	})
	t.Run("a verdict that differs from the data's is result_mismatch", func(t *testing.T) {
		e := newMachineApp(t)
		withSchema(t, e, findingsSchema)
		err := e.app.runMachineResult("PASS", "", writeDataFile(t, `{"verdict":"FAIL","findings":[]}`))
		requireCode(t, codeResultMismatch, err)
		assert.False(t, recorded(t, e))
	})
	t.Run("the verdict is compared after upper-casing", func(t *testing.T) {
		e := newMachineApp(t)
		withSchema(t, e, findingsSchema)
		require.NoError(t, e.app.runMachineResult("pass", "", writeDataFile(t, `{"verdict":"PASS","findings":[]}`)))
	})
	t.Run("no verdict property means no comparison", func(t *testing.T) {
		e := newMachineApp(t)
		withSchema(t, e, `{"type":"object"}`)
		require.NoError(t, e.app.runMachineResult("PASS", "", writeDataFile(t, `{"verdict":"FAIL"}`)))
	})
	t.Run("data over 256 KiB is message_too_large", func(t *testing.T) {
		e := newMachineApp(t)
		withSchema(t, e, `{"type":"object"}`)
		big := `{"x":"` + strings.Repeat("a", 262144) + `"}`
		requireCode(t, codeMessageTooLarge, e.app.runMachineResult("PASS", "", writeDataFile(t, big)))
		assert.False(t, recorded(t, e))
	})
	t.Run("data of exactly 256 KiB is accepted", func(t *testing.T) {
		e := newMachineApp(t)
		withSchema(t, e, `{"type":"object"}`)
		pad := 262144 - len(`{"x":""}`)
		require.NoError(t, e.app.runMachineResult("PASS", "", writeDataFile(t, `{"x":"`+strings.Repeat("a", pad)+`"}`)))
	})
	t.Run("without a schema data must be JSON", func(t *testing.T) {
		e := newMachineApp(t)
		requireCode(t, codeResultInvalid, e.app.runMachineResult("PASS", "", writeDataFile(t, `{nope`)))
		assert.False(t, recorded(t, e))
		require.NoError(t, e.app.runMachineResult("PASS", "", writeDataFile(t, `[1,2]`)))
		assert.True(t, recorded(t, e))
	})
	t.Run("no schema and no data behaves as before", func(t *testing.T) {
		e := newMachineApp(t)
		e.app.global.json = true
		require.NoError(t, e.app.runMachineResult("PASS", "", ""))
		assert.JSONEq(t, `null`, jsonField(t, jsonField(t, e.stdout.String(), "result"), "data"))
	})
	t.Run("an earlier data file is dropped by a result without data", func(t *testing.T) {
		e := newMachineApp(t)
		require.NoError(t, e.app.runMachineResult("PASS", "", writeDataFile(t, `{}`)))
		require.NoError(t, e.app.runMachineResult("FAIL", "", ""))
		rec, err := machine.NewStore(e.app.paths.State).Read("boss", "plan")
		require.NoError(t, err)
		assert.False(t, rec.Result.Data)
	})
	t.Run("appends a structured_result event to an existing transcript", func(t *testing.T) {
		e := newMachineApp(t)
		withSchema(t, e, findingsSchema)
		files := runner.FilesFor(e.app.paths.State, "plan")
		require.NoError(t, os.MkdirAll(files.Dir, 0o700))
		require.NoError(t, os.WriteFile(files.Transcript(), nil, 0o600))
		require.NoError(t, e.app.runMachineResult("PASS", "", writeDataFile(t, `{"verdict":"PASS","findings":[]}`)))
		events, _, err := agent.Tail(files.Transcript(), 10)
		require.NoError(t, err)
		require.Len(t, events, 1)
		assert.Equal(t, agent.KindStructuredResult, events[0].Kind)
		raw, err := json.Marshal(events[0])
		require.NoError(t, err)
		assert.Contains(t, string(raw), `"verdict":"PASS"`)
		assert.Contains(t, string(raw), `"schema":"sha256:`)
	})
	t.Run("no transcript means no event", func(t *testing.T) {
		e := newMachineApp(t)
		require.NoError(t, e.app.runMachineResult("PASS", "", writeDataFile(t, `{}`)))
		_, err := os.Stat(runner.FilesFor(e.app.paths.State, "plan").Transcript())
		require.ErrorIs(t, err, os.ErrNotExist)
		assert.Empty(t, e.app.warnings())
		assert.Empty(t, e.app.warned)
	})
	t.Run("no data means no event even with a transcript", func(t *testing.T) {
		e := newMachineApp(t)
		files := runner.FilesFor(e.app.paths.State, "plan")
		require.NoError(t, os.MkdirAll(files.Dir, 0o700))
		require.NoError(t, os.WriteFile(files.Transcript(), nil, 0o600))
		require.NoError(t, e.app.runMachineResult("PASS", "", ""))
		events, _, err := agent.Tail(files.Transcript(), 10)
		require.NoError(t, err)
		assert.Empty(t, events)
	})
	t.Run("both flags can't read stdin", func(t *testing.T) {
		e := newMachineApp(t)
		err := e.app.runMachineResult("PASS", "-", "-")
		require.Error(t, err)
		assert.Equal(t, codeUsage, asCLIError(err).code)
		assert.False(t, recorded(t, e))
	})
}

func TestApp_runMachineResultSchema(t *testing.T) {
	t.Run("prints the schema and records nothing", func(t *testing.T) {
		e := newMachineApp(t)
		withSchema(t, e, findingsSchema)
		require.NoError(t, e.app.runMachineResultSchema())
		assert.JSONEq(t, findingsSchema, jsonField(t, e.stdout.String(), "schema"))
		assert.False(t, recorded(t, e))
	})
	t.Run("null without a schema", func(t *testing.T) {
		e := newMachineApp(t)
		require.NoError(t, e.app.runMachineResultSchema())
		assert.JSONEq(t, `{"schema":null}`, e.stdout.String())
	})
}

func TestResultInfo_data(t *testing.T) {
	rec := func(t *testing.T, size int) *machine.Record {
		t.Helper()
		pad := size - len(`{"x":""}`)
		path := writeDataFile(t, `{"x":"`+strings.Repeat("a", pad)+`"}`)
		return &machine.Record{Result: &machine.Result{Verdict: "PASS", Data: true}, DataPath: path}
	}
	t.Run("data of 16 KiB is inline", func(t *testing.T) {
		info := resultInfo(rec(t, 16384))
		require.NotNil(t, info)
		assert.NotEmpty(t, info.Data)
		assert.Nil(t, info.DataFile)
	})
	t.Run("data over 16 KiB is a file", func(t *testing.T) {
		r := rec(t, 16385)
		info := resultInfo(r)
		require.NotNil(t, info)
		assert.Empty(t, info.Data)
		require.NotNil(t, info.DataFile)
		assert.Equal(t, r.DataPath, *info.DataFile)
	})
	t.Run("a result without data has neither", func(t *testing.T) {
		info := resultInfo(&machine.Record{Result: &machine.Result{Verdict: "PASS"}})
		require.NotNil(t, info)
		assert.Empty(t, info.Data)
		assert.Nil(t, info.DataFile)
	})
}

func TestResultArgs_schema(t *testing.T) {
	app, _, _ := newTestApp()
	cmd := app.newMachineResultCmd()
	require.NoError(t, cmd.Flags().Set("schema", "true"))
	assert.NoError(t, resultArgs(cmd, nil))
}

// structuredEvent runs result with data on a caller that has a transcript and
// returns the structured_result event's line decoded, plus the result.json path.
func structuredEvent(t *testing.T, data string) (map[string]any, string) {
	t.Helper()
	e := newMachineApp(t)
	files := runner.FilesFor(e.app.paths.State, "plan")
	require.NoError(t, os.MkdirAll(files.Dir, 0o700))
	require.NoError(t, os.WriteFile(files.Transcript(), nil, 0o600))
	require.NoError(t, e.app.runMachineResult("PASS", "", writeDataFile(t, data)))
	assert.Empty(t, e.app.warned)
	raw, err := os.ReadFile(files.Transcript())
	require.NoError(t, err)
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	require.Len(t, lines, 1)
	var ev map[string]any
	require.NoError(t, json.Unmarshal([]byte(lines[0]), &ev))
	rec, err := machine.NewStore(e.app.paths.State).Read("boss", "plan")
	require.NoError(t, err)
	return ev, rec.DataPath
}

// padded is a JSON object of exactly n bytes.
func padded(n int) string {
	return `{"x":"` + strings.Repeat("a", n-len(`{"x":""}`)) + `"}`
}

// paddedNums is a JSON array of numbers, with no string in it, of exactly n bytes, n even.
func paddedNums(n int) string {
	return "[" + strings.Repeat("1,", (n-4)/2) + "10]"
}

func TestApp_appendStructuredResult_strings(t *testing.T) {
	t.Run("data holding a string is a data_file: the runner's redactor is not here", func(t *testing.T) {
		ev, path := structuredEvent(t, `{"note":"sk-ant-whatever"}`)
		assert.NotContains(t, ev, "data")
		assert.Equal(t, path, ev["data_file"])
	})
	t.Run("a string nested in an array is a data_file too", func(t *testing.T) {
		ev, _ := structuredEvent(t, `{"a":[1,{"b":"x"}]}`)
		assert.NotContains(t, ev, "data")
		assert.Contains(t, ev, "data_file")
	})
	t.Run("data with only numbers, booleans and null is inline", func(t *testing.T) {
		ev, _ := structuredEvent(t, `{"a":[1,true,null],"b":2.5}`)
		assert.Contains(t, ev, "data")
		assert.NotContains(t, ev, "data_file")
	})
}

func TestApp_appendStructuredResult_size(t *testing.T) {
	t.Run("data of exactly 16 KiB is inline", func(t *testing.T) {
		ev, _ := structuredEvent(t, paddedNums(16<<10))
		assert.Contains(t, ev, "data")
		assert.NotContains(t, ev, "data_file")
	})
	t.Run("data over 16 KiB is a data_file, not inline", func(t *testing.T) {
		ev, path := structuredEvent(t, padded(16<<10+1))
		assert.NotContains(t, ev, "data")
		assert.Equal(t, path, ev["data_file"])
		assert.Equal(t, "PASS", ev["verdict"])
	})
	t.Run("data over 64 KiB still lands as a data_file", func(t *testing.T) {
		ev, path := structuredEvent(t, padded(200<<10))
		assert.NotContains(t, ev, "data")
		assert.Equal(t, path, ev["data_file"])
	})
}
