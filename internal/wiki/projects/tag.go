// Package projects holds the wiki's project tags and registry: which project
// a workspace belongs to, inherited from its ancestors when it has no tag of
// its own, and the named projects that exist on this machine.
package projects

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/bobcob7/workspaces/internal/wiki"
)

const (
	tagVersion  = 1
	tagFileName = "project.toml"
	maxHops     = 64
)

// Tag sources, as written in a tag file.
const (
	sourceSet       = "set"
	sourceInherited = "inherited"
	sourceCleared   = "cleared"
	sourceAncestor  = "ancestor"
	sourceNone      = "none"
)

// Tag is a workspace's own project tag, state/<id>/project.toml.
type Tag struct {
	Project string
	Source  string
	From    string
	SetAt   time.Time
}

// Resolved is a workspace's effective project and where it came from.
type Resolved struct {
	Project string
	Source  string
	From    string
}

type tagFile struct {
	Version int       `toml:"version"`
	Project string    `toml:"project"`
	Source  string    `toml:"source"`
	From    string    `toml:"from,omitempty"`
	SetAt   time.Time `toml:"set_at"`
}

// ReadTag is workspace id's own tag; ok is false when it has no file.
func ReadTag(stateDir, id string) (Tag, bool, error) {
	if err := checkID(id); err != nil {
		return Tag{}, false, err
	}
	data, ok, err := readIfExists(stateDir, filepath.Join(id, tagFileName))
	if err != nil || !ok {
		return Tag{}, false, err
	}
	tag, err := decodeTag(data, id)
	if err != nil {
		return Tag{}, false, err
	}
	return tag, true, nil
}

// WriteTag writes id's tag through a temp file renamed into place (0600). The
// workspace's state directory must already exist.
func WriteTag(stateDir, id string, tag Tag) error {
	file := tagFile{
		Version: tagVersion,
		Project: tag.Project,
		Source:  tag.Source,
		From:    tag.From,
		SetAt:   tag.SetAt.UTC().Truncate(time.Second),
	}
	if err := checkTagFile(&file); err != nil {
		return fmt.Errorf("writing project tag of %s: %w", id, err)
	}
	exists, err := hasState(stateDir, id)
	if err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("writing project tag of %s: no state directory: %w", id, wiki.ErrNotFound)
	}
	return writeTOML(filepath.Join(stateDir, id, tagFileName), file)
}

// RemoveTag removes id's tag file, so the workspace inherits again. A missing
// file is no error.
func RemoveTag(stateDir, id string) error {
	if err := checkID(id); err != nil {
		return err
	}
	err := os.Remove(filepath.Join(stateDir, id, tagFileName))
	if err == nil || errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return fmt.Errorf("removing project tag of %s: %w", id, err)
}

// Effective is id's project and where it came from: its own tag, else the
// nearest ancestor's through parentOf, at most 64 hops up. A cycle, a missing
// parent or a parent without a state directory stops the walk with no
// project. A "cleared" tag stops it too.
func Effective(stateDir, id string, parentOf func(string) string) (Resolved, error) {
	current := id
	for hop := 0; hop <= maxHops; hop++ {
		tag, found, err := ReadTag(stateDir, current)
		if err != nil {
			return noProject(), err
		}
		if found {
			return decide(tag, current, hop == 0), nil
		}
		next, err := nextAncestor(stateDir, current, parentOf)
		if err != nil || next == "" {
			return noProject(), err
		}
		current = next
	}
	return noProject(), nil
}

// nextAncestor is id's parent, or "" when there is none or it has no state
// directory.
func nextAncestor(stateDir, id string, parentOf func(string) string) (string, error) {
	parent := parentOf(id)
	if parent == "" {
		return "", nil
	}
	exists, err := hasState(stateDir, parent)
	if err != nil || !exists {
		return "", err
	}
	return parent, nil
}

// decide turns the tag that governs owner into the effective project.
func decide(tag Tag, owner string, own bool) Resolved {
	if own {
		return Resolved{Project: tag.Project, Source: tag.Source, From: tag.From}
	}
	if tag.Source == sourceCleared {
		return Resolved{Source: sourceCleared, From: owner}
	}
	return Resolved{Project: tag.Project, Source: sourceAncestor, From: owner}
}

func noProject() Resolved {
	return Resolved{Source: sourceNone}
}

// hasState reports whether id has a state directory under stateDir.
func hasState(stateDir, id string) (bool, error) {
	if err := checkID(id); err != nil {
		return false, err
	}
	info, err := os.Stat(filepath.Join(stateDir, id))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("checking state of %s: %w", id, err)
	}
	return info.IsDir(), nil
}

// checkID rejects an id that could name a path outside its state directory.
func checkID(id string) error {
	if id == "" || id == "." || id == ".." || strings.ContainsAny(id, `/\`) {
		return fmt.Errorf("workspace id %q: %w", id, wiki.ErrInvalid)
	}
	return nil
}

func decodeTag(data []byte, id string) (Tag, error) {
	var file tagFile
	meta, err := toml.Decode(string(data), &file)
	if err != nil {
		return Tag{}, fmt.Errorf("parsing project tag of %s: %w: %w", id, wiki.ErrInvalid, err)
	}
	if undecoded := meta.Undecoded(); len(undecoded) > 0 {
		return Tag{}, fmt.Errorf("parsing project tag of %s: unknown key %s: %w", id, undecoded[0], wiki.ErrInvalid)
	}
	if err := checkTagFile(&file); err != nil {
		return Tag{}, fmt.Errorf("parsing project tag of %s: %w", id, err)
	}
	return Tag{Project: file.Project, Source: file.Source, From: file.From, SetAt: file.SetAt}, nil
}

// checkTagFile accepts version 1 tags only; a newer or older version is
// invalid, so an older ws never acts on a tag it may not understand.
func checkTagFile(file *tagFile) error {
	if file.Version != tagVersion {
		return fmt.Errorf("project tag version %d is not %d: %w", file.Version, tagVersion, wiki.ErrInvalid)
	}
	switch file.Source {
	case sourceCleared:
		if file.Project != "" {
			return fmt.Errorf("cleared project tag names project %q: %w", file.Project, wiki.ErrInvalid)
		}
	case sourceSet, sourceInherited:
		if !wiki.ValidProjectName(file.Project) {
			return fmt.Errorf("project tag names an invalid project %q: %w", file.Project, wiki.ErrInvalid)
		}
	default:
		return fmt.Errorf("project tag source %q is not set, inherited or cleared: %w", file.Source, wiki.ErrInvalid)
	}
	return nil
}

// readIfExists reads dir/rel through an os.Root; ok is false when dir or the
// file is missing.
func readIfExists(dir, rel string) ([]byte, bool, error) {
	root, err := os.OpenRoot(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("opening %s: %w", dir, err)
	}
	defer func() { _ = root.Close() }()
	data, err := root.ReadFile(rel)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("reading %s: %w", filepath.Join(dir, rel), err)
	}
	return data, true, nil
}

// writeTOML writes v to path as TOML through a temp file in the same
// directory and a rename, so a reader never sees part of it.
func writeTOML(path string, v any) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*")
	if err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if err := toml.NewEncoder(tmp).Encode(v); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("writing %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	return nil
}
