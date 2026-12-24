package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/config"
	"github.com/bobcob7/workspaces/internal/envproto"
	"github.com/bobcob7/workspaces/internal/lifetime"
	"github.com/bobcob7/workspaces/internal/loop"
	"github.com/bobcob7/workspaces/internal/repo"
	"github.com/bobcob7/workspaces/internal/review/record"
	"github.com/bobcob7/workspaces/internal/review/store"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// callerRecord is the record of the test caller's review of githubPR.
func callerRecord() record.Record {
	return record.Record{
		Version:   1,
		Repo:      "github.com/bobcob7/buff-bear",
		Ref:       testCommit,
		Requester: "fix-login-d8efb24f",
		Profiles:  []record.Profile{{Name: "security"}},
		PR:        &record.PR{Number: 42, URL: githubPR, Base: "main"},
		Isolated:  true,
	}
}

// throughCommand makes e's commands, run through the root command, use e's
// config and fakes.
func throughCommand(e *reviewStartEnv) {
	paths, cfg, lt := e.app.paths, e.app.config, stubLifetime()
	e.app.configs = &configLoaderMock{LoadFunc: func(string) (config.Paths, config.Config, error) { return paths, cfg, nil }}
	e.app.newStores = func(config.Paths, config.Config) stores {
		return stores{cache: e.cache, workspaces: e.store, lifetime: lt, loopData: loop.NewDataStore(paths.State)}
	}
}

// runReviewCmd runs `ws machine review args...`, and returns its exit code.
func runReviewCmd(t *testing.T, e *reviewStartEnv, args ...string) int {
	t.Helper()
	return e.app.execute(t.Context(), e.app.newRootCmd(), append([]string{"machine", "review"}, args...))
}

// working makes e's lifetime list the review workspace id as working.
func working(e *reviewStartEnv, id string) {
	listed(e, id, lifetime.StateWorking)
}

// listed makes e's lifetime list the review workspace id with an agent in
// state.
func listed(e *reviewStartEnv, id string, state lifetime.State) {
	lt := stubLifetime()
	lt.ListFunc = func(context.Context) (lifetime.Listing, error) {
		return lifetime.Listing{Workspaces: []lifetime.Entry{{
			Workspace: workspace.Workspace{ID: id},
			Session:   &lifetime.Session{State: state},
		}}}, nil
	}
	e.app.lifetime = lt
}

// submitProfile stores profile's review of the test commit.
func submitProfile(t *testing.T, e *reviewStartEnv, profile string) {
	t.Helper()
	id, err := repo.ParseID("github.com/bobcob7/buff-bear")
	require.NoError(t, err)
	_, err = store.New(e.app.paths.Reviews).Submit(t.Context(), id, testCommit, &store.Submission{Profile: profile, Doc: []byte(`{}`)})
	require.NoError(t, err)
}

// writeReviewRecord writes a review record for workspace id, asked for by
// requester, as ws review start would.
func writeReviewRecord(t *testing.T, e *reviewStartEnv, id, requester string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Join(e.app.paths.State, id), 0o750))
	rec := callerRecord()
	rec.Requester = requester
	require.NoError(t, record.Write(record.Path(e.app.paths.State, id), &rec))
}

// machineReviewOut decodes the JSON ws machine review start printed.
func machineReviewOut(t *testing.T, e *reviewStartEnv) machineReviewJSON {
	t.Helper()
	var out machineReviewJSON
	require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &out), e.stdout.String())
	return out
}

func TestApp_runMachineReviewStart(t *testing.T) {
	newEnv := func(t *testing.T) *reviewStartEnv {
		t.Helper()
		e := newURLStartEnv(t)
		working(e, e.ws.ID)
		return e
	}
	t.Run("starts an isolated review owned by the caller", func(t *testing.T) {
		e := newEnv(t)
		e.app.warned = []string{"a test warning"}
		require.NoError(t, e.app.runMachineReviewStart(t.Context(), &machineReviewOptions{url: githubPR, profiles: []string{"security:opus"}}))
		rec := e.record(t)
		assert.Equal(t, "fix-login-d8efb24f", rec.Requester)
		assert.Equal(t, 42, rec.PR.Number)
		require.Len(t, e.store.CreateCalls(), 1)
		assert.Equal(t, "fix-login-d8efb24f", e.store.CreateCalls()[0].Opts.Parent)
		assert.Contains(t, e.claudeArgs(t), "--setting-sources=user")
		assert.JSONEq(t, `{"id": "`+e.ws.ID+`", "already": false, "url": "`+githubPR+`",
			"repo": "github.com/bobcob7/buff-bear", "number": 42, "head": "`+testCommit+`", "base": "main",
			"profiles": [{"name": "security", "model": "opus", "auto": false}],
			"wait_command": "ws machine review wait `+e.ws.ID+`", "warnings": ["a test warning"]}`, e.stdout.String())
	})
	t.Run("a second call returns the review it started, and starts nothing", func(t *testing.T) {
		e := newEnv(t)
		opts := &machineReviewOptions{url: githubPR}
		require.NoError(t, e.app.runMachineReviewStart(t.Context(), opts))
		first := machineReviewOut(t, e)
		e.stdout.Reset()
		require.NoError(t, e.app.runMachineReviewStart(t.Context(), opts))
		assert.Len(t, e.claude.StartCalls(), 1)
		out := machineReviewOut(t, e)
		assert.True(t, out.Already)
		assert.Equal(t, first.ID, out.ID)
	})
	t.Run("a review ws review start --isolated started is reused", func(t *testing.T) {
		e := newEnv(t)
		require.NoError(t, e.start(t, &reviewStartOptions{pr: 42, isolated: true}))
		e.stdout.Reset()
		require.NoError(t, e.app.runMachineReviewStart(t.Context(), &machineReviewOptions{url: githubPR}))
		assert.True(t, machineReviewOut(t, e).Already)
		assert.Len(t, e.claude.StartCalls(), 1)
	})
	t.Run("a review started without isolation isn't reused", func(t *testing.T) {
		e := newEnv(t)
		require.NoError(t, e.start(t, &reviewStartOptions{pr: 42}))
		assert.NotContains(t, e.claudeArgs(t), "--setting-sources=user")
		e.stdout.Reset()
		require.NoError(t, e.app.runMachineReviewStart(t.Context(), &machineReviewOptions{url: githubPR}))
		assert.False(t, machineReviewOut(t, e).Already)
		require.Len(t, e.claude.StartCalls(), 2)
		assert.Contains(t, e.claude.StartCalls()[1].Opts.Args, "--setting-sources=user")
	})
	stored := []struct {
		name    string
		change  func(*record.Record)
		already bool
	}{
		{"the same review is reused", func(*record.Record) {}, true},
		{"a review that doesn't say it was isolated isn't reused", func(r *record.Record) { r.Isolated = false }, false},
		{"a review of a different requester isn't reused", func(r *record.Record) { r.Requester = "other-d8efb24f" }, false},
		{"a review of a different repo isn't reused", func(r *record.Record) { r.Repo = "github.com/bobcob7/other" }, false},
		{"a review of a different pull request isn't reused", func(r *record.Record) { r.PR.Number = 43 }, false},
		{"a review of a different head isn't reused", func(r *record.Record) { r.Ref = strings.Repeat("a", 40) }, false},
	}
	for _, tc := range stored {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			rec := callerRecord()
			tc.change(&rec)
			require.NoError(t, store.New(e.app.paths.Reviews).SaveRun("review-old", &rec))
			submitProfile(t, e, "security")
			require.NoError(t, e.app.runMachineReviewStart(t.Context(), &machineReviewOptions{url: githubPR}))
			assert.Equal(t, tc.already, machineReviewOut(t, e).Already)
			assert.Equal(t, tc.already, len(e.claude.StartCalls()) == 0)
		})
	}
	liveness := []struct {
		name      string
		state     lifetime.State // "" for a removed workspace
		submitted []string
		already   bool
	}{
		{"a working review is reused", lifetime.StateWorking, nil, true},
		{"a starting review is reused", lifetime.StateStarting, nil, true},
		{"a removed review that every profile submitted to is reused", "", []string{"security", "go"}, true},
		{"a stopped review that every profile submitted to is reused", lifetime.StateStopped, []string{"security", "go"}, true},
		{"a removed review with no submission isn't reused", "", nil, false},
		{"a removed review missing a profile isn't reused", "", []string{"security"}, false},
		{"a stopped review missing a profile isn't reused", lifetime.StateStopped, []string{"security"}, false},
		{"an idle review missing a profile isn't reused", lifetime.StateIdle, []string{"go"}, false},
	}
	for _, tc := range liveness {
		t.Run(tc.name, func(t *testing.T) {
			e := newURLStartEnv(t)
			if tc.state != "" {
				listed(e, "review-old", tc.state)
			}
			rec := callerRecord()
			rec.Profiles = []record.Profile{{Name: "security"}, {Name: "go"}}
			require.NoError(t, store.New(e.app.paths.Reviews).SaveRun("review-old", &rec))
			for _, p := range tc.submitted {
				submitProfile(t, e, p)
			}
			require.NoError(t, e.app.runMachineReviewStart(t.Context(), &machineReviewOptions{url: githubPR}))
			assert.Equal(t, tc.already, machineReviewOut(t, e).Already)
			assert.Equal(t, tc.already, len(e.claude.StartCalls()) == 0)
		})
	}
	t.Run("a dead newer review doesn't hide an older working one", func(t *testing.T) {
		e := newURLStartEnv(t)
		working(e, "review-old")
		runs := store.New(e.app.paths.Reviews)
		rec := callerRecord()
		require.NoError(t, runs.SaveRun("review-old", &rec))
		rec.StartedAt = rec.StartedAt.Add(time.Hour)
		require.NoError(t, runs.SaveRun("review-dead", &rec))
		require.NoError(t, e.app.runMachineReviewStart(t.Context(), &machineReviewOptions{url: githubPR}))
		assert.Equal(t, "review-old", machineReviewOut(t, e).ID)
		assert.Empty(t, e.claude.StartCalls())
	})
	ignored := []struct {
		name  string
		opts  machineReviewOptions
		names string
	}{
		{"--profile", machineReviewOptions{profiles: []string{"security"}}, "--profile"},
		{"--auto", machineReviewOptions{auto: []string{"go"}}, "--auto"},
		{"--model", machineReviewOptions{model: "opus"}, "--model"},
		{"--focus", machineReviewOptions{focus: "the token handling"}, "--focus"},
		{"every option", machineReviewOptions{profiles: []string{"security"}, auto: []string{"go"}, model: "opus", focus: "x"}, "--profile, --auto, --model, --focus"},
	}
	for _, tc := range ignored {
		t.Run("reusing a review warns that "+tc.name+" was ignored", func(t *testing.T) {
			e := newEnv(t)
			require.NoError(t, e.app.runMachineReviewStart(t.Context(), &machineReviewOptions{url: githubPR}))
			e.stdout.Reset()
			tc.opts.url = githubPR
			require.NoError(t, e.app.runMachineReviewStart(t.Context(), &tc.opts))
			out := machineReviewOut(t, e)
			require.True(t, out.Already)
			assert.Equal(t, []string{"returned the review already started for this head, so " + tc.names + " was ignored; --again starts a new review with it"}, out.Warnings)
		})
	}
	t.Run("reusing a review warns that --base was ignored", func(t *testing.T) {
		e := newEnv(t)
		require.NoError(t, e.app.runMachineReviewStart(t.Context(), &machineReviewOptions{url: forgejoPR, base: "main"}))
		e.stdout.Reset()
		require.NoError(t, e.app.runMachineReviewStart(t.Context(), &machineReviewOptions{url: forgejoPR, base: "release"}))
		out := machineReviewOut(t, e)
		require.True(t, out.Already)
		assert.Equal(t, "main", out.Base)
		require.Len(t, out.Warnings, 1)
		assert.Contains(t, out.Warnings[0], "so --base was ignored")
	})
	t.Run("reusing a review with no options warns of nothing", func(t *testing.T) {
		e := newEnv(t)
		require.NoError(t, e.app.runMachineReviewStart(t.Context(), &machineReviewOptions{url: githubPR}))
		e.stdout.Reset()
		require.NoError(t, e.app.runMachineReviewStart(t.Context(), &machineReviewOptions{url: githubPR}))
		assert.Empty(t, machineReviewOut(t, e).Warnings)
	})
	t.Run("outside a workspace is outside_workspace, and starts nothing", func(t *testing.T) {
		e := newEnv(t)
		e.store.ContainingFunc = func(string) (workspace.Workspace, error) {
			return workspace.Workspace{}, workspace.ErrNotFound
		}
		requireCode(t, codeOutsideWorkspace, e.app.runMachineReviewStart(t.Context(), &machineReviewOptions{url: githubPR}))
		assert.Empty(t, e.claude.StartCalls())
	})
	refused := []struct {
		name string
		opts machineReviewOptions
	}{
		{"a --model that starts with -", machineReviewOptions{model: "-x"}},
		{"a --model over 128 bytes", machineReviewOptions{model: strings.Repeat("m", 129)}},
		{"a --focus over the limit", machineReviewOptions{focus: strings.Repeat("f", envproto.MaxFocusBytes+1)}},
		{"a --profile model that starts with -", machineReviewOptions{profiles: []string{"security:-x"}}},
		{"an --auto model with other characters", machineReviewOptions{auto: []string{"go:big model"}}},
	}
	for _, tc := range refused {
		t.Run(tc.name+" is usage, and starts nothing", func(t *testing.T) {
			e := newEnv(t)
			tc.opts.url = githubPR
			requireUsageError(t, e.app.runMachineReviewStart(t.Context(), &tc.opts))
			assert.Empty(t, e.claude.StartCalls())
		})
	}
	t.Run("--again starts another review", func(t *testing.T) {
		e := newEnv(t)
		require.NoError(t, e.app.runMachineReviewStart(t.Context(), &machineReviewOptions{url: githubPR}))
		e.stdout.Reset()
		require.NoError(t, e.app.runMachineReviewStart(t.Context(), &machineReviewOptions{url: githubPR, again: true}))
		assert.Len(t, e.claude.StartCalls(), 2)
		assert.False(t, machineReviewOut(t, e).Already)
	})
	t.Run("a reviewer can't start a review", func(t *testing.T) {
		e := newEnv(t)
		writeReviewRecord(t, e, "fix-login-d8efb24f", "someone")
		requireUsageError(t, e.app.runMachineReviewStart(t.Context(), &machineReviewOptions{url: githubPR}))
		assert.Empty(t, e.claude.StartCalls())
	})
	t.Run("a repo spec is pr_url_invalid before anything is read", func(t *testing.T) {
		e := newEnv(t)
		requireCode(t, codePRURLInvalid, e.app.runMachineReviewStart(t.Context(), &machineReviewOptions{url: "buff-bear"}))
		assert.Empty(t, e.gh.PRViewCalls())
		assert.Empty(t, e.claude.StartCalls())
	})
	t.Run("a --model with other characters is usage, and starts nothing", func(t *testing.T) {
		e := newEnv(t)
		requireUsageError(t, e.app.runMachineReviewStart(t.Context(), &machineReviewOptions{url: githubPR, model: "big model"}))
		assert.Empty(t, e.claude.StartCalls())
	})
	t.Run("a --focus that starts with - is usage", func(t *testing.T) {
		e := newEnv(t)
		requireUsageError(t, e.app.runMachineReviewStart(t.Context(), &machineReviewOptions{url: githubPR, focus: "-x"}))
		assert.Empty(t, e.claude.StartCalls())
	})
}

func TestApp_newMachineReviewStartCmd(t *testing.T) {
	t.Run("passes the URL and every flag to the review", func(t *testing.T) {
		e := newURLStartEnv(t)
		throughCommand(e)
		old := callerRecord()
		old.PR.Number = 7 // the stub cache resolves every host to the same repo
		require.NoError(t, store.New(e.app.paths.Reviews).SaveRun("review-old", &old))
		code := runReviewCmd(t, e, "start", "--profile", "security", "--auto", "go:haiku", "--model", "opus",
			"--focus", "the token handling", "--base", "release", "--again", forgejoPR)
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.False(t, machineReviewOut(t, e).Already)
		args := e.claudeArgs(t)
		at := slices.Index(args, "--model")
		require.GreaterOrEqual(t, at, 0, args)
		assert.Equal(t, "opus", args[at+1])
		assert.Contains(t, args[len(args)-1], "the token handling")
		rec := e.record(t)
		assert.Equal(t, 7, rec.PR.Number)
		assert.Equal(t, "release", rec.PR.Base)
		assert.Equal(t, []string{"security", "go"}, []string{rec.Profiles[0].Name, rec.Profiles[1].Name})
		assert.True(t, rec.Profiles[1].Auto)
		assert.Equal(t, "haiku", rec.Profiles[1].Model)
	})
	afterDash := map[string][]string{
		"only a flag after --": {"start", "--", "--model", "x"},
		"the URL after --":     {"start", "--", githubPR},
		"a flag after the URL": {"start", githubPR, "--", "--model"},
	}
	for name, args := range afterDash {
		t.Run(name+" is usage, and starts nothing", func(t *testing.T) {
			e := newURLStartEnv(t)
			throughCommand(e)
			assert.Equal(t, exitUsage, runReviewCmd(t, e, args...))
			assert.Equal(t, string(codeUsage), errorCodeOf(t, e.stderr))
			assert.Empty(t, e.claude.StartCalls())
		})
	}
}

func TestApp_newMachineReviewWaitCmd(t *testing.T) {
	t.Run("--timeout defaults to 60m", func(t *testing.T) {
		app, _, _ := newTestApp()
		assertFlag(t, app.newMachineReviewWaitCmd(), "timeout", "1h0m0s")
	})
	waitEnv := func(t *testing.T) *reviewStartEnv {
		t.Helper()
		e := newReviewStartEnv(t)
		throughCommand(e)
		lt := stubLifetime()
		lt.ListFunc = func(context.Context) (lifetime.Listing, error) {
			return lifetime.Listing{Workspaces: []lifetime.Entry{{
				Workspace: workspace.Workspace{ID: "review-mine"},
				Session:   &lifetime.Session{State: lifetime.StateWorking},
			}}}, nil
		}
		e.app.newStores = func(paths config.Paths, _ config.Config) stores {
			return stores{cache: e.cache, workspaces: e.store, lifetime: lt, loopData: loop.NewDataStore(paths.State)}
		}
		e.store.FindFunc = func(arg string) (workspace.Workspace, error) { return workspace.Workspace{ID: arg}, nil }
		e.store.ListFunc = func() ([]workspace.Workspace, error) {
			return []workspace.Workspace{{ID: "fix-login-d8efb24f"}}, nil
		}
		writeReviewRecord(t, e, "review-mine", "fix-login-d8efb24f")
		return e
	}
	// run runs ws machine review wait args, and gives up well before the
	// default --timeout would.
	run := func(t *testing.T, e *reviewStartEnv, args ...string) int {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		return e.app.execute(ctx, e.app.newRootCmd(), append([]string{"machine", "review", "wait"}, args...))
	}
	t.Run("--timeout bounds the wait", func(t *testing.T) {
		e := waitEnv(t)
		assert.Equal(t, exitFailed, run(t, e, "--timeout", "10ms", "review-mine"))
		assert.Equal(t, string(codeReviewTimeout), errorCodeOf(t, e.stderr))
	})
	t.Run("an argument after -- is usage", func(t *testing.T) {
		e := waitEnv(t)
		assert.Equal(t, exitUsage, run(t, e, "--", "review-mine"))
		assert.Equal(t, string(codeUsage), errorCodeOf(t, e.stderr))
	})
}

func TestApp_runMachineReviewWait(t *testing.T) {
	childEnv := func(t *testing.T) (*reviewStartEnv, *lifetimeManagerMock) {
		t.Helper()
		e := newReviewStartEnv(t)
		lt := stubLifetime()
		e.app.lifetime = lt
		e.store.FindFunc = func(arg string) (workspace.Workspace, error) { return workspace.Workspace{ID: arg}, nil }
		e.store.ListFunc = func() ([]workspace.Workspace, error) {
			return []workspace.Workspace{{ID: "fix-login-d8efb24f"}, {ID: "child-d8efb24f", Parent: "fix-login-d8efb24f"}}, nil
		}
		return e, lt
	}
	t.Run("a child's review can be waited for", func(t *testing.T) {
		e, _ := childEnv(t)
		writeReviewRecord(t, e, "review-child", "child-d8efb24f")
		require.NoError(t, e.app.runMachineReviewWait(t.Context(), "review-child", time.Minute))
		assert.Contains(t, e.stdout.String(), testCommit)
	})
	t.Run("the timeout names ws machine review wait", func(t *testing.T) {
		e, lt := childEnv(t)
		lt.ListFunc = func(context.Context) (lifetime.Listing, error) {
			return lifetime.Listing{Workspaces: []lifetime.Entry{{
				Workspace: workspace.Workspace{ID: "review-mine"},
				Session:   &lifetime.Session{State: lifetime.StateWorking},
			}}}, nil
		}
		writeReviewRecord(t, e, "review-mine", "fix-login-d8efb24f")
		err := e.app.runMachineReviewWait(t.Context(), "review-mine", 10*time.Millisecond)
		requireCode(t, codeReviewTimeout, err)
		assert.Contains(t, err.Error(), "run ws machine review wait again")
	})
	t.Run("outside a workspace is outside_workspace", func(t *testing.T) {
		e := newReviewStartEnv(t)
		e.store.ContainingFunc = func(string) (workspace.Workspace, error) {
			return workspace.Workspace{}, workspace.ErrNotFound
		}
		requireCode(t, codeOutsideWorkspace, e.app.runMachineReviewWait(t.Context(), "review-mine", time.Minute))
	})
	t.Run("a review of a sibling is not_descendant", func(t *testing.T) {
		e := newReviewStartEnv(t)
		e.store.FindFunc = func(arg string) (workspace.Workspace, error) { return workspace.Workspace{ID: arg}, nil }
		e.store.ListFunc = func() ([]workspace.Workspace, error) {
			return []workspace.Workspace{{ID: "fix-login-d8efb24f"}, {ID: "other-d8efb24f"}}, nil
		}
		writeReviewRecord(t, e, "review-other", "other-d8efb24f")
		requireCode(t, codeNotDescendant, e.app.runMachineReviewWait(t.Context(), "review-other", time.Minute))
	})
	t.Run("an unknown review is review_not_found", func(t *testing.T) {
		e := newReviewStartEnv(t)
		requireCode(t, codeReviewNotFound, e.app.runMachineReviewWait(t.Context(), "review-nope", time.Minute))
	})
	t.Run("--timeout must be positive", func(t *testing.T) {
		e := newReviewStartEnv(t)
		e.store.FindFunc = func(arg string) (workspace.Workspace, error) { return workspace.Workspace{ID: arg}, nil }
		e.store.ListFunc = func() ([]workspace.Workspace, error) { return []workspace.Workspace{{ID: "fix-login-d8efb24f"}}, nil }
		writeReviewRecord(t, e, "review-mine", "fix-login-d8efb24f")
		requireUsageError(t, e.app.runMachineReviewWait(t.Context(), "review-mine", 0))
	})
}
