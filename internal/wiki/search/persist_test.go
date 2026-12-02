package search

import (
	"bytes"
	"encoding/gob"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/wiki"
)

func TestIndex_Save(t *testing.T) {
	t.Run("round-trips through Load with the same results", func(t *testing.T) {
		ix := Build(corpus())
		ix.Upsert(newPage("wp-0000000000a9", "misc/x", "Extra", "alpha", testNow), FileStat{Size: 4, SHA256: "ab"})
		var buf bytes.Buffer
		require.NoError(t, ix.Save(&buf))
		loaded, err := Load(&buf)
		require.NoError(t, err)
		before := runSearch(t, ix, "scope:local OR alpha OR deploy", Options{Graph: corpusGraph()})
		after := runSearch(t, loaded, "scope:local OR alpha OR deploy", Options{Graph: corpusGraph()})
		assert.Equal(t, hitPaths(before), hitPaths(after))
		assert.Equal(t, before.Total, after.Total)
		file := loaded.Docs[loaded.numbers["wp-0000000000a9"]].File
		assert.Equal(t, int64(4), file.Size)
		assert.Equal(t, "ab", file.SHA256)
	})
	t.Run("compacts once tombstones pass 10 percent", func(t *testing.T) {
		ix := Build(corpus())
		ix.Remove(idNetwork)
		require.NoError(t, ix.Save(&bytes.Buffer{}))
		assert.Len(t, ix.Docs, 2)
		assert.Equal(t, 0, ix.dead)
		_, ok := ix.Terms["switches"]
		assert.False(t, ok)
	})
	t.Run("keeps tombstones at 10 percent or less", func(t *testing.T) {
		var pages []*wiki.Page
		for n := range 20 {
			pages = append(pages, newPage(pageID(n+1), fmt.Sprintf("p%d", n), "", "text", testNow))
		}
		ix := Build(pages)
		ix.Remove(pageID(1))
		require.NoError(t, ix.Save(&bytes.Buffer{}))
		assert.Len(t, ix.Docs, 20)
		assert.Equal(t, 1, ix.dead)
	})
}

func TestLoad(t *testing.T) {
	t.Run("rejects another index version as stale", func(t *testing.T) {
		var buf bytes.Buffer
		older := &Index{Version: 2, Terms: map[string][]Posting{}}
		require.NoError(t, gob.NewEncoder(&buf).Encode(older))
		_, err := Load(&buf)
		assert.ErrorIs(t, err, ErrStale)
	})
	t.Run("rejects bytes that do not decode as stale", func(t *testing.T) {
		_, err := Load(bytes.NewReader([]byte("not a gob at all \x00\xff")))
		assert.ErrorIs(t, err, ErrStale)
	})
	t.Run("rejects postings that point past the docs as stale", func(t *testing.T) {
		ix := Build(corpus())
		ix.Terms["bogus"] = []Posting{{Doc: 99}}
		var buf bytes.Buffer
		require.NoError(t, gob.NewEncoder(&buf).Encode(ix))
		_, err := Load(&buf)
		assert.ErrorIs(t, err, ErrStale)
	})
	t.Run("rebuilds the id lookup and counts", func(t *testing.T) {
		ix := Build(corpus())
		var buf bytes.Buffer
		require.NoError(t, ix.Save(&buf))
		loaded, err := Load(&buf)
		require.NoError(t, err)
		assert.Equal(t, 3, loaded.live)
		assert.Equal(t, int32(1), loaded.numbers[idMeeting])
		assert.InDelta(t, ix.FieldLen[fieldTitle], loaded.FieldLen[fieldTitle], 1e-9)
	})
}

func numberedIndex(n int) *Index {
	pages := make([]*wiki.Page, 0, n)
	for i := range n {
		pages = append(pages, newPage(pageID(i+1), fmt.Sprintf("p%d", i), "", "text", testNow))
	}
	return Build(pages)
}

func TestIndex_Save_compactionRenumbers(t *testing.T) {
	t.Run("searches after a compacting Save find the renumbered pages", func(t *testing.T) {
		ix := Build(corpus())
		ix.Remove(idDeploy)
		var buf bytes.Buffer
		require.NoError(t, ix.Save(&buf))
		require.Len(t, ix.Docs, 2)
		assert.Equal(t, int32(0), ix.numbers[idMeeting])
		assert.Equal(t, int32(1), ix.numbers[idNetwork])
		loaded, err := Load(&buf)
		require.NoError(t, err)
		for _, searched := range []*Index{ix, loaded} {
			assert.Equal(t, []string{"notes/meeting"}, hitPaths(runSearch(t, searched, "discuss", Options{})))
			assert.Equal(t, []string{"notes/meeting"}, hitPaths(runSearch(t, searched, "deploy", Options{})))
			assert.Equal(t, []string{"infra/net"}, hitPaths(runSearch(t, searched, "routers", Options{})))
			assert.Empty(t, runSearch(t, searched, "guide", Options{}).Hits)
		}
	})
}

func TestIndex_Save_compactionBoundary(t *testing.T) {
	t.Run("keeps tombstones at exactly 10 percent", func(t *testing.T) {
		ix := numberedIndex(20)
		ix.Remove(pageID(1))
		ix.Remove(pageID(2))
		require.NoError(t, ix.Save(&bytes.Buffer{}))
		assert.Len(t, ix.Docs, 20)
		assert.Equal(t, 2, ix.dead)
	})
	t.Run("compacts one tombstone past 10 percent", func(t *testing.T) {
		ix := numberedIndex(20)
		ix.Remove(pageID(1))
		ix.Remove(pageID(2))
		ix.Remove(pageID(3))
		require.NoError(t, ix.Save(&bytes.Buffer{}))
		assert.Len(t, ix.Docs, 17)
		assert.Equal(t, 0, ix.dead)
	})
}
