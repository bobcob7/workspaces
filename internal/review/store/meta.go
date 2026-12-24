package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// metaName is the file in a commit's directory that records its
// submissions, in the order they were made. Its name doesn't match
// filePattern, so no reader takes it for a review.
const metaName = "submissions.meta.json"

// metaVersion is submissions.meta.json's version.
const metaVersion = 1

// The relations by which a finding can reopen the earlier one it names. The
// other one, "follows", raises a new concern.
const (
	RelationRepeats  = "repeats"
	RelationUnfixed  = "unfixed"
	RelationReverses = "reverses"
)

// PriorMeta is what is recorded about one finding's link to an earlier one.
type PriorMeta struct {
	Finding  string    `json:"finding"` // the new finding's id
	Ref      string    `json:"ref"`     // as the reviewer wrote it
	Commit   string    `json:"sha"`
	Profile  string    `json:"profile"`
	N        int       `json:"n"`
	ID       string    `json:"id"`
	Relation string    `json:"relation"`
	WhyNow   string    `json:"why_now"`
	Decision *Decision `json:"decision"` // as it was at the final submit
	// InheritedFrom is set when the earlier finding was undecided and Decision
	// is the skip it had repeated: the ref of the finding that was skipped.
	InheritedFrom string `json:"inherited_from,omitempty"`
	// unknown is the prior's other fields, written back as they were.
	unknown map[string]json.RawMessage
}

// Reopens reports whether p raises the earlier finding's concern again.
func (p *PriorMeta) Reopens() bool {
	return p.Relation == RelationRepeats || p.Relation == RelationUnfixed
}

// ReopensSkip reports whether p raises a skipped concern again.
func (p *PriorMeta) ReopensSkip() bool {
	return p.Reopens() && p.Decision != nil && p.Decision.Decision == DecisionSkip
}

// Unjustified reports whether p reopens something without saying why.
func (p *PriorMeta) Unjustified() bool {
	return strings.TrimSpace(p.WhyNow) == "" && (p.Relation == RelationReverses || p.ReopensSkip())
}

// UnmarshalJSON reads a prior, keeping the fields it doesn't know.
func (p *PriorMeta) UnmarshalJSON(data []byte) error {
	type known PriorMeta
	var k known
	unknown, err := unmarshalKeeping(data, &k, "finding", "ref", "sha", "profile", "n", "id", "relation", "why_now", "decision", "inherited_from")
	if err != nil {
		return err
	}
	k.unknown = unknown
	*p = PriorMeta(k)
	return nil
}

// MarshalJSON writes a prior with the fields it doesn't know.
func (p PriorMeta) MarshalJSON() ([]byte, error) {
	type known PriorMeta
	return marshalKeeping(known(p), p.unknown)
}

// SubmissionMeta is what is recorded about one submission.
type SubmissionMeta struct {
	Profile string    `json:"profile"`
	N       int       `json:"n"`
	Run     string    `json:"run"`
	At      time.Time `json:"at"`
	// Drafts is how many drafts this run had for the profile when it
	// submitted.
	Drafts int `json:"drafts"`
	// Priors are the findings' links to earlier ones: nil when they weren't
	// checked, empty when they were and there are none.
	Priors []PriorMeta `json:"priors"`
	// unknown is the entry's other fields, written back as they were: a
	// newer ws adds fields without changing the version.
	unknown map[string]json.RawMessage
}

// UnmarshalJSON reads an entry, keeping the fields it doesn't know.
func (m *SubmissionMeta) UnmarshalJSON(data []byte) error {
	type known SubmissionMeta
	var k known
	unknown, err := unmarshalKeeping(data, &k, "profile", "n", "run", "at", "drafts", "priors")
	if err != nil {
		return err
	}
	k.unknown = unknown
	*m = SubmissionMeta(k)
	return nil
}

// MarshalJSON writes an entry with the fields it doesn't know.
func (m SubmissionMeta) MarshalJSON() ([]byte, error) {
	type known SubmissionMeta
	return marshalKeeping(known(m), m.unknown)
}

// unmarshalKeeping reads the object data into known, and returns its fields
// other than names, or nil when there are none.
func unmarshalKeeping(data []byte, known any, names ...string) (map[string]json.RawMessage, error) {
	if err := json.Unmarshal(data, known); err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, err
	}
	for _, name := range names {
		delete(fields, name)
	}
	if len(fields) == 0 {
		return nil, nil //nolint:nilnil // no unknown fields is a nil map, not an error.
	}
	return fields, nil
}

// marshalKeeping writes known with the fields of unknown added.
func marshalKeeping(known any, unknown map[string]json.RawMessage) ([]byte, error) {
	data, err := json.Marshal(known)
	if err != nil || len(unknown) == 0 {
		return data, err
	}
	fields := map[string]json.RawMessage{}
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, err
	}
	maps.Copy(fields, unknown)
	return json.Marshal(fields)
}

// submissionsMeta is submissions.meta.json.
type submissionsMeta struct {
	Version     int              `json:"version"`
	Submissions []SubmissionMeta `json:"submissions"`
}

// readMeta reads dir's submissions.meta.json; a missing file is no
// submissions. A file that doesn't parse, or has another version, is an
// error.
func readMeta(dir string) (submissionsMeta, error) {
	path := filepath.Join(dir, metaName)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return submissionsMeta{Version: metaVersion, Submissions: []SubmissionMeta{}}, nil
	}
	if err != nil {
		return submissionsMeta{}, fmt.Errorf("reading %s: %w", path, err)
	}
	var meta submissionsMeta
	if err := json.Unmarshal(data, &meta); err != nil {
		return submissionsMeta{}, fmt.Errorf("reading %s: %w", path, err)
	}
	if meta.Version != metaVersion {
		return submissionsMeta{}, fmt.Errorf("reading %s: version %d isn't supported, only %d", path, meta.Version, metaVersion)
	}
	if meta.Submissions == nil {
		meta.Submissions = []SubmissionMeta{}
	}
	return meta, nil
}

// writeMeta adds entry to meta and stores it as dir's submissions.meta.json.
// An entry with the same profile and ordinal, left by a submission whose
// document was never written, is replaced. The caller holds dir's exclusive
// lock.
func writeMeta(dir string, meta submissionsMeta, entry SubmissionMeta) error {
	meta.Submissions = slices.DeleteFunc(meta.Submissions, func(m SubmissionMeta) bool {
		return m.Profile == entry.Profile && m.N == entry.N
	})
	meta.Submissions = append(meta.Submissions, entry)
	path := filepath.Join(dir, metaName)
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return fmt.Errorf("encoding %s: %w", path, err)
	}
	if err := writeFile(path, append(data, '\n')); err != nil {
		return fmt.Errorf("storing %s: %w", path, err)
	}
	return nil
}
