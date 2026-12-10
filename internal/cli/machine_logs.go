package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/bobcob7/workspaces/internal/agent"
	"github.com/bobcob7/workspaces/internal/lifetime"
	"github.com/bobcob7/workspaces/internal/machine"
	"github.com/bobcob7/workspaces/internal/runner"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// defaultMachineLogsTail is ws machine logs' --tail default.
const defaultMachineLogsTail = 200

// Bounds of ws machine logs' --follow-timeout (design §8.2).
const (
	defaultFollowTimeout = 10 * time.Minute
	maxFollowTimeout     = 60 * time.Minute
	// defaultFollowPoll is how often --follow reads the transcript.
	defaultFollowPoll = 500 * time.Millisecond
	// defaultMailCallTimeout bounds one Mail.Watch of --follow: the call does
	// not wait in the daemon, so a daemon that has not answered by then is not
	// answering.
	defaultMailCallTimeout = 10 * time.Second
	// maxFollowReadFailures is how many reads in a row may fail while following.
	maxFollowReadFailures = 5
)

type machineLogsOptions struct {
	tail int
	// format is json (or empty), text or markdown.
	format string
	// kinds is the comma-separated kinds to keep, "" for all.
	kinds string
	// since keeps the events whose seq is greater.
	since         int64
	follow        bool
	followTimeout time.Duration
}

// logFilter is what --format, --kinds and --since select.
type logFilter struct {
	format agent.Format
	kinds  map[string]bool
	since  int64
}

// filter validates the flags of opts.
func (o *machineLogsOptions) filter() (logFilter, error) {
	if o.tail < 0 {
		return logFilter{}, usageErrorf("--tail must not be negative, got %d", o.tail)
	}
	if o.since < 0 {
		return logFilter{}, usageErrorf("--since must not be negative, got %d", o.since)
	}
	f := logFilter{format: agent.FormatJSON, since: o.since}
	if o.format != "" {
		format, err := agent.ParseFormat(o.format)
		if err != nil {
			return logFilter{}, usageErrorf("--format: %v", err)
		}
		f.format = format
	}
	if o.kinds != "" {
		kinds, err := parseKinds(o.kinds)
		if err != nil {
			return logFilter{}, err
		}
		f.kinds = kinds
	}
	if o.follow && (o.followTimeout <= 0 || o.followTimeout > maxFollowTimeout) {
		return logFilter{}, usageErrorf("--follow-timeout must be above 0 and at most %s, got %s", maxFollowTimeout, o.followTimeout)
	}
	return f, nil
}

// parseKinds is the set of kinds in list, a comma-separated --kinds value
// that is not empty.
func parseKinds(list string) (map[string]bool, error) {
	kinds := map[string]bool{}
	for k := range strings.SplitSeq(list, ",") {
		if k == "" {
			return nil, usageErrorf("--kinds %q has an empty kind", list)
		}
		kinds[k] = true
	}
	return kinds, nil
}

// keep reports whether ev passes the filter.
func (f *logFilter) keep(ev *agent.Event) bool {
	return ev.Seq > f.since && (f.kinds == nil || f.kinds[ev.Kind])
}

// apply is the events that pass the filter.
func (f *logFilter) apply(events []agent.Event) []agent.Event {
	var kept []agent.Event
	for i := range events {
		if f.keep(&events[i]) {
			kept = append(kept, events[i])
		}
	}
	return kept
}

// machineLogsJSON is ws machine logs' output (docs/design reference.md).
type machineLogsJSON struct {
	ID      string  `json:"id"`
	Session *string `json:"session"`
	Runner  *string `json:"runner"`
	Model   *string `json:"model"`
	// Format is text or markdown when Text holds the rendered events.
	Format string        `json:"format,omitempty"`
	Events []agent.Event `json:"events"`
	Text   *string       `json:"text"`
	// Truncated is whether --tail left older events out.
	Truncated bool `json:"truncated"`
	// Environment is a remote child's environment, absent for a local one.
	Environment *string  `json:"environment,omitempty"`
	Warnings    []string `json:"warnings"`
	// Blocked is why the child's session is blocked, null when it isn't.
	Blocked *listBlockedJSON `json:"blocked"`
}

// logChild is a child ws machine logs reads: a listed workspace, or a
// removed one whose runner state is kept.
type logChild struct {
	id    string
	entry *lifetime.Entry
	// runDir is the runner's directory of a removed child, else "".
	runDir string
}

func (a *App) newMachineLogsCmd() *cobra.Command {
	var opts machineLogsOptions
	cmd := &cobra.Command{
		Use:   "logs [--tail <N>] [--format json|text|markdown] [--kinds <k,k>] [--since <seq>] [--follow [--follow-timeout <d>]] <WORKSPACE>",
		Short: "Print a child's log: a ws runner's transcript, or Claude's log",
		Args:  exactlyOneArg("a workspace, or a session id"),
		RunE: runE(a.withConfigUnswept(func(cmd *cobra.Command, args []string) error {
			return a.runMachineLogs(cmd.Context(), args[0], &opts)
		})),
	}
	cmd.Flags().IntVar(&opts.tail, "tail", defaultMachineLogsTail, "the last n events; 0 for all")
	cmd.Flags().StringVar(&opts.format, "format", "json", "json, text or markdown; the last two put the rendering in text")
	cmd.Flags().StringVar(&opts.kinds, "kinds", "", "only these event kinds, comma-separated")
	cmd.Flags().Int64Var(&opts.since, "since", 0, "only events whose seq is greater than this")
	cmd.Flags().BoolVar(&opts.follow, "follow", false, "keep printing new events, one JSON object per line, until the child finishes")
	cmd.Flags().DurationVar(&opts.followTimeout, "follow-timeout", defaultFollowTimeout, "how long --follow runs at most, up to 60m")
	return cmd
}

// runMachineLogs prints the log of the child arg names, which must be one of
// the caller's descendants.
func (a *App) runMachineLogs(ctx context.Context, arg string, opts *machineLogsOptions) error {
	filter, err := opts.filter()
	if err != nil {
		return err
	}
	caller, err := a.caller()
	if err != nil {
		return err
	}
	listing, err := a.lifetime.List(ctx)
	if err != nil {
		return err
	}
	root := machine.Root(entryWorkspaces(listing.Workspaces), caller)
	child, err := a.logChildOf(arg, listing.Workspaces, caller, root)
	if err != nil {
		if opts.follow {
			return err
		}
		return a.remoteLogsOf(ctx, caller, listing.Workspaces, arg, opts.tail, err)
	}
	if opts.follow {
		return a.followLogs(ctx, &child, root, &filter, opts)
	}
	out, err := a.machineLog(ctx, &child, opts.tail, &filter)
	if err != nil {
		return err
	}
	return a.writeJSON(out)
}

// logChildOf resolves arg, a workspace (by id, name or path) or a session id,
// that must be a descendant of caller. A removed child is named by its id
// while its runner state is kept; any other unknown id is
// workspace_not_found.
func (a *App) logChildOf(arg string, entries []lifetime.Entry, caller, root string) (logChild, error) {
	below := descendants(entryWorkspaces(entries), caller)
	ws, err := a.workspaces.Find(arg)
	switch {
	case err == nil:
		return listedLogChild(ws.ID, entries, below)
	case !errors.Is(err, workspace.ErrNotFound):
		return logChild{}, domainError(err)
	}
	if i := slices.IndexFunc(entries, func(e lifetime.Entry) bool { return e.Session != nil && e.Session.ID == arg }); i >= 0 {
		return listedLogChild(entries[i].Workspace.ID, entries, below)
	}
	return a.removedLogChild(arg, caller, root)
}

// listedLogChild is the listed workspace id, if it's a descendant of caller.
func listedLogChild(id string, entries []lifetime.Entry, below map[string]bool) (logChild, error) {
	if !below[id] {
		return logChild{}, newError(codeNotDescendant, fmt.Errorf("%s is not a workspace this one started", id))
	}
	i := slices.IndexFunc(entries, func(e lifetime.Entry) bool { return e.Workspace.ID == id })
	return logChild{id: id, entry: &entries[i]}, nil
}

// removedLogChild is the removed child id, by its machine record and its
// runner state, which must still exist.
func (a *App) removedLogChild(id, caller, root string) (logChild, error) {
	if !plainID(id) {
		return logChild{}, newError(codeWorkspaceNotFound, fmt.Errorf("no workspace %q", id))
	}
	rec, err := machine.NewStore(a.paths.State).Read(root, id)
	if err != nil {
		return logChild{}, fmt.Errorf("reading %s's machine record: %w", id, err)
	}
	runDir := runner.FilesFor(a.paths.State, id).Dir
	if info, statErr := os.Stat(runDir); statErr != nil || !info.IsDir() {
		return logChild{}, newError(codeWorkspaceNotFound, fmt.Errorf("no workspace %q", id))
	}
	if !rec.Found() || !slices.Contains(rec.Ancestors(), caller) {
		return logChild{}, newError(codeNotDescendant, fmt.Errorf("%s is not a workspace this one started", id))
	}
	return logChild{id: id, runDir: runDir}, nil
}

// plainID reports whether id is one path element, so it can name a state
// directory.
func plainID(id string) bool {
	return id != "" && id == filepath.Base(id) && !strings.HasPrefix(id, ".")
}

// machineLog is the log of child: a ws runner's transcript tail, or the text
// of Claude's log.
func (a *App) machineLog(ctx context.Context, child *logChild, tail int, f *logFilter) (machineLogsJSON, error) {
	out := machineLogsJSON{ID: child.id, Events: []agent.Event{}, Warnings: a.warnings()}
	if child.entry == nil {
		err := a.removedRunnerLog(child, tail, f, &out)
		return out, err
	}
	s := child.entry.Session
	if s == nil {
		return out, nil
	}
	out.Session = optional(s.ID)
	out.Runner = optional(s.Runner)
	out.Model = optional(s.Model)
	out.Blocked = listBlocked(s.Blocked)
	var err error
	switch s.Runner {
	case lifetime.RunnerWS, lifetime.RunnerClaudeHeadless:
		err = runnerLog(runner.FilesFor(a.paths.State, child.id), tail, f, &out)
	case lifetime.RunnerClaude:
		err = a.claudeLog(ctx, s.ID, &out)
		if err != nil && s.State == lifetime.StateUnknown && !cancelledLog(ctx, err) {
			out.Warnings = append(out.Warnings, unlistedClaudeWarning)
			err = nil
		}
	}
	return out, err
}

// unlistedClaudeWarning is the warning for a Claude Code session that
// `claude agents` doesn't list, so its log can't be read.
const unlistedClaudeWarning = "session not listed by Claude Code"

// cancelledLog reports whether a failed log read was cut short by ctx or
// is a context error. Such a failure is an error, never the unlisted
// warning.
func cancelledLog(ctx context.Context, err error) bool {
	return ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

// removedRunnerLog fills out with a removed ws child's log, its session and
// model from run.toml.
func (a *App) removedRunnerLog(child *logChild, tail int, f *logFilter, out *machineLogsJSON) error {
	files := runner.FilesFor(a.paths.State, child.id)
	run, err := files.ReadRun()
	if err != nil {
		return fmt.Errorf("reading %s's run: %w", child.id, err)
	}
	out.Session = optional(run.Session)
	out.Runner = optional(lifetime.RunnerWS)
	out.Model = optional(run.Current().Model)
	return runnerLog(files, tail, f, out)
}

// runnerLog fills out with the last tail events of a ws runner's transcript
// that pass f: as events, or rendered into Text for text and markdown. A
// transcript that doesn't exist yet has no events.
func runnerLog(files runner.Files, tail int, f *logFilter, out *machineLogsJSON) error {
	events, err := readTranscript(files)
	if err != nil {
		return err
	}
	events = f.apply(events)
	if tail > 0 && len(events) > tail {
		events, out.Truncated = events[len(events)-tail:], true
	}
	if f.format == agent.FormatJSON {
		out.Events = append(out.Events, events...)
		return nil
	}
	var b strings.Builder
	if err := agent.Render(&b, events, f.format); err != nil {
		return fmt.Errorf("rendering %s's transcript: %w", files.ID, err)
	}
	text := b.String()
	out.Format, out.Text = string(f.format), &text
	return nil
}

// readTranscript is every event of a ws runner's transcript; none if there
// is no file yet.
func readTranscript(files runner.Files) ([]agent.Event, error) {
	events, _, err := agent.Tail(files.Transcript(), math.MaxInt)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, nil
	case err != nil:
		return nil, fmt.Errorf("reading %s's transcript: %w", files.ID, err)
	}
	return events, nil
}

// claudeLog fills out with the text of Claude Code session id's log.
func (a *App) claudeLog(ctx context.Context, id string, out *machineLogsJSON) error {
	text, err := a.claude.Logs(ctx, id)
	if err != nil {
		return newError(codeClaudeFailed, err)
	}
	out.Text = &text
	return nil
}
