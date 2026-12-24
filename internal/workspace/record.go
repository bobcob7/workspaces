package workspace

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/BurntSushi/toml"
)

// formatVersion is the newest format version of the trust record and of the
// session records RecordSession writes, shell sessions (ADR 0027). A session
// record without a version reads as this version. Agent session records
// are sessionVersion (session.go).
const formatVersion = 1

const (
	// visibleVersion is the version of a visible workspace's
	// workspace.toml, the same as before hidden existed.
	visibleVersion = 1
	// hiddenVersion is the version of a hidden workspace's workspace.toml,
	// so an older ws leaves it alone (ADR 0043).
	hiddenVersion = 2
	// parentVersion is the version of a workspace.toml with a parent,
	// hidden or not, so an older ws never removes a parent without its
	// children (ADR 0044).
	parentVersion = 3
	// environmentVersion is the version of a workspace.toml with an
	// environment, so an older ws leaves a remote's workspace alone (ADR 0072).
	environmentVersion = 4
	// layoutVersion is the version of a workspace.toml with session_dir (ADR 0100).
	layoutVersion = 5
)

// Workspace is a workspace's state/<id>/workspace.toml (ADR 0012).
//
// Every repo of a new workspace is in a subfolder (ADR 0100). A one-repo
// workspace made under ADR 0091 holds its repo at its root instead, so no
// repo can be added to it: a future add must fail with "workspace <id>
// holds its one repo at its root; start a new workspace with every repo you
// need" when RootRepo reports true.
type Workspace struct {
	Version int    `toml:"version"`
	ID      string `toml:"id"`
	// Name is the --name the workspace was created with, for display; empty
	// for a generated id.
	Name      string    `toml:"name"`
	Path      string    `toml:"path"`
	CreatedAt time.Time `toml:"created_at"`
	// Hidden leaves the workspace out of ws list without -a, and out of
	// the desktop app's default views (ADR 0043).
	Hidden bool `toml:"hidden,omitempty"`
	// Parent is the id of the workspace this one was started from; its
	// removal removes this one first (ADR 0044). Empty for a root.
	Parent string `toml:"parent,omitempty"`
	// Environment is the environment this workspace was created for, set
	// only by an environment agent and inherited by children (ADR 0072, D2).
	// Empty for a workspace a person made on this machine.
	Environment string `toml:"environment,omitempty"`
	// SessionDir is "." for a one-repo workspace whose repo is in a subfolder and
	// whose session runs in the workspace directory (ADR 0100). Empty otherwise.
	SessionDir string `toml:"session_dir,omitempty"`
	Repos       []Repo `toml:"repos"`
}

// Repo is one repo checked out in a workspace.
type Repo struct {
	// ID is the canonical repo id, host/owner/name.
	ID string `toml:"id"`
	// Spec is the spec as given.
	Spec string `toml:"spec"`
	// Path is the repo's directory, relative to the workspace.
	Path     string `toml:"path"`
	Upstream string `toml:"upstream"`
	// Ref is the branch, tag, or commit checked out; the default branch's
	// name when the spec named none.
	Ref     string `toml:"ref"`
	RefKind string `toml:"ref_kind"`
	Commit  string `toml:"commit"`
}

// RootRepoPath is the path of a one-repo workspace's repo: the workspace
// directory itself (ADR 0091).
const RootRepoPath = "."

// RootRepo reports whether the workspace's one repo is at its root.
func (ws *Workspace) RootRepo() bool {
	return len(ws.Repos) == 1 && filepath.Clean(ws.Repos[0].Path) == RootRepoPath
}

// LegacySubdir is, for a workspace made under ADR 0028 (exactly one repo,
// whose path is local and isn't ".", and no session_dir), that repo's path:
// the directory its session runs in. Empty for every other workspace.
func (ws *Workspace) LegacySubdir() string {
	if ws.SessionDir != "" {
		return ""
	}
	return ws.oneRepoSubdir()
}

// OneRepoDir is the absolute path of the only repo when it is in a subfolder
// of a workspace whose session runs above it (ADR 0100), else "".
func (ws *Workspace) OneRepoDir() string {
	sub := ws.oneRepoSubdir()
	if ws.SessionDir == "" || sub == "" {
		return ""
	}
	return filepath.Join(ws.Path, sub)
}

// oneRepoSubdir is the path of the only repo when it is in a local subfolder,
// else "".
func (ws *Workspace) oneRepoSubdir() string {
	if len(ws.Repos) != 1 || !filepath.IsLocal(ws.Repos[0].Path) {
		return ""
	}
	sub := filepath.Clean(ws.Repos[0].Path)
	if sub == RootRepoPath {
		return ""
	}
	return sub
}

// TrustDir is the directory whose Claude Code trust the session needs:
// the workspace directory joined with LegacySubdir, i.e. the workspace
// directory except for a legacy workspace.
func (ws *Workspace) TrustDir() string {
	return filepath.Join(ws.Path, ws.LegacySubdir())
}

var (
	// errNoRecord means a state directory has no workspace.toml: a
	// creation still cloning, or interrupted while it was.
	errNoRecord = errors.New("no workspace.toml")
	// errNoDir means a record's workspace directory doesn't exist: a
	// creation not yet moved into place, or interrupted before it was, or a
	// workspace deleted by hand.
	errNoDir = errors.New("workspace directory doesn't exist")
)

// readRecord reads and checks a workspace.toml.
func readRecord(path string) (Workspace, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Workspace{}, fmt.Errorf("%w: %s", errNoRecord, path)
	}
	if err != nil {
		return Workspace{}, fmt.Errorf("reading %s: %w", path, err)
	}
	var ws Workspace
	meta, err := toml.Decode(string(data), &ws)
	if err != nil {
		return Workspace{}, fmt.Errorf("parsing %s: %w", path, err)
	}
	if err := checkVersion(ws.Version, layoutVersion); err != nil {
		return Workspace{}, fmt.Errorf("parsing %s: %w", path, err)
	}
	if undecoded := meta.Undecoded(); len(undecoded) > 0 {
		return Workspace{}, fmt.Errorf("parsing %s: unknown key %s", path, undecoded[0])
	}
	if want := filepath.Base(filepath.Dir(path)); ws.ID != want {
		return Workspace{}, fmt.Errorf("parsing %s: id %q doesn't match its directory %q", path, ws.ID, want)
	}
	if ws.Path == "" || !filepath.IsAbs(ws.Path) {
		return Workspace{}, fmt.Errorf("parsing %s: path %q isn't absolute", path, ws.Path)
	}
	if ws.SessionDir != "" && ws.SessionDir != RootRepoPath {
		return Workspace{}, fmt.Errorf("parsing %s: session_dir %q isn't %q", path, ws.SessionDir, RootRepoPath)
	}
	if ws.SessionDir != "" && ws.oneRepoSubdir() == "" {
		return Workspace{}, fmt.Errorf("parsing %s: session_dir needs exactly one repo, in a subfolder", path)
	}
	return ws, nil
}

// checkVersion accepts a record's version if this ws knows it, up to
// newest. A newer one was written by a newer ws, and the workspace is left
// alone until ws is upgraded (ADR 0027).
func checkVersion(version, newest int) error {
	if version > newest {
		return fmt.Errorf("written by a newer ws (version %d; this ws reads up to %d); upgrade ws", version, newest)
	}
	if version < 1 {
		return fmt.Errorf("unsupported version %d", version)
	}
	return nil
}

// writeRecord writes a workspace.toml through a temp file and a rename, so
// a reader never sees part of one. Its version is the oldest that holds
// its fields (ADRs 0043, 0044, 0100).
func writeRecord(path string, ws *Workspace) error {
	switch {
	case ws.SessionDir != "":
		ws.Version = layoutVersion
	case ws.Environment != "":
		ws.Version = environmentVersion
	case ws.Parent != "":
		ws.Version = parentVersion
	case ws.Hidden:
		ws.Version = hiddenVersion
	default:
		ws.Version = visibleVersion
	}
	if err := writeTOML(path, ws); err != nil {
		return fmt.Errorf("writing workspace record: %w", err)
	}
	return nil
}

// writeTOML writes v to path as TOML through a temp file in the same
// directory and a rename.
func writeTOML(path string, v any) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if err := toml.NewEncoder(tmp).Encode(v); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
