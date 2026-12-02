package cli

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/spf13/cobra"

	"github.com/bobcob7/workspaces/internal/wiki"
	"github.com/bobcob7/workspaces/internal/wiki/convo"
	"github.com/bobcob7/workspaces/internal/wiki/hub"
	"github.com/bobcob7/workspaces/internal/wiki/projects"
	"github.com/bobcob7/workspaces/internal/wiki/search"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// The read operations of the wiki (ADR 0088), shared by ws wiki and ws
// machine wiki. Each returns the JSON object its command prints.

// parseScopeFlags parses the --scope flags. No flags means no scope filter.
func parseScopeFlags(names []string) ([]wiki.Scope, error) {
	scopes := make([]wiki.Scope, 0, len(names))
	for _, name := range names {
		s, err := wiki.ParseScope(name)
		if err != nil {
			return nil, wikiError(err)
		}
		scopes = append(scopes, s)
	}
	return scopes, nil
}

// wikiScopesJSON is ws wiki scopes and ws machine wiki scopes.
type wikiScopesJSON struct {
	Scopes   []wikiScopeJSON  `json:"scopes"`
	Project  *wikiProjectJSON `json:"project"`
	Warnings []string         `json:"warnings"`
}

func scopesWiki(ctx context.Context, h *hub.Hub, project projects.Resolved) (wikiScopesJSON, error) {
	statuses, warnings, err := h.Scopes(ctx)
	if err != nil {
		return wikiScopesJSON{}, wikiError(err)
	}
	out := make([]wikiScopeJSON, 0, len(statuses))
	for i := range statuses {
		out = append(out, scopeJSON(&statuses[i]))
	}
	return wikiScopesJSON{Scopes: out, Project: projectJSON(project), Warnings: emptySlice(warnings)}, nil
}

// wikiSearchOptions are the flags of search.
type wikiSearchOptions struct {
	scopes []string
	limit  int
	sort   string
}

// wikiSearchJSON is a search's result.
type wikiSearchJSON struct {
	Query     string             `json:"query"`
	Results   []wikiHitJSON      `json:"results"`
	Total     int                `json:"total"`
	Truncated bool               `json:"truncated"`
	Scopes    []wikiScopeRefJSON `json:"scopes"`
	Warnings  []string           `json:"warnings"`
}

type wikiHitJSON struct {
	Page       wikiPageJSON `json:"page"`
	Score      float64      `json:"score"`
	Snippet    string       `json:"snippet"`
	Highlights [][2]int     `json:"highlights"`
}

func searchWiki(ctx context.Context, h *hub.Hub, now time.Time, query string, opts *wikiSearchOptions) (wikiSearchJSON, error) {
	if err := checkWikiLimit(opts.limit, maxWikiSearchLimit); err != nil {
		return wikiSearchJSON{}, err
	}
	if !validSortKey(opts.sort) {
		return wikiSearchJSON{}, usageErrorf("--sort must be %s, not %q", wikiSortUsage, opts.sort)
	}
	scopes, err := parseScopeFlags(opts.scopes)
	if err != nil {
		return wikiSearchJSON{}, err
	}
	res, statuses, err := h.Search(ctx, query, scopes, search.Options{Limit: opts.limit, Sort: opts.sort, Now: now})
	if err != nil {
		return wikiSearchJSON{}, wikiError(err)
	}
	return wikiSearchJSON{
		Query:     query,
		Results:   hitsJSON(res.Hits),
		Total:     res.Total,
		Truncated: res.Total > len(res.Hits),
		Scopes:    scopeRefsJSON(statuses),
		Warnings:  emptySlice(res.Warnings),
	}, nil
}

func validSortKey(key string) bool {
	return slices.Contains([]string{"relevance", "updated", "title"}, key)
}

func hitsJSON(hits []search.Hit) []wikiHitJSON {
	out := make([]wikiHitJSON, 0, len(hits))
	for i := range hits {
		out = append(out, wikiHitJSON{
			Page:       wikiSummary(&hits[i].Summary),
			Score:      roundScore(hits[i].Score),
			Snippet:    hits[i].Snippet,
			Highlights: emptySlice(hits[i].Highlights),
		})
	}
	return out
}

// wikiListOptions are the flags of list.
type wikiListOptions struct {
	scopes []string
	prefix string
	tag    string
	limit  int
}

// wikiListJSON is a listing of pages in scope order, then by path.
type wikiListJSON struct {
	Pages     []wikiPageJSON     `json:"pages"`
	Truncated bool               `json:"truncated"`
	Scopes    []wikiScopeRefJSON `json:"scopes"`
	Warnings  []string           `json:"warnings"`
}

func listWiki(ctx context.Context, h *hub.Hub, opts *wikiListOptions) (wikiListJSON, error) {
	if err := checkWikiLimit(opts.limit, wikiListLimit); err != nil {
		return wikiListJSON{}, err
	}
	if opts.tag != "" && !wiki.ValidTag(opts.tag) {
		return wikiListJSON{}, newError(codeWikiInvalid, fmt.Errorf("tag %q is invalid: %w", opts.tag, wiki.ErrInvalid))
	}
	statuses, warnings, err := h.Scopes(ctx)
	if err != nil {
		return wikiListJSON{}, wikiError(err)
	}
	targets, err := listTargets(opts.scopes, statuses)
	if err != nil {
		return wikiListJSON{}, err
	}
	var pages []wiki.Summary
	truncated := false
	for _, s := range targets {
		found, more, pageWarnings, err := listScope(ctx, h, s, opts)
		if err != nil {
			return wikiListJSON{}, err
		}
		pages = append(pages, found...)
		warnings = append(warnings, pageWarnings...)
		truncated = truncated || more
	}
	if len(pages) > opts.limit {
		pages = pages[:opts.limit]
		truncated = true
	}
	return wikiListJSON{Pages: summariesJSON(pages), Truncated: truncated, Scopes: scopeRefsJSON(statuses), Warnings: emptySlice(warnings)}, nil
}

// listTargets are the scopes named by --scope, or else every visible scope
// that is reachable.
func listTargets(names []string, statuses []hub.ScopeStatus) ([]wiki.Scope, error) {
	if len(names) > 0 {
		return parseScopeFlags(names)
	}
	var scopes []wiki.Scope
	for i := range statuses {
		if statuses[i].Status == scopeStatusOK {
			scopes = append(scopes, statuses[i].Scope)
		}
	}
	return scopes, nil
}

// listScope is one page of listing from scope s, and whether more pages exist.
func listScope(ctx context.Context, h *hub.Hub, s wiki.Scope, opts *wikiListOptions) ([]wiki.Summary, bool, []string, error) {
	b, err := h.Backend(ctx, s)
	if err != nil {
		return nil, false, nil, wikiError(err)
	}
	res, err := b.List(ctx, wiki.ListOptions{Prefix: opts.prefix, Tag: opts.tag, Limit: opts.limit})
	if err != nil {
		return nil, false, nil, wikiError(fmt.Errorf("listing %s: %w", s, err))
	}
	return res.Pages, res.Next != "", res.Warnings, nil
}

func summariesJSON(summaries []wiki.Summary) []wikiPageJSON {
	out := make([]wikiPageJSON, 0, len(summaries))
	for i := range summaries {
		out = append(out, wikiSummary(&summaries[i]))
	}
	return out
}

// wikiShowJSON is a page with its body, its link counts and its conversations.
type wikiShowJSON struct {
	Page          wikiFullPageJSON       `json:"page"`
	Links         wikiLinksJSON          `json:"links"`
	Conversations []wikiConversationJSON `json:"conversations"`
	Warnings      []string               `json:"warnings"`
}

// wikiConversationJSON is a conversation that read or cited a page.
type wikiConversationJSON struct {
	Workspace   string   `json:"workspace"`
	Name        *string  `json:"name"`
	Environment *string  `json:"environment"`
	Actions     []string `json:"actions"`
	FirstAt     string   `json:"first_at"`
	LastAt      string   `json:"last_at"`
	Removed     bool     `json:"removed"`
}

func showWiki(ctx context.Context, h *hub.Hub, ref string) (wikiShowJSON, error) {
	_, page, warnings, err := h.ResolvePathOrRef(ctx, ref)
	if err != nil {
		return wikiShowJSON{}, wikiError(err)
	}
	counts, err := pageLinks(ctx, h, page)
	if err != nil {
		return wikiShowJSON{}, err
	}
	return wikiShowJSON{
		Page:          pageJSON(page, true),
		Links:         counts,
		Conversations: []wikiConversationJSON{},
		Warnings:      emptySlice(warnings),
	}, nil
}

// pageConversations is the conversations that read or cited page id, newest
// first, and the warnings with any from its record or the workspace list. A
// workspace that is gone is removed; its environment is never checked here.
func (a *App) pageConversations(id string, warnings []string) ([]wikiConversationJSON, []string) {
	links, linkWarnings, err := convo.ForPage(a.wikiLinksDir(), id)
	warnings = slices.Concat(warnings, linkWarnings)
	if err != nil {
		return []wikiConversationJSON{}, append(warnings, err.Error())
	}
	list, err := a.workspaces.List()
	if err != nil {
		warnings = append(warnings, fmt.Sprintf("listing workspaces for conversations: %v", err))
	}
	rows := convo.Conversations(links)
	out := make([]wikiConversationJSON, 0, len(rows))
	for i := range rows {
		out = append(out, conversationOfPage(&rows[i], list, err == nil))
	}
	return out, emptySlice(warnings)
}

// conversationOfPage is row as show prints it. removed is set only when the
// list was read, for a workspace on this machine that is no longer listed.
func conversationOfPage(row *convo.Conversation, list []workspace.Workspace, listed bool) wikiConversationJSON {
	removed := listed && row.Environment == nil && workspaceByID(list, row.Workspace).ID == ""
	return wikiConversationJSON{
		Workspace: row.Workspace, Name: row.Name, Environment: row.Environment, Actions: row.Actions,
		FirstAt: wikiTime(row.FirstAt), LastAt: wikiTime(row.LastAt), Removed: removed,
	}
}

// pageLinks counts the links out of page and into it.
func pageLinks(ctx context.Context, h *hub.Hub, page *wiki.Page) (wikiLinksJSON, error) {
	out, err := h.Outgoing(ctx, page)
	if err != nil {
		return wikiLinksJSON{}, wikiError(err)
	}
	backlinks, err := h.Backlinks(ctx, page)
	if err != nil {
		return wikiLinksJSON{}, wikiError(err)
	}
	return linksOf(out, backlinks), nil
}

// projectResultJSON is a workspace's effective project, as ws machine wiki
// project prints it.
type projectResultJSON struct {
	Project  *wikiProjectJSON `json:"project"`
	Warnings []string         `json:"warnings"`
}

// newWikiScopesCmd is ws wiki scopes.
func (a *App) newWikiScopesCmd() *cobra.Command {
	var workspaceID string
	cmd := &cobra.Command{
		Use:   "scopes [--workspace <id>]",
		Short: "List the wiki's scopes, with their status and page counts",
		Args:  noArgs,
		RunE: runE(a.withConfig(func(cmd *cobra.Command, _ []string) error {
			h, project, err := a.personWiki(workspaceID)
			if err != nil {
				return err
			}
			out, err := scopesWiki(cmd.Context(), h, project)
			if err != nil {
				return err
			}
			return a.writeJSON(out)
		})),
	}
	cmd.Flags().StringVar(&workspaceID, "workspace", "", "add this workspace's repos and project to the visible scopes")
	return cmd
}

// newWikiListCmd is ws wiki list.
func (a *App) newWikiListCmd() *cobra.Command {
	var opts wikiListOptions
	var workspaceID string
	cmd := &cobra.Command{
		Use:   "list [--scope <s>]... [--prefix <p>] [--tag <t>] [--limit <n>] [--workspace <id>]",
		Short: "List pages, by scope and then path",
		Args:  noArgs,
		RunE: runE(a.withConfig(func(cmd *cobra.Command, _ []string) error {
			h, _, err := a.personWiki(workspaceID)
			if err != nil {
				return err
			}
			out, err := listWiki(cmd.Context(), h, &opts)
			if err != nil {
				return err
			}
			return a.writeJSON(out)
		})),
	}
	addWikiListFlags(cmd, &opts)
	cmd.Flags().StringVar(&workspaceID, "workspace", "", "add this workspace's repos and project to the visible scopes")
	return cmd
}

// addWikiListFlags adds the flags list and ws machine wiki list share.
func addWikiListFlags(cmd *cobra.Command, opts *wikiListOptions) {
	cmd.Flags().StringArrayVar(&opts.scopes, "scope", nil, "only pages of this scope; repeat for several")
	cmd.Flags().StringVar(&opts.prefix, "prefix", "", "only pages whose path starts with this")
	cmd.Flags().StringVar(&opts.tag, "tag", "", "only pages with this tag")
	cmd.Flags().IntVar(&opts.limit, "limit", wikiListLimit, "how many pages to list, from 1 to 1000")
}

// newWikiSearchCmd is ws wiki search.
func (a *App) newWikiSearchCmd() *cobra.Command {
	var opts wikiSearchOptions
	var workspaceID string
	cmd := &cobra.Command{
		Use:   "search <QUERY> [--scope <s>]... [--limit <n>] [--sort relevance|updated|title] [--workspace <id>]",
		Short: "Search the wiki's pages",
		Args:  artifactArgs(1, "a query"),
		RunE: runE(a.withConfig(func(cmd *cobra.Command, args []string) error {
			h, _, err := a.personWiki(workspaceID)
			if err != nil {
				return err
			}
			out, err := searchWiki(cmd.Context(), h, a.now(), args[0], &opts)
			if err != nil {
				return err
			}
			return a.writeJSON(out)
		})),
	}
	addWikiSearchFlags(cmd, &opts)
	cmd.Flags().StringVar(&workspaceID, "workspace", "", "add this workspace's repos and project to the visible scopes")
	return cmd
}

// addWikiSearchFlags adds the flags search and ws machine wiki search share.
func addWikiSearchFlags(cmd *cobra.Command, opts *wikiSearchOptions) {
	cmd.Flags().StringArrayVar(&opts.scopes, "scope", nil, "only search this scope; repeat for several")
	cmd.Flags().IntVar(&opts.limit, "limit", wikiSearchLimit, "how many results to return, from 1 to 200")
	cmd.Flags().StringVar(&opts.sort, "sort", "relevance", "order results by relevance, updated (newest first) or title")
}

// newWikiShowCmd is ws wiki show.
func (a *App) newWikiShowCmd() *cobra.Command {
	var workspaceID string
	cmd := &cobra.Command{
		Use:   "show <REF> [--workspace <id>]",
		Short: "Show a page with its body and links",
		Args:  artifactArgs(1, "a page reference"),
		RunE: runE(a.withConfig(func(cmd *cobra.Command, args []string) error {
			h, _, err := a.personWiki(workspaceID)
			if err != nil {
				return err
			}
			out, err := showWiki(cmd.Context(), h, args[0])
			if err != nil {
				return err
			}
			out.Conversations, out.Warnings = a.pageConversations(out.Page.ID, out.Warnings)
			return a.writeJSON(out)
		})),
	}
	cmd.Flags().StringVar(&workspaceID, "workspace", "", "add this workspace's repos and project to the visible scopes")
	return cmd
}
