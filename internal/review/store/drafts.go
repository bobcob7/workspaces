package store

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/bobcob7/workspaces/internal/lockfile"
	"github.com/bobcob7/workspaces/internal/repo"
)

// draftsDir is the directory beside a commit's submissions that holds its
// drafts, by run and then profile. It's a directory, so list never reads it
// as a submission.
const draftsDir = "drafts"

// MaxDrafts is how many drafts of a profile one run keeps.
const MaxDrafts = 20

var (
	// runPattern is a run's name, which becomes a directory name: no
	// slash, and not "." or "..".
	runPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	// draftPattern is a draft's file name: its profile, and its number.
	draftPattern = regexp.MustCompile(`^([a-z0-9-]+)\.([1-9]\d*)\.json$`)
)

// Draft is one draft review a run kept for a profile before it submitted.
type Draft struct {
	Run     string
	Profile string
	N       int
	Path    string
	At      time.Time // the file's modification time
}

// SaveDraft keeps doc as run's next draft for profile, in
// drafts/<run>/<profile>.<n>.json. Past MaxDrafts it overwrites the newest.
func (s *Store) SaveDraft(ctx context.Context, id repo.ID, commit, run, profile string, doc []byte) (Draft, error) {
	if err := checkKey(commit, profile); err != nil {
		return Draft{}, err
	}
	if err := checkRun(run); err != nil {
		return Draft{}, err
	}
	dir := s.Dir(id, commit)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return Draft{}, fmt.Errorf("creating %s: %w", dir, err)
	}
	unlock, err := lockfile.Exclusive(ctx, filepath.Join(dir, lockName))
	if err != nil {
		return Draft{}, fmt.Errorf("locking %s: %w", dir, err)
	}
	defer unlock()
	runDir := filepath.Join(dir, draftsDir, run)
	for _, d := range []string{filepath.Dir(runDir), runDir} {
		if err = makeRealDir(d); err != nil {
			return Draft{}, err
		}
	}
	drafts, err := listDrafts(filepath.Join(dir, draftsDir), run)
	if err != nil {
		return Draft{}, err
	}
	n := nextDraft(drafts, profile)
	path := filepath.Join(runDir, profile+"."+strconv.Itoa(n)+".json")
	if err = writeFile(path, doc); err != nil {
		return Draft{}, fmt.Errorf("storing %s: %w", path, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		return Draft{}, fmt.Errorf("checking %s: %w", path, err)
	}
	return Draft{Run: run, Profile: profile, N: n, Path: path, At: info.ModTime()}, nil
}

// Drafts lists a commit's drafts, oldest first: those of run, or of every run
// when run is empty. A commit with none is an empty list.
func (s *Store) Drafts(ctx context.Context, id repo.ID, commit, run string) ([]Draft, error) {
	if !commitPattern.MatchString(commit) {
		return nil, fmt.Errorf("%q isn't a full commit", commit)
	}
	if run != "" {
		if err := checkRun(run); err != nil {
			return nil, err
		}
	}
	dir := s.Dir(id, commit)
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		return []Draft{}, nil
	}
	unlock, err := lockfile.Shared(ctx, filepath.Join(dir, lockName))
	if err != nil {
		return nil, fmt.Errorf("locking %s: %w", dir, err)
	}
	defer unlock()
	return listDrafts(filepath.Join(dir, draftsDir), run)
}

// CheckDraftDirs returns an error when something that isn't a directory is
// where run's drafts of the commit go, so none can be saved. Drafts lists that
// as no drafts.
func (s *Store) CheckDraftDirs(id repo.ID, commit, run string) error {
	if !commitPattern.MatchString(commit) {
		return fmt.Errorf("%q isn't a full commit", commit)
	}
	if err := checkRun(run); err != nil {
		return err
	}
	dir := filepath.Join(s.Dir(id, commit), draftsDir)
	for _, d := range []string{dir, filepath.Join(dir, run)} {
		info, err := os.Lstat(d)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("checking %s: %w", d, err)
		}
		if !info.IsDir() {
			return fmt.Errorf("%s isn't a directory", d)
		}
	}
	return nil
}

// checkRun refuses a run name that isn't a single directory name.
func checkRun(run string) error {
	if !runPattern.MatchString(run) {
		return fmt.Errorf("%q isn't a run name", run)
	}
	return nil
}

// makeRealDir creates path unless it exists, and refuses anything there that
// isn't a directory, including a symbolic link to one.
func makeRealDir(path string) error {
	if err := os.Mkdir(path, 0o750); err != nil && !errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("creating %s: %w", path, err)
	}
	ok, err := isRealDir(path)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%s isn't a directory", path)
	}
	return nil
}

// isRealDir reports whether path is a directory itself, not a symbolic link. A
// missing path isn't one.
func isRealDir(path string) (bool, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("checking %s: %w", path, err)
	}
	return info.IsDir(), nil
}

// nextDraft is the number of profile's next draft among drafts: the one
// after its highest, but MaxDrafts once there are that many, so the newest
// is overwritten.
func nextDraft(drafts []Draft, profile string) int {
	next := 1
	for _, d := range drafts {
		if d.Profile == profile && d.N >= next {
			next = d.N + 1
		}
	}
	return min(next, MaxDrafts)
}

// listDrafts reads the drafts in dir, the drafts directory of a commit: those
// of run, or of every run when run is empty, oldest first. Names that don't
// match, and symbolic links, are skipped. The caller holds the lock.
func listDrafts(dir, run string) ([]Draft, error) {
	runs, err := draftRuns(dir, run)
	if err != nil {
		return nil, err
	}
	drafts := []Draft{}
	for _, r := range runs {
		entries, err := os.ReadDir(filepath.Join(dir, r))
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", filepath.Join(dir, r), err)
		}
		for _, e := range entries {
			d, ok, err := draftOf(filepath.Join(dir, r), r, e)
			if err != nil {
				return nil, err
			}
			if ok {
				drafts = append(drafts, d)
			}
		}
	}
	slices.SortStableFunc(drafts, compareDrafts)
	return drafts, nil
}

// draftRuns lists the run directories of dir that listDrafts reads: run
// alone, or all of them when run is empty. A dir or run directory that is
// missing, or isn't a real directory, is no runs.
func draftRuns(dir, run string) ([]string, error) {
	if ok, err := isRealDir(dir); err != nil || !ok {
		return nil, err
	}
	if run != "" {
		if ok, err := isRealDir(filepath.Join(dir, run)); err != nil || !ok {
			return nil, err
		}
		return []string{run}, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", dir, err)
	}
	var runs []string
	for _, e := range entries {
		if e.IsDir() && runPattern.MatchString(e.Name()) {
			runs = append(runs, e.Name())
		}
	}
	return runs, nil
}

// draftOf reads one entry of run's directory as a draft. ok is false for
// anything that isn't a draft file, including a symbolic link.
func draftOf(dir, run string, e fs.DirEntry) (d Draft, ok bool, err error) {
	m := draftPattern.FindStringSubmatch(e.Name())
	if m == nil || !e.Type().IsRegular() {
		return Draft{}, false, nil
	}
	n, err := strconv.Atoi(m[2])
	if err != nil {
		return Draft{}, false, nil //nolint:nilerr // a number too large for an int is no draft.
	}
	info, err := e.Info()
	if err != nil {
		return Draft{}, false, fmt.Errorf("checking %s: %w", filepath.Join(dir, e.Name()), err)
	}
	return Draft{Run: run, Profile: m[1], N: n, Path: filepath.Join(dir, e.Name()), At: info.ModTime()}, true, nil
}

// compareDrafts orders by modification time, then run, profile and number.
func compareDrafts(a, b Draft) int {
	if c := a.At.Compare(b.At); c != 0 {
		return c
	}
	if c := strings.Compare(a.Run, b.Run); c != 0 {
		return c
	}
	if c := strings.Compare(a.Profile, b.Profile); c != 0 {
		return c
	}
	return a.N - b.N
}
