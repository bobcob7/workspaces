package cli

import (
	"fmt"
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
	return relation(func(id string) []string { return machine.Ancestors(list, id) }, from, to)
}

// relation is Relation over ancestorsOf, for from a recorded workspace.
func relation(ancestorsOf func(string) []string, from, to string) (string, bool) {
	ancestors := ancestorsOf(from)
	switch {
	case len(ancestors) > 0 && ancestors[0] == to:
		return "parent", true
	case slices.Contains(ancestors, to):
		return "ancestor", true
	case slices.Contains(ancestorsOf(to), from):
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

// The feed must not fall back to asking mailTree about one workspace at a time.
var _ mailsvc.Snapshotter = mailTree{}

// Roots are the workspaces of this machine that nothing on it started.
func (t mailTree) Roots() []string {
	view, err := t.Snapshot()
	if err != nil {
		t.log.Error("listing workspaces for the mail tree", "error", err)
		return nil
	}
	return view.Roots()
}

// Describe is id's record, as far as it is shown.
func (t mailTree) Describe(id string) (mailsvc.WorkspaceInfo, bool) {
	view, err := t.Snapshot()
	if err != nil {
		t.log.Error("listing workspaces for the mail tree", "error", err)
		return mailsvc.WorkspaceInfo{}, false
	}
	return view.Describe(id)
}

// Snapshot lists the workspaces once, and answers from that list.
func (t mailTree) Snapshot() (mailsvc.TreeView, error) {
	list, err := t.workspaces.List()
	if err != nil {
		return nil, fmt.Errorf("listing workspaces for the mail tree: %w", err)
	}
	v := &mailTreeView{list: list, at: make(map[string]int, len(list)), ancestors: make(map[string][]string, len(list))}
	for i := range list {
		v.at[list[i].ID] = i
	}
	return v, nil
}

// mailTreeView is one listing of the workspaces, with each one's ancestors
// worked out at most once.
type mailTreeView struct {
	list      []workspace.Workspace
	at        map[string]int // id -> index in list
	ancestors map[string][]string
}

func (v *mailTreeView) ancestorsOf(id string) []string {
	got, ok := v.ancestors[id]
	if !ok {
		got = machine.Ancestors(v.list, id)
		v.ancestors[id] = got
	}
	return got
}

// Roots are the workspaces of this machine that nothing on it started.
func (v *mailTreeView) Roots() []string {
	var roots []string
	for i := range v.list {
		if v.list[i].Environment == "" && len(v.ancestorsOf(v.list[i].ID)) == 0 {
			roots = append(roots, v.list[i].ID)
		}
	}
	return roots
}

// Relation is how to stands to from: its parent, an ancestor, or a descendant.
func (v *mailTreeView) Relation(from, to string) (string, bool) {
	if _, ok := v.at[from]; !ok {
		return "", false
	}
	return relation(v.ancestorsOf, from, to)
}

// Describe is id's record, as far as it is shown.
func (v *mailTreeView) Describe(id string) (mailsvc.WorkspaceInfo, bool) {
	i, ok := v.at[id]
	if !ok {
		return mailsvc.WorkspaceInfo{}, false
	}
	w := &v.list[i]
	return mailsvc.WorkspaceInfo{Name: w.Name, Parent: w.Parent, Hidden: w.Hidden}, true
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
