package search

import (
	"encoding/gob"
	"errors"
	"fmt"
	"io"
)

// ErrStale is returned by Load for an index of another version, or one that does
// not decode. The caller rebuilds the index from the pages.
var ErrStale = errors.New("search index is stale")

// compactAbove is the tombstone share of the docs past which Save compacts.
const compactAbove = 10

// Load reads an index written by Save. It returns ErrStale for another version
// or bytes that do not decode to a valid index.
func Load(r io.Reader) (*Index, error) {
	ix := &Index{}
	if err := gob.NewDecoder(r).Decode(ix); err != nil {
		return nil, fmt.Errorf("decoding search index: %w: %w", ErrStale, err)
	}
	if ix.Version != indexVersion || !ix.postingsInRange() {
		return nil, fmt.Errorf("search index version %d: %w", ix.Version, ErrStale)
	}
	if ix.Terms == nil {
		ix.Terms = make(map[string][]Posting)
	}
	ix.reindex()
	return ix, nil
}

// Save writes ix in gob form. It first compacts away tombstones when they pass 10 % of the docs.
func (ix *Index) Save(w io.Writer) error {
	if ix.dead*compactAbove > len(ix.Docs) {
		ix.compact()
	}
	ix.Version = indexVersion
	if err := gob.NewEncoder(w).Encode(ix); err != nil {
		return fmt.Errorf("encoding search index: %w", err)
	}
	return nil
}

func (ix *Index) postingsInRange() bool {
	for _, postings := range ix.Terms {
		for _, posting := range postings {
			if posting.Doc < 0 || int(posting.Doc) >= len(ix.Docs) {
				return false
			}
		}
	}
	return true
}

// compact drops tombstoned docs and their postings, and renumbers the rest densely.
func (ix *Index) compact() {
	renumber := make([]int32, len(ix.Docs))
	docs := make([]Doc, 0, ix.live)
	for num := range ix.Docs {
		if ix.Docs[num].Summary.ID == "" {
			renumber[num] = -1
			continue
		}
		//nolint:gosec // G115: a scope holds at most wiki.MaxPages docs.
		renumber[num] = int32(len(docs))
		docs = append(docs, ix.Docs[num])
	}
	ix.Docs = docs
	for term, postings := range ix.Terms {
		kept := renumberPostings(postings, renumber)
		if len(kept) == 0 {
			delete(ix.Terms, term)
			continue
		}
		ix.Terms[term] = kept
	}
	ix.reindex()
}

func renumberPostings(postings []Posting, renumber []int32) []Posting {
	kept := make([]Posting, 0, len(postings))
	for _, posting := range postings {
		if num := renumber[posting.Doc]; num >= 0 {
			posting.Doc = num
			kept = append(kept, posting)
		}
	}
	return kept
}

// reindex rebuilds the id lookup, the live and dead counts and the field averages from the docs.
func (ix *Index) reindex() {
	ix.numbers = make(map[string]int32, len(ix.Docs))
	ix.live, ix.dead = 0, 0
	var sums [fieldCount]float64
	for num := range ix.Docs {
		doc := &ix.Docs[num]
		if doc.Summary.ID == "" {
			ix.dead++
			continue
		}
		ix.numbers[doc.Summary.ID] = int32(num)
		ix.live++
		for field, length := range doc.Len {
			sums[field] += float64(length)
		}
	}
	ix.FieldLen = [fieldCount]float64{}
	if ix.live == 0 {
		return
	}
	for field, sum := range sums {
		ix.FieldLen[field] = sum / float64(ix.live)
	}
}
