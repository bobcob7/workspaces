package global

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/bobcob7/workspaces/internal/wiki"
	"github.com/bobcob7/workspaces/internal/wiki/links"
	"github.com/bobcob7/workspaces/internal/wiki/search"
	"github.com/bobcob7/workspaces/internal/wiki/wikihttp"
)

const (
	maxChangeLimit      = 1000
	reasonRecentFailure = "recent_failure"
)

// Backend is the global scope: the client with the cache behind it. Reads
// dial first and fall back to the cache, marked stale. Writes dial only (W15).
type Backend struct {
	client  *Client
	cache   *Cache // nil when the cache is off
	log     *slog.Logger
	offline bool // reads use the cache only; set by CacheOnly
}

// SyncResult is what ws wiki sync did.
type SyncResult struct {
	Fetched  int
	Removed  int
	Pages    int
	Bytes    int64
	Since    string
	Warnings []string
}

// NewBackend returns the global backend over client, with cache (nil for none) and log.
func NewBackend(client *Client, cache *Cache, log *slog.Logger) *Backend {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Backend{client: client, cache: cache, log: log}
}

// RecentFailure is true within 60 s of a failed dial (see Cache.RecentFailure).
func (b *Backend) RecentFailure() bool {
	return b.cache != nil && b.cache.RecentFailure()
}

// CacheOnly is b answering reads from its cache without dialing, for
// cross-scope reads while the failure window is open. Nil without a cache.
func (b *Backend) CacheOnly() *Backend {
	if b.cache == nil {
		return nil
	}
	offline := *b
	offline.offline = true
	return &offline
}

func recentFailure() error {
	return &wiki.UnreachableError{Reason: reasonRecentFailure}
}

// Scope is the global scope.
func (*Backend) Scope() wiki.Scope {
	return globalScope()
}

// Get is the page with ref.ID, or the page at ref.Path, from the server or the cache.
func (b *Backend) Get(ctx context.Context, ref wiki.PageRef) (*wiki.Page, error) {
	if b.offline {
		return b.cachedPage(ref, recentFailure())
	}
	page, err := b.dialGet(ctx, ref)
	b.observe(err)
	if err == nil {
		return page, nil
	}
	if !isUnreachable(err) {
		return nil, err
	}
	return b.cachedPage(ref, err)
}

func (b *Backend) dialGet(ctx context.Context, ref wiki.PageRef) (*wiki.Page, error) {
	id, err := b.idOf(ctx, ref)
	if err != nil {
		return nil, err
	}
	wire, err := b.client.GetPage(ctx, id)
	if err != nil {
		return nil, err
	}
	page, err := b.validWirePage(wire)
	if err != nil {
		return nil, err
	}
	b.store(page)
	return page, nil
}

// idOf is the id ref names, looked up by path when it has no id.
func (b *Backend) idOf(ctx context.Context, ref wiki.PageRef) (string, error) {
	if ref.ID != "" {
		return ref.ID, nil
	}
	if ref.Path == "" {
		return "", fmt.Errorf("a global page needs an id or a path: %w", wiki.ErrInvalid)
	}
	summary, err := b.client.ResolvePath(ctx, ref.Path)
	if err != nil {
		return "", err
	}
	return summary.ID, nil
}

// validWirePage is the domain page of wire, or a protocol failure when it breaks the wiki rules.
func (b *Backend) validWirePage(wire wikihttp.Page) (*wiki.Page, error) { //nolint:gocritic // hugeParam: the design fixes this value parameter.
	page, err := pageFromWire(wire)
	if err == nil {
		err = validatePage(page, time.Now())
	}
	if err != nil {
		b.log.Warn("dropping an invalid page from the global wiki", "id", wire.ID, "error", err)
		return nil, b.client.failure(reasonProtocol, err)
	}
	return page, nil
}

// cachedPage is the cached copy of ref, marked stale, or cause when none is cached.
func (b *Backend) cachedPage(ref wiki.PageRef, cause error) (*wiki.Page, error) {
	if b.cache == nil {
		return nil, cause
	}
	page, err := b.cache.Find(ref)
	if errors.Is(err, wiki.ErrNotFound) {
		return nil, cause
	}
	if err != nil {
		return nil, err
	}
	page.Stale = true
	return page, nil
}

// StaleWarning is the warning for a page this backend served from its cache.
func (b *Backend) StaleWarning() string {
	return b.staleWarning(b.staleCause())
}

// staleCause is why the cache answers: the window while it is open, else the last recorded failure.
func (b *Backend) staleCause() error {
	if b.offline {
		return recentFailure()
	}
	if b.cache == nil {
		return nil
	}
	st, err := b.cache.Status()
	if err != nil {
		return err
	}
	if st.LastError == "" {
		return nil
	}
	return &wiki.UnreachableError{Reason: st.LastError}
}

// List is one page of the listing, from the server or the cache.
func (b *Backend) List(ctx context.Context, opts wiki.ListOptions) (wiki.ListResult, error) {
	if b.offline {
		return b.cachedList(opts, recentFailure())
	}
	res, err := b.dialList(ctx, opts)
	b.observe(err)
	if err == nil {
		return res, nil
	}
	if !isUnreachable(err) {
		return wiki.ListResult{}, err
	}
	return b.cachedList(opts, err)
}

func (b *Backend) dialList(ctx context.Context, opts wiki.ListOptions) (wiki.ListResult, error) {
	answer, err := b.client.ListPages(ctx, opts)
	if err != nil {
		return wiki.ListResult{}, err
	}
	summaries, err := summariesFromWire(answer.Pages)
	if err != nil {
		return wiki.ListResult{}, b.client.failure(reasonProtocol, err)
	}
	res := wiki.ListResult{Pages: summaries, Warnings: answer.Warnings}
	if answer.Next != nil {
		res.Next = *answer.Next
	}
	return res, nil
}

// cachedList is the cached pages that opts select, stale and with a warning.
func (b *Backend) cachedList(opts wiki.ListOptions, cause error) (wiki.ListResult, error) {
	if b.cache == nil {
		return wiki.ListResult{}, cause
	}
	pages, warnings, err := b.cache.Pages()
	if err != nil {
		return wiki.ListResult{}, err
	}
	var out []wiki.Summary
	for _, p := range pages {
		if !matchesList(p, opts) {
			continue
		}
		s := p.Summary()
		s.Stale = true
		out = append(out, s)
	}
	slices.SortFunc(out, func(x, y wiki.Summary) int { return strings.Compare(x.Path, y.Path) })
	if opts.Limit > 0 && len(out) > opts.Limit {
		out = out[:opts.Limit]
	}
	return wiki.ListResult{Pages: out, Warnings: append(warnings, b.staleWarning(cause))}, nil
}

func matchesList(p *wiki.Page, opts wiki.ListOptions) bool {
	if !strings.HasPrefix(p.Path, opts.Prefix) {
		return false
	}
	return opts.Tag == "" || slices.Contains(p.Tags, opts.Tag)
}

// Put creates or replaces a page on the server. Writes never use the cache.
func (b *Backend) Put(ctx context.Context, req *wiki.PutRequest) (*wiki.PutResult, error) {
	id := req.ID
	if id == "" {
		drawn, err := wiki.NewID(rand.Reader)
		if err != nil {
			return nil, fmt.Errorf("drawing a page id: %w", err)
		}
		id = drawn
	}
	answer, err := b.client.PutPage(ctx, id, pageWriteOf(req))
	b.observe(err)
	if err != nil {
		return nil, err
	}
	page, err := b.validWirePage(answer.Page)
	if err != nil {
		return nil, err
	}
	b.store(page)
	return &wiki.PutResult{Page: page, Created: answer.Created, Warnings: answer.Warnings}, nil
}

func pageWriteOf(req *wiki.PutRequest) pageWrite {
	return pageWrite{
		Path:        req.Path,
		Title:       req.Title,
		Tags:        req.Tags,
		Frontmatter: req.Extra,
		Body:        req.Body,
		BaseETag:    optionalString(req.BaseETag),
		CreateOnly:  req.CreateOnly,
	}
}

// Move renames a page on the server.
func (b *Backend) Move(ctx context.Context, req *wiki.MoveRequest) (*wiki.MoveResult, error) {
	write := moveWrite{Path: req.NewPath, BaseETag: optionalString(req.BaseETag), Rewrite: req.Rewrite}
	answer, err := b.client.MovePage(ctx, req.ID, write)
	b.observe(err)
	if err != nil {
		return nil, err
	}
	page, err := b.validWirePage(answer.Page)
	if err != nil {
		return nil, err
	}
	b.store(page)
	rewritten, err := summariesFromWire(answer.Rewritten)
	if err != nil {
		return nil, b.client.failure(reasonProtocol, err)
	}
	return &wiki.MoveResult{Page: page, OldPath: answer.OldPath, Rewritten: rewritten, Warnings: answer.Warnings}, nil
}

// Delete removes a page on the server, and its cached copy.
func (b *Backend) Delete(ctx context.Context, id, baseETag string) (*wiki.DeleteResult, error) {
	answer, err := b.client.DeletePage(ctx, id, baseETag)
	b.observe(err)
	if err != nil {
		return nil, err
	}
	removed, err := summaryFromWire(answer.Removed)
	if err != nil {
		return nil, b.client.failure(reasonProtocol, err)
	}
	b.forget(id)
	return &wiki.DeleteResult{Removed: removed, Warnings: answer.Warnings}, nil
}

// Search is the hits for q, from the server or, when it is unreachable, the cache.
func (b *Backend) Search(ctx context.Context, q search.Node, opts search.Options) (*search.Result, error) {
	if b.offline {
		return b.cachedSearch(q, opts, recentFailure())
	}
	res, err := b.dialSearch(ctx, q, opts)
	b.observe(err)
	if err == nil {
		return res, nil
	}
	if !isUnreachable(err) {
		return nil, err
	}
	return b.cachedSearch(q, opts, err)
}

func (b *Backend) dialSearch(ctx context.Context, q search.Node, opts search.Options) (*search.Result, error) {
	answer, err := b.client.Search(ctx, q.String(), opts.Limit, serverSort(opts.Sort))
	if err != nil {
		return nil, err
	}
	hits, err := hitsFromWire(answer.Results)
	if err != nil {
		return nil, b.client.failure(reasonProtocol, err)
	}
	return &search.Result{Hits: hits, Total: answer.Total, Warnings: answer.Warnings}, nil
}

// serverSort is the sort the server takes: relevance is its default.
func serverSort(sortBy string) string {
	if sortBy == "relevance" {
		return ""
	}
	return sortBy
}

// cachedSearch searches the cached pages, marking the hits stale.
func (b *Backend) cachedSearch(q search.Node, opts search.Options, cause error) (*search.Result, error) {
	if b.cache == nil {
		return nil, cause
	}
	pages, warnings, err := b.cache.Pages()
	if err != nil {
		return nil, err
	}
	bodies := make(map[string]string, len(pages))
	for _, p := range pages {
		bodies[p.ID] = p.Body
	}
	opts.Body = func(id string) (string, error) { return bodies[id], nil }
	if opts.Now.IsZero() {
		opts.Now = time.Now()
	}
	res := search.Build(pages).Search(q, opts)
	for i := range res.Hits {
		res.Hits[i].Summary.Stale = true
	}
	res.Warnings = append(append(res.Warnings, warnings...), b.staleWarning(cause))
	return res, nil
}

// Outgoing is the links of the page with id: the server's, or those of the cached body.
func (b *Backend) Outgoing(ctx context.Context, id string) ([]links.Raw, error) {
	if b.offline {
		return b.cachedOutgoing(id, recentFailure())
	}
	answer, err := b.client.PageLinks(ctx, id)
	b.observe(err)
	if err == nil {
		raws, convErr := rawsFromWire(answer.Outgoing)
		if convErr != nil {
			return nil, b.client.failure(reasonProtocol, convErr)
		}
		return raws, nil
	}
	if !isUnreachable(err) {
		return nil, err
	}
	return b.cachedOutgoing(id, err)
}

// cachedOutgoing is the links of the cached body of the page with id.
func (b *Backend) cachedOutgoing(id string, cause error) ([]links.Raw, error) {
	page, err := b.cachedPage(wiki.PageRef{ID: id}, cause)
	if err != nil {
		return nil, err
	}
	raws, _ := links.Extract(page.Body, page.Path) // the links past MaxLinksPerPage are dropped, as the server drops them.
	return raws, nil
}

// Backlinks is the server's links into target. It needs the server.
func (b *Backend) Backlinks(ctx context.Context, target wiki.Summary) ([]links.BacklinkEdge, error) { //nolint:gocritic // hugeParam: the design fixes this value parameter.
	if b.offline {
		return nil, recentFailure()
	}
	answer, err := b.client.Backlinks(ctx, target)
	b.observe(err)
	if err != nil {
		return nil, err
	}
	edges, convErr := backlinksFromWire(answer.Backlinks)
	if convErr != nil {
		return nil, b.client.failure(reasonProtocol, convErr)
	}
	return edges, nil
}

// Table resolves links into the global scope from the cache. It never dials.
func (b *Backend) Table(context.Context) (links.Table, error) {
	if b.cache == nil {
		return cacheTable{}, nil
	}
	pages, _, err := b.cache.Pages()
	if err != nil {
		return nil, err
	}
	return cacheTable{pages: pages}, nil
}

// Graph is the server's link graph. It needs the server.
func (b *Backend) Graph(ctx context.Context, opts links.GraphOptions) (*links.Graph, error) {
	if b.offline {
		return nil, recentFailure()
	}
	answer, err := b.client.Graph(ctx, opts)
	b.observe(err)
	if err != nil {
		return nil, err
	}
	g, convErr := graphFromWire(answer)
	if convErr != nil {
		return nil, b.client.failure(reasonProtocol, convErr)
	}
	return g, nil
}

// Sync pulls the server's changes since the last sync into the cache.
func (b *Backend) Sync(ctx context.Context) (SyncResult, error) {
	if b.cache == nil {
		return SyncResult{}, b.client.failure(reasonNotConfigured, errCacheOff)
	}
	since, err := b.cache.Since()
	if err != nil {
		return SyncResult{}, err
	}
	res := SyncResult{Since: since}
	for range maxSyncPages {
		if err := ctx.Err(); err != nil {
			return SyncResult{}, err
		}
		answer, err := b.client.Changes(ctx, res.Since, maxChangeLimit)
		b.observe(err)
		if err != nil {
			return SyncResult{}, err
		}
		if answer.More && answer.NextSince == res.Since {
			return SyncResult{}, b.client.failure(reasonProtocol, errFeedStalled)
		}
		for i := range answer.Changes {
			if err := b.applyChange(ctx, answer.Changes[i], &res); err != nil {
				return SyncResult{}, err
			}
		}
		res.Since = answer.NextSince
		if err := b.cache.SetSince(res.Since); err != nil {
			return SyncResult{}, err
		}
		if !answer.More {
			return b.finishSync(res)
		}
	}
	return SyncResult{}, b.client.failure(reasonProtocol, errFeedTooLong)
}

// maxSyncPages bounds one sync's pages of the change feed, so a server that
// never finishes its feed cannot hold a sync forever.
const maxSyncPages = 1000

var (
	errCacheOff    = errors.New("the global wiki cache is off (wiki.global.cache = false)")
	errFeedStalled = errors.New("the change feed says more pages but next_since did not advance")
	errFeedTooLong = errors.New("the change feed has more pages than one sync reads")
)

// applyChange brings the cache up to one change of the feed.
func (b *Backend) applyChange(ctx context.Context, entry wikihttp.ChangeEntry, res *SyncResult) error {
	if !wiki.ValidID(entry.ID) {
		res.Warnings = append(res.Warnings, fmt.Sprintf("skipped a change to an invalid page id %q", entry.ID))
		return nil
	}
	if entry.Deleted {
		res.Removed++
		return b.cache.Remove(entry.ID)
	}
	wire, err := b.client.GetPage(ctx, entry.ID)
	if errors.Is(err, wiki.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	page, err := b.validWirePage(wire)
	if err != nil {
		res.Warnings = append(res.Warnings, fmt.Sprintf("dropped page %s: %v", entry.ID, err))
		return nil
	}
	if err := b.cache.Store(page); err != nil {
		res.Warnings = append(res.Warnings, fmt.Sprintf("dropped page %s: %v", entry.ID, err))
		return nil
	}
	res.Fetched++
	return nil
}

func (b *Backend) finishSync(res SyncResult) (SyncResult, error) {
	if err := b.cache.MarkSync(); err != nil {
		return SyncResult{}, err
	}
	pages, bytes, err := b.cache.Totals()
	if err != nil {
		return SyncResult{}, err
	}
	res.Pages, res.Bytes = pages, bytes
	return res, nil
}

// observe records one dial's outcome in the cache's meta: a failure when it
// was unreachable, else a success.
func (b *Backend) observe(err error) {
	if b.cache == nil {
		return
	}
	if ue, ok := errors.AsType[*wiki.UnreachableError](err); ok {
		b.logCacheErr(b.cache.RecordFailure(ue.Reason))
		return
	}
	b.logCacheErr(b.cache.RecordOK())
}

func (b *Backend) logCacheErr(err error) {
	if err != nil {
		b.log.Warn("recording the global wiki state", "error", err)
	}
}

// store caches a page the server answered with, best effort.
func (b *Backend) store(page *wiki.Page) {
	if b.cache == nil {
		return
	}
	if err := b.cache.Store(page); err != nil {
		b.log.Warn("caching a global page", "id", page.ID, "error", err)
	}
}

func (b *Backend) forget(id string) {
	if b.cache == nil {
		return
	}
	if err := b.cache.Remove(id); err != nil {
		b.log.Warn("removing a cached global page", "id", id, "error", err)
	}
}

// staleWarning says the cache answered because the server could not be reached.
func (b *Backend) staleWarning(cause error) string {
	reason := "unreachable"
	if ue, ok := errors.AsType[*wiki.UnreachableError](cause); ok {
		reason = ue.Reason
	}
	since := "pages read before"
	if b.cache != nil {
		if st, err := b.cache.Status(); err == nil && st.LastSyncAt != nil {
			since = st.LastSyncAt.UTC().Format(time.RFC3339)
		}
	}
	return fmt.Sprintf("global wiki unreachable (%s): served from the cache of %s", reason, since)
}

func isUnreachable(err error) bool {
	return errors.Is(err, wiki.ErrUnreachable)
}

// cacheTable resolves links against the cached pages.
type cacheTable struct {
	pages []*wiki.Page
}

// ByID is the page with id.
func (t cacheTable) ByID(id string) (wiki.Summary, bool) {
	for _, p := range t.pages {
		if p.ID == id {
			return p.Summary(), true
		}
	}
	return wiki.Summary{}, false
}

// ByPath is the page at path.
func (t cacheTable) ByPath(path string) (wiki.Summary, bool) {
	for _, p := range t.pages {
		if p.Path == path {
			return p.Summary(), true
		}
	}
	return wiki.Summary{}, false
}

// ByAlias is the page with path as an alias.
func (t cacheTable) ByAlias(path string) (wiki.Summary, bool) {
	for _, p := range t.pages {
		if slices.Contains(p.Aliases, path) {
			return p.Summary(), true
		}
	}
	return wiki.Summary{}, false
}

// ByTitle is the pages with title.
func (t cacheTable) ByTitle(title string) []wiki.Summary {
	var out []wiki.Summary
	for _, p := range t.pages {
		if p.Title == title {
			out = append(out, p.Summary())
		}
	}
	return out
}
