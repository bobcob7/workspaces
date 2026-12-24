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

// What a finding says about the earlier one it names, for those that can
// reopen it.
const (
	relationRepeats  = "repeats"
	relationUnfixed  = "unfixed"
	relationReverses = "reverses"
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
	Decision *Decision `json:"decision"` // as it was at submission
}

// Unjustified reports whether p reopens something without saying why.
func (p *PriorMeta) Unjustified() bool {
	if strings.TrimSpace(p.WhyNow) != "" {
		return false
	}
	switch p.Relation {
	case relationReverses:
		return true
	case relationRepeats, relationUnfixed:
		return p.Decision != nil && p.Decision.Decision == DecisionSkip
	}
	return false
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
	// Priors are the findings' links to earlier ones.
	Priors []PriorMeta `json:"priors"`
	// unknown is the entry's other fields, written back as they were: a
	// newer ws adds fields without changing the version.
	unknown map[string]json.RawMessage
}

// UnmarshalJSON reads an entry, keeping the fields it doesn't know.
func (m *SubmissionMeta) UnmarshalJSON(data []byte) error {
	type known SubmissionMeta
	var k known
	if err := json.Unmarshal(data, &k); err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	for _, name := range []string{"profile", "n", "run", "at", "drafts", "priors"} {
		delete(fields, name)
	}
	if len(fields) > 0 {
		k.unknown = fields
	}
	*m = SubmissionMeta(k)
	return nil
}

// MarshalJSON writes an entry with the fields it doesn't know.
func (m SubmissionMeta) MarshalJSON() ([]byte, error) {
	type known SubmissionMeta
	if m.Priors == nil {
		m.Priors = []PriorMeta{}
	}
	data, err := json.Marshal(known(m))
	if err != nil || len(m.unknown) == 0 {
		return data, err
	}
	fields := map[string]json.RawMessage{}
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, err
	}
	maps.Copy(fields, m.unknown)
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
