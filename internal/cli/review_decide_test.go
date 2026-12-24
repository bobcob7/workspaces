package cli

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/config"
	"github.com/bobcob7/workspaces/internal/repo"
	"github.com/bobcob7/workspaces/internal/review/collect"
	"github.com/bobcob7/workspaces/internal/review/store"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// decisions decodes ws review decide's or acted's JSON on stdout, then
// clears stdout.
func (e *reportApp) decisions(t *testing.T) reviewDecisionsJSON {
	t.Helper()
	var out reviewDecisionsJSON
	require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &out))
	e.stdout.Reset()
	return out
}

// stored reads the decisions stored at testCommit.
func (e *reportApp) stored(t *testing.T) store.Decisions {
	t.Helper()
	id, err := repo.ParseID(reviewedRepo)
	require.NoError(t, err)
	_, decisions, err := store.New(e.app.paths.Reviews).Report(t.Context(), id, testCommit)
	require.NoError(t, err)
	return decisions
}

func (e *reportApp) decide(t *testing.T, opts decideOptions, args ...string) error {
	t.Helper()
	return e.app.runReviewDecide(t.Context(), append([]string{reportWorkspace}, args...), &reviewSubjectOptions{}, &opts)
}

func (e *reportApp) acted(t *testing.T, opts actedOptions, args ...string) error {
	t.Helper()
	return e.app.runReviewActed(t.Context(), append([]string{reportWorkspace}, args...), &reviewSubjectOptions{}, &opts)
}

// newDecideApp is a report app with a security and a go submission, each
// with finding dropped-context-1.
func newDecideApp(t *testing.T) *reportApp {
	t.Helper()
	e := newReportApp(t)
	e.submit(t, "security", reviewDoc("security"))
	e.submit(t, "go", reviewDoc("go"))
	e.app.global.json = true
	return e
}

func TestApp_newReviewDecideCmd(t *testing.T) {
	app, _, _ := newTestApp()
	args := func(t *testing.T, repoFlag, ref string, positional ...string) error {
		t.Helper()
		cmd := app.newReviewDecideCmd()
		require.NoError(t, cmd.Flags().Set("repo", repoFlag))
		require.NoError(t, cmd.Flags().Set("ref", ref))
		return cmd.Args(cmd, positional)
	}
	t.Run("takes a workspace and findings", func(t *testing.T) {
		require.NoError(t, args(t, "", "", "x", "security:a", "go:b"))
	})
	t.Run("takes --repo and --ref and findings", func(t *testing.T) {
		require.NoError(t, args(t, reviewedRepo, testCommit, "security:a"))
	})
	t.Run("refuses no finding, or a short ref", func(t *testing.T) {
		requireUsageError(t, args(t, "", "", "x"))
		requireUsageError(t, args(t, "", ""))
		requireUsageError(t, args(t, reviewedRepo, testCommit))
		requireUsageError(t, args(t, reviewedRepo, "3f2a9c1", "security:a"))
		requireUsageError(t, args(t, reviewedRepo, "", "security:a"))
	})
}

func TestApp_newReviewActedCmd(t *testing.T) {
	app, _, _ := newTestApp()
	cmd := app.newReviewActedCmd()
	require.NoError(t, cmd.Args(cmd, []string{"x", "security:a"}))
	requireUsageError(t, cmd.Args(cmd, []string{"x"}))
}

func TestReviewFindingArgs(t *testing.T) {
	app, _, _ := newTestApp()
	cmd := app.newReviewDecideCmd()
	subject := &reviewSubjectOptions{repo: reviewedRepo, ref: testCommit}
	require.NoError(t, reviewFindingArgs(subject)(cmd, []string{"security:a"}))
	requireUsageError(t, reviewFindingArgs(subject)(cmd, nil))
	requireUsageError(t, reviewFindingArgs(&reviewSubjectOptions{})(cmd, []string{"x"}))
}

func TestDecideOptions_check(t *testing.T) {
	t.Run("takes exactly one decision", func(t *testing.T) {
		for _, opts := range []decideOptions{{comment: true}, {fix: true}, {skip: true}, {clear: true}} {
			require.NoError(t, opts.check())
		}
		requireUsageError(t, (&decideOptions{}).check())
		requireUsageError(t, (&decideOptions{fix: true, skip: true}).check())
	})
	t.Run("--suggestion only with --fix, from 0", func(t *testing.T) {
		require.NoError(t, (&decideOptions{fix: true, hasSuggestion: true, suggestion: 1}).check())
		requireUsageError(t, (&decideOptions{comment: true, hasSuggestion: true}).check())
		requireUsageError(t, (&decideOptions{fix: true, hasSuggestion: true, suggestion: -1}).check())
	})
	t.Run("--note not with --clear", func(t *testing.T) {
		require.NoError(t, (&decideOptions{skip: true, hasNote: true, note: "n"}).check())
		requireUsageError(t, (&decideOptions{clear: true, hasNote: true}).check())
	})
}

func TestDecideOptions_decision(t *testing.T) {
	assert.Equal(t, store.DecisionComment, (&decideOptions{comment: true}).decision())
	assert.Equal(t, store.DecisionFix, (&decideOptions{fix: true}).decision())
	assert.Equal(t, store.DecisionSkip, (&decideOptions{skip: true}).decision())
	assert.Empty(t, (&decideOptions{clear: true}).decision())
}

func TestActedOptions_check(t *testing.T) {
	require.NoError(t, (&actedOptions{commented: "https://x"}).check())
	require.NoError(t, (&actedOptions{fixSent: "fix-1"}).check())
	requireUsageError(t, (&actedOptions{}).check())
	requireUsageError(t, (&actedOptions{commented: "https://x", fixSent: "fix-1"}).check())
}

func TestApp_runReviewDecide(t *testing.T) {
	t.Run("stores the decision on each finding named", func(t *testing.T) {
		e := newDecideApp(t)
		opts := decideOptions{fix: true, hasSuggestion: true, note: "the cheap one", hasNote: true}
		require.NoError(t, e.decide(t, opts, "security:dropped-context-1", "go:dropped-context-1"))
		out := e.decisions(t)
		assert.Equal(t, reviewedRepo, out.Repo)
		assert.Equal(t, testCommit, out.Ref)
		assert.Equal(t, []string{}, out.Warnings)
		want := store.Decision{Decision: store.DecisionFix, Suggestion: new(0), Note: "the cheap one", At: testNow().UTC(), Authority: new("person")}
		assert.Equal(t, map[string]*store.Decision{"security:dropped-context-1": &want, "go:dropped-context-1": &want}, out.Decisions)
		assert.Equal(t, store.Decisions{"security:dropped-context-1": want, "go:dropped-context-1": want}, e.stored(t))
	})
	t.Run("a new decision replaces the old one, done included", func(t *testing.T) {
		e := newDecideApp(t)
		require.NoError(t, e.decide(t, decideOptions{comment: true}, "security:dropped-context-1"))
		require.NoError(t, e.acted(t, actedOptions{commented: "https://x"}, "security:dropped-context-1"))
		require.NoError(t, e.decide(t, decideOptions{skip: true}, "security:dropped-context-1"))
		got := e.stored(t)["security:dropped-context-1"]
		assert.Equal(t, store.DecisionSkip, got.Decision)
		assert.Nil(t, got.Done)
	})
	t.Run("--clear removes the decision", func(t *testing.T) {
		e := newDecideApp(t)
		require.NoError(t, e.decide(t, decideOptions{skip: true}, "security:dropped-context-1", "go:dropped-context-1"))
		e.stdout.Reset()
		require.NoError(t, e.decide(t, decideOptions{clear: true}, "security:dropped-context-1"))
		assert.Equal(t, map[string]*store.Decision{"security:dropped-context-1": nil}, e.decisions(t).Decisions)
		assert.Equal(t, []string{"go:dropped-context-1"}, keys(e.stored(t)))
	})
	t.Run("clearing an undecided finding is fine", func(t *testing.T) {
		e := newDecideApp(t)
		require.NoError(t, e.decide(t, decideOptions{clear: true}, "go:dropped-context-1"))
		assert.Empty(t, e.stored(t))
	})
	t.Run("finds the review by --repo and --ref", func(t *testing.T) {
		e := newDecideApp(t)
		subject := &reviewSubjectOptions{repo: reviewedRepo, ref: testCommit}
		require.NoError(t, e.app.runReviewDecide(t.Context(), []string{"go:dropped-context-1"}, subject, &decideOptions{comment: true}))
		assert.Equal(t, store.DecisionComment, e.stored(t)["go:dropped-context-1"].Decision)
	})
	t.Run("an unknown finding is finding_not_found, and nothing changes", func(t *testing.T) {
		e := newDecideApp(t)
		err := e.decide(t, decideOptions{skip: true}, "go:dropped-context-1", "go:nope", "nope:dropped-context-1")
		requireCode(t, codeFindingNotFound, err)
		ce := asCLIError(err)
		assert.Equal(t, map[string]any{"findings": []string{"go:nope", "nope:dropped-context-1"}}, ce.details)
		assert.Equal(t, exitNotFound, ce.exitCode())
		assert.Empty(t, e.stored(t))
		assert.Empty(t, e.stdout.String())
	})
	t.Run("a superseded finding is finding_not_found", func(t *testing.T) {
		e := newDecideApp(t)
		e.submit(t, "security", reviewDoc("security", `"dropped-context-1"`, `"dropped-context-2"`))
		err := e.decide(t, decideOptions{skip: true}, "#1:dropped-context-1")
		requireCode(t, codeFindingNotFound, err)
		assert.Contains(t, err.Error(), "superseded")
		requireCode(t, codeFindingNotFound, e.decide(t, decideOptions{skip: true}, "security:dropped-context-1"))
		require.NoError(t, e.decide(t, decideOptions{skip: true}, "security:dropped-context-2"))
	})
	t.Run("a review with no submissions has no findings", func(t *testing.T) {
		e := newReportApp(t)
		requireCode(t, codeFindingNotFound, e.decide(t, decideOptions{skip: true}, "go:dropped-context-1"))
	})
	t.Run("--suggestion past the finding's suggestions is usage", func(t *testing.T) {
		e := newDecideApp(t)
		requireUsageError(t, e.decide(t, decideOptions{fix: true, hasSuggestion: true, suggestion: 1}, "go:dropped-context-1"))
		assert.Empty(t, e.stored(t))
	})
	t.Run("an unknown workspace is review_not_found", func(t *testing.T) {
		e := newDecideApp(t)
		err := e.app.runReviewDecide(t.Context(), []string{"nope", "go:dropped-context-1"}, &reviewSubjectOptions{}, &decideOptions{skip: true})
		requireCode(t, codeReviewNotFound, err)
	})
	t.Run("a bad --repo is usage", func(t *testing.T) {
		e := newDecideApp(t)
		subject := &reviewSubjectOptions{repo: "not a repo", ref: testCommit}
		requireUsageError(t, e.app.runReviewDecide(t.Context(), []string{"go:dropped-context-1"}, subject, &decideOptions{skip: true}))
	})
	t.Run("prints each finding's decision without --json", func(t *testing.T) {
		e := newDecideApp(t)
		e.app.global.json = false
		require.NoError(t, e.decide(t, decideOptions{fix: true, hasSuggestion: true}, "security:dropped-context-1"))
		require.NoError(t, e.decide(t, decideOptions{clear: true}, "go:dropped-context-1"))
		assert.Equal(t, "security:dropped-context-1: fix with suggestion 0, by a person\ngo:dropped-context-1: undecided\n", e.stdout.String())
	})
}

func TestApp_runReviewActed(t *testing.T) {
	t.Run("--fix-sent fills done on findings decided fix", func(t *testing.T) {
		e := newDecideApp(t)
		require.NoError(t, e.decide(t, decideOptions{fix: true}, "security:dropped-context-1"))
		e.stdout.Reset()
		require.NoError(t, e.acted(t, actedOptions{fixSent: "fix-buff-bear-1"}, "security:dropped-context-1"))
		done := &store.Done{FixSent: "fix-buff-bear-1", At: testNow().UTC()}
		assert.Equal(t, done, e.decisions(t).Decisions["security:dropped-context-1"].Done)
		got := e.stored(t)["security:dropped-context-1"]
		assert.Equal(t, store.DecisionFix, got.Decision)
		assert.Equal(t, done, got.Done)
	})
	t.Run("--commented fills done on findings decided comment", func(t *testing.T) {
		e := newDecideApp(t)
		require.NoError(t, e.decide(t, decideOptions{comment: true}, "security:dropped-context-1", "go:dropped-context-1"))
		require.NoError(t, e.acted(t, actedOptions{commented: "https://x/pull/42#r1"}, "security:dropped-context-1", "go:dropped-context-1"))
		for _, d := range e.stored(t) {
			assert.Equal(t, &store.Done{Commented: "https://x/pull/42#r1", At: testNow().UTC()}, d.Done)
		}
	})
	t.Run("an undecided finding, or one decided otherwise, is usage, and nothing changes", func(t *testing.T) {
		e := newDecideApp(t)
		require.NoError(t, e.decide(t, decideOptions{skip: true}, "security:dropped-context-1"))
		requireUsageError(t, e.acted(t, actedOptions{fixSent: "f"}, "go:dropped-context-1"))
		requireUsageError(t, e.acted(t, actedOptions{commented: "u"}, "security:dropped-context-1"))
		assert.Nil(t, e.stored(t)["security:dropped-context-1"].Done)
	})
	t.Run("an unknown or superseded finding is finding_not_found", func(t *testing.T) {
		e := newDecideApp(t)
		requireCode(t, codeFindingNotFound, e.acted(t, actedOptions{fixSent: "f"}, "go:nope"))
		requireCode(t, codeFindingNotFound, e.acted(t, actedOptions{fixSent: "f"}, "#1:dropped-context-1"))
	})
	t.Run("prints what was done without --json", func(t *testing.T) {
		e := newDecideApp(t)
		e.app.global.json = false
		require.NoError(t, e.decide(t, decideOptions{fix: true}, "go:dropped-context-1"))
		e.stdout.Reset()
		require.NoError(t, e.acted(t, actedOptions{fixSent: "fix-1"}, "go:dropped-context-1"))
		assert.Equal(t, "go:dropped-context-1: fix, sent to fix-1, by a person\n", e.stdout.String())
	})
}

func TestCurrentFindings(t *testing.T) {
	result := &collect.Result{Comments: []collect.Comment{{ID: "go:a"}, {ID: "#1:b"}}}
	t.Run("finds current findings", func(t *testing.T) {
		got, err := currentFindings(result, []string{"go:a"})
		require.NoError(t, err)
		assert.Equal(t, "go:a", got["go:a"].ID)
		assert.NotContains(t, got, "#1:b")
	})
	t.Run("lists the unknown, then the superseded", func(t *testing.T) {
		_, err := currentFindings(result, []string{"#1:b", "go:z", "go:a"})
		requireCode(t, codeFindingNotFound, err)
		ce := asCLIError(err)
		assert.Equal(t, []string{"go:z", "#1:b"}, ce.details["findings"])
	})
}

func TestCheckPersonDecisions(t *testing.T) {
	agent := reviewCaller{agent: true, reason: "CLAUDECODE is set"}
	const finding = "go:a"
	for _, authority := range []string{"", "robot", "Agent", "Person"} {
		t.Run("refuses an agent a decision whose authority is \""+authority+"\"", func(t *testing.T) {
			decisions := store.Decisions{finding: {Decision: store.DecisionFix, Authority: new(authority)}}
			err := checkPersonDecisions(agent, []string{finding}, decisions)
			requireCode(t, codePersonOnly, err)
			assert.Equal(t, map[string]any{"findings": []string{finding}}, asCLIError(err).details)
		})
	}
	t.Run("allows an agent a decision an agent made", func(t *testing.T) {
		decisions := store.Decisions{finding: {Decision: store.DecisionFix, Authority: new(store.AuthorityAgent)}}
		require.NoError(t, checkPersonDecisions(agent, []string{finding}, decisions))
	})
	t.Run("never refuses a person", func(t *testing.T) {
		decisions := store.Decisions{finding: {Decision: store.DecisionFix, Authority: new("robot")}}
		require.NoError(t, checkPersonDecisions(reviewCaller{}, []string{finding}, decisions))
	})
}

func TestDescribeDecision(t *testing.T) {
	assert.Equal(t, "undecided", describeDecision(nil))
	assert.Equal(t, "skip, by unknown", describeDecision(&store.Decision{Decision: store.DecisionSkip}))
	assert.Equal(t, "skip, by a person", describeDecision(&store.Decision{Decision: store.DecisionSkip, Authority: new("person")}))
	assert.Equal(t, "skip, by agent a-1", describeDecision(&store.Decision{Decision: store.DecisionSkip, Authority: new("agent"), By: new("a-1")}))
	assert.Equal(t, "skip, by an agent", describeDecision(&store.Decision{Decision: store.DecisionSkip, Authority: new("agent")}))
	assert.Equal(t, "skip", describeDecision(&store.Decision{Decision: store.DecisionSkip, Authority: new("robot")}))
	assert.Equal(t, "comment, commented at https://x, by unknown", describeDecision(&store.Decision{Decision: store.DecisionComment, Done: &store.Done{Commented: "https://x"}}))
}

// asAgent makes e's App a Claude Code agent outside any workspace.
func (e *reportApp) asAgent() {
	e.app.environ = []string{"CLAUDECODE=1"}
}

func TestApp_runReviewDecide_authority(t *testing.T) {
	const security, golang = "security:dropped-context-1", "go:dropped-context-1"
	skipWithNote := decideOptions{skip: true, note: "by design", hasNote: true}
	t.Run("a person can skip without a note, and is recorded", func(t *testing.T) {
		e := newDecideApp(t)
		require.NoError(t, e.decide(t, decideOptions{skip: true}, security))
		assert.Contains(t, e.stdout.String(), `"authority":"person","by":null,"authority_reason":null`)
		got := e.stored(t)[security]
		assert.Equal(t, new("person"), got.Authority)
		assert.Nil(t, got.By)
		assert.Nil(t, got.AuthorityReason)
	})
	t.Run("an agent's skip needs a note that isn't blank", func(t *testing.T) {
		e := newDecideApp(t)
		e.asAgent()
		for _, opts := range []decideOptions{{skip: true}, {skip: true, note: " \n\t", hasNote: true}} {
			err := e.decide(t, opts, security)
			requireUsageError(t, err)
			require.EqualError(t, err, "an agent's --skip needs --note with the reason (this call counts as an agent's: CLAUDECODE is set)")
		}
		assert.Empty(t, e.stored(t))
		require.NoError(t, e.decide(t, skipWithNote, security))
	})
	t.Run("an agent with no workspace is recorded with its reason", func(t *testing.T) {
		e := newDecideApp(t)
		e.asAgent()
		require.NoError(t, e.decide(t, decideOptions{fix: true}, security))
		got := e.stored(t)[security]
		assert.Equal(t, new("agent"), got.Authority)
		assert.Nil(t, got.By)
		assert.Equal(t, new("CLAUDECODE is set"), got.AuthorityReason)
	})
	t.Run("an agent in a workspace is recorded by it", func(t *testing.T) {
		e := newDecideApp(t)
		e.app.environ = []string{"WS_AGENT_WORKSPACE=fix-login-d8efb24f"}
		e.app.global.json = false
		require.NoError(t, e.decide(t, decideOptions{comment: true}, security))
		got := e.stored(t)[security]
		assert.Equal(t, new("agent"), got.Authority)
		assert.Equal(t, new("fix-login-d8efb24f"), got.By)
		assert.Equal(t, new("WS_AGENT_WORKSPACE is set"), got.AuthorityReason)
		assert.Equal(t, security+": comment, by agent fix-login-d8efb24f\n", e.stdout.String())
	})
	t.Run("an agent can't replace or clear a person's decision, and nothing changes", func(t *testing.T) {
		for _, opts := range []decideOptions{{fix: true}, {comment: true}, skipWithNote, {clear: true}} {
			e := newDecideApp(t)
			require.NoError(t, e.decide(t, decideOptions{skip: true}, security))
			before := e.stored(t)
			e.stdout.Reset()
			e.asAgent()
			err := e.decide(t, opts, golang, security)
			requireCode(t, codePersonOnly, err)
			require.EqualError(t, err, "a person decided "+security+"; ask them to change it (this call counts as an agent's: CLAUDECODE is set)")
			assert.Equal(t, map[string]any{"findings": []string{security}}, asCLIError(err).details)
			assert.Equal(t, exitRefused, asCLIError(err).exitCode())
			assert.Equal(t, before, e.stored(t))
			assert.Empty(t, e.stdout.String())
		}
	})
	t.Run("lists a person's findings in the order named", func(t *testing.T) {
		e := newDecideApp(t)
		require.NoError(t, e.decide(t, decideOptions{skip: true}, security, golang))
		e.asAgent()
		err := e.decide(t, decideOptions{clear: true}, security, golang)
		requireCode(t, codePersonOnly, err)
		require.EqualError(t, err, "a person decided "+security+", "+golang+"; ask them to change it (this call counts as an agent's: CLAUDECODE is set)")
		assert.Equal(t, map[string]any{"findings": []string{security, golang}}, asCLIError(err).details)
	})
	t.Run("an agent can replace and clear an agent's decision", func(t *testing.T) {
		e := newDecideApp(t)
		e.asAgent()
		require.NoError(t, e.decide(t, decideOptions{fix: true}, security))
		require.NoError(t, e.decide(t, skipWithNote, security))
		assert.Equal(t, store.DecisionSkip, e.stored(t)[security].Decision)
		require.NoError(t, e.decide(t, decideOptions{clear: true}, security))
		assert.Empty(t, e.stored(t))
	})
	unknown := func(t *testing.T) *reportApp {
		t.Helper()
		e := newDecideApp(t)
		id, err := repo.ParseID(reviewedRepo)
		require.NoError(t, err)
		require.NoError(t, store.New(e.app.paths.Reviews).Decide(t.Context(), id, testCommit, func(_ *collect.Result, decisions store.Decisions) error {
			decisions[security] = store.Decision{Decision: store.DecisionSkip}
			decisions[golang] = store.Decision{Decision: store.DecisionFix}
			return nil
		}))
		e.asAgent()
		return e
	}
	t.Run("an agent can't replace or clear a decision of unknown authority", func(t *testing.T) {
		for _, opts := range []decideOptions{{fix: true}, {clear: true}} {
			e := unknown(t)
			before := e.stored(t)
			err := e.decide(t, opts, security)
			requireCode(t, codePersonOnly, err)
			require.EqualError(t, err, "the decision on "+security+" was made before ws recorded who decided, so it may be a person's; ask them to change it (this call counts as an agent's: CLAUDECODE is set)")
			assert.Equal(t, map[string]any{"findings": []string{security}}, asCLIError(err).details)
			assert.Equal(t, exitRefused, asCLIError(err).exitCode())
			assert.Equal(t, before, e.stored(t))
			assert.Empty(t, e.stdout.String())
		}
	})
	t.Run("lists a person's and unknown findings together, saying both reasons", func(t *testing.T) {
		e := unknown(t)
		e.app.environ = nil
		require.NoError(t, e.decide(t, decideOptions{fix: true}, golang))
		e.asAgent()
		before := e.stored(t)
		err := e.decide(t, decideOptions{clear: true}, security, golang)
		requireCode(t, codePersonOnly, err)
		require.EqualError(t, err, "a person decided "+golang+"; the decision on "+security+" was made before ws recorded who decided, so it may be a person's; ask them to change it (this call counts as an agent's: CLAUDECODE is set)")
		assert.Equal(t, map[string]any{"findings": []string{security, golang}}, asCLIError(err).details)
		assert.Equal(t, before, e.stored(t))
	})
	t.Run("names several unknown findings in the plural", func(t *testing.T) {
		e := unknown(t)
		err := e.decide(t, decideOptions{clear: true}, security, golang)
		require.EqualError(t, err, "the decisions on "+security+", "+golang+" were made before ws recorded who decided, so they may be a person's; ask them to change it (this call counts as an agent's: CLAUDECODE is set)")
	})
	t.Run("an agent can still act on a decision of unknown authority", func(t *testing.T) {
		e := unknown(t)
		require.NoError(t, e.acted(t, actedOptions{fixSent: "fix-1"}, golang))
		got := e.stored(t)[golang]
		assert.NotNil(t, got.Done)
		assert.Nil(t, got.Authority)
	})
	t.Run("a person can replace and clear a decision of unknown authority", func(t *testing.T) {
		e := unknown(t)
		e.app.environ = nil
		require.NoError(t, e.decide(t, decideOptions{fix: true}, security))
		require.NoError(t, e.decide(t, decideOptions{clear: true}, golang))
		assert.Equal(t, new("person"), e.stored(t)[security].Authority)
		assert.NotContains(t, e.stored(t), golang)
	})
	t.Run("a person replaces an agent's decision", func(t *testing.T) {
		e := newDecideApp(t)
		e.asAgent()
		require.NoError(t, e.decide(t, skipWithNote, security))
		e.app.environ = nil
		require.NoError(t, e.decide(t, decideOptions{fix: true}, security))
		got := e.stored(t)[security]
		assert.Equal(t, new("person"), got.Authority)
		assert.Nil(t, got.AuthorityReason)
	})
	t.Run("acted keeps who decided", func(t *testing.T) {
		e := newDecideApp(t)
		e.app.environ = []string{"WS_AGENT_WORKSPACE=fix-login-d8efb24f"}
		require.NoError(t, e.decide(t, decideOptions{fix: true}, security))
		e.app.environ = nil
		require.NoError(t, e.acted(t, actedOptions{fixSent: "fix-1"}, security))
		got := e.stored(t)[security]
		assert.NotNil(t, got.Done)
		assert.Equal(t, new("agent"), got.Authority)
		assert.Equal(t, new("fix-login-d8efb24f"), got.By)
		assert.Equal(t, new("WS_AGENT_WORKSPACE is set"), got.AuthorityReason)
	})
	t.Run("a workspace store error is returned, and nothing is decided", func(t *testing.T) {
		e := newDecideApp(t)
		boom := errors.New("store is down")
		e.store.ContainingFunc = func(string) (workspace.Workspace, error) { return workspace.Workspace{}, boom }
		require.ErrorIs(t, e.decide(t, decideOptions{fix: true}, security), boom)
		assert.Empty(t, e.stored(t))
	})
}

func TestDecideCaller(t *testing.T) {
	const refusal = "decide doesn't run in a review workspace: a reviewer reports findings, and the requester decides on them"
	inReview := func(t *testing.T) *reportApp {
		t.Helper()
		e := newDecideApp(t)
		e.app.getwd = func() (string, error) { return "/cfg/workspaces/" + reportWorkspace, nil }
		e.store.ContainingFunc = func(string) (workspace.Workspace, error) { return workspace.Workspace{ID: reportWorkspace}, nil }
		e.store.SessionFunc = func(string) (workspace.Session, error) { return workspace.Session{Kind: workspace.SessionClaude}, nil }
		return e
	}
	t.Run("refuses an agent in a review workspace, --clear included, saying why", func(t *testing.T) {
		e := inReview(t)
		for _, opts := range []decideOptions{{fix: true}, {clear: true}, {skip: true}} {
			err := e.decide(t, opts, "go:dropped-context-1")
			requireUsageError(t, err)
			require.EqualError(t, err, refusal+" (this call counts as an agent's: the working directory is in an agent's workspace)")
		}
		assert.Empty(t, e.stored(t))
	})
	t.Run("refuses a person in a review workspace", func(t *testing.T) {
		e := inReview(t)
		e.store.SessionFunc = func(string) (workspace.Session, error) { return workspace.Session{}, workspace.ErrNoSession }
		assert.EqualError(t, e.decide(t, decideOptions{fix: true}, "go:dropped-context-1"), refusal)
	})
	t.Run("an environment's operation is a person wherever it runs", func(t *testing.T) {
		e := inReview(t)
		e.app.environment = "linux-server"
		e.asAgent()
		got, err := e.app.decideCaller(&decideOptions{skip: true})
		require.NoError(t, err)
		assert.Equal(t, reviewCaller{}, got)
	})
}

func TestApp_newReviewDecideCmd_runsForAnAgentWithoutEnv(t *testing.T) {
	e := newDecideApp(t)
	paths := e.app.paths
	e.app.configs = &configLoaderMock{LoadFunc: func(string) (config.Paths, config.Config, error) { return paths, testConfig(), nil }}
	e.app.environ = []string{"CLAUDECODE=1"}
	cmd := e.app.newReviewDecideCmd()
	cmd.SetContext(t.Context())
	require.NoError(t, cmd.Flags().Set("fix", "true"))
	require.NoError(t, cmd.RunE(cmd, []string{reportWorkspace, "security:dropped-context-1"}))
	require.Contains(t, e.stored(t), "security:dropped-context-1")
	assert.Equal(t, store.AuthorityAgent, *e.stored(t)["security:dropped-context-1"].Authority)
}

func TestApp_refuseAgentEnv(t *testing.T) {
	const message = "an agent can't decide with --env; run ws review decide without it (this call counts as an agent's: CLAUDECODE is set)"
	t.Run("lets a person through", func(t *testing.T) {
		require.NoError(t, newMockedApp().app.refuseAgentEnv())
	})
	t.Run("returns an error from finding the caller", func(t *testing.T) {
		e := newMockedApp()
		boom := errors.New("store is down")
		e.store.ContainingFunc = func(string) (workspace.Workspace, error) { return workspace.Workspace{}, boom }
		require.ErrorIs(t, e.app.refuseAgentEnv(), boom)
	})
	t.Run("refuses an agent in a workspace before reviewEnv does", func(t *testing.T) {
		e := newMockedApp()
		insideWorkspace(e)
		e.app.environ = []string{"CLAUDECODE=1"}
		cmd := e.app.newReviewDecideCmd()
		cmd.SetContext(t.Context())
		require.NoError(t, cmd.Flags().Set("env", "linux-server"))
		require.NoError(t, cmd.Flags().Set("fix", "true"))
		err := cmd.RunE(cmd, []string{"review-r-42", "go:a"})
		requireUsageError(t, err)
		assert.EqualError(t, err, message)
	})
}

func keys(d store.Decisions) []string {
	out := []string{}
	for k := range d {
		out = append(out, k)
	}
	return out
}
