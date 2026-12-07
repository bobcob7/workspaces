package envscope

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/bobcob7/workspaces/internal/envproto"
	"github.com/bobcob7/workspaces/internal/lockfile"
)

const (
	retainedName     = "retained.json"
	retainedLockName = "retained.lock"
	retainedVersion  = 1
	// maxRetainedBytes bounds the file read into memory (ADR 0092 D2).
	maxRetainedBytes = 1 << 20
)

// ErrRetainedVersion is a retained.json whose version isn't 1. It is never rewritten.
var ErrRetainedVersion = errors.New("retained steps file version isn't 1")

// Seen is the last done count the controller saw for a remote child that its environment's snapshot listed.
type Seen struct {
	Environment string    `json:"environment"`
	Workspace   string    `json:"workspace"`
	Done        int       `json:"done"`
	SeenAt      time.Time `json:"seen_at"`
}

// RetainedEntry is a removed remote child whose done steps its parent keeps.
type RetainedEntry struct {
	Environment string    `json:"environment"`
	Workspace   string    `json:"workspace"`
	Parent      Parent    `json:"parent"`
	Done        int       `json:"done"`
	RemovedAt   time.Time `json:"removed_at"`
}

// retainedFile is CONFIG_DIR/environments/retained.json.
type retainedFile struct {
	Version  int             `json:"version"`
	Seen     []Seen          `json:"seen"`
	Retained []RetainedEntry `json:"retained"`
}

// RetainedStore is the controller's record of remote children's done steps (ADR 0092 D2).
type RetainedStore struct {
	path string
	lock string
}

// NewRetainedStore is the retained store in environmentsDir (retained.json, retained.lock).
func NewRetainedStore(environmentsDir string) *RetainedStore {
	return &RetainedStore{
		path: filepath.Join(environmentsDir, retainedName),
		lock: filepath.Join(environmentsDir, retainedLockName),
	}
}

// RetainedOf is the retained store in the same directory as ledger.
func RetainedOf(ledger *Ledger) *RetainedStore {
	return NewRetainedStore(filepath.Dir(ledger.path))
}

// Load returns the seen and retained entries; a missing file is empty. A
// version other than 1 is ErrRetainedVersion.
func (r *RetainedStore) Load(ctx context.Context) ([]Seen, []RetainedEntry, error) {
	unlock, err := lockfile.Shared(ctx, r.lock)
	if err != nil {
		return nil, nil, fmt.Errorf("locking retained steps: %w", err)
	}
	defer unlock()
	f, err := r.read()
	if err != nil {
		return nil, nil, err
	}
	return f.Seen, f.Retained, nil
}

// See records that the remote child (env, ws) has done steps done. It writes
// nothing when the recorded count is already done.
func (r *RetainedStore) See(ctx context.Context, env, ws string, done int, at time.Time) error {
	return r.update(ctx, func(f *retainedFile) bool {
		i := slices.IndexFunc(f.Seen, func(s Seen) bool { return s.Environment == env && s.Workspace == ws })
		if i >= 0 && f.Seen[i].Done == done {
			return false
		}
		s := Seen{Environment: env, Workspace: ws, Done: done, SeenAt: at.UTC()}
		if i >= 0 {
			f.Seen[i] = s
		} else {
			f.Seen = append(f.Seen, s)
		}
		return true
	})
}

// Drop forgets the seen count of the remote child (env, ws). When retain is
// set, parent isn't nil and the last seen count is above zero, the child is
// retained under parent with that count.
func (r *RetainedStore) Drop(ctx context.Context, env, ws string, parent *Parent, retain bool, at time.Time) error {
	return r.update(ctx, func(f *retainedFile) bool {
		i := slices.IndexFunc(f.Seen, func(s Seen) bool { return s.Environment == env && s.Workspace == ws })
		if i < 0 {
			return false
		}
		done := f.Seen[i].Done
		f.Seen = slices.Delete(f.Seen, i, i+1)
		if !retain || parent == nil || done <= 0 {
			return true
		}
		entry := RetainedEntry{Environment: env, Workspace: ws, Parent: *parent, Done: done, RemovedAt: at.UTC()}
		if j := slices.IndexFunc(f.Retained, func(e RetainedEntry) bool { return e.Environment == env && e.Workspace == ws }); j >= 0 {
			f.Retained[j] = entry
		} else {
			f.Retained = append(f.Retained, entry)
		}
		return true
	})
}

// Forget deletes every retained entry whose parent is (parentEnv, w) for w in
// parents, and returns how many it deleted.
func (r *RetainedStore) Forget(ctx context.Context, parentEnv string, parents []string) (int, error) {
	n := 0
	err := r.update(ctx, func(f *retainedFile) bool {
		before := len(f.Retained)
		f.Retained = slices.DeleteFunc(f.Retained, func(e RetainedEntry) bool {
			return e.Parent.Environment == parentEnv && slices.Contains(parents, e.Parent.Workspace)
		})
		n = before - len(f.Retained)
		return n > 0
	})
	return n, err
}

// update applies mutate to the file under the exclusive lock and writes it
// when mutate reports a change. The result is validated before it is written.
func (r *RetainedStore) update(ctx context.Context, mutate func(*retainedFile) bool) error {
	unlock, err := lockfile.Exclusive(ctx, r.lock)
	if err != nil {
		return fmt.Errorf("locking retained steps: %w", err)
	}
	defer unlock()
	f, err := r.read()
	if err != nil {
		return err
	}
	if !mutate(&f) {
		return nil
	}
	if err := validateRetained(&f); err != nil {
		return err
	}
	return r.write(&f)
}

// read decodes the file; the caller holds the lock. A missing file is empty.
func (r *RetainedStore) read() (retainedFile, error) {
	info, err := os.Stat(r.path)
	if errors.Is(err, fs.ErrNotExist) {
		return retainedFile{Version: retainedVersion, Seen: []Seen{}, Retained: []RetainedEntry{}}, nil
	}
	if err != nil {
		return retainedFile{}, fmt.Errorf("reading retained steps: %w", err)
	}
	if info.Size() > maxRetainedBytes {
		return retainedFile{}, fmt.Errorf("%w: retained steps file is over %d bytes", ErrInvalid, maxRetainedBytes)
	}
	data, err := os.ReadFile(r.path)
	if err != nil {
		return retainedFile{}, fmt.Errorf("reading retained steps: %w", err)
	}
	var head struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal(data, &head); err != nil {
		return retainedFile{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	if head.Version != retainedVersion {
		return retainedFile{}, fmt.Errorf("%w: found version %d", ErrRetainedVersion, head.Version)
	}
	var f retainedFile
	if err := decodeStrict(data, &f); err != nil {
		return retainedFile{}, err
	}
	if err := validateRetained(&f); err != nil {
		return retainedFile{}, err
	}
	return f, nil
}

// write replaces the file; the caller holds the exclusive lock.
func (r *RetainedStore) write(f *retainedFile) error {
	f.Version = retainedVersion
	if f.Seen == nil {
		f.Seen = []Seen{}
	}
	if f.Retained == nil {
		f.Retained = []RetainedEntry{}
	}
	data, err := json.Marshal(f)
	if err != nil {
		return fmt.Errorf("encoding retained steps: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(r.path), 0o700); err != nil {
		return fmt.Errorf("creating the retained steps directory: %w", err)
	}
	return writeAtomic(r.path, data)
}

// validateRetained checks both lists: their length, every entry's ids and
// done range, and that no child appears twice in a list.
func validateRetained(f *retainedFile) error {
	if len(f.Seen) > MaxLedgerEntries || len(f.Retained) > MaxLedgerEntries {
		return fmt.Errorf("%w: more than %d entries in a list", ErrInvalid, MaxLedgerEntries)
	}
	if err := validateSeen(f.Seen); err != nil {
		return err
	}
	return validateRetainedEntries(f.Retained)
}

// validateSeen checks each seen child's id and done range, and that none repeats.
func validateSeen(seen []Seen) error {
	keys := make(map[key]bool, len(seen))
	for _, s := range seen {
		if !envproto.ValidID(s.Environment) || !validWorkspaceID(s.Workspace) || s.Done < 0 || s.Done > MaxRollupSteps {
			return fmt.Errorf("%w: retained seen entry %q/%q", ErrInvalid, s.Environment, s.Workspace)
		}
		k := key{s.Environment, s.Workspace}
		if keys[k] {
			return fmt.Errorf("%w: seen entry %q/%q twice", ErrInvalid, s.Environment, s.Workspace)
		}
		keys[k] = true
	}
	return nil
}

// validateRetainedEntries checks each retained child's id, parent and done range, and that none repeats.
func validateRetainedEntries(retained []RetainedEntry) error {
	keys := make(map[key]bool, len(retained))
	for _, e := range retained {
		if !envproto.ValidID(e.Environment) || !validWorkspaceID(e.Workspace) || e.Done < 0 || e.Done > MaxRollupSteps {
			return fmt.Errorf("%w: retained entry %q/%q", ErrInvalid, e.Environment, e.Workspace)
		}
		if !validID(e.Parent.Environment) || !validWorkspaceID(e.Parent.Workspace) {
			return fmt.Errorf("%w: retained parent %q/%q", ErrInvalid, e.Parent.Environment, e.Parent.Workspace)
		}
		k := key{e.Environment, e.Workspace}
		if keys[k] {
			return fmt.Errorf("%w: retained entry %q/%q twice", ErrInvalid, e.Environment, e.Workspace)
		}
		keys[k] = true
	}
	return nil
}
