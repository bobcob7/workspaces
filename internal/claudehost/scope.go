package claudehost

import (
	"encoding/json/v2"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/bobcob7/workspaces/internal/claude"
)

// pathScope says which files a file tool may touch without a person: those
// inside the workspace dir and outside every protected dir (ws's CONFIG_DIR
// and the session's state). The zero value allows nothing.
type pathScope struct {
	dir       string
	protected []string
}

// newPathScope scopes file tools to dir and keeps them out of protected.
// Empty entries are ignored.
func newPathScope(dir string, protected ...string) pathScope {
	s := pathScope{dir: dir}
	for _, p := range protected {
		if p != "" {
			s.protected = append(s.protected, p)
		}
	}
	return s
}

// fileTool reports whether tool reads or writes files by path.
func fileTool(tool string) bool {
	switch tool {
	case "Read", "Edit", "MultiEdit", "Write", "NotebookEdit", "Glob", "Grep":
		return true
	}
	return false
}

type pathVerdict int

const (
	pathUnknown   pathVerdict = iota // outside the workspace, or not judgeable: a person decides
	pathInside                       // inside the workspace, clear of the protected dirs
	pathProtected                    // inside a protected dir: always denied
)

// judge classifies every path a file tool request names: protected if any
// is, inside only if all are, else unknown.
func (s pathScope) judge(c *claude.StreamControl) pathVerdict {
	paths, ok := toolPaths(c)
	if !ok || s.dir == "" {
		return pathUnknown
	}
	base := resolvePath(s.dir, "")
	verdict := pathInside
	for _, p := range paths {
		resolved := resolvePath(base, p)
		for _, prot := range s.protected {
			prot = resolvePath(prot, "")
			// The workspace may sit inside a protected dir (ws keeps it under
			// CONFIG_DIR): its own tree is not protected, every sibling is.
			if within(prot, resolved) && (!within(prot, base) || !within(base, resolved)) {
				return pathProtected
			}
		}
		if !within(base, resolved) {
			verdict = pathUnknown
		}
	}
	return verdict
}

// toolPaths extracts the paths a request names. ok is false when the input
// cannot be parsed, a required path is missing or empty, or a glob could
// step out of its root.
func toolPaths(c *claude.StreamControl) (paths []string, ok bool) {
	var in struct {
		FilePath     *string `json:"file_path"`
		NotebookPath *string `json:"notebook_path"`
		Path         *string `json:"path"`
		Pattern      *string `json:"pattern"`
		Glob         *string `json:"glob"`
	}
	if len(c.Input) == 0 || json.Unmarshal(c.Input, &in) != nil {
		return nil, false
	}
	if anyNeedsExpansion(in.FilePath, in.NotebookPath, in.Path, in.Pattern) {
		return nil, false
	}
	switch c.Tool {
	case "Read", "Edit", "MultiEdit", "Write":
		return required(in.FilePath)
	case "NotebookEdit":
		return required(in.NotebookPath)
	case "Glob", "Grep":
		// path is optional and means the working directory, the workspace.
		root := ""
		if in.Path != nil {
			if *in.Path == "" {
				return nil, false
			}
			root = *in.Path
		}
		paths = []string{root}
		if c.Tool == "Glob" {
			if in.Pattern == nil || *in.Pattern == "" || hasDotDot(*in.Pattern) {
				return nil, false
			}
			paths = append(paths, globRoot(root, *in.Pattern))
		} else if in.Glob != nil && hasDotDot(*in.Glob) {
			return nil, false
		}
		return paths, true
	}
	return nil, false
}

// needsExpansion reports whether Claude Code or a shell may expand p to a
// path we cannot see: a leading ~ (home, or ~user), $VAR or %VAR%.
func needsExpansion(p string) bool {
	return strings.HasPrefix(p, "~") || strings.HasPrefix(p, "$") || strings.HasPrefix(p, "%")
}

func anyNeedsExpansion(ps ...*string) bool {
	return slices.ContainsFunc(ps, func(p *string) bool { return p != nil && needsExpansion(*p) })
}

func required(p *string) ([]string, bool) {
	if p == nil || *p == "" {
		return nil, false
	}
	return []string{*p}, true
}

// hasDotDot reports whether a glob has a ".." element, which can leave the
// directory it is rooted in however the wildcards expand.
func hasDotDot(pattern string) bool {
	return slices.Contains(strings.FieldsFunc(pattern, func(r rune) bool { return r == '/' || r == '\\' }), "..")
}

// globRoot is the literal directory a glob pattern starts in: an absolute
// pattern is its own root, a relative one hangs off root.
func globRoot(root, pattern string) string {
	if i := strings.IndexAny(pattern, "*?[{"); i >= 0 {
		pattern = pattern[:i]
		if j := strings.LastIndexAny(pattern, "/\\"); j >= 0 {
			pattern = pattern[:j+1]
		} else {
			pattern = ""
		}
	}
	if filepath.IsAbs(pattern) {
		return pattern
	}
	return filepath.Join(root, pattern)
}

// maxLinkHops bounds the symlinks followed while resolving one path.
const maxLinkHops = 40

// resolvePath makes p absolute (relative to base), cleans it, and resolves
// symlinks in the part that exists, so a link cannot lead out of a dir. A
// dangling symlink is followed to its missing target. It returns "" when the
// path cannot be resolved safely (a link loop, an unreadable entry): "" is
// within no dir, so it is judged unknown.
func resolvePath(base, p string) string {
	if !filepath.IsAbs(p) {
		p = filepath.Join(base, p)
	}
	p = filepath.Clean(p)
	rest := ""
	hops := 0
	for cur := p; ; {
		resolved, err := filepath.EvalSymlinks(cur)
		if err == nil {
			return filepath.Join(resolved, rest)
		}
		if !errors.Is(err, fs.ErrNotExist) && !isNotDir(err) {
			return ""
		}
		target, isLink, ok := danglingTarget(cur)
		if !ok {
			return ""
		}
		if isLink {
			hops++
			if hops > maxLinkHops {
				return ""
			}
			cur = target
			continue
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return ""
		}
		rest = filepath.Join(filepath.Base(cur), rest)
		cur = parent
	}
}

// danglingTarget reads the symlink at p, if it is one, and returns its target
// as a clean absolute path. ok is false when p cannot be inspected.
func danglingTarget(p string) (target string, isLink, ok bool) {
	fi, err := os.Lstat(p)
	if err != nil {
		return "", false, errors.Is(err, fs.ErrNotExist) || isNotDir(err)
	}
	if fi.Mode()&fs.ModeSymlink == 0 {
		return "", false, true
	}
	target, err = os.Readlink(p)
	if err != nil {
		return "", false, false
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(p), target)
	}
	return filepath.Clean(target), true, true
}

func isNotDir(err error) bool {
	var pe *fs.PathError
	return errors.As(err, &pe) && strings.Contains(pe.Err.Error(), "not a directory")
}

// within reports whether p is dir or inside it.
func within(dir, p string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// deniedPathRules are Claude Code deny rules for the protected dirs. Claude
// applies deny rules even under bypassPermissions, where it never asks us.
// A rule path starting with // is absolute.
func deniedPathRules(dirs ...string) []string {
	var rules []string
	for _, d := range dirs {
		if d == "" {
			continue
		}
		glob := "/" + filepath.ToSlash(filepath.Clean(d)) + "/**"
		for _, tool := range []string{"Read", "Edit", "Write"} {
			rules = append(rules, tool+"("+glob+")")
		}
	}
	return rules
}
