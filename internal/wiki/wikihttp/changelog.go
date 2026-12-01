package wikihttp

import (
	"encoding/json/v2"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	changesFile     = "changes.json"
	maxChanges      = 50000
	changeRetention = 30 * 24 * time.Hour
)

// Change is a put, move or delete recorded for the change feed.
type Change struct {
	ID        string    `json:"id"`
	Path      string    `json:"path"`
	ETag      string    `json:"etag"`
	UpdatedAt time.Time `json:"updated_at"`
	Deleted   bool      `json:"deleted"`
}

// FileChangeLog is a ChangeLog in <dir>/changes.json (≤ 50 000 entries, older than 30 days dropped).
type FileChangeLog struct {
	path string
	now  func() time.Time
	mu   sync.Mutex
}

// NewFileChangeLog is the change log kept in dir, pruned against now (time.Now when nil).
func NewFileChangeLog(dir string, now func() time.Time) *FileChangeLog {
	if now == nil {
		now = time.Now
	}
	return &FileChangeLog{path: filepath.Join(dir, changesFile), now: now}
}

// Since returns the changes after since, oldest first, at most limit of them
// unless the next one shares the last one's timestamp, along with whether
// more follow and the time to continue from.
func (l *FileChangeLog) Since(since time.Time, limit int) ([]Change, bool, time.Time, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	entries, err := l.load()
	if err != nil {
		return nil, false, since, err
	}
	page, more := pageAfter(entries, since, limit)
	next := since
	if len(page) > 0 {
		next = page[len(page)-1].UpdatedAt
	}
	return page, more, next, nil
}

// Append records c and prunes the log.
func (l *FileChangeLog) Append(c Change) error { //nolint:gocritic // hugeParam: the ChangeLog interface fixes a value parameter.
	l.mu.Lock()
	defer l.mu.Unlock()
	entries, err := l.load()
	if err != nil {
		return err
	}
	return l.save(prune(append(entries, c), l.now()))
}

// pageAfter is the entries newer than since, up to limit. A timestamp is
// never split across pages, so a page can run past limit to finish one.
func pageAfter(entries []Change, since time.Time, limit int) ([]Change, bool) {
	page := []Change{}
	for _, c := range entries {
		if !c.UpdatedAt.After(since) {
			continue
		}
		if len(page) > 0 && len(page) >= limit && !c.UpdatedAt.Equal(page[len(page)-1].UpdatedAt) {
			return page, true
		}
		page = append(page, c)
	}
	return page, false
}

// prune keeps the entries newer than the retention window, the newest maxChanges of them.
func prune(entries []Change, now time.Time) []Change {
	cutoff := now.Add(-changeRetention)
	kept := make([]Change, 0, len(entries))
	for _, c := range entries {
		if !c.UpdatedAt.Before(cutoff) {
			kept = append(kept, c)
		}
	}
	if len(kept) > maxChanges {
		return kept[len(kept)-maxChanges:]
	}
	return kept
}

// load reads the log; a missing file is an empty log.
func (l *FileChangeLog) load() ([]Change, error) {
	data, err := os.ReadFile(l.path) //nolint:gosec // G703: the state directory is the server's own.
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", l.path, err)
	}
	var entries []Change
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, fmt.Errorf("decoding %s: %w", l.path, err)
	}
	return entries, nil
}

// save replaces the log with entries, written to a temporary file first.
func (l *FileChangeLog) save(entries []Change) error {
	data, err := json.Marshal(entries)
	if err != nil {
		return fmt.Errorf("encoding %s: %w", l.path, err)
	}
	if err := os.MkdirAll(filepath.Dir(l.path), 0o700); err != nil { //nolint:gosec // G703: the state directory is the server's own.
		return fmt.Errorf("creating the directory of %s: %w", l.path, err)
	}
	tmp := l.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil { //nolint:gosec // G703: the state directory is the server's own.
		return fmt.Errorf("writing %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, l.path); err != nil { //nolint:gosec // G703: the state directory is the server's own.
		return fmt.Errorf("replacing %s: %w", l.path, err)
	}
	return nil
}
