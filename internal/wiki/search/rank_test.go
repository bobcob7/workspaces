package search

import (
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/wiki"
)

func bodiesOf(pages []*wiki.Page) func(id string) (string, error) {
	bodies := make(map[string]string, len(pages))
	for _, page := range pages {
		bodies[page.ID] = page.Body
	}
	return func(id string) (string, error) { return bodies[id], nil }
}

func pageID(n int) string {
	return fmt.Sprintf("wp-%012x", n)
}

func TestIndex_Search(t *testing.T) {
	t.Run("a title match outranks a body-only match", func(t *testing.T) {
		pages := []*wiki.Page{
			newPage(pageID(1), "a", "alpha", "x", testNow),
			newPage(pageID(2), "b", "y", "alpha alpha", testNow),
		}
		result := runSearch(t, Build(pages), "alpha", Options{})
		assert.Equal(t, []string{"a", "b"}, hitPaths(result))
	})
	t.Run("a rarer term outranks a common one", func(t *testing.T) {
		pages := []*wiki.Page{newPage(pageID(1), "rare", "", "rare common", testNow)}
		for n := 2; n <= 10; n++ {
			pages = append(pages, newPage(pageID(n), fmt.Sprintf("filler%d", n), "", fmt.Sprintf("common filler%d", n), testNow))
		}
		result := runSearch(t, Build(pages), "rare OR common", Options{})
		require.Len(t, result.Hits, 10)
		assert.Equal(t, "rare", result.Hits[0].Summary.Path)
	})
	t.Run("equal pages order by recency", func(t *testing.T) {
		older := newPage(pageID(1), "old", "Same", "same body", testNow.Add(-48*time.Hour))
		newer := newPage(pageID(2), "new", "Same", "same body", testNow)
		result := runSearch(t, Build([]*wiki.Page{older, newer}), "same", Options{})
		assert.Equal(t, []string{"new", "old"}, hitPaths(result))
	})
	t.Run("NOT excludes its word", func(t *testing.T) {
		pages := []*wiki.Page{
			newPage(pageID(1), "ab", "", "alpha beta", testNow),
			newPage(pageID(2), "a", "", "alpha", testNow),
		}
		result := runSearch(t, Build(pages), "alpha -beta", Options{})
		assert.Equal(t, []string{"a"}, hitPaths(result))
	})
	t.Run("a phrase matches in order only", func(t *testing.T) {
		pages := []*wiki.Page{
			newPage(pageID(1), "in-order", "", "a b", testNow),
			newPage(pageID(2), "reversed", "", "b a", testNow),
		}
		result := runSearch(t, Build(pages), `"a b"`, Options{Body: bodiesOf(pages)})
		assert.Equal(t, []string{"in-order"}, hitPaths(result))
	})
	t.Run("a phrase checks the title as well as the body", func(t *testing.T) {
		pages := []*wiki.Page{newPage(pageID(1), "t", "Red Herring", "unrelated", testNow)}
		result := runSearch(t, Build(pages), `"red herring"`, Options{Body: bodiesOf(pages)})
		assert.Equal(t, []string{"t"}, hitPaths(result))
	})
	t.Run("a phrase without a body loader matches only on its title", func(t *testing.T) {
		pages := []*wiki.Page{newPage(pageID(1), "p", "", "a b", testNow)}
		result := runSearch(t, Build(pages), `"a b"`, Options{})
		assert.Empty(t, result.Hits)
	})
	t.Run("a prefix matches the words that start with it", func(t *testing.T) {
		pages := []*wiki.Page{
			newPage(pageID(1), "deploy", "", "deploy", testNow),
			newPage(pageID(2), "other", "", "unrelated", testNow),
		}
		result := runSearch(t, Build(pages), "dep*", Options{})
		assert.Equal(t, []string{"deploy"}, hitPaths(result))
	})
	t.Run("filter-only queries sort by updated time", func(t *testing.T) {
		result := runSearch(t, Build(corpus()), "scope:local", Options{})
		assert.Equal(t, []string{"notes/meeting", "runbooks/deploy"}, hitPaths(result))
	})
	t.Run("sorts by title and by updated time when asked", func(t *testing.T) {
		ix := Build(corpus())
		byTitle := runSearch(t, ix, "scope:local OR scope:project", Options{Sort: "title"})
		assert.Equal(t, []string{"Deploy guide", "Meeting", "Network"}, hitTitles(byTitle))
		byUpdated := runSearch(t, ix, "scope:local OR scope:project", Options{Sort: "updated"})
		assert.Equal(t, []string{"notes/meeting", "runbooks/deploy", "infra/net"}, hitPaths(byUpdated))
	})
	t.Run("total counts every match before the limit", func(t *testing.T) {
		var pages []*wiki.Page
		for n := range 5 {
			pages = append(pages, newPage(pageID(n+1), fmt.Sprintf("p%d", n), "", "shared", testNow))
		}
		result := runSearch(t, Build(pages), "shared", Options{Limit: 2})
		assert.Equal(t, 5, result.Total)
		assert.Len(t, result.Hits, 2)
	})
	t.Run("the limit defaults to 20 and caps at 200", func(t *testing.T) {
		var pages []*wiki.Page
		for n := range 250 {
			pages = append(pages, newPage(pageID(n+1), fmt.Sprintf("p%d", n), "", "shared", testNow))
		}
		ix := Build(pages)
		assert.Len(t, runSearch(t, ix, "shared", Options{}).Hits, 20)
		capped := runSearch(t, ix, "shared", Options{Limit: 500})
		assert.Len(t, capped.Hits, 200)
		assert.Equal(t, 250, capped.Total)
	})
	t.Run("snippets come with the hits", func(t *testing.T) {
		pages := []*wiki.Page{newPage(pageID(1), "s", "", "Some words and alpha here.", testNow)}
		result := runSearch(t, Build(pages), "alpha", Options{Body: bodiesOf(pages)})
		require.Len(t, result.Hits, 1)
		assert.Contains(t, result.Hits[0].Snippet, "alpha")
		assert.NotEmpty(t, result.Hits[0].Highlights)
	})
}

func hitTitles(result *Result) []string {
	titles := make([]string, 0, len(result.Hits))
	for i := range result.Hits {
		titles = append(titles, result.Hits[i].Summary.Title)
	}
	return titles
}

func TestIndex_Search_score(t *testing.T) {
	t.Run("matches the hand-computed BM25F score with recency", func(t *testing.T) {
		page := newPage(pageID(1), "a", "", "alpha alpha", testNow)
		result := runSearch(t, Build([]*wiki.Page{page}), "alpha", Options{})
		require.Len(t, result.Hits, 1)
		// N=1, df=1: idf = ln(4/3). Body only, length equals the average: tf' = 2.
		// BM25 part = idf * 2 * 2.2 / (2 + 1.2). Recency at age zero is 1 + 0.1.
		want := math.Log(4.0/3.0) * 2 * 2.2 / 3.2 * 1.1
		assert.InDelta(t, want, result.Hits[0].Score, 1e-9)
	})
}

func TestRecency(t *testing.T) {
	t.Run("is 1.1 at age zero", func(t *testing.T) {
		assert.InDelta(t, 1.1, recency(testNow, testNow), 1e-12)
	})
	t.Run("decays to 1 + 0.1/e at 90 days", func(t *testing.T) {
		assert.InDelta(t, 1+0.1/math.E, recency(testNow.Add(-90*24*time.Hour), testNow), 1e-12)
	})
	t.Run("treats a future update as age zero", func(t *testing.T) {
		assert.InDelta(t, 1.1, recency(testNow.Add(time.Hour), testNow), 1e-12)
	})
}

func TestIndex_Search_size(t *testing.T) {
	if testing.Short() {
		t.Skip("size check skipped with -short")
	}
	var pages []*wiki.Page
	for n := range 2000 {
		body := fmt.Sprintf("page %d topic%d alpha beta gamma words for the index test %d", n, n%50, n%7)
		pages = append(pages, newPage(pageID(n+1), fmt.Sprintf("dir%d/page%d", n%20, n), fmt.Sprintf("Page %d", n), body, testNow))
	}
	started := time.Now()
	ix := Build(pages)
	result := runSearch(t, ix, "topic7 alpha", Options{Limit: 20})
	elapsed := time.Since(started)
	assert.Equal(t, 40, result.Total)
	assert.Less(t, elapsed, 5*time.Second)
}

func TestIndex_Search_pathWeight(t *testing.T) {
	pages := []*wiki.Page{
		newPage(pageID(1), "kiwi/a", "", "lorem ipsum", testNow),
		newPage(pageID(2), "b", "", "kiwi lorem", testNow),
	}
	// Path tf = 2 / (0.25 + 0.75 * 2 / 1.5) = 1.6 beats body tf = 1 only at path weight 2.0.
	result := runSearch(t, Build(pages), "kiwi", Options{})
	assert.Equal(t, []string{"kiwi/a", "b"}, hitPaths(result))
}

func TestIndex_Search_lengthNormalisation(t *testing.T) {
	pages := []*wiki.Page{
		newPage(pageID(1), "short", "", "alpha", testNow),
		newPage(pageID(2), "long", "", "alpha x y z", testNow),
	}
	result := runSearch(t, Build(pages), "alpha", Options{})
	require.Len(t, result.Hits, 2)
	// N=2, df=2: idf = ln(1 + 0.5 / 2.5) = ln 1.2. Body average length is 2.5 tokens.
	// The short body has 1 token: norm = 0.25 + 0.75 * 1 / 2.5 = 0.55, so tf = 1 / 0.55.
	tf := 1 / 0.55
	want := math.Log(1.2) * tf * 2.2 / (tf + 1.2) * 1.1
	assert.Equal(t, "short", result.Hits[0].Summary.Path)
	assert.InDelta(t, want, result.Hits[0].Score, 1e-9)
}

func TestIndex_Search_phraseBonus(t *testing.T) {
	pages := []*wiki.Page{
		newPage(pageID(1), "pair", "", "a b", testNow),
		newPage(pageID(2), "filler", "", "zzz", testNow),
	}
	ix := Build(pages)
	options := Options{Body: bodiesOf(pages)}
	phrase := runSearch(t, ix, `"a b"`, options)
	words := runSearch(t, ix, "a b", options)
	require.Len(t, phrase.Hits, 1)
	require.Len(t, words.Hits, 1)
	// Each word is in 1 of 2 docs: idf = ln 2. The phrase bonus adds both idfs, times recency 1.1.
	assert.InDelta(t, 2*math.Log(2)*1.1, phrase.Hits[0].Score-words.Hits[0].Score, 1e-9)
}

func TestIndex_Search_prefixExpansion(t *testing.T) {
	var pages []*wiki.Page
	for n := range 60 {
		pages = append(pages, newPage(pageID(n+1), fmt.Sprintf("t%02d", n), "", fmt.Sprintf("dep%02d", n), testNow))
	}
	// dep59 is in two more pages, so it is the most frequent term and survives the 50-term cap.
	pages = append(pages,
		newPage(pageID(61), "x1", "", "dep59", testNow),
		newPage(pageID(62), "x2", "", "dep59", testNow),
	)
	result := runSearch(t, Build(pages), "dep*", Options{Limit: 200})
	// 50 terms expand: dep59 (3 pages) and dep00..dep48 (1 page each) = 52 pages.
	assert.Equal(t, 52, result.Total)
	paths := hitPaths(result)
	assert.Contains(t, paths, "t59")
	assert.NotContains(t, paths, "t49")
}

func TestIndex_Search_notPhrase(t *testing.T) {
	pages := []*wiki.Page{
		newPage(pageID(1), "in-order", "", "x a b", testNow),
		newPage(pageID(2), "reversed", "", "x b a", testNow),
	}
	result := runSearch(t, Build(pages), `x NOT "a b"`, Options{Body: bodiesOf(pages)})
	assert.Equal(t, []string{"reversed"}, hitPaths(result))
}

func TestIndex_Search_tieBreakByPath(t *testing.T) {
	pages := []*wiki.Page{
		newPage(pageID(1), "b-page", "", "same", testNow),
		newPage(pageID(2), "a-page", "", "same", testNow),
	}
	result := runSearch(t, Build(pages), "same", Options{})
	assert.Equal(t, []string{"a-page", "b-page"}, hitPaths(result))
}

func TestIndex_Search_phraseCandidateCap(t *testing.T) {
	var pages []*wiki.Page
	for n := range 8 {
		pages = append(pages, newPage(pageID(n+1), fmt.Sprintf("p%d", n), "", "a b", testNow))
	}
	// With limit 1 at most 1 * 5 candidates are checked for the phrase.
	result := runSearch(t, Build(pages), `"a b"`, Options{Limit: 1, Body: bodiesOf(pages)})
	assert.Equal(t, 5, result.Total)
	assert.Equal(t, []string{"phrase checks limited to the 5 best candidates"}, result.Warnings)
}

func TestIndex_Search_sortTitleFolds(t *testing.T) {
	pages := []*wiki.Page{
		newPage(pageID(1), "b", "Banana", "fruit", testNow),
		newPage(pageID(2), "a", "apple", "fruit", testNow),
	}
	result := runSearch(t, Build(pages), "fruit", Options{Sort: "title"})
	assert.Equal(t, []string{"apple", "Banana"}, hitTitles(result))
}
