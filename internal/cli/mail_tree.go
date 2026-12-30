package cli

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"slices"

	"github.com/bobcob7/workspaces/internal/envscope"
	"github.com/bobcob7/workspaces/internal/loop"
	"github.com/bobcob7/workspaces/internal/machine"
	"github.com/bobcob7/workspaces/internal/mailsvc"
	"github.com/bobcob7/workspaces/internal/runner"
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

// Snapshot lists the workspaces once, and answers from that list.
func (t mailTree) Snapshot() (mailsvc.TreeView, error) {
	list, err := t.workspaces.List()
	if err != nil {
		return nil, fmt.Errorf("listing workspaces for the mail tree: %w", err)
	}
	v := &mailTreeView{
		list: list, at: make(map[string]int, len(list)), ancestors: make(map[string][]string, len(list)),
		sessions: t.workspaces, state: t.state, log: t.log, described: make(map[string]mailsvc.WorkspaceInfo),
	}
	for i := range list {
		v.at[list[i].ID] = i
	}
	return v, nil
}

// mailTreeView is one listing of the workspaces, with each one's ancestors
// worked out, and its agent's records read, at most once.
type mailTreeView struct {
	list      []workspace.Workspace
	at        map[string]int // id -> index in list
	ancestors map[string][]string
	sessions  workspaceStore
	state     string
	log       *slog.Logger
	described map[string]mailsvc.WorkspaceInfo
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

// Describe is id's record, as far as it is shown, with how its agent runs.
func (v *mailTreeView) Describe(id string) (mailsvc.WorkspaceInfo, bool) {
	if got, ok := v.described[id]; ok {
		return got, true
	}
	i, ok := v.at[id]
	if !ok {
		return mailsvc.WorkspaceInfo{}, false
	}
	w := &v.list[i]
	info := mailsvc.WorkspaceInfo{Name: w.Name, Parent: w.Parent, Hidden: w.Hidden}
	v.describeAgent(id, &info)
	v.described[id] = info
	return info, true
}

// describeAgent fills in how id's agent runs, and whether it has ended for
// good. A workspace with no session record, or one that says nothing else, is
// claude's. A record that can't be read is marked Unreadable, so nothing is
// typed for it. A status that is missing or can't be read is not an end.
func (v *mailTreeView) describeAgent(id string, info *mailsvc.WorkspaceInfo) {
	info.Runner = mailsvc.RunnerClaude
	sess, err := v.sessions.Session(id)
	if err != nil {
		if !errors.Is(err, workspace.ErrNoSession) {
			info.Unreadable = true
			v.log.Error("reading the session record for the mail tree", "workspace", id, "error", err)
		}
		return
	}
	if sess.Kind != workspace.SessionRunner {
		return
	}
	info.Runner = cmp.Or(sess.Runner, workspace.RunnerWS)
	status, err := runner.FilesFor(v.state, id).ReadStatus()
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			v.log.Error("reading the runner status for the mail tree", "workspace", id, "error", err)
		}
		return
	}
	info.Ended = status.Exit != nil
}

// LoopRun is loopRun for the workspace id.
func (t mailTree) LoopRun(id string) bool {
	list, ok := t.list(id)
	if !ok {
		return false
	}
	i := slices.IndexFunc(list, func(ws workspace.Workspace) bool { return ws.ID == id })
	found, err := loopRun(loop.NewDataStore(t.state), &list[i])
	if err != nil {
		t.log.Error("reading the run mark for the mail tree", "workspace", id, "error", err)
	}
	return found
}

// loopRun is whether ws is a loop's run: a workspace with no parent and a run
// mark. A mark that can't be read counts, with its error: a loop run must not
// be taken for one that may ask the person.
func loopRun(data *loop.DataStore, ws *workspace.Workspace) (bool, error) {
	if ws.Parent != "" {
		return false, nil
	}
	_, found, err := data.ReadRunMark(ws.ID)
	if err != nil {
		return true, err
	}
	return found, nil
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
