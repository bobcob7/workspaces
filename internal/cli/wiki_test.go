package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/config"
	"github.com/bobcob7/workspaces/internal/wiki"
	"github.com/bobcob7/workspaces/internal/wiki/hub"
	"github.com/bobcob7/workspaces/internal/wiki/projects"
	"github.com/bobcob7/workspaces/internal/wiki/search"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// wikiTestRepo is the repo the test agent has checked out at buff-bear.
const wikiTestRepo = "github.com/bobcob7/buff-bear"

// newWikiAgentApp is a test App run as the agent plan, in dir, under boss.
// plan checks wikiTestRepo out at buff-bear, and the test's wiki is the one
// the app's paths name.
func newWikiAgentApp(t *testing.T) (*mockedApp, string) {
	t.Helper()
	e := newArtifactApp(t)
	dir := t.TempDir()
	tree := []workspace.Workspace{
		{ID: "boss", Path: filepath.Join(dir, "boss")},
		{ID: "plan", Name: "planner", Path: dir, Parent: "boss", Repos: []workspace.Repo{{ID: wikiTestRepo, Path: "buff-bear"}}},
	}
	e.store.ListFunc = func() ([]workspace.Workspace, error) { return tree, nil }
	e.store.ContainingFunc = func(string) (workspace.Workspace, error) { return tree[1], nil }
	e.app.getwd = func() (string, error) { return dir, nil }
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "buff-bear", "docs", "wiki"), 0o755))
	return e, dir
}

// seedWiki writes the pages the wiki tests read: local pages, a page of the
// project infra, a page of another project, and a repo page. It is written
// as a person.
func seedWiki(t *testing.T, e *mockedApp, dir string) {
	t.Helper()
	caller := hub.Caller{Person: true, Workspace: &workspace.Workspace{
		ID: "plan", Path: dir, Repos: []workspace.Repo{{ID: wikiTestRepo, Path: "buff-bear"}},
	}}
	h := hub.New(hub.Config{WikiDir: e.app.paths.Wiki, Now: testNow}, caller)
	put := func(scope wiki.Scope, path, title, body string, tags ...string) {
		t.Helper()
		b, err := h.Backend(t.Context(), scope)
		require.NoError(t, err)
		_, err = b.Put(t.Context(), &wiki.PutRequest{Path: path, Title: title, Tags: tags, Body: body, CreateOnly: true})
		require.NoError(t, err)
	}
	put(wiki.Scope{Kind: wiki.KindLocal}, "runbooks/deploy", "Deploy runbook",
		"Run the deploy job, then see [[runbooks/rollback]].\n", "ops")
	put(wiki.Scope{Kind: wiki.KindLocal}, "runbooks/rollback", "Rollback", "Roll back the deploy.\n")
	put(wiki.Scope{Kind: wiki.KindLocal}, "runbooks/stale", "Stale", "Gone: [[runbooks/missing]].\n")
	put(wiki.Scope{Kind: wiki.KindProject, Name: "infra"}, "infra/hosts", "Hosts", "The hosts.\n")
	put(wiki.Scope{Kind: wiki.KindProject, Name: "other"}, "secret/plan", "Other plan", "Not yours.\n")
	put(wiki.Scope{Kind: wiki.KindRepo, Name: wikiTestRepo}, "architecture", "Architecture", "Overview of buff-bear.\n")
}

// tagPlanProject sets plan's own project tag to infra.
func tagPlanProject(t *testing.T, e *mockedApp) {
	t.Helper()
	tagWorkspaceProject(t, e, "plan", "infra")
}

// tagWorkspaceProject sets the own project tag of workspace id to project.
func tagWorkspaceProject(t *testing.T, e *mockedApp, id, project string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Join(e.app.paths.State, id), 0o700))
	require.NoError(t, projects.WriteTag(e.app.paths.State, id, projects.Tag{Project: project, Source: "set", SetAt: testNow()}))
}

func TestWikiError(t *testing.T) {
	t.Run("a query that doesn't parse is wiki_invalid with its column", func(t *testing.T) {
		err := wikiError(fmt.Errorf("searching: %w", &search.ParseError{Column: 4, Msg: "bad"}))
		ce := asCLIError(err)
		assert.Equal(t, codeWikiInvalid, ce.code)
		assert.Equal(t, 4, ce.details["column"])
	})
	t.Run("a forbidden scope is wiki_forbidden with its reason", func(t *testing.T) {
		ce := asCLIError(wikiError(&wiki.ForbiddenError{Reason: "other_project"}))
		assert.Equal(t, codeWikiForbidden, ce.code)
		assert.Equal(t, "other_project", ce.details["reason"])
		assert.Equal(t, exitRefused, ce.exitCode())
	})
	t.Run("an unreachable scope is wiki_unreachable with a null endpoint", func(t *testing.T) {
		ce := asCLIError(wikiError(&wiki.UnreachableError{Reason: "remote_environment"}))
		assert.Equal(t, codeWikiUnreachable, ce.code)
		assert.Equal(t, "remote_environment", ce.details["reason"])
		assert.Nil(t, ce.details["endpoint"])
		assert.Equal(t, exitFailed, ce.exitCode())
	})
	t.Run("invalid input is wiki_invalid and a missing page is wiki_unknown", func(t *testing.T) {
		assert.Equal(t, codeWikiInvalid, asCLIError(wikiError(fmt.Errorf("bad path: %w", wiki.ErrInvalid))).code)
		assert.Equal(t, codeWikiUnknown, asCLIError(wikiError(fmt.Errorf("page: %w", wiki.ErrNotFound))).code)
	})
	t.Run("other errors pass through unchanged", func(t *testing.T) {
		other := errors.New("disk")
		assert.Equal(t, other, wikiError(other))
		assert.NoError(t, wikiError(nil))
	})
}

func TestWikiTime(t *testing.T) {
	t.Run("is RFC 3339 in UTC to the second", func(t *testing.T) {
		at := time.Date(2026, 11, 30, 12, 0, 0, 999, time.FixedZone("x", 3600))
		assert.Equal(t, "2026-11-30T11:00:00Z", wikiTime(at))
	})
}

func TestStringOrNil(t *testing.T) {
	t.Run("is null for the empty string", func(t *testing.T) {
		assert.Nil(t, stringOrNil(""))
	})
	t.Run("points at the value otherwise", func(t *testing.T) {
		got := stringOrNil("x")
		require.NotNil(t, got)
		assert.Equal(t, "x", *got)
	})
}

func TestEmptySlice(t *testing.T) {
	t.Run("is an empty slice for nil", func(t *testing.T) {
		assert.NotNil(t, emptySlice[string](nil))
		assert.Empty(t, emptySlice[string](nil))
	})
	t.Run("keeps a non-nil slice", func(t *testing.T) {
		assert.Equal(t, []string{"a"}, emptySlice([]string{"a"}))
	})
}

func TestProjectJSON(t *testing.T) {
	t.Run("is null when the workspace has no project", func(t *testing.T) {
		assert.Nil(t, projectJSON(projects.Resolved{Source: projectSourceNone}))
	})
	t.Run("names the project, its source and where it came from", func(t *testing.T) {
		got := projectJSON(projects.Resolved{Project: "infra", Source: "inherited", From: "orch"})
		require.NotNil(t, got)
		assert.Equal(t, wikiProjectJSON{Name: "infra", Source: "inherited", From: stringOrNil("orch")}, *got)
	})
	t.Run("a set project has a null from", func(t *testing.T) {
		got := projectJSON(projects.Resolved{Project: "infra", Source: "set"})
		require.NotNil(t, got)
		assert.Nil(t, got.From)
	})
	t.Run("a cleared project has an empty name", func(t *testing.T) {
		got := projectJSON(projects.Resolved{Source: "cleared", From: "orch"})
		require.NotNil(t, got)
		assert.Empty(t, got.Name)
		assert.Equal(t, "cleared", got.Source)
	})
}

func TestWikiRoundScore(t *testing.T) {
	t.Run("rounds to four places", func(t *testing.T) {
		assert.InDelta(t, 0.3333, roundScore(1.0/3.0), 1e-12)
		assert.InDelta(t, 0.1235, roundScore(0.123456), 1e-12)
	})
	t.Run("keeps 0 and 1", func(t *testing.T) {
		assert.InDelta(t, 0, roundScore(0), 1e-12)
		assert.InDelta(t, 1, roundScore(1), 1e-12)
	})
}

func TestCheckWikiLimit(t *testing.T) {
	t.Run("accepts 1 up to the maximum", func(t *testing.T) {
		assert.NoError(t, checkWikiLimit(1, 200))
		assert.NoError(t, checkWikiLimit(200, 200))
	})
	t.Run("refuses 0 and more than the maximum as usage", func(t *testing.T) {
		assert.Equal(t, codeUsage, asCLIError(checkWikiLimit(0, 200)).code)
		assert.Equal(t, codeUsage, asCLIError(checkWikiLimit(201, 200)).code)
	})
}

func TestApp_personWiki(t *testing.T) {
	t.Run("names no workspace that is not there, as workspace_not_found", func(t *testing.T) {
		e, _ := newWikiAgentApp(t)
		assert.Equal(t, exitNotFound, runMachine(t, e, "--json", "wiki", "list", "--workspace", "nope"))
		assert.Equal(t, string(codeWorkspaceNotFound), errorCodeOf(t, e.stderr))
	})
}

func TestApp_wikiCallerFor(t *testing.T) {
	t.Run("reads the effective project of the workspace", func(t *testing.T) {
		e, _ := newWikiAgentApp(t)
		tagPlanProject(t, e)
		list, err := e.app.workspaces.List()
		require.NoError(t, err)
		caller, resolved, err := e.app.wikiCallerFor(list, "plan")
		require.NoError(t, err)
		assert.Equal(t, "infra", caller.Project)
		assert.Equal(t, "set", resolved.Source)
		require.NotNil(t, caller.Workspace)
		assert.Equal(t, "plan", caller.Workspace.ID)
	})
	t.Run("an unknown workspace has no record and no project", func(t *testing.T) {
		e, _ := newWikiAgentApp(t)
		list, err := e.app.workspaces.List()
		require.NoError(t, err)
		caller, resolved, err := e.app.wikiCallerFor(list, "ghost")
		require.NoError(t, err)
		assert.Nil(t, caller.Workspace)
		assert.Equal(t, projectSourceNone, resolved.Source)
	})
}

func TestWikiSummary(t *testing.T) {
	t.Run("a summary with no tags shows an empty list, not null", func(t *testing.T) {
		got := wikiSummary(&wiki.Summary{Path: "a"})
		assert.NotNil(t, got.Tags)
		assert.Empty(t, got.Tags)
	})
}

func TestPageJSON(t *testing.T) {
	t.Run("a page the cache served shows stale true", func(t *testing.T) {
		got, err := json.Marshal(pageJSON(&wiki.Page{ID: "wp-0123456789ab", Stale: true}, false))
		require.NoError(t, err)
		assert.Contains(t, string(got), `"stale":true`)
	})
	t.Run("a page read from the server shows stale false", func(t *testing.T) {
		got, err := json.Marshal(pageJSON(&wiki.Page{ID: "wp-0123456789ab"}, false))
		require.NoError(t, err)
		assert.Contains(t, string(got), `"stale":false`)
	})
}

func TestApp_WikiGlobalConfig(t *testing.T) {
	t.Parallel()
	t.Run("a bad [wiki.global] fails every global operation with config_invalid", func(t *testing.T) {
		t.Parallel()
		app := New("test", nil, io.Discard, io.Discard, &configLoaderMock{}, nil)
		app.config = config.Config{Wiki: config.Wiki{Global: config.WikiGlobal{URL: "http://wiki.example.com"}}}
		global, err := app.wikiHub(hub.Caller{Person: true}).Backend(t.Context(), wiki.Scope{Kind: wiki.KindGlobal})
		require.NoError(t, err)
		_, err = global.Get(t.Context(), wiki.PageRef{ID: "wp-0123456789ab"})
		assert.Equal(t, codeConfigInvalid, asCLIError(err).code)
	})
	t.Run("a failed global scope has no links to resolve", func(t *testing.T) {
		t.Parallel()
		table, err := failedGlobal{err: io.EOF}.Table(t.Context())
		require.NoError(t, err)
		_, ok := table.ByPath("anything")
		assert.False(t, ok)
	})
}

func TestApp_WikiRemoteEnvironment(t *testing.T) {
	t.Parallel()
	t.Run("an enrolled environment's agent refuses the local scope as remote_environment", func(t *testing.T) {
		t.Parallel()
		app := New("test", nil, io.Discard, io.Discard, &configLoaderMock{}, nil)
		app.environment = "env-a"
		_, err := app.wikiHub(hub.Caller{Person: true}).Backend(t.Context(), wiki.Scope{Kind: wiki.KindLocal})
		require.ErrorIs(t, err, wiki.ErrUnreachable)
		assert.ErrorContains(t, err, "remote_environment")
	})
}
