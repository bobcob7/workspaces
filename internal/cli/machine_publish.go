package cli

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/bobcob7/workspaces/internal/cache"
	"github.com/bobcob7/workspaces/internal/repo"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// machinePublishOptions is ws machine publish's flags.
type machinePublishOptions struct {
	repo  string
	force bool
}

// machinePublishJSON is ws machine publish's result: the branch as the cache
// now has it, and the spec that checks it out.
type machinePublishJSON struct {
	Repo     string   `json:"repo"`
	Name     string   `json:"name"`
	Commit   string   `json:"commit"`
	Owner    string   `json:"owner"`
	Created  bool     `json:"created"`
	Spec     string   `json:"spec"`
	Warnings []string `json:"warnings"`
}

// newMachinePublishCmd publishes HEAD of the caller's checkout to the cache as
// a branch other workspaces can start from (ADR 0097).
func (a *App) newMachinePublishCmd() *cobra.Command {
	var opts machinePublishOptions
	cmd := &cobra.Command{
		Use:   "publish [--repo <REPO>] [--force] <NAME>",
		Short: "Publish HEAD of your checkout to the cache as a branch",
		Args:  exactArgs(1, "branch name"),
		RunE: runE(a.withConfig(func(cmd *cobra.Command, args []string) error {
			return a.machinePublish(cmd.Context(), &opts, args[0])
		})),
	}
	cmd.Flags().StringVar(&opts.repo, "repo", "", "the repo to publish: its id, its path, or the end of its id (/owner/name)")
	cmd.Flags().BoolVar(&opts.force, "force", false, "publish even if the branch wouldn't fast-forward")
	return cmd
}

// machinePublish publishes the checkout of the repo publishRepo picks, for
// the workspace containing the working directory. A publish that isn't a
// fast-forward, or that would take another workspace's branch, fails with
// git_failed unless --force; an invalid name is a usage error.
func (a *App) machinePublish(ctx context.Context, opts *machinePublishOptions, name string) error {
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
	r, err := publishRepo(&ws, dir, opts.repo)
	if err != nil {
		return err
	}
	id, err := repo.ParseID(r.ID)
	if err != nil {
		return fmt.Errorf("reading repo %s of workspace %s: %w", r.ID, ws.ID, err)
	}
	pub, err := a.cache.Publish(ctx, id, name, filepath.Join(ws.Path, r.Path), ws.ID, opts.force)
	if errors.Is(err, cache.ErrInvalidBranchName) {
		return newError(codeUsage, err)
	}
	if errors.Is(err, cache.ErrNotFastForward) || errors.Is(err, cache.ErrNotOwner) {
		return newError(codeGitFailed, err)
	}
	if err != nil {
		return domainError(err)
	}
	spec := id.String() + "@" + repo.CacheRefPrefix + pub.Branch.Name
	if a.global.json {
		return a.writeJSON(machinePublishJSON{
			Repo:     id.String(),
			Name:     pub.Branch.Name,
			Commit:   pub.Branch.Commit,
			Owner:    ws.ID,
			Created:  pub.Created,
			Spec:     spec,
			Warnings: a.warnings(),
		})
	}
	verb := "updated"
	if pub.Created {
		verb = "published"
	}
	fmt.Fprintf(a.stdout, "%s  %s  %s\n", verb, spec, pub.Branch.Commit)
	a.printWarnings()
	return nil
}

// publishRepo is the repo of ws that ws machine publish publishes: the one
// want names, else the only repo, else the one whose directory contains dir.
func publishRepo(ws *workspace.Workspace, dir, want string) (workspace.Repo, error) {
	if want != "" {
		var matches []workspace.Repo
		for i := range ws.Repos {
			if repoNamed(&ws.Repos[i], want) {
				matches = append(matches, ws.Repos[i])
			}
		}
		switch len(matches) {
		case 0:
			return workspace.Repo{}, newError(codeRepoNotFound, fmt.Errorf("workspace %s has no repo %s", ws.ID, want))
		case 1:
			return matches[0], nil
		default:
			return workspace.Repo{}, newError(codeRepoAmbiguous, fmt.Errorf("%s names more than one repo of workspace %s", want, ws.ID))
		}
	}
	if len(ws.Repos) == 1 {
		return ws.Repos[0], nil
	}
	for i := range ws.Repos {
		if containsDir(filepath.Join(ws.Path, ws.Repos[i].Path), dir) {
			return ws.Repos[i], nil
		}
	}
	return workspace.Repo{}, usageErrorf("cd into a repo of workspace %s, or pass --repo", ws.ID)
}

// repoNamed reports whether want names r: its id, its path in the workspace,
// or the end of its id (/owner/name).
func repoNamed(r *workspace.Repo, want string) bool {
	return r.ID == want || filepath.Clean(r.Path) == filepath.Clean(want) || strings.HasSuffix(r.ID, "/"+want)
}

// containsDir reports whether dir is repoDir or inside it. A sibling whose
// name starts with the same text, such as repoDir+"x", is not inside.
func containsDir(repoDir, dir string) bool {
	rel, err := filepath.Rel(repoDir, dir)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}
