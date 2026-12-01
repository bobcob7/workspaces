package convo

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/bobcob7/workspaces/internal/lockfile"
	"github.com/bobcob7/workspaces/internal/wiki"
)

// Limits and names of the desktop's transcript scan (W22, C11).
const (
	// MaxScanCitations is how many citing messages one scan carries.
	MaxScanCitations = 1000
	// MaxScanKeyBytes is the longest message key a scan carries.
	MaxScanKeyBytes = 128
	// MaxSeen is how many (message, page) pairs the state remembers.
	MaxSeen = 4096

	scanFile        = "wiki-citations.json"
	scanLock        = "wiki-citations.lock"
	workspaceRecord = "workspace.toml"
	maxWorkspaceID  = 128
	seenSeparator   = "\x1f"
)

// ErrNoWorkspace is a scan for a workspace whose record is gone.
var ErrNoWorkspace = errors.New("no such workspace")

// Citation is one message of a transcript that names wiki pages.
type Citation struct {
	Key  string
	At   time.Time
	Refs []wiki.Ref
}

// Scan is what the desktop found in a workspace's transcript since its
// cursor: the citing messages, and where it read up to. Name and Root are the
// workspace's display name and tree root, recorded with each citation.
type Scan struct {
	Workspace  string
	Name       string
	Root       string
	Transcript string
	Offset     int64
	Citations  []Citation
}

// ScanResult is what RecordScan did: the stored offset, how many (message,
// page) pairs it recorded, and how many it skipped because they were recorded
// before, name no page, or repeat within the scan. Failed is how many couldn't
// be written; then the offset isn't moved, so they are sent again.
type ScanResult struct {
	Offset   int64
	Recorded int
	Skipped  int
	Failed   int
	Warnings []string
}

// Cursor is a workspace's stored scan position.
type Cursor struct {
	Workspace  string
	Transcript string
	Offset     int64
	UpdatedAt  time.Time
}

// scanState is state/<id>/wiki-citations.json.
type scanState struct {
	Version    int       `json:"version"`
	Transcript string    `json:"transcript"`
	Offset     int64     `json:"offset"`
	Seen       []string  `json:"seen"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// pagePairs is what one page gets from a scan: a link per citing message, and
// the seen keys of those messages.
type pagePairs struct {
	page  PageInfo
	links []NewLink
	keys  []string
}

// CheckScan is ErrInvalid unless s is a scan RecordScan accepts.
func CheckScan(s *Scan) error {
	switch {
	case !validWorkspaceID(s.Workspace):
		return fmt.Errorf("%w: %q is not a workspace id", wiki.ErrInvalid, s.Workspace)
	case s.Offset < 0:
		return fmt.Errorf("%w: offset %d is negative", wiki.ErrInvalid, s.Offset)
	case len(s.Citations) > MaxScanCitations:
		return fmt.Errorf("%w: at most %d citations at once, not %d", wiki.ErrInvalid, MaxScanCitations, len(s.Citations))
	}
	return checkKeys(s.Citations)
}

// checkKeys is ErrInvalid unless every citation has a key of 1 to
// MaxScanKeyBytes bytes.
func checkKeys(citations []Citation) error {
	for i := range citations {
		k := citations[i].Key
		if k == "" || len(k) > MaxScanKeyBytes {
			return fmt.Errorf("%w: citation %d's key must be 1 to %d bytes", wiki.ErrInvalid, i, MaxScanKeyBytes)
		}
	}
	return nil
}

// validWorkspaceID reports whether id could name a workspace: one path
// element, not hidden, at most 128 bytes, no control characters.
func validWorkspaceID(id string) bool {
	if id == "" || len(id) > maxWorkspaceID || strings.HasPrefix(id, ".") {
		return false
	}
	return !strings.ContainsFunc(id, func(r rune) bool { return r == '/' || r == '\\' || r < ' ' || r == 0x7f })
}

// RecordScan records the citations in scan that weren't recorded before, as
// cited links on the pages resolve names, and stores the cursor and the pairs
// it recorded in <stateDir>/<workspace>/wiki-citations.json, under that
// workspace's lock. A reference resolve doesn't name is skipped. A pair is
// added to seen only once its link is written.
func RecordScan(ctx context.Context, stateDir, linksDir string, scan *Scan, resolve func(wiki.Ref) (PageInfo, bool)) (ScanResult, error) {
	if err := CheckScan(scan); err != nil {
		return ScanResult{}, err
	}
	dir := filepath.Join(stateDir, scan.Workspace)
	if err := requireWorkspace(dir, scan.Workspace); err != nil {
		return ScanResult{}, err
	}
	unlock, err := lockfile.Exclusive(ctx, filepath.Join(dir, scanLock))
	if err != nil {
		return ScanResult{}, fmt.Errorf("locking the scan of %s: %w", scan.Workspace, err)
	}
	defer unlock()
	if err = requireWorkspace(dir, scan.Workspace); err != nil {
		return ScanResult{}, err
	}
	state, err := readScanState(dir)
	if err != nil {
		return ScanResult{}, err
	}
	res := recordPairs(ctx, linksDir, scan, resolve, &state)
	advanceCursor(&state, scan, res.Failed == 0, time.Now().UTC().Truncate(time.Second))
	if err := writeScanState(dir, &state); err != nil {
		return ScanResult{}, err
	}
	res.Offset = state.Offset
	return res, nil
}

// recordPairs records the unseen (message, page) pairs of scan, one Record per
// page, and adds the recorded keys to state.Seen. Once ctx is done, the rest
// count as failed without being tried.
func recordPairs(ctx context.Context, linksDir string, scan *Scan, resolve func(wiki.Ref) (PageInfo, bool), state *scanState) ScanResult {
	var res ScanResult
	pending, order := unseenPairs(scan, resolve, state.Seen, &res)
	for _, id := range order {
		p := pending[id]
		if ctx.Err() != nil {
			res.Failed += len(p.keys)
			continue
		}
		if err := Record(ctx, linksDir, p.page, p.links...); err != nil {
			res.Failed += len(p.keys)
			res.Warnings = append(res.Warnings, fmt.Sprintf("%s: citation not recorded: %v", id, err))
			continue
		}
		res.Recorded += len(p.keys)
		state.Seen = append(state.Seen, p.keys...)
	}
	return res
}

// unseenPairs groups scan's citations by page, leaving out pairs in seen and
// repeats within the scan; skipped ones are counted in res.
func unseenPairs(scan *Scan, resolve func(wiki.Ref) (PageInfo, bool), seen []string, res *ScanResult) (map[string]*pagePairs, []string) {
	pending := make(map[string]*pagePairs)
	var order []string
	done := make(map[string]bool, len(seen))
	for _, k := range seen {
		done[k] = true
	}
	for i := range scan.Citations {
		c := &scan.Citations[i]
		for _, ref := range c.Refs {
			page, ok := resolve(ref)
			if !ok {
				res.Skipped++
				continue
			}
			key := c.Key + seenSeparator + page.ID
			if done[key] {
				res.Skipped++
				continue
			}
			done[key] = true
			addPair(pending, &order, page, c, scan)
			pending[page.ID].keys = append(pending[page.ID].keys, key)
		}
	}
	return pending, order
}

// addPair adds the cited link of citation c, in scan, to page's pairs.
func addPair(pending map[string]*pagePairs, order *[]string, page PageInfo, c *Citation, scan *Scan) {
	p, ok := pending[page.ID]
	if !ok {
		p = &pagePairs{page: page}
		pending[page.ID] = p
		*order = append(*order, page.ID)
	}
	p.links = append(p.links, NewLink{Workspace: scan.Workspace, Name: scan.Name, Root: scan.Root, Action: ActionCited, At: c.At})
}

// advanceCursor keeps the larger offset for the same transcript, and takes
// scan's for a new one, when move is true; seen keeps its newest MaxSeen
// pairs.
func advanceCursor(state *scanState, scan *Scan, move bool, now time.Time) {
	if move && (scan.Transcript != state.Transcript || scan.Offset > state.Offset) {
		state.Transcript, state.Offset = scan.Transcript, scan.Offset
	}
	if over := len(state.Seen) - MaxSeen; over > 0 {
		state.Seen = slices.Clone(state.Seen[over:])
	}
	state.Version = FormatVersion
	state.UpdatedAt = now
}

// requireWorkspace is ErrNoWorkspace unless dir holds a workspace record.
func requireWorkspace(dir, id string) error {
	_, err := os.Stat(filepath.Join(dir, workspaceRecord))
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%w: %s", ErrNoWorkspace, id)
	}
	if err != nil {
		return fmt.Errorf("reading %s: %w", dir, err)
	}
	return nil
}

// Cursors is every workspace's stored scan cursor under stateDir; a state
// that can't be read is skipped and named in the warnings.
func Cursors(stateDir string) ([]Cursor, []string, error) {
	entries, err := os.ReadDir(stateDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("reading %s: %w", stateDir, err)
	}
	var cursors []Cursor
	var warnings []string
	for _, e := range entries {
		if !e.IsDir() || !validWorkspaceID(e.Name()) {
			continue
		}
		c, ok, err := readCursor(filepath.Join(stateDir, e.Name()), e.Name())
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("%s: %v", e.Name(), err))
		}
		if ok {
			cursors = append(cursors, c)
		}
	}
	return cursors, warnings, nil
}

// readCursor is workspace id's cursor in dir, and whether it has one.
func readCursor(dir, id string) (Cursor, bool, error) {
	data, err := readFile(dir, scanFile)
	if errors.Is(err, fs.ErrNotExist) {
		return Cursor{}, false, nil
	}
	if err != nil {
		return Cursor{}, false, fmt.Errorf("reading %s: %w", filepath.Join(dir, scanFile), err)
	}
	state, err := parseScanState(filepath.Join(dir, scanFile), data)
	if err != nil {
		return Cursor{}, false, err
	}
	return Cursor{Workspace: id, Transcript: state.Transcript, Offset: state.Offset, UpdatedAt: state.UpdatedAt}, true, nil
}

// readScanState reads dir's state; a missing file is a new state. A newer
// version is ErrNewer, so an older ws never rewrites it.
func readScanState(dir string) (scanState, error) {
	data, err := readFile(dir, scanFile)
	if errors.Is(err, fs.ErrNotExist) {
		return scanState{Version: FormatVersion}, nil
	}
	if err != nil {
		return scanState{}, fmt.Errorf("reading %s: %w", filepath.Join(dir, scanFile), err)
	}
	return parseScanState(filepath.Join(dir, scanFile), data)
}

// parseScanState decodes a scan state read from path.
func parseScanState(path string, data []byte) (scanState, error) {
	var state scanState
	if err := json.Unmarshal(data, &state); err != nil {
		return scanState{}, fmt.Errorf("reading %s: %w: %w", path, wiki.ErrInvalid, err)
	}
	if state.Version > FormatVersion {
		return scanState{}, fmt.Errorf("reading %s: %w", path, ErrNewer)
	}
	return state, nil
}

// writeScanState writes dir's state.
func writeScanState(dir string, state *scanState) error {
	data, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("encoding %s: %w", scanFile, err)
	}
	return writeFileAtomic(dir, scanFile, data)
}
