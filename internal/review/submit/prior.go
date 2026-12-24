package submit

import (
	"fmt"
	"unicode/utf8"

	"github.com/bobcob7/workspaces/internal/review"
	"github.com/bobcob7/workspaces/internal/review/bundle"
	"github.com/bobcob7/workspaces/internal/review/store"
)

// maxRefShown is how many characters of an unknown ref a message quotes.
const maxRefShown = 200

// Resolver finds the earlier finding a ref names.
type Resolver func(ref string) (store.PriorMeta, bool)

// CheckPriors resolves each prior in doc. An unknown ref is an error, and a
// missing reason an advisory. A nil resolve means the history couldn't be
// loaded: no ref is checked and the priors are nil, so only what needs no
// history, a reversal without a reason, is advised.
func CheckPriors(doc *review.Document, resolve Resolver) ([]store.PriorMeta, []review.Diagnostic) {
	var priors []store.PriorMeta
	if resolve != nil {
		priors = []store.PriorMeta{}
	}
	diagnostics := []review.Diagnostic{}
	for _, c := range doc.Comments {
		p := c.Prior
		if !p.Ref.OK {
			continue
		}
		var meta store.PriorMeta
		if resolve != nil {
			found, ok := resolve(p.Ref.Value)
			if !ok {
				diagnostics = append(diagnostics, unknownRef(c, p))
				continue
			}
			meta = found
		}
		meta.Finding, meta.Ref = c.DiagnosticID(), p.Ref.Value
		meta.Relation, meta.WhyNow = p.Relation.Value, p.WhyNow.Value
		// An inherited skip counts only for a finding that raises it again.
		if meta.InheritedFrom != "" && !meta.Reopens() {
			meta.Decision, meta.InheritedFrom = nil, ""
		}
		if meta.Unjustified() {
			diagnostics = append(diagnostics, noReason(c, p))
		}
		if resolve != nil {
			priors = append(priors, meta)
		}
	}
	return priors, diagnostics
}

func unknownRef(c review.Comment, p review.Prior) review.Diagnostic {
	return review.Diagnostic{
		Severity: review.SeverityError,
		Name:     checkPriorRef,
		Comment:  c.DiagnosticID(),
		Path:     p.Path + "/ref",
		Message:  fmt.Sprintf("prior.ref %q names no earlier finding of this pull request; copy one from the history, or omit prior", printableRef(p.Ref.Value)),
	}
}

func noReason(c review.Comment, p review.Prior) review.Diagnostic {
	return review.Diagnostic{
		Severity: review.SeverityAdvisory,
		Name:     checkPriorWhyNow,
		Comment:  c.DiagnosticID(),
		Path:     p.Path + "/why_now",
		Message:  "this reopens an earlier finding without saying why; add prior.why_now",
	}
}

// printableRef is ref made safe to print, and cut to maxRefShown characters.
func printableRef(ref string) string {
	s, _ := bundle.Redact(bundle.Sanitize(ref))
	if utf8.RuneCountInString(s) <= maxRefShown {
		return s
	}
	return string([]rune(s)[:maxRefShown])
}
