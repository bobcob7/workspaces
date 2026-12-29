package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/loop"
	"github.com/bobcob7/workspaces/internal/machine"
	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// writeReportFile writes content to a file in t's temp dir and returns its path.
func writeReportFile(t *testing.T, content []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "r.md")
	require.NoError(t, os.WriteFile(path, content, 0o600))
	return path
}

func TestApp_runMachineResult(t *testing.T) {
	reportPath := func(e *mockedApp, root, child string) string {
		return filepath.Join(machine.NewStore(e.app.paths.State).Dir(root, child), "report.md")
	}
	t.Run("records a verdict and report from plan, and prints it", func(t *testing.T) {
		e := newMachineApp(t)
		e.app.global.json = true
		file := writeReportFile(t, []byte("# Report\n"))
		require.NoError(t, e.app.runMachineResult("pass", file, ""))
		want := fmt.Sprintf(`{"id":"plan","root":"boss","role":null,"result":{"verdict":"PASS","outcome":"pass","report":%q,"recorded_at":%q,"data":null,"data_file":null},"warnings":[]}`,
			reportPath(e, "boss", "plan"), formatTime(testNow()))
		assert.JSONEq(t, want, e.stdout.String())
		kept, err := os.ReadFile(reportPath(e, "boss", "plan"))
		require.NoError(t, err)
		assert.Equal(t, "# Report\n", string(kept))
	})
	t.Run("a verdict without a report deletes the earlier one", func(t *testing.T) {
		e := newMachineApp(t)
		e.app.global.json = true
		require.NoError(t, e.app.runMachineResult("pass", writeReportFile(t, []byte("first")), ""))
		e.stdout.Reset()
		require.NoError(t, e.app.runMachineResult("FAIL", "", ""))
		assert.JSONEq(t, `{"verdict":"FAIL","outcome":"fail","report":null,"recorded_at":"`+formatTime(testNow())+`","data":null,"data_file":null}`,
			jsonField(t, e.stdout.String(), "result"))
		_, err := os.Stat(reportPath(e, "boss", "plan"))
		assert.ErrorIs(t, err, os.ErrNotExist)
	})
	t.Run("reads the report from stdin", func(t *testing.T) {
		e := newMachineApp(t)
		e.app.stdin = strings.NewReader("ok")
		require.NoError(t, e.app.runMachineResult("pass", "-", ""))
		kept, err := os.ReadFile(reportPath(e, "boss", "plan"))
		require.NoError(t, err)
		assert.Equal(t, "ok", string(kept))
	})
	t.Run("a verdict that isn't a verdict is result_invalid", func(t *testing.T) {
		e := newMachineApp(t)
		requireCode(t, codeResultInvalid, e.app.runMachineResult("no way", "", ""))
	})
	t.Run("a verdict outside the role's lists is result_invalid", func(t *testing.T) {
		e := newMachineApp(t)
		require.NoError(t, machine.NewStore(e.app.paths.State).WriteSpawn("boss", "plan", &machine.Spawn{
			Role: "reviewer",
			Pass: []string{"PASS", "FLAKY"},
			Fail: []string{"FAIL"},
		}))
		err := e.app.runMachineResult("APPROVED", "", "")
		requireCode(t, codeResultInvalid, err)
		require.ErrorContains(t, err, "verdict APPROVED isn't one of role reviewer's: PASS, FLAKY, FAIL")
		require.NoError(t, e.app.runMachineResult("flaky", "", ""))
	})
	t.Run("an empty report is result_invalid", func(t *testing.T) {
		e := newMachineApp(t)
		requireCode(t, codeResultInvalid, e.app.runMachineResult("PASS", writeReportFile(t, nil), ""))
	})
	t.Run("a report over the limit is result_invalid", func(t *testing.T) {
		e := newMachineApp(t)
		big := make([]byte, machine.MaxReportSize+1)
		requireCode(t, codeResultInvalid, e.app.runMachineResult("PASS", writeReportFile(t, big), ""))
	})
	t.Run("a missing report is result_invalid", func(t *testing.T) {
		e := newMachineApp(t)
		requireCode(t, codeResultInvalid, e.app.runMachineResult("PASS", filepath.Join(t.TempDir(), "nope.md"), ""))
	})
	t.Run("outside a workspace", func(t *testing.T) {
		e := newMachineApp(t)
		e.outside()
		requireCode(t, codeOutsideWorkspace, e.app.runMachineResult("PASS", "", ""))
	})
	t.Run("a listing that fails", func(t *testing.T) {
		e := newMachineApp(t)
		e.store.ListFunc = func() ([]workspace.Workspace, error) { return nil, errTest }
		assert.ErrorIs(t, e.app.runMachineResult("PASS", "", ""), errTest)
	})
}

// newRunRootApp is a test App run from boss, the root of machineTree, with
// loop data in a temp dir and boss a loop run when run is true.
func newRunRootApp(t *testing.T, run bool) *mockedApp {
	t.Helper()
	e := newMachineApp(t)
	e.app.getwd = func() (string, error) { return "/cfg/workspaces/boss", nil }
	e.store.ContainingFunc = func(string) (workspace.Workspace, error) { return machineTree()[0], nil }
	e.app.loopData = withLoopData(t, e.app)
	if run {
		require.NoError(t, e.app.loopData.WriteRunMark("boss", loop.RunMark{Loop: "deps-bump", StartedAt: testNow()}))
	}
	return e
}

func TestApp_runMachineResultBlocked(t *testing.T) {
	t.Run("a loop run's root records its question as blocked", func(t *testing.T) {
		e := newRunRootApp(t, true)
		e.app.global.json = true
		require.NoError(t, e.app.runMachineResult("blocked", writeReportFile(t, []byte("Which version?")), ""))
		var got machineResultJSON
		require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &got))
		assert.Equal(t, "BLOCKED", got.Result.Verdict)
		assert.Equal(t, "blocked", got.Result.Outcome)
	})
	t.Run("without --file is result_invalid", func(t *testing.T) {
		e := newRunRootApp(t, true)
		requireCode(t, codeResultInvalid, e.app.runMachineResult("BLOCKED", "", ""))
	})
	t.Run("from a workspace with no run mark is result_invalid", func(t *testing.T) {
		e := newRunRootApp(t, false)
		err := e.app.runMachineResult("BLOCKED", writeReportFile(t, []byte("?")), "")
		requireCode(t, codeResultInvalid, err)
		require.ErrorContains(t, err, "BLOCKED is only for a loop run's own verdict")
	})
	t.Run("from a child of a loop run is result_invalid", func(t *testing.T) {
		e := newMachineApp(t)
		e.app.loopData = withLoopData(t, e.app)
		require.NoError(t, e.app.loopData.WriteRunMark("boss", loop.RunMark{Loop: "deps-bump", StartedAt: testNow()}))
		requireCode(t, codeResultInvalid, e.app.runMachineResult("BLOCKED", writeReportFile(t, []byte("?")), ""))
	})
	t.Run("a run mark that can't be read is an error, not result_invalid", func(t *testing.T) {
		e := newRunRootApp(t, false)
		dir := filepath.Join(e.app.loopData.StateDir(), "boss")
		require.NoError(t, os.MkdirAll(dir, 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "loop.toml"), []byte("version = 99\nloop = \"deps-bump\"\n"), 0o600))
		err := e.app.runMachineResult("BLOCKED", writeReportFile(t, []byte("?")), "")
		require.Error(t, err)
		require.ErrorIs(t, err, loop.ErrNewerData)
		assert.NotErrorIs(t, err, errBlockedNotRun)
	})
}

func TestApp_newMachineResultCmd(t *testing.T) {
	e := newMachineApp(t)
	cmd := e.app.newMachineResultCmd()
	t.Run("takes exactly one verdict", func(t *testing.T) {
		requireCode(t, codeUsage, cmd.Args(cmd, nil))
		requireCode(t, codeUsage, cmd.Args(cmd, []string{"PASS", "FAIL"}))
		assert.NoError(t, cmd.Args(cmd, []string{"PASS"}))
	})
	t.Run("has a --file flag", func(t *testing.T) {
		assert.NotNil(t, cmd.Flags().Lookup("file"))
	})
	t.Run("--help says what an agent needs the first time", func(t *testing.T) {
		e := newMachineApp(t)
		require.Equal(t, exitOK, runMachine(t, e, "machine", "result", "--help"), e.stderr.String())
		out := e.stdout.String()
		for _, want := range []string{
			"last step", "--file -", "free-form markdown", "1 byte to 1 MiB", "report: null",
			"done to total", "ws llm machine result", "printf 'Counted to 10\\n' | ws machine result PASS --file -",
		} {
			assert.Contains(t, out, want)
		}
	})
	t.Run("the report as an argument is a usage error naming --file", func(t *testing.T) {
		e := newMachineApp(t)
		assert.Equal(t, exitUsage, runMachine(t, e, "machine", "result", "PASS", "one-line report"))
		assert.Contains(t, e.stderr.String(), "pass the report with --file")
	})
}

func TestApp_readReport(t *testing.T) {
	t.Run("no file is no report", func(t *testing.T) {
		e := newMachineApp(t)
		report, err := e.app.readReport("")
		require.NoError(t, err)
		assert.Nil(t, report)
	})
	t.Run("- reads stdin", func(t *testing.T) {
		e := newMachineApp(t)
		e.app.stdin = strings.NewReader("from stdin")
		report, err := e.app.readReport("-")
		require.NoError(t, err)
		assert.Equal(t, "from stdin", string(report))
	})
	t.Run("a file is read", func(t *testing.T) {
		e := newMachineApp(t)
		report, err := e.app.readReport(writeReportFile(t, []byte("from file")))
		require.NoError(t, err)
		assert.Equal(t, "from file", string(report))
	})
	t.Run("a report of exactly the limit is kept", func(t *testing.T) {
		e := newMachineApp(t)
		report, err := e.app.readReport(writeReportFile(t, make([]byte, machine.MaxReportSize)))
		require.NoError(t, err)
		assert.Len(t, report, machine.MaxReportSize)
	})
	t.Run("empty stdin is result_invalid", func(t *testing.T) {
		e := newMachineApp(t)
		e.app.stdin = strings.NewReader("")
		_, err := e.app.readReport("-")
		requireCode(t, codeResultInvalid, err)
	})
	t.Run("a directory is result_invalid", func(t *testing.T) {
		e := newMachineApp(t)
		_, err := e.app.readReport(t.TempDir())
		requireCode(t, codeResultInvalid, err)
	})
}

func TestResultInfo(t *testing.T) {
	recordedAt := testNow()
	t.Run("nil without a result", func(t *testing.T) {
		assert.Nil(t, resultInfo(&machine.Record{Child: "a"}))
	})
	t.Run("a default verdict passes", func(t *testing.T) {
		info := resultInfo(&machine.Record{Result: &machine.Result{Verdict: "APPROVED", RecordedAt: recordedAt}})
		require.NotNil(t, info)
		assert.Equal(t, "APPROVED", info.Verdict)
		assert.Equal(t, "pass", info.Outcome)
		assert.Nil(t, info.Report)
		assert.Equal(t, formatTime(recordedAt), info.RecordedAt)
	})
	t.Run("a role's fail verdict fails, and keeps its report path", func(t *testing.T) {
		rec := &machine.Record{
			Spawn:      &machine.Spawn{Pass: []string{"PASS"}, Fail: []string{"FAIL"}},
			Result:     &machine.Result{Verdict: "FAIL", RecordedAt: recordedAt, Report: true},
			ReportPath: "/state/root/machine/a/report.md",
		}
		info := resultInfo(rec)
		require.NotNil(t, info)
		assert.Equal(t, "fail", info.Outcome)
		require.NotNil(t, info.Report)
		assert.Equal(t, "/state/root/machine/a/report.md", *info.Report)
	})
}

// jsonField is the JSON value of key in the object out.
func jsonField(t *testing.T, out, key string) string {
	t.Helper()
	var fields map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(out), &fields))
	raw, ok := fields[key]
	require.True(t, ok, "no %s in %s", key, out)
	return string(raw)
}

func TestResultArgs(t *testing.T) {
	app, _, _ := newTestApp()
	cmd := app.newMachineResultCmd()
	t.Run("accepts exactly one verdict", func(t *testing.T) {
		assert.NoError(t, resultArgs(cmd, []string{"PASS"}))
	})
	t.Run("without a verdict names --file for the report", func(t *testing.T) {
		err := resultArgs(cmd, nil)
		requireUsageError(t, err)
		require.ErrorContains(t, err, "needs a verdict such as PASS or FAIL")
		require.ErrorContains(t, err, "--file PATH or --file - (stdin)")
	})
	t.Run("with the report as a second argument says where it goes", func(t *testing.T) {
		err := resultArgs(cmd, []string{"PASS", "one-line report"})
		requireUsageError(t, err)
		require.ErrorContains(t, err, "takes exactly one verdict, got 2 arguments")
		require.ErrorContains(t, err, "pass the report with --file PATH or --file - (stdin)")
	})
}

func TestApp_runMachineResultMessage(t *testing.T) {
	inbox := func(t *testing.T, e *mockedApp) []mail.Entry {
		t.Helper()
		got, err := e.mail.Query(t.Context(), "boss", mail.Query{Kinds: []mail.Kind{mail.KindResult}})
		require.NoError(t, err)
		return got
	}
	t.Run("appends a result message to the parent", func(t *testing.T) {
		e := newMachineApp(t)
		withMailbox(t, e)
		file := writeReportFile(t, []byte("# Report\n"))
		require.NoError(t, e.app.runMachineResult("pass", file, ""))
		got := inbox(t, e)
		require.Len(t, got, 1)
		m := got[0]
		assert.Equal(t, mail.PartyAgent, m.From.Kind)
		assert.Equal(t, "plan", m.From.Workspace)
		assert.Equal(t, mail.Party{Kind: mail.PartyAgent, Workspace: "boss"}, m.To)
		assert.Contains(t, m.Subject, "PASS")
		var data map[string]any
		require.NoError(t, json.Unmarshal(m.Data, &data))
		assert.Equal(t, "PASS", data["verdict"])
		assert.Equal(t, "pass", data["outcome"])
		assert.Equal(t, filepath.Join(machine.NewStore(e.app.paths.State).Dir("boss", "plan"), "report.md"), data["report"])
		assert.Nil(t, data["data"])
		assert.Nil(t, data["data_file"])
	})
	t.Run("carries the structured data inline, or its file when it is large", func(t *testing.T) {
		e := newMachineApp(t)
		withMailbox(t, e)
		data := writeReportFile(t, []byte(`{"n":1}`))
		require.NoError(t, e.app.runMachineResult("pass", "", data))
		var got map[string]any
		require.NoError(t, json.Unmarshal(inbox(t, e)[0].Data, &got))
		assert.Equal(t, map[string]any{"n": float64(1)}, got["data"])
		assert.Nil(t, got["data_file"])
		e = newMachineApp(t)
		withMailbox(t, e)
		big := writeReportFile(t, []byte(`{"s":"`+strings.Repeat("x", maxInlineData)+`"}`))
		require.NoError(t, e.app.runMachineResult("pass", "", big))
		got = nil
		require.NoError(t, json.Unmarshal(inbox(t, e)[0].Data, &got))
		assert.Nil(t, got["data"])
		assert.Equal(t, filepath.Join(machine.NewStore(e.app.paths.State).Dir("boss", "plan"), "result.json"), got["data_file"])
	})
	t.Run("a result that is refused records no message", func(t *testing.T) {
		e := newMachineApp(t)
		withMailbox(t, e)
		requireCode(t, codeResultInvalid, e.app.runMachineResult("not a verdict", "", ""))
		assert.Empty(t, inbox(t, e))
	})
	t.Run("a workspace with no parent sends nothing", func(t *testing.T) {
		e := newMachineApp(t)
		withMailbox(t, e)
		e.store.ContainingFunc = func(string) (workspace.Workspace, error) { return machineTree()[0], nil }
		require.NoError(t, e.app.runMachineResult("pass", "", ""))
		assert.Empty(t, inbox(t, e))
	})
	t.Run("a refused message is a warning, and the result is still recorded", func(t *testing.T) {
		e := newMachineApp(t)
		e.app.global.json = true
		withMailbox(t, e)
		for range mail.RateLimitPerMinute {
			seed(t, e, &mail.Message{Kind: mail.KindNote, From: agentParty("plan"), To: agentParty("boss"), Body: "n"})
		}
		require.NoError(t, e.app.runMachineResult("pass", "", ""))
		assert.Empty(t, inbox(t, e))
		out := jsonObjectOf(t, e.stdout.String())
		assert.Contains(t, strings.Join(hintWarnings(t, out), "\n"), "result message")
		rec, err := machine.NewStore(e.app.paths.State).Read("boss", "plan")
		require.NoError(t, err)
		require.NotNil(t, rec.Result)
	})
}

func TestApp_runMachineResultLoopReport(t *testing.T) {
	reports := func(t *testing.T, e *mockedApp) []mail.Entry {
		t.Helper()
		got, err := e.mail.Query(t.Context(), "boss", mail.Query{Party: mail.PartyWS})
		require.NoError(t, err)
		return got
	}
	// loopMailbox serves the mailbox with boss's run mark where the daemon's
	// mail tree reads it: the state directory, not the loop data of newRunRootApp.
	loopMailbox := func(t *testing.T, e *mockedApp) {
		t.Helper()
		withMailbox(t, e)
		require.NoError(t, loop.NewDataStore(e.app.paths.State).WriteRunMark("boss", loop.RunMark{Loop: "deps-bump", StartedAt: testNow()}))
	}
	t.Run("a loop run's BLOCKED tells the person its question", func(t *testing.T) {
		e := newRunRootApp(t, true)
		loopMailbox(t, e)
		require.NoError(t, e.app.runMachineResult("blocked", writeReportFile(t, []byte("Which version?")), ""))
		got := reports(t, e)
		require.Len(t, got, 1)
		m := got[0]
		assert.Equal(t, mail.KindNote, m.Kind)
		assert.Equal(t, mail.Party{Kind: mail.PartyWS, Workspace: "boss"}, m.From)
		assert.Equal(t, mail.Party{Kind: mail.PartyPerson}, m.To)
		assert.Equal(t, "Loop deps-bump is blocked", m.Subject)
		assert.Equal(t, "Which version?", m.Body)
		assert.JSONEq(t, `{"type":"loop_blocked","loop":"deps-bump"}`, string(m.Data))
	})
	t.Run("PASS and FAIL report nothing", func(t *testing.T) {
		for _, v := range []string{"pass", "fail"} {
			e := newRunRootApp(t, true)
			loopMailbox(t, e) // the daemon would accept a report from boss
			// With a report: an empty body would be refused whatever the client did.
			require.NoError(t, e.app.runMachineResult(v, writeReportFile(t, []byte("done")), ""))
			assert.Empty(t, reports(t, e), v)
		}
	})
	t.Run("the question is cut to the body limit, on a character boundary", func(t *testing.T) {
		e := newRunRootApp(t, true)
		loopMailbox(t, e)
		question := strings.Repeat("é", mail.MaxBodyBytes) // two bytes each: the cut falls inside one
		require.NoError(t, e.app.runMachineResult("blocked", writeReportFile(t, []byte(question)), ""))
		got := reports(t, e)
		require.Len(t, got, 1)
		assert.Len(t, got[0].Body, mail.MaxBodyBytes)
		assert.True(t, utf8.ValidString(got[0].Body))
	})
	t.Run("a daemon that is down is started for the question", func(t *testing.T) {
		e := newRunRootApp(t, true)
		loopMailbox(t, e)
		dial, running := e.app.dialMail, false
		e.app.dialMail = func(ctx context.Context, autostart bool) (mailClient, error) {
			if running = running || autostart; !running {
				return nil, newError(codeDaemonUnavailable, errors.New("no daemon"))
			}
			return dial(ctx, autostart)
		}
		require.NoError(t, e.app.runMachineResult("blocked", writeReportFile(t, []byte("Which version?")), ""))
		got := reports(t, e)
		require.Len(t, got, 1, "the person never sees the question")
		assert.Equal(t, "Which version?", got[0].Body)
	})
	t.Run("a daemon that can't be reached is a warning, and the result stands", func(t *testing.T) {
		e := newRunRootApp(t, true)
		e.app.global.json = true
		e.app.dialMail = func(context.Context, bool) (mailClient, error) { return nil, errors.New("no daemon") }
		require.NoError(t, e.app.runMachineResult("blocked", writeReportFile(t, []byte("Which?")), ""))
		var got machineResultJSON
		require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &got))
		assert.Equal(t, "BLOCKED", got.Result.Verdict)
		assert.Contains(t, strings.Join(got.Warnings, "\n"), "loop deps-bump is blocked")
	})
}
