package runner

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/agent/tools"
	"github.com/bobcob7/workspaces/internal/machine"
	"github.com/bobcob7/workspaces/internal/mail"
)

const nobodyAnswers = "Nobody answers during a scheduled run. If you need an answer, call record_result with BLOCKED and your question as the report."

var recordBlocked = toolSSE("call_blocked", "record_result", `{"verdict":"BLOCKED","report":"Which branch?"}`)

// loopRun is a run fixture's mutation: a run of loop "deps".
func loopRun(run *Run) { run.Loop = "deps" }

// ownStore is the store for a parentless run in workspace ws-1: it is its own root.
func ownStore(state string) fixedLineage {
	return fixedLineage{Store: machine.NewStore(state), root: "ws-1"}
}

// loopMail is the mail of a loop run with an empty inbox, whose report of a
// blocked run returns err.
func loopMail(err error) *mailClientMock {
	return &mailClientMock{
		InboxFunc:         func(context.Context, int64, time.Duration) ([]mail.Entry, error) { return nil, nil },
		ReportBlockedFunc: func(context.Context, string, string) error { return err },
	}
}

func TestExecute_loopRun(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ reply, verdict, report string }{
		"BLOCKED": {recordBlocked, "BLOCKED", "Which branch?"},
		"PASS":    {recordPass, "PASS", "all good"},
	} {
		t.Run(name+" lands in the result store, and no runner/report.md", func(t *testing.T) {
			t.Parallel()
			model := newModelServer(t, script(tc.reply))
			files, workspace := newRunFixture(t, model.URL, loopRun)
			in := testInput(t, files, workspace, false)
			state := stateDir(files)
			in.Store = ownStore(state)
			client := loopMail(nil)
			in.Mail, in.AsksThroughWS = client, true
			require.NoError(t, Execute(t.Context(), in))
			rec, err := machine.NewStore(state).Read("ws-1", "ws-1")
			require.NoError(t, err)
			require.NotNil(t, rec.Result)
			assert.Equal(t, tc.verdict, rec.Result.Verdict)
			report, err := os.ReadFile(rec.ReportPath)
			require.NoError(t, err)
			assert.Equal(t, tc.report, string(report))
			st, err := files.ReadStatus()
			require.NoError(t, err)
			require.NotNil(t, st.Verdict)
			assert.Equal(t, tc.verdict, *st.Verdict)
			assert.NoFileExists(t, files.path(reportFile))
			assert.FileExists(t, files.path(usageFile), "usage.json stays in the runner directory")
			if tc.verdict != "BLOCKED" {
				assert.Empty(t, client.ReportBlockedCalls())
				return
			}
			require.Len(t, client.ReportBlockedCalls(), 1)
			assert.Equal(t, "deps", client.ReportBlockedCalls()[0].Loop)
			assert.Equal(t, "Which branch?", client.ReportBlockedCalls()[0].Question)
		})
	}
	t.Run("a report that fails leaves the BLOCKED result as it is", func(t *testing.T) {
		t.Parallel()
		model := newModelServer(t, script(recordBlocked))
		files, workspace := newRunFixture(t, model.URL, loopRun)
		in := testInput(t, files, workspace, false)
		state := stateDir(files)
		in.Store = ownStore(state)
		in.Mail = loopMail(errors.New("no daemon"))
		require.NoError(t, Execute(t.Context(), in))
		rec, err := machine.NewStore(state).Read("ws-1", "ws-1")
		require.NoError(t, err)
		require.NotNil(t, rec.Result)
		assert.Equal(t, "BLOCKED", rec.Result.Verdict)
		assert.Equal(t, 1, model.requests())
		data, err := os.ReadFile(files.Log())
		require.NoError(t, err)
		assert.Contains(t, string(data), "no daemon")
	})
	t.Run("a run that dies records its fail verdict in the store", func(t *testing.T) {
		t.Parallel()
		files := FilesFor(t.TempDir(), "ws-1")
		run := sampleRun()
		run.Parent, run.Loop = "", "deps"
		state := stateDir(files)
		require.NoError(t, Finalize(files, &run, "crashed", "gone", finalizeInput(), ownStore(state)))
		rec, err := machine.NewStore(state).Read("ws-1", "ws-1")
		require.NoError(t, err)
		require.NotNil(t, rec.Result)
		assert.Equal(t, "FAIL", rec.Result.Verdict)
		assert.NoFileExists(t, files.path(reportFile))
	})
	t.Run("a verdict ws machine result stored ends the run", func(t *testing.T) {
		t.Parallel()
		files := FilesFor(t.TempDir(), "ws-1")
		run := sampleRun()
		run.Parent, run.Loop = "", "deps"
		store := ownStore(stateDir(files))
		s := &session{run: run, in: Input{Files: files, Store: store}, log: slog.New(slog.DiscardHandler)}
		assert.False(t, s.resultWritten())
		require.NoError(t, store.WriteResult("ws-1", "ws-1", &machine.Result{Verdict: "BLOCKED"}, []byte("Which?")))
		assert.True(t, s.resultWritten())
	})
	t.Run("a run that isn't a loop's refuses BLOCKED", func(t *testing.T) {
		t.Parallel()
		model := newModelServer(t, script(recordBlocked, recordPass))
		files, workspace := newRunFixture(t, model.URL, nil)
		require.NoError(t, Execute(t.Context(), testInput(t, files, workspace, false)))
		assert.Contains(t, readTranscript(t, files), "verdict BLOCKED is not one of PASS, FAIL")
		report, err := os.ReadFile(files.path(reportFile))
		require.NoError(t, err)
		assert.Equal(t, "all good", string(report))
	})
}

func TestSession_loopRunPrompt(t *testing.T) {
	t.Parallel()
	prompt := func(t *testing.T, name string) (string, []string) {
		t.Helper()
		run := sampleRun()
		run.Parent, run.Loop, run.MCPServers = "", name, nil
		s := &session{
			run: run, log: slog.New(slog.DiscardHandler), redactor: tools.NewRedactor(), logOut: io.Discard,
			in: Input{Files: FilesFor(t.TempDir(), "ws-1"), Workspace: t.TempDir(), Mail: &mailClientMock{}, AsksThroughWS: true},
		}
		toolset, err := s.toolset(t.Context())
		require.NoError(t, err)
		t.Cleanup(func() { _ = s.mcp.manager.Close() })
		var names []string
		for _, def := range toolset.Definitions() {
			names = append(names, def.Name)
		}
		got, err := s.systemPrompt(toolset)
		require.NoError(t, err)
		return got, names
	}
	t.Run("a loop run can't ask, may say BLOCKED, and is told so", func(t *testing.T) {
		got, names := prompt(t, "deps")
		assert.NotContains(t, names, "ask")
		assert.Contains(t, names, "send_message")
		assert.NotContains(t, got, "ask, ")
		assert.NotContains(t, got, "call ask")
		assert.Contains(t, got, "PASS or FAIL or BLOCKED")
		assert.Contains(t, got, "\n"+nobodyAnswers+"\n")
	})
	t.Run("another run is unchanged", func(t *testing.T) {
		got, names := prompt(t, "")
		assert.Contains(t, names, "ask")
		assert.NotContains(t, got, "BLOCKED")
		assert.NotContains(t, got, "Nobody answers")
	})
}

func TestVerdictRecorder_Record_stopping(t *testing.T) {
	t.Parallel()
	t.Run("the report of a BLOCKED verdict survives the run being stopped", func(t *testing.T) {
		t.Parallel()
		files, _ := newRunFixture(t, "http://gpu.example", loopRun)
		run, err := files.ReadRun()
		require.NoError(t, err)
		ctx, stop := context.WithCancel(t.Context())
		client := loopMail(nil)
		var during error
		client.ReportBlockedFunc = func(report context.Context, _, _ string) error {
			stop()
			during = report.Err()
			return nil
		}
		r := &verdictRecorder{files: files, run: run, store: ownStore(stateDir(files)), mail: client, log: slog.New(slog.DiscardHandler)}
		require.NoError(t, r.Record(ctx, "BLOCKED", []byte("Which branch?")))
		require.Len(t, client.ReportBlockedCalls(), 1)
		assert.NoError(t, during, "the report's context outlives the run's")
	})
}

func TestOutliving(t *testing.T) {
	t.Run("stays open until grace after the parent ends", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			parent, stop := context.WithCancel(t.Context())
			ctx, cancel := outliving(parent, time.Second)
			defer cancel()
			time.Sleep(time.Hour)
			require.NoError(t, ctx.Err())
			stop()
			time.Sleep(time.Second - time.Millisecond)
			require.NoError(t, ctx.Err())
			time.Sleep(2 * time.Millisecond)
			synctest.Wait()
			assert.ErrorIs(t, ctx.Err(), context.Canceled)
		})
	})
	t.Run("a parent that had ended gets the grace too", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			parent, stop := context.WithCancel(t.Context())
			stop()
			ctx, cancel := outliving(parent, time.Second)
			defer cancel()
			synctest.Wait()
			require.NoError(t, ctx.Err())
			time.Sleep(2 * time.Second)
			synctest.Wait()
			assert.Error(t, ctx.Err())
		})
	})
}
