package wikihttp

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"time"

	json "encoding/json/v2"

	"github.com/bobcob7/workspaces/internal/envproto"
	"github.com/bobcob7/workspaces/internal/wiki"
	"github.com/bobcob7/workspaces/internal/wiki/links"
	"github.com/bobcob7/workspaces/internal/wiki/search"
)

const (
	requestTimeout     = 30 * time.Second
	maxBodyBytes       = 2 << 20
	defaultPageLimit   = 500
	maxPageLimit       = 500
	healthPageLimit    = 1000
	defaultSearchLimit = 20
	maxSearchLimit     = 200
	defaultChangeLimit = 1000
	maxChangeLimit     = 1000
	defaultGraphDepth  = 1
	maxGraphDepth      = 3
	maxGraphLimit      = 2000
	codeInternal       = "internal"
	codeUnreachable    = "wiki_unreachable"
)

// HandlerOptions configures NewHandler.
type HandlerOptions struct {
	Token   string
	Log     *slog.Logger
	Version string
	Changes ChangeLog // the server's change feed (below)
}

// handler serves the protocol over one Backend.
type handler struct {
	backend Backend
	token   string
	log     *slog.Logger
	version string
	changes ChangeLog
}

// putBody is a PUT /v1/wiki/pages/{id} request.
type putBody struct {
	Path        string         `json:"path"`
	Title       string         `json:"title"`
	Tags        []string       `json:"tags"`
	Frontmatter map[string]any `json:"frontmatter"`
	Body        string         `json:"body"`
	BaseETag    *string        `json:"base_etag"`
	CreateOnly  bool           `json:"create_only"`
}

// moveBody is a POST /v1/wiki/pages/{id}/move request.
type moveBody struct {
	Path     string  `json:"path"`
	BaseETag *string `json:"base_etag"`
	Rewrite  bool    `json:"rewrite"`
}

// emptyChanges is the change feed of a server that keeps none.
type emptyChanges struct{}

// Since has no changes.
func (emptyChanges) Since(since time.Time, _ int) ([]Change, bool, time.Time, error) {
	return []Change{}, false, since, nil
}

// Append drops c.
func (emptyChanges) Append(Change) error {
	return nil
}

// NewHandler serves the global wiki API over b: the routes, the token check,
// the body limit, the change feed and the error envelope.
func NewHandler(b Backend, opts HandlerOptions) http.Handler {
	h := &handler{backend: b, token: opts.Token, log: opts.Log, version: opts.Version, changes: opts.Changes}
	if h.log == nil {
		h.log = slog.New(slog.DiscardHandler)
	}
	if h.changes == nil {
		h.changes = emptyChanges{}
	}
	return stamp(h.routes())
}

// routes is the protocol's mux. Health is open; every other route needs the token.
func (h *handler) routes() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/wiki/health", h.health)
	mux.Handle("GET /v1/wiki/pages", h.guard(h.listPages))
	mux.Handle("GET /v1/wiki/pages/{id}", h.guard(h.getPage))
	mux.Handle("PUT /v1/wiki/pages/{id}", h.guard(h.putPage))
	mux.Handle("POST /v1/wiki/pages/{id}/move", h.guard(h.movePage))
	mux.Handle("DELETE /v1/wiki/pages/{id}", h.guard(h.deletePage))
	mux.Handle("GET /v1/wiki/pages/{id}/links", h.guard(h.pageLinks))
	mux.Handle("GET /v1/wiki/resolve", h.guard(h.resolve))
	mux.Handle("GET /v1/wiki/search", h.guard(h.search))
	mux.Handle("GET /v1/wiki/backlinks", h.guard(h.backlinks))
	mux.Handle("GET /v1/wiki/graph", h.guard(h.graph))
	mux.Handle("GET /v1/wiki/changes", h.guard(h.changesFeed))
	mux.HandleFunc("/", notFound)
	return mux
}

// stamp sets the protocol header on every answer and bounds each request's time.
func stamp(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(HeaderProtocol, strconv.Itoa(Protocol))
		ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
		defer cancel()
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// guard refuses a request without the token.
func (h *handler) guard(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !h.authorized(r) {
			writeErrorDetails(w, http.StatusUnauthorized, "wiki_forbidden", "the token is missing or wrong", map[string]any{"reason": "auth"})
			return
		}
		next(w, r)
	})
}

// authorized is true when no token is set, or the request's bearer token is the set one.
func (h *handler) authorized(r *http.Request) bool {
	if h.token == "" {
		return true
	}
	want := []byte("Bearer " + h.token)
	return subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), want) == 1
}

// fail answers err with its status, code and details. An error no code maps is logged and answered as internal.
func (h *handler) fail(w http.ResponseWriter, r *http.Request, err error) {
	status, code := statusOf(err)
	if code == codeInternal {
		h.log.ErrorContext(r.Context(), "wiki request failed", "path", r.URL.Path, "error", err)
		writeError(w, status, code, "internal error")
		return
	}
	writeErrorDetails(w, status, code, err.Error(), detailsOf(err))
}

// statusOf is the HTTP status and the error code for err.
func statusOf(err error) (int, string) {
	var forbidden *wiki.ForbiddenError
	var parseErr *search.ParseError
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return http.StatusServiceUnavailable, codeUnreachable
	case errors.Is(err, wiki.ErrInvalid), errors.As(err, &parseErr):
		return http.StatusBadRequest, "wiki_invalid"
	case errors.Is(err, wiki.ErrNotFound):
		return http.StatusNotFound, "wiki_unknown"
	case errors.Is(err, wiki.ErrExists):
		return http.StatusConflict, "wiki_exists"
	case errors.Is(err, wiki.ErrConflict):
		return http.StatusConflict, "wiki_conflict"
	case errors.Is(err, wiki.ErrFull):
		return http.StatusRequestEntityTooLarge, "wiki_full"
	case errors.As(err, &forbidden) && forbidden.Reason == "auth":
		return http.StatusUnauthorized, "wiki_forbidden"
	case errors.Is(err, wiki.ErrForbidden):
		return http.StatusForbidden, "wiki_forbidden"
	default:
		return http.StatusInternalServerError, codeInternal
	}
}

// detailsOf is the envelope's details for err, or nil.
func detailsOf(err error) map[string]any {
	var exists *wiki.ExistsError
	var conflict *wiki.ConflictError
	var forbidden *wiki.ForbiddenError
	var parseErr *search.ParseError
	switch {
	case errors.As(err, &exists):
		return map[string]any{"id": exists.ID}
	case errors.As(err, &conflict):
		return map[string]any{"etag": optional(conflict.ETag), "reason": conflict.Reason}
	case errors.As(err, &forbidden):
		return map[string]any{"reason": forbidden.Reason}
	case errors.As(err, &parseErr):
		return map[string]any{"column": parseErr.Column}
	case errors.Is(err, context.DeadlineExceeded):
		return map[string]any{"reason": "timeout"}
	default:
		return nil
	}
}

func (h *handler) health(w http.ResponseWriter, r *http.Request) {
	pages, err := h.countPages(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, HealthAnswer{Protocol: Protocol, Server: "ws " + h.version, Pages: pages, Warnings: []string{}})
}

// countPages is how many pages the backend holds.
func (h *handler) countPages(ctx context.Context) (int, error) {
	count, cursor := 0, ""
	for {
		res, err := h.backend.List(ctx, wiki.ListOptions{Limit: healthPageLimit, Cursor: cursor})
		if err != nil {
			return 0, err
		}
		count += len(res.Pages)
		if res.Next == "" {
			return count, nil
		}
		cursor = res.Next
	}
}

func (h *handler) listPages(w http.ResponseWriter, r *http.Request) {
	limit, err := intQuery(r, "limit", defaultPageLimit, maxPageLimit)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	q := r.URL.Query()
	res, err := h.backend.List(r.Context(), wiki.ListOptions{Prefix: q.Get("prefix"), Tag: q.Get("tag"), Limit: limit, Cursor: q.Get("cursor")})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, PagesAnswer{Pages: summariesOf(res.Pages), Next: optional(res.Next), Warnings: nonNilStrings(res.Warnings)})
}

func (h *handler) getPage(w http.ResponseWriter, r *http.Request) {
	page, err := h.backend.Get(r.Context(), wiki.PageRef{ID: r.PathValue("id")})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	full := pageOf(page)
	writeJSON(w, http.StatusOK, PageAnswer{Page: &full, Warnings: []string{}})
}

func (h *handler) putPage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body putBody
	if err := readJSON(w, r, &body); err != nil {
		h.fail(w, r, err)
		return
	}
	if !wiki.ValidID(id) {
		h.fail(w, r, fmt.Errorf("page id %q: %w", id, wiki.ErrInvalid))
		return
	}
	if err := wiki.ValidPath(body.Path); err != nil {
		h.fail(w, r, err)
		return
	}
	res, err := h.backend.Put(r.Context(), body.request(id))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if err := h.record(changeOf(res.Page.ID, res.Page.Path, res.Page.ETag, res.Page.UpdatedAt, false)); err != nil {
		h.fail(w, r, err)
		return
	}
	status := http.StatusOK
	if res.Created {
		status = http.StatusCreated
	}
	writeJSON(w, status, PutAnswer{Page: pageOf(res.Page), Created: res.Created, Warnings: nonNilStrings(res.Warnings)})
}

func (h *handler) movePage(w http.ResponseWriter, r *http.Request) {
	var body moveBody
	if err := readJSON(w, r, &body); err != nil {
		h.fail(w, r, err)
		return
	}
	if err := wiki.ValidPath(body.Path); err != nil {
		h.fail(w, r, err)
		return
	}
	req := &wiki.MoveRequest{ID: r.PathValue("id"), NewPath: body.Path, BaseETag: derefString(body.BaseETag), Rewrite: body.Rewrite}
	res, err := h.backend.Move(r.Context(), req)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if err := h.record(movedChanges(res)...); err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, MoveAnswer{Page: pageOf(res.Page), OldPath: res.OldPath, Rewritten: summariesOf(res.Rewritten), Warnings: nonNilStrings(res.Warnings)})
}

// movedChanges are the changes a move makes: the moved page and each page whose links it rewrote.
func movedChanges(res *wiki.MoveResult) []Change {
	changes := []Change{changeOf(res.Page.ID, res.Page.Path, res.Page.ETag, res.Page.UpdatedAt, false)}
	for i := range res.Rewritten {
		s := &res.Rewritten[i]
		changes = append(changes, changeOf(s.ID, s.Path, s.ETag, s.UpdatedAt, false))
	}
	return changes
}

func (h *handler) deletePage(w http.ResponseWriter, r *http.Request) {
	res, err := h.backend.Delete(r.Context(), r.PathValue("id"), r.URL.Query().Get("base_etag"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	removed := &res.Removed
	deletedAt := time.Now().UTC().Truncate(time.Second)
	if err := h.record(changeOf(removed.ID, removed.Path, removed.ETag, deletedAt, true)); err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, DeleteAnswer{Removed: summaryOf(removed), Warnings: nonNilStrings(res.Warnings)})
}

func (h *handler) pageLinks(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	page, err := h.backend.Get(r.Context(), wiki.PageRef{ID: id})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	outgoing, err := h.backend.Outgoing(r.Context(), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	summary := page.Summary()
	edges, err := h.backend.Backlinks(r.Context(), summary)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, LinksAnswer{Outgoing: rawsOf(outgoing), Backlinks: backlinksOf(edges), Warnings: []string{}})
}

func (h *handler) resolve(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")
	if path == "" {
		h.fail(w, r, fmt.Errorf("resolve needs a path: %w", wiki.ErrInvalid))
		return
	}
	page, err := h.backend.Get(r.Context(), wiki.PageRef{Path: path})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	summary := page.Summary()
	writeJSON(w, http.StatusOK, SummaryAnswer{Page: summaryOf(&summary), Warnings: []string{}})
}

func (h *handler) search(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	node, err := search.Parse(q.Get("q"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	limit, err := intQuery(r, "limit", defaultSearchLimit, maxSearchLimit)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	sortBy := q.Get("sort")
	if !validSort(sortBy) {
		h.fail(w, r, fmt.Errorf("sort %q is not updated or title: %w", sortBy, wiki.ErrInvalid))
		return
	}
	res, err := h.backend.Search(r.Context(), node, search.Options{Limit: limit, Sort: sortBy, Now: time.Now()})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, SearchAnswer{Results: hitsOf(res.Hits), Total: res.Total, Warnings: nonNilStrings(res.Warnings)})
}

func (h *handler) backlinks(w http.ResponseWriter, r *http.Request) {
	target, err := targetFromQuery(r.URL.Query())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	edges, err := h.backend.Backlinks(r.Context(), target)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, BacklinksAnswer{Backlinks: backlinksOf(edges), Warnings: []string{}})
}

func (h *handler) graph(w http.ResponseWriter, r *http.Request) {
	depth, err := intQuery(r, "depth", defaultGraphDepth, maxGraphDepth)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	limit, err := intQuery(r, "limit", 0, maxGraphLimit)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	opts := links.GraphOptions{Root: r.URL.Query().Get("root"), Depth: depth, Limit: limit}
	g, err := h.backend.Graph(r.Context(), opts)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, graphOf(g))
}

func (h *handler) changesFeed(w http.ResponseWriter, r *http.Request) {
	since, err := sinceQuery(r.URL.Query().Get("since"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	limit, err := intQuery(r, "limit", defaultChangeLimit, maxChangeLimit)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	changes, more, next, err := h.changes.Since(since, limit)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	entries := make([]ChangeEntry, 0, len(changes))
	for i := range changes {
		entries = append(entries, changeEntryOf(&changes[i]))
	}
	writeJSON(w, http.StatusOK, ChangesAnswer{Changes: entries, NextSince: formatTime(next), More: more, Warnings: []string{}})
}

func notFound(w http.ResponseWriter, _ *http.Request) {
	writeError(w, http.StatusNotFound, "wiki_unknown", "no such route")
}

// record appends each change to the feed.
func (h *handler) record(changes ...Change) error {
	for i := range changes {
		if err := h.changes.Append(changes[i]); err != nil {
			return fmt.Errorf("recording the change to page %s: %w", changes[i].ID, err)
		}
	}
	return nil
}

// readJSON decodes the request body into v. Unknown fields are refused, and a body over maxBodyBytes is wiki_full.
func readJSON(w http.ResponseWriter, r *http.Request, v any) error {
	body := http.MaxBytesReader(w, r.Body, maxBodyBytes)
	err := json.UnmarshalRead(body, v, json.RejectUnknownMembers(true))
	var tooBig *http.MaxBytesError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &tooBig):
		return fmt.Errorf("request body is over %d bytes: %w", maxBodyBytes, wiki.ErrFull)
	default:
		return fmt.Errorf("reading the request body: %w: %w", err, wiki.ErrInvalid)
	}
}

// request is the backend request for a PUT of id.
func (b *putBody) request(id string) *wiki.PutRequest {
	return &wiki.PutRequest{ID: id, Path: b.Path, Title: b.Title, Tags: b.Tags, Extra: b.Frontmatter, Body: b.Body, BaseETag: derefString(b.BaseETag), CreateOnly: b.CreateOnly}
}

// intQuery is the integer query parameter key: def when absent, else a value in 1 to hi.
func intQuery(r *http.Request, key string, def, hi int) (int, error) {
	raw := r.URL.Query().Get(key)
	if raw == "" {
		return def, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > hi {
		return 0, fmt.Errorf("%s must be 1 to %d: %w", key, hi, wiki.ErrInvalid)
	}
	return n, nil
}

// sinceQuery is the change feed's since time: the zero time when absent.
func sinceQuery(raw string) (time.Time, error) {
	if raw == "" {
		return time.Time{}, nil
	}
	since, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}, fmt.Errorf("since %q is not RFC 3339: %w", raw, wiki.ErrInvalid)
	}
	return since, nil
}

// validSort is true for the sort names search accepts.
func validSort(sortBy string) bool {
	switch sortBy {
	case "", "updated", "title":
		return true
	default:
		return false
	}
}

// targetFromQuery is the page named by a backlinks query: its scope and one of id, path or title.
func targetFromQuery(q url.Values) (wiki.Summary, error) {
	scope, err := wiki.ParseScope(q.Get("scope"))
	if err != nil {
		return wiki.Summary{}, fmt.Errorf("scope: %w: %w", err, wiki.ErrInvalid)
	}
	id, path, title := q.Get("id"), q.Get("path"), q.Get("title")
	if id == "" && path == "" && title == "" {
		return wiki.Summary{}, fmt.Errorf("backlinks need an id, a path or a title: %w", wiki.ErrInvalid)
	}
	return wiki.Summary{ID: id, Path: path, Title: title, Scope: scope}, nil
}

// changeOf is the change feed entry for one page.
func changeOf(id, path, etag string, updated time.Time, deleted bool) Change {
	return Change{ID: id, Path: path, ETag: etag, UpdatedAt: updated, Deleted: deleted}
}

// summariesOf is the wire form of each page.
func summariesOf(pages []wiki.Summary) []Summary {
	out := make([]Summary, 0, len(pages))
	for i := range pages {
		out = append(out, summaryOf(&pages[i]))
	}
	return out
}

// hitsOf is the wire form of each search hit.
func hitsOf(hits []search.Hit) []Hit {
	out := make([]Hit, 0, len(hits))
	for i := range hits {
		highlights := hits[i].Highlights
		if highlights == nil {
			highlights = [][2]int{}
		}
		out = append(out, Hit{Page: summaryOf(&hits[i].Summary), Score: hits[i].Score, Snippet: hits[i].Snippet, Highlights: highlights})
	}
	return out
}

// rawsOf is the wire form of each raw link.
func rawsOf(raws []links.Raw) []Raw {
	out := make([]Raw, 0, len(raws))
	for i := range raws {
		out = append(out, rawOf(&raws[i]))
	}
	return out
}

// backlinksOf is the wire form of each backlink.
func backlinksOf(edges []links.BacklinkEdge) []Backlink {
	out := make([]Backlink, 0, len(edges))
	for i := range edges {
		out = append(out, backlinkOf(&edges[i]))
	}
	return out
}

// derefString is s, or "" for nil.
func derefString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// writeError answers the {"error": …} envelope without details.
func writeError(w http.ResponseWriter, status int, code, message string) {
	writeErrorDetails(w, status, code, message, nil)
}

// writeErrorDetails answers the {"error": …} envelope with its details.
func writeErrorDetails(w http.ResponseWriter, status int, code, message string, details map[string]any) {
	writeJSON(w, status, envproto.ErrorEnvelope{Error: envproto.ReplyError{Code: code, Message: message, Details: details}})
}

// writeJSON answers with v as JSON.
func writeJSON(w http.ResponseWriter, status int, v any) {
	body, err := json.Marshal(v, json.FormatNilMapAsNull(true))
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body) // the status is sent, so a failed write has nobody to report to
}
