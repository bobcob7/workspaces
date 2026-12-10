package machine

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

const (
	spawnFile  = "spawn.toml"
	resultFile = "result.toml"
	reportFile = "report.md"
	dataFile   = "result.json"
	schemaFile = "result-schema.json"
)

// Store reads and writes CONFIG_DIR/state/<root>/machine/<child>/.
type Store struct{ stateDir string }

// NewStore returns a Store over stateDir, normally config.Paths.State.
func NewStore(stateDir string) *Store {
	return &Store{stateDir: stateDir}
}

// Dir is <stateDir>/<root>/machine/<child>.
func (s *Store) Dir(root, child string) string {
	return filepath.Join(s.stateDir, root, "machine", child)
}

// WriteSpawn writes spawn.toml, creating the directory (0o700), with
// sp.Version set to FormatVersion.
func (s *Store) WriteSpawn(root, child string, sp *Spawn) error {
	dir, err := s.prepareDir(root, child)
	if err != nil {
		return err
	}
	sp.Version = FormatVersion
	return writeTOML(filepath.Join(dir, spawnFile), sp)
}

// WriteResult is WriteResultData without data: it drops any result.json an
// earlier result left behind.
func (s *Store) WriteResult(root, child string, r *Result, report []byte) error {
	return s.WriteResultData(root, child, r, report, nil)
}

// WriteResultData writes report.md and result.json (0o600) when report and
// data are non-nil, or deletes them (a missing file is fine) when nil, then
// result.toml with r.Version = FormatVersion, r.Report = report != nil and
// r.Data = data != nil. It creates the directory (0o700).
func (s *Store) WriteResultData(root, child string, r *Result, report, data []byte) error {
	dir, err := s.prepareDir(root, child)
	if err != nil {
		return err
	}
	if err := writeOptional(filepath.Join(dir, reportFile), report); err != nil {
		return err
	}
	if err := writeOptional(filepath.Join(dir, dataFile), data); err != nil {
		return err
	}
	r.Version = FormatVersion
	r.Report = report != nil
	r.Data = data != nil
	return writeTOML(filepath.Join(dir, resultFile), r)
}

// WriteSchema writes child's result-schema.json (0o600), creating the
// directory (0o700), and returns the SHA-256 of schema in hex.
func (s *Store) WriteSchema(root, child string, schema []byte) (string, error) {
	dir, err := s.prepareDir(root, child)
	if err != nil {
		return "", err
	}
	if err := writeAtomic(filepath.Join(dir, schemaFile), func(w io.Writer) error {
		_, err := w.Write(schema)
		return err
	}); err != nil {
		return "", err
	}
	sum := sha256.Sum256(schema)
	return hex.EncodeToString(sum[:]), nil
}

// ReadSchema reads child's result-schema.json; a missing file is nil.
func (s *Store) ReadSchema(root, child string) ([]byte, error) {
	if err := checkComponents(root, child); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(s.Dir(root, child), schemaFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading the result schema of %s: %w", child, err)
	}
	return data, nil
}

// Read reads both files; a missing file leaves its field nil, and a
// missing directory is an empty Record with Child set. A version above
// FormatVersion is ErrNewer, a file that doesn't parse ErrInvalid, both
// wrapped with the file's path.
func (s *Store) Read(root, child string) (Record, error) {
	if err := checkComponents(root, child); err != nil {
		return Record{}, err
	}
	return readDir(s.Dir(root, child), child)
}

// readDir reads child's record files in dir.
func readDir(dir, child string) (Record, error) {
	rec := Record{Child: child}
	var sp Spawn
	if found, err := readTOML(filepath.Join(dir, spawnFile), &sp); err != nil {
		return Record{}, err
	} else if found {
		rec.Spawn = &sp
	}
	var r Result
	if found, err := readTOML(filepath.Join(dir, resultFile), &r); err != nil {
		return Record{}, err
	} else if found {
		rec.Result = &r
	}
	if rec.Result != nil && rec.Result.Report {
		path, err := existingReportPath(dir)
		if err != nil {
			return Record{}, err
		}
		rec.ReportPath = path
	}
	if rec.Result != nil && rec.Result.Data {
		path, err := existingPath(dir, dataFile)
		if err != nil {
			return Record{}, err
		}
		rec.DataPath = path
	}
	return rec, nil
}

// prepareDir checks root and child, then creates their directory.
func (s *Store) prepareDir(root, child string) (string, error) {
	if err := checkComponents(root, child); err != nil {
		return "", err
	}
	dir := s.Dir(root, child)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("creating %s: %w", dir, err)
	}
	return dir, nil
}

func checkComponents(root, child string) error {
	if err := checkComponent("root", root); err != nil {
		return err
	}
	return checkComponent("child", child)
}

// checkComponent requires name to be a single, non-hidden path element.
func checkComponent(what, name string) error {
	separator := func(r rune) bool { return r == '/' || r == filepath.Separator }
	if name == "" || name == "." || name == ".." || strings.HasPrefix(name, ".") || strings.ContainsFunc(name, separator) {
		return fmt.Errorf("%w: %s %q", ErrInvalid, what, name)
	}
	return nil
}

// readTOML decodes path into v and reports whether the file exists. A
// version above FormatVersion, read from the file's own version key, is
// ErrNewer; a file that doesn't parse is ErrInvalid.
func readTOML(path string, v versioned) (found bool, err error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("reading %s: %w", path, err)
	}
	if _, decodeErr := toml.Decode(string(data), v); decodeErr != nil {
		return false, fmt.Errorf("%s: %w: %w", path, ErrInvalid, decodeErr)
	}
	if v.fileVersion() > FormatVersion {
		return false, fmt.Errorf("%s: %w", path, ErrNewer)
	}
	return true, nil
}

// versioned is a record file: spawn.toml or result.toml.
type versioned interface {
	fileVersion() int
}

func (s *Spawn) fileVersion() int { return s.Version }

func (r *Result) fileVersion() int { return r.Version }

// existingReportPath is report.md's absolute path in dir, or "" when the
// file is gone.
func existingReportPath(dir string) (string, error) {
	return existingPath(dir, reportFile)
}

// existingPath is name's absolute path in dir, or "" when the file is gone.
func existingPath(dir, name string) (string, error) {
	path := filepath.Join(dir, name)
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return "", nil
	} else if err != nil {
		return "", fmt.Errorf("checking %s: %w", path, err)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolving %s: %w", path, err)
	}
	return abs, nil
}

// writeOptional replaces path with data, or removes it when data is nil.
func writeOptional(path string, data []byte) error {
	if data == nil {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("removing %s: %w", path, err)
		}
		return nil
	}
	return writeAtomic(path, func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	})
}

// writeTOML writes v to path as TOML.
func writeTOML(path string, v any) error {
	return writeAtomic(path, func(w io.Writer) error {
		return toml.NewEncoder(w).Encode(v)
	})
}

// WriteForgotten writes child's forgotten.toml with f.Version set to
// FormatVersion, creating the directory (0o700).
func (s *Store) WriteForgotten(root, child string, f *Forgotten) error {
	dir, err := s.prepareDir(root, child)
	if err != nil {
		return err
	}
	f.Version = FormatVersion
	return writeTOML(filepath.Join(dir, forgottenFile), f)
}

// RemoveForgotten deletes child's forgotten.toml; a missing file is fine.
func (s *Store) RemoveForgotten(root, child string) error {
	if err := checkComponents(root, child); err != nil {
		return err
	}
	path := filepath.Join(s.Dir(root, child), forgottenFile)
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("removing %s: %w", path, err)
	}
	return nil
}

// RemovedUnder reads every directory under <state>/<root>/machine/, except
// "remote" and names starting with "." and ids in live, in name order. It
// reads at most MaxRemoved of them and sets truncated past that. A directory
// whose records don't parse, or that has no usable ancestors, is in skipped
// instead of failing the read. A missing machine directory is no error.
func (s *Store) RemovedUnder(root string, live map[string]bool) (removed []Removed, skipped []string, truncated bool, err error) {
	if err = checkComponent("root", root); err != nil {
		return nil, nil, false, err
	}
	entries, err := os.ReadDir(filepath.Join(s.stateDir, root, "machine"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, false, nil
	}
	if err != nil {
		return nil, nil, false, fmt.Errorf("reading the machine directory of %s: %w", root, err)
	}
	considered := 0
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() || name == "remote" || strings.HasPrefix(name, ".") || live[name] {
			continue
		}
		if considered == MaxRemoved {
			return removed, skipped, true, nil
		}
		considered++
		r, readErr := s.removedOne(root, name)
		if readErr != nil {
			skipped = append(skipped, name)
			continue
		}
		removed = append(removed, r)
	}
	return removed, skipped, false, nil
}

// removedOne reads one removed workspace. Its forgotten.toml counts only when
// it is not older than either record: a newer progress or result undoes it.
func (s *Store) removedOne(root, id string) (Removed, error) {
	p, err := s.ReadProgress(root, id)
	if err != nil {
		return Removed{}, err
	}
	rec, err := s.Read(root, id)
	if err != nil {
		return Removed{}, err
	}
	anc, err := removedAncestors(p, rec)
	if err != nil {
		return Removed{}, fmt.Errorf("%s: %w", id, err)
	}
	f, err := s.readForgotten(root, id)
	if err != nil {
		return Removed{}, err
	}
	r := Removed{ID: id, Ancestors: anc, Progress: p}
	r.Outcome, _ = rec.Outcome()
	if f != nil {
		r.Forgotten = !f.ForgottenAt.Before(progressTime(p)) && !f.ForgottenAt.Before(resultTime(rec))
	}
	return r, nil
}

// removedAncestors is progress.toml's ancestors, else result.toml's, else
// spawn.toml's, cut to MaxAncestors. It is an error when none is left, or an
// id is not a single path element.
func removedAncestors(p *Progress, rec Record) ([]string, error) {
	anc := rec.Ancestors()
	if p != nil && len(p.Ancestors) > 0 {
		anc = p.Ancestors
	}
	anc = anc[:min(len(anc), MaxAncestors)]
	if len(anc) == 0 {
		return nil, errors.New("no ancestors recorded")
	}
	for _, a := range anc {
		if err := checkComponent("ancestor", a); err != nil {
			return nil, err
		}
	}
	return anc, nil
}

// progressTime is when p was last written, or the zero time without a record.
func progressTime(p *Progress) time.Time {
	if p == nil {
		return time.Time{}
	}
	return p.UpdatedAt
}

// resultTime is when rec's result was recorded, or the zero time without one.
func resultTime(rec Record) time.Time {
	if rec.Result == nil {
		return time.Time{}
	}
	return rec.Result.RecordedAt
}

// ReadForgotten reads child's forgotten.toml; a missing file is nil.
func (s *Store) ReadForgotten(root, child string) (*Forgotten, error) {
	if err := checkComponents(root, child); err != nil {
		return nil, err
	}
	return s.readForgotten(root, child)
}

// readForgotten reads child's forgotten.toml; a missing file is nil.
func (s *Store) readForgotten(root, child string) (*Forgotten, error) {
	var f Forgotten
	found, err := readTOML(filepath.Join(s.Dir(root, child), forgottenFile), &f)
	if err != nil || !found {
		return nil, err
	}
	return &f, nil
}

// writeAtomic writes through a temp file in path's directory, then renames
// it into place, so a reader never sees part of the file. The file is 0o600.
func writeAtomic(path string, write func(io.Writer) error) (err error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*")
	if err != nil {
		return fmt.Errorf("creating temp file for %s: %w", path, err)
	}
	defer func() {
		if err != nil {
			_ = os.Remove(tmp.Name())
		}
	}()
	if err = write(tmp); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("writing %s: %w", path, err)
	}
	if err = tmp.Close(); err != nil {
		return fmt.Errorf("closing %s: %w", path, err)
	}
	if err = os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("renaming into %s: %w", path, err)
	}
	return nil
}
