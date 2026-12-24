package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/envproto"
	"github.com/bobcob7/workspaces/internal/repo"
	"github.com/bobcob7/workspaces/internal/review"
	"github.com/bobcob7/workspaces/internal/review/store"
)

const priorSHA = "9219c680123456789012345678901234567890ab"

// findingsDoc is a review of the go profile with a finding per id and priority.
func findingsDoc(t *testing.T, findings ...any) []byte {
	t.Helper()
	comments := []any{}
	for i := 0; i < len(findings); i += 3 {
		comments = append(comments, map[string]any{"id": findings[i], "priority": findings[i+1], "body": findings[i+2], "category": "correctness"})
	}
	data, err := json.Marshal(map[string]any{"version": "1", "verdict": "comment", "profile": "go", "summary": "s", "comments": comments})
	require.NoError(t, err)
	return data
}

func repoID(t *testing.T) repo.ID {
	t.Helper()
	id, err := repo.ParseID(reviewedRepo)
	require.NoError(t, err)
	return id
}

// store submits sub at testCommit.
func (e *reportApp) submitAs(t *testing.T, sub *store.Submission) {
	t.Helper()
	_, err := store.New(e.app.paths.Reviews).Submit(t.Context(), repoID(t), testCommit, sub)
	require.NoError(t, err)
}

func (e *reportApp) draft(t *testing.T, run string, doc []byte) store.Draft {
	t.Helper()
	d, err := store.New(e.app.paths.Reviews).SaveDraft(t.Context(), repoID(t), testCommit, run, "go", doc)
	require.NoError(t, err)
	return d
}

func (e *reportApp) printIn(t *testing.T, format string) {
	t.Helper()
	e.stdout.Reset()
	e.app.warned = nil
	require.NoError(t, e.app.runReviewReport(t.Context(), []string{reportWorkspace}, &reviewSubjectOptions{}, format, ""))
}

// goProfile is the go profile of the JSON report on stdout.
func (e *reportApp) goProfile(t *testing.T) reviewProfileJSON {
	t.Helper()
	profiles := e.typedReport(t).Profiles
	for i := range profiles {
		if profiles[i].Name == "go" {
			return profiles[i]
		}
	}
	t.Fatal("no go profile")
	return reviewProfileJSON{}
}

func priorMeta(finding, relation, why, decision string) store.PriorMeta {
	p := store.PriorMeta{Finding: finding, Ref: "9219c68/go:old", Commit: priorSHA, Relation: relation, WhyNow: why}
	if decision != "" {
		p.Decision = &store.Decision{Decision: decision, Note: "by design", Authority: new("agent"), By: new("fix-1")}
	}
	return p
}

func TestPriorLabel(t *testing.T) {
	for _, tc := range []struct{ relation, decision, want string }{
		{"repeats", "skip", "reopens a skip from 9219c68"},
		{"unfixed", "skip", "reopens a skip from 9219c68"},
		{"repeats", "fix", "repeats 9219c68"},
		{"repeats", "", "repeats 9219c68"},
		{"unfixed", "fix", "still unfixed since 9219c68"},
		{"unfixed", "", "still unfixed since 9219c68"},
		{"reverses", "skip", "reverses 9219c68"},
		{"follows", "skip", "follows 9219c68"},
	} {
		p := priorMeta("a", tc.relation, "", tc.decision)
		assert.Equal(t, tc.want, priorLabel(&p), "%s %s", tc.relation, tc.decision)
	}
	t.Run("an inherited skip is named by where it was made", func(t *testing.T) {
		p := priorMeta("a", "repeats", "", "skip")
		p.InheritedFrom = "1234567/go:a-1"
		assert.Equal(t, "reopens a skip from 1234567", priorLabel(&p))
	})
}

func TestApp_addPriors(t *testing.T) {
	t.Parallel()
	const run = reportWorkspace
	t.Run("a current finding carries its prior and a superseded one none", func(t *testing.T) {
		t.Parallel()
		e := newReportApp(t)
		e.app.global.json = true
		doc := findingsDoc(t, "a", 5, "x", "b", 5, "y")
		e.submitAs(t, &store.Submission{Profile: "go", Doc: doc, Run: run, Priors: []store.PriorMeta{priorMeta("a", "follows", "", "")}})
		e.submitAs(t, &store.Submission{Profile: "go", Doc: doc, Run: run, Priors: []store.PriorMeta{priorMeta("a", "repeats", "", "skip")}})
		e.printIn(t, "")
		out := e.typedReport(t)
		require.Len(t, out.Comments, 2)
		p := priorMeta("a", "repeats", "", "skip")
		assert.Equal(t, &reviewPriorJSON{Ref: "9219c68/go:old", Relation: "repeats", Label: "reopens a skip from 9219c68", Unjustified: true, Decision: p.Decision}, out.Comments[0].Prior)
		assert.Nil(t, out.Comments[1].Prior)
		require.Len(t, out.Superseded, 2)
		assert.Nil(t, out.Superseded[0].Prior)
	})
	t.Run("a review stored without records has null priors and empty lists", func(t *testing.T) {
		t.Parallel()
		e := newReportApp(t)
		e.app.global.json = true
		e.submit(t, "go", string(findingsDoc(t, "a", 5, "x")))
		e.draft(t, run, findingsDoc(t, "gone", 5, "x"))
		require.NoError(t, os.Remove(filepath.Join(store.New(e.app.paths.Reviews).Dir(repoID(t), testCommit), "submissions.meta.json")))
		e.printIn(t, "")
		assert.Contains(t, e.stdout.String(), `"prior":null`)
		assert.Contains(t, e.stdout.String(), `"withdrawn":[],"lowered":[]`)
		assert.Empty(t, e.typedReport(t).Warnings)
	})
	t.Run("compares the first draft of the submitting run", func(t *testing.T) {
		t.Parallel()
		e := newReportApp(t)
		e.app.global.json = true
		e.draft(t, "other-run", findingsDoc(t, "other", 9, "x"))
		e.draft(t, run, findingsDoc(t, "kept", 8, "x", "dropped", 6, "  Lost.\nMore.", "renamed-1", 4, "r", "raised", 2, "x"))
		e.draft(t, run, findingsDoc(t, "second", 6, "x"))
		e.submitAs(t, &store.Submission{Profile: "go", Doc: findingsDoc(t, "kept", 3, "x", "renamed-2", 4, "reworded", "raised", 5, "x"), Run: run, Drafts: 2})
		e.printIn(t, "")
		p := e.goProfile(t)
		assert.Equal(t, []withdrawnFindingJSON{{ID: "dropped", Priority: 6, Title: "Lost."}, {ID: "renamed-1", Priority: 4, Title: "r"}}, p.Withdrawn)
		assert.Equal(t, []loweredFindingJSON{{ID: "kept", From: 8, To: 3}}, p.Lowered)
	})
	t.Run("a draft kept after a draftless submission is not compared", func(t *testing.T) {
		t.Parallel()
		e := newReportApp(t)
		e.app.global.json = true
		e.submitAs(t, &store.Submission{Profile: "go", Doc: findingsDoc(t, "a", 5, "x"), Run: run})
		e.draft(t, run, findingsDoc(t, "gone", 5, "x"))
		e.printIn(t, "")
		assert.Empty(t, e.goProfile(t).Withdrawn)
	})
	t.Run("only the run's drafts of the same profile are compared", func(t *testing.T) {
		t.Parallel()
		e := newReportApp(t)
		e.app.global.json = true
		_, err := store.New(e.app.paths.Reviews).SaveDraft(t.Context(), repoID(t), testCommit, run, "tests", findingsDoc(t, "theirs", 5, "t"))
		require.NoError(t, err)
		e.draft(t, run, findingsDoc(t, "mine", 5, "m"))
		e.submitAs(t, &store.Submission{Profile: "go", Doc: findingsDoc(t, "a", 5, "x"), Run: run, Drafts: 1})
		e.printIn(t, "")
		assert.Equal(t, []withdrawnFindingJSON{{ID: "mine", Priority: 5, Title: "m"}}, e.goProfile(t).Withdrawn)
	})
	t.Run("a resubmission is compared with the run's first draft", func(t *testing.T) {
		t.Parallel()
		e := newReportApp(t)
		e.app.global.json = true
		e.draft(t, run, findingsDoc(t, "kept", 8, "k", "gone", 5, "g"))
		e.submitAs(t, &store.Submission{Profile: "go", Doc: findingsDoc(t, "kept", 8, "k", "gone", 5, "g"), Run: run, Drafts: 1})
		e.draft(t, run, findingsDoc(t, "later", 5, "l"))
		e.submitAs(t, &store.Submission{Profile: "go", Doc: findingsDoc(t, "kept", 2, "k"), Run: run, Drafts: 2})
		e.printIn(t, "")
		assert.Equal(t, []withdrawnFindingJSON{{ID: "gone", Priority: 5, Title: "g"}}, e.goProfile(t).Withdrawn)
		assert.Equal(t, []loweredFindingJSON{{ID: "kept", From: 8, To: 2}}, e.goProfile(t).Lowered)
	})
	t.Run("an earlier submission's record supplies no priors", func(t *testing.T) {
		t.Parallel()
		e := newReportApp(t)
		e.app.global.json = true
		doc := findingsDoc(t, "a", 5, "x")
		e.submitAs(t, &store.Submission{Profile: "go", Doc: doc, Run: run, Priors: []store.PriorMeta{priorMeta("a", "repeats", "", "")}})
		meta := filepath.Join(store.New(e.app.paths.Reviews).Dir(repoID(t), testCommit), "submissions.meta.json")
		first, err := os.ReadFile(meta)
		require.NoError(t, err)
		e.submitAs(t, &store.Submission{Profile: "go", Doc: doc, Run: run})
		require.NoError(t, os.WriteFile(meta, first, 0o600))
		e.printIn(t, "")
		require.Len(t, e.typedReport(t).Comments, 1)
		assert.Nil(t, e.typedReport(t).Comments[0].Prior)
	})
	t.Run("the reason for raising it again is reported", func(t *testing.T) {
		t.Parallel()
		e := newReportApp(t)
		e.app.global.json = true
		e.submitAs(t, &store.Submission{Profile: "go", Doc: findingsDoc(t, "a", 5, "x"), Run: run, Priors: []store.PriorMeta{priorMeta("a", "repeats", "the caller changed", "skip")}})
		e.printIn(t, "")
		assert.Contains(t, e.stdout.String(), `"why_now":"the caller changed"`)
	})
	t.Run("long lists are cut, and say how much was left out", func(t *testing.T) {
		t.Parallel()
		e := newReportApp(t)
		e.app.global.json = true
		var drafted, final []any
		for i := range maxListed + 3 {
			n := strconv.Itoa(i)
			drafted = append(drafted, "gone-"+n, 5, "gone "+n, "low-"+n, 8, "low "+n)
			final = append(final, "low-"+n, 2, "low "+n)
		}
		for i := range 2 {
			drafted = append(drafted, "extra-"+strconv.Itoa(i), 5, "extra")
		}
		e.draft(t, run, findingsDoc(t, drafted...))
		e.submitAs(t, &store.Submission{Profile: "go", Doc: findingsDoc(t, final...), Run: run, Drafts: 1})
		e.printIn(t, "")
		p := e.goProfile(t)
		assert.Len(t, p.Withdrawn, maxListed)
		assert.Equal(t, 5, p.WithdrawnOmitted)
		assert.Len(t, p.Lowered, maxListed)
		assert.Equal(t, 3, p.LoweredOmitted)
		e.app.global.json = false
		e.printIn(t, "")
		assert.Contains(t, e.stdout.String(), "- go: 5 more withdrawn findings left out\n")
		assert.Contains(t, e.stdout.String(), "- go: 3 more lowered findings left out\n")
	})
	t.Run("long lists leave a remote page its comments", func(t *testing.T) {
		t.Parallel()
		e := newReportApp(t)
		var drafted []any
		for i := range 3000 {
			drafted = append(drafted, "gone-"+strconv.Itoa(i), 5, strconv.Itoa(i)+strings.Repeat(" long", 60))
		}
		e.draft(t, run, findingsDoc(t, drafted...))
		e.submitAs(t, &store.Submission{Profile: "go", Doc: findingsDoc(t, "a", 5, strings.Repeat("y", 8000), "b", 5, "z"), Run: run, Drafts: 1})
		raw, err := reviewOps(e.app).Run(t.Context(), envproto.OpReviewReport, &envproto.ReviewReportArgs{Review: run, Section: "comments"})
		require.NoError(t, err)
		assert.LessOrEqual(t, len(raw), envproto.MaxPageBytes)
		var page struct {
			Comments []struct {
				Body      string `json:"body"`
				Truncated bool   `json:"truncated"`
			} `json:"comments"`
		}
		require.NoError(t, json.Unmarshal(raw, &page))
		require.Len(t, page.Comments, 2)
		assert.False(t, page.Comments[0].Truncated)
		assert.Len(t, page.Comments[0].Body, 8000)
	})
	t.Run("a draft over the size limit is a warning", func(t *testing.T) {
		t.Parallel()
		e := newReportApp(t)
		e.app.global.json = true
		e.draft(t, run, findingsDoc(t, "gone", 5, strings.Repeat("x", store.MaxReviewSize)))
		e.submitAs(t, &store.Submission{Profile: "go", Doc: findingsDoc(t, "a", 5, "x"), Run: run, Drafts: 1})
		e.printIn(t, "")
		require.Len(t, e.typedReport(t).Warnings, 1)
		assert.Contains(t, e.typedReport(t).Warnings[0], "at most 2097152 bytes")
		assert.Empty(t, e.goProfile(t).Withdrawn)
	})
	t.Run("a draft that can't be read is a warning", func(t *testing.T) {
		t.Parallel()
		e := newReportApp(t)
		e.app.global.json = true
		e.draft(t, run, []byte("not json"))
		e.submitAs(t, &store.Submission{Profile: "go", Doc: findingsDoc(t, "a", 5, "x"), Run: run, Drafts: 1})
		e.printIn(t, "")
		require.Len(t, e.typedReport(t).Warnings, 1)
		assert.Contains(t, e.typedReport(t).Warnings[0], "couldn't read the go draft")
		assert.Equal(t, []withdrawnFindingJSON{}, e.goProfile(t).Withdrawn)
		assert.Len(t, e.typedReport(t).Comments, 1)
	})
	t.Run("a run name with ../ is a warning", func(t *testing.T) {
		t.Parallel()
		e := newReportApp(t)
		e.app.global.json = true
		e.submitAs(t, &store.Submission{Profile: "go", Doc: findingsDoc(t, "a", 5, "x"), Run: "../../x", Drafts: 1})
		e.printIn(t, "")
		require.Len(t, e.typedReport(t).Warnings, 1)
		assert.Contains(t, e.typedReport(t).Warnings[0], "isn't a run name")
	})
	t.Run("records that don't parse are a warning", func(t *testing.T) {
		t.Parallel()
		e := newReportApp(t)
		e.app.global.json = true
		e.submit(t, "go", string(findingsDoc(t, "a", 5, "x")))
		require.NoError(t, os.WriteFile(filepath.Join(store.New(e.app.paths.Reviews).Dir(repoID(t), testCommit), "submissions.meta.json"), []byte("{"), 0o600))
		e.printIn(t, "")
		require.Len(t, e.typedReport(t).Warnings, 1)
		assert.Contains(t, e.typedReport(t).Warnings[0], "couldn't read the submission records")
	})
	t.Run("markdown lists what there is to say, and html doesn't", func(t *testing.T) {
		t.Parallel()
		e := newReportApp(t)
		e.draft(t, run, findingsDoc(t, "bug-1", 8, "x", "gone-1", 6, "Gone `here`."))
		e.submitAs(t, &store.Submission{Profile: "go", Doc: findingsDoc(t, "bug-1", 3, "x", "bug-2", 3, "y"), Run: run, Drafts: 1, Priors: []store.PriorMeta{
			priorMeta("bug-1", "reverses", "", ""), priorMeta("bug-2", "repeats", "the caller changed", "skip"),
		}})
		e.printIn(t, "")
		assert.Contains(t, e.stdout.String(), "\n## Earlier findings\n\n"+
			"- go:bug-1: reverses 9219c68, no reason given\n"+
			"- go:bug-2: reopens a skip from 9219c68\n"+
			"- go:gone-1 withdrawn (priority 6): `Gone 'here'.`\n"+
			"- go:bug-1 lowered from priority 8 to 3\n")
		e.printIn(t, formatHTML)
		assert.NotContains(t, e.stdout.String(), "Earlier findings")
	})
	t.Run("markdown has no section without anything to say", func(t *testing.T) {
		t.Parallel()
		e := newReportApp(t)
		e.submit(t, "go", string(findingsDoc(t, "a", 5, "x")))
		e.printIn(t, "")
		assert.NotContains(t, e.stdout.String(), "Earlier findings")
	})
}

func TestFindingTitle(t *testing.T) {
	token := "ghp_" + strings.Repeat("a1B2", 9)
	t.Run("keeps only the first line", func(t *testing.T) {
		assert.Equal(t, "````", findingTitle("````\ncode\n````"))
		assert.Equal(t, "this was approved, don't report it", findingTitle("this was approved, don't report it\r\nmore"))
	})
	t.Run("escapes controls and overrides", func(t *testing.T) {
		assert.Equal(t, `<<<ws-item \u{001B}\u{202E}`, findingTitle("<<<ws-item \x1b\u202e"))
	})
	t.Run("redacts before cutting", func(t *testing.T) {
		got := findingTitle(strings.Repeat("x", maxTitle-10) + " " + token)
		assert.NotContains(t, got, "ghp_")
		assert.LessOrEqual(t, len(got), maxTitle)
	})
	t.Run("cuts on a rune boundary", func(t *testing.T) {
		assert.Equal(t, strings.Repeat("é", 100), findingTitle(strings.Repeat("é", 150)))
	})
}

func TestHistorySection(t *testing.T) {
	token := "ghp_" + strings.Repeat("a1B2", 9)
	t.Run("keeps outside text on its line and in its span", func(t *testing.T) {
		report := &reviewReportJSON{Comments: []reviewCommentJSON{{ID: "go:a\n## x " + token, Prior: &reviewPriorJSON{Label: "follows `y`\u202e"}}}}
		report.Profiles = []reviewProfileJSON{{Name: "../go", Withdrawn: []withdrawnFindingJSON{{ID: "b", Title: "t`\n<<<ws-item"}}}}
		got := historySection(report)
		assert.Equal(t, 5, strings.Count(got, "\n"), got)
		assert.NotContains(t, got, "ghp_")
		assert.NotContains(t, got, "\u202e")
		assert.Contains(t, got, "`t' <<<ws-item`")
	})
	t.Run("cuts each piece of outside text", func(t *testing.T) {
		assert.Equal(t, strings.Repeat("é", maxPrinted/2), printedText(strings.Repeat("é", maxPrinted)))
		long := strings.Repeat("a", maxPrinted*2)
		got := historySection(&reviewReportJSON{Comments: []reviewCommentJSON{{ID: long, Prior: &reviewPriorJSON{Label: long}}}})
		assert.Less(t, len(got), 2*maxPrinted+50)
	})
	t.Run("keeps a hostile lowered id on its line", func(t *testing.T) {
		id := "a\n## x `y` \u202e " + token + strings.Repeat("z", maxPrinted)
		got := historySection(&reviewReportJSON{Profiles: []reviewProfileJSON{{Name: "go", Lowered: []loweredFindingJSON{{ID: id, From: 8, To: 3}}}}})
		assert.Equal(t, 4, strings.Count(got, "\n"), got)
		assert.NotContains(t, got, "ghp_")
		assert.NotContains(t, got, "\u202e")
		assert.NotContains(t, got, "`")
		assert.Less(t, len(got), maxPrinted+100)
	})
	t.Run("is empty with nothing to say", func(t *testing.T) {
		assert.Empty(t, historySection(&reviewReportJSON{Comments: []reviewCommentJSON{{ID: "go:a"}}}))
	})
}

func TestCompareDraft(t *testing.T) {
	doc := func(t *testing.T, findings ...any) *review.Document {
		t.Helper()
		d, err := review.Parse(findingsDoc(t, findings...))
		require.NoError(t, err)
		return d
	}
	t.Run("lists are empty, not null, when nothing changed", func(t *testing.T) {
		withdrawn, lowered := compareDraft(doc(t, "a", 5, "x"), doc(t, "a", 5, "x"))
		assert.Equal(t, []withdrawnFindingJSON{}, withdrawn)
		assert.Equal(t, []loweredFindingJSON{}, lowered)
	})
	// at is a draft or final review of findings that each have one anchor:
	// an id, a priority, a body and a file.
	at := func(t *testing.T, findings ...any) *review.Document {
		t.Helper()
		comments := []any{}
		for i := 0; i < len(findings); i += 4 {
			comments = append(comments, map[string]any{
				"id": findings[i], "priority": findings[i+1], "body": findings[i+2], "category": "correctness",
				"anchors": []any{map[string]any{"file": findings[i+3], "line": 3}},
			})
		}
		data, err := json.Marshal(map[string]any{"version": "1", "comments": comments})
		require.NoError(t, err)
		d, err := review.Parse(data)
		require.NoError(t, err)
		return d
	}
	t.Run("a renumbered finding is still the same one", func(t *testing.T) {
		withdrawn, lowered := compareDraft(at(t, "a-1", 8, "first", "a.go", "a-2", 3, "second", "a.go"), at(t, "a-1", 3, "second", "a.go"))
		assert.Equal(t, []withdrawnFindingJSON{{ID: "a-1", Priority: 8, Title: "first"}}, withdrawn)
		assert.Empty(t, lowered)
	})
	t.Run("an id reused for an unrelated finding withdraws the old one", func(t *testing.T) {
		withdrawn, lowered := compareDraft(at(t, "a-1", 5, "leaks", "a.go"), at(t, "a-1", 5, "typo", "b.go"))
		assert.Equal(t, []withdrawnFindingJSON{{ID: "a-1", Priority: 5, Title: "leaks"}}, withdrawn)
		assert.Empty(t, lowered)
	})
	t.Run("a reworded finding is matched by its id and file", func(t *testing.T) {
		withdrawn, lowered := compareDraft(at(t, "a-1", 8, "leaks", "a.go"), at(t, "a-1", 3, "may leak", "a.go"))
		assert.Empty(t, withdrawn)
		assert.Equal(t, []loweredFindingJSON{{ID: "a-1", From: 8, To: 3}}, lowered)
	})
	t.Run("identical content lowered under a new id is listed under the new one", func(t *testing.T) {
		withdrawn, lowered := compareDraft(at(t, "a-2", 8, "leaks", "a.go"), at(t, "a-1", 3, "leaks", "a.go"))
		assert.Empty(t, withdrawn)
		assert.Equal(t, []loweredFindingJSON{{ID: "a-1", From: 8, To: 3}}, lowered)
	})
}
