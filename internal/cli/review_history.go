package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/bobcob7/workspaces/internal/repo"
	"github.com/bobcob7/workspaces/internal/review/history"
	"github.com/bobcob7/workspaces/internal/review/store"
	"github.com/bobcob7/workspaces/internal/review/submit"
)

// Limits on a submission and on what it prints (ADR 0099). Claude Code cuts a
// Bash result longer than 30,000 characters to a preview, so the history gets
// what the rest of the output leaves of outputBudget, within its own bounds.
const (
	outputBudget = 29000
	maxHistory   = 24 << 10
	minHistory   = 8 << 10
)

// reviewDraftJSON is a kept draft.
type reviewDraftJSON struct {
	Run  string    `json:"run"`
	Path string    `json:"path"`
	N    int       `json:"n"`
	At   time.Time `json:"at"`
}

func draftJSON(d *store.Draft) *reviewDraftJSON {
	return &reviewDraftJSON{Run: d.Run, Path: d.Path, N: d.N, At: d.At.UTC()}
}

// checkedReview is a review that passed the checks, on its way to the store.
type checkedReview struct {
	rw     reviewWorkspace
	id     repo.ID
	out    submit.Outcome
	report submit.Report
	// history is the pull request's, nil without one. loaded is false when
	// it couldn't be read.
	history *history.History
	loaded  bool
}

// submitResult is the result of submitting c, at path.
func (a *App) submitResult(c *checkedReview, path string) submitJSON {
	return submitJSON{
		Workspace: c.rw.ws.ID, Repo: c.rw.record.Repo, Ref: c.rw.record.Ref, Profile: c.out.Profile,
		Path: path, Report: c.report, Warnings: a.warnings(),
	}
}

// deliverReview stores c as the final review, or keeps it as a draft and
// prints the pull request's history, as draft and that history say. A draft
// that can't be counted or kept is a warning, and the review is stored.
func (a *App) deliverReview(ctx context.Context, c *checkedReview, draft bool) error {
	st := store.New(a.paths.Reviews)
	h, loaded := c.history, c.loaded
	drafts, draftsErr := countDrafts(ctx, st, c)
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("submitting the review: %w", err)
	}
	if draftsErr != nil {
		a.warned = append(a.warned, fmt.Sprintf("couldn't count this run's drafts, so none is asked for: %v", draftsErr))
		return a.storeReview(ctx, st, c, drafts, false)
	}
	if !needsDraft(h, c.out.Profile) {
		return a.storeReview(ctx, st, c, drafts, draft && loaded)
	}
	switch {
	case draft:
		return a.keepDraft(ctx, st, c, h, drafts)
	case drafts == 0:
		return newError(codeDraftRequired, errors.New("this pull request has earlier findings: run ws review submit --draft first, read the history it prints, then submit"))
	}
	return a.storeReview(ctx, st, c, drafts, false)
}

// needsDraft reports whether profile has earlier findings to read before its
// final review.
func needsDraft(h *history.History, profile string) bool {
	return h != nil && h.Relevant(profile)
}

// priorResolver finds refs in h, the whole history, including what didn't fit
// in print. It finds nothing without a pull request, and is nil when the
// history couldn't be loaded.
func priorResolver(h *history.History, loaded bool) submit.Resolver {
	if !loaded {
		return nil
	}
	return func(ref string) (store.PriorMeta, bool) {
		if h == nil {
			return store.PriorMeta{}, false
		}
		e, ok := h.Resolve(ref)
		if !ok {
			return store.PriorMeta{}, false
		}
		meta := store.PriorMeta{Commit: e.Commit, Profile: e.Profile, N: e.N, ID: e.ID, Decision: e.Decision}
		if d, from, ok := h.InheritedSkip(e); ok {
			meta.Decision, meta.InheritedFrom = d, from
		}
		return meta, true
	}
}

// maxCauses is how many reasons for unread stored reviews a warning gives.
const maxCauses = 3

// loadHistory is the history of c's pull request, nil without one. A history
// that can't be read is a warning, never a lost review: loaded is false, and
// h is nil, so the review is stored as final. A cancelled ctx is an error.
func (a *App) loadHistory(ctx context.Context, st *store.Store, c *checkedReview) (h *history.History, loaded bool, err error) {
	pr := c.rw.record.PR
	if pr != nil {
		h, err = history.Load(ctx, st, &history.Query{Repo: c.id, PR: pr.Number, Run: c.rw.ws.ID})
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, false, fmt.Errorf("reading the history: %w", ctxErr)
	}
	if err != nil {
		a.warned = append(a.warned, fmt.Sprintf("couldn't read the history of pull request #%d, so no draft is asked for: %v", pr.Number, err))
		return nil, false, nil
	}
	if h != nil && h.Skipped > 0 {
		causes := strings.Join(h.Causes[:min(len(h.Causes), maxCauses)], "; ")
		if more := len(h.Causes) - maxCauses; more > 0 {
			causes += fmt.Sprintf("; and %d more", more)
		}
		a.warned = append(a.warned, fmt.Sprintf("couldn't read %s of earlier rounds of pull request #%d: %s", plural(h.Skipped, "stored review"), pr.Number, causes))
	}
	return h, true, nil
}

// countDrafts is how many drafts this run keeps for c's profile.
func countDrafts(ctx context.Context, st *store.Store, c *checkedReview) (int, error) {
	if err := st.CheckDraftDirs(c.id, c.rw.record.Ref, c.rw.ws.ID); err != nil {
		return 0, err
	}
	drafts, err := st.Drafts(ctx, c.id, c.rw.record.Ref, c.rw.ws.ID)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, d := range drafts {
		if d.Profile == c.out.Profile {
			n++
		}
	}
	return n, nil
}

// storeReview stores c as its profile's review. nothingToCompare says, as
// text, that a submit --draft was final.
func (a *App) storeReview(ctx context.Context, st *store.Store, c *checkedReview, drafts int, nothingToCompare bool) error {
	stored, err := st.Submit(ctx, c.id, c.rw.record.Ref, &store.Submission{
		Profile: c.out.Profile, Doc: c.out.Document, Run: c.rw.ws.ID, At: a.now().UTC(), Drafts: drafts, Priors: c.out.Priors,
	})
	if err != nil {
		return err
	}
	if a.global.json {
		out := a.submitResult(c, stored.Path)
		out.Stored, out.Superseded = true, optional(stored.Superseded)
		return a.writeJSON(out)
	}
	fmt.Fprintf(a.stdout, "stored the %s review of %s at %s: %s\n", c.out.Profile, c.rw.record.Repo, shortCommit(c.rw.record.Ref), stored.Path)
	if stored.Superseded != "" {
		fmt.Fprintf(a.stdout, "superseded your earlier review, now %s\n", stored.Superseded)
	}
	if nothingToCompare {
		fmt.Fprintln(a.stdout, "no earlier findings to compare with, so this is your final review")
	}
	printDiagnostics(a.stdout, &c.report)
	a.printWarnings()
	return nil
}

// keepDraft keeps c as a draft, and prints its path and the history.
func (a *App) keepDraft(ctx context.Context, st *store.Store, c *checkedReview, h *history.History, drafts int) error {
	d, err := st.SaveDraft(ctx, c.id, c.rw.record.Ref, c.rw.ws.ID, c.out.Profile, c.out.Document)
	if err != nil && ctx.Err() == nil {
		a.warned = append(a.warned, fmt.Sprintf("couldn't keep a draft, so the review is stored as final: %v", err))
		return a.storeReview(ctx, st, c, drafts, false)
	}
	if err != nil {
		return err
	}
	o := &history.RenderOptions{Profile: c.out.Profile, PR: c.rw.record.PR.Number}
	if a.global.json {
		return a.writeDraftJSON(c, &d, h, o)
	}
	var head bytes.Buffer
	fmt.Fprintf(&head, "kept a draft of the %s review of %s at %s: %s\n", c.out.Profile, c.rw.record.Repo, shortCommit(c.rw.record.Ref), d.Path)
	printDiagnostics(&head, &c.report)
	fmt.Fprintf(&head, "read the history below, then submit the final review: ws review submit %s when nothing changes, or the edited document on stdin\n\n", d.Path)
	rest := head.Len()
	for _, w := range a.warnings() {
		rest += len("ws: warning: \n") + len(w)
	}
	o.Limit, o.Size = historyBudget(rest), func(s string) int { return len(s) }
	if _, err := io.WriteString(a.stdout, head.String()+h.Render(o)); err != nil {
		return fmt.Errorf("writing the history: %w", err)
	}
	a.printWarnings()
	return nil
}

func (a *App) writeDraftJSON(c *checkedReview, d *store.Draft, h *history.History, o *history.RenderOptions) error {
	out := a.submitResult(c, d.Path)
	out.Draft, out.History = draftJSON(d), new("")
	rest, err := json.Marshal(out)
	if err != nil {
		return fmt.Errorf("writing JSON output: %w", err)
	}
	// writeJSON ends the line, and indents for a terminal, which only a
	// person reads.
	o.Limit, o.Size = historyBudget(len(rest)+1), encodedSize
	out.History = new(h.Render(o))
	return a.writeJSON(out)
}

// historyBudget is how large the history may be beside rest bytes of other
// output.
func historyBudget(rest int) int {
	return max(minHistory, min(maxHistory, outputBudget-rest))
}

// encodedSize is the length of s inside a JSON string, as writeJSON writes it.
func encodedSize(s string) int {
	data, err := json.Marshal(s)
	if err != nil {
		return 6 * len(s) // a string always encodes; this is its largest size.
	}
	return len(data) - 2
}
