package links

import "github.com/bobcob7/workspaces/internal/wiki"

// Status values of a resolved link.
const (
	StatusOK      = "ok"
	StatusBroken  = "broken"
	StatusUnknown = "unknown"
)

// Reasons a link is broken or unknown.
const (
	ReasonNotFound         = "not_found"
	ReasonAmbiguous        = "ambiguous"
	ReasonInvalid          = "invalid"
	ReasonOutsideScope     = "outside_scope"
	ReasonScopeUnavailable = "scope_unavailable"
)

// Table is what resolution looks pages up in: one scope's pages.
type Table interface {
	ByID(id string) (wiki.Summary, bool)
	ByPath(path string) (wiki.Summary, bool)
	ByAlias(path string) (wiki.Summary, bool)
	ByTitle(title string) []wiki.Summary
}

// Resolved is a link with the scope it points into and what it found.
type Resolved struct {
	Raw    Raw
	Scope  wiki.Scope
	Status string
	Reason string
	Target *wiki.Summary
}

// Resolve resolves r against the table of its target scope, found with
// tables (nil table: StatusUnknown/scope_unavailable). from is the linking
// page's scope.
func Resolve(r Raw, from wiki.Scope, tables func(wiki.Scope) Table) Resolved {
	scope := linkScope(r, from)
	out := Resolved{Raw: r, Scope: scope}
	if r.Invalid != "" {
		return withStatus(out, StatusBroken, r.Invalid)
	}
	table := tables(scope)
	if table == nil {
		return withStatus(out, StatusUnknown, ReasonScopeUnavailable)
	}
	target, reason := lookupTarget(r, table)
	if reason != "" {
		return withStatus(out, StatusBroken, reason)
	}
	out.Target = &target
	return withStatus(out, StatusOK, "")
}

func withStatus(out Resolved, status, reason string) Resolved {
	out.Status = status
	out.Reason = reason
	return out
}

// lookupTarget finds the page r names, by id, then path, then alias, then
// title. The reason is empty when a page was found.
func lookupTarget(r Raw, table Table) (wiki.Summary, string) {
	if r.ID != "" {
		return found(table.ByID(r.ID))
	}
	if r.Path != "" {
		if target, reason := found(table.ByPath(r.Path)); reason == "" {
			return target, ""
		}
		if target, reason := found(table.ByAlias(r.Path)); reason == "" {
			return target, ""
		}
	}
	if r.Title != "" && (r.Kind == KindWikilink) {
		return lookupTitle(r.Title, table)
	}
	return wiki.Summary{}, ReasonNotFound
}

func found(target wiki.Summary, ok bool) (wiki.Summary, string) {
	if !ok {
		return wiki.Summary{}, ReasonNotFound
	}
	return target, ""
}

func lookupTitle(title string, table Table) (wiki.Summary, string) {
	matches := table.ByTitle(title)
	switch len(matches) {
	case 0:
		return wiki.Summary{}, ReasonNotFound
	case 1:
		return matches[0], ""
	}
	return wiki.Summary{}, ReasonAmbiguous
}
