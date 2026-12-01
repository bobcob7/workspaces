package search

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

// BM25F parameters and the recency boost.
const (
	bm25K1        = 1.2
	bm25B         = 0.75
	recencyDays   = 90
	recencyWeight = 0.1
)

// Search limits and the sort names of Options.Sort.
const (
	defaultLimit      = 20
	maxLimit          = 200
	phraseCheckFactor = 5
	sortUpdated       = "updated"
	sortTitle         = "title"
)

// Search evaluates n against the index and returns the hits in opts.Sort order,
// at most opts.Limit of them, with the total before the limit.
func (ix *Index) Search(n Node, opts Options) *Result {
	opts = withDefaults(opts)
	m := newMatcher(ix, opts)
	positives := positiveLeaves(n, nil)
	base := m.baseScores(positives)
	nums := m.matching(n, base, anyPositivePhrase(positives))
	hits := m.rank(positives, base, nums)
	sortHits(hits, opts.Sort)
	total := len(hits)
	hits = hits[:min(total, opts.Limit)]
	terms := snippetTerms(positives)
	for i := range hits {
		m.snippet(&hits[i], terms)
	}
	return &Result{Hits: hits, Total: total, Warnings: m.warnings}
}

func withDefaults(opts Options) Options {
	switch {
	case opts.Limit <= 0:
		opts.Limit = defaultLimit
	case opts.Limit > maxLimit:
		opts.Limit = maxLimit
	}
	if opts.Now.IsZero() {
		opts.Now = time.Now()
	}
	return opts
}

// positiveLeaves collects the words and phrases of n that are not under a NOT.
func positiveLeaves(n Node, leaves []Node) []Node {
	switch node := n.(type) {
	case And:
		for _, child := range node.Children {
			leaves = positiveLeaves(child, leaves)
		}
	case Or:
		for _, child := range node.Children {
			leaves = positiveLeaves(child, leaves)
		}
	case Word, Phrase:
		leaves = append(leaves, n)
	}
	return leaves
}

func anyPositivePhrase(positives []Node) bool {
	for _, leaf := range positives {
		if _, ok := leaf.(Phrase); ok {
			return true
		}
	}
	return false
}

// matching returns the live docs that match n in doc order. When a positive
// phrase needs the body, only the best base scores are checked exactly.
func (m *matcher) matching(n Node, base map[int32]float64, checkPhrases bool) []int32 {
	var nums []int32
	for num := range m.ix.Docs {
		if m.ix.Docs[num].Summary.ID == "" {
			continue
		}
		if m.matches(n, int32(num), false) {
			nums = append(nums, int32(num))
		}
	}
	if !checkPhrases {
		return nums
	}
	return m.verifyPhrases(n, base, nums)
}

func (m *matcher) verifyPhrases(n Node, base map[int32]float64, nums []int32) []int32 {
	slices.SortStableFunc(nums, func(a, b int32) int { return cmp.Compare(base[b], base[a]) })
	checked := nums
	if limit := m.opts.Limit * phraseCheckFactor; len(nums) > limit {
		checked = nums[:limit]
		m.warnings = append(m.warnings, fmt.Sprintf("phrase checks limited to the %d best candidates", limit))
	}
	kept := make([]int32, 0, len(checked))
	for _, num := range checked {
		if m.matches(n, num, true) {
			kept = append(kept, num)
		}
	}
	return kept
}

func (m *matcher) baseScores(positives []Node) map[int32]float64 {
	scores := make(map[int32]float64)
	for _, leaf := range positives {
		for num, score := range m.leafScores(leaf) {
			scores[num] += score
		}
	}
	return scores
}

func (m *matcher) leafScores(leaf Node) map[int32]float64 {
	switch node := leaf.(type) {
	case Word:
		return m.ix.wordScores(m.wordTerms(node))
	case Phrase:
		scores := make(map[int32]float64)
		for _, word := range node.Words {
			for num, score := range m.ix.termScores(word) {
				scores[num] += score
			}
		}
		return scores
	}
	return nil
}

func (m *matcher) rank(positives []Node, base map[int32]float64, nums []int32) []Hit {
	hits := make([]Hit, 0, len(nums))
	for _, num := range nums {
		doc := &m.ix.Docs[num]
		score := (base[num] + m.phraseBonus(positives, num)) * recency(doc.Summary.UpdatedAt, m.opts.Now)
		hits = append(hits, Hit{Summary: doc.Summary, Score: score})
	}
	return hits
}

// phraseBonus adds the idf of the words of each positive phrase that matches doc num.
func (m *matcher) phraseBonus(positives []Node, num int32) float64 {
	bonus := 0.0
	for _, leaf := range positives {
		phrase, ok := leaf.(Phrase)
		if ok && m.phraseHit(phrase, num, true) {
			bonus += m.ix.phraseIDF(phrase)
		}
	}
	return bonus
}

func (ix *Index) phraseIDF(p Phrase) float64 {
	total := 0.0
	for _, word := range p.Words {
		total += ix.idf(word)
	}
	return total
}

func (m *matcher) snippet(hit *Hit, terms []string) {
	num := m.ix.numbers[hit.Summary.ID]
	hit.Snippet, hit.Highlights = Snippet(m.body(num), terms, snippetWidth)
}

func snippetTerms(positives []Node) []string {
	var terms []string
	for _, leaf := range positives {
		switch node := leaf.(type) {
		case Word:
			terms = append(terms, wordTerm(node))
		case Phrase:
			terms = append(terms, node.Words...)
		}
	}
	return terms
}

func wordTerm(w Word) string {
	if w.Prefix {
		return w.Text + "*"
	}
	return w.Text
}

// wordScores scores a word: the best of its expanded terms.
func (ix *Index) wordScores(terms []string) map[int32]float64 {
	best := make(map[int32]float64)
	for _, term := range terms {
		for num, score := range ix.termScores(term) {
			best[num] = max(best[num], score)
		}
	}
	return best
}

// termScores is the BM25F contribution of one index term to each live doc that has it.
func (ix *Index) termScores(term string) map[int32]float64 {
	scores := make(map[int32]float64)
	idf := ix.idf(term)
	for _, posting := range ix.Terms[term] {
		doc := &ix.Docs[posting.Doc]
		if doc.Summary.ID == "" {
			continue
		}
		tf := ix.weightedTF(doc, posting.Freq)
		scores[posting.Doc] = idf * tf * (bm25K1 + 1) / (tf + bm25K1)
	}
	return scores
}

// idf is ln(1 + (N - df + 0.5) / (df + 0.5)) over the live docs.
func (ix *Index) idf(term string) float64 {
	df := float64(ix.liveCount(term))
	return math.Log(1 + (float64(ix.live)-df+0.5)/(df+0.5))
}

func (ix *Index) liveCount(term string) int {
	count := 0
	for _, posting := range ix.Terms[term] {
		if ix.Docs[posting.Doc].Summary.ID != "" {
			count++
		}
	}
	return count
}

// weightedTF is the length-normalised, field-weighted term frequency of a doc.
func (ix *Index) weightedTF(doc *Doc, freq [fieldCount]int32) float64 {
	tf := 0.0
	for field, count := range freq {
		if count == 0 {
			continue
		}
		norm := 1 - bm25B
		if ix.FieldLen[field] > 0 {
			norm += bm25B * float64(doc.Len[field]) / ix.FieldLen[field]
		}
		tf += fieldWeight(field) * float64(count) / norm
	}
	return tf
}

func fieldWeight(field int) float64 {
	switch field {
	case fieldTitle:
		return 3.0
	case fieldTags, fieldPath:
		return 2.0
	}
	return 1.0
}

// recency boosts a score by up to 10 % for a page updated just now, decaying over 90 days.
func recency(updated, now time.Time) float64 {
	ageDays := max(now.Sub(updated).Hours()/24, 0)
	return 1 + recencyWeight*math.Exp(-ageDays/recencyDays)
}

func sortHits(hits []Hit, sortBy string) {
	switch sortBy {
	case sortUpdated:
		slices.SortFunc(hits, byUpdated)
	case sortTitle:
		slices.SortFunc(hits, byTitle)
	default:
		slices.SortFunc(hits, byRelevance)
	}
}

//nolint:gocritic // hugeParam: slices.SortFunc passes values.
func byRelevance(a, b Hit) int {
	return cmp.Or(cmp.Compare(b.Score, a.Score), byUpdated(a, b))
}

//nolint:gocritic // hugeParam: slices.SortFunc passes values.
func byUpdated(a, b Hit) int {
	return cmp.Or(b.Summary.UpdatedAt.Compare(a.Summary.UpdatedAt), cmp.Compare(a.Summary.Path, b.Summary.Path))
}

//nolint:gocritic // hugeParam: slices.SortFunc passes values.
func byTitle(a, b Hit) int {
	return cmp.Or(
		cmp.Compare(strings.ToLower(a.Summary.Title), strings.ToLower(b.Summary.Title)),
		cmp.Compare(a.Summary.Path, b.Summary.Path),
	)
}
