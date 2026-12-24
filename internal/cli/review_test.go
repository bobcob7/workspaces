package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/config"
	"github.com/bobcob7/workspaces/internal/git"
	"github.com/bobcob7/workspaces/internal/lifetime"
	"github.com/bobcob7/workspaces/internal/repo"
	"github.com/bobcob7/workspaces/internal/review/collect"
	"github.com/bobcob7/workspaces/internal/review/guide"
	"github.com/bobcob7/workspaces/internal/review/record"
	"github.com/bobcob7/workspaces/internal/review/store"
	"github.com/bobcob7/workspaces/internal/review/submit"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// reviewedRepo is the repo id newReviewApp's review workspace reviews.
const reviewedRepo = "github.com/bobcob7/buff-bear"

// reviewApp is a test App inside a review workspace: a real git repo at
// a commit, a review record, and CONFIG_DIR under a temp directory.
type reviewApp struct {
	*mockedApp
	paths  config.Paths
	ws     workspace.Workspace
	repo   string
	commit string
}

// newReviewApp returns an App whose working directory is in a review
// workspace that reviews reviewedRepo with security and go.
func newReviewApp(t *testing.T) *reviewApp {
	t.Helper()
	e := &reviewApp{mockedApp: newMockedApp(), paths: config.NewPaths(t.TempDir())}
	e.app.configs = &configLoaderMock{LoadFunc: func(string) (config.Paths, config.Config, error) {
		return e.paths, testConfig(), nil
	}}
	e.app.paths = e.paths
	e.ws = workspace.Workspace{ID: "review-buff-bear-3f2a9c1-d8efb24f", Path: filepath.Join(e.paths.Workspaces, "review-buff-bear-3f2a9c1-d8efb24f")}
	e.ws.Repos = []workspace.Repo{{ID: reviewedRepo, Path: "buff-bear"}}
	e.repo = filepath.Join(e.ws.Path, "buff-bear")
	e.commit = commitRepo(t, e.repo)
	e.store.ContainingFunc = func(dir string) (workspace.Workspace, error) {
		if strings.HasPrefix(dir, e.ws.Path) {
			return e.ws, nil
		}
		return workspace.Workspace{}, workspace.ErrNotFound
	}
	e.app.getwd = func() (string, error) { return e.repo, nil }
	require.NoError(t, os.MkdirAll(filepath.Join(e.paths.State, e.ws.ID), 0o750))
	rec := record.Record{Repo: reviewedRepo, Ref: e.commit, Profiles: []record.Profile{{Name: "security", Model: "opus"}, {Name: "go", Auto: true}}}
	require.NoError(t, record.Write(record.Path(e.paths.State, e.ws.ID), &rec))
	return e
}

// testCommit is the commit testRecord reviews.
const testCommit = "3f2a9c1e4b5d6f7a8b9c0d1e2f3a4b5c6d7e8f90"

// testRecord is a review of reviewedRepo's pull request 42 at testCommit
// with security and go.
func testRecord() record.Record {
	return record.Record{
		Repo: reviewedRepo, Ref: testCommit, Requester: "fix-login-d8efb24f", StartedAt: testNow(),
		Profiles: []record.Profile{{Name: "security", Model: "opus"}, {Name: "go", Auto: true}},
		PR:       &record.PR{Number: 42, URL: "https://github.com/bobcob7/buff-bear/pull/42", Base: "main", HeadBranch: "feat/login"},
	}
}

// commitRepo makes a git repo at dir with a 20-line client.go committed,
// and returns the commit.
func commitRepo(t *testing.T, dir string) string {
	t.Helper()
	require.NoError(t, os.MkdirAll(dir, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "client.go"), []byte(strings.Repeat("line\n", 20)), 0o600))
	runner := git.NewRunner(e2eLogger(), "git", os.Environ())
	for _, args := range [][]string{
		{"init", "-q"},
		{"add", "-A"},
		{"-c", "user.email=test@example.test", "-c", "user.name=test", "-c", "commit.gpgsign=false", "commit", "-qm", "init"},
	} {
		_, err := runner.Run(t.Context(), dir, args...)
		require.NoError(t, err)
	}
	out, err := runner.Run(t.Context(), dir, "rev-parse", "HEAD")
	require.NoError(t, err)
	return strings.TrimSpace(string(out))
}

// reviewDoc is a valid review under profile, without ref; replace edits
// it as text.
func reviewDoc(profile string, replace ...string) string {
	doc := `{"version":"1","verdict":"request_changes","profile":"` + profile + `",` +
		`"summary":"The retry loop drops the caller's deadline, so cancellation never reaches the client.",` +
		`"comments":[{"id":"dropped-context-1","priority":8,"category":"correctness",` +
		`"body":"c.do ignores the caller's ctx, so cancellation never propagates to the request.",` +
		`"anchors":[{"file":"client.go","line":3,"end_line":5}],` +
		`"suggestions":[{"summary":"Pass the caller's ctx through to c.do","effort":"trivial","scope":"line",` +
		`"pros":["Deadlines propagate"],"cons":["Callers see a change"]}]}]}`
	return strings.NewReplacer(replace...).Replace(doc)
}

// run runs ws with args and stdin, and returns its exit code.
func (e *reviewApp) run(t *testing.T, stdin string, args ...string) int {
	t.Helper()
	e.app.stdin = strings.NewReader(stdin)
	return e.app.Run(t.Context(), args)
}

func TestApp_newReviewCmd(t *testing.T) {
	app, _, _ := newTestApp()
	cmd := app.newReviewCmd()
	t.Run("has the requester's and reviewer's operations", func(t *testing.T) {
		var names []string
		for _, c := range cmd.Commands() {
			names = append(names, c.Name())
		}
		assert.ElementsMatch(t, []string{"start", "resolve", "wait", "report", "list", "decide", "acted", "profiles", "prime", "describe", "submit", "context"}, names)
	})
	t.Run("refuses an unknown operation", func(t *testing.T) {
		requireUsageError(t, cmd.Args(cmd, []string{"nope"}))
	})
}

func TestApp_findReviewWorkspace(t *testing.T) {
	t.Run("finds the workspace and its record", func(t *testing.T) {
		e := newReviewApp(t)
		rw, err := e.app.findReviewWorkspace()
		require.NoError(t, err)
		assert.Equal(t, e.ws.ID, rw.ws.ID)
		assert.Equal(t, e.commit, rw.record.Ref)
	})
	t.Run("outside every workspace is review_not_found", func(t *testing.T) {
		e := newReviewApp(t)
		e.app.getwd = func() (string, error) { return t.TempDir(), nil }
		requireCode(t, codeReviewNotFound, errOf(e.app.findReviewWorkspace()))
	})
	t.Run("a workspace without a review record is review_not_found", func(t *testing.T) {
		e := newReviewApp(t)
		require.NoError(t, os.Remove(record.Path(e.paths.State, e.ws.ID)))
		err := errOf(e.app.findReviewWorkspace())
		requireCode(t, codeReviewNotFound, err)
		assert.ErrorContains(t, err, "isn't a review workspace")
	})
	t.Run("a record from a newer ws is an error", func(t *testing.T) {
		e := newReviewApp(t)
		path := record.Path(e.paths.State, e.ws.ID)
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(path, []byte(strings.Replace(string(data), "version = 1", "version = 9", 1)), 0o600))
		err = errOf(e.app.findReviewWorkspace())
		require.ErrorContains(t, err, "newer ws")
		assert.Equal(t, exitFailed, asCLIError(err).exitCode())
	})
	t.Run("a working directory it can't read", func(t *testing.T) {
		e := newReviewApp(t)
		e.app.getwd = func() (string, error) { return "", errors.New("gone") }
		require.ErrorContains(t, errOf(e.app.findReviewWorkspace()), "gone")
	})
}

func errOf(_ any, err error) error {
	return err
}

func TestReviewWorkspace_repo(t *testing.T) {
	rw := reviewWorkspace{
		ws:     workspace.Workspace{ID: "w", Path: string(filepath.Separator) + "ws", Repos: []workspace.Repo{{ID: "github.com/a/x", Path: "x"}, {ID: reviewedRepo, Path: "bb"}}},
		record: record.Record{Repo: reviewedRepo},
	}
	dir, id, err := rw.repo()
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(string(filepath.Separator)+"ws", "bb"), dir)
	assert.Equal(t, reviewedRepo, id.String())
	rw.record.Repo = "github.com/a/missing"
	_, _, err = rw.repo()
	require.ErrorContains(t, err, "isn't in workspace w")
}

func TestApp_runReviewPrime(t *testing.T) {
	t.Run("prints the workflow", func(t *testing.T) {
		e := newReviewApp(t)
		require.Equal(t, exitOK, e.run(t, "", "review", "prime"), e.stderr.String())
		assert.Equal(t, guide.Prime(), e.stdout.String())
	})
	t.Run("appends a built-in profile's guide", func(t *testing.T) {
		e := newReviewApp(t)
		require.Equal(t, exitOK, e.run(t, "", "review", "prime", "--profile", "go"), e.stderr.String())
		assert.True(t, strings.HasPrefix(e.stdout.String(), guide.Prime()))
		assert.Contains(t, e.stdout.String(), "--- reviewer profile: go ---")
	})
	t.Run("a user's profile replaces the built-in", func(t *testing.T) {
		e := newReviewApp(t)
		require.NoError(t, os.MkdirAll(e.paths.ReviewProfiles, 0o750))
		require.NoError(t, os.WriteFile(filepath.Join(e.paths.ReviewProfiles, "security.md"), []byte("---\ndescription: ours\n---\nOur security guide.\n"), 0o600))
		require.Equal(t, exitOK, e.run(t, "", "review", "prime", "--profile=security"), e.stderr.String())
		assert.True(t, strings.HasSuffix(e.stdout.String(), "Our security guide.\n"))
	})
	t.Run("a profile the review doesn't run is profile_unknown, exit 2", func(t *testing.T) {
		e := newReviewApp(t)
		e.app.global.json = false
		assert.Equal(t, exitUsage, e.run(t, "", "review", "prime", "--profile", "tests"))
		assert.Empty(t, e.stdout.String())
		assert.Contains(t, e.stderr.String(), `profile "tests" isn't one of this review's profiles: security, go`)
		requireCode(t, codeProfileUnknown, e.app.runReviewPrime("tests", true))
	})
	t.Run("a profile no file defines is profile_unknown", func(t *testing.T) {
		e := newReviewApp(t)
		rec := record.Record{Repo: reviewedRepo, Ref: e.commit, Profiles: []record.Profile{{Name: "cobol"}}}
		require.NoError(t, record.Write(record.Path(e.paths.State, e.ws.ID), &rec))
		requireCode(t, codeProfileUnknown, e.app.runReviewPrime("cobol", true))
	})
	t.Run("a broken profile file is config_invalid", func(t *testing.T) {
		e := newReviewApp(t)
		require.NoError(t, os.MkdirAll(e.paths.ReviewProfiles, 0o750))
		require.NoError(t, os.WriteFile(filepath.Join(e.paths.ReviewProfiles, "go.md"), []byte("no front matter"), 0o600))
		requireCode(t, codeConfigInvalid, e.app.runReviewPrime("go", true))
	})
	t.Run("outside a review workspace is review_not_found, exit 3", func(t *testing.T) {
		e := newReviewApp(t)
		e.app.getwd = func() (string, error) { return t.TempDir(), nil }
		assert.Equal(t, exitNotFound, e.run(t, "", "review", "prime"))
		assert.Empty(t, e.stdout.String())
	})
	t.Run("refuses --json and arguments", func(t *testing.T) {
		e := newReviewApp(t)
		assert.Equal(t, exitUsage, e.run(t, "", "--json", "review", "prime"))
		assert.Equal(t, exitUsage, e.run(t, "", "review", "prime", "go"))
	})
}

func TestApp_runReviewDescribe(t *testing.T) {
	t.Run("prints the document shape and the index", func(t *testing.T) {
		e := newReviewApp(t)
		require.Equal(t, exitOK, e.run(t, "", "review", "describe"), e.stderr.String())
		var out map[string]any
		require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &out))
		assert.Equal(t, guide.DocumentShape(), out["summary"])
		assert.NotEmpty(t, out["index"])
	})
	t.Run("--list prints the index alone", func(t *testing.T) {
		e := newReviewApp(t)
		require.Equal(t, exitOK, e.run(t, "", "review", "describe", "--list"), e.stderr.String())
		var out map[string]any
		require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &out))
		assert.NotContains(t, out, "summary")
		assert.Contains(t, e.stdout.String(), "review-profile")
	})
	t.Run("--lens opens entries once each, in the order given", func(t *testing.T) {
		e := newReviewApp(t)
		require.Equal(t, exitOK, e.run(t, "", "review", "describe", "--lens=review-ref, priority,review-ref"), e.stderr.String())
		var out struct {
			Entries []struct {
				Name string `json:"name"`
			} `json:"entries"`
		}
		require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &out))
		require.Len(t, out.Entries, 2)
		assert.Equal(t, "review-ref", out.Entries[0].Name)
		assert.Equal(t, "comments.priority", out.Entries[1].Name)
	})
	t.Run("an unknown lens is a usage error", func(t *testing.T) {
		e := newReviewApp(t)
		assert.Equal(t, exitUsage, e.run(t, "", "review", "describe", "--lens=nope"))
		assert.Contains(t, e.stderr.String(), `unknown lens "nope"`)
		assert.Empty(t, e.stdout.String())
	})
	t.Run("an empty name is a usage error", func(t *testing.T) {
		e := newReviewApp(t)
		requireUsageError(t, e.app.runReviewDescribe("priority,", true, false))
	})
	t.Run("--lens and --list together are a usage error", func(t *testing.T) {
		e := newReviewApp(t)
		requireUsageError(t, e.app.runReviewDescribe("priority", true, true))
	})
	t.Run("outside a review workspace is review_not_found", func(t *testing.T) {
		e := newReviewApp(t)
		e.app.getwd = func() (string, error) { return t.TempDir(), nil }
		requireCode(t, codeReviewNotFound, e.app.runReviewDescribe("", false, false))
	})
}

func TestResolveLenses(t *testing.T) {
	registry, err := guide.NewRegistry()
	require.NoError(t, err)
	t.Run("an ambiguous name lists its candidates", func(t *testing.T) {
		_, err := resolveLenses(registry, "code")
		requireUsageError(t, err)
		assert.Equal(t, map[string]any{"candidates": []string{"comments.code", "comments.suggestions.code"}}, asCLIError(err).details)
	})
}

func TestApp_runReviewSubmit(t *testing.T) {
	t.Run("stores a review read from stdin, filling in ref", func(t *testing.T) {
		e := newReviewApp(t)
		require.Equal(t, exitOK, e.run(t, reviewDoc("security"), "--json", "review", "submit", "-"), e.stderr.String())
		var out map[string]any
		require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &out))
		want := filepath.Join(e.paths.Reviews, "github.com", "bobcob7", "buff-bear", e.commit, "security.json")
		assert.Equal(t, want, out["path"])
		assert.Nil(t, out["superseded"])
		assert.Equal(t, e.ws.ID, out["workspace"])
		assert.Equal(t, reviewedRepo, out["repo"])
		assert.Equal(t, e.commit, out["ref"])
		assert.Equal(t, "security", out["profile"])
		assert.Equal(t, true, out["valid"])
		assert.Equal(t, []any{}, out["warnings"])
		stored, err := os.ReadFile(want)
		require.NoError(t, err)
		assert.Contains(t, string(stored), `"ref":"`+e.commit+`"`)
	})
	t.Run("records the run and the time, in UTC", func(t *testing.T) {
		e := newReviewApp(t)
		e.app.now = func() time.Time { return testNow().In(time.FixedZone("east", 3600)) }
		require.Equal(t, exitOK, e.run(t, reviewDoc("go"), "review", "submit"), e.stderr.String())
		data, err := os.ReadFile(filepath.Join(e.paths.Reviews, "github.com", "bobcob7", "buff-bear", e.commit, "submissions.meta.json"))
		require.NoError(t, err)
		assert.JSONEq(t, `{"version": 1, "submissions": [
			{"profile": "go", "n": 1, "run": "`+e.ws.ID+`", "at": "2026-10-19T12:00:00Z", "drafts": 0, "priors": []}]}`, string(data))
	})
	t.Run("a resubmission supersedes the earlier one", func(t *testing.T) {
		e := newReviewApp(t)
		path := filepath.Join(t.TempDir(), "review.json")
		require.NoError(t, os.WriteFile(path, []byte(reviewDoc("go")), 0o600))
		require.Equal(t, exitOK, e.run(t, "", "review", "submit", path), e.stderr.String())
		e.stdout.Reset()
		require.Equal(t, exitOK, e.run(t, "", "--json", "review", "submit", path), e.stderr.String())
		var out map[string]any
		require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &out))
		assert.Equal(t, filepath.Join(e.paths.Reviews, "github.com", "bobcob7", "buff-bear", e.commit, "go.1.json"), out["superseded"])
	})
	t.Run("as text, names the stored file", func(t *testing.T) {
		e := newReviewApp(t)
		require.Equal(t, exitOK, e.run(t, reviewDoc("go"), "review", "submit"), e.stderr.String())
		assert.Contains(t, e.stdout.String(), "stored the go review of "+reviewedRepo+" at "+e.commit[:7]+": ")
	})
	t.Run("an invalid review is review_invalid, exit 1, with diagnostics and lenses in details", func(t *testing.T) {
		e := newReviewApp(t)
		code := e.run(t, reviewDoc("tests", `"line":3`, `"line":30`), "--json", "review", "submit")
		assert.Equal(t, exitFailed, code)
		assert.Empty(t, e.stdout.String())
		var out struct {
			Error struct {
				Code    string `json:"code"`
				Details struct {
					Diagnostics []struct {
						Name string `json:"name"`
					} `json:"diagnostics"`
					Lenses []string `json:"lenses"`
				} `json:"details"`
			} `json:"error"`
		}
		require.NoError(t, json.Unmarshal(e.stderr.Bytes(), &out), e.stderr.String())
		assert.Equal(t, "review_invalid", out.Error.Code)
		names := []string{}
		for _, d := range out.Error.Details.Diagnostics {
			names = append(names, d.Name)
		}
		assert.Contains(t, names, "review-profile")
		assert.Contains(t, names, "anchor-line-out-of-range")
		assert.Contains(t, out.Error.Details.Lenses, "review-profile")
		assert.NoDirExists(t, filepath.Join(e.paths.Reviews, "github.com"))
	})
	t.Run("as text, an invalid review lists its diagnostics after the message", func(t *testing.T) {
		e := newReviewApp(t)
		assert.Equal(t, exitFailed, e.run(t, reviewDoc("tests"), "review", "submit"))
		lines := strings.Split(strings.TrimSpace(e.stderr.String()), "\n")
		require.Len(t, lines, 3, e.stderr.String())
		assert.Equal(t, "ws: the review has 1 error; revise it and resubmit", lines[0])
		assert.True(t, strings.HasPrefix(lines[1], "  error review-profile /profile: "), lines[1])
		assert.Equal(t, "  ws review describe --lens=review-profile explains them", lines[2])
	})
	t.Run("a review of a diverged checkout is review_unverifiable, exit 1", func(t *testing.T) {
		e := newReviewApp(t)
		require.NoError(t, os.WriteFile(filepath.Join(e.repo, "client.go"), []byte("edited\n"), 0o600))
		assert.Equal(t, exitFailed, e.run(t, reviewDoc("security"), "--json", "review", "submit"))
		assert.Contains(t, e.stderr.String(), `"code":"review_unverifiable"`)
		assert.Contains(t, e.stderr.String(), "anchor-worktree-diverged")
	})
	t.Run("a file it can't read is a usage error", func(t *testing.T) {
		e := newReviewApp(t)
		assert.Equal(t, exitUsage, e.run(t, "", "review", "submit", filepath.Join(t.TempDir(), "missing.json")))
	})
	t.Run("more than one path is a usage error", func(t *testing.T) {
		e := newReviewApp(t)
		assert.Equal(t, exitUsage, e.run(t, "", "review", "submit", "a", "b"))
	})
	t.Run("outside a review workspace is review_not_found, exit 3", func(t *testing.T) {
		e := newReviewApp(t)
		e.app.getwd = func() (string, error) { return t.TempDir(), nil }
		assert.Equal(t, exitNotFound, e.run(t, reviewDoc("go"), "--json", "review", "submit"))
		assert.Contains(t, e.stderr.String(), `"code":"review_not_found"`)
	})
	t.Run("a store it can't write is an internal error", func(t *testing.T) {
		e := newReviewApp(t)
		require.NoError(t, os.WriteFile(e.paths.Reviews, nil, 0o600))
		assert.Equal(t, exitFailed, e.run(t, reviewDoc("go"), "--json", "review", "submit"))
		assert.Contains(t, e.stderr.String(), `"code":"internal"`)
	})
}

// A submission is paid for on every loop of a reviewer's revise-and-submit
// cycle, so its output has a budget: a fixed cost for a clean run, and a
// cost per diagnostic.
func TestReviewSubmitStaysWithinBudget(t *testing.T) {
	const (
		cleanBudget         = 250
		perDiagnosticBudget = 80
	)
	clean := newReviewApp(t)
	require.Equal(t, exitOK, clean.run(t, reviewDoc("go"), "--json", "review", "submit"), clean.stderr.String())
	cleanTokens := len(clean.stdout.String()) / 4
	assert.LessOrEqual(t, cleanTokens, cleanBudget)
	flawed := newReviewApp(t)
	require.Equal(t, exitFailed, flawed.run(t, reviewDoc("tests", `"priority":8`, `"priority":12`), "--json", "review", "submit"))
	var out struct {
		Error struct {
			Details struct {
				Diagnostics []any `json:"diagnostics"`
			} `json:"details"`
		} `json:"error"`
	}
	require.NoError(t, json.Unmarshal(flawed.stderr.Bytes(), &out))
	n := len(out.Error.Details.Diagnostics)
	require.Positive(t, n)
	perDiagnostic := len(flawed.stderr.String()) / 4 / n
	assert.LessOrEqual(t, perDiagnostic, perDiagnosticBudget, "each diagnostic costs about %d tokens", perDiagnostic)
}

const earlierCommit = "1111111111111111111111111111111111111111"

// onPR makes e's review one of pull request 42.
func (e *reviewApp) onPR(t *testing.T) {
	t.Helper()
	rec := record.Record{
		Repo: reviewedRepo, Ref: e.commit, StartedAt: testNow(), PR: &record.PR{Number: 42},
		Profiles: []record.Profile{{Name: "security"}, {Name: "go"}},
	}
	require.NoError(t, record.Write(record.Path(e.paths.State, e.ws.ID), &rec))
}

// earlier stores doc as an earlier round's go review of the pull request.
func (e *reviewApp) earlier(t *testing.T, doc string) {
	t.Helper()
	e.earlierBy(t, "go", doc)
}

// earlierBy is earlier for the review of profile.
func (e *reviewApp) earlierBy(t *testing.T, profile, doc string) {
	t.Helper()
	id, err := repo.ParseID(reviewedRepo)
	require.NoError(t, err)
	st := store.New(e.paths.Reviews)
	require.NoError(t, st.SaveRun("earlier-run", &record.Record{
		Repo: reviewedRepo, Ref: earlierCommit, StartedAt: testNow().Add(-time.Hour), PR: &record.PR{Number: 42},
		Profiles: []record.Profile{{Name: "go"}},
	}))
	_, err = st.Submit(t.Context(), id, earlierCommit, &store.Submission{Profile: profile, Doc: []byte(doc), Run: "earlier-run", At: testNow()})
	require.NoError(t, err)
}

// submitted runs submit --json with args and decodes its result.
func (e *reviewApp) submitted(t *testing.T, stdin string, args ...string) submitJSON {
	t.Helper()
	e.stdout.Reset()
	require.Equal(t, exitOK, e.run(t, stdin, append([]string{"--json", "review", "submit"}, args...)...), e.stderr.String())
	var out submitJSON
	require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &out))
	return out
}

// goProfile is the go profile in the report of e's review.
func (e *reviewApp) goProfile(t *testing.T) reviewProfileJSON {
	t.Helper()
	e.lifetime.ListFunc = func(context.Context) (lifetime.Listing, error) { return lifetime.Listing{}, nil }
	e.store.FindFunc = func(string) (workspace.Workspace, error) { return e.ws, nil }
	e.stdout.Reset()
	require.Equal(t, exitOK, e.run(t, "", "--json", "review", "report", e.ws.ID), e.stderr.String())
	var out reviewReportJSON
	require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &out))
	profiles := out.Profiles
	for i := range profiles {
		if profiles[i].Name == "go" {
			return profiles[i]
		}
	}
	t.Fatal("the report has no go profile")
	return reviewProfileJSON{}
}

func (e *reviewApp) meta(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(e.paths.Reviews, "github.com", "bobcob7", "buff-bear", e.commit, "submissions.meta.json"))
	require.NoError(t, err)
	return string(data)
}

func TestApp_deliverReview(t *testing.T) {
	t.Run("with history: refused, drafted, still missing, then stored", func(t *testing.T) {
		e := newReviewApp(t)
		e.onPR(t)
		e.earlier(t, reviewDoc("go"))
		assert.Equal(t, exitUsage, e.run(t, reviewDoc("go"), "--json", "review", "submit"))
		assert.Contains(t, e.stderr.String(), `"code":"draft_required"`)
		assert.Contains(t, e.stderr.String(), "this pull request has earlier findings: run ws review submit --draft first, read the history it prints, then submit")
		assert.True(t, e.goProfile(t).Missing)
		assert.Nil(t, e.goProfile(t).Draft)
		out := e.submitted(t, reviewDoc("go"), "--draft")
		assert.False(t, out.Stored)
		require.NotNil(t, out.Draft)
		require.NotNil(t, out.History)
		assert.Equal(t, out.Draft.Path, out.Path)
		assert.Equal(t, e.ws.ID, out.Draft.Run)
		assert.Equal(t, 1, out.Draft.N)
		assert.Nil(t, out.Superseded)
		assert.Contains(t, *out.History, "1111111/go:dropped-context-1")
		p := e.goProfile(t)
		assert.True(t, p.Missing)
		require.NotNil(t, p.Draft)
		assert.Equal(t, out.Path, p.Draft.Path)
		done, err := reviewJudge{state: e.paths.State, store: store.New(e.paths.Reviews)}.Complete(t.Context(), &e.ws)
		require.NoError(t, err)
		assert.False(t, done)
		final := e.submitted(t, "", out.Path)
		assert.True(t, final.Stored)
		assert.Nil(t, final.Draft)
		assert.Nil(t, final.History)
		assert.Contains(t, e.meta(t), `"drafts": 1`)
		assert.Nil(t, e.goProfile(t).Draft)
		again := e.submitted(t, reviewDoc("go"))
		assert.True(t, again.Stored)
		assert.NotNil(t, again.Superseded)
	})
	t.Run("another profile's draft doesn't count", func(t *testing.T) {
		e := newReviewApp(t)
		e.onPR(t)
		e.earlier(t, reviewDoc("go"))
		id, err := repo.ParseID(reviewedRepo)
		require.NoError(t, err)
		_, err = store.New(e.paths.Reviews).SaveDraft(t.Context(), id, e.commit, e.ws.ID, "security", []byte(reviewDoc("security")))
		require.NoError(t, err)
		assert.Equal(t, exitUsage, e.run(t, reviewDoc("go"), "review", "submit"))
		assert.Contains(t, e.stderr.String(), "submit --draft first")
	})
	t.Run("another run's draft doesn't count", func(t *testing.T) {
		e := newReviewApp(t)
		e.onPR(t)
		e.earlier(t, reviewDoc("go"))
		id, err := repo.ParseID(reviewedRepo)
		require.NoError(t, err)
		_, err = store.New(e.paths.Reviews).SaveDraft(t.Context(), id, e.commit, "other-run", "go", []byte(reviewDoc("go")))
		require.NoError(t, err)
		assert.Equal(t, exitUsage, e.run(t, reviewDoc("go"), "--json", "review", "submit"))
		assert.Contains(t, e.stderr.String(), `"code":"draft_required"`)
	})
	t.Run("this run's own review is no earlier round", func(t *testing.T) {
		e := newReviewApp(t)
		e.onPR(t)
		rec, err := record.Read(record.Path(e.paths.State, e.ws.ID))
		require.NoError(t, err)
		// As ws review start does, so the history finds this run's commit.
		require.NoError(t, store.New(e.paths.Reviews).SaveRun(e.ws.ID, &rec))
		assert.True(t, e.submitted(t, reviewDoc("go")).Stored)
		assert.True(t, e.submitted(t, reviewDoc("go")).Stored)
	})
	t.Run("the report shows the newest draft of any run", func(t *testing.T) {
		e := newReviewApp(t)
		e.onPR(t)
		id, err := repo.ParseID(reviewedRepo)
		require.NoError(t, err)
		st := store.New(e.paths.Reviews)
		old, err := st.SaveDraft(t.Context(), id, e.commit, "z-run", "go", []byte("{}"))
		require.NoError(t, err)
		require.NoError(t, os.Chtimes(old.Path, testNow(), testNow()))
		newest, err := st.SaveDraft(t.Context(), id, e.commit, "a-run", "go", []byte("{}"))
		require.NoError(t, err)
		require.NotNil(t, e.goProfile(t).Draft)
		assert.Equal(t, newest.Path, e.goProfile(t).Draft.Path)
	})
	t.Run("as text, a draft prints its path and the history", func(t *testing.T) {
		e := newReviewApp(t)
		e.onPR(t)
		e.earlier(t, reviewDoc("go"))
		require.Equal(t, exitOK, e.run(t, reviewDoc("go"), "review", "submit", "--draft"), e.stderr.String())
		text := e.stdout.String()
		assert.Contains(t, text, "kept a draft of the go review of "+reviewedRepo)
		assert.Contains(t, text, "go.1.json")
		assert.Contains(t, text, "History of pull request #42 for the go profile")
		assert.NotContains(t, text, "final review\n")
	})
	for name, setup := range map[string]func(t *testing.T, e *reviewApp){
		"without a pull request": func(*testing.T, *reviewApp) {},
		"without history": func(t *testing.T, e *reviewApp) {
			t.Helper()
			e.onPR(t)
		},
	} {
		t.Run(name+", --draft stores the final review", func(t *testing.T) {
			e := newReviewApp(t)
			setup(t, e)
			out := e.submitted(t, reviewDoc("go"), "--draft")
			assert.True(t, out.Stored)
			assert.Nil(t, out.Draft)
			assert.Nil(t, out.History)
			e.stdout.Reset()
			require.Equal(t, exitOK, e.run(t, reviewDoc("go"), "review", "submit", "--draft"), e.stderr.String())
			assert.Contains(t, e.stdout.String(), "no earlier findings to compare with, so this is your final review\n")
		})
	}
	t.Run("a draft with errors keeps nothing", func(t *testing.T) {
		e := newReviewApp(t)
		e.onPR(t)
		e.earlier(t, reviewDoc("go"))
		assert.Equal(t, exitFailed, e.run(t, reviewDoc("go", `"line":3`, `"line":30`), "--json", "review", "submit", "--draft"))
		assert.Contains(t, e.stderr.String(), `"code":"review_invalid"`)
		assert.NoDirExists(t, filepath.Join(e.paths.Reviews, "github.com", "bobcob7", "buff-bear", e.commit))
	})
	for _, args := range [][]string{{}, {"--draft"}} {
		t.Run("a history that can't be read stores the review with a warning "+strings.Join(args, ""), func(t *testing.T) {
			e := newReviewApp(t)
			e.onPR(t)
			e.earlier(t, reviewDoc("go"))
			lock := filepath.Join(e.paths.Reviews, "github.com", "bobcob7", "buff-bear", earlierCommit, ".lock")
			require.NoError(t, os.Remove(lock))
			require.NoError(t, os.Mkdir(lock, 0o750))
			out := e.submitted(t, reviewDoc("go"), args...)
			assert.True(t, out.Stored)
			require.Len(t, out.Warnings, 1)
			assert.Contains(t, out.Warnings[0], "couldn't read the history of pull request #42")
			e.stdout.Reset()
			require.Equal(t, exitOK, e.run(t, reviewDoc("go"), append([]string{"review", "submit"}, args...)...))
			assert.NotContains(t, e.stdout.String(), "no earlier findings")
		})
	}
	t.Run("unreadable earlier reviews are a warning", func(t *testing.T) {
		e := newReviewApp(t)
		e.onPR(t)
		e.earlier(t, "not json")
		out := e.submitted(t, reviewDoc("go"))
		assert.True(t, out.Stored)
		require.Len(t, out.Warnings, 1)
		assert.Contains(t, out.Warnings[0], "couldn't read 1 stored review of earlier rounds")
	})
}

func TestApp_loadHistory_cancelled(t *testing.T) {
	for name, draft := range map[string]bool{"a submit": false, "a draft": true} {
		t.Run(name+" that is cancelled stores nothing", func(t *testing.T) {
			e := newReviewApp(t)
			e.onPR(t)
			e.earlier(t, reviewDoc("go"))
			c := e.checked(t)
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			_, _, err := e.app.loadHistory(ctx, store.New(e.paths.Reviews), c)
			require.ErrorIs(t, err, context.Canceled)
			require.ErrorIs(t, e.app.deliverReview(ctx, c, draft), context.Canceled)
			assert.NoDirExists(t, e.commitDir())
		})
	}
}

// commitDir is where the reviews of e's commit are stored.
func (e *reviewApp) commitDir() string {
	return filepath.Join(e.paths.Reviews, "github.com", "bobcob7", "buff-bear", e.commit)
}

// checked is e's go review, as it is after the checks.
func (e *reviewApp) checked(t *testing.T) *checkedReview {
	t.Helper()
	rec, err := record.Read(record.Path(e.paths.State, e.ws.ID))
	require.NoError(t, err)
	id, err := repo.ParseID(reviewedRepo)
	require.NoError(t, err)
	return &checkedReview{rw: reviewWorkspace{ws: e.ws, record: rec}, id: id, out: submit.Outcome{Profile: "go", Document: []byte(reviewDoc("go"))}}
}

func TestApp_deliverReview_drafts(t *testing.T) {
	for name, args := range map[string][]string{"submit": nil, "submit --draft": {"--draft"}} {
		t.Run("drafts that is a file: "+name+" warns and stores", func(t *testing.T) {
			e := newReviewApp(t)
			e.onPR(t)
			e.earlier(t, reviewDoc("go"))
			require.NoError(t, os.MkdirAll(e.commitDir(), 0o750))
			require.NoError(t, os.WriteFile(filepath.Join(e.commitDir(), "drafts"), nil, 0o600))
			out := e.submitted(t, reviewDoc("go"), args...)
			assert.True(t, out.Stored)
			require.Len(t, out.Warnings, 1)
			assert.Contains(t, out.Warnings[0], filepath.Join(e.commitDir(), "drafts")+" isn't a directory")
		})
	}
	t.Run("a draft that can't be saved warns and stores", func(t *testing.T) {
		e := newReviewApp(t)
		e.onPR(t)
		e.earlier(t, reviewDoc("go"))
		dir := filepath.Join(e.commitDir(), "drafts", e.ws.ID)
		require.NoError(t, os.MkdirAll(dir, 0o750))
		require.NoError(t, os.Chmod(dir, 0o500))
		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
		out := e.submitted(t, reviewDoc("go"), "--draft")
		assert.True(t, out.Stored)
		assert.Nil(t, out.Draft)
		require.Len(t, out.Warnings, 1)
		assert.Contains(t, out.Warnings[0], "couldn't keep a draft")
		assert.Contains(t, out.Warnings[0], dir)
	})
	t.Run("unreadable earlier reviews are named beside a readable history", func(t *testing.T) {
		e := newReviewApp(t)
		e.onPR(t)
		e.earlier(t, reviewDoc("go"))
		bad := filepath.Join(e.paths.Reviews, "github.com", "bobcob7", "buff-bear", earlierCommit, "tests.json")
		require.NoError(t, os.WriteFile(bad, []byte("{"), 0o600))
		out := e.submitted(t, reviewDoc("go"), "--draft")
		require.Len(t, out.Warnings, 1)
		assert.Contains(t, out.Warnings[0], bad)
		assert.Contains(t, out.Warnings[0], "input is not valid JSON")
	})
	t.Run("the report prefers this run's draft over a newer one", func(t *testing.T) {
		e := newReviewApp(t)
		e.onPR(t)
		id, err := repo.ParseID(reviewedRepo)
		require.NoError(t, err)
		st := store.New(e.paths.Reviews)
		mine, err := st.SaveDraft(t.Context(), id, e.commit, e.ws.ID, "go", []byte("{}"))
		require.NoError(t, err)
		require.NoError(t, os.Chtimes(mine.Path, testNow(), testNow()))
		_, err = st.SaveDraft(t.Context(), id, e.commit, "other-run", "go", []byte("{}"))
		require.NoError(t, err)
		require.NotNil(t, e.goProfile(t).Draft)
		assert.Equal(t, mine.Path, e.goProfile(t).Draft.Path)
		// Another review of the commit, listed later: without the working
		// directory, its run would be the one asked about.
		other := workspace.Workspace{ID: "other-run"}
		require.NoError(t, os.MkdirAll(filepath.Join(e.paths.State, other.ID), 0o750))
		rec := e.checked(t).rw.record
		require.NoError(t, record.Write(record.Path(e.paths.State, other.ID), &rec))
		e.lifetime.ListFunc = func(context.Context) (lifetime.Listing, error) {
			return lifetime.Listing{Workspaces: []lifetime.Entry{{Workspace: e.ws}, {Workspace: other}}}, nil
		}
		e.stdout.Reset()
		require.Equal(t, exitOK, e.run(t, "", "--json", "review", "report", "--repo", reviewedRepo, "--ref", e.commit), e.stderr.String())
		assert.Contains(t, e.stdout.String(), mine.Path)
	})
}

// Which earlier findings of another profile make a go review draft first.
func TestApp_needsDraft_otherProfiles(t *testing.T) {
	for decision, want := range map[string]bool{"": false, store.DecisionFix: false, store.DecisionSkip: true} {
		t.Run("another profile's finding decided "+strconv.Quote(decision), func(t *testing.T) {
			e := newReviewApp(t)
			e.onPR(t)
			e.earlierBy(t, "security", reviewDoc("security"))
			if decision != "" {
				e.decideEarlier(t, "security:dropped-context-1", decision)
			}
			if !want {
				assert.True(t, e.submitted(t, reviewDoc("go")).Stored)
				return
			}
			require.Equal(t, exitUsage, e.run(t, reviewDoc("go"), "--json", "review", "submit"))
			assert.Contains(t, e.stderr.String(), `"code":"draft_required"`)
			out := e.submitted(t, reviewDoc("go"), "--draft")
			assert.False(t, out.Stored)
			require.NotNil(t, out.History)
			assert.Contains(t, *out.History, "- 1111111/security:dropped-context-1 P8 skip by person")
		})
	}
}

func (e *reviewApp) decideEarlier(t *testing.T, key, decision string) {
	t.Helper()
	authority := store.AuthorityPerson
	e.decideEarlierAs(t, key, &store.Decision{Decision: decision, Authority: &authority})
}

// decideEarlierAs stores decision for the finding key of the earlier round.
func (e *reviewApp) decideEarlierAs(t *testing.T, key string, decision *store.Decision) {
	t.Helper()
	id, err := repo.ParseID(reviewedRepo)
	require.NoError(t, err)
	require.NoError(t, store.New(e.paths.Reviews).Decide(t.Context(), id, earlierCommit, func(_ *collect.Result, d store.Decisions) error {
		d[key] = *decision
		return nil
	}))
}

// The size is checked again after ws fills in ref, which makes the review
// longer than what was read.
func TestApp_runReviewSubmit_filledSize(t *testing.T) {
	padded := func(n int) string {
		return reviewDoc("go", `"Callers see a change"`, `"`+strings.Repeat("x", n)+`"`)
	}
	// The stored size of a review padded by one byte.
	probe := newReviewApp(t)
	info, err := os.Stat(probe.submitted(t, padded(1)).Path)
	require.NoError(t, err)
	fit := store.MaxReviewSize - int(info.Size()) + 1
	t.Run("takes a review of exactly the limit once ref is in", func(t *testing.T) {
		e := newReviewApp(t)
		info, err := os.Stat(e.submitted(t, padded(fit)).Path)
		require.NoError(t, err)
		assert.EqualValues(t, store.MaxReviewSize, info.Size())
	})
	t.Run("refuses one byte more, though what was read is under it", func(t *testing.T) {
		e := newReviewApp(t)
		require.Less(t, len(padded(fit+1)), store.MaxReviewSize)
		assert.Equal(t, exitUsage, e.run(t, padded(fit+1), "--json", "review", "submit"))
		assert.Contains(t, e.stderr.String(), "the review is over 2097152 bytes")
		assert.NoDirExists(t, e.commitDir())
	})
}

// A Bash result over 30,000 characters is cut to a preview, so a draft's
// output stays under it however much the history and the checks have to say.
func TestApp_keepDraft_fits(t *testing.T) {
	hostile := strings.Repeat(`<a href=\"x\">&\n`, 12)
	var earlier, now []string
	for i := range 200 {
		earlier = append(earlier, `{"id":"old-`+strconv.Itoa(i)+`","priority":5,"body":"`+hostile+`","anchors":[]}`)
	}
	for i := range 25 {
		// The same body and anchor each time, which the advisories note.
		now = append(now, fmt.Sprintf(`{"id":"thin-%d","priority":5,"category":"correctness","body":"c.do ignores the caller's ctx, so cancellation never propagates.",`+
			`"anchors":[{"file":"client.go","line":3}],"suggestions":[{"summary":"Pass the caller's ctx through to c.do","effort":"trivial","scope":"line","pros":["Deadlines propagate"],"cons":["Callers see a change"]}]}`, i+1))
	}
	doc := `{"version":"1","verdict":"request_changes","profile":"go","summary":"The retry loop drops the caller's deadline, so cancellation never reaches the client.","comments":[` + strings.Join(now, ",") + `]}`
	for _, tc := range []struct {
		format  []string
		warning string
	}{
		{format: []string{"--json"}},
		{},
		{warning: strings.Repeat("w", 5000)},
	} {
		e := newReviewApp(t)
		if tc.warning != "" {
			e.lifetime.WarningsFunc = func() []string { return []string{tc.warning} }
		}
		e.onPR(t)
		e.earlier(t, `{"comments":[`+strings.Join(earlier, ",")+`]}`)
		require.Equal(t, exitOK, e.run(t, doc, append(tc.format, "review", "submit", "--draft")...), e.stderr.String())
		size := e.stdout.Len() + e.stderr.Len()
		assert.LessOrEqual(t, size, outputBudget)
		assert.Greater(t, size, 20000, "the history is there")
		assert.Contains(t, e.stdout.String(), "Left out to fit")
		assert.Contains(t, e.stdout.String()+e.stderr.String(), tc.warning)
		if len(tc.format) > 0 {
			var out submitJSON
			require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &out))
			assert.GreaterOrEqual(t, out.Counts.Advisories, 25)
		}
	}
}

func TestHistoryBudget(t *testing.T) {
	for rest, want := range map[int]int{0: maxHistory, 9000: 20000, 25000: minHistory, 40000: minHistory} {
		assert.Equal(t, want, historyBudget(rest), rest)
	}
}

func TestApp_readReview(t *testing.T) {
	big := strings.Repeat(" ", store.MaxReviewSize+1)
	path := filepath.Join(t.TempDir(), "big.json")
	require.NoError(t, os.WriteFile(path, []byte(big), 0o600))
	for name, arg := range map[string]string{"stdin": "-", "a file": path} {
		t.Run("refuses "+name+" over 2 MiB", func(t *testing.T) {
			e := newReviewApp(t)
			assert.Equal(t, exitUsage, e.run(t, big, "--json", "review", "submit", arg))
			assert.Contains(t, e.stderr.String(), "the review is over 2097152 bytes")
		})
	}
}

func e2eLogger() *slog.Logger {
	return slog.New(slog.NewJSONHandler(io.Discard, nil))
}

// priorDoc is a go review whose finding names the earlier one ref.
func priorDoc(ref, relation string) string {
	return reviewDoc("go", `"id":"dropped-context-1"`, `"id":"dropped-context-1","prior":{"ref":"`+ref+`","relation":"`+relation+`"}`)
}

func TestApp_runReviewSubmit_prior(t *testing.T) {
	const ref = "1111111/go:dropped-context-1"
	// final submits a draft and then the final review of doc.
	final := func(t *testing.T, e *reviewApp, doc string) submitJSON {
		t.Helper()
		draft := e.submitted(t, doc, "--draft")
		require.False(t, draft.Stored)
		return e.submitted(t, doc)
	}
	t.Run("an unknown ref is review_invalid, and nothing is stored", func(t *testing.T) {
		for _, onPR := range []bool{true, false} {
			e := newReviewApp(t)
			if onPR {
				e.onPR(t)
				e.earlier(t, reviewDoc("go"))
			}
			assert.Equal(t, exitFailed, e.run(t, priorDoc("2222222/go:dropped-context-1", "repeats"), "--json", "review", "submit", "--draft"))
			assert.Contains(t, e.stderr.String(), `"code":"review_invalid"`)
			assert.Contains(t, e.stderr.String(), "prior-ref")
			assert.NoDirExists(t, e.commitDir())
		}
	})
	t.Run("a reversal without a reason is stored with the advisory", func(t *testing.T) {
		e := newReviewApp(t)
		e.onPR(t)
		e.earlier(t, reviewDoc("go"))
		draft := e.submitted(t, priorDoc(ref, "reverses"), "--draft")
		assert.Equal(t, 0, draft.Counts.Errors)
		require.Len(t, draft.Diagnostics, 1)
		assert.Equal(t, "prior-why-now", draft.Diagnostics[0].Name)
		out := e.submitted(t, priorDoc(ref, "reverses"))
		assert.True(t, out.Stored)
		require.Len(t, out.Diagnostics, 1)
		assert.Contains(t, e.meta(t), `"ref": "`+ref+`"`)
		assert.Contains(t, e.meta(t), `"sha": "`+earlierCommit+`"`)
	})
	t.Run("follows without a reason has no advisory", func(t *testing.T) {
		e := newReviewApp(t)
		e.onPR(t)
		e.earlier(t, reviewDoc("go"))
		assert.Empty(t, final(t, e, priorDoc(ref, "follows")).Diagnostics)
	})
	t.Run("the stored decision doesn't follow a later change", func(t *testing.T) {
		e := newReviewApp(t)
		e.onPR(t)
		e.earlier(t, reviewDoc("go"))
		authority, by := store.AuthorityAgent, "ws-agent-1"
		e.decideEarlierAs(t, "go:dropped-context-1", &store.Decision{Decision: store.DecisionSkip, Authority: &authority, By: &by, Note: "handled by the caller"})
		assert.Len(t, final(t, e, priorDoc(ref, "repeats")).Diagnostics, 1)
		e.decideEarlier(t, "go:dropped-context-1", store.DecisionFix)
		var meta struct {
			Submissions []store.SubmissionMeta `json:"submissions"`
		}
		require.NoError(t, json.Unmarshal([]byte(e.meta(t)), &meta))
		require.Len(t, meta.Submissions, 1)
		require.Len(t, meta.Submissions[0].Priors, 1)
		prior := meta.Submissions[0].Priors[0]
		require.NotNil(t, prior.Decision)
		assert.Equal(t, store.PriorMeta{
			Finding: "dropped-context-1", Ref: ref, Commit: earlierCommit, Profile: "go", N: 1,
			ID: "dropped-context-1", Relation: "repeats",
			Decision: &store.Decision{Decision: store.DecisionSkip, Authority: &authority, By: &by, Note: "handled by the caller", At: prior.Decision.At},
		}, prior)
	})
	t.Run("a repeat of a repeat of a skip needs a reason", func(t *testing.T) {
		e := newReviewApp(t)
		e.onPR(t)
		e.earlier(t, reviewDoc("go"))
		e.decideEarlier(t, "go:dropped-context-1", store.DecisionSkip)
		id, err := repo.ParseID(reviewedRepo)
		require.NoError(t, err)
		middle := strings.Repeat("2", 40)
		require.NoError(t, store.New(e.paths.Reviews).SaveRun("middle", &record.Record{
			Repo: reviewedRepo, Ref: middle, StartedAt: testNow().Add(-time.Minute), PR: &record.PR{Number: 42},
			Profiles: []record.Profile{{Name: "go"}},
		}))
		_, err = store.New(e.paths.Reviews).Submit(t.Context(), id, middle, &store.Submission{
			Profile: "go", Doc: []byte(reviewDoc("go")), Run: "middle", Priors: []store.PriorMeta{{
				Finding: "dropped-context-1", Ref: ref, Commit: earlierCommit, Profile: "go", N: 1, ID: "dropped-context-1",
				Relation: "repeats", Decision: &store.Decision{Decision: store.DecisionSkip},
			}},
		})
		require.NoError(t, err)
		for relation, advised := range map[string]int{"repeats": 1, "follows": 0} {
			out := e.submitted(t, priorDoc("2222222/go:dropped-context-1", relation), "--draft")
			assert.Len(t, out.Diagnostics, advised, relation)
		}
		out := e.submitted(t, priorDoc("2222222/go:dropped-context-1", "repeats"))
		require.Len(t, out.Diagnostics, 1)
		assert.Equal(t, "prior-why-now", out.Diagnostics[0].Name)
		assert.Contains(t, e.meta(t), `"inherited_from": "`+ref+`"`)
		assert.Contains(t, e.meta(t), `"decision": "skip"`)
	})
	t.Run("a ref left out of the printed history resolves", func(t *testing.T) {
		e := newReviewApp(t)
		e.onPR(t)
		var many []string
		for i := range 40 {
			many = append(many, `{"id":"old-`+strconv.Itoa(i)+`","priority":`+strconv.Itoa(1+i/4)+`,"body":"`+strings.Repeat("x", 2000)+`","anchors":[]}`)
		}
		e.earlier(t, `{"comments":[`+strings.Join(many, ",")+`]}`)
		draft := e.submitted(t, priorDoc("1111111/go:old-0", "follows"), "--draft")
		require.NotNil(t, draft.History)
		assert.NotContains(t, *draft.History, "go:old-0 ")
		assert.True(t, e.submitted(t, priorDoc("1111111/go:old-0", "follows")).Stored)
	})
	t.Run("a history that can't be read records no priors", func(t *testing.T) {
		e := newReviewApp(t)
		e.onPR(t)
		e.earlier(t, reviewDoc("go"))
		lock := filepath.Join(e.paths.Reviews, "github.com", "bobcob7", "buff-bear", earlierCommit, ".lock")
		require.NoError(t, os.Remove(lock))
		require.NoError(t, os.Mkdir(lock, 0o750))
		out := e.submitted(t, priorDoc("2222222/go:gone-1", "repeats"))
		assert.True(t, out.Stored)
		assert.Contains(t, e.meta(t), `"priors": null`)
	})
}
