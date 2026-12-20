package cli

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/bobcob7/workspaces/internal/repo"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// publishedBranchJSON is a branch published to the cache with its owner and
// the workspaces started from it.
type publishedBranchJSON struct {
	Name        string   `json:"name"`
	Spec        string   `json:"spec"`
	Commit      string   `json:"commit"`
	Owner       string   `json:"owner"`
	OwnerExists bool     `json:"owner_exists"`
	StartedFrom []string `json:"started_from"`
	Kept        bool     `json:"kept"`
}

// publishedBranches lists the branches published to repo id, by name, each
// with whether its owner workspace exists and the workspaces started from
// it. Kept says whether ws cache prune would keep it: the owner exists or a
// workspace was started from it.
func (a *App) publishedBranches(ctx context.Context, id repo.ID) ([]publishedBranchJSON, error) {
	branches, err := a.cache.Branches(ctx, id)
	if err != nil {
		return nil, domainError(err)
	}
	all, err := a.workspaces.List()
	if err != nil {
		return nil, err
	}
	out := make([]publishedBranchJSON, 0, len(branches))
	for _, b := range branches {
		item := publishedBranchJSON{
			Name:        b.Name,
			Spec:        id.String() + "@" + repo.CacheRefPrefix + b.Name,
			Commit:      b.Commit,
			Owner:       b.Owner,
			StartedFrom: []string{},
		}
		for i := range all {
			if all[i].ID == b.Owner && b.Owner != "" {
				item.OwnerExists = true
			}
			if startedFrom(&all[i], id.String(), b.Name) {
				item.StartedFrom = append(item.StartedFrom, all[i].ID)
			}
		}
		slices.Sort(item.StartedFrom)
		item.Kept = item.OwnerExists || len(item.StartedFrom) > 0
		out = append(out, item)
	}
	slices.SortFunc(out, func(x, y publishedBranchJSON) int { return strings.Compare(x.Name, y.Name) })
	return out, nil
}

// startedFrom reports whether a repo of ws was created from the cache branch
// name of repo id.
func startedFrom(ws *workspace.Workspace, id, name string) bool {
	for _, r := range ws.Repos {
		if r.ID == id && r.RefKind == "cache-branch" && r.Ref == name {
			return true
		}
	}
	return false
}

// writePublished prints a repo's published branches, as JSON or text.
func (a *App) writePublished(id repo.ID, branches []publishedBranchJSON) error {
	if a.global.json {
		return a.writeJSON(map[string]any{"id": id.String(), "branches": branches, "warnings": a.warnings()})
	}
	for i := range branches {
		b := &branches[i]
		owner := b.Owner
		switch {
		case owner == "":
			owner = "no owner"
		case !b.OwnerExists:
			owner += " (gone)"
		}
		line := fmt.Sprintf("%s  %s  owner %s", shortCommit(b.Commit), b.Name, owner)
		if len(b.StartedFrom) > 0 {
			line += "  started from by " + strings.Join(b.StartedFrom, ", ")
		}
		if !b.Kept {
			line += "  unused"
		}
		fmt.Fprintln(a.stdout, line)
	}
	a.printWarnings()
	return nil
}

// cachePublished lists the branches published to a cached repo with
// ws machine publish, without fetching.
func (a *App) cachePublished(ctx context.Context, sp *repo.Spec) error {
	r, err := a.cache.Lookup(ctx, sp)
	if err != nil {
		return domainError(err)
	}
	branches, err := a.publishedBranches(ctx, r.ID)
	if err != nil {
		return err
	}
	return a.writePublished(r.ID, branches)
}

// newMachinePublishedCmd lists the branches published to the cache for a repo
// of the caller's workspace.
func (a *App) newMachinePublishedCmd() *cobra.Command {
	var repoArg string
	cmd := &cobra.Command{
		Use:   "published [--repo <REPO>]",
		Short: "List the branches published to the cache for a repo, with their owners",
		Args:  noArgs,
		RunE: runE(a.withConfig(func(cmd *cobra.Command, _ []string) error {
			return a.machinePublished(cmd.Context(), repoArg)
		})),
	}
	cmd.Flags().StringVar(&repoArg, "repo", "", "the repo: its id, its path, or the end of its id (/owner/name)")
	return cmd
}

// machinePublished lists the published branches of the repo publishRepo picks
// for the workspace containing the working directory. Output is always JSON.
func (a *App) machinePublished(ctx context.Context, repoArg string) error {
	dir, err := a.getwd()
	if err != nil {
		return fmt.Errorf("finding the working directory: %w", err)
	}
	ws, err := a.workspaces.Containing(dir)
	if errors.Is(err, workspace.ErrNotFound) {
		return newError(codeOutsideWorkspace, errOutsideWorkspace)
	}
	if err != nil {
		return err
	}
	r, err := publishRepo(&ws, dir, repoArg)
	if err != nil {
		return err
	}
	id, err := repo.ParseID(r.ID)
	if err != nil {
		return fmt.Errorf("reading repo %s of workspace %s: %w", r.ID, ws.ID, err)
	}
	branches, err := a.publishedBranches(ctx, id)
	if err != nil {
		return err
	}
	return a.writePublished(id, branches)
}
