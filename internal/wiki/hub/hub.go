package hub

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/bobcob7/workspaces/internal/wiki"
	"github.com/bobcob7/workspaces/internal/wiki/fsstore"
	"github.com/bobcob7/workspaces/internal/wiki/global"
	"github.com/bobcob7/workspaces/internal/wiki/links"
)

const (
	statusOK            = "ok"
	statusOffline       = "offline"
	reasonRecentFailure = "recent_failure"
	cacheDir            = "cache"
	repoCacheDir        = "repo"
	checkoutFile        = "checkout"
	cacheDirMode        = 0o700
	cacheFileMode       = 0o600
	repoFileMode        = 0o644
	repoDirMode         = 0o755
	listPageSize        = 1000
)

var (
	_ Backend = (*fsstore.Store)(nil)
	_ checker = (*fsstore.Store)(nil)
	_ idFixer = (*fsstore.Store)(nil)
)

// Config wires the hub: the wiki directory of the file-backed scopes, the
// global backend (nil when not configured), its failure window, and the
// clock, randomness and log the stores use.
type Config struct {
	WikiDir    string           // CONFIG_DIR/wiki
	Global     Backend          // nil when not configured
	GlobalSkip func() bool      // true within 60 s of a failure; nil means never
	Now        func() time.Time // nil means time.Now
	Random     io.Reader        // nil means crypto/rand
	Log        *slog.Logger     // nil discards
}

// Hub is one caller's view of the wiki.
type Hub struct {
	cfg    Config
	caller Caller
}

// New returns the hub for caller.
func New(cfg Config, caller Caller) *Hub {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Log == nil {
		cfg.Log = slog.New(slog.DiscardHandler)
	}
	return &Hub{cfg: cfg, caller: caller}
}

// Backend returns the scope's wiki after the access checks (W8, W13).
func (h *Hub) Backend(_ context.Context, s wiki.Scope) (Backend, error) {
	if err := h.access(s); err != nil {
		return nil, err
	}
	return h.open(s)
}

func (h *Hub) open(s wiki.Scope) (Backend, error) {
	switch s.Kind {
	case wiki.KindRepo:
		return h.repoBackend(s)
	case wiki.KindProject:
		dir := filepath.Join(h.cfg.WikiDir, projectsDir, s.Name)
		return h.fileBackend(s, filepath.Join(dir, "pages"), dir)
	case wiki.KindLocal:
		dir := filepath.Join(h.cfg.WikiDir, "local")
		return h.fileBackend(s, filepath.Join(dir, "pages"), dir)
	case wiki.KindGlobal:
		return h.globalBackend()
	default:
		return nil, fmt.Errorf("opening scope %s: %w", s, wiki.ErrInvalid)
	}
}

func (h *Hub) globalBackend() (Backend, error) {
	if h.cfg.Global == nil {
		return nil, &wiki.UnreachableError{Reason: "not_configured"}
	}
	return h.cfg.Global, nil
}

func (h *Hub) fileBackend(s wiki.Scope, pageDir, metaDir string) (Backend, error) {
	store, err := fsstore.Open(s, pageDir, metaDir, h.storeOptions())
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", s, err)
	}
	return store, nil
}

func (h *Hub) storeOptions() fsstore.Options {
	return fsstore.Options{
		Random:    h.cfg.Random,
		Now:       h.cfg.Now,
		Log:       h.cfg.Log,
		TrashDays: fsstore.DefaultTrashDays,
	}
}

// repoBackend opens a checkout's docs/wiki. Its cache lives under the wiki
// directory, keyed by the checkout path, with no trash and repo file modes.
func (h *Hub) repoBackend(s wiki.Scope) (Backend, error) {
	checkout := h.checkoutOf(s.Name)
	if checkout == "" {
		return nil, &wiki.ForbiddenError{Reason: "not_in_workspace"}
	}
	cacheRoot := h.repoCacheRoot()
	metaDir := filepath.Join(cacheRoot, repoCacheName(checkout))
	if err := writeCheckout(metaDir, checkout); err != nil {
		return nil, err
	}
	opts := h.storeOptions()
	opts.TrashDays = 0
	opts.FileMode = repoFileMode
	opts.DirMode = repoDirMode
	store, err := fsstore.Open(s, filepath.Join(checkout, "docs", "wiki"), metaDir, opts)
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", s, err)
	}
	return repoStore{Store: store, cacheRoot: cacheRoot, log: h.cfg.Log}, nil
}

func (h *Hub) repoCacheRoot() string {
	return filepath.Join(h.cfg.WikiDir, cacheDir, repoCacheDir)
}

// repoPageDir is the docs/wiki directory of the caller's repo id.
func (h *Hub) repoPageDir(id string) string {
	return filepath.Join(h.checkoutOf(id), "docs", "wiki")
}

// repoStore is a repo scope's store. Its writes also prune the caches of
// checkouts that no longer exist.
type repoStore struct {
	*fsstore.Store
	cacheRoot string
	log       *slog.Logger
}

func (r repoStore) Put(ctx context.Context, req *wiki.PutRequest) (*wiki.PutResult, error) {
	result, err := r.Store.Put(ctx, req)
	r.prune()
	return result, err
}

func (r repoStore) Move(ctx context.Context, req *wiki.MoveRequest) (*wiki.MoveResult, error) {
	result, err := r.Store.Move(ctx, req)
	r.prune()
	return result, err
}

func (r repoStore) Delete(ctx context.Context, id, baseETag string) (*wiki.DeleteResult, error) {
	result, err := r.Store.Delete(ctx, id, baseETag)
	r.prune()
	return result, err
}

func (r repoStore) prune() {
	if err := pruneRepoCaches(r.cacheRoot); err != nil {
		r.log.Warn("pruning repo wiki caches", "error", err)
	}
}

// repoCacheName is the first 16 hex digits of the SHA-256 of the checkout path.
func repoCacheName(checkout string) string {
	sum := sha256.Sum256([]byte(checkout))
	return hex.EncodeToString(sum[:8])
}

func writeCheckout(metaDir, checkout string) error {
	if err := os.MkdirAll(metaDir, cacheDirMode); err != nil {
		return fmt.Errorf("creating %s: %w", metaDir, err)
	}
	root, err := os.OpenRoot(metaDir)
	if err != nil {
		return fmt.Errorf("opening %s: %w", metaDir, err)
	}
	defer closeRoot(root)
	if err := root.WriteFile(checkoutFile, []byte(checkout), cacheFileMode); err != nil {
		return fmt.Errorf("writing the checkout of %s: %w", metaDir, err)
	}
	return nil
}

// pruneRepoCaches removes the cache directories whose checkout no longer exists.
func pruneRepoCaches(cacheRoot string) error {
	entries, err := os.ReadDir(cacheRoot)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("reading %s: %w", cacheRoot, err)
	}
	for _, entry := range entries {
		if err := pruneCache(filepath.Join(cacheRoot, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}

func pruneCache(dir string) error {
	checkout, ok := readCheckout(dir)
	if !ok || pathExists(checkout) {
		return nil
	}
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("removing %s: %w", dir, err)
	}
	return nil
}

// readCheckout is the checkout path a cache directory was written for.
func readCheckout(dir string) (string, bool) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", false
	}
	defer closeRoot(root)
	data, err := root.ReadFile(checkoutFile)
	if err != nil {
		return "", false
	}
	return string(data), true
}

func pathExists(path string) bool {
	_, err := os.Stat(path)
	return !errors.Is(err, fs.ErrNotExist)
}

func closeRoot(root *os.Root) {
	_ = root.Close()
}

// crossBackend is Backend for an operation that spans scopes. While the
// global failure window is open the global scope answers from its cache only.
func (h *Hub) crossBackend(ctx context.Context, s wiki.Scope) (Backend, error) {
	if s.Kind == wiki.KindGlobal && h.globalSkipped() {
		return h.globalCacheOnly(s)
	}
	return h.Backend(ctx, s)
}

// cacheOnlyBackend is a global backend that can answer from its cache without dialing.
type cacheOnlyBackend interface {
	CacheOnly() *global.Backend
}

// globalCacheOnly is the global scope from its cache alone. Without a cache
// it is unreachable (recent_failure).
func (h *Hub) globalCacheOnly(s wiki.Scope) (Backend, error) {
	if err := h.access(s); err != nil {
		return nil, err
	}
	if cached, ok := h.cfg.Global.(cacheOnlyBackend); ok {
		if b := cached.CacheOnly(); b != nil {
			return b, nil
		}
	}
	return nil, &wiki.UnreachableError{Reason: reasonRecentFailure}
}

func (h *Hub) globalSkipped() bool {
	return h.cfg.GlobalSkip != nil && h.cfg.GlobalSkip()
}

// ScopeStatus is one scope as the caller sees it.
type ScopeStatus struct {
	Scope    wiki.Scope
	Writable bool
	Status   string // "ok", "offline"; "stale" is set by the global cache (T14)
	Reason   string
	Pages    int
	Dir      string // repo scopes only
	CachedAt *time.Time
}

// Scopes lists the visible scopes with their status and page count. The
// warnings name the scopes that could not be read.
func (h *Hub) Scopes(ctx context.Context) ([]ScopeStatus, []string, error) {
	scopes, err := h.visibleScopes()
	if err != nil {
		return nil, nil, err
	}
	statuses := make([]ScopeStatus, 0, len(scopes))
	var warnings []string
	for _, s := range scopes {
		status, warning, err := h.probe(ctx, s)
		if err != nil {
			return nil, nil, err
		}
		statuses = append(statuses, status)
		warnings = append(warnings, warning...)
	}
	return statuses, warnings, nil
}

func (h *Hub) probe(ctx context.Context, s wiki.Scope) (ScopeStatus, []string, error) {
	status := h.statusOf(s)
	pages, warnings, err := h.listScope(ctx, s)
	down, err := markOffline(&status, err)
	if err != nil {
		return status, nil, err
	}
	if down {
		return status, []string{offlineWarning(s, status.Reason)}, nil
	}
	status.Pages = len(pages)
	return status, warnings, nil
}

func (h *Hub) statusOf(s wiki.Scope) ScopeStatus {
	status := ScopeStatus{Scope: s, Writable: h.access(s) == nil, Status: statusOK}
	if s.Kind == wiki.KindRepo {
		status.Dir = h.repoPageDir(s.Name)
	}
	return status
}

// markOffline records an unreachable scope in status and reports it. Other
// errors are returned.
func markOffline(status *ScopeStatus, err error) (bool, error) {
	if err == nil {
		return false, nil
	}
	var unreachable *wiki.UnreachableError
	if !errors.As(err, &unreachable) {
		return false, err
	}
	status.Status = statusOffline
	status.Reason = unreachable.Reason
	return true, nil
}

func offlineWarning(s wiki.Scope, reason string) string {
	return fmt.Sprintf("%s wiki unreachable (%s)", s, reason)
}

// listScope is every page of a scope, through crossBackend.
func (h *Hub) listScope(ctx context.Context, s wiki.Scope) ([]wiki.Summary, []string, error) {
	b, err := h.crossBackend(ctx, s)
	if err != nil {
		return nil, nil, err
	}
	return listAll(ctx, b)
}

func listAll(ctx context.Context, b Backend) ([]wiki.Summary, []string, error) {
	var pages []wiki.Summary
	var warnings []string
	opts := wiki.ListOptions{Limit: listPageSize}
	for {
		result, err := b.List(ctx, opts)
		if err != nil {
			return nil, nil, fmt.Errorf("listing %s: %w", b.Scope(), err)
		}
		pages = append(pages, result.Pages...)
		warnings = append(warnings, result.Warnings...)
		if result.Next == "" {
			return pages, warnings, nil
		}
		opts.Cursor = result.Next
	}
}

// Resolve finds the page a ref names. A ref with a scope is read from that
// scope. Without one, the visible scopes are searched in order (W9): the first
// match wins and the others are named in a warning. An id that several pages
// share is ambiguous the same way.
func (h *Hub) Resolve(ctx context.Context, ref wiki.Ref) (Backend, *wiki.Page, []string, error) {
	if ref.Scope != nil {
		return h.resolveIn(ctx, *ref.Scope, ref)
	}
	return h.resolveVisible(ctx, ref)
}

// ResolvePathOrRef resolves a bare page path, or any reference form.
func (h *Hub) ResolvePathOrRef(ctx context.Context, arg string) (Backend, *wiki.Page, []string, error) {
	ref, err := wiki.ParseRef(arg)
	if err != nil {
		if strings.HasPrefix(arg, "@wiki:") {
			return nil, nil, nil, err
		}
		ref = wiki.Ref{Path: arg}
	}
	return h.Resolve(ctx, ref)
}

func (h *Hub) resolveIn(ctx context.Context, s wiki.Scope, ref wiki.Ref) (Backend, *wiki.Page, []string, error) {
	b, err := h.Backend(ctx, s)
	if err != nil {
		return nil, nil, nil, err
	}
	page, err := b.Get(ctx, pageRef(ref))
	if err != nil {
		return nil, nil, nil, fmt.Errorf("resolving %s: %w", ref, err)
	}
	return b, page, staleWarnings(b, page), nil
}

// staleWarner is a backend that says why its stale pages are stale.
type staleWarner interface {
	StaleWarning() string
}

// staleWarnings is the warning for page when it was served from a cache, else none.
func staleWarnings(b Backend, page *wiki.Page) []string {
	warner, ok := b.(staleWarner)
	if !ok || !page.Stale {
		return nil
	}
	return []string{warner.StaleWarning()}
}

type match struct {
	backend Backend
	page    *wiki.Page
}

func (h *Hub) resolveVisible(ctx context.Context, ref wiki.Ref) (Backend, *wiki.Page, []string, error) {
	scopes, err := h.visibleScopes()
	if err != nil {
		return nil, nil, nil, err
	}
	var matches []match
	for _, s := range scopes {
		found, ok, err := h.findIn(ctx, s, ref)
		if err != nil {
			return nil, nil, nil, err
		}
		if ok {
			matches = append(matches, found)
		}
	}
	if len(matches) == 0 {
		return nil, nil, nil, &wiki.NotFoundError{Ref: refLabel(ref), Scopes: scopeNames(scopes)}
	}
	winner := matches[0]
	warnings := append(otherMatches(ref, matches), staleWarnings(winner.backend, winner.page)...)
	return winner.backend, winner.page, warnings, nil
}

// findIn is the page ref names in scope s. The bool is false when there is no
// such page or the scope is unreachable.
func (h *Hub) findIn(ctx context.Context, s wiki.Scope, ref wiki.Ref) (match, bool, error) {
	b, err := h.crossBackend(ctx, s)
	if isUnreachable(err) {
		return match{}, false, nil
	}
	if err != nil {
		return match{}, false, err
	}
	page, err := b.Get(ctx, pageRef(ref))
	if errors.Is(err, wiki.ErrNotFound) || isUnreachable(err) {
		return match{}, false, nil
	}
	if err != nil {
		return match{}, false, fmt.Errorf("resolving %s in %s: %w", ref, s, err)
	}
	return match{backend: b, page: page}, true, nil
}

// refLabel is ref as the caller wrote it: a bare path stays a bare path.
func refLabel(ref wiki.Ref) string {
	if ref.Scope == nil && ref.ID == "" {
		return ref.Path
	}
	return ref.String()
}

func scopeNames(scopes []wiki.Scope) []string {
	names := make([]string, 0, len(scopes))
	for _, s := range scopes {
		names = append(names, s.String())
	}
	return names
}

// WritableScopes are the visible scopes the caller may write to, in order.
func (h *Hub) WritableScopes() ([]wiki.Scope, error) {
	scopes, err := h.visibleScopes()
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(scopes, func(s wiki.Scope) bool { return h.access(s) != nil }), nil
}

func otherMatches(ref wiki.Ref, matches []match) []string {
	var warnings []string
	for _, m := range matches[1:] {
		warnings = append(warnings, fmt.Sprintf("%s also matches %s; using %s", ref, m.page.Summary().Ref(), matches[0].page.Summary().Ref()))
	}
	return warnings
}

func pageRef(ref wiki.Ref) wiki.PageRef {
	return wiki.PageRef{ID: ref.ID, Path: ref.Path}
}

func isUnreachable(err error) bool {
	var unreachable *wiki.UnreachableError
	return errors.As(err, &unreachable)
}

// Outgoing is the page's links, each resolved across the visible scopes.
func (h *Hub) Outgoing(ctx context.Context, p *wiki.Page) ([]links.Resolved, error) {
	b, err := h.Backend(ctx, p.Scope)
	if err != nil {
		return nil, err
	}
	raws, err := b.Outgoing(ctx, p.ID)
	if err != nil {
		return nil, fmt.Errorf("reading the links of %s: %w", p.ID, err)
	}
	return resolveAll(raws, p.Scope, h.tablesFor(ctx)), nil
}

// Backlinks are the links into p from every visible scope.
func (h *Hub) Backlinks(ctx context.Context, p *wiki.Page) ([]links.BacklinkEdge, error) {
	scopes, err := h.visibleScopes()
	if err != nil {
		return nil, err
	}
	target := p.Summary()
	var found []links.BacklinkEdge
	for _, s := range scopes {
		edges, err := h.backlinksIn(ctx, s, target)
		if err != nil {
			return nil, err
		}
		found = append(found, edges...)
	}
	return found, nil
}

//nolint:gocritic // hugeParam: the Backend interface takes the summary by value.
func (h *Hub) backlinksIn(ctx context.Context, s wiki.Scope, target wiki.Summary) ([]links.BacklinkEdge, error) {
	b, err := h.crossBackend(ctx, s)
	if isUnreachable(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	edges, err := b.Backlinks(ctx, target)
	if isUnreachable(err) {
		return nil, nil
	}
	return edges, err
}

// Graph is the link graph of scopes: their pages, and the links whose targets
// are in those scopes too.
func (h *Hub) Graph(ctx context.Context, scopes []wiki.Scope, opts links.GraphOptions) (*links.Graph, error) {
	pages, edges, err := h.collectLinks(ctx, scopes)
	if err != nil {
		return nil, err
	}
	graph := links.BuildGraph(pages, keepTargetsIn(edges, scopes), opts)
	return &graph, nil
}

func keepTargetsIn(edges []links.ResolvedEdge, scopes []wiki.Scope) []links.ResolvedEdge {
	inScope := make(map[wiki.Scope]bool, len(scopes))
	for _, s := range scopes {
		inScope[s] = true
	}
	var kept []links.ResolvedEdge
	for i := range edges {
		if inScope[edges[i].Resolved.Scope] {
			kept = append(kept, edges[i])
		}
	}
	return kept
}

// Check runs the link check over scopes. With fixIDs it first writes ids for
// their provisional pages (W4) and returns them. Backlinks are counted from
// every visible scope, so a page linked from elsewhere is not an orphan.
func (h *Hub) Check(ctx context.Context, scopes []wiki.Scope, fixIDs bool) (*links.CheckResult, []wiki.Summary, error) {
	var fixed []wiki.Summary
	if fixIDs {
		ids, err := h.fixIDsIn(ctx, scopes)
		if err != nil {
			return nil, nil, err
		}
		fixed = ids
	}
	visible, err := h.visibleScopes()
	if err != nil {
		return nil, nil, err
	}
	_, edges, err := h.collectLinks(ctx, visible)
	if err != nil {
		return nil, nil, err
	}
	result, err := h.checkIn(ctx, scopes, backlinkCounts(edges))
	if err != nil {
		return nil, nil, err
	}
	return result, fixed, nil
}

func (h *Hub) fixIDsIn(ctx context.Context, scopes []wiki.Scope) ([]wiki.Summary, error) {
	var fixed []wiki.Summary
	for _, s := range scopes {
		b, err := h.Backend(ctx, s)
		if err != nil {
			return nil, err
		}
		fixer, ok := b.(idFixer)
		if !ok {
			return nil, fmt.Errorf("fixing the ids of %s: %w", s, wiki.ErrInvalid)
		}
		ids, err := fixer.FixIDs(ctx)
		if err != nil {
			return nil, fmt.Errorf("fixing the ids of %s: %w", s, err)
		}
		fixed = append(fixed, ids...)
	}
	return fixed, nil
}

func (h *Hub) checkIn(ctx context.Context, scopes []wiki.Scope, counts map[string]int) (*links.CheckResult, error) {
	backlinksFrom := func(target wiki.Summary) int {
		return counts[target.ID]
	}
	merged := &links.CheckResult{}
	for _, s := range scopes {
		b, err := h.Backend(ctx, s)
		if err != nil {
			return nil, err
		}
		c, ok := b.(checker)
		if !ok {
			return nil, fmt.Errorf("checking %s: %w", s, wiki.ErrInvalid)
		}
		result, err := c.Check(ctx, backlinksFrom)
		if err != nil {
			return nil, fmt.Errorf("checking %s: %w", s, err)
		}
		mergeCheck(merged, result)
	}
	return merged, nil
}

// backlinkCounts is the number of resolved links into each page id.
func backlinkCounts(edges []links.ResolvedEdge) map[string]int {
	counts := make(map[string]int)
	for i := range edges {
		if target := edges[i].Resolved.Target; target != nil {
			counts[target.ID]++
		}
	}
	return counts
}

func mergeCheck(dst, src *links.CheckResult) {
	dst.Broken = append(dst.Broken, src.Broken...)
	dst.Unresolved = append(dst.Unresolved, src.Unresolved...)
	dst.Orphans = append(dst.Orphans, src.Orphans...)
	dst.Provisional = append(dst.Provisional, src.Provisional...)
}

// collectLinks is the pages of scopes and every link out of them, each
// resolved across the visible scopes.
func (h *Hub) collectLinks(ctx context.Context, scopes []wiki.Scope) ([]wiki.Summary, []links.ResolvedEdge, error) {
	tables := h.tablesFor(ctx)
	var pages []wiki.Summary
	var edges []links.ResolvedEdge
	for _, s := range scopes {
		scopePages, scopeEdges, err := h.scopeLinks(ctx, s, tables)
		if err != nil {
			return nil, nil, err
		}
		pages = append(pages, scopePages...)
		edges = append(edges, scopeEdges...)
	}
	return pages, edges, nil
}

func (h *Hub) scopeLinks(ctx context.Context, s wiki.Scope, tables func(wiki.Scope) links.Table) ([]wiki.Summary, []links.ResolvedEdge, error) {
	b, err := h.crossBackend(ctx, s)
	if isUnreachable(err) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	pages, _, err := listAll(ctx, b)
	if err != nil {
		return nil, nil, err
	}
	var edges []links.ResolvedEdge
	for i := range pages {
		raws, err := b.Outgoing(ctx, pages[i].ID)
		if err != nil {
			return nil, nil, fmt.Errorf("reading the links of %s: %w", pages[i].ID, err)
		}
		resolved := resolveAll(raws, s, tables)
		for j := range resolved {
			edges = append(edges, links.ResolvedEdge{From: pages[i], Resolved: resolved[j]})
		}
	}
	return pages, edges, nil
}

// tablesFor loads each scope's link table once per call. A scope that cannot
// be read has no table, so its links stay unresolved.
func (h *Hub) tablesFor(ctx context.Context) func(wiki.Scope) links.Table {
	cache := make(map[string]links.Table)
	return func(s wiki.Scope) links.Table {
		key := s.String()
		if table, ok := cache[key]; ok {
			return table
		}
		table := h.loadTable(ctx, s)
		cache[key] = table
		return table
	}
}

func (h *Hub) loadTable(ctx context.Context, s wiki.Scope) links.Table {
	b, err := h.crossBackend(ctx, s)
	if err != nil {
		return nil
	}
	table, err := b.Table(ctx)
	if err != nil {
		return nil
	}
	return table
}

func resolveAll(raws []links.Raw, from wiki.Scope, tables func(wiki.Scope) links.Table) []links.Resolved {
	resolved := make([]links.Resolved, 0, len(raws))
	for i := range raws {
		resolved = append(resolved, links.Resolve(raws[i], from, tables))
	}
	return resolved
}
