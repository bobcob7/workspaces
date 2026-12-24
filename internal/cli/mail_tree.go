package cli

import (
	"log/slog"
	"slices"

	"github.com/bobcob7/workspaces/internal/envscope"
	"github.com/bobcob7/workspaces/internal/loop"
	"github.com/bobcob7/workspaces/internal/machine"
	"github.com/bobcob7/workspaces/internal/mailsvc"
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
func (t mailTree) Granter(root string) (granter, environment string, ok bool) {
	_, file, err := envscope.Read(t.state, root, t.self())
	if err != nil || file == nil || file.Parent == nil {
		return "", "", false
	}
	return file.Parent.Workspace, file.Parent.Environment, true
}

// Roots are the workspaces of this machine that nothing on it started.
func (t mailTree) Roots() []string {
	list, err := t.workspaces.List()
	if err != nil {
		t.log.Error("listing workspaces for the mail tree", "error", err)
		return nil
	}
	var roots []string
	for i := range list {
		if list[i].Environment == "" && machine.Root(list, list[i].ID) == list[i].ID {
			roots = append(roots, list[i].ID)
		}
	}
	return roots
}

// LoopRun is whether id is a root with a loop's run mark. A mark that can't be
// read counts: a loop run must not be taken for one that may ask the person.
func (t mailTree) LoopRun(id string) bool {
	list, ok := t.list(id)
	if !ok || machine.Root(list, id) != id {
		return false
	}
	_, found, err := loop.NewDataStore(t.state).ReadRunMark(id)
	if err != nil {
		t.log.Error("reading the run mark for the mail tree", "workspace", id, "error", err)
		return true
	}
	return found
}

// Describe is id's record, as far as it is shown.
func (t mailTree) Describe(id string) (mailsvc.WorkspaceInfo, bool) {
	list, ok := t.list(id)
	if !ok {
		return mailsvc.WorkspaceInfo{}, false
	}
	i := slices.IndexFunc(list, func(w workspace.Workspace) bool { return w.ID == id })
	return mailsvc.WorkspaceInfo{Name: list[i].Name, Parent: list[i].Parent, Hidden: list[i].Hidden}, true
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
