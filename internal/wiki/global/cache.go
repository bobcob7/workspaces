package global

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	json "encoding/json/v2"

	"github.com/bobcob7/workspaces/internal/wiki"
)

const (
	cacheVersion   = 1
	maxCachedPages = 20000
	maxCachedBytes = 256 << 20
	failureWindow  = 60 * time.Second
	metaName       = "meta.json"
	pagesName      = "pages"
	pageExt        = ".md"
	pathExt        = ".path"
)

// Cache is the offline copy of the global wiki, under
// CONFIG_DIR/wiki/cache/global. Pages are named by id; each has a sidecar
// file with its path, because the page file itself does not carry it.
type Cache struct {
	dir      string
	now      func() time.Time
	maxPages int
	maxBytes int64
}

// Status is what the cache last recorded about the server.
type Status struct {
	LastOKAt    *time.Time
	LastErrorAt *time.Time
	LastError   string
	LastSyncAt  *time.Time
}

// meta is meta.json: the server's last answers and the change feed position.
type meta struct {
	Version     int        `json:"version"`
	LastOKAt    *time.Time `json:"last_ok_at"`
	LastErrorAt *time.Time `json:"last_error_at"`
	LastError   string     `json:"last_error"`
	LastSyncAt  *time.Time `json:"last_sync_at"`
	Since       string     `json:"since"`
}

// OpenCache opens (and creates) the cache in dir. now is the clock; nil means time.Now.
func OpenCache(dir string, now func() time.Time) (*Cache, error) {
	if now == nil {
		now = time.Now
	}
	if err := os.MkdirAll(filepath.Join(dir, pagesName), 0o700); err != nil {
		return nil, fmt.Errorf("creating the wiki cache %s: %w", dir, err)
	}
	return &Cache{dir: dir, now: now, maxPages: maxCachedPages, maxBytes: maxCachedBytes}, nil
}

// RecentFailure is true within 60 s of a failed dial that no success has
// followed. Cross-scope operations skip the global scope meanwhile.
func (c *Cache) RecentFailure() bool {
	m, err := c.readMeta()
	if err != nil || m.LastErrorAt == nil {
		return false
	}
	if m.LastOKAt != nil && !m.LastOKAt.Before(*m.LastErrorAt) {
		return false
	}
	return c.now().Sub(*m.LastErrorAt) < failureWindow
}

// Status is what the cache last recorded.
func (c *Cache) Status() (Status, error) {
	m, err := c.readMeta()
	if err != nil {
		return Status{}, err
	}
	return Status{LastOKAt: m.LastOKAt, LastErrorAt: m.LastErrorAt, LastError: m.LastError, LastSyncAt: m.LastSyncAt}, nil
}

// RecordOK notes that the server answered.
func (c *Cache) RecordOK() error {
	m, err := c.readMeta()
	if err != nil {
		return err
	}
	now := c.now()
	m.LastOKAt = &now
	return c.writeMeta(m)
}

// RecordFailure notes that the server could not be reached, for reason.
func (c *Cache) RecordFailure(reason string) error {
	m, err := c.readMeta()
	if err != nil {
		return err
	}
	now := c.now()
	m.LastErrorAt = &now
	m.LastError = reason
	return c.writeMeta(m)
}

// Since is the change feed position: the timestamp to continue from, or "" for all.
func (c *Cache) Since() (string, error) {
	m, err := c.readMeta()
	return m.Since, err
}

// SetSince stores the change feed position.
func (c *Cache) SetSince(since string) error {
	m, err := c.readMeta()
	if err != nil {
		return err
	}
	m.Since = since
	return c.writeMeta(m)
}

// MarkSync notes that a sync finished now.
func (c *Cache) MarkSync() error {
	m, err := c.readMeta()
	if err != nil {
		return err
	}
	now := c.now()
	m.LastSyncAt = &now
	return c.writeMeta(m)
}

// Store writes p into the cache after the internal/wiki rules accept it, then
// evicts the least recently read pages past the limits.
func (c *Cache) Store(p *wiki.Page) error {
	if !wiki.ValidID(p.ID) {
		return fmt.Errorf("caching page %q: %w", p.ID, wiki.ErrInvalid)
	}
	if err := validatePage(p, c.now()); err != nil {
		return err
	}
	if err := writeFile(c.pagePath(p.ID), wiki.Render(p)); err != nil {
		return err
	}
	if err := writeFile(c.sidecarPath(p.ID), []byte(p.Path)); err != nil {
		return err
	}
	return c.evict()
}

// validatePage is nil when p is a page the internal/wiki rules accept, with its own id.
func validatePage(p *wiki.Page, now time.Time) error {
	parsed, err := wiki.Parse(p.Scope, p.Path, wiki.Render(p), now)
	if err != nil {
		return fmt.Errorf("page %s from the global wiki: %w", p.ID, err)
	}
	if parsed.ID != p.ID {
		return fmt.Errorf("page %s from the global wiki has id %s in its front matter: %w", p.ID, parsed.ID, wiki.ErrInvalid)
	}
	return nil
}

// Remove drops the cached page with id, if there is one.
func (c *Cache) Remove(id string) error {
	if !wiki.ValidID(id) {
		return nil
	}
	for _, path := range []string{c.pagePath(id), c.sidecarPath(id)} {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("removing cached page %s: %w", id, err)
		}
	}
	return nil
}

// Find is the cached page that ref names, its read marking the file as used.
func (c *Cache) Find(ref wiki.PageRef) (*wiki.Page, error) {
	if ref.ID != "" {
		return c.load(ref.ID)
	}
	pages, _, err := c.Pages()
	if err != nil {
		return nil, err
	}
	for _, p := range pages {
		if p.Path == ref.Path || slices.Contains(p.Aliases, ref.Path) {
			return c.load(p.ID)
		}
	}
	return nil, fmt.Errorf("no cached page at %s: %w", ref.Path, wiki.ErrNotFound)
}

// Pages is every cached page that the rules accept. A file they refuse is
// dropped, and named in the warnings.
func (c *Cache) Pages() ([]*wiki.Page, []string, error) {
	entries, err := os.ReadDir(filepath.Join(c.dir, pagesName))
	if err != nil {
		return nil, nil, fmt.Errorf("listing the wiki cache: %w", err)
	}
	var pages []*wiki.Page
	var warnings []string
	for _, entry := range entries {
		id, ok := strings.CutSuffix(entry.Name(), pageExt)
		if !ok {
			continue
		}
		p, err := c.load(id)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("dropped cached page %s: %v", id, err))
			if rmErr := c.Remove(id); rmErr != nil {
				return nil, nil, rmErr
			}
			continue
		}
		pages = append(pages, p)
	}
	return pages, warnings, nil
}

// load reads the cached page with id, and marks it as read.
func (c *Cache) load(id string) (*wiki.Page, error) {
	if !wiki.ValidID(id) {
		return nil, fmt.Errorf("cached page id %q: %w", id, wiki.ErrInvalid)
	}
	data, err := os.ReadFile(c.pagePath(id)) //nolint:gosec // G304: id is validated and names a file in the cache.
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("no cached page %s: %w", id, wiki.ErrNotFound)
	}
	if err != nil {
		return nil, fmt.Errorf("reading cached page %s: %w", id, err)
	}
	pathData, err := os.ReadFile(c.sidecarPath(id)) //nolint:gosec // G304: as above.
	if err != nil {
		return nil, fmt.Errorf("reading the path of cached page %s: %w", id, err)
	}
	now := c.now()
	if err := os.Chtimes(c.pagePath(id), now, now); err != nil {
		return nil, fmt.Errorf("marking cached page %s as read: %w", id, err)
	}
	page, err := wiki.Parse(globalScope(), string(pathData), data, now)
	if err != nil {
		return nil, err
	}
	if page.ID != id {
		return nil, fmt.Errorf("cached page %s has id %s in its front matter: %w", id, page.ID, wiki.ErrInvalid)
	}
	return page, nil
}

// evict removes the least recently read pages while the cache is over its limits.
func (c *Cache) evict() error {
	entries, err := os.ReadDir(filepath.Join(c.dir, pagesName))
	if err != nil {
		return fmt.Errorf("listing the wiki cache: %w", err)
	}
	stats := c.stats(entries)
	slices.SortFunc(stats, func(a, b pageStat) int { return a.modTime.Compare(b.modTime) })
	total := c.totalBytes(stats)
	for len(stats) > c.maxPages || total > c.maxBytes {
		if err := c.Remove(stats[0].id); err != nil {
			return err
		}
		total -= stats[0].size
		stats = stats[1:]
	}
	return nil
}

// pageStat is one cached page's file size and last read time.
type pageStat struct {
	id      string
	size    int64
	modTime time.Time
}

// stats is the cached pages among entries, with their sizes.
func (c *Cache) stats(entries []fs.DirEntry) []pageStat {
	var out []pageStat
	for _, entry := range entries {
		id, ok := strings.CutSuffix(entry.Name(), pageExt)
		if !ok {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		out = append(out, pageStat{id: id, size: info.Size(), modTime: info.ModTime()})
	}
	return out
}

func (c *Cache) totalBytes(stats []pageStat) int64 {
	var total int64
	for i := range stats {
		total += stats[i].size
	}
	return total
}

// Totals is the number of cached pages and their bytes.
func (c *Cache) Totals() (int, int64, error) {
	entries, err := os.ReadDir(filepath.Join(c.dir, pagesName))
	if err != nil {
		return 0, 0, fmt.Errorf("listing the wiki cache: %w", err)
	}
	stats := c.stats(entries)
	return len(stats), c.totalBytes(stats), nil
}

func (c *Cache) readMeta() (meta, error) {
	data, err := os.ReadFile(filepath.Join(c.dir, metaName)) //nolint:gosec // G304: a fixed file in the cache.
	if errors.Is(err, fs.ErrNotExist) {
		return meta{Version: cacheVersion}, nil
	}
	if err != nil {
		return meta{}, fmt.Errorf("reading the cache meta: %w", err)
	}
	var m meta
	if err := json.Unmarshal(data, &m); err != nil {
		return meta{}, fmt.Errorf("reading the cache meta: %w", err)
	}
	return m, nil
}

func (c *Cache) writeMeta(m meta) error {
	m.Version = cacheVersion
	data, err := json.Marshal(m)
	if err != nil {
		return fmt.Errorf("encoding the cache meta: %w", err)
	}
	return writeFile(filepath.Join(c.dir, metaName), data)
}

func (c *Cache) pagePath(id string) string {
	return filepath.Join(c.dir, pagesName, id+pageExt)
}

func (c *Cache) sidecarPath(id string) string {
	return filepath.Join(c.dir, pagesName, id+pathExt)
}

// writeFile replaces path with data, owner-only, through a rename.
func writeFile(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("writing %s: %w", filepath.Base(path), err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("replacing %s: %w", filepath.Base(path), err)
	}
	return nil
}
