package cli

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/bobcob7/workspaces/internal/wiki"
	"github.com/bobcob7/workspaces/internal/wiki/hub"
	"github.com/bobcob7/workspaces/internal/wiki/projects"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// Project tag sources, as ws wiki project and the spawn inheritance write them.
const (
	projectSourceSet       = "set"
	projectSourceInherited = "inherited"
	projectSourceCleared   = "cleared"
)

// wikiProjectListJSON is ws wiki project list: the registered projects, and
// the effective project of every workspace.
type wikiProjectListJSON struct {
	Projects   []wikiProjectEntryJSON `json:"projects"`
	Workspaces []wikiWorkspaceProject `json:"workspaces"`
	Warnings   []string               `json:"warnings"`
}

// wikiProjectEntryJSON is a registered project, and the workspaces that set it.
type wikiProjectEntryJSON struct {
	Name        string                  `json:"name"`
	Description string                  `json:"description"`
	CreatedAt   string                  `json:"created_at"`
	Pages       int                     `json:"pages"`
	Workspaces  []wikiProjectMemberJSON `json:"workspaces"`
}

// wikiProjectMemberJSON is a workspace whose own tag sets a project.
type wikiProjectMemberJSON struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Source string `json:"source"`
}

// wikiWorkspaceProject is a workspace's effective project, and where it came from.
type wikiWorkspaceProject struct {
	ID      string  `json:"id"`
	Project *string `json:"project"`
	Source  string  `json:"source"`
	From    *string `json:"from"`
}

// wikiProjectAddJSON is ws wiki project add: the project registered.
type wikiProjectAddJSON struct {
	Project  wikiProjectEntryJSON `json:"project"`
	Warnings []string             `json:"warnings"`
}

// wikiWorkspaceSetJSON is ws wiki project set, clear or unset: the workspace,
// and its effective project after the change.
type wikiWorkspaceSetJSON struct {
	Workspace string           `json:"workspace"`
	Project   *wikiProjectJSON `json:"project"`
	Warnings  []string         `json:"warnings"`
}

// projectSummary is the effective project of each workspace, and the members
// of each project: the workspaces whose own tag sets it.
type projectSummary struct {
	workspaces []wikiWorkspaceProject
	members    map[string][]wikiProjectMemberJSON
	warnings   []string
}

// newWikiProjectCmd is ws wiki project, for people and the desktop app (W12).
// It is hidden with ws wiki.
func (a *App) newWikiProjectCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:    "project <OP>",
		Short:  "List, add, and set the projects of workspaces",
		Hidden: true,
		Args:   knownOperation,
		RunE: runE(func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		}),
	}
	cmd.AddCommand(
		a.newWikiProjectListCmd(),
		a.newWikiProjectAddCmd(),
		a.newWikiProjectSetCmd(),
		a.newWikiProjectClearCmd(),
		a.newWikiProjectUnsetCmd(),
	)
	return cmd
}

// newWikiProjectListCmd is ws wiki project list.
func (a *App) newWikiProjectListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List the projects, and the project of every workspace",
		Args:  noArgs,
		RunE: runE(a.withConfig(func(cmd *cobra.Command, _ []string) error {
			out, err := a.wikiProjectList(cmd.Context())
			if err != nil {
				return err
			}
			return a.writeJSON(out)
		})),
	}
}

// newWikiProjectAddCmd is ws wiki project add.
func (a *App) newWikiProjectAddCmd() *cobra.Command {
	var description string
	cmd := &cobra.Command{
		Use:   "add <NAME> [--description <text>]",
		Short: "Register a project, with no workspace set to it",
		Args:  artifactArgs(1, "a project name"),
		RunE: runE(a.withConfig(func(_ *cobra.Command, args []string) error {
			p, err := projects.Add(a.paths.Wiki, args[0], description, a.now())
			if err != nil {
				return wikiError(err)
			}
			return a.writeJSON(wikiProjectAddJSON{Project: registeredJSON(p, 0, nil), Warnings: a.warnings()})
		})),
	}
	cmd.Flags().StringVar(&description, "description", "", "what the project is for, at most 200 characters")
	return cmd
}

// newWikiProjectSetCmd is ws wiki project set.
func (a *App) newWikiProjectSetCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "set <WORKSPACE> <NAME>",
		Short: "Set a workspace's project, registering the project if needed",
		Args:  artifactArgs(2, "a workspace id and a project name"),
		RunE: runE(a.withConfig(func(_ *cobra.Command, args []string) error {
			return a.changeWikiProject(args[0], func(id string) error {
				return a.setProjectTag(id, args[1])
			})
		})),
	}
}

// newWikiProjectClearCmd is ws wiki project clear: the workspace has no project,
// and does not inherit one.
func (a *App) newWikiProjectClearCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "clear <WORKSPACE>",
		Short: "Give a workspace no project, and stop it inheriting one",
		Args:  artifactArgs(1, "a workspace id"),
		RunE: runE(a.withConfig(func(_ *cobra.Command, args []string) error {
			return a.changeWikiProject(args[0], func(id string) error {
				return a.clearProjectTag(id)
			})
		})),
	}
}

// newWikiProjectUnsetCmd is ws wiki project unset: the workspace inherits again.
func (a *App) newWikiProjectUnsetCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "unset <WORKSPACE>",
		Short: "Remove a workspace's project tag, so it inherits again",
		Args:  artifactArgs(1, "a workspace id"),
		RunE: runE(a.withConfig(func(_ *cobra.Command, args []string) error {
			return a.changeWikiProject(args[0], func(id string) error {
				return projects.RemoveTag(a.paths.State, id)
			})
		})),
	}
}

// wikiProjectList is every registered project with its pages and the
// workspaces that set it, and every workspace's effective project.
func (a *App) wikiProjectList(ctx context.Context) (wikiProjectListJSON, error) {
	list, err := a.workspaces.List()
	if err != nil {
		return wikiProjectListJSON{}, fmt.Errorf("listing workspaces: %w", err)
	}
	registered, registryWarnings, err := projects.List(a.paths.Wiki)
	if err != nil {
		return wikiProjectListJSON{}, err
	}
	pages, pageWarnings, err := a.projectPages(ctx)
	if err != nil {
		return wikiProjectListJSON{}, err
	}
	sum := a.projectSummaryOf(list)
	entries := make([]wikiProjectEntryJSON, 0, len(registered))
	for _, p := range registered {
		entries = append(entries, registeredJSON(p, pages[p.Name], sum.members[p.Name]))
	}
	return wikiProjectListJSON{
		Projects:   entries,
		Workspaces: sum.workspaces,
		Warnings:   a.wikiWarnings(registryWarnings, pageWarnings, sum.warnings),
	}, nil
}

// projectSummaryOf is the effective project of each workspace in list, and
// which workspaces set each project with their own tag.
func (a *App) projectSummaryOf(list []workspace.Workspace) projectSummary {
	sum := projectSummary{workspaces: []wikiWorkspaceProject{}, members: map[string][]wikiProjectMemberJSON{}}
	parent := parentOf(list)
	for i := range list {
		ws := list[i]
		resolved, err := projects.Effective(a.paths.State, ws.ID, parent)
		if err != nil {
			sum.warnings = append(sum.warnings, fmt.Sprintf("reading the project of %s: %v", ws.ID, err))
			resolved = projects.Resolved{Source: projectSourceNone}
		}
		sum.workspaces = append(sum.workspaces, workspaceProjectJSON(ws.ID, resolved))
		if resolved.Source == projectSourceSet {
			member := wikiProjectMemberJSON{ID: ws.ID, Name: ws.Name, Source: resolved.Source}
			sum.members[resolved.Project] = append(sum.members[resolved.Project], member)
		}
	}
	return sum
}

// projectPages counts the pages of each project, as a person sees them.
func (a *App) projectPages(ctx context.Context) (map[string]int, []string, error) {
	statuses, warnings, err := a.wikiHub(hub.Caller{Person: true}).Scopes(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("counting project pages: %w", err)
	}
	pages := map[string]int{}
	for i := range statuses {
		if statuses[i].Scope.Kind == wiki.KindProject {
			pages[statuses[i].Scope.Name] = statuses[i].Pages
		}
	}
	return pages, warnings, nil
}

// changeWikiProject runs write on workspace id, then prints the workspace's
// effective project. An unknown workspace is workspace_not_found.
func (a *App) changeWikiProject(id string, write func(id string) error) error {
	list, err := a.workspaces.List()
	if err != nil {
		return fmt.Errorf("listing workspaces: %w", err)
	}
	if workspaceByID(list, id).ID == "" {
		return newError(codeWorkspaceNotFound, fmt.Errorf("no workspace %s", id))
	}
	if err = write(id); err != nil {
		return wikiError(err)
	}
	resolved, err := projects.Effective(a.paths.State, id, parentOf(list))
	if err != nil {
		return wikiError(fmt.Errorf("reading the project of %s: %w", id, err))
	}
	return a.writeJSON(wikiWorkspaceSetJSON{Workspace: id, Project: projectJSON(resolved), Warnings: a.warnings()})
}

// setProjectTag sets workspace id's project to name, and registers the project.
// The name is checked before anything is written.
func (a *App) setProjectTag(id, name string) error {
	if _, err := projects.Ensure(a.paths.Wiki, name, a.now()); err != nil {
		return err
	}
	return projects.WriteTag(a.paths.State, id, projects.Tag{Project: name, Source: projectSourceSet, SetAt: a.now()})
}

// clearProjectTag gives workspace id no project, which it keeps from inheriting.
func (a *App) clearProjectTag(id string) error {
	return projects.WriteTag(a.paths.State, id, projects.Tag{Source: projectSourceCleared, SetAt: a.now()})
}

// tagProjectFlag is ws claude's --project on workspace id: a name is set, and
// "" clears the project.
func (a *App) tagProjectFlag(id, name string) error {
	if name == "" {
		return a.clearProjectTag(id)
	}
	return a.setProjectTag(id, name)
}

// writeProjectFlag applies ws claude's --project to the new workspace id. It
// is a warning, not an error, because the workspace exists already.
func (a *App) writeProjectFlag(id string, project *string) {
	if project == nil {
		return
	}
	if err := a.tagProjectFlag(id, *project); err != nil {
		a.warned = append(a.warned, fmt.Sprintf("couldn't set the project of %s: %v", id, err))
	}
}

// inheritedProjectHook is the started hook of a local spawn: the child inherits
// its caller's project (W11).
func (a *App) inheritedProjectHook(caller string) func(*workspace.Workspace, string) {
	return func(ws *workspace.Workspace, _ string) {
		a.inheritProject(ws.ID, caller)
	}
}

// inheritProject gives child the effective project of caller, as inherited
// from caller. Nothing is written when caller has none. A failure is a
// warning: the child is started already.
func (a *App) inheritProject(child, caller string) {
	parent, err := a.callerParent(caller)
	if err != nil {
		a.warned = append(a.warned, fmt.Sprintf("couldn't read the parent of %s to inherit: %v", caller, err))
		return
	}
	resolved, err := projects.Effective(a.paths.State, caller, func(id string) string {
		if id == caller {
			return parent
		}
		return a.workspaceParent(id)
	})
	if err != nil {
		a.warned = append(a.warned, fmt.Sprintf("couldn't read the project of %s to inherit: %v", caller, err))
		return
	}
	if resolved.Project == "" {
		return
	}
	tag := projects.Tag{Project: resolved.Project, Source: projectSourceInherited, From: caller, SetAt: a.now()}
	if err := projects.WriteTag(a.paths.State, child, tag); err != nil {
		a.warned = append(a.warned, fmt.Sprintf("couldn't inherit the project for %s: %v", child, err))
	}
}

// callerParent is the parent of caller, read from the workspace containing the
// working directory, which is the caller. A spawn reads no other record unless
// the caller has an ancestor to walk to.
func (a *App) callerParent(caller string) (string, error) {
	dir, err := a.getwd()
	if err != nil {
		return "", fmt.Errorf("finding the working directory: %w", err)
	}
	ws, err := a.workspaces.Containing(dir)
	if err != nil {
		return "", err
	}
	if ws.ID != caller {
		return "", fmt.Errorf("%s is not the workspace containing %s", caller, dir)
	}
	return ws.Parent, nil
}

// workspaceParent is the parent of workspace id, or "" when it has none or
// isn't found. It is only asked for ancestors above the caller.
func (a *App) workspaceParent(id string) string {
	ws, err := a.workspaces.Find(id)
	if err != nil {
		return ""
	}
	return ws.Parent
}

// checkClaudeProject refuses ws claude's --project before anything is created:
// a name that isn't valid, or any project on a remote environment, whose
// project is its own (W13).
func checkClaudeProject(runOn string, project *string) error {
	if project == nil {
		return nil
	}
	if runOn != "" {
		return usageErrorf("--project needs a workspace on this machine, not environment %s", runOn)
	}
	if *project != "" && !wiki.ValidProjectName(*project) {
		return wikiError(fmt.Errorf("project name %q: %w", *project, wiki.ErrInvalid))
	}
	return nil
}

// wikiWarnings is the warnings of a result: the app's first, then extra, and
// never null.
func (a *App) wikiWarnings(extra ...[]string) []string {
	out := a.warnings()
	for _, w := range extra {
		out = append(out, w...)
	}
	return out
}

// workspaceProjectJSON is a workspace's effective project as project list shows it.
func workspaceProjectJSON(id string, r projects.Resolved) wikiWorkspaceProject {
	return wikiWorkspaceProject{ID: id, Project: stringOrNil(r.Project), Source: r.Source, From: stringOrNil(r.From)}
}

// registeredJSON is a registered project with its page count and members.
func registeredJSON(p projects.Project, pages int, members []wikiProjectMemberJSON) wikiProjectEntryJSON {
	return wikiProjectEntryJSON{
		Name:        p.Name,
		Description: p.Description,
		CreatedAt:   wikiTime(p.CreatedAt),
		Pages:       pages,
		Workspaces:  emptySlice(members),
	}
}
