package workspace

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// WSExcludes are the paths ws and its agents write in a workspace directory.
// A one-repo workspace lists them in its repo's .git/info/exclude (ADR 0091).
// Since ADR 0100 that repo is in a subfolder, so ws's folders are outside it,
// and the lines cover only ones written inside the repo.
//
//nolint:gochecknoglobals // a read-only list shared with tests and docs (ADR 0091).
var WSExcludes = []string{"/.ws-artifacts/", "/.ws-wiki/", "/.ws-out/", "/.ws-context/"}

const excludeComment = "# ws: files ws and its agents write in the workspace (ADR 0091)"

// writeExclude appends the comment line and each of WSExcludes that isn't
// already there to repoDir/.git/info/exclude, creating the file and its
// directory if missing and keeping its existing content.
func writeExclude(repoDir string) error {
	dir := filepath.Join(repoDir, ".git", "info")
	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // git's own info directory is 0755.
		return fmt.Errorf("creating %s: %w", dir, err)
	}
	path := filepath.Join(dir, "exclude")
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("reading %s: %w", path, err)
	}
	have := map[string]bool{}
	for line := range bytes.SplitSeq(data, []byte("\n")) {
		have[string(bytes.TrimSuffix(line, []byte("\r")))] = true
	}
	var add []byte
	for _, line := range append([]string{excludeComment}, WSExcludes...) {
		if !have[line] {
			add = append(add, line+"\n"...)
		}
	}
	if len(add) == 0 {
		return nil
	}
	if len(data) > 0 && data[len(data)-1] != '\n' {
		data = append(data, '\n')
	}
	if err := os.WriteFile(path, append(data, add...), 0o644); err != nil { //nolint:gosec // git's exclude file is 0644.
		return fmt.Errorf("writing %s: %w", path, err)
	}
	return nil
}
