package hub

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/bobcob7/workspaces/internal/wiki"
	"github.com/bobcob7/workspaces/internal/workspace"
)

const projectsDir = "projects"

// Caller is who asks: a person (ws wiki, the desktop) or an agent in a workspace.
type Caller struct {
	Person    bool                 // ws wiki (people, desktop): sees every project
	Workspace *workspace.Workspace // the agent's, or --workspace for people; nil for none
	Project   string               // the effective project, "" for none
	Remote    bool                 // an enrolled environment's agent (W13)
}

// visibleScopes lists the scopes the caller sees, in search order (W9): its
// repos, its project (for people, also every other project with a
// directory), local, and global when configured.
func (h *Hub) visibleScopes() ([]wiki.Scope, error) {
	projects, err := h.projectScopes()
	if err != nil {
		return nil, err
	}
	scopes := append(h.repoScopes(), projects...)
	scopes = append(scopes, wiki.Scope{Kind: wiki.KindLocal})
	if h.cfg.Global != nil {
		scopes = append(scopes, wiki.Scope{Kind: wiki.KindGlobal})
	}
	return scopes, nil
}

// repoScopes are the repos of the caller's workspace whose checkouts exist,
// in record order.
func (h *Hub) repoScopes() []wiki.Scope {
	if h.caller.Workspace == nil {
		return nil
	}
	var scopes []wiki.Scope
	for i := range h.caller.Workspace.Repos {
		repo := &h.caller.Workspace.Repos[i]
		if isDir(filepath.Join(h.caller.Workspace.Path, repo.Path)) {
			scopes = append(scopes, wiki.Scope{Kind: wiki.KindRepo, Name: repo.ID})
		}
	}
	return scopes
}

// projectScopes are the caller's own project, then (for people) every other
// project with a directory, by name.
func (h *Hub) projectScopes() ([]wiki.Scope, error) {
	var names []string
	if h.caller.Project != "" {
		names = append(names, h.caller.Project)
	}
	if !h.caller.Person {
		return projectScopesOf(names), nil
	}
	dirs, err := h.projectDirs()
	if err != nil {
		return nil, err
	}
	for _, name := range dirs {
		if name != h.caller.Project {
			names = append(names, name)
		}
	}
	return projectScopesOf(names), nil
}

func projectScopesOf(names []string) []wiki.Scope {
	scopes := make([]wiki.Scope, 0, len(names))
	for _, name := range names {
		scopes = append(scopes, wiki.Scope{Kind: wiki.KindProject, Name: name})
	}
	return scopes
}

// projectDirs are the names of the project directories under the wiki
// directory, sorted by name.
func (h *Hub) projectDirs() ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(h.cfg.WikiDir, projectsDir))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading projects: %w", err)
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() && wiki.ValidProjectName(entry.Name()) {
			names = append(names, entry.Name())
		}
	}
	return names, nil
}

// access checks that the caller may use scope: W8 for the owner rules, W13
// for an enrolled environment. The error is the one the CLI reports.
func (h *Hub) access(s wiki.Scope) error {
	if err := h.remoteAccess(s); err != nil {
		return err
	}
	return h.ownerAccess(s)
}

func (h *Hub) remoteAccess(s wiki.Scope) error {
	if h.caller.Remote && (s.Kind == wiki.KindProject || s.Kind == wiki.KindLocal) {
		return &wiki.UnreachableError{Reason: "remote_environment"}
	}
	return nil
}

func (h *Hub) ownerAccess(s wiki.Scope) error {
	if s.Kind == wiki.KindProject && !h.caller.Person && s.Name != h.caller.Project {
		return &wiki.ForbiddenError{Reason: "other_project"}
	}
	if s.Kind == wiki.KindRepo && h.repo(s.Name) == nil {
		return &wiki.ForbiddenError{Reason: "not_in_workspace"}
	}
	return nil
}

// repo is the caller's workspace repo with id, or nil.
func (h *Hub) repo(id string) *workspace.Repo {
	if h.caller.Workspace == nil {
		return nil
	}
	for i := range h.caller.Workspace.Repos {
		if h.caller.Workspace.Repos[i].ID == id {
			return &h.caller.Workspace.Repos[i]
		}
	}
	return nil
}

// checkoutOf is the checkout directory of the caller's repo id, or "" when
// the workspace has no such repo.
func (h *Hub) checkoutOf(id string) string {
	repo := h.repo(id)
	if repo == nil {
		return ""
	}
	return filepath.Join(h.caller.Workspace.Path, repo.Path)
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
