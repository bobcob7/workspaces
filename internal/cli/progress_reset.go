package cli

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/spf13/cobra"

	"github.com/bobcob7/workspaces/internal/envscope"
	"github.com/bobcob7/workspaces/internal/machine"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// progressResetJSON is the output of ws machine progress reset and ws progress
// reset: the target's own record and rollup, and what the reset did.
type progressResetJSON struct {
	progressUpdateJSON
	Reset progressResetInfo `json:"reset"`
}

// progressResetInfo says what a reset did (ADR 0092 D3).
type progressResetInfo struct {
	Own       bool `json:"own"`       // the target's own record was reset
	Forgotten int  `json:"forgotten"` // removed workspaces forgotten by this reset
}

// newMachineProgressResetCmd is ws machine progress reset: it acts for the
// caller, the workspace the working directory is in.
func (a *App) newMachineProgressResetCmd() *cobra.Command {
	var own, removed bool
	cmd := &cobra.Command{
		Use:   "reset [--own] [--removed]",
		Short: "Forget your own done steps, or the steps of removed workspaces under you",
		Args:  noArgs,
		RunE: runE(a.withConfig(func(cmd *cobra.Command, _ []string) error {
			caller, err := a.caller()
			if err != nil {
				return err
			}
			return a.resetProgress(cmd.Context(), caller, own, removed)
		})),
	}
	addResetFlags(cmd, &own, &removed)
	return cmd
}

// newProgressCmd is ws progress, for people and the desktop app; agents use ws
// machine progress.
func (a *App) newProgressCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:    "progress <OP>",
		Short:  "Reset a workspace's progress, for people and the desktop app",
		Hidden: true,
		Args:   knownOperation,
		RunE: runE(func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		}),
	}
	cmd.AddCommand(a.newProgressResetCmd())
	return cmd
}

// newProgressResetCmd is ws progress reset <workspace>, which acts for the
// named workspace as if it ran ws machine progress reset there.
func (a *App) newProgressResetCmd() *cobra.Command {
	var own, removed bool
	cmd := &cobra.Command{
		Use:   "reset [--own] [--removed] [--] <workspace>",
		Short: "Reset a workspace's own done steps, or those of its removed workspaces",
		Args:  exactArgs(1, "argument: a workspace"),
		RunE: runE(a.withConfig(func(cmd *cobra.Command, args []string) error {
			ws, err := a.workspaces.Find(args[0])
			if err != nil {
				return domainError(err)
			}
			return a.resetProgress(cmd.Context(), ws.ID, own, removed)
		})),
	}
	addResetFlags(cmd, &own, &removed)
	return cmd
}

func addResetFlags(cmd *cobra.Command, own, removed *bool) {
	cmd.Flags().BoolVar(own, "own", false, "set the workspace's done steps to 0 and clear its note; name and total stay")
	cmd.Flags().BoolVar(removed, "removed", false, "forget the steps of removed workspaces under it")
}

// resetProgress does the reset for id and prints the result. Neither flag
// means both. It never touches a live workspace's record other than id's own;
// its own forgotten.toml is removed, as set and step remove it. It is all or
// nothing: see the comment in the body.
func (a *App) resetProgress(ctx context.Context, id string, own, removed bool) error {
	if !own && !removed {
		own, removed = true, true
	}
	list, err := a.workspaces.List()
	if err != nil {
		return fmt.Errorf("listing workspaces: %w", err)
	}
	root := machine.Root(list, id)
	store := machine.NewStore(a.paths.State)
	now := a.now().UTC().Truncate(time.Second)
	var info progressResetInfo
	removedList := a.removedUnder(store, root, list)
	// A reset is all or nothing. The controller's retained file is the one
	// write that can't be undone cheaply, so it goes last and is one atomic
	// file write; every local write before it records how to undo itself, and
	// any error rolls them back, so a failure at any step leaves nothing
	// half applied (ADR 0092 D3).
	var retainedIDs []string
	if removed {
		if retainedIDs, err = a.retainedTargets(id, root, list, store, removedList); err != nil {
			return err
		}
	}
	var undo resetUndo
	if removed {
		if info.Forgotten, err = forgetRemoved(store, root, list, id, now, removedList, &undo); err != nil {
			return undo.rollback(err)
		}
	}
	if own {
		if info.Own, err = a.resetOwnProgress(store, root, list, id, now, &undo); err != nil {
			return undo.rollback(err)
		}
	}
	if err = removeOwnForgotten(store, root, id, &undo); err != nil {
		return undo.rollback(err)
	}
	if retainedIDs != nil {
		var n int
		n, err = envscope.NewRetainedStore(a.paths.Environments).Forget(ctx, envscope.Local, retainedIDs)
		if err != nil {
			return undo.rollback(fmt.Errorf("forgetting the retained steps under %s: %w", id, err))
		}
		info.Forgotten += n
	}
	tree, err := progressTreeWithRemoved(store, root, list, id, removedList)
	if err != nil {
		return err
	}
	node := progressNode(tree)
	return a.writeJSON(progressResetJSON{progressUpdateJSON: a.progressUpdate(&node), Reset: info})
}

// resetOwnProgress sets id's done steps to 0 and clears its note, keeping its
// name and total, when it has a readable record. It reports whether it did.
func (a *App) resetOwnProgress(store *machine.Store, root string, list []workspace.Workspace, id string, now time.Time, undo *resetUndo) (bool, error) {
	p, err := store.ReadProgress(root, id)
	if errors.Is(err, machine.ErrInvalid) {
		a.warnOnce(fmt.Sprintf("couldn't read %s's progress, so it was not reset: %v", id, err))
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("reading %s's progress: %w", id, err)
	}
	if p == nil {
		return false, nil
	}
	before := *p
	p.Done, p.Note = 0, ""
	p.UpdatedAt = now
	p.Ancestors = ancestorsOf(list, id)
	if err := store.WriteProgress(root, id, p); err != nil {
		return false, fmt.Errorf("recording %s's progress: %w", id, err)
	}
	undo.add(func() error {
		if err := store.WriteProgress(root, id, &before); err != nil {
			return fmt.Errorf("restoring %s's progress: %w", id, err)
		}
		return nil
	})
	return true, nil
}

// forgetRemoved writes forgotten.toml for each removed workspace under id that
// isn't forgotten yet, and returns how many it wrote. Live workspaces, and
// their records, are left alone. Each write adds its undo to undo, also when a
// later one fails.
func forgetRemoved(store *machine.Store, root string, list []workspace.Workspace, id string, now time.Time, removed []machine.Removed, undo *resetUndo) (int, error) {
	tree, err := progressTreeWithRemoved(store, root, list, id, removed)
	if err != nil {
		return 0, err
	}
	below := removedIn(tree, map[string]bool{})
	forgotten := 0
	for i := range removed {
		r := &removed[i]
		if !below[r.ID] || r.Forgotten {
			continue
		}
		prior, err := store.ReadForgotten(root, r.ID)
		if err != nil {
			return forgotten, fmt.Errorf("reading %s's forgotten marker: %w", r.ID, err)
		}
		if err := store.WriteForgotten(root, r.ID, &machine.Forgotten{ForgottenAt: now, By: id}); err != nil {
			return forgotten, fmt.Errorf("forgetting %s: %w", r.ID, err)
		}
		undo.add(restoreForgotten(store, root, r.ID, prior))
		// Mark it here too: the tree printed after this reset reads the list.
		r.Forgotten = true
		forgotten++
	}
	return forgotten, nil
}

// retainedTargets is the workspaces whose retained remote children a reset
// forgets: id and everything below it. Only the controller has the retained
// file; elsewhere it is nil and a warning. It doesn't delete anything: that is
// the reset's last step.
func (a *App) retainedTargets(id, root string, list []workspace.Workspace, store *machine.Store, removed []machine.Removed) ([]string, error) {
	if !a.ledgerExists() {
		self, err := a.selfRef()
		if err == nil && self.ID != envscope.Local {
			a.warnOnce("retained steps of removed children on other environments are kept: only the controller can forget them")
		}
		return nil, nil
	}
	tree, err := progressTreeWithRemoved(store, root, list, id, removed)
	if err != nil {
		return nil, err
	}
	return tree.IDs(), nil
}

// removeOwnForgotten deletes id's own forgotten.toml, as set and step do, and
// adds its undo to undo.
func removeOwnForgotten(store *machine.Store, root, id string, undo *resetUndo) error {
	prior, err := store.ReadForgotten(root, id)
	if err != nil {
		return fmt.Errorf("reading %s's forgotten marker: %w", id, err)
	}
	if err := store.RemoveForgotten(root, id); err != nil {
		return err
	}
	if prior != nil {
		undo.add(restoreForgotten(store, root, id, prior))
	}
	return nil
}

// restoreForgotten undoes a change to child's forgotten.toml: it writes prior
// back, or removes the file when there was none.
func restoreForgotten(store *machine.Store, root, child string, prior *machine.Forgotten) func() error {
	return func() error {
		if prior == nil {
			return store.RemoveForgotten(root, child)
		}
		if err := store.WriteForgotten(root, child, prior); err != nil {
			return fmt.Errorf("restoring %s's forgotten marker: %w", child, err)
		}
		return nil
	}
}

// resetUndo is how to undo a reset's local writes, oldest first.
type resetUndo []func() error

func (u *resetUndo) add(f func() error) { *u = append(*u, f) }

// rollback undoes every recorded write, newest first, and returns cause. When
// an undo fails too it says the reset is partly applied.
func (u resetUndo) rollback(cause error) error {
	var errs []error
	for _, undo := range slices.Backward(u) {
		if err := undo(); err != nil {
			errs = append(errs, err)
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("%w; rolling back left the reset partly applied: %w", cause, errors.Join(errs...))
	}
	return cause
}

// removedIn adds to ids every removed workspace in the tree n.
func removedIn(n *machine.ProgressNode, ids map[string]bool) map[string]bool {
	if n.Removed {
		ids[n.ID] = true
	}
	for _, c := range n.Children {
		removedIn(c, ids)
	}
	return ids
}
