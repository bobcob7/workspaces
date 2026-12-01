package fsstore

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/bobcob7/workspaces/internal/wiki"
	"github.com/bobcob7/workspaces/internal/wiki/search"
)

// maxScanDepth is how many directories deep a scan reads under the page directory.
const maxScanDepth = 8

// scanned is a page read from its file, with the stat of that file.
type scanned struct {
	page *wiki.Page
	stat search.FileStat
}

// scanner walks one page directory through its root.
type scanner struct {
	scope    wiki.Scope
	root     *os.Root
	pages    []scanned
	warnings []string
	full     bool
}

// scan reads every page under the page directory. The pages come sorted by
// path, duplicate ids are made provisional, and the warnings name what was
// skipped. A missing page directory holds no pages.
func (s *Store) scan(ctx context.Context) ([]scanned, []string, error) {
	root, err := s.openRoot(false)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	defer closeRoot(root)
	sc := &scanner{scope: s.scope, root: root}
	if err := sc.walk(ctx, ".", 0); err != nil {
		return nil, nil, err
	}
	slices.SortFunc(sc.pages, comparePaths)
	sc.warnings = append(sc.warnings, keepUniqueIDs(sc.pages)...)
	return sc.pages, sc.warnings, nil
}

// walk visits dir, a directory depth levels below the page directory.
func (sc *scanner) walk(ctx context.Context, dir string, depth int) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("scanning %s: %w", sc.scope, err)
	}
	for _, entry := range sc.readDir(dir) {
		if sc.full {
			return nil
		}
		if err := sc.visit(ctx, dir, entry, depth); err != nil {
			return err
		}
	}
	return nil
}

func (sc *scanner) visit(ctx context.Context, dir string, entry fs.DirEntry, depth int) error {
	name := entry.Name()
	rel := path.Join(dir, name)
	switch {
	case strings.HasPrefix(name, "."):
	case entry.Type()&fs.ModeSymlink != 0:
		sc.warn("%s: symlink skipped", rel)
	case entry.IsDir():
		return sc.descend(ctx, rel, depth)
	case strings.HasSuffix(name, pageSuffix):
		sc.addPage(rel)
	}
	return nil
}

func (sc *scanner) descend(ctx context.Context, rel string, depth int) error {
	if depth+1 > maxScanDepth {
		sc.warn("%s: deeper than %d directories, ignored", rel, maxScanDepth)
		return nil
	}
	return sc.walk(ctx, rel, depth+1)
}

// addPage reads the page file at rel and keeps it, or warns why it was skipped.
func (sc *scanner) addPage(rel string) {
	if len(sc.pages) >= wiki.MaxPages {
		sc.warn("scan stopped at %d pages", wiki.MaxPages)
		sc.full = true
		return
	}
	data, info, err := sc.readFile(rel)
	if err != nil {
		sc.warn("%s: skipped: %v", rel, err)
		return
	}
	page, err := wiki.Parse(sc.scope, strings.TrimSuffix(rel, pageSuffix), data, info.ModTime())
	if err != nil {
		sc.warn("%s: skipped: %v", rel, err)
		return
	}
	stat := search.FileStat{Size: info.Size(), ModTime: info.ModTime().UnixNano(), SHA256: etagDigest(page.ETag)}
	sc.pages = append(sc.pages, scanned{page: page, stat: stat})
}

// readFile reads the file at rel through the root. It reads one byte past the
// page limit, so Parse can refuse a file that is too big without loading it all.
func (sc *scanner) readFile(rel string) ([]byte, fs.FileInfo, error) {
	file, err := sc.root.Open(rel)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return nil, nil, err
	}
	data, err := io.ReadAll(io.LimitReader(file, wiki.MaxPageBytes+1))
	if err != nil {
		return nil, nil, err
	}
	return data, info, nil
}

// readDir lists dir sorted by name. A directory that can't be read is skipped
// with a warning.
func (sc *scanner) readDir(dir string) []fs.DirEntry {
	file, err := sc.root.Open(dir)
	if err != nil {
		sc.warn("%s: skipped: %v", dir, err)
		return nil
	}
	defer func() { _ = file.Close() }()
	entries, err := file.ReadDir(-1)
	if err != nil {
		sc.warn("%s: skipped: %v", dir, err)
		return nil
	}
	slices.SortFunc(entries, compareNames)
	return entries
}

func (sc *scanner) warn(format string, args ...any) {
	sc.warnings = append(sc.warnings, fmt.Sprintf(format, args...))
}

// keepUniqueIDs gives a provisional id to each page whose id an earlier page
// already has, and returns a warning for each one. pages must be sorted by path.
func keepUniqueIDs(pages []scanned) []string {
	owners := map[string]string{}
	var warnings []string
	for _, item := range pages {
		page := item.page
		owner, taken := owners[page.ID]
		if !taken {
			owners[page.ID] = page.Path
			continue
		}
		warnings = append(warnings, fmt.Sprintf("%s: id %s is also used by %s", page.Path, page.ID, owner))
		page.ID = wiki.ProvisionalID(page.Scope, page.Path)
		page.IDProvisional = true
	}
	return warnings
}

func comparePaths(a, b scanned) int {
	return strings.Compare(a.page.Path, b.page.Path)
}

func compareNames(a, b fs.DirEntry) int {
	return strings.Compare(a.Name(), b.Name())
}

func findByID(pages []scanned, id string) *wiki.Page {
	for _, item := range pages {
		if item.page.ID == id {
			return item.page
		}
	}
	return nil
}

func findRef(pages []scanned, ref wiki.PageRef) *wiki.Page {
	if ref.ID != "" {
		return findByID(pages, ref.ID)
	}
	return findByPath(pages, ref.Path)
}

// findByPath is the page at target, or else the page that has target as an alias.
func findByPath(pages []scanned, target string) *wiki.Page {
	if page := findAt(pages, target); page != nil {
		return page
	}
	for _, item := range pages {
		if slices.Contains(item.page.Aliases, target) {
			return item.page
		}
	}
	return nil
}

// findAt is the page whose path is exactly target, or nil.
func findAt(pages []scanned, target string) *wiki.Page {
	for _, item := range pages {
		if item.page.Path == target {
			return item.page
		}
	}
	return nil
}

// takenBy is the page other than exceptID that has target as its path or as an
// alias, or nil.
func takenBy(pages []scanned, target, exceptID string) *wiki.Page {
	for _, item := range pages {
		page := item.page
		if page.ID != exceptID && (page.Path == target || slices.Contains(page.Aliases, target)) {
			return page
		}
	}
	return nil
}
