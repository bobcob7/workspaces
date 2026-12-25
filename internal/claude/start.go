package claude

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"

	"github.com/bobcob7/workspaces/internal/procgroup"
)

// noWorktreeSettings makes a background session edit the workspace's repos
// in place instead of trying to create a worktree of its own (ADR 0015).
const noWorktreeSettings = `{"worktree":{"bgIsolation":"none"}}`

// backgroundedPrefix starts the line `claude --bg` prints first:
// "backgrounded · <id> · <name>", with U+00B7 middle dots (ADR 0024).
const backgroundedPrefix = "backgrounded · "

// idleMarker follows the name on the backgrounded line of a session started
// without a prompt: "(idle — send a prompt to start)" (ADR 0025).
const idleMarker = "(idle"

// StartOptions is a background session to start.
type StartOptions struct {
	// Dir is the session's working directory.
	Dir string
	// Name, if set, is the session's name in `claude agents`.
	Name string
	// Args go to claude unchanged after ws's own options: the prompt, and
	// options such as --model.
	Args []string
	// ConfigDir, if set, is the overlay config directory the session runs
	// under (ADR 0085); empty means the base config.
	ConfigDir string
	// Env are extra KEY=value entries for claude's environment; a later
	// entry wins.
	Env []string
	// DisallowedTools are tools claude must not offer the session, passed as
	// --disallowedTools before Args; nil passes no such flag.
	DisallowedTools []string
	// Instructions, if set, is text appended to Claude Code's system prompt,
	// before the text of any --append-system-prompt or
	// --append-system-prompt-file in Args (a relative file is read from Dir).
	// Without it, those options reach claude as Args has them.
	Instructions string
	// InstructionsFile is where Start writes Instructions and the caller's
	// own appended text, when Args have any, for claude to read. It must be
	// absolute and last as long as the session, which respawns with it.
	InstructionsFile string
	// Hooks, if set, is the "hooks" object merged into --settings: each
	// event's entries are added after the caller's own.
	Hooks map[string]any
}

// PeerTools are Claude Code's own cross-session tools (ADR 0096 decision 5).
// A --bg child that isn't kept from them could message another session
// outside ws's mailbox and its tree rules, so ws disallows them unless the
// child's role opts in.
func PeerTools() []string { return []string{"SendMessage", "ListAgents"} }

// QuestionTools are the tools that ask the user in Claude's own dialog, which
// can't be answered from the apps (ADR 0103).
func QuestionTools() []string { return []string{"AskUserQuestion"} }

// Started is a background session Start started.
type Started struct {
	// ID is the session's short id.
	ID string
	// Idle means Claude Code reported the session as waiting for a prompt:
	// it was started without one (ADR 0025). False when that isn't known.
	Idle bool
	// SessionID is the conversation's uuid, as the listing gives it. It is
	// empty when the listing wasn't read, which is when `claude --bg` printed
	// the short id on its own.
	SessionID string
}

// Start runs `claude --bg -n <name> --settings <no worktree> <args>...` in
// opts.Dir and returns the new session. It returns once Claude Code has
// accepted the session. A directory Claude Code doesn't trust fails with
// ErrUntrusted, and a --settings in opts.Args that isn't one inline JSON
// object fails with ErrSettingsArg without running claude; a valid one is
// merged with ws's own and opts.Hooks (see MergeSettings). With opts.Instructions set, an appended system prompt
// in opts.Args is joined to it (see appendInstructions); one that can't be
// read fails with ErrInstructionsArg.
//
// claude runs in a process group of its own and isn't stopped when ctx
// ends: interrupting `claude --bg` can leave a session behind that its
// caller never hears of, so Start always waits for its answer (ADR 0025).
//
//nolint:gocritic // hugeParam: StartOptions is passed by value throughout (ADR 0024).
func (c *Client) Start(ctx context.Context, opts StartOptions) (Started, error) {
	caller, rest, err := SplitSettings(opts.Args)
	if err != nil {
		return Started{}, err
	}
	settings, err := MergeSettings(caller, opts.Hooks)
	if err != nil {
		return Started{}, err
	}
	instructions, rest, err := appendInstructions(&opts, rest)
	if err != nil {
		return Started{}, err
	}
	ctx = context.WithoutCancel(ctx)
	if err = c.ensureVersion(ctx); err != nil {
		return Started{}, err
	}
	args := []string{"--bg"}
	if opts.Name != "" {
		args = append(args, "-n", opts.Name)
	}
	args = append(args, "--settings", settings)
	if len(opts.DisallowedTools) > 0 {
		// One token: --disallowedTools is variadic in claude, so a separate
		// value would also swallow the prompt that follows.
		args = append(args, "--disallowedTools="+strings.Join(opts.DisallowedTools, ","))
	}
	if instructions != "" {
		// One token, like --disallowedTools.
		args = append(args, instructions)
	}
	runner, extra := c, opts.Env
	if opts.ConfigDir != "" {
		runner, extra = c.WithConfigDir(opts.ConfigDir, opts.Env), nil
	}
	out, err := runner.execWith(ctx, opts.Dir, append(args, rest...), procgroup.OwnGroup(), extra...)
	if err != nil {
		return Started{}, err
	}
	if started, ok := parseBackgrounded(out, opts.Name); ok {
		return started, nil
	}
	c.log.DebugContext(ctx, "no session id in claude --bg output; looking it up", slog.String("output", string(out)))
	return runner.findStarted(ctx, opts.Dir)
}

// CheckArgs fails with ErrSettingsArg when args, the options passed on to
// `claude --bg`, include a --settings that isn't one inline JSON object
// (ADR 0024) or whose hooks ws can't add its own to, or an --append-system-prompt with no value. It reads no file:
// Start does, from the session's directory.
func CheckArgs(args []string) error {
	caller, rest, err := SplitSettings(args)
	if err != nil {
		return err
	}
	if err = checkHooks(caller); err != nil {
		return err
	}
	_, _, err = splitInstructions(rest, func(string) ([]byte, error) { return nil, nil })
	return err
}

// parseBackgrounded reads the "backgrounded · <id> · <name>" line of
// `claude --bg`'s output, skipping lines before it, such as a warning.
// The session is idle when "(idle" follows the name, as it does for a
// session started without a prompt (ADR 0025).
func parseBackgrounded(out []byte, name string) (Started, bool) {
	for line := range bytes.Lines(out) {
		rest, ok := strings.CutPrefix(strings.TrimSpace(string(line)), backgroundedPrefix)
		if !ok {
			continue
		}
		id := strings.Fields(rest)
		if len(id) == 0 || !validID(id[0]) || id[0] == "·" {
			return Started{}, false
		}
		return Started{ID: id[0], Idle: idleAfter(rest, id[0], name)}, true
	}
	return Started{}, false
}

// idleAfter reports whether the backgrounded line's text after the id and
// the session's name starts with "(idle". Without a name, where the name
// Claude Code chose ends isn't known, so the session isn't known to be
// idle.
func idleAfter(rest, id, name string) bool {
	if name == "" {
		return false
	}
	tail, ok := strings.CutPrefix(rest, id+" · "+name)
	if !ok {
		return false
	}
	return strings.HasPrefix(strings.TrimSpace(tail), idleMarker)
}

// findStarted returns the one background session started in dir itself,
// as ADR 0015 first described finding it, with its id and conversation
// uuid from the listing. Sessions in directories below dir don't count.
func (c *Client) findStarted(ctx context.Context, dir string) (Started, error) {
	sessions, err := c.Agents(ctx, ListOptions{All: true, Cwd: dir})
	if err != nil {
		return Started{}, fmt.Errorf("finding the session started in %s: %w", dir, err)
	}
	want := resolved(dir)
	var found []Session
	for i := range sessions {
		if resolved(sessions[i].Cwd) == want {
			found = append(found, sessions[i])
		}
	}
	if len(found) != 1 {
		return Started{}, fmt.Errorf("%w: %d background sessions in %s, want 1", ErrUnexpectedOutput, len(found), dir)
	}
	return Started{ID: found[0].ID, SessionID: found[0].SessionID}, nil
}

// resolved is dir with symlinks resolved, as Claude Code reports a
// session's directory, or dir cleaned when it can't be resolved.
func resolved(dir string) string {
	if r, err := filepath.EvalSymlinks(dir); err == nil {
		return r
	}
	return filepath.Clean(dir)
}
