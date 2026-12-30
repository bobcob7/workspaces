package cli

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/bobcob7/workspaces/internal/mailapi"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// The PermissionDenied hook ws adds to a background Claude session
// (notifications design §10). Claude Code reads what a hook prints and how it
// exits, so `ws machine hook permission-denied` prints nothing and exits 0
// whatever happens.

const (
	// hookTimeoutSeconds is how long Claude Code gives the hook.
	hookTimeoutSeconds = 10
	// hookLimit is how long the hook gives itself, which is less.
	hookLimit = 8 * time.Second
	// maxHookInputBytes is the largest input the hook reads.
	maxHookInputBytes = 256 << 10
	// maxHookCommandBytes and maxHookTextBytes are the most of a command, and of
	// the other texts, the hook reports, so that the report fits the daemon's
	// limit however it is escaped. A command cut here is still over what can be
	// allowed (32 KiB).
	maxHookCommandBytes = 40 << 10
	maxHookTextBytes    = 4 << 10
	// maxHookLogBytes is the most of an error the hook writes to the daemon log.
	maxHookLogBytes = 500
)

// permissionHooks is the "hooks" object that has Claude Code run the ws at exe
// for each action it denies.
func permissionHooks(exe string) map[string]any {
	return map[string]any{"PermissionDenied": []any{map[string]any{"hooks": []any{
		map[string]any{"type": "command", "command": hookCommand(exe), "timeout": hookTimeoutSeconds},
	}}}}
}

// hookCommand is the sh command of the hook, with exe quoted whole.
func hookCommand(exe string) string {
	return "'" + strings.ReplaceAll(exe, "'", `'\''`) + "' machine hook permission-denied"
}

// sessionHooks are the hooks of the background Claude session of ws: none for
// a workspace made for another machine, whose person isn't here.
func (a *App) sessionHooks(ws *workspace.Workspace) map[string]any {
	hooks, err := permissionHooksFor(ws)
	if err != nil {
		a.warned = append(a.warned, fmt.Sprintf("blocked actions of this agent won't be reported: %v", err))
	}
	return hooks
}

// permissionHooksFor are the hooks of a Claude session of ws, as sessionHooks
// has them, but returns the error instead of warning, for a caller that may
// not write the App's warnings.
func permissionHooksFor(ws *workspace.Workspace) (map[string]any, error) {
	if ws.Environment != "" {
		//nolint:nilnil // nil hooks are the answer for a workspace made for another machine, not a missing value.
		return nil, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return permissionHooks(exe), nil
}

// newMachineHookCmd is the commands Claude Code runs, not an agent: hidden
// from help and the guides.
func (a *App) newMachineHookCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "hook", Short: "Commands Claude Code runs as hooks", Hidden: true}
	cmd.AddCommand(&cobra.Command{
		Use:   "permission-denied",
		Short: "Report the action Claude Code denied, from its input on stdin",
		// Nothing on the command line may make the hook fail.
		DisableFlagParsing: true,
		Args:               cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			a.runPermissionDenied(cmd.Context())
			return nil
		},
	})
	return cmd
}

// runPermissionDenied reports the denied action on stdin to the person. It
// returns within hookLimit whatever it is waiting for, and says nothing: the
// process ends right after, so what is still running ends with it.
func (a *App) runPermissionDenied(ctx context.Context) {
	a.level.Set(slog.LevelError + 4)
	ctx, cancel := context.WithTimeout(ctx, hookLimit)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		// A panic would print a trace and exit 2.
		defer func() { _ = recover() }()
		a.reportDenied(ctx)
	}()
	select {
	case <-done:
	case <-ctx.Done():
	}
}

// deniedAction is what the hook uses of Claude Code's input.
type deniedAction struct {
	SessionID string         `json:"session_id"`
	Cwd       string         `json:"cwd"`
	ToolName  string         `json:"tool_name"`
	ToolUseID string         `json:"tool_use_id"`
	ToolInput jsontext.Value `json:"tool_input"`
	Reason    string         `json:"reason"`
	// AgentID is there when a subagent ran the tool.
	AgentID jsontext.Value `json:"agent_id"`
}

// readDenied reads the hook's input, and gives the report it is, without a
// caller. Input that is too large, or isn't one, is an error.
func readDenied(r io.Reader) (cwd string, blocked *mailapi.Blocked, err error) {
	raw, err := io.ReadAll(io.LimitReader(r, maxHookInputBytes+1))
	if err != nil {
		return "", nil, fmt.Errorf("reading the input: %w", err)
	}
	if len(raw) > maxHookInputBytes {
		return "", nil, fmt.Errorf("the input is over %d bytes", maxHookInputBytes)
	}
	var in deniedAction
	if err = json.Unmarshal(raw, &in); err != nil {
		// The decoder's error can quote the input, which may hold a secret.
		return "", nil, errors.New("the input isn't the JSON object of a denied action")
	}
	command, err := deniedCommand(in.ToolName, in.ToolInput)
	if err != nil {
		return "", nil, err
	}
	return in.Cwd, &mailapi.Blocked{
		Tool: cutText(in.ToolName, maxHookTextBytes), Command: cutText(command, maxHookCommandBytes),
		Reason: cutText(in.Reason, maxHookTextBytes), Session: cutText(in.SessionID, maxHookTextBytes), ToolUseID: cutText(in.ToolUseID, maxHookTextBytes),
		Subagent: len(in.AgentID) > 0 && in.AgentID.Kind() != 'n',
	}, nil
}

// cutText is s cut to at most limit bytes, on a character boundary.
func cutText(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	return strings.ToValidUTF8(s[:limit], "")
}

// deniedCommand is what was denied: Bash's command, or another tool's input as
// compact JSON.
func deniedCommand(tool string, input jsontext.Value) (string, error) {
	if tool == "" || len(input) == 0 || input.Kind() == 'n' {
		return "", errors.New("the input names no tool and tool input")
	}
	if tool != "Bash" {
		if err := input.Compact(); err != nil {
			return "", errors.New("the tool input isn't JSON")
		}
		return string(input), nil
	}
	var bash struct {
		Command string `json:"command"`
	}
	if err := json.Unmarshal(input, &bash); err != nil || bash.Command == "" {
		return "", errors.New("the Bash input has no command text")
	}
	return bash.Command, nil
}

// reportDenied reads the input and reports it for the workspace it names. It
// doesn't go through withConfig: a hook runs no removal pass and no mail hint.
func (a *App) reportDenied(ctx context.Context) {
	cwd, blocked, readErr := readDenied(a.stdin)
	paths, cfg, err := a.configs.Load("")
	if err != nil {
		return
	}
	a.paths, a.config = paths, cfg
	if readErr != nil {
		a.logDenied(readErr)
		return
	}
	a.workspaces = a.newStores(paths, cfg).workspaces
	if filepath.IsAbs(cwd) {
		a.getwd = func() (string, error) { return cwd, nil }
	}
	if err = a.sendDenied(ctx, blocked); err != nil {
		a.logDenied(err)
	}
}

// sendDenied stores the blocked action for the workspace of the working
// directory.
func (a *App) sendDenied(ctx context.Context, blocked *mailapi.Blocked) error {
	caller, err := a.mailCaller()
	if err != nil {
		return err
	}
	client, err := a.dialMail(ctx, true)
	if err != nil {
		return err
	}
	_, err = client.MailReport(ctx, mailapi.ReportRequest{Caller: caller, Type: mailapi.ItemBlockedAction, Blocked: blocked})
	return err
}

// logDenied adds one line about err to the daemon's log, when there is one:
// the hook has nowhere else to say it.
func (a *App) logDenied(err error) {
	log, openErr := os.OpenFile(a.daemonPaths().Log, os.O_APPEND|os.O_WRONLY, 0)
	if openErr != nil {
		return
	}
	defer func() { _ = log.Close() }()
	line := strings.Join(strings.Fields(err.Error()), " ")
	line = strings.ToValidUTF8(line[:min(len(line), maxHookLogBytes)], "")
	_, _ = fmt.Fprintf(log, "ws: machine hook permission-denied: %s\n", line)
}
