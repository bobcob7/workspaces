package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/bobcob7/workspaces/internal/wiki"
	"github.com/bobcob7/workspaces/internal/wiki/hub"
	"github.com/bobcob7/workspaces/internal/wiki/projects"
	"github.com/bobcob7/workspaces/internal/workspace"
)

const (
	// wikiCopyDir is the directory under an agent's workspace that get copies
	// pages into.
	wikiCopyDir  = ".ws-wiki"
	wikiDirMode  = 0o700
	repoWikiPath = "docs/wiki"
)

// agentWiki is the wiki an agent reads: its hub, its caller, and its effective
// project.
type agentWiki struct {
	hub     *hub.Hub
	caller  hub.Caller
	project projects.Resolved
}

// agentWikiOf is the wiki of the agent in the working directory's workspace
// (ADR 0088). On an enrolled environment it has no project or local wiki (W13).
func (a *App) agentWikiOf() (*agentWiki, error) {
	id, err := a.caller()
	if err != nil {
		return nil, err
	}
	list, err := a.workspaces.List()
	if err != nil {
		return nil, fmt.Errorf("listing workspaces: %w", err)
	}
	caller, resolved, err := a.wikiCallerFor(list, id)
	if err != nil {
		return nil, err
	}
	caller.Remote = a.enrolledAgent()
	return &agentWiki{hub: a.wikiHub(caller), caller: caller, project: resolved}, nil
}

// withAgentWiki runs fn with the agent's wiki, after the config is loaded.
func (a *App) withAgentWiki(fn func(ctx context.Context, m *agentWiki, args []string) error) func(*cobra.Command, []string) error {
	return runE(a.withConfig(func(cmd *cobra.Command, args []string) error {
		m, err := a.agentWikiOf()
		if err != nil {
			return err
		}
		return fn(cmd.Context(), m, args)
	}))
}

// newMachineWikiCmd is ws machine wiki, for agents (ADR 0088).
func (a *App) newMachineWikiCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "wiki <OP>",
		Short: "Read and search the wiki: durable documentation shared across workspaces",
		Args:  knownOperation,
		RunE: runE(func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		}),
	}
	cmd.AddCommand(
		a.newMachineWikiGetCmd(),
		a.newMachineWikiSearchCmd(),
		a.newMachineWikiListCmd(),
		a.newMachineWikiScopesCmd(),
		a.newMachineWikiProjectCmd(),
		a.newMachineWikiCreateCmd(),
		a.newMachineWikiUpdateCmd(),
		a.newMachineWikiMvCmd(),
		a.newMachineWikiRmCmd(),
		a.newMachineWikiLinksCmd(),
		a.newMachineWikiGraphCmd(),
		a.newMachineWikiCheckCmd(),
		a.newMachineWikiImportOutlineCmd(),
	)
	return cmd
}

// machineWikiGetOptions are ws machine wiki get's flags.
type machineWikiGetOptions struct {
	body bool
	out  string
}

// machineWikiGetJSON is a page copied for the agent, and where its file is.
type machineWikiGetJSON struct {
	Page     wikiFullPageJSON `json:"page"`
	File     *string          `json:"file"`
	Links    wikiLinksJSON    `json:"links"`
	Warnings []string         `json:"warnings"`
}

func (a *App) newMachineWikiGetCmd() *cobra.Command {
	var opts machineWikiGetOptions
	cmd := &cobra.Command{
		Use:   "get <REF> [--body] [--out <dir>]",
		Short: "Copy a page into your workspace, and print its file",
		Args:  artifactArgs(1, "a page reference"),
		RunE: a.withAgentWiki(func(ctx context.Context, m *agentWiki, args []string) error {
			_, page, warnings, err := m.hub.ResolvePathOrRef(ctx, args[0])
			if err != nil {
				return wikiError(err)
			}
			file, err := m.pageFile(page, opts.out)
			if err != nil {
				return err
			}
			counts, err := pageLinks(ctx, m.hub, page)
			if err != nil {
				return err
			}
			if m.caller.Workspace != nil {
				a.recordWikiRead(ctx, m.caller.Workspace.ID, page)
			}
			return a.writeJSON(machineWikiGetJSON{
				Page:     pageJSON(page, opts.body),
				File:     stringOrNil(file),
				Links:    counts,
				Warnings: emptySlice(warnings),
			})
		}),
	}
	cmd.Flags().BoolVar(&opts.body, "body", false, "include the page's body in the output")
	cmd.Flags().StringVar(&opts.out, "out", "", "copy the page into this directory, as <last path segment>.md")
	return cmd
}

// pageFile is where get puts page: a repo page's own file in its checkout,
// or a copy under the workspace's .ws-wiki (or in outDir).
func (m *agentWiki) pageFile(page *wiki.Page, outDir string) (string, error) {
	if page.Scope.Kind == wiki.KindRepo {
		return repoPageFile(m.caller.Workspace, page), nil
	}
	if m.caller.Workspace == nil {
		return "", newError(codeOutsideWorkspace, errOutsideWorkspace)
	}
	if err := wiki.ValidPath(page.Path); err != nil {
		return "", wikiError(err)
	}
	dest := copyDest(m.caller.Workspace.Path, page, outDir)
	if err := writeWikiFile(dest, wiki.Render(page)); err != nil {
		return "", err
	}
	return dest, nil
}

// repoPageFile is the page's own file in the docs/wiki of its repo checkout.
func repoPageFile(ws *workspace.Workspace, page *wiki.Page) string {
	if ws == nil {
		return ""
	}
	for i := range ws.Repos {
		if ws.Repos[i].ID == page.Scope.Name {
			return filepath.Join(ws.Path, ws.Repos[i].Path, filepath.FromSlash(repoWikiPath), filepath.FromSlash(page.Path)+".md")
		}
	}
	return ""
}

// copyDest is where get copies a page: <outDir>/<last segment>.md, or
// <workspace>/.ws-wiki/<scope>/<path>.md.
func copyDest(workspacePath string, page *wiki.Page, outDir string) string {
	if outDir != "" {
		return filepath.Join(outDir, path.Base(page.Path)+".md")
	}
	return filepath.Join(workspacePath, wikiCopyDir, page.Scope.DirName(), filepath.FromSlash(page.Path)+".md")
}

// writeWikiFile writes data to file through a temporary file and a rename.
// Its directories are 0700 and the file is 0600 (ADR 0088).
func writeWikiFile(file string, data []byte) error {
	dir := filepath.Dir(file)
	if err := os.MkdirAll(dir, wikiDirMode); err != nil {
		return fmt.Errorf("creating %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".get-*")
	if err != nil {
		return fmt.Errorf("writing %s: %w", file, err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, writeErr := tmp.Write(data)
	if err := errors.Join(writeErr, tmp.Close()); err != nil {
		return fmt.Errorf("writing %s: %w", file, err)
	}
	if err := os.Rename(tmp.Name(), file); err != nil {
		return fmt.Errorf("writing %s: %w", file, err)
	}
	return nil
}

func (a *App) newMachineWikiSearchCmd() *cobra.Command {
	var opts wikiSearchOptions
	cmd := &cobra.Command{
		Use:   "search <QUERY> [--scope <s>]... [--limit <n>] [--sort relevance|updated|title]",
		Short: "Search the pages you can read",
		Args:  artifactArgs(1, "a query"),
		RunE: a.withAgentWiki(func(ctx context.Context, m *agentWiki, args []string) error {
			out, err := searchWiki(ctx, m.hub, a.now(), args[0], &opts)
			if err != nil {
				return err
			}
			return a.writeJSON(out)
		}),
	}
	addWikiSearchFlags(cmd, &opts)
	return cmd
}

func (a *App) newMachineWikiListCmd() *cobra.Command {
	var opts wikiListOptions
	cmd := &cobra.Command{
		Use:   "list [--scope <s>]... [--prefix <path>] [--tag <t>] [--limit <n>]",
		Short: "List the pages you can read, by scope and then path",
		Args:  noArgs,
		RunE: a.withAgentWiki(func(ctx context.Context, m *agentWiki, _ []string) error {
			out, err := listWiki(ctx, m.hub, &opts)
			if err != nil {
				return err
			}
			return a.writeJSON(out)
		}),
	}
	addWikiListFlags(cmd, &opts)
	return cmd
}

func (a *App) newMachineWikiScopesCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "scopes",
		Short: "List the scopes you can read, with their status and page counts",
		Args:  noArgs,
		RunE: a.withAgentWiki(func(ctx context.Context, m *agentWiki, _ []string) error {
			out, err := scopesWiki(ctx, m.hub, m.project)
			if err != nil {
				return err
			}
			return a.writeJSON(out)
		}),
	}
}

func (a *App) newMachineWikiProjectCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "project",
		Short: "Show the project this workspace's wiki pages belong to",
		Args:  noArgs,
		RunE: a.withAgentWiki(func(_ context.Context, m *agentWiki, _ []string) error {
			return a.writeJSON(projectResultJSON{Project: projectJSON(m.project), Warnings: []string{}})
		}),
	}
}
