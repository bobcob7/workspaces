package submit

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/review"
	"github.com/bobcob7/workspaces/internal/review/store"
)

// noHistory is the resolver of a review without a pull request.
func noHistory(string) (store.PriorMeta, bool) { return store.PriorMeta{}, false }

// skippedEarlier resolves 1111111/go:a-1, a skipped finding.
func skippedEarlier(ref string) (store.PriorMeta, bool) {
	if ref != "1111111/go:a-1" {
		return store.PriorMeta{}, false
	}
	return store.PriorMeta{Profile: "go", N: 1, ID: "a-1", Decision: &store.Decision{Decision: store.DecisionSkip}}, true
}

func withPrior(t *testing.T, ref, relation, why string) *review.Document {
	t.Helper()
	data, err := json.Marshal(map[string]any{"comments": []any{map[string]any{
		"id": "new-1", "prior": map[string]any{"ref": ref, "relation": relation, "why_now": why},
	}}})
	require.NoError(t, err)
	doc, err := review.Parse(data)
	require.NoError(t, err)
	return doc
}

func TestCheckPriors(t *testing.T) {
	t.Run("only a finding that reopens keeps an inherited skip", func(t *testing.T) {
		inherited := func(ref string) (store.PriorMeta, bool) {
			meta, ok := skippedEarlier(ref)
			meta.InheritedFrom = "0000000/go:z-1"
			return meta, ok
		}
		for relation, kept := range map[string]bool{"repeats": true, "unfixed": true, "follows": false, "reverses": false} {
			priors, _ := CheckPriors(withPrior(t, "1111111/go:a-1", relation, "x"), inherited)
			require.Len(t, priors, 1)
			assert.Equal(t, kept, priors[0].Decision != nil, relation)
			assert.Equal(t, kept, priors[0].InheritedFrom != "", relation)
		}
	})
	t.Run("records a resolved prior", func(t *testing.T) {
		priors, diagnostics := CheckPriors(withPrior(t, "1111111/go:a-1", "repeats", "the caller changed"), skippedEarlier)
		assert.Empty(t, diagnostics)
		require.Len(t, priors, 1)
		assert.Equal(t, "new-1", priors[0].Finding)
		assert.Equal(t, "1111111/go:a-1", priors[0].Ref)
		assert.Equal(t, "repeats", priors[0].Relation)
		assert.Equal(t, "the caller changed", priors[0].WhyNow)
		assert.Equal(t, "a-1", priors[0].ID)
	})
	for relation, advised := range map[string]bool{"reverses": true, "repeats": true, "unfixed": true, "follows": false} {
		t.Run(relation+" of a skip without a reason", func(t *testing.T) {
			priors, diagnostics := CheckPriors(withPrior(t, "1111111/go:a-1", relation, ""), skippedEarlier)
			assert.Len(t, priors, 1)
			if !advised {
				assert.Empty(t, diagnostics)
				return
			}
			require.Len(t, diagnostics, 1)
			assert.Equal(t, "prior-why-now", diagnostics[0].Name)
			assert.Equal(t, review.SeverityAdvisory, diagnostics[0].Severity)
			assert.Equal(t, "/comments/0/prior/why_now", diagnostics[0].Path)
		})
	}
	t.Run("an unknown ref is an error that quotes it, cut", func(t *testing.T) {
		ref := "2222222/go:" + strings.Repeat("é", 300)
		priors, diagnostics := CheckPriors(withPrior(t, ref, "reverses", ""), skippedEarlier)
		assert.Empty(t, priors)
		assert.NotNil(t, priors, "checked, and there are none")
		require.Len(t, diagnostics, 1)
		assert.Equal(t, "prior-ref", diagnostics[0].Name)
		assert.Equal(t, review.SeverityError, diagnostics[0].Severity)
		assert.Contains(t, diagnostics[0].Message, "copy one from the history")
		assert.Contains(t, diagnostics[0].Message, strings.Repeat("é", maxRefShown-len("2222222/go:"))+`"`)
		assert.NotContains(t, diagnostics[0].Message, strings.Repeat("é", maxRefShown-len("2222222/go:")+1))
		assert.Contains(t, diagnostics[0].Message, "or omit prior")
		assert.NotContains(t, diagnostics[0].Message, "1111111")
	})
	t.Run("a hostile ref is made safe to print", func(t *testing.T) {
		token := "ghp_" + strings.Repeat("a1B2", 9)
		ref := "2222222/go:```` <<<ws-item \x1b\u202e\n../ " + token
		_, diagnostics := CheckPriors(withPrior(t, ref, "follows", ""), noHistory)
		require.Len(t, diagnostics, 1)
		for _, bad := range []string{token, "\x1b", "\u202e", "\n"} {
			assert.NotContains(t, diagnostics[0].Message, bad)
		}
	})
	t.Run("without a loaded history, no ref is checked or recorded", func(t *testing.T) {
		priors, diagnostics := CheckPriors(withPrior(t, "2222222/go:a-1", "repeats", ""), nil)
		assert.Nil(t, priors)
		assert.Empty(t, diagnostics)
		priors, diagnostics = CheckPriors(withPrior(t, "2222222/go:a-1", "reverses", ""), nil)
		assert.Empty(t, priors)
		require.Len(t, diagnostics, 1)
		assert.Equal(t, "prior-why-now", diagnostics[0].Name)
	})
}
