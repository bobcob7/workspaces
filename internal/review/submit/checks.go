package submit

import "github.com/bobcob7/workspaces/internal/review"

// Check names ws adds to the forked registry: what a review workspace's
// record makes checkable (ADR 0037).
const (
	checkRef         = "review-ref"
	checkProfile     = "review-profile"
	checkPriorRef    = "prior-ref"
	checkPriorWhyNow = "prior-why-now"
)

// Checks returns the checks submit runs against the review workspace's
// record and the pull request's history, for the
// describe registry.
func Checks() []review.Check {
	return []review.Check{
		{
			Name:    checkRef,
			Tier:    review.TierVerification,
			Summary: "ref is not the commit this review workspace reviews",
			Title:   "Ref differs from the review's commit",
			Body: `Fires when the document sets ref to anything but the commit the review
workspace was started for. ws review submit already knows that commit from
the workspace's record, so ref may be left out: it is filled in.

A ref that differs means the review describes some other commit, and its
anchors would be checked against the wrong tree. Leave ref out, or copy it
from git rev-parse HEAD in the review workspace.`,
			Related: []string{"field:ref", "ref-unknown"},
		},
		{
			Name:    checkProfile,
			Tier:    review.TierVerification,
			Summary: "profile is missing or not one of this review's profiles",
			Title:   "Profile not in the review",
			Body: `Fires when the document has no profile, or one the review workspace was not
started with. Each profile's submission is stored under its name, and the
report counts a profile as done once it has one, so a review under a name
the review didn't ask for would never be read.

Set profile to the name you were primed with: ws review prime
--profile=NAME. Resubmitting under the same profile replaces your earlier
submission.`,
			Related: []string{"profile", "store"},
		},
		{
			Name:    checkPriorRef,
			Tier:    review.TierVerification,
			Summary: "prior.ref names no earlier finding of the pull request",
			Title:   "Unknown earlier finding",
			Body: `Fires when a comment's prior.ref names no finding in the history of this
pull request, or the review has no pull request and so no history.

Copy a ref from the history ws review submit --draft prints, such as
9219c68/go:dropped-context-1, or omit prior when unsure. A finding left out
of the printed history to fit still resolves.`,
			Related: []string{"prior", "comments.prior.ref"},
		},
		{
			Name:    checkPriorWhyNow,
			Tier:    review.TierAdvisory,
			Summary: "a finding reopens an earlier one without saying why",
			Title:   "Reopened without a reason",
			Body: `Fires when why_now is blank on a reverses, or on a repeats or unfixed of a
skipped finding. The review is stored, and the report flags the finding.

Say what changed since the earlier decision, or what it missed.`,
			Related: []string{"why_now", "relation"},
		},
	}
}
