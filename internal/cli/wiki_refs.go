package cli

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/bobcob7/workspaces/internal/wiki"
	"github.com/bobcob7/workspaces/internal/wiki/convo"
	"github.com/bobcob7/workspaces/internal/wiki/hub"
	"github.com/bobcob7/workspaces/internal/workspace"
)

const (
	// maxWikiCite is the most references one ws wiki cite takes.
	maxWikiCite = 100
	// maxConversationPages is the most pages ws wiki conversations lists.
	maxConversationPages = 200
	// reasonNotFound and reasonUnreachable explain a skipped cite.
	reasonNotFound    = "not_found"
	reasonUnreachable = "unreachable"
)

// wikiLinksDir is the directory of the conversation records (W21).
func (a *App) wikiLinksDir() string {
	return filepath.Join(a.paths.Wiki, "links")
}

// wikiHints appends the hint line for the @wiki: references in the prompt, the
// first argument when it isn't a flag (ADR 0088). Each reference must resolve
// (wiki_unknown) before anything is created; a global reference while global is
// unreachable is allowed with a warning. It returns the pages resolved.
func (a *App) wikiHints(ctx context.Context, args []string) ([]string, []convo.PageInfo, error) {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return args, nil, nil
	}
	refs := wiki.FindRefs(args[0])
	if len(refs) == 0 {
		return args, nil, nil
	}
	h, err := a.promptWikiHub()
	if err != nil {
		return nil, nil, err
	}
	pages, err := a.resolvePromptRefs(ctx, h, refs)
	if err != nil {
		return nil, nil, err
	}
	prompt, _ := wiki.AppendHint(args[0])
	return slices.Concat([]string{prompt}, args[1:]), pages, nil
}

// promptWikiHub is the hub a prompt's references resolve in: the agent's when
// this runs inside a workspace, else a person's (the child doesn't exist yet,
// so its visibility is approximated by the caller's).
func (a *App) promptWikiHub() (*hub.Hub, error) {
	id, err := a.enclosingOr("")
	if err != nil {
		return nil, err
	}
	if id == "" {
		return a.wikiHub(hub.Caller{Person: true}), nil
	}
	m, err := a.agentWikiOf()
	if err != nil {
		return nil, err
	}
	return m.hub, nil
}

// resolvePromptRefs resolves refs in h, in order. The first that doesn't
// resolve is returned as its wiki error.
func (a *App) resolvePromptRefs(ctx context.Context, h *hub.Hub, refs []wiki.Ref) ([]convo.PageInfo, error) {
	pages := make([]convo.PageInfo, 0, len(refs))
	for _, ref := range refs {
		_, page, warnings, err := h.Resolve(ctx, ref)
		if isGlobalUnreachable(ref, err) {
			a.warned = append(a.warned, fmt.Sprintf("%s: global wiki unreachable; the reference is not checked", ref))
			continue
		}
		if err != nil {
			return nil, wikiError(err)
		}
		a.warned = append(a.warned, warnings...)
		pages = append(pages, pageInfoOf(page))
	}
	return pages, nil
}

// isGlobalUnreachable reports whether err is a global reference's scope being
// unreachable.
func isGlobalUnreachable(ref wiki.Ref, err error) bool {
	if _, ok := errors.AsType[*wiki.UnreachableError](err); !ok {
		return false
	}
	return ref.Scope != nil && ref.Scope.Kind == wiki.KindGlobal
}

// pageInfoOf is the record's view of page p.
func pageInfoOf(p *wiki.Page) convo.PageInfo {
	return convo.PageInfo{ID: p.ID, Scope: p.Scope.String(), Path: p.Path, Title: p.Title}
}

// startingCiting is the workspace a new local workspace's citations are
// recorded for: its name, and its tree's root.
func (a *App) startingCiting(ws *workspace.Workspace) citingWorkspace {
	name, root := ws.Name, ws.ID
	if name == "" {
		name = ws.ID
	}
	if ws.Parent != "" {
		root = a.rootOf(ws.Parent)
	}
	return citingWorkspace{id: ws.ID, name: name, root: root}
}

// wikiLink is a link of action by workspace w, now.
func (a *App) wikiLink(w citingWorkspace, action string) *convo.NewLink {
	return &convo.NewLink{Workspace: w.id, Name: w.name, Root: w.root, Environment: w.environment, Action: action, At: a.now()}
}

// recordWikiLink records link on page p. A failure is a warning, never a
// failed command (ADR 0084's rule, kept for the wiki).
func (a *App) recordWikiLink(ctx context.Context, p convo.PageInfo, link *convo.NewLink) error {
	err := convo.Record(ctx, a.wikiLinksDir(), p, *link)
	if err != nil {
		a.warned = append(a.warned, fmt.Sprintf("%s: link not recorded: %v", p.ID, err))
	}
	return err
}

// recordWikiCited records the pages a new workspace's prompt names, as cited
// by that workspace.
func (a *App) recordWikiCited(ctx context.Context, ws *workspace.Workspace, pages []convo.PageInfo) {
	if len(pages) == 0 {
		return
	}
	w := a.startingCiting(ws)
	for _, p := range pages {
		_ = a.recordWikiLink(ctx, p, a.wikiLink(w, convo.ActionCited))
	}
}

// recordWikiRead records that the workspace id read page (ws machine wiki get).
func (a *App) recordWikiRead(ctx context.Context, id string, page *wiki.Page) {
	w, err := a.citingLocal(id)
	if err != nil {
		a.warned = append(a.warned, fmt.Sprintf("%s: read not recorded: %v", page.ID, err))
		return
	}
	_ = a.recordWikiLink(ctx, pageInfoOf(page), a.wikiLink(w, convo.ActionRead))
}

// wikiPageRefJSON is a page as conversations and cite name it.
type wikiPageRefJSON struct {
	ID    string `json:"id"`
	Scope string `json:"scope"`
	Path  string `json:"path"`
	Title string `json:"title"`
	Ref   string `json:"ref"`
}

func pageRefJSON(p convo.PageInfo) wikiPageRefJSON {
	return wikiPageRefJSON{ID: p.ID, Scope: p.Scope, Path: p.Path, Title: p.Title, Ref: "@wiki:" + p.Scope + "/" + p.Path}
}

// wikiConversationPageJSON is a page a workspace read or cited.
type wikiConversationPageJSON struct {
	Page    wikiPageRefJSON `json:"page"`
	Actions []string        `json:"actions"`
	FirstAt string          `json:"first_at"`
	LastAt  string          `json:"last_at"`
}

// wikiConversationsJSON is ws wiki conversations' output.
type wikiConversationsJSON struct {
	Pages    []wikiConversationPageJSON `json:"pages"`
	Warnings []string                   `json:"warnings"`
}

// newWikiConversationsCmd is ws wiki conversations.
func (a *App) newWikiConversationsCmd() *cobra.Command {
	var workspaceID string
	cmd := &cobra.Command{
		Use:   "conversations --workspace <id>",
		Short: "List the pages a workspace's agent read or cited, latest first",
		Args:  noArgs,
		RunE: runE(a.withConfig(func(_ *cobra.Command, _ []string) error {
			out, err := a.conversationsOf(workspaceID)
			if err != nil {
				return err
			}
			return a.writeJSON(out)
		})),
	}
	cmd.Flags().StringVar(&workspaceID, "workspace", "", "the workspace whose pages to list")
	return cmd
}

// conversationsOf is the pages workspace id read or cited, newest first, at
// most maxConversationPages of them.
func (a *App) conversationsOf(id string) (wikiConversationsJSON, error) {
	if id == "" {
		return wikiConversationsJSON{}, usageErrorf("--workspace is required")
	}
	if _, err := a.citingLocal(id); err != nil {
		return wikiConversationsJSON{}, err
	}
	found, warnings, err := convo.ForWorkspace(a.wikiLinksDir(), id)
	if err != nil {
		return wikiConversationsJSON{}, err
	}
	if len(found) > maxConversationPages {
		warnings = append(warnings, fmt.Sprintf("only the newest %d pages are listed", maxConversationPages))
		found = found[:maxConversationPages]
	}
	out := wikiConversationsJSON{Pages: make([]wikiConversationPageJSON, 0, len(found))}
	for i := range found {
		row := convo.Conversations(found[i].Links)[0]
		out.Pages = append(out.Pages, wikiConversationPageJSON{
			Page: pageRefJSON(found[i].Page), Actions: row.Actions,
			FirstAt: wikiTime(row.FirstAt), LastAt: wikiTime(row.LastAt),
		})
	}
	out.Warnings = emptySlice(slices.Concat(warnings, a.warnings()))
	return out, nil
}

// wikiCiteJSON is ws wiki cite's output.
type wikiCiteJSON struct {
	Recorded int               `json:"recorded"`
	Skipped  []wikiSkippedJSON `json:"skipped"`
	Warnings []string          `json:"warnings"`
}

// wikiSkippedJSON is a reference cite didn't record, and why.
type wikiSkippedJSON struct {
	Ref    string `json:"ref"`
	Reason string `json:"reason"`
}

// newWikiCiteCmd is ws wiki cite, which the desktop's reply box runs after a
// reply names wiki pages (ADR 0088).
func (a *App) newWikiCiteCmd() *cobra.Command {
	var workspaceID string
	cmd := &cobra.Command{
		Use:   "cite <REF>... --workspace <id>",
		Short: "Record that a person named wiki pages to an agent",
		Args:  atLeastOneArg("a page reference"),
		RunE: runE(a.withConfig(func(cmd *cobra.Command, args []string) error {
			out, err := a.citeWiki(cmd.Context(), workspaceID, args)
			if err != nil {
				return err
			}
			return a.writeJSON(out)
		})),
	}
	cmd.Flags().StringVar(&workspaceID, "workspace", "", "the workspace whose agent the references were sent to")
	return cmd
}

// citeWiki records args as cited by workspace id. A reference that names no page
// is skipped, and the others are recorded.
func (a *App) citeWiki(ctx context.Context, id string, args []string) (wikiCiteJSON, error) {
	if id == "" {
		return wikiCiteJSON{}, usageErrorf("--workspace is required")
	}
	refs, err := parseWikiRefs(args)
	if err != nil {
		return wikiCiteJSON{}, err
	}
	w, err := a.citingLocal(id)
	if err != nil {
		return wikiCiteJSON{}, err
	}
	h, _, err := a.personWiki(id)
	if err != nil {
		return wikiCiteJSON{}, err
	}
	out := wikiCiteJSON{Skipped: []wikiSkippedJSON{}}
	for _, ref := range refs {
		if err := a.citeOne(ctx, h, w, ref, &out); err != nil {
			return wikiCiteJSON{}, err
		}
	}
	out.Warnings = emptySlice(a.warnings())
	return out, nil
}

// citeOne records ref as cited by w, or adds it to out's skipped list.
func (a *App) citeOne(ctx context.Context, h *hub.Hub, w citingWorkspace, ref wiki.Ref, out *wikiCiteJSON) error {
	_, page, warnings, err := h.Resolve(ctx, ref)
	a.warned = append(a.warned, warnings...)
	if reason := skipReason(err); reason != "" {
		out.Skipped = append(out.Skipped, wikiSkippedJSON{Ref: ref.String(), Reason: reason})
		return nil
	}
	if err != nil {
		return wikiError(err)
	}
	if a.recordWikiLink(ctx, pageInfoOf(page), a.wikiLink(w, convo.ActionCited)) == nil {
		out.Recorded++
	}
	return nil
}

// isUnreachable reports whether err is a scope that can't be reached.
func isUnreachable(err error) bool {
	_, ok := errors.AsType[*wiki.UnreachableError](err)
	return ok
}

// skipReason is why a cite skips a reference whose resolution failed, or ""
// when it doesn't skip it.
func skipReason(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, wiki.ErrNotFound):
		return reasonNotFound
	case isUnreachable(err):
		return reasonUnreachable
	}
	return ""
}

// parseWikiRefs parses args, dropping repeats, and checks the count.
func parseWikiRefs(args []string) ([]wiki.Ref, error) {
	if len(args) > maxWikiCite {
		return nil, usageErrorf("ws wiki cite takes at most %d references, not %d", maxWikiCite, len(args))
	}
	seen := make(map[string]bool, len(args))
	refs := make([]wiki.Ref, 0, len(args))
	for _, arg := range args {
		ref, err := wiki.ParseRef(arg)
		if err != nil {
			return nil, wikiError(err)
		}
		if seen[ref.String()] {
			continue
		}
		seen[ref.String()] = true
		refs = append(refs, ref)
	}
	return refs, nil
}
