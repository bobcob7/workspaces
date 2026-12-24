// Package history collects what earlier reviews of a pull request found and
// what was decided, and prints it for a reviewer (ADR 0099).
package history

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/bobcob7/workspaces/internal/repo"
	"github.com/bobcob7/workspaces/internal/review"
	"github.com/bobcob7/workspaces/internal/review/collect"
	"github.com/bobcob7/workspaces/internal/review/store"
)

const (
	// maxRounds is how many commits are read, the newest first.
	maxRounds = 50
	// shortSHA is how many characters of a commit a ref starts with.
	shortSHA = 7
	// maxPriority is the highest priority a finding can have.
	maxPriority = 10
)

// Query names the review that asks.
type Query struct {
	Repo repo.ID
	PR   int
	Run  string // left out of the history
}

// Round is one commit of the pull request that was reviewed.
type Round struct {
	Commit    string
	StartedAt time.Time
}

// Entry is one finding of an earlier review.
type Entry struct {
	Ref        string // <sha7>/<profile>:<id> or <sha7>/<profile>.<n>:<id>
	Commit     string
	Profile    string
	N          int    // the submission's number
	ID         string // the finding's own id
	Superseded bool
	Priority   int
	Category   string
	Body       string
	Anchors    []collect.Anchor
	Decision   *store.Decision
	// Link is what the submission recorded about the earlier finding this one
	// relates to, or nil.
	Link *store.PriorMeta
}

// History is what earlier reviews of a pull request found.
type History struct {
	Rounds []Round // oldest first
	// Entries are the findings of every profile's submissions that were read,
	// so any of their refs resolves. A submission that the same run replaced
	// is read only when it has a decision, so the undecided findings that a
	// resubmission dropped are left out.
	Entries []Entry
	Skipped int // stored reviews that couldn't be read
	// Causes say why, with the path, each made safe to print on one line.
	Causes []string
	// replaced are the findings left out of Entries, kept so that a ref to one
	// still resolves.
	replaced []Entry
	short    map[string]string
}

// round is a commit while it is loaded. others is set when a run other than
// the asking one reviewed it.
type round struct {
	Round
	short  string
	others bool
}

// Load reads the history of q's pull request from st. A stored review that
// can't be read is counted in Skipped, not an error.
func Load(ctx context.Context, st *store.Store, q *Query) (*History, error) {
	rounds, err := findRounds(ctx, st, q)
	if err != nil {
		return nil, err
	}
	h := &History{Rounds: []Round{}, Entries: []Entry{}, short: map[string]string{}}
	for _, r := range rounds {
		before := len(h.Entries) + h.Skipped
		if err := h.loadRound(ctx, st, q, r); err != nil {
			return nil, err
		}
		if r.others || len(h.Entries)+h.Skipped > before {
			h.Rounds = append(h.Rounds, r.Round)
			h.short[r.Commit] = r.short
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("reading the history: %w", err)
	}
	return h, nil
}

// findRounds lists the commits of q's pull request by first start time,
// oldest first, keeping the newest maxRounds.
func findRounds(ctx context.Context, st *store.Store, q *Query) ([]round, error) {
	runs, err := st.RepoRuns(ctx, q.Repo)
	if err != nil {
		return nil, err
	}
	byCommit := map[string]*round{}
	for _, run := range runs {
		rec := run.Record
		if rec.PR == nil || rec.PR.Number != q.PR || !strings.EqualFold(rec.Repo, q.Repo.String()) {
			continue
		}
		r := byCommit[rec.Ref]
		if r == nil {
			r = &round{Commit: rec.Ref, StartedAt: rec.StartedAt}
			byCommit[rec.Ref] = r
		}
		if rec.StartedAt.Before(r.StartedAt) {
			r.StartedAt = rec.StartedAt
		}
		r.others = r.others || run.ID != q.Run
	}
	rounds := make([]round, 0, len(byCommit))
	for _, r := range byCommit {
		r.short = shortest(r.Commit, byCommit)
		rounds = append(rounds, *r)
	}
	slices.SortFunc(rounds, func(a, b round) int {
		return cmp.Or(a.StartedAt.Compare(b.StartedAt), strings.Compare(a.Commit, b.Commit))
	})
	return rounds[max(0, len(rounds)-maxRounds):], nil
}

// shortest is the shortest prefix of commit, of at least shortSHA characters,
// that no other commit of the pull request starts with.
func shortest(commit string, all map[string]*round) string {
	n := shortSHA
	for other := range all {
		if other == commit {
			continue
		}
		for n < len(commit) && strings.HasPrefix(other, commit[:n]) {
			n++
		}
	}
	return commit[:n]
}

// loadRound adds the findings stored for r. Metadata or decisions that don't
// parse count all of the commit's reviews as skipped.
func (h *History) loadRound(ctx context.Context, st *store.Store, q *Query, r round) error {
	snap, err := st.Snapshot(ctx, q.Repo, r.Commit)
	if err == nil {
		h.addSnapshot(q, r, snap)
		return nil
	}
	if ctx.Err() != nil {
		return err
	}
	files, listErr := st.Files(ctx, q.Repo, r.Commit)
	if listErr != nil {
		return listErr
	}
	if len(files) > 0 {
		h.skip(len(files), err)
	}
	return nil
}

// submission is one stored review that the history reads.
type submission struct {
	file      store.File
	n         int
	decisions store.Decisions
	prefix    string // what comes before a finding's id in decisions
	links     []store.PriorMeta
	// replaced is set for an undecided submission that the same run replaced.
	replaced bool
}

// decided reports whether any finding of s has a decision.
func (s *submission) decided() bool {
	for key := range s.decisions {
		if strings.HasPrefix(key, s.prefix) {
			return true
		}
	}
	return false
}

func (h *History) addSnapshot(q *Query, r round, snap *store.Snapshot) {
	for _, s := range choose(q, snap) {
		doc, err := readListed(s.file, s.n)
		if err != nil {
			if !s.replaced {
				h.skip(1, err)
			}
			continue
		}
		h.addDocument(r, &s, doc)
	}
}

// maxCause is how much of a reason a stored review was skipped is kept.
const maxCause = 500

// skip counts n stored reviews left out because of cause.
func (h *History) skip(n int, cause error) {
	h.Skipped += n
	h.Causes = append(h.Causes, oneLine(cause.Error(), maxCause))
}

type submissionKey struct {
	profile string
	n       int
}

// choose picks the submissions of a commit to read. Those to show are, for each
// run and profile, the one with the highest number, and any other that has a
// decision; the rest are marked replaced, as is a superseded submission without
// metadata or a decision. The asking run's own are left out.
func choose(q *Query, snap *store.Snapshot) []submission {
	runs := map[submissionKey]string{}
	links := map[submissionKey][]store.PriorMeta{}
	for _, m := range snap.Meta {
		runs[submissionKey{m.Profile, m.N}] = m.Run
		links[submissionKey{m.Profile, m.N}] = m.Priors
	}
	next := map[string]int{}
	for _, f := range snap.Files {
		next[f.Profile] = max(next[f.Profile], f.Ordinal+1)
	}
	all := make([]submission, 0, len(snap.Files))
	highest := map[[2]string]int{}
	for _, f := range snap.Files {
		s := submission{file: f, n: f.Ordinal, decisions: snap.Superseded, prefix: f.Profile + "." + strconv.Itoa(f.Ordinal) + ":"}
		if f.Current() {
			s.n, s.decisions, s.prefix = next[f.Profile], snap.Decisions, f.Profile+":"
		}
		s.links = links[submissionKey{f.Profile, s.n}]
		run, known := runs[submissionKey{f.Profile, s.n}]
		if known && q.Run != "" && run == q.Run {
			continue
		}
		if known {
			key := [2]string{run, f.Profile}
			highest[key] = max(highest[key], s.n)
		}
		all = append(all, s)
	}
	for i := range all {
		s := &all[i]
		run, known := runs[submissionKey{s.file.Profile, s.n}]
		latest := s.file.Current() || (known && highest[[2]string{run, s.file.Profile}] == s.n)
		s.replaced = !latest && !s.decided()
	}
	return all
}

// readListed reads f, number n of its profile, as a snapshot listed it. The
// snapshot's lock is gone by now: a resubmission since has moved a current file
// to its number, and may not have written the next one yet, so it is read
// where it went.
func readListed(f store.File, n int) (*review.Document, error) {
	doc, err := ReadReview(f.Path)
	if !f.Current() {
		return doc, err
	}
	// Looked for after the read: while it's absent, what was read is f.
	moved := filepath.Join(filepath.Dir(f.Path), f.Profile+"."+strconv.Itoa(n)+".json")
	if _, statErr := os.Lstat(moved); statErr != nil {
		return doc, err
	}
	return ReadReview(moved)
}

// ReadReview parses the stored review or draft at path, refusing what isn't a
// regular file of at most store.MaxReviewSize before reading it.
func ReadReview(path string) (*review.Document, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > store.MaxReviewSize {
		return nil, fmt.Errorf("%s isn't a file of at most %d bytes", path, store.MaxReviewSize)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, store.MaxReviewSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > store.MaxReviewSize {
		return nil, fmt.Errorf("%s grew past %d bytes", path, store.MaxReviewSize)
	}
	doc, err := review.Parse(data)
	if err != nil {
		return nil, fmt.Errorf("parsing %s: %w", path, err)
	}
	return doc, nil
}

// addDocument adds the findings of doc, the submission s of round r, each with
// the decision on it. A finding without an id is left out: no ref can name it.
func (h *History) addDocument(r round, s *submission, doc *review.Document) {
	name := s.file.Profile
	if !s.file.Current() {
		name += "." + strconv.Itoa(s.n)
	}
	for _, c := range doc.Comments {
		if !c.ID.OK || c.ID.Value == "" {
			continue
		}
		// A stored id is safe already; this keeps one that isn't on its line.
		id := oneLine(c.ID.Value, maxName)
		e := Entry{
			Ref: r.short + "/" + name + ":" + id, Commit: r.Commit, Profile: s.file.Profile, N: s.n, ID: id,
			Superseded: !s.file.Current(), Priority: min(max(c.Priority.Value, 0), maxPriority),
			Category: c.Category.Value, Body: c.Body.Value, Anchors: collect.ConvertAnchors(c.Anchors),
		}
		if d, ok := s.decisions[s.prefix+c.ID.Value]; ok {
			e.Decision = &d
		}
		if i := slices.IndexFunc(s.links, func(l store.PriorMeta) bool { return l.Finding == c.ID.Value }); i >= 0 {
			e.Link = &s.links[i]
		}
		if s.replaced {
			h.replaced = append(h.replaced, e)
			continue
		}
		h.Entries = append(h.Entries, e)
	}
}

// skipped reports whether e was decided "skip".
func (e *Entry) skipped() bool {
	return e.Decision != nil && e.Decision.Decision == store.DecisionSkip
}

// shownTo reports whether profile is shown e: its own finding, or a skipped
// one of another profile.
func (e *Entry) shownTo(profile string) bool {
	return e.Profile == profile || e.skipped()
}

// Relevant reports whether there is anything to show profile: a finding of its
// own, or a skipped one of another profile.
func (h *History) Relevant(profile string) bool {
	return slices.ContainsFunc(h.Entries, func(e Entry) bool { return e.shownTo(profile) })
}

// Resolve finds the entry ref names. A longer commit prefix works, too. A ref
// without a submission number that no current finding has, names the finding of
// that id in the profile's latest submission of the commit to have it: a
// resubmission since the ref was printed has moved it there.
func (h *History) Resolve(ref string) (*Entry, bool) {
	sha, rest, ok := strings.Cut(ref, "/")
	if !ok {
		return nil, false
	}
	var latest *Entry
	for _, entries := range [][]Entry{h.Entries, h.replaced} {
		for i := range entries {
			e := &entries[i]
			short, name, _ := strings.Cut(e.Ref, "/")
			if len(sha) < len(short) || !strings.HasPrefix(e.Commit, sha) {
				continue
			}
			if name == rest {
				return e, true
			}
			if e.Profile+":"+e.ID == rest && (latest == nil || e.N > latest.N) {
				latest = e
			}
		}
	}
	return latest, latest != nil
}

// maxChain is how many links InheritedSkip follows.
const maxChain = maxRounds

// InheritedSkip is the skip that the undecided e carries from a finding it
// repeated, directly or through other repeats, and the ref of that finding.
func (h *History) InheritedSkip(e *Entry) (skip *store.Decision, from string, ok bool) {
	seen := map[*Entry]bool{}
	for e.Decision == nil && e.Link != nil && e.Link.Reopens() && !seen[e] && len(seen) < maxChain {
		seen[e] = true
		link := e.Link
		if link.ReopensSkip() {
			return link.Decision, cmp.Or(link.InheritedFrom, link.Ref), true
		}
		next := h.linked(link)
		if link.Decision != nil || next == nil {
			break
		}
		if next.skipped() {
			return next.Decision, next.Ref, true
		}
		e = next
	}
	return nil, "", false
}

// linked is the entry that link was resolved to, or nil when it isn't in the
// history.
func (h *History) linked(link *store.PriorMeta) *Entry {
	for _, entries := range [][]Entry{h.Entries, h.replaced} {
		for i := range entries {
			e := &entries[i]
			if e.Commit == link.Commit && e.Profile == link.Profile && e.N == link.N && e.ID == link.ID {
				return e
			}
		}
	}
	return nil
}
