package store

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/bobcob7/workspaces/internal/lockfile"
	"github.com/bobcob7/workspaces/internal/repo"
)

// Snapshot is everything stored for one commit, read under one shared lock.
type Snapshot struct {
	Files      []File
	Decisions  Decisions // current findings, by <profile>:<id>
	Superseded Decisions // by <profile>.<n>:<id>
	Meta       []SubmissionMeta
}

// Snapshot reads everything stored for id at commit. A commit with nothing
// stored gives an empty Snapshot, not an error.
func (s *Store) Snapshot(ctx context.Context, id repo.ID, commit string) (*Snapshot, error) {
	if !commitPattern.MatchString(commit) {
		return nil, fmt.Errorf("%q isn't a full commit", commit)
	}
	dir := s.Dir(id, commit)
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		return &Snapshot{Files: []File{}, Decisions: Decisions{}, Superseded: Decisions{}, Meta: []SubmissionMeta{}}, nil
	}
	unlock, err := lockfile.Shared(ctx, filepath.Join(dir, lockName))
	if err != nil {
		return nil, fmt.Errorf("locking %s: %w", dir, err)
	}
	defer unlock()
	files, err := list(dir)
	if err != nil {
		return nil, err
	}
	file, err := readDecisions(dir)
	if err != nil {
		return nil, err
	}
	meta, err := readMeta(dir)
	if err != nil {
		return nil, err
	}
	superseded := file.Superseded
	if superseded == nil {
		superseded = Decisions{}
	}
	return &Snapshot{Files: files, Decisions: file.Decisions, Superseded: superseded, Meta: meta.Submissions}, nil
}
