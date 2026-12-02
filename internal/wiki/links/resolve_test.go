package links

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/wiki"
)

type fakeTable struct {
	byID    map[string]wiki.Summary
	byPath  map[string]wiki.Summary
	byAlias map[string]wiki.Summary
	byTitle map[string][]wiki.Summary
}

func (f fakeTable) ByID(id string) (wiki.Summary, bool) {
	page, ok := f.byID[id]
	return page, ok
}

func (f fakeTable) ByPath(path string) (wiki.Summary, bool) {
	page, ok := f.byPath[path]
	return page, ok
}

func (f fakeTable) ByAlias(path string) (wiki.Summary, bool) {
	page, ok := f.byAlias[path]
	return page, ok
}

func (f fakeTable) ByTitle(title string) []wiki.Summary {
	return f.byTitle[strings.ToLower(title)]
}

var (
	localScope = wiki.Scope{Kind: wiki.KindLocal}
	pageOne    = wiki.Summary{ID: "wp-111111111111", Path: "one", Title: "One", Scope: localScope}
	pageTwo    = wiki.Summary{ID: "wp-222222222222", Path: "two", Title: "Two", Scope: localScope}
)

func localTables(table Table) func(wiki.Scope) Table {
	return func(scope wiki.Scope) Table {
		if scope == localScope {
			return table
		}
		return nil
	}
}

func TestResolve(t *testing.T) {
	t.Run("resolves an id, a path and an alias in that order", func(t *testing.T) {
		table := fakeTable{
			byID:    map[string]wiki.Summary{pageOne.ID: pageOne},
			byPath:  map[string]wiki.Summary{"one": pageOne},
			byAlias: map[string]wiki.Summary{"one": pageTwo},
		}
		got := Resolve(Raw{Kind: KindMarkdown, ID: pageOne.ID}, localScope, localTables(table))
		assert.Equal(t, StatusOK, got.Status)
		assert.Equal(t, pageOne.ID, got.Target.ID)
		got = Resolve(Raw{Kind: KindMarkdown, Path: "one"}, localScope, localTables(table))
		assert.Equal(t, pageOne.ID, got.Target.ID)
	})
	t.Run("falls back to an alias when no path matches", func(t *testing.T) {
		table := fakeTable{byAlias: map[string]wiki.Summary{"old": pageTwo}}
		got := Resolve(Raw{Kind: KindMarkdown, Path: "old"}, localScope, localTables(table))
		assert.Equal(t, StatusOK, got.Status)
		assert.Equal(t, pageTwo.ID, got.Target.ID)
	})
	t.Run("falls back from a wikilink path to its title", func(t *testing.T) {
		table := fakeTable{byTitle: map[string][]wiki.Summary{"old title": {pageOne}}}
		got := Resolve(Raw{Kind: KindWikilink, Path: "old-title", Title: "Old Title"}, localScope, localTables(table))
		assert.Equal(t, StatusOK, got.Status)
		assert.Equal(t, pageOne.ID, got.Target.ID)
	})
	t.Run("reports an ambiguous title as broken", func(t *testing.T) {
		table := fakeTable{byTitle: map[string][]wiki.Summary{"same": {pageOne, pageTwo}}}
		got := Resolve(Raw{Kind: KindWikilink, Title: "Same"}, localScope, localTables(table))
		assert.Equal(t, StatusBroken, got.Status)
		assert.Equal(t, ReasonAmbiguous, got.Reason)
		assert.Nil(t, got.Target)
	})
	t.Run("does not match a markdown link by title", func(t *testing.T) {
		table := fakeTable{byTitle: map[string][]wiki.Summary{"one": {pageOne}}}
		got := Resolve(Raw{Kind: KindMarkdown, Path: "missing"}, localScope, localTables(table))
		assert.Equal(t, StatusBroken, got.Status)
		assert.Equal(t, ReasonNotFound, got.Reason)
	})
	t.Run("reports a missing page as broken not_found", func(t *testing.T) {
		got := Resolve(Raw{Kind: KindWikilink, Path: "gone", Title: "gone"}, localScope, localTables(fakeTable{}))
		assert.Equal(t, StatusBroken, got.Status)
		assert.Equal(t, ReasonNotFound, got.Reason)
	})
	t.Run("reports an invalid link as broken without consulting a table", func(t *testing.T) {
		called := false
		tables := func(wiki.Scope) Table {
			called = true
			return fakeTable{}
		}
		got := Resolve(Raw{Kind: KindMarkdown, Invalid: ReasonOutsideScope}, localScope, tables)
		assert.Equal(t, StatusBroken, got.Status)
		assert.Equal(t, ReasonOutsideScope, got.Reason)
		assert.False(t, called)
	})
	t.Run("reports a scope with no table as unknown", func(t *testing.T) {
		repo := wiki.Scope{Kind: wiki.KindRepo, Name: "github.com/o/n"}
		got := Resolve(Raw{Kind: KindReference, Scope: &repo, Path: "a"}, localScope, localTables(fakeTable{}))
		assert.Equal(t, StatusUnknown, got.Status)
		assert.Equal(t, ReasonScopeUnavailable, got.Reason)
		assert.Equal(t, repo, got.Scope)
	})
	t.Run("looks in the link's own scope", func(t *testing.T) {
		project := wiki.Scope{Kind: wiki.KindProject, Name: "feeler"}
		table := fakeTable{byPath: map[string]wiki.Summary{"notes": pageTwo}}
		tables := func(scope wiki.Scope) Table {
			if scope == project {
				return table
			}
			return nil
		}
		got := Resolve(Raw{Kind: KindReference, Scope: &project, Path: "notes"}, localScope, tables)
		require.Equal(t, StatusOK, got.Status)
		assert.Equal(t, project, got.Scope)
		assert.Equal(t, pageTwo.ID, got.Target.ID)
	})
}
