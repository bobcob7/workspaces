package cli

import (
	"context"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/bobcob7/workspaces/internal/config"
	"github.com/bobcob7/workspaces/internal/wiki"
	"github.com/bobcob7/workspaces/internal/wiki/global"
	"github.com/bobcob7/workspaces/internal/wiki/hub"
	"github.com/bobcob7/workspaces/internal/wiki/links"
	"github.com/bobcob7/workspaces/internal/wiki/projects"
	"github.com/bobcob7/workspaces/internal/wiki/search"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// wikiTokenEnv names the global wiki's bearer token: the environment first, then secrets.env (W14).
const wikiTokenEnv = "WIKI_GLOBAL_TOKEN" //nolint:gosec // G101: the name of the variable, not a credential.

const (
	projectSourceNone  = "none"
	scopeStatusOK      = "ok"
	wikiSortUsage      = "relevance, updated or title"
	wikiSearchLimit    = 20
	maxWikiSearchLimit = 200
	wikiListLimit      = 1000
	scoreScale         = 10000
)

// newWikiCmd is ws wiki, for people and the desktop app (ADR 0088). It is
// hidden from ws --help, and it acts as a person (W8).
func (a *App) newWikiCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:    "wiki <OP>",
		Short:  "Read and search the wiki, for people and the desktop app",
		Hidden: true,
		Args:   knownOperation,
		RunE: runE(func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		}),
	}
	cmd.AddCommand(
		a.newWikiScopesCmd(),
		a.newWikiListCmd(),
		a.newWikiSearchCmd(),
		a.newWikiShowCmd(),
		a.newWikiPutCmd(),
		a.newWikiMvCmd(),
		a.newWikiRmCmd(),
		a.newWikiLinksCmd(),
		a.newWikiGraphCmd(),
		a.newWikiCheckCmd(),
		a.newWikiImportOutlineCmd(),
		a.newWikiProjectCmd(),
		a.newWikiConversationsCmd(),
		a.newWikiCiteCmd(),
		a.newWikiScanCmd(),
		a.newWikiServeCmd(),
		a.newWikiSyncCmd(),
	)
	return cmd
}

// wikiHub is the hub for caller, over the wiki directory of the config and,
// when [wiki.global] names a server, the global scope (ADR 0088).
func (a *App) wikiHub(caller hub.Caller) *hub.Hub {
	caller.Remote = caller.Remote || a.environment != ""
	cfg := hub.Config{WikiDir: a.paths.Wiki, Now: a.now, Log: a.log}
	if !a.config.Wiki.Global.Enabled() {
		return hub.New(cfg, caller)
	}
	backend, err := a.globalBackend()
	if err != nil {
		cfg.Global = failedGlobal{err: err}
		return hub.New(cfg, caller)
	}
	cfg.Global = backend
	cfg.GlobalSkip = backend.RecentFailure
	return hub.New(cfg, caller)
}

// globalBackend is the global scope's backend from [wiki.global], which must be
// enabled. A bad table or secret is config_invalid.
func (a *App) globalBackend() (*global.Backend, error) {
	g := &a.config.Wiki.Global
	if err := g.Check(a.paths.Root); err != nil {
		return nil, newError(codeConfigInvalid, err)
	}
	token, err := a.globalToken()
	if err != nil {
		return nil, err
	}
	client, err := global.NewClient(a.globalClientOptions(g, token))
	if err != nil {
		return nil, err
	}
	var cache *global.Cache
	if g.CacheOn() {
		cache, err = global.OpenCache(filepath.Join(a.paths.Wiki, "cache", "global"), a.now)
		if err != nil {
			return nil, err
		}
	}
	return global.NewBackend(client, cache, a.log), nil
}

// globalToken is the bearer token from the environment, else from secrets.env.
func (a *App) globalToken() (string, error) {
	if token := envValue(a.environ, wikiTokenEnv); token != "" {
		return token, nil
	}
	secrets, _, err := config.ReadSecrets(a.paths.Root)
	if err != nil {
		return "", newError(codeConfigInvalid, err)
	}
	return secrets[wikiTokenEnv], nil
}

// globalClientOptions are the client's options from [wiki.global] and token.
func (a *App) globalClientOptions(g *config.WikiGlobal, token string) global.ClientOptions {
	return global.ClientOptions{
		URL:      g.URL,
		CAFile:   a.configFile(g, g.CAFile),
		CertFile: a.configFile(g, g.CertFile),
		KeyFile:  a.configFile(g, g.KeyFile),
		Token:    token,
		Timeout:  g.RequestTimeout(),
	}
}

// configFile is file as a path, relative names under the config dir; "" stays "".
func (a *App) configFile(g *config.WikiGlobal, file string) string {
	if file == "" {
		return ""
	}
	return g.Path(a.paths.Root, file)
}

// failedGlobal stands in for a global scope whose [wiki.global] can't be used:
// every operation fails with its error.
type failedGlobal struct {
	err error
}

// Scope is the global scope.
func (failedGlobal) Scope() wiki.Scope {
	return wiki.Scope{Kind: wiki.KindGlobal}
}

// Get fails.
func (f failedGlobal) Get(context.Context, wiki.PageRef) (*wiki.Page, error) {
	return nil, f.err
}

// List fails.
func (f failedGlobal) List(context.Context, wiki.ListOptions) (wiki.ListResult, error) {
	return wiki.ListResult{}, f.err
}

// Put fails.
func (f failedGlobal) Put(context.Context, *wiki.PutRequest) (*wiki.PutResult, error) {
	return nil, f.err
}

// Move fails.
func (f failedGlobal) Move(context.Context, *wiki.MoveRequest) (*wiki.MoveResult, error) {
	return nil, f.err
}

// Delete fails.
func (f failedGlobal) Delete(context.Context, string, string) (*wiki.DeleteResult, error) {
	return nil, f.err
}

// Search fails.
func (f failedGlobal) Search(context.Context, search.Node, search.Options) (*search.Result, error) {
	return nil, f.err
}

// Outgoing fails.
func (f failedGlobal) Outgoing(context.Context, string) ([]links.Raw, error) {
	return nil, f.err
}

// Backlinks fails.
func (f failedGlobal) Backlinks(context.Context, wiki.Summary) ([]links.BacklinkEdge, error) {
	return nil, f.err
}

// Table is empty: no link resolves into a scope that can't be read.
func (failedGlobal) Table(context.Context) (links.Table, error) {
	return noTable{}, nil
}

// Graph fails.
func (f failedGlobal) Graph(context.Context, links.GraphOptions) (*links.Graph, error) {
	return nil, f.err
}

// noTable resolves no links.
type noTable struct{}

// ByID finds nothing.
func (noTable) ByID(string) (wiki.Summary, bool) {
	return wiki.Summary{}, false
}

// ByPath finds nothing.
func (noTable) ByPath(string) (wiki.Summary, bool) {
	return wiki.Summary{}, false
}

// ByAlias finds nothing.
func (noTable) ByAlias(string) (wiki.Summary, bool) {
	return wiki.Summary{}, false
}

// ByTitle finds nothing.
func (noTable) ByTitle(string) []wiki.Summary {
	return nil
}

// wikiCallerFor is the caller working in workspace id: its record, and its
// effective project (ADR 0088).
func (a *App) wikiCallerFor(list []workspace.Workspace, id string) (hub.Caller, projects.Resolved, error) {
	resolved, err := projects.Effective(a.paths.State, id, parentOf(list))
	if err != nil {
		return hub.Caller{}, projects.Resolved{}, fmt.Errorf("reading the project of %s: %w", id, err)
	}
	ws := workspaceByID(list, id)
	caller := hub.Caller{Project: resolved.Project}
	if ws.ID != "" {
		caller.Workspace = &ws
	}
	return caller, resolved, nil
}

// parentOf is the parent workspace of each workspace in list.
func parentOf(list []workspace.Workspace) func(string) string {
	return func(id string) string {
		return workspaceByID(list, id).Parent
	}
}

// personWiki is the hub a person's wiki command reads: every project, plus
// the repos and project of workspace when one is named (--workspace).
func (a *App) personWiki(workspaceID string) (*hub.Hub, projects.Resolved, error) {
	if workspaceID == "" {
		return a.wikiHub(hub.Caller{Person: true}), projects.Resolved{Source: projectSourceNone}, nil
	}
	list, err := a.workspaces.List()
	if err != nil {
		return nil, projects.Resolved{}, fmt.Errorf("listing workspaces: %w", err)
	}
	if workspaceByID(list, workspaceID).ID == "" {
		return nil, projects.Resolved{}, newError(codeWorkspaceNotFound, fmt.Errorf("no workspace %s", workspaceID))
	}
	caller, resolved, err := a.wikiCallerFor(list, workspaceID)
	if err != nil {
		return nil, projects.Resolved{}, err
	}
	caller.Person = true
	return a.wikiHub(caller), resolved, nil
}

// wikiError gives a wiki failure its ws error code (ADR 0088). Other errors
// are returned as they are, which asCLIError makes internal.
func wikiError(err error) error {
	if err == nil {
		return nil
	}
	if pe, ok := errors.AsType[*search.ParseError](err); ok {
		return &cliError{code: codeWikiInvalid, err: err, details: map[string]any{"column": pe.Column}}
	}
	if fe, ok := errors.AsType[*wiki.ForbiddenError](err); ok {
		return &cliError{code: codeWikiForbidden, err: err, details: map[string]any{"reason": fe.Reason}}
	}
	if ue, ok := errors.AsType[*wiki.UnreachableError](err); ok {
		return &cliError{code: codeWikiUnreachable, err: err, details: map[string]any{"reason": ue.Reason, "endpoint": stringOrNil(ue.Endpoint)}}
	}
	if nf, ok := errors.AsType[*wiki.NotFoundError](err); ok {
		return &cliError{code: codeWikiUnknown, err: err, details: map[string]any{"ref": nf.Ref, "scopes": nf.Scopes}}
	}
	if ee, ok := errors.AsType[*wiki.ExistsError](err); ok {
		return &cliError{code: codeWikiExists, err: err, details: map[string]any{"id": ee.ID}}
	}
	if ce, ok := errors.AsType[*wiki.ConflictError](err); ok {
		return &cliError{code: codeWikiConflict, err: err, details: map[string]any{"etag": stringOrNil(ce.ETag), "reason": ce.Reason}}
	}
	return wikiSentinelError(err)
}

// wikiSentinelError gives a bare wiki sentinel its code, and other errors
// are returned as they are.
func wikiSentinelError(err error) error {
	switch {
	case errors.Is(err, wiki.ErrInvalid):
		return newError(codeWikiInvalid, err)
	case errors.Is(err, wiki.ErrNotFound):
		return newError(codeWikiUnknown, err)
	case errors.Is(err, wiki.ErrExists):
		return newError(codeWikiExists, err)
	case errors.Is(err, wiki.ErrConflict):
		return newError(codeWikiConflict, err)
	case errors.Is(err, wiki.ErrFull):
		return newError(codeWikiFull, err)
	}
	return err
}

// wikiTime is t as RFC 3339 in UTC, to the second.
func wikiTime(t time.Time) string {
	return t.UTC().Truncate(time.Second).Format(time.RFC3339)
}

// stringOrNil is s, or nil when s is empty.
func stringOrNil(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// emptySlice is s, or an empty slice when s is nil, so JSON shows [].
func emptySlice[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// wikiPageJSON is a page without its body, as lists and results show it.
type wikiPageJSON struct {
	ID            string   `json:"id"`
	IDProvisional bool     `json:"id_provisional"`
	Scope         string   `json:"scope"`
	Path          string   `json:"path"`
	Ref           string   `json:"ref"`
	Title         string   `json:"title"`
	Tags          []string `json:"tags"`
	UpdatedAt     string   `json:"updated_at"`
	ETag          string   `json:"etag"`
	Size          int64    `json:"size"`
	Stale         bool     `json:"stale"`
}

func wikiSummary(s *wiki.Summary) wikiPageJSON {
	return wikiPageJSON{
		ID:            s.ID,
		IDProvisional: s.IDProvisional,
		Scope:         s.Scope.String(),
		Path:          s.Path,
		Ref:           s.Ref(),
		Title:         s.Title,
		Tags:          emptySlice(s.Tags),
		UpdatedAt:     wikiTime(s.UpdatedAt),
		ETag:          s.ETag,
		Size:          s.Size,
		Stale:         s.Stale,
	}
}

// wikiFullPageJSON is a page with its front matter, and its body when asked.
type wikiFullPageJSON struct {
	wikiPageJSON
	Aliases     []string       `json:"aliases"`
	Frontmatter map[string]any `json:"frontmatter"`
	CreatedAt   string         `json:"created_at"`
	Body        *string        `json:"body"`
}

func pageJSON(p *wiki.Page, withBody bool) wikiFullPageJSON {
	out := wikiFullPageJSON{
		wikiPageJSON: wikiSummary(summaryOf(p)),
		Aliases:      emptySlice(p.Aliases),
		Frontmatter:  frontmatterOf(p.Extra),
		CreatedAt:    wikiTime(p.CreatedAt),
	}
	if withBody {
		out.Body = &p.Body
	}
	return out
}

// summaryOf is p's summary, as a value wikiSummary can take a pointer to.
func summaryOf(p *wiki.Page) *wiki.Summary {
	s := p.Summary()
	return &s
}

// frontmatterOf is the page's extra front matter, or an empty object.
func frontmatterOf(extra map[string]any) map[string]any {
	if extra == nil {
		return map[string]any{}
	}
	return extra
}

// wikiLinksJSON counts a page's links: outgoing, of them broken, and the
// links into it.
type wikiLinksJSON struct {
	Outgoing  int `json:"outgoing"`
	Broken    int `json:"broken"`
	Backlinks int `json:"backlinks"`
}

func linksOf(out []links.Resolved, backlinks []links.BacklinkEdge) wikiLinksJSON {
	counts := wikiLinksJSON{Outgoing: len(out), Backlinks: len(backlinks)}
	for i := range out {
		if out[i].Status == links.StatusBroken {
			counts.Broken++
		}
	}
	return counts
}

// wikiScopeJSON is one scope as ws wiki scopes shows it.
type wikiScopeJSON struct {
	Scope    string  `json:"scope"`
	Kind     string  `json:"kind"`
	Writable bool    `json:"writable"`
	Status   string  `json:"status"`
	Pages    int     `json:"pages"`
	Dir      *string `json:"dir"`
	CachedAt *string `json:"cached_at"`
	Reason   *string `json:"reason"`
}

func scopeJSON(st *hub.ScopeStatus) wikiScopeJSON {
	out := wikiScopeJSON{
		Scope:    st.Scope.String(),
		Kind:     string(st.Scope.Kind),
		Writable: st.Writable,
		Status:   st.Status,
		Pages:    st.Pages,
		Dir:      stringOrNil(st.Dir),
		Reason:   stringOrNil(st.Reason),
	}
	if st.CachedAt != nil {
		at := wikiTime(*st.CachedAt)
		out.CachedAt = &at
	}
	return out
}

// wikiScopeRefJSON is a scope a read reached, and its status.
type wikiScopeRefJSON struct {
	Scope  string  `json:"scope"`
	Status string  `json:"status"`
	Reason *string `json:"reason"`
}

func scopeRefsJSON(statuses []hub.ScopeStatus) []wikiScopeRefJSON {
	out := make([]wikiScopeRefJSON, 0, len(statuses))
	for i := range statuses {
		out = append(out, wikiScopeRefJSON{
			Scope:  statuses[i].Scope.String(),
			Status: statuses[i].Status,
			Reason: stringOrNil(statuses[i].Reason),
		})
	}
	return out
}

// wikiProjectJSON is a workspace's effective project and where it came from.
type wikiProjectJSON struct {
	Name   string  `json:"name"`
	Source string  `json:"source"`
	From   *string `json:"from"`
}

// projectJSON is the project, or nil when the workspace has none.
func projectJSON(r projects.Resolved) *wikiProjectJSON {
	if r.Source == projectSourceNone {
		return nil
	}
	return &wikiProjectJSON{Name: r.Project, Source: r.Source, From: stringOrNil(r.From)}
}

// roundScore rounds a 0-1 score to four places (W16).
func roundScore(score float64) float64 {
	return math.Round(score*scoreScale) / scoreScale
}

// checkWikiLimit is an error unless limit is from 1 to max.
func checkWikiLimit(limit, maxLimit int) error {
	if limit < 1 || limit > maxLimit {
		return usageErrorf("--limit must be from 1 to %d, not %d", maxLimit, limit)
	}
	return nil
}
