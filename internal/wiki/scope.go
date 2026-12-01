package wiki

import (
	"fmt"
	"regexp"
	"strings"
)

// ScopeKind is one of the four kinds of scope (ADR 0088).
type ScopeKind string

const (
	// KindRepo is the docs/wiki directory of a repository checkout.
	KindRepo ScopeKind = "repo"
	// KindProject is a named wiki shared by the workspaces tagged with it.
	KindProject ScopeKind = "project"
	// KindLocal is the wiki kept on this machine.
	KindLocal ScopeKind = "local"
	// KindGlobal is the wiki served by ws wiki serve.
	KindGlobal ScopeKind = "global"
)

// Scope names one wiki: Kind, and Name for repo (host/owner/name) and project.
type Scope struct {
	Kind ScopeKind
	Name string
}

var (
	projectNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
	repoHostPattern    = regexp.MustCompile(`^[a-z0-9.-]+(:\d{1,5})?$`)
	repoPartPattern    = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)
)

// ParseScope parses "local", "global", "project:<name>" or "repo:<host>/<owner>/<name>".
func ParseScope(s string) (Scope, error) {
	switch {
	case s == "local":
		return Scope{Kind: KindLocal}, nil
	case s == "global":
		return Scope{Kind: KindGlobal}, nil
	case strings.HasPrefix(s, "project:"):
		return parseProjectScope(s)
	case strings.HasPrefix(s, "repo:"):
		return parseRepoScope(s)
	}
	return Scope{}, fmt.Errorf("scope %q is not local, global, project:<name> or repo:<id>: %w", s, ErrInvalid)
}

func parseProjectScope(s string) (Scope, error) {
	name := strings.TrimPrefix(s, "project:")
	if !ValidProjectName(name) {
		return Scope{}, fmt.Errorf("scope %q has an invalid project name: %w", s, ErrInvalid)
	}
	return Scope{Kind: KindProject, Name: name}, nil
}

func parseRepoScope(s string) (Scope, error) {
	id := strings.TrimPrefix(s, "repo:")
	if !ValidRepoID(id) {
		return Scope{}, fmt.Errorf("scope %q is not repo:<host>/<owner>/<name>: %w", s, ErrInvalid)
	}
	return Scope{Kind: KindRepo, Name: id}, nil
}

// ValidProjectName reports whether name matches ^[a-z0-9][a-z0-9-]{0,62}$.
func ValidProjectName(name string) bool {
	return projectNamePattern.MatchString(name)
}

// ValidRepoID reports whether id is host/owner/name: a host with an optional
// port, and an owner and a name that are neither "." nor "..".
func ValidRepoID(id string) bool {
	parts := strings.Split(id, "/")
	if len(parts) != 3 {
		return false
	}
	host, owner, name := parts[0], parts[1], parts[2]
	return repoHostPattern.MatchString(host) && validRepoPart(owner) && validRepoPart(name)
}

func validRepoPart(part string) bool {
	return part != "." && part != ".." && repoPartPattern.MatchString(part)
}

// String is the scope in the form ParseScope accepts. It is the "scope" JSON
// value of every command.
func (s Scope) String() string {
	switch s.Kind {
	case KindLocal, KindGlobal:
		return string(s.Kind)
	case KindProject:
		return "project:" + s.Name
	case KindRepo:
		return "repo:" + s.Name
	}
	return ""
}

// DirName is the scope's directory name: "local", "global", "project-<name>"
// or "repo-<host>-<owner>-<name>", with a host port's ':' written as '_'.
func (s Scope) DirName() string {
	switch s.Kind {
	case KindLocal, KindGlobal:
		return string(s.Kind)
	case KindProject:
		return "project-" + s.Name
	case KindRepo:
		return "repo-" + strings.NewReplacer(":", "_", "/", "-").Replace(s.Name)
	}
	return ""
}
