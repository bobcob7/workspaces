package cli

import (
	"encoding/json"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/agent"
	"github.com/bobcob7/workspaces/internal/config"
	"github.com/bobcob7/workspaces/internal/machine"
	"github.com/bobcob7/workspaces/internal/runner"
)

// searchResult is ws machine search's output, as the tests read it.
type searchResult struct {
	Hits []struct {
		ID      string    `json:"id"`
		Seq     int64     `json:"seq"`
		Time    time.Time `json:"time"`
		Kind    string    `json:"kind"`
		Snippet string    `json:"snippet"`
	} `json:"hits"`
	More     bool     `json:"more"`
	Warnings []string `json:"warnings"`
}

// transcriptLine is one transcript event of kind, with fields beside its
// v, seq, time, step and kind.
func transcriptLine(t *testing.T, seq int, kind string, fields map[string]any) string {
	t.Helper()
	fields["v"], fields["seq"], fields["time"], fields["step"], fields["kind"] = 1, seq, "2026-12-07T10:00:00Z", 1, kind
	raw, err := json.Marshal(fields)
	require.NoError(t, err)
	return string(raw)
}

// nudgeLine is a nudge event whose reason is text.
func nudgeLine(t *testing.T, seq int, text string) string {
	t.Helper()
	return transcriptLine(t, seq, "nudge", map[string]any{"reason": text})
}

// writeSearchLines writes lines, one event each, as child's runner transcript.
func writeSearchLines(t *testing.T, e *mockedApp, child string, lines ...string) {
	t.Helper()
	files := runner.FilesFor(e.app.paths.State, child)
	require.NoError(t, os.MkdirAll(files.Dir, 0o700))
	require.NoError(t, os.WriteFile(files.Transcript(), []byte(strings.Join(lines, "\n")+"\n"), 0o600))
}

// searchOpts are the options of a search with the default --limit.
func searchOpts() *machineSearchOptions {
	return &machineSearchOptions{limit: searchDefaultLimit}
}

// runSearch runs ws machine search and reads its output.
func runSearch(t *testing.T, e *mockedApp, pattern string, opts *machineSearchOptions) searchResult {
	t.Helper()
	require.NoError(t, e.app.runMachineSearch(t.Context(), pattern, opts))
	var got searchResult
	require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &got))
	return got
}

// hitIDs is the sorted workspace ids of got's hits.
func hitIDs(got searchResult) []string {
	ids := make([]string, 0, len(got.Hits))
	for _, h := range got.Hits {
		ids = append(ids, h.ID)
	}
	slices.Sort(ids)
	return ids
}

func TestApp_runMachineSearch(t *testing.T) {
	t.Run("searches the caller and its descendants, never a sibling or an ancestor", func(t *testing.T) {
		e := logsApp(t, nil, &claudeClientMock{})
		writeSearchLines(t, e, "plan", nudgeLine(t, 1, "needle in plan"))
		writeSearchLines(t, e, "a", nudgeLine(t, 1, "needle in a"))
		writeSearchLines(t, e, "a1", nudgeLine(t, 1, "needle in a1"))
		writeSearchLines(t, e, "b", nudgeLine(t, 1, "needle in hidden b"))
		writeSearchLines(t, e, "other", nudgeLine(t, 1, "needle in a sibling"))
		writeSearchLines(t, e, "boss", nudgeLine(t, 1, "needle in the root"))
		got := runSearch(t, e, "needle", searchOpts())
		assert.Equal(t, []string{"a", "a1", "b", "plan"}, hitIDs(got))
		assert.False(t, got.More)
	})
	t.Run("a removed descendant is searched, a removed workspace of another tree is not", func(t *testing.T) {
		e := logsApp(t, nil, &claudeClientMock{})
		store := machine.NewStore(e.app.paths.State)
		writeSearchLines(t, e, "gone1", nudgeLine(t, 1, "needle removed child"))
		require.NoError(t, store.WriteResult("boss", "gone1", &machine.Result{Verdict: "FAIL", Ancestors: []string{"plan", "boss"}, RecordedAt: testNow()}, nil))
		writeSearchLines(t, e, "gone2", nudgeLine(t, 1, "needle removed elsewhere"))
		require.NoError(t, store.WriteResult("boss", "gone2", &machine.Result{Verdict: "FAIL", Ancestors: []string{"other", "boss"}, RecordedAt: testNow()}, nil))
		got := runSearch(t, e, "needle", searchOpts())
		assert.Equal(t, []string{"gone1"}, hitIDs(got))
	})
	t.Run("--child limits the search to the named descendants", func(t *testing.T) {
		e := logsApp(t, nil, &claudeClientMock{})
		writeSearchLines(t, e, "plan", nudgeLine(t, 1, "needle in plan"))
		writeSearchLines(t, e, "a", nudgeLine(t, 1, "needle in a"))
		writeSearchLines(t, e, "a1", nudgeLine(t, 1, "needle in a1"))
		opts := searchOpts()
		opts.children = []string{"a"}
		assert.Equal(t, []string{"a"}, hitIDs(runSearch(t, e, "needle", opts)))
	})
	t.Run("--child names a removed descendant by its id", func(t *testing.T) {
		e := logsApp(t, nil, &claudeClientMock{})
		writeSearchLines(t, e, "gone1", nudgeLine(t, 1, "needle removed child"))
		require.NoError(t, machine.NewStore(e.app.paths.State).WriteResult("boss", "gone1", &machine.Result{Verdict: "FAIL", Ancestors: []string{"plan", "boss"}, RecordedAt: testNow()}, nil))
		opts := searchOpts()
		opts.children = []string{"gone1"}
		assert.Equal(t, []string{"gone1"}, hitIDs(runSearch(t, e, "needle", opts)))
	})
	t.Run("--child refuses a workspace that isn't a descendant", func(t *testing.T) {
		for arg, code := range map[string]errorCode{
			"other": codeNotDescendant,
			"boss":  codeNotDescendant,
			"nope":  codeWorkspaceNotFound,
		} {
			e := logsApp(t, nil, &claudeClientMock{})
			writeSearchLines(t, e, "other", nudgeLine(t, 1, "needle in a sibling"))
			opts := searchOpts()
			opts.children = []string{arg}
			err := e.app.runMachineSearch(t.Context(), "needle", opts)
			assertCliCode(t, err, code)
			assert.Empty(t, e.stdout.String(), arg)
		}
	})
	t.Run("--kinds keeps only events of those kinds", func(t *testing.T) {
		e := logsApp(t, nil, &claudeClientMock{})
		writeSearchLines(t, e, "a",
			nudgeLine(t, 1, "needle as a nudge"),
			transcriptLine(t, 2, "response", map[string]any{"text": "needle as a response"}),
		)
		opts := searchOpts()
		opts.kinds = "response"
		got := runSearch(t, e, "needle", opts)
		require.Len(t, got.Hits, 1)
		assert.Equal(t, "response", got.Hits[0].Kind)
		assert.Equal(t, int64(2), got.Hits[0].Seq)
	})
	t.Run("only the payload's strings match, not the head fields", func(t *testing.T) {
		e := logsApp(t, nil, &claudeClientMock{})
		writeSearchLines(t, e, "a",
			transcriptLine(t, 1, "response", map[string]any{"text": "nothing here"}),
			transcriptLine(t, 2, "response", map[string]any{"tool_calls": []any{map[string]any{"name": "needle"}}}),
		)
		got := runSearch(t, e, "response|2026|needle", searchOpts())
		require.Len(t, got.Hits, 1)
		assert.Equal(t, int64(2), got.Hits[0].Seq)
		assert.Equal(t, "needle", got.Hits[0].Snippet)
	})
	t.Run("the snippet is up to 160 characters around the first match", func(t *testing.T) {
		e := logsApp(t, nil, &claudeClientMock{})
		long := strings.Repeat("a", 300) + "NEEDLE" + strings.Repeat("b", 300)
		writeSearchLines(t, e, "a", nudgeLine(t, 1, long), nudgeLine(t, 2, "short NEEDLE text"))
		got := runSearch(t, e, "NEEDLE", searchOpts())
		require.Len(t, got.Hits, 2)
		snippet := got.Hits[0].Snippet
		assert.Equal(t, 160, utf8.RuneCountInString(snippet))
		idx := strings.Index(snippet, "NEEDLE")
		assert.GreaterOrEqual(t, idx, 70, "context before the match")
		assert.GreaterOrEqual(t, len(snippet)-idx-len("NEEDLE"), 70, "context after the match")
		assert.Equal(t, "short NEEDLE text", got.Hits[1].Snippet)
	})
	t.Run("--limit bounds the hits and says whether more matched", func(t *testing.T) {
		e := logsApp(t, nil, &claudeClientMock{})
		writeSearchLines(t, e, "a", nudgeLine(t, 1, "needle one"), nudgeLine(t, 2, "needle two"), nudgeLine(t, 3, "needle three"))
		opts := searchOpts()
		opts.limit = 2
		got := runSearch(t, e, "needle", opts)
		assert.Len(t, got.Hits, 2)
		assert.True(t, got.More)
		e = logsApp(t, nil, &claudeClientMock{})
		writeSearchLines(t, e, "a", nudgeLine(t, 1, "needle one"), nudgeLine(t, 2, "needle two"), nudgeLine(t, 3, "needle three"))
		opts.limit = 3
		got = runSearch(t, e, "needle", opts)
		assert.Len(t, got.Hits, 3)
		assert.False(t, got.More)
	})
	t.Run("a limit outside 1 to 500 and a bad regular expression are usage errors", func(t *testing.T) {
		e := logsApp(t, nil, &claudeClientMock{})
		for _, limit := range []int{0, -1, searchMaxLimit + 1} {
			err := e.app.runMachineSearch(t.Context(), "needle", &machineSearchOptions{limit: limit})
			assertCliCode(t, err, codeUsage)
		}
		err := e.app.runMachineSearch(t.Context(), "(", searchOpts())
		assertCliCode(t, err, codeUsage)
		assert.Empty(t, e.stdout.String())
	})
	t.Run("the byte budget stops the read and sets more", func(t *testing.T) {
		e := logsApp(t, nil, &claudeClientMock{})
		first := nudgeLine(t, 1, "needle first")
		writeSearchLines(t, e, "a", first, nudgeLine(t, 2, "needle second"), nudgeLine(t, 3, "needle third"))
		e.app.searchBudget = int64(len(first) + 1 + 10)
		got := runSearch(t, e, "needle", searchOpts())
		assert.Len(t, got.Hits, 1)
		assert.True(t, got.More)
		assert.NotEmpty(t, got.Warnings)
	})
	t.Run("a line longer than 64 KiB is skipped with a warning", func(t *testing.T) {
		e := logsApp(t, nil, &claudeClientMock{})
		huge := strings.Repeat("x", 70<<10) + " needle"
		writeSearchLines(t, e, "a", nudgeLine(t, 1, huge), nudgeLine(t, 2, "needle small"))
		got := runSearch(t, e, "needle", searchOpts())
		require.Len(t, got.Hits, 1)
		assert.Equal(t, int64(2), got.Hits[0].Seq)
		require.Len(t, got.Warnings, 1)
		assert.Contains(t, got.Warnings[0], "64 KiB")
	})
	t.Run("a line that isn't JSON is skipped with a warning", func(t *testing.T) {
		e := logsApp(t, nil, &claudeClientMock{})
		writeSearchLines(t, e, "a", "not json needle", nudgeLine(t, 2, "needle ok"))
		got := runSearch(t, e, "needle", searchOpts())
		require.Len(t, got.Hits, 1)
		assert.Equal(t, int64(2), got.Hits[0].Seq)
		assert.NotEmpty(t, got.Warnings)
	})
	t.Run("no hits prints empty arrays", func(t *testing.T) {
		e := logsApp(t, nil, &claudeClientMock{})
		require.NoError(t, e.app.runMachineSearch(t.Context(), "needle", searchOpts()))
		assert.Contains(t, e.stdout.String(), `"hits":[]`)
		assert.Contains(t, e.stdout.String(), `"warnings":[]`)
		assert.Contains(t, e.stdout.String(), `"more":false`)
	})
}

func TestApp_newMachineSearchCmd(t *testing.T) {
	e := logsApp(t, nil, &claudeClientMock{})
	cmd := e.app.newMachineSearchCmd()
	t.Run("--limit defaults to 50", func(t *testing.T) {
		assert.Equal(t, strconv.Itoa(searchDefaultLimit), cmd.Flags().Lookup("limit").DefValue)
	})
	t.Run("--child may repeat", func(t *testing.T) {
		require.NoError(t, cmd.Flags().Set("child", "a"))
		require.NoError(t, cmd.Flags().Set("child", "a1"))
		got, err := cmd.Flags().GetStringArray("child")
		require.NoError(t, err)
		assert.Equal(t, []string{"a", "a1"}, got)
	})
	t.Run("takes exactly one regular expression", func(t *testing.T) {
		require.Error(t, cmd.Args(cmd, nil))
		require.Error(t, cmd.Args(cmd, []string{"a", "b"}))
		require.NoError(t, cmd.Args(cmd, []string{"a"}))
	})
}

func TestApp_runMachineSearch_edges(t *testing.T) {
	t.Run("a budget that exactly fits the file is more=false with no warning", func(t *testing.T) {
		e := logsApp(t, nil, &claudeClientMock{})
		l1, l2 := nudgeLine(t, 1, "needle first"), nudgeLine(t, 2, "needle second")
		writeSearchLines(t, e, "a", l1, l2)
		e.app.searchBudget = int64(len(l1) + len(l2) + 2)
		got := runSearch(t, e, "needle", searchOpts())
		assert.Len(t, got.Hits, 2)
		assert.False(t, got.More)
		assert.Empty(t, got.Warnings)
	})
	t.Run("the budget carries from one transcript to the next", func(t *testing.T) {
		e := logsApp(t, nil, &claudeClientMock{})
		l1, l2 := nudgeLine(t, 1, "needle one"), nudgeLine(t, 2, "needle two")
		writeSearchLines(t, e, "plan", l1, l2)
		writeSearchLines(t, e, "a", nudgeLine(t, 1, "needle a1"), nudgeLine(t, 2, "needle a2"))
		// plan's file fits, with a byte or two over: a fresh budget per file would read all of a.
		e.app.searchBudget = int64(len(l1)+len(l2)+2) + 10
		got := runSearch(t, e, "needle", searchOpts())
		assert.True(t, got.More)
		assert.NotEmpty(t, got.Warnings)
		assert.Len(t, got.Hits, 2)
		for _, h := range got.Hits {
			assert.Equal(t, "plan", h.ID)
		}
	})
	t.Run("hits come in the order of the transcripts: the caller, then its descendants", func(t *testing.T) {
		e := logsApp(t, nil, &claudeClientMock{})
		for _, id := range []string{"b", "a1", "a", "plan"} {
			writeSearchLines(t, e, id, nudgeLine(t, 1, "needle in "+id), nudgeLine(t, 2, "needle again in "+id))
		}
		got := runSearch(t, e, "needle", searchOpts())
		ids := make([]string, 0, len(got.Hits))
		for _, h := range got.Hits {
			ids = append(ids, h.ID)
		}
		// The caller first, then its descendants in listing order (not
		// the order the transcripts were written in).
		assert.Equal(t, []string{"plan", "plan", "a", "a", "b", "b", "a1", "a1"}, ids)
	})
	t.Run("a final line with no newline is still searched", func(t *testing.T) {
		e := logsApp(t, nil, &claudeClientMock{})
		files := runner.FilesFor(e.app.paths.State, "a")
		require.NoError(t, os.MkdirAll(files.Dir, 0o700))
		body := nudgeLine(t, 1, "needle one") + "\n" + nudgeLine(t, 2, "needle last")
		require.NoError(t, os.WriteFile(files.Transcript(), []byte(body), 0o600))
		got := runSearch(t, e, "needle", searchOpts())
		require.Len(t, got.Hits, 2)
		assert.Equal(t, int64(2), got.Hits[1].Seq)
	})
	t.Run("an over-long final line with no newline is skipped with a warning", func(t *testing.T) {
		e := logsApp(t, nil, &claudeClientMock{})
		files := runner.FilesFor(e.app.paths.State, "a")
		require.NoError(t, os.MkdirAll(files.Dir, 0o700))
		body := nudgeLine(t, 1, "needle one") + "\n" + nudgeLine(t, 2, strings.Repeat("x", 70<<10)+" needle")
		require.NoError(t, os.WriteFile(files.Transcript(), []byte(body), 0o600))
		got := runSearch(t, e, "needle", searchOpts())
		require.Len(t, got.Hits, 1)
		require.Len(t, got.Warnings, 1)
		assert.Contains(t, got.Warnings[0], "64 KiB")
	})
	t.Run("an invalid --kinds is a usage error", func(t *testing.T) {
		e := logsApp(t, nil, &claudeClientMock{})
		opts := searchOpts()
		opts.kinds = "nudge,,response"
		err := e.app.runMachineSearch(t.Context(), "needle", opts)
		assertCliCode(t, err, codeUsage)
		assert.Empty(t, e.stdout.String())
	})
	t.Run("events written by agent.Transcript are found by their payload, not their envelope", func(t *testing.T) {
		e := logsApp(t, nil, &claudeClientMock{})
		files := runner.FilesFor(e.app.paths.State, "a")
		require.NoError(t, os.MkdirAll(files.Dir, 0o700))
		tr, err := agent.OpenTranscript(files.Transcript(), nil)
		require.NoError(t, err)
		require.NoError(t, tr.Write(agent.Event{Step: 1, Kind: agent.KindNudge, Payload: agent.NudgeEvent{Reason: "needle reason"}}))
		require.NoError(t, tr.Write(agent.Event{Step: 2, Kind: agent.KindNudge, Payload: agent.NudgeEvent{Reason: "other"}}))
		require.NoError(t, tr.Close())
		got := runSearch(t, e, "needle", searchOpts())
		require.Len(t, got.Hits, 1)
		assert.Equal(t, int64(1), got.Hits[0].Seq)
		assert.Equal(t, "nudge", got.Hits[0].Kind)
		// Every top-level key the writer adds beside the payload stays out of the match.
		raw, err := os.ReadFile(files.Transcript())
		require.NoError(t, err)
		var line map[string]any
		require.NoError(t, json.Unmarshal([]byte(strings.SplitN(string(raw), "\n", 2)[0]), &line))
		delete(line, "reason")
		for k := range line {
			assert.Contains(t, []string{"v", "seq", "time", "step", "kind"}, k, "the writer added an envelope key search doesn't know")
		}
		e.stdout.Reset()
		assert.Empty(t, runSearch(t, e, `^(1|nudge|2026-)`, searchOpts()).Hits)
	})
}

// useStatePaths makes the config loader return e's own paths, so a command run
// through the root command reads the transcripts the test wrote.
func useStatePaths(e *mockedApp) {
	e.app.configs = &configLoaderMock{LoadFunc: func(string) (config.Paths, config.Config, error) {
		return e.app.paths, testConfig(), nil
	}}
}

func TestApp_newMachineSearchCmd_execute(t *testing.T) {
	t.Run("the flags reach the options: --kinds, --limit and --child", func(t *testing.T) {
		e := logsApp(t, nil, &claudeClientMock{})
		files := runner.FilesFor(e.app.paths.State, "a")
		require.NoError(t, os.MkdirAll(files.Dir, 0o700))
		writeSearchLines(t, e, "a",
			transcriptLine(t, 1, "response", map[string]any{"text": "needle response"}),
			nudgeLine(t, 2, "needle nudge 1"),
			nudgeLine(t, 3, "needle nudge 2"))
		writeSearchLines(t, e, "a1", nudgeLine(t, 1, "needle in a1"))
		useStatePaths(e)
		require.Equal(t, exitOK, runMachine(t, e, "machine", "search", "--kinds", "nudge", "--limit", "1", "--child", "a", "needle"), e.stderr.String())
		var got searchResult
		require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &got))
		require.Len(t, got.Hits, 1)
		assert.Equal(t, "a", got.Hits[0].ID)
		assert.Equal(t, "nudge", got.Hits[0].Kind)
		assert.Equal(t, int64(2), got.Hits[0].Seq)
		assert.True(t, got.More)
	})
	t.Run("without flags the default limit applies", func(t *testing.T) {
		e := logsApp(t, nil, &claudeClientMock{})
		lines := make([]string, 0, searchDefaultLimit+5)
		for i := 1; i <= searchDefaultLimit+5; i++ {
			lines = append(lines, nudgeLine(t, i, "needle"))
		}
		writeSearchLines(t, e, "a", lines...)
		useStatePaths(e)
		require.Equal(t, exitOK, runMachine(t, e, "machine", "search", "needle"), e.stderr.String())
		var got searchResult
		require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &got))
		assert.Len(t, got.Hits, searchDefaultLimit)
		assert.True(t, got.More)
	})
}

// the missing-dir case: a child with no transcript yet has no hits and no warning.
func TestApp_runMachineSearch_noTranscript(t *testing.T) {
	e := logsApp(t, nil, &claudeClientMock{})
	got := runSearch(t, e, "needle", searchOpts())
	assert.Empty(t, got.Hits)
	assert.Empty(t, got.Warnings)
	assert.False(t, got.More)
}

func TestApp_newMachineLogsCmd_use(t *testing.T) {
	e := logsApp(t, nil, &claudeClientMock{})
	use := e.app.newMachineLogsCmd().Use
	for _, flag := range []string{"--tail", "--format", "--kinds", "--since", "--follow", "--follow-timeout"} {
		assert.Contains(t, use, flag)
	}
}
