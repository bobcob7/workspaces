package cli

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/claude"
	"github.com/bobcob7/workspaces/internal/claudehost"
	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// denied is the input Claude Code gives the hook, with over replacing or, for a
// nil value, removing members.
func denied(t *testing.T, over map[string]any) string {
	t.Helper()
	in := map[string]any{
		"session_id": "s-1", "cwd": "/cfg/workspaces/plan/buff-bear", "hook_event_name": "PermissionDenied",
		"tool_name": "Bash", "tool_use_id": "toolu_1", "reason": "[Irreversible Local Destruction]",
		"tool_input": map[string]any{"command": "git push --force", "description": "push"},
	}
	for k, v := range over {
		if v == nil {
			delete(in, k)
			continue
		}
		in[k] = v
	}
	raw, err := json.Marshal(in)
	require.NoError(t, err)
	return string(raw)
}

// runHook runs the hook on stdin and requires what every run must do: exit 0
// with nothing on stdout or stderr.
func runHook(t *testing.T, e *mockedApp, stdin io.Reader, args ...string) {
	t.Helper()
	runHookCtx(t, t.Context(), e, stdin, args...)
}

// shortContext is a context that ends long before the hook's own limit.
func shortContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	t.Cleanup(cancel)
	return ctx
}

func runHookCtx(t *testing.T, ctx context.Context, e *mockedApp, stdin io.Reader, args ...string) { //nolint:revive // context-as-argument: t comes first in a helper.
	t.Helper()
	e.stdout.Reset()
	e.stderr.Reset()
	e.app.stdin = stdin
	code := e.app.execute(ctx, e.app.newRootCmd(), append([]string{"machine", "hook", "permission-denied"}, args...)) //nolint:contextcheck // execute hands ctx to the command.
	assert.Equal(t, exitOK, code)
	assert.Empty(t, e.stdout.String())
	assert.Empty(t, e.stderr.String())
}

// reports makes e's hook report to the returned slice, answering err.
func reports(e *mockedApp, err error) *[]mailapi.ReportRequest {
	var got []mailapi.ReportRequest
	e.app.dialMail = func(context.Context, bool) (mailClient, error) {
		return &mailClientMock{MailReportFunc: func(_ context.Context, r mailapi.ReportRequest) (mailapi.Sent, error) {
			got = append(got, r)
			return mailapi.Sent{}, err
		}}, nil
	}
	return &got
}

func TestMachineHook_permissionDenied(t *testing.T) {
	t.Run("a denied action makes an item the person can allow", func(t *testing.T) {
		e := newMailApp(t)
		runHook(t, e, strings.NewReader(denied(t, nil)))
		stored := storedAll(t, e)
		require.Len(t, stored, 1)
		assert.Equal(t, mail.Party{Kind: mail.PartyWS, Workspace: "plan"}, stored[0].From)
		assert.Equal(t, "git push --force", stored[0].Body)
		var data mailapi.WSData
		require.NoError(t, json.Unmarshal(stored[0].Data, &data))
		assert.Equal(t, mailapi.ItemBlockedAction, data.Type)
		assert.Equal(t, "Bash", data.Tool)
		assert.Equal(t, "[Irreversible Local Destruction]", data.Reason)
		assert.Equal(t, "s-1", data.Session)
		assert.True(t, data.Allow)
		runHook(t, e, strings.NewReader(denied(t, nil)))
		assert.Len(t, storedAll(t, e), 1, "one tool use is one item")
	})
	t.Run("the report carries what the input says", func(t *testing.T) {
		e := newProgressApp(t)
		got := reports(e, nil)
		runHook(t, e, strings.NewReader(denied(t, map[string]any{"agent_id": "a-9"})))
		require.Len(t, *got, 1)
		assert.Equal(t, mailapi.ReportRequest{
			Caller: mailapi.Caller{Kind: mailapi.KindAgent, Workspace: "plan"}, Type: mailapi.ItemBlockedAction,
			Blocked: &mailapi.Blocked{
				Tool: "Bash", Command: "git push --force", Reason: "[Irreversible Local Destruction]",
				Session: "s-1", ToolUseID: "toolu_1", Subagent: true,
			},
		}, (*got)[0])
	})
	t.Run("a null agent_id is the main session", func(t *testing.T) {
		e := newProgressApp(t)
		got := reports(e, nil)
		runHook(t, e, strings.NewReader(denied(t, map[string]any{"agent_id": jsontext.Value("null")})))
		require.Len(t, *got, 1)
		assert.False(t, (*got)[0].Blocked.Subagent)
	})
	t.Run("a large input that escapes to twice its size still fits the daemon's limit", func(t *testing.T) {
		e := newProgressApp(t)
		got := reports(e, nil)
		input := map[string]any{"content": strings.Repeat(`"\`, 60<<10)}
		runHook(t, e, strings.NewReader(denied(t, map[string]any{"tool_name": "Write", "tool_input": input})))
		require.Len(t, *got, 1)
		raw, err := json.Marshal((*got)[0])
		require.NoError(t, err)
		assert.Less(t, len(raw), 320<<10)
		assert.Greater(t, len((*got)[0].Blocked.Command), 32<<10)
	})
	t.Run("the daemon is called within the hook's own limit", func(t *testing.T) {
		e := newProgressApp(t)
		var left time.Duration
		e.app.dialMail = func(ctx context.Context, _ bool) (mailClient, error) {
			deadline, ok := ctx.Deadline()
			require.True(t, ok)
			left = time.Until(deadline)
			return nil, errTest
		}
		runHook(t, e, strings.NewReader(denied(t, nil)))
		assert.Positive(t, left)
		assert.LessOrEqual(t, left, hookLimit)
	})
	t.Run("another tool's command is its input as JSON", func(t *testing.T) {
		e := newProgressApp(t)
		got := reports(e, nil)
		runHook(t, e, strings.NewReader(denied(t, map[string]any{"tool_name": "Write", "tool_input": map[string]any{"file_path": "/etc/x"}})))
		require.Len(t, *got, 1)
		assert.JSONEq(t, `{"file_path":"/etc/x"}`, (*got)[0].Blocked.Command)
		assert.False(t, (*got)[0].Blocked.Subagent)
	})
	t.Run("the workspace is the one of the input's cwd", func(t *testing.T) {
		e := newProgressApp(t)
		got := reports(e, nil)
		e.store.ContainingFunc = func(dir string) (workspace.Workspace, error) {
			if dir == "/cfg/workspaces/a" {
				return machineTree()[2], nil
			}
			return machineTree()[1], nil
		}
		runHook(t, e, strings.NewReader(denied(t, map[string]any{"cwd": "/cfg/workspaces/a"})))
		require.Len(t, *got, 1)
		assert.Equal(t, "a", (*got)[0].Caller.Workspace)
	})
	t.Run("an argument or a flag it doesn't know changes nothing", func(t *testing.T) {
		e := newProgressApp(t)
		got := reports(e, nil)
		runHook(t, e, strings.NewReader(denied(t, nil)), "extra", "--new-flag")
		assert.Len(t, *got, 1)
	})
	big := strings.Repeat("x", 300<<10)
	for name, in := range map[string]string{
		"300 KiB":                           denied(t, map[string]any{"tool_input": map[string]any{"command": big}}),
		"valid JSON then 300 KiB of spaces": denied(t, nil) + strings.Repeat(" ", 300<<10),
		"not JSON":                          "not json",
		"empty":                             "",
		"a JSON array":                      "[" + denied(t, nil) + "]",
		"null":                              "null",
		"no tool name":                      denied(t, map[string]any{"tool_name": nil}),
		"no tool input":                     denied(t, map[string]any{"tool_input": nil}),
		"a null tool input":                 denied(t, map[string]any{"tool_name": "Write", "tool_input": jsontext.Value("null")}),
		"no command":                        denied(t, map[string]any{"tool_input": map[string]any{}}),
		"a number as command":               denied(t, map[string]any{"tool_input": map[string]any{"command": 7}}),
		"a number as the tool":              denied(t, map[string]any{"tool_name": 7}),
		"invalid UTF-8":                     strings.Replace(denied(t, nil), "git push", "git \xff push", 1),
	} {
		t.Run("reports nothing for "+name, func(t *testing.T) {
			e := newProgressApp(t)
			got := reports(e, nil)
			runHook(t, e, strings.NewReader(in))
			assert.Empty(t, *got)
		})
	}
	t.Run("stdin that never ends stops at the time limit", func(t *testing.T) {
		e := newProgressApp(t)
		got := reports(e, nil)
		r, w := io.Pipe()
		t.Cleanup(func() { _ = w.Close() })
		started := time.Now()
		runHookCtx(t, shortContext(t), e, r)
		assert.Less(t, time.Since(started), 5*time.Second)
		assert.Empty(t, *got)
	})
	t.Run("a daemon that never answers stops at the time limit", func(t *testing.T) {
		e := newProgressApp(t)
		release := make(chan struct{})
		t.Cleanup(func() { close(release) })
		e.app.dialMail = func(context.Context, bool) (mailClient, error) {
			<-release
			return nil, errors.New("late")
		}
		runHookCtx(t, shortContext(t), e, strings.NewReader(denied(t, nil)))
	})
	t.Run("the time limit is below the hook's own", func(t *testing.T) {
		assert.LessOrEqual(t, hookLimit, 8*time.Second)
		assert.Less(t, hookLimit, hookTimeoutSeconds*time.Second)
	})
	t.Run("a refusal is quiet, and goes to the daemon's log when there is one", func(t *testing.T) {
		e := newProgressApp(t)
		e.app.environ = []string{"XDG_RUNTIME_DIR=" + t.TempDir()}
		reports(e, errors.New("too many\nreports"))
		log := e.app.daemonPaths().Log
		runHook(t, e, strings.NewReader(denied(t, nil)))
		assert.NoFileExists(t, log, "the hook makes no log of its own")
		require.NoError(t, os.MkdirAll(filepath.Dir(log), 0o700))
		require.NoError(t, os.WriteFile(log, []byte("before\n"), 0o600))
		runHook(t, e, strings.NewReader(denied(t, nil)))
		raw, err := os.ReadFile(log)
		require.NoError(t, err)
		assert.Equal(t, "before\nws: machine hook permission-denied: too many reports\n", string(raw))
	})
	t.Run("a panic is quiet", func(t *testing.T) {
		e := newProgressApp(t)
		e.app.dialMail = func(context.Context, bool) (mailClient, error) { panic("boom") }
		runHook(t, e, strings.NewReader(denied(t, nil)))
	})
	t.Run("outside every workspace nothing is reported", func(t *testing.T) {
		e := newProgressApp(t)
		e.outside()
		got := reports(e, nil)
		runHook(t, e, strings.NewReader(denied(t, nil)))
		assert.Empty(t, *got)
	})
}

func TestPermissionHooks(t *testing.T) {
	t.Run("one command hook with a 10 s timeout", func(t *testing.T) {
		got, err := claude.MergeSettings(nil, permissionHooks("/usr/local/bin/ws"))
		require.NoError(t, err)
		assert.JSONEq(t, `{"hooks":{"PermissionDenied":[{"hooks":[{"command":"'/usr/local/bin/ws' machine hook permission-denied","timeout":10,"type":"command"}]}]},"worktree":{"bgIsolation":"none"}}`, got)
	})
	t.Run("a path with a space and a quote runs through sh -c", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("needs sh")
		}
		dir := filepath.Join(t.TempDir(), "it's a $(dir)")
		require.NoError(t, os.MkdirAll(dir, 0o700))
		exe := filepath.Join(dir, "ws")
		require.NoError(t, os.WriteFile(exe, []byte("#!/bin/sh\nprintf '%s|' \"$0\" \"$@\"\n"), 0o700))
		out, err := exec.CommandContext(t.Context(), "sh", "-c", hookCommand(exe)).Output()
		require.NoError(t, err)
		assert.Equal(t, exe+"|machine|hook|permission-denied|", string(out))
	})
}

func TestPermissionHooksFor(t *testing.T) {
	t.Run("a workspace on this machine gets the hook, in a headless session's settings too", func(t *testing.T) {
		hooks, err := permissionHooksFor(&workspace.Workspace{ID: "x"})
		require.NoError(t, err)
		require.Contains(t, hooks, "PermissionDenied")
		got, err := json.Marshal(claudehost.Settings{Hooks: hooks})
		require.NoError(t, err)
		assert.Contains(t, string(got), `"hooks":{"PermissionDenied":[`)
	})
	t.Run("one made for another machine gets none, and no error", func(t *testing.T) {
		hooks, err := permissionHooksFor(&workspace.Workspace{ID: "x", Environment: "laptop"})
		require.NoError(t, err)
		assert.Nil(t, hooks)
	})
}

func TestApp_sessionHooks(t *testing.T) {
	t.Run("a workspace on this machine gets the hook", func(t *testing.T) {
		e := newMockedApp()
		hooks := e.app.sessionHooks(&workspace.Workspace{ID: "x"})
		require.Contains(t, hooks, "PermissionDenied")
		exe, err := os.Executable()
		require.NoError(t, err)
		assert.Equal(t, permissionHooks(exe), hooks)
	})
	t.Run("one made for another machine gets none", func(t *testing.T) {
		assert.Nil(t, newMockedApp().app.sessionHooks(&workspace.Workspace{ID: "x", Environment: "laptop"}))
	})
}
