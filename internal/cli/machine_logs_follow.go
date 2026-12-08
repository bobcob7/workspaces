package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"time"

	"github.com/bobcob7/workspaces/internal/agent"
	"github.com/bobcob7/workspaces/internal/lifetime"
	"github.com/bobcob7/workspaces/internal/machine"
	"github.com/bobcob7/workspaces/internal/runner"
)

// followEvent is a --follow line for one event in the json format.
type followEvent struct {
	Event agent.Event `json:"event"`
}

// followText is a --follow line for rendered events.
type followText struct {
	Text string `json:"text"`
}

// followEnd is --follow's last line.
type followEnd struct {
	End string `json:"end"`
}

// followLogs prints the events of child's transcript that pass f, then each
// new one, one JSON object per line, until the child has finished or
// opts.followTimeout passes (design §8.2). The last line is
// {"end":"finished"|"timeout"}. Only ws runner and headless children have a
// transcript to follow.
func (a *App) followLogs(ctx context.Context, child *logChild, root string, f *logFilter, opts *machineLogsOptions) error {
	if child.entry != nil && child.entry.Session != nil && child.entry.Session.Runner == lifetime.RunnerClaude {
		return usageErrorf("--follow reads a transcript, which a --bg child has none of; use ws machine logs without it")
	}
	files := runner.FilesFor(a.paths.State, child.id)
	store := machine.NewStore(a.paths.State)
	target := waitTarget{id: child.id, gone: child.entry == nil}
	timer := time.NewTimer(opts.followTimeout)
	defer timer.Stop()
	ticker := time.NewTicker(a.followPoll)
	defer ticker.Stop()
	var (
		seen        int
		first       = true
		finished    bool
		failures    int
		lastChecked time.Time
	)
	for {
		events, err := readTranscript(files)
		switch {
		case err != nil:
			// A line may be half written; only a read that keeps failing is an error.
			if failures++; failures >= maxFollowReadFailures {
				return err
			}
		case len(events) > seen:
			failures = 0
			fresh := f.apply(events[seen:])
			seen = len(events)
			if first && opts.tail > 0 && len(fresh) > opts.tail {
				fresh = fresh[len(fresh)-opts.tail:]
			}
			first = false
			if err := a.writeFollow(fresh, f.format); err != nil {
				return err
			}
		default:
			failures = 0
			first = false
		}
		if finished {
			return a.writeLine(followEnd{End: "finished"})
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("following %s: %w", child.id, ctx.Err())
		case <-timer.C:
			return a.writeLine(followEnd{End: "timeout"})
		case <-ticker.C:
		}
		if time.Since(lastChecked) >= a.machinePoll {
			lastChecked = time.Now()
			if finished, err = a.childFinished(ctx, &target, root, store); err != nil {
				return err
			}
		}
	}
}

// childFinished is whether the child target names is done: it's gone, or
// quiet with a result recorded.
func (a *App) childFinished(ctx context.Context, target *waitTarget, root string, store *machine.Store) (bool, error) {
	listing, err := a.lifetime.List(ctx)
	if err != nil {
		return false, err
	}
	rec, err := store.Read(root, target.id)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, fmt.Errorf("reading %s's machine record: %w", target.id, err)
	}
	st := pollChild(target, listing.Workspaces, rec)
	// Unlike wait, a quiet child with no result yet is still going: it may
	// be between turns.
	return st.status == waitGone || (st.quiet && rec.Result != nil), nil
}

// writeFollow prints events as follow lines: one per event for json, one
// text object for the rendered batch otherwise.
func (a *App) writeFollow(events []agent.Event, format agent.Format) error {
	if len(events) == 0 {
		return nil
	}
	if format == agent.FormatJSON {
		for i := range events {
			if err := a.writeLine(followEvent{Event: events[i]}); err != nil {
				return err
			}
		}
		return nil
	}
	var b strings.Builder
	if err := agent.Render(&b, events, format); err != nil {
		return fmt.Errorf("rendering events: %w", err)
	}
	return a.writeLine(followText{Text: b.String()})
}

// writeLine prints v as one compact JSON line, whatever the terminal.
func (a *App) writeLine(v any) error {
	if err := json.NewEncoder(a.stdout).Encode(v); err != nil {
		return fmt.Errorf("writing JSON output: %w", err)
	}
	return nil
}
