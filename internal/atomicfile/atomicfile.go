// Package atomicfile replaces files so a crash leaves the old or the new
// content, never an empty or partial file: the data is synced before the
// rename and the parent directory after it.
//
// The temp file is named ".<base>.tmp-<random>", made in the target's
// directory (or the tmpDir given to WriteIn). Earlier writers used fixed names
// such as "<name>.tmp"; a name that carries a random part lets concurrent
// writers of one path not share a temp file. A crash can leave a stray
// ".<base>.tmp-*" file, which is debris that no reader looks at.
//
// The final directory sync is best effort by design: by then the rename has
// taken effect, so reporting its failure would make a caller roll back or
// retry a write that is already visible, and not every platform or
// filesystem can sync a directory.
package atomicfile

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Ops are the steps that touch the disk, replaceable so tests can check
// their order or make one fail. A nil field uses the real step.
type Ops struct {
	SyncFile func(*os.File) error
	Rename   func(from, to string) error
	SyncDir  func(dir string) error
}

// Write replaces path with data at mode perm, using a temp file in path's
// directory.
func Write(path string, data []byte, perm fs.FileMode) error {
	return WriteOps(filepath.Dir(path), path, data, perm, Ops{})
}

// WriteIn is Write with the temp file made in tmpDir, which must be on the
// same filesystem as path.
func WriteIn(tmpDir, path string, data []byte, perm fs.FileMode) error {
	return WriteOps(tmpDir, path, data, perm, Ops{})
}

// WriteOps is WriteIn with the disk steps in ops. Only a failure before or
// during the rename is an error: once path has been replaced, a failed
// directory sync is ignored, so a caller never rolls back a write that has
// already taken effect.
func WriteOps(tmpDir, path string, data []byte, perm fs.FileMode, ops Ops) error {
	if ops.SyncFile == nil {
		ops.SyncFile = func(f *os.File) error { return f.Sync() }
	}
	if ops.Rename == nil {
		ops.Rename = os.Rename
	}
	if ops.SyncDir == nil {
		ops.SyncDir = SyncDir
	}
	tmp, err := os.CreateTemp(tmpDir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("creating a temporary file for %s: %w", path, err)
	}
	if err := finish(tmp, data, perm, ops.SyncFile); err != nil {
		_ = os.Remove(tmp.Name()) // the write failed; the temp file is only debris.
		return fmt.Errorf("writing %s: %w", path, err)
	}
	if err := ops.Rename(tmp.Name(), path); err != nil {
		_ = os.Remove(tmp.Name()) // the rename failed; the temp file is only debris.
		return fmt.Errorf("replacing %s: %w", path, err)
	}
	_ = ops.SyncDir(filepath.Dir(path)) // best effort on purpose: see the package doc.
	return nil
}

func finish(tmp *os.File, data []byte, perm fs.FileMode, syncFile func(*os.File) error) error {
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := syncFile(tmp); err != nil {
		_ = tmp.Close()
		return err
	}
	return tmp.Close()
}
