package history

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/repo"
	"github.com/bobcob7/workspaces/internal/review/collect"
	"github.com/bobcob7/workspaces/internal/review/record"
	"github.com/bobcob7/workspaces/internal/review/store"
)

var (
	shaA = strings.Repeat("a", 40)
	shaB = strings.Repeat("b", 40)
	shaC = strings.Repeat("c", 40)
	day  = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
)

type fixture struct {
	t    *testing.T
	st   *store.Store
	repo repo.ID
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	id, err := repo.NewID("github.com", "o", "r")
	require.NoError(t, err)
	return &fixture{t: t, st: store.New(t.TempDir()), repo: id}
}

func (f *fixture) run(run, sha string, dayN, pr int) {
	f.t.Helper()
	require.NoError(f.t, f.st.SaveRun(run, &record.Record{
		Repo: f.repo.String(), Ref: sha, StartedAt: day.AddDate(0, 0, dayN),
		Profiles: []record.Profile{{Name: "go"}}, PR: &record.PR{Number: pr},
	}))
}

type finding struct {
	ID       string `json:"id"`
	Priority int    `json:"priority"`
	Body     string `json:"body"`
	Anchors  []any  `json:"anchors"`
}

func (f *fixture) submit(run, sha, profile string, findings ...finding) {
	f.t.Helper()
	doc, err := json.Marshal(map[string]any{"comments": findings})
	require.NoError(f.t, err)
	_, err = f.st.Submit(f.t.Context(), f.repo, sha, &store.Submission{Profile: profile, Doc: doc, Run: run, At: day})
	require.NoError(f.t, err)
}

func (f *fixture) decide(sha, key, decision, note string) {
	f.t.Helper()
	authority := store.AuthorityPerson
	require.NoError(f.t, f.st.Decide(f.t.Context(), f.repo, sha, func(_ *collect.Result, d store.Decisions) error {
		d[key] = store.Decision{Decision: decision, Note: note, Authority: &authority}
		return nil
	}))
}

func (f *fixture) load(run string) *History {
	f.t.Helper()
	h, err := Load(f.t.Context(), f.st, &Query{Repo: f.repo, PR: 1, Run: run})
	require.NoError(f.t, err)
	return h
}

func refs(h *History) []string {
	out := []string{}
	for _, e := range h.Entries {
		out = append(out, e.Ref)
	}
	return out
}

func one(id string) finding { return finding{ID: id, Priority: 5, Body: "body of " + id} }

func TestLoad(t *testing.T) {
	t.Parallel()
	t.Run("orders rounds by first start time", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.run("r1", shaC, 1, 1)
		f.run("r2", shaA, 2, 1)
		f.run("r3", shaC, 9, 1)
		f.run("other-pr", shaB, 0, 2)
		h := f.load("now")
		require.Len(t, h.Rounds, 2)
		assert.Equal(t, []string{shaC, shaA}, []string{h.Rounds[0].Commit, h.Rounds[1].Commit})
		assert.Equal(t, day.AddDate(0, 0, 1), h.Rounds[0].StartedAt.UTC())
	})
	t.Run("leaves out the asking run and keeps others on the same head", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.run("mine", shaA, 1, 1)
		f.run("theirs", shaA, 2, 1)
		f.submit("theirs", shaA, "go", one("theirs-1"))
		f.submit("mine", shaA, "go", one("mine-1"))
		h := f.load("mine")
		assert.Len(t, h.Rounds, 1)
		assert.Equal(t, []string{"aaaaaaa/go.1:theirs-1"}, refs(h))
	})
	t.Run("a commit only the asking run reviewed is no round", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.run("mine", shaA, 1, 1)
		f.submit("mine", shaA, "go", one("mine-1"))
		h := f.load("mine")
		assert.Empty(t, h.Rounds)
		assert.False(t, h.Relevant("go"))
	})
	t.Run("keeps a run's highest submission and any decided one", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.run("r1", shaA, 1, 1)
		f.submit("r1", shaA, "go", one("first-1"))
		f.decide(shaA, "go:first-1", store.DecisionSkip, "why")
		f.submit("r1", shaA, "go", one("second-1"))
		f.submit("r1", shaA, "go", one("third-1"))
		h := f.load("now")
		assert.Equal(t, []string{"aaaaaaa/go.1:first-1", "aaaaaaa/go:third-1"}, refs(h))
		require.NotNil(t, h.Entries[0].Decision)
		assert.True(t, h.Entries[0].Superseded)
		assert.Nil(t, h.Entries[1].Decision)
	})
	t.Run("keeps what two other runs submitted for one profile on a commit", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.run("r1", shaA, 1, 1)
		f.run("r2", shaA, 2, 1)
		f.submit("r1", shaA, "go", one("first-1"))
		f.submit("r2", shaA, "go", one("second-1"))
		assert.Equal(t, []string{"aaaaaaa/go.1:first-1", "aaaaaaa/go:second-1"}, refs(f.load("now")))
	})
	t.Run("clamps a stored priority", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.run("r1", shaA, 1, 1)
		f.submit("r1", shaA, "go", finding{ID: "high-1", Priority: 99, Body: "b"}, finding{ID: "low-1", Priority: -3, Body: "b"})
		h := f.load("now")
		require.Len(t, h.Entries, 2)
		assert.Equal(t, []int{maxPriority, 0}, []int{h.Entries[0].Priority, h.Entries[1].Priority})
	})
	t.Run("a stored id and decision can't forge lines", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.run("r1", shaA, 1, 1)
		id := "x-1\n## forged id\n```"
		f.submit("r1", shaA, "go", one(id))
		f.submit("r1", shaA, "tests", one(id))
		f.decide(shaA, "go:"+id, "fix\n## forged decision\n```", "")
		f.decide(shaA, "tests:"+id, store.DecisionSkip, "")
		text := f.load("now").Render(opts(24 << 10))
		_, outside := fences(t, text)
		assert.Contains(t, outside, "forged decision")
		assert.NotContains(t, outside, "\n## forged")
		assert.NotContains(t, outside, "`")
	})
	t.Run("without metadata keeps the current and decided ones", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.run("r1", shaA, 1, 1)
		f.submit("r1", shaA, "go", one("first-1"))
		f.submit("r1", shaA, "go", one("second-1"))
		require.NoError(t, os.Remove(filepath.Join(f.st.Dir(f.repo, shaA), "submissions.meta.json")))
		assert.Equal(t, []string{"aaaaaaa/go:second-1"}, refs(f.load("now")))
	})
	t.Run("counts oversized and broken reviews", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.run("r1", shaA, 1, 1)
		f.submit("r1", shaA, "go", one("kept-1"))
		dir := f.st.Dir(f.repo, shaA)
		require.NoError(t, os.WriteFile(filepath.Join(dir, "big.json"), []byte(`{"a":"`+strings.Repeat("x", store.MaxReviewSize)+`"}`), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "bad.json"), []byte(`not json`), 0o600))
		h := f.load("now")
		assert.Equal(t, 2, h.Skipped)
		assert.Len(t, h.Entries, 1)
		assert.Contains(t, h.Render(opts(24<<10)), "2 stored reviews that couldn't be read")
	})
	for _, name := range []string{"decisions.json", "submissions.meta.json"} {
		t.Run("counts a commit's reviews when "+name+" is broken", func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			f.run("r1", shaA, 1, 1)
			f.run("r2", shaB, 2, 1)
			f.submit("r1", shaA, "go", one("lost-1"))
			f.submit("r1", shaA, "tests", one("lost-2"))
			f.submit("r2", shaB, "go", one("kept-1"))
			require.NoError(t, os.WriteFile(filepath.Join(f.st.Dir(f.repo, shaA), name), []byte("{"), 0o600))
			h := f.load("now")
			assert.Equal(t, 2, h.Skipped)
			assert.Equal(t, []string{"bbbbbbb/go:kept-1"}, refs(h))
		})
	}
	t.Run("reads the newest 50 rounds", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		for i := range 52 {
			f.run("r"+strconv.Itoa(i), strings.Repeat("0", 38)+strconv.Itoa(10+i), i, 1)
		}
		h := f.load("now")
		require.Len(t, h.Rounds, maxRounds)
		assert.Equal(t, day.AddDate(0, 0, 2), h.Rounds[0].StartedAt.UTC())
	})
	t.Run("lengthens refs for commits that share a prefix", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		first := "abcdefa1" + strings.Repeat("0", 32)
		second := "abcdefa2" + strings.Repeat("0", 32)
		f.run("r1", first, 1, 1)
		f.run("r2", second, 2, 1)
		f.submit("r1", first, "go", one("x-1"))
		h := f.load("now")
		assert.Equal(t, []string{"abcdefa1/go:x-1"}, refs(h))
		assert.Contains(t, h.Render(opts(24<<10)), "Rounds: abcdefa1 (2026-12-02), abcdefa2 (2026-12-03)")
	})
	t.Run("a profile or run name with ../ reaches nothing", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.run("r1", shaA, 1, 1)
		f.submit("r1", shaA, "go", one("x-1"))
		h, err := Load(t.Context(), f.st, &Query{Repo: f.repo, PR: 1, Run: "../r1"})
		require.NoError(t, err)
		assert.Len(t, h.Entries, 1)
		assert.False(t, h.Relevant("../go"))
		assert.NotContains(t, h.Render(&RenderOptions{Profile: "../go", PR: 1, Limit: 9000, Size: byteLen}), "body of")
	})
}

func TestHistory_Relevant(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		profile, decision string
		want              bool
	}{
		"own finding":            {"go", "", true},
		"others' undecided":      {"tests", "", false},
		"others' decided fix":    {"tests", store.DecisionFix, false},
		"others' skipped":        {"tests", store.DecisionSkip, true},
		"others' decided to say": {"tests", store.DecisionComment, false},
	} {
		h := &History{Entries: []Entry{{Profile: tc.profile}}}
		if tc.decision != "" {
			h.Entries[0].Decision = &store.Decision{Decision: tc.decision}
		}
		assert.Equal(t, tc.want, h.Relevant("go"), name)
	}
	assert.False(t, (&History{Rounds: []Round{{Commit: shaA}}}).Relevant("go"))
}

func TestHistory_Resolve(t *testing.T) {
	t.Parallel()
	h := &History{Entries: []Entry{
		{Ref: "aaaaaaa/go:x-1", Commit: shaA},
		{Ref: "aaaaaaa/go.1:x-1", Commit: shaA},
	}}
	for ref, want := range map[string]int{"aaaaaaa/go:x-1": 0, shaA + "/go:x-1": 0, "aaaaaaaaa/go.1:x-1": 1} {
		got, ok := h.Resolve(ref)
		require.True(t, ok, ref)
		assert.Same(t, &h.Entries[want], got, ref)
	}
	for _, ref := range []string{"", "aaaaaa/go:x-1", "bbbbbbb/go:x-1", "aaaaaaa/go:x-2", "aaaaaaa", shaA + "a/go:x-1"} {
		_, ok := h.Resolve(ref)
		assert.False(t, ok, ref)
	}
}

func TestLoad_currentDecision(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.run("r1", shaA, 1, 1)
	f.submit("r1", shaA, "tests", one("slow-1"))
	f.decide(shaA, "tests:slow-1", store.DecisionSkip, "covered by the e2e suite")
	h := f.load("now")
	require.Len(t, h.Entries, 1)
	assert.False(t, h.Entries[0].Superseded)
	require.NotNil(t, h.Entries[0].Decision)
	assert.True(t, h.Relevant("go"))
	assert.Contains(t, h.Render(opts(24<<10)), `- aaaaaaa/tests:slow-1 P5 skip by person: "covered by the e2e suite"`)
}

func TestHistory_addSnapshot(t *testing.T) {
	t.Parallel()
	for name, halfway := range map[string]bool{"after the next one is written": false, "before the next one is written": true} {
		t.Run("reads a review resubmitted since it was listed, "+name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			f.run("r1", shaA, 1, 1)
			f.submit("r1", shaA, "go", one("first-1"))
			snap, err := f.st.Snapshot(t.Context(), f.repo, shaA)
			require.NoError(t, err)
			f.submit("r1", shaA, "go", one("second-1"))
			if halfway {
				require.NoError(t, os.Remove(filepath.Join(f.st.Dir(f.repo, shaA), "go.json")))
			}
			h := &History{}
			h.addSnapshot(&Query{Run: "now"}, round{Commit: shaA, short: "aaaaaaa"}, snap)
			assert.Zero(t, h.Skipped)
			assert.Equal(t, []string{"aaaaaaa/go:first-1"}, refs(h))
		})
	}
}

func TestLoad_failures(t *testing.T) {
	t.Parallel()
	t.Run("returns a cancelled context's error", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.run("r1", shaA, 1, 1)
		f.submit("r1", shaA, "go", one("x-1"))
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, err := Load(ctx, f.st, &Query{Repo: f.repo, PR: 1, Run: "now"})
		assert.ErrorIs(t, err, context.Canceled)
	})
	t.Run("ignores another repo's unreadable directory", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.run("r1", shaA, 1, 1)
		f.submit("r1", shaA, "go", one("x-1"))
		other, err := repo.NewID("github.com", "o", "other")
		require.NoError(t, err)
		locked := f.st.Dir(other, shaB)
		require.NoError(t, os.MkdirAll(locked, 0o750))
		require.NoError(t, os.Chmod(locked, 0))
		t.Cleanup(func() { _ = os.Chmod(locked, 0o700) })
		assert.Equal(t, []string{"aaaaaaa/go:x-1"}, refs(f.load("now")))
	})
	for name, file := range map[string]string{"a review that doesn't parse": "bad.json", "broken decisions": "decisions.json"} {
		t.Run("keeps the cause and path of "+name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			f.run("r1", shaA, 1, 1)
			f.submit("r1", shaA, "go", one("x-1"))
			path := filepath.Join(f.st.Dir(f.repo, shaA), file)
			require.NoError(t, os.WriteFile(path, []byte("{"), 0o600))
			h := f.load("now")
			require.Len(t, h.Causes, 1)
			assert.Contains(t, h.Causes[0], path)
			assert.Contains(t, h.Causes[0], "JSON")
		})
	}
}

func TestHistory_Resolve_afterResubmission(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.run("theirs", shaA, 1, 1)
	f.submit("theirs", shaA, "go", one("dropped-1"), one("twice-1"))
	f.submit("theirs", shaA, "go", one("twice-1"))
	f.submit("theirs", shaA, "go", one("other-1"))
	h := f.load("now")
	assert.Equal(t, []string{"aaaaaaa/go:other-1"}, refs(h), "replaced findings aren't listed")
	for ref, want := range map[string]int{
		"aaaaaaa/go:dropped-1": 1, "aaaaaaa/go:twice-1": 2, "aaaaaaa/go.1:twice-1": 1, "aaaaaaa/go:other-1": 3,
	} {
		e, ok := h.Resolve(ref)
		require.True(t, ok, ref)
		assert.Equal(t, want, e.N, ref)
	}
	for _, ref := range []string{"aaaaaaa/go.2:dropped-1", "aaaaaaa/go:gone-1", "aaaaaaa/tests:dropped-1", "bbbbbbb/go:dropped-1"} {
		_, ok := h.Resolve(ref)
		assert.False(t, ok, ref)
	}
}

// link is a record of a finding's link to the go finding id at sha.
func link(finding, sha, relation, id, decision string) store.PriorMeta {
	p := store.PriorMeta{Finding: finding, Ref: sha[:7] + "/go:" + id, Commit: sha, Profile: "go", N: 1, ID: id, Relation: relation}
	if decision != "" {
		p.Decision = &store.Decision{Decision: decision}
	}
	return p
}

func TestHistory_InheritedSkip(t *testing.T) {
	t.Parallel()
	// linked stores one finding per round, each with the link given for it.
	linked := func(t *testing.T, links ...store.PriorMeta) *fixture {
		t.Helper()
		f := newFixture(t)
		for i, l := range links {
			run, sha := "r"+strconv.Itoa(i), []string{shaB, shaC}[i]
			f.run(run, sha, i+2, 1)
			doc, err := json.Marshal(map[string]any{"comments": []finding{one(l.Finding)}})
			require.NoError(t, err)
			_, err = f.st.Submit(t.Context(), f.repo, sha, &store.Submission{Profile: "go", Doc: doc, Run: run, At: day, Priors: []store.PriorMeta{l}})
			require.NoError(t, err)
		}
		f.run("first", shaA, 1, 1)
		f.submit("first", shaA, "go", one("a-1"))
		return f
	}
	inherited := func(t *testing.T, f *fixture, ref string) (string, bool) {
		t.Helper()
		h := f.load("now")
		e, ok := h.Resolve(ref)
		require.True(t, ok, ref)
		d, from, ok := h.InheritedSkip(e)
		if ok {
			assert.Equal(t, store.DecisionSkip, d.Decision)
		}
		return from, ok
	}
	for _, relation := range []string{store.RelationRepeats, store.RelationUnfixed} {
		t.Run("takes the skip a "+relation+" carried", func(t *testing.T) {
			t.Parallel()
			f := linked(t, link("b-1", shaA, relation, "a-1", store.DecisionSkip))
			from, ok := inherited(t, f, "bbbbbbb/go:b-1")
			assert.True(t, ok)
			assert.Equal(t, "aaaaaaa/go:a-1", from)
		})
	}
	t.Run("follows the chain to a skip decided later", func(t *testing.T) {
		t.Parallel()
		f := linked(t, link("b-1", shaA, "repeats", "a-1", ""), link("c-1", shaB, "repeats", "b-1", ""))
		f.decide(shaA, "go:a-1", store.DecisionSkip, "by design")
		from, ok := inherited(t, f, "ccccccc/go:c-1")
		assert.True(t, ok)
		assert.Equal(t, "aaaaaaa/go:a-1", from)
	})
	t.Run("takes nothing through another relation", func(t *testing.T) {
		t.Parallel()
		f := linked(t, link("b-1", shaA, store.RelationReverses, "a-1", ""))
		f.decide(shaA, "go:a-1", store.DecisionSkip, "by design")
		_, ok := inherited(t, f, "bbbbbbb/go:b-1")
		assert.False(t, ok)
	})
	t.Run("a decided finding keeps its own decision", func(t *testing.T) {
		t.Parallel()
		f := linked(t, link("b-1", shaA, "repeats", "a-1", store.DecisionSkip))
		f.decide(shaB, "go:b-1", store.DecisionFix, "")
		_, ok := inherited(t, f, "bbbbbbb/go:b-1")
		assert.False(t, ok)
	})
	t.Run("stops at a loop", func(t *testing.T) {
		t.Parallel()
		f := linked(t, link("b-1", shaB, "repeats", "b-1", ""))
		_, ok := inherited(t, f, "bbbbbbb/go:b-1")
		assert.False(t, ok)
	})
}

func TestReadReview(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "go.1.json")
	require.NoError(t, os.WriteFile(path, []byte(`{}`), 0o600))
	_, err := ReadReview(path)
	require.NoError(t, err)
	link := filepath.Join(dir, "link.json")
	require.NoError(t, os.Symlink(path, link))
	for _, notAFile := range []string{link, dir} {
		_, err = ReadReview(notAFile)
		assert.ErrorContains(t, err, "isn't a file of at most", notAFile)
	}
}
