package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// metaName is the file in a commit's directory that records its
// submissions, in the order they were made. Its name doesn't match
// filePattern, so no reader takes it for a review.
const metaName = "submissions.meta.json"

// metaVersion is submissions.meta.json's version.
const metaVersion = 1

// SubmissionMeta is what is recorded about one submission.
type SubmissionMeta struct {
	Profile string    `json:"profile"`
	N       int       `json:"n"`
	Run     string    `json:"run"`
	At      time.Time `json:"at"`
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

// writeMeta stores meta as dir's submissions.meta.json. The caller holds
// dir's exclusive lock.
func writeMeta(dir string, meta submissionsMeta) error {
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
