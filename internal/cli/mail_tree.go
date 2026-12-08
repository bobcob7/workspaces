package cli

import (
	"log/slog"
	"slices"

	"github.com/bobcob7/workspaces/internal/envscope"
	"github.com/bobcob7/workspaces/internal/machine"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// mailTree is the mailsvc.Tree of the daemon: ancestry from the workspace
// records, the controller's side of a remote tree from the scope files.
type mailTree struct {
	workspaces workspaceStore
	state      string
	self       func() envscope.Ref
	log        *slog.Logger
}

// Root is the root of id's tree; ok is false for a workspace that isn't recorded.
func (t mailTree) Root(id string) (string, bool) {
	list, ok := t.list(id)
	if !ok {
		return "", false
	}
	return machine.Root(list, id), true
}

// Relation is how to stands to from: its parent, an ancestor, or a descendant.
func (t mailTree) Relation(from, to string) (string, bool) {
	list, ok := t.list(from)
	if !ok {
		return "", false
	}
	ancestors := machine.Ancestors(list, from)
	switch {
	case len(ancestors) > 0 && ancestors[0] == to:
		return "parent", true
	case slices.Contains(ancestors, to):
		return "ancestor", true
	case slices.Contains(machine.Ancestors(list, to), from):
		return "child", true
	}
	return "", false
}

// Ancestors are id's ancestors, nearest first.
func (t mailTree) Ancestors(id string) []string {
	list, ok := t.list(id)
	if !ok {
		return nil
	}
	return machine.Ancestors(list, id)
}

// Environment is the environment id's workspace was created for; "" is this machine.
func (t mailTree) Environment(id string) string {
	list, ok := t.list(id)
	if !ok {
		return ""
	}
	for i := range list {
		if list[i].ID == id {
			return list[i].Environment
		}
	}
	return ""
}

// Granter is the workspace elsewhere that started the tree rooted at root.
func (t mailTree) Granter(root string) (workspace, environment string, ok bool) {
	_, file, err := envscope.Read(t.state, root, t.self())
	if err != nil || file == nil || file.Parent == nil {
		return "", "", false
	}
	return file.Parent.Workspace, file.Parent.Environment, true
}

// list is the workspace records, and whether id is one of them.
func (t mailTree) list(id string) ([]workspace.Workspace, bool) {
	list, err := t.workspaces.List()
	if err != nil {
		t.log.Error("listing workspaces for the mail tree", "error", err)
		return nil, false
	}
	for i := range list {
		if list[i].ID == id {
			return list, true
		}
	}
	return nil, false
}
