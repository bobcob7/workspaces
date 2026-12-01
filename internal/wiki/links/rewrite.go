package links

import (
	"path"
	"slices"
	"strings"

	"github.com/bobcob7/workspaces/internal/wiki"
)

// Rewrite replaces, outside code, every link in body to oldPath in scope with
// the same form pointing at newPath: same-scope wikilinks, wiki: and @wiki:
// links, and markdown links. Labels, fragments and the relative style of
// markdown links are kept. Title links, id links and other scopes' links are
// left alone. It returns the new body and the number of links replaced.
func Rewrite(body, pagePath, oldPath, newPath string, scope wiki.Scope) (string, int) {
	var out strings.Builder
	last, count := 0, 0
	links := capCandidates(scanCandidates(body, pagePath))
	for i := range links {
		link := &links[i]
		if !link.intact || link.spanStart < last || !rewritable(&link.raw, scope, oldPath) {
			continue
		}
		out.WriteString(body[last:link.spanStart])
		out.WriteString(replacement(link.form, pagePath, scope, newPath))
		last = link.spanEnd
		count++
	}
	out.WriteString(body[last:])
	return out.String(), count
}

func rewritable(raw *Raw, scope wiki.Scope, oldPath string) bool {
	return oldPath != "" && raw.Invalid == "" && raw.ID == "" && raw.Path == oldPath && linkScope(raw, scope) == scope
}

func replacement(f form, pagePath string, scope wiki.Scope, newPath string) string {
	switch f {
	case formScoped:
		return scope.String() + "/" + newPath
	case formRelative:
		return relativePath(path.Dir(pagePath), newPath)
	case formPlain, formRooted:
		return newPath
	}
	return newPath
}

// relativePath is target written relative to the directory dir.
func relativePath(dir, target string) string {
	dirParts := strings.Split(dir, "/")
	if dir == "." {
		dirParts = nil
	}
	targetParts := strings.Split(target, "/")
	common := 0
	for common < len(dirParts) && common < len(targetParts)-1 && dirParts[common] == targetParts[common] {
		common++
	}
	ups := slices.Repeat([]string{".."}, len(dirParts)-common)
	return strings.Join(append(ups, targetParts[common:]...), "/")
}
