package fsstore

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/bobcob7/workspaces/internal/wiki"
)

const (
	trashDir   = ".trash"
	trashStamp = "20060102T150405Z"
)

// trashPage keeps a copy of page in the trash and returns the copy's path. It
// returns "" and keeps nothing when TrashDays is 0.
func (s *Store) trashPage(root *os.Root, page *wiki.Page, now time.Time) (string, error) {
	if s.trashDays == 0 {
		return "", nil
	}
	data, err := root.ReadFile(pageFile(page.Path))
	if err != nil {
		return "", fmt.Errorf("reading %s: %w", page.Path, err)
	}
	dir := filepath.Join(s.metaDir, trashDir)
	if err := os.MkdirAll(dir, s.dirMode); err != nil {
		return "", fmt.Errorf("creating %s: %w", dir, err)
	}
	target := filepath.Join(dir, trashName(page.ID, now))
	if err := writeNewFile(target, data, s.fileMode); err != nil {
		return "", err
	}
	return target, nil
}

// writeNewFile creates name with data. It fails rather than replace a file.
func writeNewFile(name string, data []byte, mode fs.FileMode) error {
	file, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return fmt.Errorf("creating %s: %w", name, err)
	}
	if err := writeAndClose(file, data); err != nil {
		_ = os.Remove(name) // The write error is the one to report.
		return fmt.Errorf("writing %s: %w", name, err)
	}
	return nil
}

// trashName is the trash file name of page id deleted at now.
func trashName(id string, now time.Time) string {
	return id + "-" + now.UTC().Format(trashStamp) + pageSuffix
}

// trashTime is the time a trash file name records, or false for a name that
// trashName did not write.
func trashTime(name string) (time.Time, bool) {
	stem, found := strings.CutSuffix(name, pageSuffix)
	if !found {
		return time.Time{}, false
	}
	_, stamp, found := strings.CutLast(stem, "-")
	if !found {
		return time.Time{}, false
	}
	when, err := time.Parse(trashStamp, stamp)
	if err != nil {
		return time.Time{}, false
	}
	return when, true
}

// pruneTrash removes the trash files that are older than TrashDays.
func (s *Store) pruneTrash(now time.Time) error {
	if s.trashDays == 0 {
		return nil
	}
	dir := filepath.Join(s.metaDir, trashDir)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("reading %s: %w", dir, err)
	}
	cutoff := now.Add(-time.Duration(s.trashDays) * 24 * time.Hour)
	for _, entry := range entries {
		trashed, ok := trashTime(entry.Name())
		if !ok || !trashed.Before(cutoff) {
			continue
		}
		if err := os.Remove(filepath.Join(dir, entry.Name())); err != nil {
			return fmt.Errorf("removing trash file %s: %w", entry.Name(), err)
		}
	}
	return nil
}
