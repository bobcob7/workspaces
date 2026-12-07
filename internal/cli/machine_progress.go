package cli

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/bobcob7/workspaces/internal/machine"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// progressJSON is one workspace's own progress, or null fields when it has
// reported none (ADR 0077).
type progressJSON struct {
	Name      *string `json:"name"`
	Total     int     `json:"total"`
	Done      int     `json:"done"`
	Note      *string `json:"note"`
	UpdatedAt *string `json:"updated_at"`
}

// rollupJSON is the steps in a workspace and everything below it. Retained is
// how many of its done steps come from removed workspaces (ADR 0092).
type rollupJSON struct {
	Total    int      `json:"total"`
	Done     int      `json:"done"`
	Fraction *float64 `json:"fraction"`
	Retained int      `json:"retained"`
}

// progressNodeJSON is one workspace of ws machine progress show's tree.
// Removed is true for a workspace that is gone from the list (ADR 0092).
type progressNodeJSON struct {
	ID       string             `json:"id"`
	Progress *progressJSON      `json:"progress"`
	Rollup   rollupJSON         `json:"rollup"`
	Removed  bool               `json:"removed"`
	Children []progressNodeJSON `json:"children"`
}

// progressUpdateJSON is the output of ws machine progress set and step: the
// caller's own record and its rollup, small enough to print on every step.
type progressUpdateJSON struct {
	ID       string       `json:"id"`
	Progress progressJSON `json:"progress"`
	Rollup   rollupJSON   `json:"rollup"`
	Warnings []string     `json:"warnings"`
}

// machineProgressJSON is the output of ws machine progress show: the update
// object plus the tree of the caller's descendants.
type machineProgressJSON struct {
	progressUpdateJSON
	Tree progressNodeJSON `json:"tree"`
}

func (a *App) newMachineProgressCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "progress <OP>",
		Short: "Report how many steps your task has and has finished",
		Args:  knownOperation,
		RunE: runE(func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		}),
	}
	cmd.AddCommand(a.newMachineProgressSetCmd(), a.newMachineProgressStepCmd(), a.newMachineProgressShowCmd(), a.newMachineProgressResetCmd())
	return cmd
}

type progressSetOptions struct {
	name  string
	total int
	done  int
	note  string
}

func (a *App) newMachineProgressSetCmd() *cobra.Command {
	var opts progressSetOptions
	cmd := &cobra.Command{
		Use:   "set [--name <name>] [--total <n>] [--done <n>] [--note <text>]",
		Short: "Name your task, and set its steps and note",
		Args:  noArgs,
		RunE: runE(a.withConfig(func(cmd *cobra.Command, _ []string) error {
			flags := cmd.Flags()
			if !flags.Changed("name") && !flags.Changed("total") && !flags.Changed("done") && !flags.Changed("note") {
				return usageErrorf("%s needs at least one of --name, --total, --done, --note", commandName(cmd))
			}
			return a.updateProgress(cmd.Context(), func(p *machine.Progress) {
				if flags.Changed("name") {
					p.Name = opts.name
				}
				if flags.Changed("total") {
					p.Total = opts.total
				}
				if flags.Changed("done") {
					p.Done = opts.done
				}
				if flags.Changed("note") {
					p.Note = opts.note
				}
			})
		})),
	}
	cmd.Flags().StringVar(&opts.name, "name", "", "a short name for the task, up to 40 characters; empty clears it")
	cmd.Flags().IntVar(&opts.total, "total", 0, "how many steps the task has; raise or lower it as you learn more")
	cmd.Flags().IntVar(&opts.done, "done", 0, "how many steps are finished; at most --total")
	cmd.Flags().StringVar(&opts.note, "note", "", "what you are doing now, up to 200 characters; empty clears it")
	return cmd
}

func (a *App) newMachineProgressStepCmd() *cobra.Command {
	var by int
	var note string
	cmd := &cobra.Command{
		Use:   "step [--by <n>] [--note <text>]",
		Short: "Finish steps of your task",
		Args:  noArgs,
		RunE: runE(a.withConfig(func(cmd *cobra.Command, _ []string) error {
			if by < 1 {
				return usageErrorf("--by must be at least 1")
			}
			return a.updateProgress(cmd.Context(), func(p *machine.Progress) {
				p.Done += by
				if cmd.Flags().Changed("note") {
					p.Note = note
				}
			})
		})),
	}
	cmd.Flags().IntVar(&by, "by", 1, "how many steps finished")
	cmd.Flags().StringVar(&note, "note", "", "what you are doing now; empty clears it")
	return cmd
}

func (a *App) newMachineProgressShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show",
		Short: "Show your progress and your descendants' progress",
		Args:  noArgs,
		RunE: runE(a.withConfig(func(cmd *cobra.Command, _ []string) error {
			node, err := a.callerProgress(cmd.Context())
			if err != nil {
				return err
			}
			return a.writeJSON(machineProgressJSON{progressUpdateJSON: a.progressUpdate(&node), Tree: node})
		})),
	}
}

// progressCaller is the caller's id and the root of its tree.
func (a *App) progressCaller() (caller, root string, err error) {
	caller, err = a.caller()
	if err != nil {
		return "", "", err
	}
	list, err := a.workspaces.List()
	if err != nil {
		return "", "", fmt.Errorf("listing workspaces: %w", err)
	}
	return caller, machine.Root(list, caller), nil
}

// updateProgress applies change to the caller's progress, checks it, writes
// it, and prints the tree. A record that is invalid is replaced, so an agent
// can recover by writing again.
func (a *App) updateProgress(ctx context.Context, change func(*machine.Progress)) error {
	caller, root, err := a.progressCaller()
	if err != nil {
		return err
	}
	store := machine.NewStore(a.paths.State)
	p, err := store.ReadProgress(root, caller)
	if err != nil && !errors.Is(err, machine.ErrInvalid) {
		return fmt.Errorf("reading %s's progress: %w", caller, err)
	}
	if p == nil {
		p = &machine.Progress{}
	}
	change(p)
	if err = p.Check(); err != nil {
		return newError(codeProgressInvalid, err)
	}
	list, err := a.workspaces.List()
	if err != nil {
		return fmt.Errorf("listing workspaces: %w", err)
	}
	p.UpdatedAt = a.now().UTC().Truncate(time.Second)
	p.Ancestors = ancestorsOf(list, caller)
	if err = store.WriteProgress(root, caller, p); err != nil {
		return fmt.Errorf("recording %s's progress: %w", caller, err)
	}
	if err = store.RemoveForgotten(root, caller); err != nil {
		return err
	}
	node, err := a.callerProgress(ctx)
	if err != nil {
		return err
	}
	return a.writeJSON(a.progressUpdate(&node))
}

// callerProgress is the caller's own progress node, with the tree of its
// descendants below it and its remote children nested under their parents.
func (a *App) callerProgress(ctx context.Context) (progressNodeJSON, error) {
	caller, root, err := a.progressCaller()
	if err != nil {
		return progressNodeJSON{}, err
	}
	list, err := a.workspaces.List()
	if err != nil {
		return progressNodeJSON{}, fmt.Errorf("listing workspaces: %w", err)
	}
	store := machine.NewStore(a.paths.State)
	tree, err := progressTreeWithRemoved(store, root, list, caller, a.removedUnder(store, root, list))
	if err != nil {
		return progressNodeJSON{}, err
	}
	node := progressNode(tree)
	if err := a.nestRemoteProgress(ctx, &node); err != nil {
		return progressNodeJSON{}, err
	}
	return node, nil
}

// progressUpdate is the caller's own record and rollup from its node.
func (a *App) progressUpdate(node *progressNodeJSON) progressUpdateJSON {
	return progressUpdateJSON{ID: node.ID, Progress: *node.Progress, Rollup: node.Rollup, Warnings: a.warnings()}
}

// progressTreeOf is id and its live descendants in list, without removed
// workspaces: for callers that don't read them, see progressTreeWithRemoved.
func progressTreeOf(store *machine.Store, root string, list []workspace.Workspace, id string) (*machine.ProgressNode, error) {
	return progressTreeWithRemoved(store, root, list, id, nil)
}

// removedUnder is the removed workspaces under root, with every id in list
// counted as live. Skipped records and truncation are warnings; a read that
// fails is a warning and no removed workspaces.
func (a *App) removedUnder(store *machine.Store, root string, list []workspace.Workspace) []machine.Removed {
	live := make(map[string]bool, len(list))
	for i := range list {
		live[list[i].ID] = true
	}
	removed, skipped, truncated, err := store.RemovedUnder(root, live)
	if err != nil {
		a.warnOnce(fmt.Sprintf("couldn't read the removed workspaces under %s: %v", root, err))
		return nil
	}
	for _, id := range skipped {
		a.warnOnce(fmt.Sprintf("skipped removed workspace %s: its records don't read", id))
	}
	if truncated {
		a.warnOnce(fmt.Sprintf("only the first %d removed workspaces under %s are read", machine.MaxRemoved, root))
	}
	return removed
}

// ancestorsOf is id's ancestors, nearest first, as progress.toml keeps them.
func ancestorsOf(list []workspace.Workspace, id string) []string {
	ancestors := machine.Ancestors(list, id)
	if len(ancestors) > machine.MaxAncestors {
		ancestors = ancestors[:machine.MaxAncestors]
	}
	return ancestors
}

// progressTreeWithRemoved is id and everything below it in list, with the
// removed workspaces among them (ADR 0092), each with the progress and the
// outcome it recorded under root.
func progressTreeWithRemoved(store *machine.Store, root string, list []workspace.Workspace, id string, removed []machine.Removed) (*machine.ProgressNode, error) {
	ids := []string{id}
	for below := range descendants(list, id) {
		ids = append(ids, below)
	}
	records, err := store.ReadProgressOf(root, ids)
	if err != nil {
		return nil, fmt.Errorf("reading progress: %w", err)
	}
	outcomes := map[string]machine.Outcome{}
	for _, one := range ids {
		rec, err := store.Read(root, one)
		if err != nil {
			return nil, fmt.Errorf("reading %s's machine record: %w", one, err)
		}
		if outcome, ok := rec.Outcome(); ok {
			outcomes[one] = outcome
		}
	}
	return machine.ProgressTree(list, id, records, outcomes, removed), nil
}

// childProgress is a child's own progress and rollup for ws machine wait and
// children, with the rollups of the remote children under it. The progress is
// nil when it has no record and the rollup is nil until a step is planned; both
// are nil when the tree can't be read, with a warning.
func (a *App) childProgress(store *machine.Store, root string, list []workspace.Workspace, id string, remote []remoteChild) (*progressJSON, *rollupJSON) {
	tree, err := progressTreeWithRemoved(store, root, list, id, a.removedUnder(store, root, list))
	if err != nil {
		a.warned = append(a.warned, fmt.Sprintf("couldn't read %s's progress: %v", id, err))
		return nil, nil
	}
	for i := range remote {
		tree.AddRemote(remote[i].parent, remoteSteps(&remote[i]))
	}
	return nodeProgress(tree)
}

// addRollup is a plus b, saturated, as ws machine prints rollups, retained
// steps included.
func addRollup(a, b rollupJSON) rollupJSON {
	x := machine.Rollup{Total: a.Total, Done: a.Done, Retained: a.Retained}
	y := machine.Rollup{Total: b.Total, Done: b.Done, Retained: b.Retained}
	return rollupInfo(x.Add(y))
}

// nodeProgress is the node's own progress, nil when it has no record, and its
// rollup, nil when no step is planned.
func nodeProgress(tree *machine.ProgressNode) (*progressJSON, *rollupJSON) {
	var own *progressJSON
	if tree.Progress != nil {
		own = progressInfo(tree.Progress)
	}
	if tree.Rollup.Total == 0 {
		return own, nil
	}
	rollup := rollupInfo(tree.Rollup)
	return own, &rollup
}

func progressNode(n *machine.ProgressNode) progressNodeJSON {
	out := progressNodeJSON{ID: n.ID, Progress: progressInfo(n.Progress), Rollup: rollupInfo(n.Rollup), Removed: n.Removed, Children: []progressNodeJSON{}}
	for _, c := range n.Children {
		out.Children = append(out.Children, progressNode(c))
	}
	return out
}

// progressInfo is p, or an empty progress when the workspace reported none.
func progressInfo(p *machine.Progress) *progressJSON {
	if p == nil {
		return &progressJSON{}
	}
	return &progressJSON{
		Name: optional(p.Name), Total: p.Total, Done: p.Done, Note: optional(p.Note),
		UpdatedAt: optional(formatTime(p.UpdatedAt)),
	}
}

func rollupInfo(r machine.Rollup) rollupJSON {
	out := rollupJSON{Total: r.Total, Done: r.Done, Retained: r.Retained}
	if f, ok := r.Fraction(); ok {
		out.Fraction = &f
	}
	return out
}
