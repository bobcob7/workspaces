package cli

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/bobcob7/workspaces/internal/review"
	"github.com/bobcob7/workspaces/internal/review/bundle"
	"github.com/bobcob7/workspaces/internal/review/collect"
	"github.com/bobcob7/workspaces/internal/review/history"
	"github.com/bobcob7/workspaces/internal/review/store"
)

// maxTitle is how much of a withdrawn finding's first line is kept, and
// maxPrinted how much of each piece of outside text the text report prints.
// maxListed is how many withdrawn, and how many lowered, findings a profile
// lists, so that they can't crowd the findings out of a remote report page.
const (
	maxTitle   = 200
	maxPrinted = 200
	maxListed  = 50
)

// reviewPriorJSON is a finding's link to an earlier one (ADR 0099).
type reviewPriorJSON struct {
	Ref         string          `json:"ref"`
	Relation    string          `json:"relation"`
	WhyNow      string          `json:"why_now"`
	Label       string          `json:"label"`
	Unjustified bool            `json:"unjustified"`
	Decision    *store.Decision `json:"decision"`
}

// withdrawnFindingJSON is a finding of a first draft that the final review
// dropped.
type withdrawnFindingJSON struct {
	ID       string `json:"id"`
	Priority int    `json:"priority"`
	Title    string `json:"title"` // the body's first line, at most 200 bytes
}

// loweredFindingJSON is a finding the final review gave a lower priority than
// the first draft did.
type loweredFindingJSON struct {
	ID   string `json:"id"`
	From int    `json:"from"`
	To   int    `json:"to"`
}

// addPriors fills in report's history. Each current finding gets its prior, from
// its submission's record. Each profile gets what its first draft had that the
// submission dropped or lowered. A record or draft that can't be read is only a
// warning, so that the reviews are still reported.
func (a *App) addPriors(ctx context.Context, subject *reviewSubject, result *collect.Result, report *reviewReportJSON) {
	st := store.New(a.paths.Reviews)
	snap, err := st.Snapshot(ctx, subject.id, subject.ref)
	if err != nil {
		a.warned = append(a.warned, fmt.Sprintf("couldn't read the submission records: %v", err))
		return
	}
	current := currentSubmissions(snap)
	for i := range report.Comments {
		c := &report.Comments[i]
		c.Prior = priorOf(current[c.Profile].Priors, strings.TrimPrefix(c.ID, c.Profile+":"))
	}
	for i := range report.Profiles {
		p := &report.Profiles[i]
		entry, ok := current[p.Name]
		final := currentDocument(result, p.Name)
		if !ok || final == nil || entry.Drafts == 0 || entry.Run == "" {
			continue
		}
		draft, found, err := firstDraft(ctx, st, subject, &entry)
		if err != nil {
			a.warned = append(a.warned, fmt.Sprintf("couldn't read the %s draft, so its withdrawn and lowered findings aren't listed: %v", p.Name, err))
			continue
		}
		if found {
			withdrawn, lowered := compareDraft(draft, final)
			p.Withdrawn, p.WithdrawnOmitted = capped(withdrawn)
			p.Lowered, p.LoweredOmitted = capped(lowered)
		}
	}
}

// capped is the first maxListed of list, and how many it left out.
func capped[T any](list []T) ([]T, int) {
	n := min(len(list), maxListed)
	return list[:n], len(list) - n
}

// currentSubmissions is the record of each profile's current submission. Its
// number is the one after the profile's highest superseded file.
func currentSubmissions(snap *store.Snapshot) map[string]store.SubmissionMeta {
	next, current := map[string]int{}, map[string]bool{}
	for _, f := range snap.Files {
		next[f.Profile] = max(next[f.Profile], f.Ordinal+1)
		current[f.Profile] = current[f.Profile] || f.Current()
	}
	out := map[string]store.SubmissionMeta{}
	for _, m := range snap.Meta {
		if current[m.Profile] && m.N == next[m.Profile] {
			out[m.Profile] = m
		}
	}
	return out
}

// priorOf is the prior of finding among priors, or nil.
func priorOf(priors []store.PriorMeta, finding string) *reviewPriorJSON {
	for i := range priors {
		p := &priors[i]
		if p.Finding == finding {
			return &reviewPriorJSON{Ref: p.Ref, Relation: p.Relation, WhyNow: p.WhyNow, Label: priorLabel(p), Unjustified: p.Unjustified(), Decision: p.Decision}
		}
	}
	return nil
}

// priorLabel says in a few words how a finding relates to the earlier one.
func priorLabel(p *store.PriorMeta) string {
	sha := shortCommit(p.Commit)
	if from, _, ok := strings.Cut(p.InheritedFrom, "/"); ok {
		sha = shortCommit(from)
	}
	switch {
	case p.ReopensSkip():
		return "reopens a skip from " + sha
	case p.Relation == store.RelationUnfixed:
		return "still unfixed since " + sha
	}
	return p.Relation + " " + sha
}

// currentDocument is the document of profile's current submission, or nil.
func currentDocument(result *collect.Result, profile string) *review.Document {
	for i := range result.Submissions {
		if s := &result.Submissions[i]; s.Profile == profile && s.SupersededBy == nil {
			return s.Document
		}
	}
	return nil
}

// firstDraft is the first draft that entry's run kept for its profile. found is
// false when there is none.
func firstDraft(ctx context.Context, st *store.Store, subject *reviewSubject, entry *store.SubmissionMeta) (doc *review.Document, found bool, err error) {
	drafts, err := st.Drafts(ctx, subject.id, subject.ref, entry.Run)
	if err != nil {
		return nil, false, err
	}
	var first *store.Draft
	for i := range drafts {
		if d := &drafts[i]; d.Profile == entry.Profile && (first == nil || d.N < first.N) {
			first = d
		}
	}
	if first == nil {
		return nil, false, nil
	}
	doc, err = history.ReadReview(first.Path)
	return doc, err == nil, err
}

// compareDraft lists the findings of draft that final dropped, and those it
// gave a lower priority. A lowered finding is named by its id in final.
func compareDraft(draft, final *review.Document) ([]withdrawnFindingJSON, []loweredFindingJSON) {
	matched := matchFindings(draft.Comments, final.Comments)
	withdrawn, lowered := []withdrawnFindingJSON{}, []loweredFindingJSON{}
	for i := range draft.Comments {
		c := &draft.Comments[i]
		if !c.ID.OK || c.ID.Value == "" {
			continue
		}
		j, ok := matched[i]
		if !ok {
			withdrawn = append(withdrawn, withdrawnFindingJSON{ID: c.ID.Value, Priority: c.Priority.Value, Title: findingTitle(c.Body.Value)})
			continue
		}
		if now := &final.Comments[j]; now.Priority.OK && c.Priority.OK && now.Priority.Value < c.Priority.Value {
			lowered = append(lowered, loweredFindingJSON{ID: now.ID.Value, From: c.Priority.Value, To: now.Priority.Value})
		}
	}
	return withdrawn, lowered
}

// matchFindings maps the index of a draft finding to the final one that is the
// same finding. Ids alone aren't trusted, since reviewers renumber and reuse
// them: identical content matches first, under the same id if it can, and then
// the same id where the two are anchored in a common file.
func matchFindings(draft, final []review.Comment) map[int]int {
	matched, used := map[int]int{}, make([]bool, len(final))
	pair := func(same func(a, b *review.Comment) bool) {
		for i := range draft {
			if _, ok := matched[i]; ok {
				continue
			}
			for j := range final {
				if !used[j] && same(&draft[i], &final[j]) {
					matched[i], used[j] = j, true
					break
				}
			}
		}
	}
	sameID := func(a, b *review.Comment) bool { return a.ID.Value == b.ID.Value }
	pair(func(a, b *review.Comment) bool { return sameID(a, b) && sameContent(a, b) })
	pair(sameContent)
	pair(func(a, b *review.Comment) bool { return sameID(a, b) && shareFile(a, b) })
	return matched
}

// sameContent reports whether a and b have the same body and anchors.
func sameContent(a, b *review.Comment) bool {
	return a.Body.Value == b.Body.Value && slices.EqualFunc(a.Anchors, b.Anchors, func(x, y review.Anchor) bool {
		return x.File.Value == y.File.Value && x.Line.Value == y.Line.Value && x.EndLine.Value == y.EndLine.Value
	})
}

// shareFile reports whether a and b have an anchor in the same file.
func shareFile(a, b *review.Comment) bool {
	return slices.ContainsFunc(a.Anchors, func(x review.Anchor) bool {
		return slices.ContainsFunc(b.Anchors, func(y review.Anchor) bool { return x.File.Value == y.File.Value })
	})
}

// findingTitle is body's first line, made safe to show: sanitised, redacted,
// and then cut, so a cut can't hide part of a secret from the redaction.
func findingTitle(body string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(safeText(body)), "\n")
	return cutBytes(first, maxTitle)
}

// safeText is s sanitised and then redacted.
func safeText(s string) string {
	clean, _ := bundle.Redact(bundle.Sanitize(s))
	return clean
}

// cutBytes is s cut to at most limit bytes on a rune boundary.
func cutBytes(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	for limit > 0 && !utf8.RuneStart(s[limit]) {
		limit--
	}
	return s[:limit]
}

// printedText is s as the text report shows it: safe, on one line, and with no
// backtick that could end a code span.
func printedText(s string) string {
	return cutBytes(strings.NewReplacer("\n", " ", "`", "'").Replace(safeText(s)), maxPrinted)
}

// historySection is the text report's lines on labelled, withdrawn and lowered
// findings, or empty when there are none.
func historySection(report *reviewReportJSON) string {
	var b strings.Builder
	for i := range report.Comments {
		c := &report.Comments[i]
		if c.Prior == nil {
			continue
		}
		b.WriteString("- " + printedText(c.ID) + ": " + printedText(c.Prior.Label))
		if c.Prior.Unjustified {
			b.WriteString(", no reason given")
		}
		b.WriteString("\n")
	}
	for i := range report.Profiles {
		p := &report.Profiles[i]
		name := printedText(p.Name) + ":"
		for _, w := range p.Withdrawn {
			b.WriteString("- " + name + printedText(w.ID) + " withdrawn (priority " + strconv.Itoa(w.Priority) + "): `" + printedText(w.Title) + "`\n")
		}
		if p.WithdrawnOmitted > 0 {
			b.WriteString("- " + name + " " + strconv.Itoa(p.WithdrawnOmitted) + " more withdrawn findings left out\n")
		}
		for _, l := range p.Lowered {
			b.WriteString("- " + name + printedText(l.ID) + " lowered from priority " + strconv.Itoa(l.From) + " to " + strconv.Itoa(l.To) + "\n")
		}
		if p.LoweredOmitted > 0 {
			b.WriteString("- " + name + " " + strconv.Itoa(p.LoweredOmitted) + " more lowered findings left out\n")
		}
	}
	if b.Len() == 0 {
		return ""
	}
	return "\n## Earlier findings\n\n" + b.String()
}
