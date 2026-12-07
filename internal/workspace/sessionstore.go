package workspace

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/BurntSushi/toml"
)

// SessionStore reads and writes workspaces' session records.
type SessionStore interface {
	// Session reads workspace id's record; ErrNoSession when it has none.
	Session(id string) (Session, error)
	// Put writes workspace id's record whole (temp file and rename for
	// the file store).
	Put(id string, sess Session) error
}

// FileSessionStore is the SessionStore of state/<id>/session files. It
// does only I/O: version defaults and checks stay in Store.
type FileSessionStore struct {
	stateDir string
}

// NewFileSessionStore returns the store of session files under stateDir,
// normally CONFIG_DIR/state.
func NewFileSessionStore(stateDir string) *FileSessionStore {
	return &FileSessionStore{stateDir: stateDir}
}

// Session reads and decodes workspace id's session file, failing on a key
// Session doesn't have.
func (f *FileSessionStore) Session(id string) (Session, error) {
	path := f.path(id)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Session{}, fmt.Errorf("%w: %s", ErrNoSession, id)
	}
	if err != nil {
		return Session{}, fmt.Errorf("reading %s: %w", path, err)
	}
	var sess Session
	meta, err := toml.Decode(string(data), &sess)
	if err != nil {
		return Session{}, fmt.Errorf("parsing %s: %w", path, err)
	}
	// A newer record's extra keys are the newer version's: Store.Session
	// rejects it by version, which is the clearer error.
	if undecoded := meta.Undecoded(); len(undecoded) > 0 && sess.Version <= sessionVersion {
		return Session{}, fmt.Errorf("parsing %s: unknown key %s", path, undecoded[0])
	}
	return sess, nil
}

// Put writes workspace id's session file through a temp file and a rename.
//
//nolint:gocritic // hugeParam: the signature is the design's (§3.1); records are passed by value.
func (f *FileSessionStore) Put(id string, sess Session) error {
	return writeTOML(f.path(id), &sess)
}

func (f *FileSessionStore) path(id string) string {
	return filepath.Join(f.stateDir, id, "session")
}
