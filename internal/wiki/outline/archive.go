// Package outline converts an Outline Markdown export into wiki pages (ADR 0088, W23).
package outline

import (
	"archive/zip"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/bobcob7/workspaces/internal/wiki"
)

// limits are the bounds on an export (constraints C11).
type limits struct {
	archiveBytes int64
	entries      int
	entryBytes   int64
	totalBytes   int64
}

// defaultLimits are the limits of an Outline import.
func defaultLimits() limits {
	return limits{
		archiveBytes: 512 << 20,
		entries:      20000,
		entryBytes:   1 << 20,
		totalBytes:   1 << 30,
	}
}

// EntryKind is what an export entry is.
type EntryKind int

const (
	// KindFile is a regular file.
	KindFile EntryKind = iota
	// KindDir is a directory.
	KindDir
	// KindSymlink is a symbolic link; it is never followed.
	KindSymlink
)

// Entry is one entry of an export: its slash-separated name, its kind and
// size, and a way to read it until the Source is closed.
type Entry struct {
	Name string
	Kind EntryKind
	Size int64
	open func() (io.ReadCloser, error)
}

// Source is an open export: a .zip or an unpacked directory.
type Source interface {
	Entries() ([]Entry, error)
	Close() error
}

// OpenSource opens the export at file, a .zip file or a directory. Callers
// close it when they are done.
func OpenSource(file string) (Source, error) {
	return openSource(file, defaultLimits())
}

// openSource opens the export at file under lim.
func openSource(file string, lim limits) (Source, error) {
	info, err := os.Stat(file)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w: %w", file, wiki.ErrInvalid, err)
	}
	if info.IsDir() {
		return openDir(file, lim)
	}
	if info.Size() > lim.archiveBytes {
		return nil, fmt.Errorf("%s is over %d bytes: %w", file, lim.archiveBytes, wiki.ErrInvalid)
	}
	return openZip(file, lim)
}

// openZip opens the .zip export at file.
func openZip(file string, lim limits) (Source, error) {
	r, err := zip.OpenReader(file)
	if err != nil {
		return nil, fmt.Errorf("reading %s as a zip: %w: %w", file, wiki.ErrInvalid, err)
	}
	return &zipSource{reader: r, lim: lim}, nil
}

// openDir opens the unpacked export in dir. Every read goes through the root.
func openDir(dir string, lim limits) (Source, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w: %w", dir, wiki.ErrInvalid, err)
	}
	return &dirSource{root: root, lim: lim}, nil
}

// zipSource is an export in a .zip file.
type zipSource struct {
	reader *zip.ReadCloser
	lim    limits
}

// Entries lists the entries of the archive, refusing more than the entry limit.
func (s *zipSource) Entries() ([]Entry, error) {
	if len(s.reader.File) > s.lim.entries {
		return nil, fmt.Errorf("export has more than %d entries: %w", s.lim.entries, wiki.ErrInvalid)
	}
	entries := make([]Entry, 0, len(s.reader.File))
	for _, f := range s.reader.File {
		entries = append(entries, zipEntry(f))
	}
	return entries, nil
}

// Close closes the archive.
func (s *zipSource) Close() error {
	return s.reader.Close()
}

// zipEntry is the entry for f in a .zip file.
func zipEntry(f *zip.File) Entry {
	mode := f.Mode()
	return Entry{
		Name: f.Name,
		Kind: zipKind(mode),
		Size: zipSize(f),
		open: func() (io.ReadCloser, error) { return f.Open() },
	}
}

// zipSize is the declared uncompressed size of f, capped at the largest int64.
func zipSize(f *zip.File) int64 {
	if f.UncompressedSize64 > math.MaxInt64 {
		return math.MaxInt64
	}
	return int64(f.UncompressedSize64)
}

// zipKind is the kind of an entry with mode in a .zip file.
func zipKind(mode fs.FileMode) EntryKind {
	switch {
	case mode.IsDir():
		return KindDir
	case mode&fs.ModeSymlink != 0:
		return KindSymlink
	default:
		return KindFile
	}
}

// dirSource is an unpacked export under a root.
type dirSource struct {
	root *os.Root
	lim  limits
}

// Entries walks the directory, refusing more than the entry limit. Symlinks are
// listed, not followed.
func (s *dirSource) Entries() ([]Entry, error) {
	var entries []Entry
	err := fs.WalkDir(s.root.FS(), ".", func(name string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return fmt.Errorf("walking %s: %w: %w", name, wiki.ErrInvalid, walkErr)
		}
		if name == "." {
			return nil
		}
		if len(entries) >= s.lim.entries {
			return fmt.Errorf("export has more than %d entries: %w", s.lim.entries, wiki.ErrInvalid)
		}
		entry, err := s.entry(name, d)
		if err != nil {
			return err
		}
		entries = append(entries, entry)
		return nil
	})
	return entries, err
}

// entry is the entry for name, a file or directory found by a walk.
func (s *dirSource) entry(name string, d fs.DirEntry) (Entry, error) {
	info, err := d.Info()
	if err != nil {
		return Entry{}, fmt.Errorf("reading %s: %w: %w", name, wiki.ErrInvalid, err)
	}
	return Entry{
		Name: name,
		Kind: dirKind(d),
		Size: info.Size(),
		open: func() (io.ReadCloser, error) { return s.root.Open(name) },
	}, nil
}

// dirKind is the kind of a directory entry.
func dirKind(d fs.DirEntry) EntryKind {
	switch {
	case d.IsDir():
		return KindDir
	case d.Type()&fs.ModeSymlink != 0:
		return KindSymlink
	default:
		return KindFile
	}
}

// Close closes the root.
func (s *dirSource) Close() error {
	return s.root.Close()
}

// windowsDrive matches a drive letter at the start of a name, such as "C:".
var windowsDrive = regexp.MustCompile(`^[A-Za-z]:`)

// safeEntryName reports whether name stays inside the export: relative, with no
// "..", backslash, drive letter, NUL or empty segment (zip-slip, E11).
func safeEntryName(name string) bool {
	name = strings.TrimSuffix(name, "/")
	if name == "" || strings.HasPrefix(name, "/") || strings.ContainsAny(name, "\\\x00") || windowsDrive.MatchString(name) {
		return false
	}
	if path.Clean(name) != name {
		return false
	}
	return !slices.Contains(strings.Split(name, "/"), "..")
}
