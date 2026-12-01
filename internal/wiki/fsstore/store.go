// Package fsstore keeps one wiki scope as Markdown files under a page
// directory, with its lock and trash under a metadata directory (ADR 0088).
package fsstore

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/bobcob7/workspaces/internal/wiki"
)

// DefaultTrashDays is the trash retention of CONFIG_DIR scopes (W7). A zero
// Options.TrashDays keeps no trash, so a caller that wants the default passes
// this value.
const DefaultTrashDays = 30

const (
	defaultLockWait = 5 * time.Second
	defaultFileMode = fs.FileMode(0o600)
	defaultDirMode  = fs.FileMode(0o700)
	maxListLimit    = 1000
	lockName        = ".lock"
)

// Options tune a Store. A zero value takes the default noted on each field.
type Options struct {
	Random    io.Reader        // page ids; crypto/rand when nil
	Now       func() time.Time // time.Now when nil
	Log       *slog.Logger     // discards when nil
	TrashDays int              // days a deleted page stays in the trash; 0 keeps none
	FileMode  fs.FileMode      // 0600 when zero; 0644 for repo scopes
	DirMode   fs.FileMode      // 0700 when zero; 0755 for repo scopes
	LockWait  time.Duration    // 5 s when zero
}

// Store is one scope's wiki kept as files.
type Store struct {
	scope     wiki.Scope
	pageDir   string
	metaDir   string
	lockPath  string
	random    io.Reader
	now       func() time.Time
	log       *slog.Logger
	trashDays int
	fileMode  fs.FileMode
	dirMode   fs.FileMode
	lockWait  time.Duration
}

// Open returns the store for scope. Its page files live in pageDir; its lock
// and trash live in metaDir. Open touches no file: the first write creates
// the directories.
func Open(scope wiki.Scope, pageDir, metaDir string, opts Options) (*Store, error) {
	if scope.String() == "" {
		return nil, fmt.Errorf("opening a wiki scope with no kind: %w", wiki.ErrInvalid)
	}
	return newStore(scope, pageDir, metaDir, opts), nil
}

func newStore(scope wiki.Scope, pageDir, metaDir string, opts Options) *Store {
	s := &Store{
		scope:     scope,
		pageDir:   pageDir,
		metaDir:   metaDir,
		lockPath:  filepath.Join(metaDir, lockName),
		random:    opts.Random,
		now:       opts.Now,
		log:       opts.Log,
		trashDays: opts.TrashDays,
		fileMode:  opts.FileMode,
		dirMode:   opts.DirMode,
		lockWait:  opts.LockWait,
	}
	if s.random == nil {
		s.random = rand.Reader
	}
	if s.now == nil {
		s.now = time.Now
	}
	if s.log == nil {
		s.log = slog.New(slog.DiscardHandler)
	}
	if s.fileMode == 0 {
		s.fileMode = defaultFileMode
	}
	if s.dirMode == 0 {
		s.dirMode = defaultDirMode
	}
	if s.lockWait == 0 {
		s.lockWait = defaultLockWait
	}
	return s
}

// Scope is the scope the store serves.
func (s *Store) Scope() wiki.Scope {
	return s.scope
}

// Get returns the page with ref.ID, or else the page at ref.Path or with that
// path as an alias.
func (s *Store) Get(ctx context.Context, ref wiki.PageRef) (*wiki.Page, error) {
	if ref.ID == "" && ref.Path == "" {
		return nil, fmt.Errorf("a page needs an id or a path: %w", wiki.ErrInvalid)
	}
	pages, _, err := s.scan(ctx)
	if err != nil {
		return nil, err
	}
	page := findRef(pages, ref)
	if page == nil {
		return nil, fmt.Errorf("page %s in %s: %w", refName(ref), s.scope, wiki.ErrNotFound)
	}
	return page, nil
}

// List returns one page of the pages whose path has the prefix and, when set,
// the tag. Pages come sorted by path; Next is the cursor for the next page.
func (s *Store) List(ctx context.Context, opts wiki.ListOptions) (wiki.ListResult, error) {
	limit, err := listLimit(opts.Limit)
	if err != nil {
		return wiki.ListResult{}, err
	}
	pages, warnings, err := s.scan(ctx)
	if err != nil {
		return wiki.ListResult{}, err
	}
	result := wiki.ListResult{Pages: []wiki.Summary{}, Warnings: warnings}
	for _, item := range pages {
		if !matchesList(item.page, opts) {
			continue
		}
		if len(result.Pages) == limit {
			result.Next = result.Pages[len(result.Pages)-1].Path
			break
		}
		result.Pages = append(result.Pages, item.page.Summary())
	}
	return result, nil
}

// Put creates a page when req.ID is "" and updates the page with req.ID
// otherwise. The result is the page as reading its file back gives it.
// A create at a path another page holds replaces that page's file under a new
// id, with no trash copy, unless CreateOnly refuses it.
func (s *Store) Put(ctx context.Context, req *wiki.PutRequest) (*wiki.PutResult, error) {
	if err := validatePut(req); err != nil {
		return nil, err
	}
	unlock, err := s.lock(ctx)
	if err != nil {
		return nil, err
	}
	defer unlock()
	root, err := s.openRoot(true)
	if err != nil {
		return nil, err
	}
	defer closeRoot(root)
	pages, warnings, err := s.scan(ctx)
	if err != nil {
		return nil, err
	}
	prior, id, err := s.putTarget(req, pages)
	if err != nil {
		return nil, err
	}
	now := s.timestamp()
	data, parsed, err := s.renderPage(newPageState(s.scope, req, id, prior, now), now)
	if err != nil {
		return nil, err
	}
	if err := s.writeFileAtomic(root, pageFile(req.Path), data); err != nil {
		return nil, err
	}
	s.prune(now)
	return &wiki.PutResult{Page: parsed, Created: prior == nil, Warnings: warnings}, nil
}

// Move renames the page with req.ID to req.NewPath and keeps its old path as an
// alias. With req.Rewrite, links to the old path in the scope's other pages are
// rewritten to the new path.
func (s *Store) Move(ctx context.Context, req *wiki.MoveRequest) (*wiki.MoveResult, error) {
	if err := wiki.ValidPath(req.NewPath); err != nil {
		return nil, err
	}
	unlock, err := s.lock(ctx)
	if err != nil {
		return nil, err
	}
	defer unlock()
	root, err := s.openRoot(true)
	if err != nil {
		return nil, err
	}
	defer closeRoot(root)
	pages, warnings, err := s.scan(ctx)
	if err != nil {
		return nil, err
	}
	page, err := movableTo(pages, req)
	if err != nil {
		return nil, err
	}
	now := s.timestamp()
	moved := *page
	moved.Path = req.NewPath
	moved.Aliases = aliasesAfterMove(page.Aliases, page.Path, req.NewPath)
	moved.UpdatedAt = now
	rewritten := []wiki.Summary{}
	if req.Rewrite {
		if rewritten, err = s.rewriteLinked(root, pages, page, req.NewPath, now); err != nil {
			return nil, err
		}
	}
	data, parsed, err := s.renderPage(&moved, now)
	if err != nil {
		return nil, err
	}
	if err := s.writeFileAtomic(root, pageFile(req.NewPath), data); err != nil {
		return nil, err
	}
	if err := root.Remove(pageFile(page.Path)); err != nil {
		return nil, fmt.Errorf("removing %s: %w", page.Path, err)
	}
	removeEmptyDirs(root, page.Path)
	s.prune(now)
	return &wiki.MoveResult{Page: parsed, OldPath: page.Path, Rewritten: rewritten, Warnings: warnings}, nil
}

// Delete removes the page with id, keeping a copy in the trash for TrashDays
// when that is set. A stale baseETag is a conflict.
func (s *Store) Delete(ctx context.Context, id, baseETag string) (*wiki.DeleteResult, error) {
	unlock, err := s.lock(ctx)
	if err != nil {
		return nil, err
	}
	defer unlock()
	root, err := s.openRoot(true)
	if err != nil {
		return nil, err
	}
	defer closeRoot(root)
	pages, warnings, err := s.scan(ctx)
	if err != nil {
		return nil, err
	}
	page := findByID(pages, id)
	if page == nil {
		return nil, fmt.Errorf("page %s in %s: %w", id, s.scope, wiki.ErrNotFound)
	}
	if err = checkBaseETag(baseETag, page.ETag); err != nil {
		return nil, err
	}
	now := s.timestamp()
	result := &wiki.DeleteResult{Removed: page.Summary(), Warnings: warnings}
	result.Trash, err = s.trashPage(root, page, now)
	if err != nil {
		return nil, err
	}
	if err := root.Remove(pageFile(page.Path)); err != nil {
		return nil, fmt.Errorf("removing %s: %w", page.Path, err)
	}
	removeEmptyDirs(root, page.Path)
	s.prune(now)
	return result, nil
}

func (s *Store) prune(now time.Time) {
	if err := s.pruneTrash(now); err != nil {
		s.log.Warn("pruning wiki trash", "scope", s.scope.String(), "error", err)
	}
}

func refName(ref wiki.PageRef) string {
	if ref.ID != "" {
		return ref.ID
	}
	return ref.Path
}

func listLimit(limit int) (int, error) {
	switch {
	case limit == 0:
		return maxListLimit, nil
	case limit < 0 || limit > maxListLimit:
		return 0, fmt.Errorf("list limit %d is not 1 to %d: %w", limit, maxListLimit, wiki.ErrInvalid)
	}
	return limit, nil
}

func matchesList(page *wiki.Page, opts wiki.ListOptions) bool {
	if opts.Cursor != "" && page.Path <= opts.Cursor {
		return false
	}
	hasTag := opts.Tag == "" || slices.Contains(page.Tags, strings.ToLower(opts.Tag))
	return strings.HasPrefix(page.Path, opts.Prefix) && hasTag
}
