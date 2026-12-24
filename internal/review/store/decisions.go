package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/bobcob7/workspaces/internal/lockfile"
	"github.com/bobcob7/workspaces/internal/repo"
	"github.com/bobcob7/workspaces/internal/review/collect"
)

// decisionsName is the file in a commit's directory that holds the
// decisions on its findings (ADR 0040). list skips it, and no profile may
// be called decisions.
const decisionsName = "decisions.json"

// decisionsVersion is decisions.json's version.
const decisionsVersion = 1

// What a person chose to do with a finding.
const (
	DecisionComment = "comment"
	DecisionFix     = "fix"
	DecisionSkip    = "skip"
)

// Who made a decision.
const (
	AuthorityPerson = "person"
	AuthorityAgent  = "agent"
)

// Decision is the choice made on one finding.
type Decision struct {
	// Decision is DecisionComment, DecisionFix, or DecisionSkip.
	Decision string `json:"decision"`
	// Suggestion is the index of the chosen suggestion for a fix, or nil.
	Suggestion *int      `json:"suggestion"`
	Note       string    `json:"note"`
	At         time.Time `json:"at"`
	// Done is set once the decision has been acted on.
	Done *Done `json:"done"`
	// Authority is AuthorityPerson or AuthorityAgent, or nil for a decision made
	// before it was recorded.
	Authority *string `json:"authority"`
	// By is the agent's workspace id, or nil.
	By *string `json:"by"`
	// AuthorityReason is why the call counted as an agent's, or nil for a
	// person and for a decision made before it was recorded.
	AuthorityReason *string `json:"authority_reason"`
}

// Done is how a decision was acted on (ADR 0041): one of Commented and
// FixSent is set.
type Done struct {
	// Commented is the URL of the posted review.
	Commented string `json:"commented,omitempty"`
	// FixSent is the agent the fix was sent to.
	FixSent string    `json:"fix_sent,omitempty"`
	At      time.Time `json:"at"`
}

// Decisions are the decisions on a commit's findings, by qualified id.
type Decisions map[string]Decision

// decisionsFile is decisions.json.
type decisionsFile struct {
	Version   int       `json:"version"`
	Decisions Decisions `json:"decisions"`
	// Superseded are decisions on superseded submissions' findings, by
	// <profile>.<n>:<id>, n being the submission file's ordinal.
	Superseded Decisions `json:"superseded,omitempty"`
}

// Report combines the submissions for id at commit, as Collect does, and
// reads their decisions, both under one shared lock.
func (s *Store) Report(ctx context.Context, id repo.ID, commit string) (*collect.Result, Decisions, error) {
	if !commitPattern.MatchString(commit) {
		return nil, nil, fmt.Errorf("%q isn't a full commit", commit)
	}
	dir := s.Dir(id, commit)
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		result, err := assemble(ctx, id, commit, []File{})
		return result, Decisions{}, err
	}
	unlock, err := lockfile.Shared(ctx, filepath.Join(dir, lockName))
	if err != nil {
		return nil, nil, fmt.Errorf("locking %s: %w", dir, err)
	}
	defer unlock()
	result, err := collectDir(ctx, id, commit, dir)
	if err != nil {
		return nil, nil, err
	}
	file, err := readDecisions(dir)
	if err != nil {
		return nil, nil, err
	}
	return result, file.Decisions, nil
}

// Decide lets change edit the decisions for id at commit, given the
// combined report, and stores them if it returns nil. It holds the
// directory's exclusive lock throughout, so the findings change can see
// are the ones its decisions are stored against.
func (s *Store) Decide(ctx context.Context, id repo.ID, commit string, change func(*collect.Result, Decisions) error) error {
	if !commitPattern.MatchString(commit) {
		return fmt.Errorf("%q isn't a full commit", commit)
	}
	dir := s.Dir(id, commit)
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		// Nothing was submitted, so there's nothing to decide on, and
		// nothing to store.
		result, err := assemble(ctx, id, commit, []File{})
		if err != nil {
			return err
		}
		return change(result, Decisions{})
	}
	unlock, err := lockfile.Exclusive(ctx, filepath.Join(dir, lockName))
	if err != nil {
		return fmt.Errorf("locking %s: %w", dir, err)
	}
	defer unlock()
	result, err := collectDir(ctx, id, commit, dir)
	if err != nil {
		return err
	}
	file, err := readDecisions(dir)
	if err != nil {
		return err
	}
	if err := change(result, file.Decisions); err != nil {
		return err
	}
	return writeDecisions(dir, file)
}

// archiveDecisions moves profile's decisions to superseded, under the
// ordinal n that its superseded submission got, so that they outlive the
// resubmission. The same id in the new submission can be a different
// finding, so it must not inherit them. The caller holds dir's exclusive
// lock.
func archiveDecisions(dir, profile string, n int) error {
	file, err := readDecisions(dir)
	if err != nil {
		return err
	}
	archived := false
	for id, d := range file.Decisions {
		rest, ok := strings.CutPrefix(id, profile+":")
		if !ok {
			continue
		}
		if file.Superseded == nil {
			file.Superseded = Decisions{}
		}
		file.Superseded[fmt.Sprintf("%s.%d:%s", profile, n, rest)] = d
		delete(file.Decisions, id)
		archived = true
	}
	if !archived {
		return nil
	}
	return writeDecisions(dir, file)
}

// readDecisions reads dir's decisions.json; a missing file is no
// decisions.
func readDecisions(dir string) (decisionsFile, error) {
	path := filepath.Join(dir, decisionsName)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return decisionsFile{Version: decisionsVersion, Decisions: Decisions{}}, nil
	}
	if err != nil {
		return decisionsFile{}, fmt.Errorf("reading %s: %w", path, err)
	}
	var file decisionsFile
	if err := json.Unmarshal(data, &file); err != nil {
		return decisionsFile{}, fmt.Errorf("reading %s: %w", path, err)
	}
	if file.Version != decisionsVersion {
		return decisionsFile{}, fmt.Errorf("reading %s: version %d isn't supported, only %d", path, file.Version, decisionsVersion)
	}
	if file.Decisions == nil {
		file.Decisions = Decisions{}
	}
	return file, nil
}

// writeDecisions stores file as dir's decisions.json. The caller holds
// dir's exclusive lock.
func writeDecisions(dir string, file decisionsFile) error {
	path := filepath.Join(dir, decisionsName)
	file.Version = decisionsVersion
	data, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return fmt.Errorf("encoding %s: %w", path, err)
	}
	if err := writeFile(path, append(data, '\n')); err != nil {
		return fmt.Errorf("storing %s: %w", path, err)
	}
	return nil
}
