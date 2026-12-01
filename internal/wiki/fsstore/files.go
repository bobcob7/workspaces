package fsstore

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/bobcob7/workspaces/internal/lockfile"
	"github.com/bobcob7/workspaces/internal/wiki"
)

const (
	pageSuffix = ".md"
	tempPrefix = ".tmp-"
	tempBytes  = 8
	etagPrefix = "sha256:"
)

// fileStat is what a scan learns of a page file. T6 reads it for index upkeep.
type fileStat struct {
	size    int64
	modTime int64
	sha256  string
}

func pageFile(pagePath string) string {
	return pagePath + pageSuffix
}

func (s *Store) timestamp() time.Time {
	return s.now().UTC().Truncate(time.Second)
}

// openRoot opens the page directory as an os.Root, creating it when create is
// set. A missing directory the caller did not ask to create wraps fs.ErrNotExist.
func (s *Store) openRoot(create bool) (*os.Root, error) {
	if create {
		if err := os.MkdirAll(s.pageDir, s.dirMode); err != nil {
			return nil, fmt.Errorf("creating %s: %w", s.pageDir, err)
		}
	}
	root, err := os.OpenRoot(s.pageDir)
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", s.pageDir, err)
	}
	return root, nil
}

// closeRoot releases a root. It is only read or written through, so a close
// error has nothing to report.
func closeRoot(root *os.Root) {
	_ = root.Close()
}

// lock takes the scope lock, waiting at most LockWait. A wait that runs out is
// a busy conflict.
func (s *Store) lock(ctx context.Context) (func(), error) {
	waitCtx, cancel := context.WithTimeout(ctx, s.lockWait)
	defer cancel()
	unlock, err := lockfile.Exclusive(waitCtx, s.lockPath)
	if errors.Is(err, context.DeadlineExceeded) {
		return nil, &wiki.ConflictError{Reason: "busy"}
	}
	if err != nil {
		return nil, fmt.Errorf("locking %s: %w", s.scope, err)
	}
	return unlock, nil
}

// writeFileAtomic writes data to name under root through a temp file that is
// renamed over name. A symlink on name's path is refused.
func (s *Store) writeFileAtomic(root *os.Root, name string, data []byte) error {
	if err := refuseSymlinks(root, name); err != nil {
		return err
	}
	dir := path.Dir(name)
	if err := root.MkdirAll(dir, s.dirMode); err != nil {
		return fmt.Errorf("creating %s: %w", dir, err)
	}
	temp, err := tempName(dir)
	if err != nil {
		return err
	}
	file, err := root.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, s.fileMode)
	if err != nil {
		return fmt.Errorf("creating %s: %w", temp, err)
	}
	if err := writeAndClose(file, data); err != nil {
		_ = root.Remove(temp) // The write error is the one to report.
		return fmt.Errorf("writing %s: %w", temp, err)
	}
	if err := root.Rename(temp, name); err != nil {
		_ = root.Remove(temp) // The rename error is the one to report.
		return fmt.Errorf("renaming %s to %s: %w", temp, name, err)
	}
	return nil
}

func tempName(dir string) (string, error) {
	buf := make([]byte, tempBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("drawing a temp file name: %w", err)
	}
	return path.Join(dir, tempPrefix+hex.EncodeToString(buf)), nil
}

func writeAndClose(file *os.File, data []byte) error {
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return err
	}
	return file.Close()
}

// refuseSymlinks is ErrInvalid when name, or a directory above it, is a
// symlink. Components that don't exist yet are fine: the write creates them.
func refuseSymlinks(root *os.Root, name string) error {
	parts := strings.Split(name, "/")
	for i := range parts {
		info, err := root.Lstat(strings.Join(parts[:i+1], "/"))
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("checking %s: %w", name, err)
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return fmt.Errorf("%s goes through a symlink: %w", name, wiki.ErrInvalid)
		}
	}
	return nil
}

// removeEmptyDirs removes the directories above pagePath that a move or delete
// left empty. A directory that still holds files is kept.
func removeEmptyDirs(root *os.Root, pagePath string) {
	for dir := path.Dir(pagePath); dir != "."; dir = path.Dir(dir) {
		if err := root.Remove(dir); err != nil {
			return
		}
	}
}

// renderPage is the file for page, and the page as reading that file back
// gives it. The read-back is the check that the file meets the page rules.
func (s *Store) renderPage(page *wiki.Page, now time.Time) ([]byte, *wiki.Page, error) {
	data := wiki.Render(page)
	parsed, err := wiki.Parse(s.scope, page.Path, data, now)
	if err != nil {
		return nil, nil, fmt.Errorf("page %s: %w", page.Path, err)
	}
	return data, parsed, nil
}

// validatePut checks what the page file can't check for itself: the path of a
// create, and the value types Render accepts in Extra.
func validatePut(req *wiki.PutRequest) error {
	if req.ID == "" {
		if err := wiki.ValidPath(req.Path); err != nil {
			return err
		}
	}
	return validateExtra(req.Extra)
}

func validateExtra(extra map[string]any) error {
	for key, value := range extra {
		switch value.(type) {
		case string, int64, float64, bool, []string:
		default:
			return fmt.Errorf("front matter key %s has type %T: %w", key, value, wiki.ErrInvalid)
		}
	}
	return nil
}

// putTarget checks req against the scope's pages. It returns the page an
// update replaces (nil for a create) and the id to write.
func (s *Store) putTarget(req *wiki.PutRequest, pages []scanned) (*wiki.Page, string, error) {
	if req.ID != "" {
		return updateTarget(req, pages)
	}
	return s.createTarget(req, pages)
}

func updateTarget(req *wiki.PutRequest, pages []scanned) (*wiki.Page, string, error) {
	page := findByID(pages, req.ID)
	if page == nil {
		return nil, "", fmt.Errorf("page %s: %w", req.ID, wiki.ErrNotFound)
	}
	if req.Path != page.Path {
		return nil, "", fmt.Errorf("page %s is at %s, not %s: move it instead: %w", req.ID, page.Path, req.Path, wiki.ErrInvalid)
	}
	if err := checkBaseETag(req.BaseETag, page.ETag); err != nil {
		return nil, "", err
	}
	return page, page.ID, nil
}

func (s *Store) createTarget(req *wiki.PutRequest, pages []scanned) (*wiki.Page, string, error) {
	if req.CreateOnly {
		if taken := takenBy(pages, req.Path, ""); taken != nil {
			return nil, "", &wiki.ExistsError{ID: taken.ID}
		}
	}
	holder := findAt(pages, req.Path)
	if err := checkBaseETag(req.BaseETag, etagOf(holder)); err != nil {
		return nil, "", err
	}
	if holder == nil && len(pages) >= wiki.MaxPages {
		return nil, "", fmt.Errorf("scope %s holds %d pages: %w", s.scope, wiki.MaxPages, wiki.ErrFull)
	}
	id, err := wiki.NewID(s.random)
	if err != nil {
		return nil, "", err
	}
	if findByID(pages, id) != nil {
		return nil, "", &wiki.ExistsError{ID: id}
	}
	return nil, id, nil
}

// movableTo is the page req.ID names, when it may move to req.NewPath.
func movableTo(pages []scanned, req *wiki.MoveRequest) (*wiki.Page, error) {
	page := findByID(pages, req.ID)
	if page == nil {
		return nil, fmt.Errorf("page %s: %w", req.ID, wiki.ErrNotFound)
	}
	if err := checkBaseETag(req.BaseETag, page.ETag); err != nil {
		return nil, err
	}
	if page.Path == req.NewPath {
		return nil, fmt.Errorf("page %s is already at %s: %w", req.ID, req.NewPath, wiki.ErrInvalid)
	}
	if taken := takenBy(pages, req.NewPath, page.ID); taken != nil {
		return nil, &wiki.ExistsError{ID: taken.ID}
	}
	return page, nil
}

// newPageState is the page a put writes. An update keeps the prior page's
// created_at and aliases.
func newPageState(scope wiki.Scope, req *wiki.PutRequest, id string, prior *wiki.Page, now time.Time) *wiki.Page {
	page := &wiki.Page{
		ID:        id,
		Scope:     scope,
		Path:      req.Path,
		Title:     req.Title,
		Tags:      lowerTags(req.Tags),
		Extra:     req.Extra,
		Body:      req.Body,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if prior != nil {
		page.CreatedAt = prior.CreatedAt
		page.Aliases = prior.Aliases
	}
	return page
}

func lowerTags(tags []string) []string {
	lowered := slices.Clone(tags)
	for i := range lowered {
		lowered[i] = strings.ToLower(lowered[i])
	}
	return lowered
}

// aliasesAfterMove is the alias list once a page leaves oldPath: the new path
// is no longer an alias, the old one is, and the oldest drop past MaxAliases.
func aliasesAfterMove(aliases []string, oldPath, newPath string) []string {
	kept := slices.DeleteFunc(slices.Clone(aliases), func(alias string) bool {
		return alias == oldPath || alias == newPath
	})
	kept = append(kept, oldPath)
	if over := len(kept) - wiki.MaxAliases; over > 0 {
		kept = kept[over:]
	}
	return kept
}

// checkBaseETag is a conflict when base is set and is not the current etag.
func checkBaseETag(base, current string) error {
	if base == "" || base == current {
		return nil
	}
	return &wiki.ConflictError{ETag: current, Reason: "etag"}
}

func etagOf(page *wiki.Page) string {
	if page == nil {
		return ""
	}
	return page.ETag
}

// etagDigest is the hex digest of an etag, for the file stat.
func etagDigest(etag string) string {
	return strings.TrimPrefix(etag, etagPrefix)
}
