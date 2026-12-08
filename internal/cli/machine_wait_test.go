package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/agent"
	"github.com/bobcob7/workspaces/internal/envproto"
	"github.com/bobcob7/workspaces/internal/lifetime"
	"github.com/bobcob7/workspaces/internal/machine"
	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/runner"
)

// listingOf is a listing of the machineTree workspaces named in states, with
// each one's session in that state. The empty state means no session yet.
func listingOf(states map[string]lifetime.State) []lifetime.Entry {
	var entries []lifetime.Entry
	tree := machineTree()
	for i := range tree {
		state, ok := states[tree[i].ID]
		if !ok {
			continue
		}
		entry := lifetime.Entry{Workspace: tree[i]}
		if state != "" {
			entry.Session = &lifetime.Session{Kind: lifetime.KindAgent, ID: "s-" + tree[i].ID, State: state}
		}
		entries = append(entries, entry)
	}
	return entries
}

// scriptListing makes e's lifetime listing return each of polls in turn,
// then the last one again. The result counts the listings made.
func scriptListing(e *mockedApp, polls ...map[string]lifetime.State) func() int {
	calls := 0
	e.lifetime.ListFunc = func(context.Context) (lifetime.Listing, error) {
		i := min(calls, len(polls)-1)
		calls++
		return lifetime.Listing{Workspaces: listingOf(polls[i])}, nil
	}
	return func() int { return calls }
}

// waitOptions is ws machine wait's options with timeout.
func waitOptions(timeout time.Duration) *machineWaitOptions {
	return &machineWaitOptions{timeout: timeout}
}

// waitJSON is ws machine wait's output, as the tests read it.
type waitJSON struct {
	Children []machineWaitItemJSON `json:"children"`
	Warnings []string              `json:"warnings"`
}

func parseWait(t *testing.T, out string) waitJSON {
	t.Helper()
	var got waitJSON
	require.NoError(t, json.Unmarshal([]byte(out), &got))
	return got
}

// newWaitApp is newMachineApp with JSON output and a 1 ms poll.
func newWaitApp(t *testing.T) *mockedApp {
	t.Helper()
	e := newMachineApp(t)
	e.app.global.json = true
	e.app.machinePoll = time.Millisecond
	return e
}

func writePassResult(t *testing.T, e *mockedApp, child string) {
	t.Helper()
	require.NoError(t, machine.NewStore(e.app.paths.State).WriteResult("boss", child, &machine.Result{Verdict: "PASS", RecordedAt: testNow()}, nil))
}

func writeFailResult(t *testing.T, e *mockedApp, child string) {
	t.Helper()
	require.NoError(t, machine.NewStore(e.app.paths.State).WriteResult("boss", child, &machine.Result{Verdict: "FAIL", RecordedAt: testNow()}, nil))
}

func TestApp_runMachineWait(t *testing.T) {
	t.Run("an idle child with a pass returns after one poll", func(t *testing.T) {
		e := newWaitApp(t)
		writePassResult(t, e, "a")
		polls := scriptListing(e, map[string]lifetime.State{"a": lifetime.StateIdle})
		require.NoError(t, e.app.runMachineWait(t.Context(), []string{"a"}, waitOptions(time.Minute)))
		assert.Equal(t, 1, polls())
		got := parseWait(t, e.stdout.String())
		require.Len(t, got.Children, 1)
		item := got.Children[0]
		assert.Equal(t, "a", item.ID)
		assert.Equal(t, "s-a", *item.Session)
		assert.Nil(t, item.Role)
		assert.Equal(t, "idle", item.Status)
		assert.True(t, item.Finished)
		assert.Equal(t, "pass", item.Outcome)
		assert.Equal(t, "PASS", item.Result.Verdict)
		assert.Nil(t, item.Error)
	})
	t.Run("a child's result data is shown inline", func(t *testing.T) {
		e := newWaitApp(t)
		require.NoError(t, machine.NewStore(e.app.paths.State).WriteResultData("boss", "a",
			&machine.Result{Verdict: "PASS", RecordedAt: testNow()}, nil, []byte(`{"verdict":"PASS"}`)))
		scriptListing(e, map[string]lifetime.State{"a": lifetime.StateIdle})
		require.NoError(t, e.app.runMachineWait(t.Context(), []string{"a"}, waitOptions(time.Minute)))
		item := parseWait(t, e.stdout.String()).Children[0]
		require.NotNil(t, item.Result)
		assert.JSONEq(t, `{"verdict":"PASS"}`, string(item.Result.Data))
		assert.Nil(t, item.Result.DataFile)
	})
	t.Run("an idle child with no result finishes on the second poll as missing", func(t *testing.T) {
		e := newWaitApp(t)
		polls := scriptListing(e, map[string]lifetime.State{"a": lifetime.StateIdle})
		err := e.app.runMachineWait(t.Context(), []string{"a"}, waitOptions(time.Minute))
		requireCode(t, codeChildFailed, err)
		assert.Equal(t, 2, polls())
		item := parseWait(t, e.stdout.String()).Children[0]
		assert.True(t, item.Finished)
		assert.Equal(t, "missing", item.Outcome)
		assert.Nil(t, item.Result)
		require.NotNil(t, item.Error)
		assert.Equal(t, codeChildFailed, item.Error.Code)
		assert.Equal(t, "a finished without recording a verdict", item.Error.Message)
	})
	t.Run("a child with a result waits for its own working child", func(t *testing.T) {
		e := newWaitApp(t)
		writePassResult(t, e, "a")
		polls := scriptListing(e,
			map[string]lifetime.State{"a": lifetime.StateIdle, "a1": lifetime.StateWorking},
			map[string]lifetime.State{"a": lifetime.StateIdle, "a1": lifetime.StateWorking},
			map[string]lifetime.State{"a": lifetime.StateIdle, "a1": lifetime.StateIdle},
		)
		require.NoError(t, e.app.runMachineWait(t.Context(), []string{"a"}, waitOptions(time.Minute)))
		assert.Equal(t, 3, polls())
	})
	t.Run("a working child returns on the third poll once idle with a result", func(t *testing.T) {
		e := newWaitApp(t)
		writePassResult(t, e, "a")
		polls := scriptListing(e,
			map[string]lifetime.State{"a": lifetime.StateWorking},
			map[string]lifetime.State{"a": lifetime.StateWorking},
			map[string]lifetime.State{"a": lifetime.StateIdle},
		)
		require.NoError(t, e.app.runMachineWait(t.Context(), []string{"a"}, waitOptions(time.Minute)))
		assert.Equal(t, 3, polls())
	})
	t.Run("a timeout with a child still working is wait_timeout", func(t *testing.T) {
		e := newWaitApp(t)
		scriptListing(e, map[string]lifetime.State{"a": lifetime.StateWorking})
		err := e.app.runMachineWait(t.Context(), []string{"a"}, waitOptions(20*time.Millisecond))
		requireCode(t, codeWaitTimeout, err)
		item := parseWait(t, e.stdout.String()).Children[0]
		assert.False(t, item.Finished)
		assert.Equal(t, "pending", item.Outcome)
		assert.Equal(t, "working", item.Status)
		require.NotNil(t, item.Error)
		assert.Equal(t, codeWaitTimeout, item.Error.Code)
		assert.Contains(t, item.Error.Message, "a is still working after 20ms; run ws machine wait again to keep waiting")
	})
	t.Run("--any returns when one child finishes, and the other gets no error", func(t *testing.T) {
		e := newWaitApp(t)
		writePassResult(t, e, "b")
		scriptListing(e, map[string]lifetime.State{"a": lifetime.StateWorking, "b": lifetime.StateIdle})
		opts := waitOptions(time.Minute)
		opts.any = true
		require.NoError(t, e.app.runMachineWait(t.Context(), []string{"a", "b"}, opts))
		got := parseWait(t, e.stdout.String())
		require.Len(t, got.Children, 2)
		assert.False(t, got.Children[0].Finished)
		assert.Nil(t, got.Children[0].Error)
		assert.Equal(t, "pass", got.Children[1].Outcome)
		assert.Nil(t, got.Children[1].Error)
	})
	t.Run("--any with neither finished at the timeout is wait_timeout for both", func(t *testing.T) {
		e := newWaitApp(t)
		scriptListing(e, map[string]lifetime.State{"a": lifetime.StateWorking, "b": lifetime.StateWorking})
		opts := waitOptions(20 * time.Millisecond)
		opts.any = true
		requireCode(t, codeWaitTimeout, e.app.runMachineWait(t.Context(), []string{"a", "b"}, opts))
		got := parseWait(t, e.stdout.String())
		for _, item := range got.Children {
			require.NotNil(t, item.Error)
			assert.Equal(t, codeWaitTimeout, item.Error.Code)
		}
	})
	t.Run("a failing child is child_failed, and only it has an error", func(t *testing.T) {
		e := newWaitApp(t)
		writeFailResult(t, e, "a")
		writePassResult(t, e, "b")
		scriptListing(e, map[string]lifetime.State{"a": lifetime.StateIdle, "b": lifetime.StateIdle})
		requireCode(t, codeChildFailed, e.app.runMachineWait(t.Context(), []string{"a", "b"}, waitOptions(time.Minute)))
		got := parseWait(t, e.stdout.String())
		require.Len(t, got.Children, 2)
		require.NotNil(t, got.Children[0].Error)
		assert.Equal(t, "a finished with verdict FAIL", got.Children[0].Error.Message)
		assert.Nil(t, got.Children[1].Error)
	})
	t.Run("a removed child with a kept pass is gone and finished at once", func(t *testing.T) {
		e := newWaitApp(t)
		require.NoError(t, machine.NewStore(e.app.paths.State).WriteResult("boss", "gone", &machine.Result{
			Verdict:    "PASS",
			Ancestors:  []string{"plan", "boss"},
			RecordedAt: testNow(),
		}, nil))
		polls := scriptListing(e, map[string]lifetime.State{})
		require.NoError(t, e.app.runMachineWait(t.Context(), []string{"gone"}, waitOptions(time.Minute)))
		assert.Equal(t, 1, polls())
		item := parseWait(t, e.stdout.String()).Children[0]
		assert.Equal(t, "gone", item.Status)
		assert.Nil(t, item.Session)
		assert.True(t, item.Finished)
		assert.Equal(t, "pass", item.Outcome)
	})
	t.Run("a removed child whose ancestors are another tree is workspace_not_found", func(t *testing.T) {
		e := newWaitApp(t)
		require.NoError(t, machine.NewStore(e.app.paths.State).WriteResult("boss", "gone", &machine.Result{
			Verdict:    "PASS",
			Ancestors:  []string{"other", "boss"},
			RecordedAt: testNow(),
		}, nil))
		scriptListing(e, map[string]lifetime.State{})
		err := e.app.runMachineWait(t.Context(), []string{"gone"}, waitOptions(time.Minute))
		requireCode(t, codeWorkspaceNotFound, err)
		assert.Equal(t, exitNotFound, asCLIError(err).exitCode())
	})
	t.Run("the same workspace named twice waits once", func(t *testing.T) {
		e := newWaitApp(t)
		writePassResult(t, e, "a")
		scriptListing(e, map[string]lifetime.State{"a": lifetime.StateIdle})
		require.NoError(t, e.app.runMachineWait(t.Context(), []string{"a", "a"}, waitOptions(time.Minute)))
		assert.Len(t, parseWait(t, e.stdout.String()).Children, 1)
	})
	t.Run("no workspace, or a timeout that isn't positive, is usage", func(t *testing.T) {
		e := newWaitApp(t)
		requireCode(t, codeUsage, e.app.runMachineWait(t.Context(), nil, waitOptions(time.Minute)))
		requireCode(t, codeUsage, e.app.runMachineWait(t.Context(), []string{"a"}, waitOptions(0)))
	})
	t.Run("outside a workspace", func(t *testing.T) {
		e := newWaitApp(t)
		e.outside()
		requireCode(t, codeOutsideWorkspace, e.app.runMachineWait(t.Context(), []string{"a"}, waitOptions(time.Minute)))
	})
	t.Run("a cancelled context returns an error without output", func(t *testing.T) {
		e := newWaitApp(t)
		scriptListing(e, map[string]lifetime.State{"a": lifetime.StateWorking})
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		err := e.app.runMachineWait(ctx, []string{"a"}, waitOptions(time.Minute))
		require.ErrorIs(t, err, context.Canceled)
		assert.Empty(t, e.stdout.String())
	})
}

func TestApp_waitTargets(t *testing.T) {
	resolve := func(t *testing.T, e *mockedApp, args ...string) ([]waitTarget, error) {
		t.Helper()
		store := machine.NewStore(e.app.paths.State)
		return e.app.waitTargets(args, machineTree(), "plan", "boss", store, nil)
	}
	t.Run("a descendant resolves to its id", func(t *testing.T) {
		e := newWaitApp(t)
		targets, err := resolve(t, e, "a", "a1")
		require.NoError(t, err)
		assert.Equal(t, []waitTarget{{id: "a"}, {id: "a1"}}, targets)
	})
	t.Run("a duplicate is listed once", func(t *testing.T) {
		e := newWaitApp(t)
		targets, err := resolve(t, e, "a", "a")
		require.NoError(t, err)
		assert.Equal(t, []waitTarget{{id: "a"}}, targets)
	})
	t.Run("a workspace that isn't below the caller is not_descendant", func(t *testing.T) {
		e := newWaitApp(t)
		_, err := resolve(t, e, "other")
		requireCode(t, codeNotDescendant, err)
	})
	t.Run("the caller itself is not_descendant", func(t *testing.T) {
		e := newWaitApp(t)
		_, err := resolve(t, e, "plan")
		requireCode(t, codeNotDescendant, err)
	})
	t.Run("an unknown id is workspace_not_found", func(t *testing.T) {
		e := newWaitApp(t)
		_, err := resolve(t, e, "nope")
		requireCode(t, codeWorkspaceNotFound, err)
		assert.Equal(t, exitNotFound, asCLIError(err).exitCode())
	})
}

func TestWaitOutcome(t *testing.T) {
	blocked := &lifetime.Blocked{Reason: lifetime.BlockedSignedOut, Detail: "login required"}
	t.Run("pending until finished", func(t *testing.T) {
		assert.Equal(t, "pending", waitOutcome(&childState{}))
	})
	t.Run("a finished child's result outcome", func(t *testing.T) {
		s := childState{finished: true, record: machine.Record{Result: &machine.Result{Verdict: "PASS"}}}
		assert.Equal(t, "pass", waitOutcome(&s))
	})
	t.Run("finished with no result and blocked is the blocked reason", func(t *testing.T) {
		assert.Equal(t, "signed_out", waitOutcome(&childState{finished: true, blocked: blocked}))
	})
	t.Run("finished with no result and interrupted is interrupted", func(t *testing.T) {
		interrupted := &lifetime.Blocked{Reason: lifetime.BlockedInterrupted, Detail: "the ws daemon restarted during turn 1; the message was not resent"}
		s := childState{finished: true, blocked: interrupted}
		assert.Equal(t, "interrupted", waitOutcome(&s))
		err := childFinishedError("a", &machine.Record{}, interrupted)
		require.ErrorContains(t, err, "interrupted: the ws daemon restarted during turn 1")
	})
	t.Run("finished with no result and not blocked is missing", func(t *testing.T) {
		assert.Equal(t, "missing", waitOutcome(&childState{finished: true}))
	})
	t.Run("a resumed interrupted child reports the verdict its resumed run recorded", func(t *testing.T) {
		interrupted := &lifetime.Blocked{Reason: lifetime.BlockedInterrupted, Detail: "the ws daemon restarted during turn 1; the message was not resent"}
		for verdict, want := range map[string]string{"PASS": "pass", "FAIL": "fail"} {
			rec := machine.Record{Result: &machine.Result{Verdict: verdict}}
			assert.Equal(t, want, waitOutcome(&childState{finished: true, record: rec, blocked: interrupted}), verdict)
		}
		rec := machine.Record{Result: &machine.Result{Verdict: "PASS"}}
		require.NoError(t, childFinishedError("a", &rec, nil))
		require.NoError(t, childFinishedError("a", &rec, interrupted))
	})
	t.Run("an explicitly stopped child with no verdict is missing, not interrupted", func(t *testing.T) {
		s := childState{finished: true, status: string(lifetime.StateStopped)}
		assert.Equal(t, "missing", waitOutcome(&s))
		requireCode(t, codeChildFailed, childFinishedError("a", &machine.Record{}, nil))
	})
}

func TestChildFinishedError_blocked(t *testing.T) {
	t.Run("a blocked child with no verdict names its block", func(t *testing.T) {
		blocked := &lifetime.Blocked{Reason: lifetime.BlockedApproval, Detail: "permission prompt"}
		err := childFinishedError("a", &machine.Record{}, blocked)
		requireCode(t, codeChildFailed, err)
		assert.EqualError(t, err, "a is blocked (approval: permission prompt) and recorded no verdict")
	})
}

func TestPollChild(t *testing.T) {
	ws := machineTree()
	entry := func(id string, state lifetime.State) lifetime.Entry {
		for i := range ws {
			if ws[i].ID == id {
				return lifetime.Entry{Workspace: ws[i], Session: &lifetime.Session{Kind: lifetime.KindAgent, ID: "s-" + id, State: state}}
			}
		}
		panic("no workspace " + id)
	}
	passed := machine.Record{Result: &machine.Result{Verdict: "PASS"}}
	t.Run("a live agent's runner and model come from its session", func(t *testing.T) {
		target := waitTarget{id: "a"}
		entries := []lifetime.Entry{{Workspace: ws[2], Session: &lifetime.Session{Kind: lifetime.KindAgent, ID: "s-a", State: lifetime.StateIdle, Runner: lifetime.RunnerClaude, Model: "claude-sonnet-5-5"}}}
		got := pollChild(&target, entries, passed)
		assert.Equal(t, lifetime.RunnerClaude, got.runner)
		assert.Equal(t, "claude-sonnet-5-5", got.model)
	})
	t.Run("a claude-headless child's permission policy comes from its session", func(t *testing.T) {
		target := waitTarget{id: "a"}
		entries := []lifetime.Entry{{Workspace: ws[2], Session: &lifetime.Session{Kind: lifetime.KindAgent, ID: "rn-1", State: lifetime.StateIdle, Runner: lifetime.RunnerClaudeHeadless, PermissionPolicy: "strict"}}}
		got := pollChild(&target, entries, passed)
		assert.Equal(t, "strict", got.permissionPolicy)
		raw, err := json.Marshal(machineWaitItemJSON{PermissionPolicy: got.permissionPolicy})
		require.NoError(t, err)
		assert.Contains(t, string(raw), `"permission_policy":"strict"`)
		raw, err = json.Marshal(machineWaitItemJSON{})
		require.NoError(t, err)
		assert.NotContains(t, string(raw), "permission_policy", "other children's JSON is unchanged")
	})
	t.Run("a child with no session is starting", func(t *testing.T) {
		target := waitTarget{id: "a"}
		got := pollChild(&target, []lifetime.Entry{{Workspace: ws[2]}}, passed)
		assert.Equal(t, "starting", got.status)
		assert.False(t, got.finished)
	})
	t.Run("an idle child with a result is finished", func(t *testing.T) {
		target := waitTarget{id: "a"}
		got := pollChild(&target, []lifetime.Entry{entry("a", lifetime.StateIdle)}, passed)
		assert.Equal(t, "idle", got.status)
		assert.Equal(t, "s-a", got.session)
		assert.True(t, got.quiet)
		assert.True(t, got.finished)
	})
	t.Run("an idle child with no result waits for the next poll", func(t *testing.T) {
		target := waitTarget{id: "a"}
		entries := []lifetime.Entry{entry("a", lifetime.StateIdle)}
		first := pollChild(&target, entries, machine.Record{})
		assert.False(t, first.finished)
		assert.True(t, target.quiet)
		assert.True(t, pollChild(&target, entries, machine.Record{}).finished)
	})
	t.Run("a working descendant keeps its parent unfinished", func(t *testing.T) {
		target := waitTarget{id: "a"}
		entries := []lifetime.Entry{entry("a", lifetime.StateIdle), entry("a1", lifetime.StateWorking)}
		got := pollChild(&target, entries, passed)
		assert.False(t, got.quiet)
		assert.False(t, got.finished)
	})
	t.Run("a working child is not quiet", func(t *testing.T) {
		target := waitTarget{id: "a"}
		got := pollChild(&target, []lifetime.Entry{entry("a", lifetime.StateWorking)}, passed)
		assert.False(t, got.quiet)
		assert.False(t, target.quiet)
	})
	t.Run("a blocked child carries its block", func(t *testing.T) {
		target := waitTarget{id: "a"}
		entries := []lifetime.Entry{{Workspace: ws[2], Session: &lifetime.Session{Kind: lifetime.KindAgent, ID: "s-a", State: lifetime.StateIdle, Blocked: &lifetime.Blocked{Reason: lifetime.BlockedInput, Detail: "input needed"}}}}
		got := pollChild(&target, entries, machine.Record{})
		assert.Equal(t, &lifetime.Blocked{Reason: lifetime.BlockedInput, Detail: "input needed"}, got.blocked)
	})
	t.Run("a removed child is gone and finished", func(t *testing.T) {
		target := waitTarget{id: "a", gone: true}
		got := pollChild(&target, nil, machine.Record{})
		assert.Equal(t, "gone", got.status)
		assert.True(t, got.finished)
	})
	t.Run("a child missing from the listing is gone", func(t *testing.T) {
		target := waitTarget{id: "a"}
		got := pollChild(&target, nil, machine.Record{})
		assert.Equal(t, "gone", got.status)
		assert.True(t, got.finished)
	})
}

func TestApp_runMachineWait_claudeHeadless(t *testing.T) {
	e := newWaitApp(t)
	writePassResult(t, e, "a")
	entry := []lifetime.Entry{{Workspace: machineTree()[2], Session: &lifetime.Session{
		Kind: lifetime.KindAgent, ID: "rn-3f2a9c1e", State: lifetime.StateIdle, Runner: lifetime.RunnerClaudeHeadless, Model: "haiku",
		Headless: &lifetime.HeadlessInfo{
			ClaudeVersion: "2.1.337", Model: "haiku", ConfigDir: "/cfg/shared", Turns: 2, CostUSD: 0.5,
			Usage: agent.Usage{Requests: 2, PromptTokens: 40, CompletionTokens: 8},
		},
	}}}
	e.lifetime.ListFunc = func(context.Context) (lifetime.Listing, error) { return lifetime.Listing{Workspaces: entry}, nil }
	require.NoError(t, e.app.runMachineWait(t.Context(), []string{"a"}, waitOptions(time.Minute)))
	item := parseWait(t, e.stdout.String()).Children[0]
	assert.Equal(t, "claude-headless", *item.Runner)
	assert.Nil(t, item.WSRunner)
	require.NotNil(t, item.ClaudeHeadless)
	assert.Equal(t, "2.1.337", *item.ClaudeHeadless.ClaudeVersion)
	require.NotNil(t, item.ClaudeHeadless.ConfigDir)
	assert.Equal(t, "/cfg/shared", *item.ClaudeHeadless.ConfigDir)
	assert.Equal(t, 2, item.ClaudeHeadless.Turns)
	assert.Equal(t, agent.Usage{Requests: 2, PromptTokens: 40, CompletionTokens: 8}, item.ClaudeHeadless.Usage)
	assert.InDelta(t, 0.5, item.ClaudeHeadless.CostUSD, 1e-9)
}

func TestApp_runMachineWait_wsRunner(t *testing.T) {
	t.Run("a listed ws child reports its session's runner details", func(t *testing.T) {
		e := newWaitApp(t)
		writePassResult(t, e, "a")
		exit := "done"
		entry := []lifetime.Entry{{Workspace: machineTree()[2], Session: &lifetime.Session{
			Kind: lifetime.KindAgent, ID: "rn-3f2a9c1e", State: lifetime.StateIdle, Runner: lifetime.RunnerWS, Model: "qwen3.5:9b",
			WSRunner: &lifetime.RunnerInfo{Alias: "qwen9b", Endpoint: "fake-b", Step: 31, Usage: agent.Usage{Requests: 33}, Exit: &exit, EndpointChanges: 1},
		}}}
		e.lifetime.ListFunc = func(context.Context) (lifetime.Listing, error) { return lifetime.Listing{Workspaces: entry}, nil }
		require.NoError(t, e.app.runMachineWait(t.Context(), []string{"a"}, waitOptions(time.Minute)))
		item := parseWait(t, e.stdout.String()).Children[0]
		assert.Equal(t, "ws", *item.Runner)
		assert.Equal(t, "qwen3.5:9b", *item.Model)
		require.NotNil(t, item.WSRunner)
		assert.Equal(t, "qwen9b", item.WSRunner.ModelAlias)
		assert.Equal(t, "fake-b", item.WSRunner.Endpoint)
		assert.Equal(t, 31, item.WSRunner.Steps)
		assert.Equal(t, "done", *item.WSRunner.Exit)
		assert.Equal(t, 1, item.WSRunner.EndpointChanges)
		assert.Nil(t, item.WSRunner.UsageFile)
	})
	t.Run("a removed ws child is read from its usage.json", func(t *testing.T) {
		e := newWaitApp(t)
		require.NoError(t, machine.NewStore(e.app.paths.State).WriteResult("boss", "gone", &machine.Result{
			Verdict:    "PASS",
			Ancestors:  []string{"plan", "boss"},
			RecordedAt: testNow(),
		}, nil))
		dir := machine.NewStore(e.app.paths.State).Dir("boss", "gone")
		usage := `{"version":1,"runner":"ws","model":"qwen/qwen3.5-9b","model_alias":"qwen9b","endpoint":"fake-b","exit":"done","steps":31,"restarts":0,` +
			`"usage":{"requests":33,"prompt_tokens":5,"completion_tokens":6},"endpoints":[{"endpoint":"fake"},{"endpoint":"fake-b"}],"wall_seconds":1104}`
		require.NoError(t, os.MkdirAll(dir, 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(dir, runner.UsageName), []byte(usage), 0o600))
		scriptListing(e, map[string]lifetime.State{})
		require.NoError(t, e.app.runMachineWait(t.Context(), []string{"gone"}, waitOptions(time.Minute)))
		item := parseWait(t, e.stdout.String()).Children[0]
		assert.Equal(t, "gone", item.Status)
		assert.Equal(t, "ws", *item.Runner)
		assert.Equal(t, "qwen/qwen3.5-9b", *item.Model)
		require.NotNil(t, item.WSRunner)
		assert.Equal(t, "qwen9b", item.WSRunner.ModelAlias)
		assert.Equal(t, 31, item.WSRunner.Steps)
		assert.Equal(t, 1104, *item.WSRunner.WallSeconds)
		assert.Equal(t, filepath.Join(dir, runner.UsageName), *item.WSRunner.UsageFile)
		assert.Equal(t, 1, item.WSRunner.EndpointChanges)
	})
	t.Run("a removed child without usage.json has no runner details", func(t *testing.T) {
		e := newWaitApp(t)
		writePassResult(t, e, "a")
		scriptListing(e, map[string]lifetime.State{})
		require.NoError(t, e.app.runMachineWait(t.Context(), []string{"a"}, waitOptions(time.Minute)))
		item := parseWait(t, e.stdout.String()).Children[0]
		assert.Nil(t, item.Runner)
		assert.Nil(t, item.WSRunner)
	})
}

func TestApp_runMachineWaitProgress(t *testing.T) {
	t.Run("an item carries the child's progress and its rollup with descendants", func(t *testing.T) {
		e := newWaitApp(t)
		store := machine.NewStore(e.app.paths.State)
		require.NoError(t, store.WriteProgress("boss", "a", &machine.Progress{Name: "impl", Total: 3, Done: 1}))
		require.NoError(t, store.WriteProgress("boss", "a1", &machine.Progress{Total: 2, Done: 2}))
		writePassResult(t, e, "a")
		scriptListing(e, map[string]lifetime.State{"a": lifetime.StateIdle, "a1": lifetime.StateIdle})
		require.NoError(t, e.app.runMachineWait(t.Context(), []string{"a"}, waitOptions(time.Minute)))
		item := parseWait(t, e.stdout.String()).Children[0]
		require.NotNil(t, item.Progress)
		assert.Equal(t, "impl", *item.Progress.Name)
		require.NotNil(t, item.Rollup)
		assert.Equal(t, 5, item.Rollup.Total)
		assert.Equal(t, 3, item.Rollup.Done)
	})
	t.Run("an unreadable progress file is a warning, with both fields null", func(t *testing.T) {
		e := newWaitApp(t)
		store := machine.NewStore(e.app.paths.State)
		require.NoError(t, store.WriteProgress("boss", "a", &machine.Progress{Total: 1}))
		path := filepath.Join(store.Dir("boss", "a"), "progress.toml")
		require.NoError(t, os.WriteFile(path, []byte("version = 1\ntotal = -3\n"), 0o600))
		writePassResult(t, e, "a")
		scriptListing(e, map[string]lifetime.State{"a": lifetime.StateIdle})
		require.NoError(t, e.app.runMachineWait(t.Context(), []string{"a"}, waitOptions(time.Minute)))
		got := parseWait(t, e.stdout.String())
		assert.Nil(t, got.Children[0].Progress)
		assert.Nil(t, got.Children[0].Rollup)
		require.Len(t, got.Warnings, 1)
		assert.Contains(t, got.Warnings[0], "couldn't read a's progress")
	})
	t.Run("a child that never reported has a null progress and a one-step rollup", func(t *testing.T) {
		e := newWaitApp(t)
		writePassResult(t, e, "a")
		scriptListing(e, map[string]lifetime.State{"a": lifetime.StateIdle})
		require.NoError(t, e.app.runMachineWait(t.Context(), []string{"a"}, waitOptions(time.Minute)))
		item := parseWait(t, e.stdout.String()).Children[0]
		assert.Nil(t, item.Progress)
		require.NotNil(t, item.Rollup)
		assert.Equal(t, 1, item.Rollup.Total)
		assert.Equal(t, 1, item.Rollup.Done)
	})
}

// relistingHost answers the first children listing with child, and each later
// one with later.
func relistingHost(t *testing.T, child *envproto.ScopeChild, later func() envproto.Reply) *childHost {
	t.Helper()
	listings := 0
	host := &childHost{}
	host.answer = func(op string, raw json.RawMessage) envproto.Reply {
		switch op {
		case "children":
			listings++
			if listings == 1 {
				return scopeOK(t, envproto.ScopeChildrenResult{Children: []envproto.ScopeChild{*child}})
			}
			return later()
		case "child":
			var args envproto.ScopeChildArgs
			require.NoError(t, json.Unmarshal(raw, &args))
			return helperAnswer(t, remoteHelperRecord(t))(args.Op, args)
		}
		return envproto.Reply{Error: &envproto.ReplyError{Code: "usage", Message: "unexpected " + op}}
	}
	return host
}

// countScopeOp is how many of calls were scope operation op.
func countScopeOp(calls []scopeCall, op string) int {
	n := 0
	for _, c := range calls {
		if c.op == op {
			n++
		}
	}
	return n
}

func TestApp_printSource(t *testing.T) {
	t.Run("the timer path prints the rollup from a second listing of the remote children", func(t *testing.T) {
		e := newWaitApp(t)
		writeCallerScope(t, e.app.paths.State, linuxRef)
		scriptListing(e, map[string]lifetime.State{"a": lifetime.StateWorking})
		first := remoteHelperChild(t)
		first.Parent = "a"
		first.Rollup = &envproto.ScopeRollup{Total: 2, Done: 1}
		second := first
		second.Rollup = &envproto.ScopeRollup{Total: 4, Done: 3}
		serveDaemonWith(t, e.app, relistingHost(t, &first, func() envproto.Reply {
			return scopeOK(t, envproto.ScopeChildrenResult{Children: []envproto.ScopeChild{second}})
		}))
		err := e.app.runMachineWait(t.Context(), []string{"a"}, waitOptions(20*time.Millisecond))
		requireCode(t, codeWaitTimeout, err)
		got := parseWait(t, e.stdout.String())
		require.Len(t, got.Children, 1)
		require.NotNil(t, got.Children[0].Rollup)
		assert.Equal(t, 4, got.Children[0].Rollup.Total)
		assert.Equal(t, 3, got.Children[0].Rollup.Done)
	})
	t.Run("a refresh that only fails keeps the first list and warns", func(t *testing.T) {
		e := newWaitApp(t)
		writeCallerScope(t, e.app.paths.State, linuxRef)
		writePassResult(t, e, "a")
		scriptListing(e, map[string]lifetime.State{"a": lifetime.StateIdle})
		first := remoteHelperChild(t)
		first.Parent = "a"
		first.Rollup = &envproto.ScopeRollup{Total: 2, Done: 1}
		offline := envproto.Reply{Error: &envproto.ReplyError{Code: string(codeEnvironmentOffline), Message: "linux is offline"}}
		serveDaemonWith(t, e.app, relistingHost(t, &first, func() envproto.Reply { return offline }))
		require.NoError(t, e.app.runMachineWait(t.Context(), []string{"a"}, waitOptions(time.Minute)))
		got := parseWait(t, e.stdout.String())
		require.Len(t, got.Children, 1)
		require.NotNil(t, got.Children[0].Rollup)
		assert.Equal(t, 3, got.Children[0].Rollup.Total)
		assert.Equal(t, 2, got.Children[0].Rollup.Done)
		assert.NotEmpty(t, got.Warnings)
	})
	t.Run("a caller that can't be read keeps the first list and warns", func(t *testing.T) {
		e := newWaitApp(t)
		e.outside()
		first := []remoteChild{{id: "helper"}}
		src := e.app.printSource(t.Context(), progressSource{}, first)
		assert.Equal(t, first, src.remote)
		assert.NotEmpty(t, e.app.warned)
	})
	t.Run("an empty first list asks nothing more", func(t *testing.T) {
		e := newWaitApp(t)
		writeCallerScope(t, e.app.paths.State, linuxRef)
		writePassResult(t, e, "a")
		scriptListing(e, map[string]lifetime.State{"a": lifetime.StateIdle})
		host := serveChildHost(t, e, nil, nil)
		require.NoError(t, e.app.runMachineWait(t.Context(), []string{"a"}, waitOptions(time.Minute)))
		assert.Equal(t, 1, countScopeOp(host.Calls(), "children"))
	})
}

// retainedListingHost answers the first children listing with a retained child
// done under parent a, and each later one with later.
func retainedListingHost(t *testing.T, done int, later func() envproto.Reply) *childHost {
	t.Helper()
	listings := 0
	return &childHost{answer: func(op string, _ json.RawMessage) envproto.Reply {
		if op != "children" {
			return envproto.Reply{Error: &envproto.ReplyError{Code: "usage", Message: "unexpected " + op}}
		}
		listings++
		if listings > 1 {
			return later()
		}
		return scopeOK(t, envproto.ScopeChildrenResult{Retained: []envproto.ScopeRetained{
			{Environment: linuxRef.Name, Workspace: "gone", Parent: "a", Done: done},
		}})
	}}
}

func TestApp_runMachineWait_retainedRemote(t *testing.T) {
	prepare := func(t *testing.T) *mockedApp {
		t.Helper()
		e := newWaitApp(t)
		writeCallerScope(t, e.app.paths.State, linuxRef)
		require.NoError(t, machine.NewStore(e.app.paths.State).WriteProgress("boss", "a", &machine.Progress{Total: 2, Done: 1}))
		writePassResult(t, e, "a")
		scriptListing(e, map[string]lifetime.State{"a": lifetime.StateIdle})
		return e
	}
	t.Run("the first listing's removed remote children count in the item's rollup", func(t *testing.T) {
		e := prepare(t)
		offline := envproto.Reply{Error: &envproto.ReplyError{Code: string(codeEnvironmentOffline), Message: "linux is offline"}}
		serveDaemonWith(t, e.app, retainedListingHost(t, 2, func() envproto.Reply { return offline }))
		require.NoError(t, e.app.runMachineWait(t.Context(), []string{"a"}, waitOptions(time.Minute)))
		item := parseWait(t, e.stdout.String()).Children[0]
		require.NotNil(t, item.Rollup)
		assert.Equal(t, 4, item.Rollup.Total)
		assert.Equal(t, 3, item.Rollup.Done)
		assert.Equal(t, 2, item.Rollup.Retained)
	})
	t.Run("the refreshed listing's removed remote children count in the item's rollup", func(t *testing.T) {
		e := prepare(t)
		refreshed := scopeOK(t, envproto.ScopeChildrenResult{Retained: []envproto.ScopeRetained{
			{Environment: linuxRef.Name, Workspace: "gone", Parent: "a", Done: 5},
		}})
		serveDaemonWith(t, e.app, retainedListingHost(t, 2, func() envproto.Reply { return refreshed }))
		require.NoError(t, e.app.runMachineWait(t.Context(), []string{"a"}, waitOptions(time.Minute)))
		item := parseWait(t, e.stdout.String()).Children[0]
		require.NotNil(t, item.Rollup)
		assert.Equal(t, 7, item.Rollup.Total)
		assert.Equal(t, 6, item.Rollup.Done)
		assert.Equal(t, 5, item.Rollup.Retained)
	})
}

// withMailbox gives e's app a real mailbox under its state dir.
func withMailbox(e *mockedApp) {
	e.app.mail = mail.NewFileStore(e.app.paths.State, nil)
}

// ask seeds an open message of kind from workspace from to plan, the caller.
func ask(t *testing.T, e *mockedApp, from string, kind mail.Kind, subject string, options ...string) mail.Message {
	t.Helper()
	return seed(t, e, &mail.Message{Kind: kind, From: agentParty(from), To: agentParty("plan"), Subject: subject, Body: "SECRET-BODY", Options: options})
}

// waitItems is the children of ws machine wait's output, as plain maps.
func waitItems(t *testing.T, out string) []map[string]any {
	t.Helper()
	var got struct {
		Children []map[string]any `json:"children"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &got))
	return got.Children
}

func TestApp_runMachineWaitQuestions(t *testing.T) {
	working := map[string]lifetime.State{"a": lifetime.StateWorking, "b": lifetime.StateWorking, "a1": lifetime.StateWorking}
	t.Run("an open question from a child returns the wait as input, the others stay pending", func(t *testing.T) {
		e := newWaitApp(t)
		withMailbox(e)
		q := ask(t, e, "a", mail.KindQuestion, "Which endpoint?", "v1", "v2")
		polls := scriptListing(e, working)
		err := e.app.runMachineWait(t.Context(), []string{"a", "b"}, waitOptions(time.Minute))
		requireCode(t, codeChildInput, err)
		assert.Equal(t, 1, polls())
		items := waitItems(t, e.stdout.String())
		require.Len(t, items, 2)
		a, b := items[0], items[1]
		assert.Equal(t, "input", a["outcome"])
		assert.Equal(t, map[string]any{"reason": "input", "detail": "question " + q.ID + ": Which endpoint?"}, a["blocked"])
		assert.Equal(t, "child_input", asMap(t, a["error"])["code"])
		msgs := asList(t, a["messages"])
		require.Len(t, msgs, 1)
		m := asMap(t, msgs[0])
		assert.Equal(t, q.ID, m["id"])
		assert.Equal(t, "question", m["kind"])
		assert.Equal(t, "a", m["from"])
		assert.Equal(t, "Which endpoint?", m["subject"])
		assert.Equal(t, []any{"v1", "v2"}, m["options"])
		assert.NotContains(t, m, "body", "a message carries its subject and options only")
		assert.NotContains(t, e.stdout.String(), "SECRET-BODY")
		assert.Equal(t, "pending", b["outcome"])
		assert.Equal(t, "working", b["status"])
		assert.Nil(t, b["error"], "an item that waits on is not a timeout")
		assert.NotContains(t, b, "messages")
	})
	t.Run("a question from a descendant of a target counts for the target", func(t *testing.T) {
		e := newWaitApp(t)
		withMailbox(e)
		ask(t, e, "a1", mail.KindQuestion, "Deep?")
		scriptListing(e, working)
		requireCode(t, codeChildInput, e.app.runMachineWait(t.Context(), []string{"a"}, waitOptions(time.Minute)))
		items := waitItems(t, e.stdout.String())
		assert.Equal(t, "input", items[0]["outcome"])
		assert.Equal(t, "a1", asMap(t, asList(t, items[0]["messages"])[0])["from"])
	})
	t.Run("an approval request is outcome approval", func(t *testing.T) {
		e := newWaitApp(t)
		withMailbox(e)
		r := ask(t, e, "a", mail.KindApprovalRequest, "Run rm?")
		scriptListing(e, working)
		requireCode(t, codeChildInput, e.app.runMachineWait(t.Context(), []string{"a"}, waitOptions(time.Minute)))
		a := waitItems(t, e.stdout.String())[0]
		assert.Equal(t, "approval", a["outcome"])
		assert.Equal(t, map[string]any{"reason": "approval", "detail": "approval_request " + r.ID + ": Run rm?"}, a["blocked"])
	})
	t.Run("the detail is the first 80 characters of the body when there is no subject", func(t *testing.T) {
		e := newWaitApp(t)
		withMailbox(e)
		seed(t, e, &mail.Message{Kind: mail.KindQuestion, From: agentParty("a"), To: agentParty("plan"), Body: strings.Repeat("x", 81)})
		scriptListing(e, working)
		requireCode(t, codeChildInput, e.app.runMachineWait(t.Context(), []string{"a"}, waitOptions(time.Minute)))
		detail := asString(t, asMap(t, waitItems(t, e.stdout.String())[0]["blocked"])["detail"])
		assert.True(t, strings.HasSuffix(detail, ": "+strings.Repeat("x", 80)), detail)
	})
	t.Run("--ignore-questions keeps waiting as before", func(t *testing.T) {
		e := newWaitApp(t)
		withMailbox(e)
		ask(t, e, "a", mail.KindQuestion, "Which endpoint?")
		scriptListing(e, working)
		opts := waitOptions(20 * time.Millisecond)
		opts.ignoreQuestions = true
		requireCode(t, codeWaitTimeout, e.app.runMachineWait(t.Context(), []string{"a"}, opts))
		a := waitItems(t, e.stdout.String())[0]
		assert.Equal(t, "pending", a["outcome"])
		assert.NotContains(t, a, "messages")
	})
	t.Run("a recorded verdict wins over an open question", func(t *testing.T) {
		e := newWaitApp(t)
		withMailbox(e)
		ask(t, e, "a", mail.KindQuestion, "Which endpoint?")
		writePassResult(t, e, "a")
		scriptListing(e, map[string]lifetime.State{"a": lifetime.StateIdle})
		require.NoError(t, e.app.runMachineWait(t.Context(), []string{"a"}, waitOptions(time.Minute)))
		a := waitItems(t, e.stdout.String())[0]
		assert.Equal(t, "pass", a["outcome"])
		assert.Nil(t, a["error"])
	})
	t.Run("a recorded verdict wins even while a descendant still works", func(t *testing.T) {
		e := newWaitApp(t)
		withMailbox(e)
		ask(t, e, "a", mail.KindQuestion, "Which endpoint?")
		writePassResult(t, e, "a")
		scriptListing(e, map[string]lifetime.State{"a": lifetime.StateIdle, "a1": lifetime.StateWorking})
		requireCode(t, codeWaitTimeout, e.app.runMachineWait(t.Context(), []string{"a"}, waitOptions(20*time.Millisecond)))
		a := waitItems(t, e.stdout.String())[0]
		assert.Equal(t, "pending", a["outcome"])
		assert.NotContains(t, a, "messages")
	})
	t.Run("questions that are answered, expired, to another, or from outside the target don't count", func(t *testing.T) {
		e := newWaitApp(t)
		withMailbox(e)
		answered := ask(t, e, "a", mail.KindQuestion, "answered")
		seed(t, e, &mail.Message{Kind: mail.KindAnswer, ReplyTo: answered.ID, From: agentParty("plan"), To: agentParty("a"), Body: "yes"})
		past := testNow().Add(-time.Hour)
		seed(t, e, &mail.Message{Kind: mail.KindQuestion, From: agentParty("a"), To: agentParty("plan"), Subject: "expired", ExpiresAt: &past})
		seed(t, e, &mail.Message{Kind: mail.KindQuestion, From: agentParty("a"), To: agentParty("boss"), Subject: "to boss"})
		seed(t, e, &mail.Message{Kind: mail.KindNote, From: agentParty("a"), To: agentParty("plan"), Subject: "just a note"})
		ask(t, e, "b", mail.KindQuestion, "from b")
		scriptListing(e, working)
		requireCode(t, codeWaitTimeout, e.app.runMachineWait(t.Context(), []string{"a"}, waitOptions(20*time.Millisecond)))
		assert.Equal(t, "pending", waitItems(t, e.stdout.String())[0]["outcome"])
	})
}
