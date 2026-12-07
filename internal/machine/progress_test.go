package machine

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/envscope"
	"github.com/bobcob7/workspaces/internal/workspace"
)

func TestProgress_Check(t *testing.T) {
	t.Run("accepts steps and short text", func(t *testing.T) {
		p := Progress{Name: "build auth", Total: 5, Done: 2, Note: "writing tests"}
		assert.NoError(t, p.Check())
	})
	t.Run("accepts the edges of every rule", func(t *testing.T) {
		assert.NoError(t, (&Progress{Total: 3, Done: 3}).Check())
		assert.NoError(t, (&Progress{Total: MaxProgressStep, Done: MaxProgressStep}).Check())
		assert.NoError(t, (&Progress{}).Check())
		assert.NoError(t, (&Progress{Name: strings.Repeat("x", MaxProgressName)}).Check())
		assert.NoError(t, (&Progress{Note: strings.Repeat("x", MaxProgressNote)}).Check())
	})
	t.Run("refuses done above total", func(t *testing.T) {
		err := (&Progress{Total: 2, Done: 3}).Check()
		require.ErrorIs(t, err, ErrProgressInvalid)
		require.ErrorContains(t, err, "more than total")
	})
	t.Run("refuses negative and oversized steps", func(t *testing.T) {
		err := (&Progress{Total: -1}).Check()
		require.ErrorIs(t, err, ErrProgressInvalid)
		require.ErrorContains(t, err, "total -1")
		err = (&Progress{Total: MaxProgressStep + 1}).Check()
		require.ErrorIs(t, err, ErrProgressInvalid)
		require.ErrorContains(t, err, "must be 0 to")
		err = (&Progress{Total: 1, Done: -1}).Check()
		require.ErrorIs(t, err, ErrProgressInvalid)
		require.ErrorContains(t, err, "negative")
	})
	t.Run("refuses a name or note over its length", func(t *testing.T) {
		err := (&Progress{Name: strings.Repeat("x", MaxProgressName+1)}).Check()
		require.ErrorIs(t, err, ErrProgressInvalid)
		require.ErrorContains(t, err, "name is over")
		err = (&Progress{Note: strings.Repeat("x", MaxProgressNote+1)}).Check()
		require.ErrorIs(t, err, ErrProgressInvalid)
		require.ErrorContains(t, err, "note is over")
	})
	t.Run("refuses a multi-line name and note", func(t *testing.T) {
		err := (&Progress{Name: "a\nb"}).Check()
		require.ErrorIs(t, err, ErrProgressInvalid)
		require.ErrorContains(t, err, "name must be one line")
		err = (&Progress{Note: "a\tb"}).Check()
		require.ErrorIs(t, err, ErrProgressInvalid)
		require.ErrorContains(t, err, "note must be one line")
	})
}

func TestStore_WriteProgress(t *testing.T) {
	t.Run("round-trips a record", func(t *testing.T) {
		store := NewStore(t.TempDir())
		when := testTime()
		require.NoError(t, store.WriteProgress("boss", "plan", &Progress{Name: "plan", Total: 4, Done: 1, Note: "n", UpdatedAt: when}))
		got, err := store.ReadProgress("boss", "plan")
		require.NoError(t, err)
		require.NotNil(t, got)
		assert.Equal(t, Progress{Version: FormatVersion, Name: "plan", Total: 4, Done: 1, Note: "n", UpdatedAt: when}, *got)
	})
	t.Run("a missing record reads as nil", func(t *testing.T) {
		got, err := NewStore(t.TempDir()).ReadProgress("boss", "plan")
		require.NoError(t, err)
		assert.Nil(t, got)
	})
	t.Run("refuses an id that is a path", func(t *testing.T) {
		_, err := NewStore(t.TempDir()).ReadProgress("boss", "../x")
		assert.ErrorIs(t, err, ErrInvalid)
	})
	t.Run("refuses a hand-edited record that fails Check, naming the path", func(t *testing.T) {
		for name, body := range map[string]string{
			"control characters": "version = 1\nname = \"a\\u0007b\"\n",
			"a huge note":        "version = 1\nnote = \"" + strings.Repeat("x", MaxProgressNote+1) + "\"\n",
			"negative steps":     "version = 1\ntotal = -3\n",
			"overflowing steps":  "version = 1\ntotal = 99999999999999999999\n",
			"done above total":   "version = 1\ntotal = 1\ndone = 2\n",
		} {
			t.Run(name, func(t *testing.T) {
				store := NewStore(t.TempDir())
				require.NoError(t, store.WriteProgress("boss", "plan", &Progress{Total: 1}))
				path := filepath.Join(store.Dir("boss", "plan"), progressFile)
				require.NoError(t, os.WriteFile(path, []byte(body), 0o600))
				got, err := store.ReadProgress("boss", "plan")
				assert.Nil(t, got)
				require.ErrorIs(t, err, ErrInvalid)
				assert.ErrorContains(t, err, path)
			})
		}
	})
}

func TestStore_ReadProgressOf(t *testing.T) {
	t.Run("leaves out ids with no record", func(t *testing.T) {
		store := NewStore(t.TempDir())
		require.NoError(t, store.WriteProgress("boss", "a", &Progress{Total: 1}))
		got, err := store.ReadProgressOf("boss", []string{"a", "b"})
		require.NoError(t, err)
		assert.Len(t, got, 1)
		assert.Contains(t, got, "a")
	})
}

func progressList() []workspace.Workspace {
	return []workspace.Workspace{
		{ID: "boss"},
		{ID: "plan", Parent: "boss"},
		{ID: "a", Parent: "plan"},
		{ID: "b", Parent: "plan"},
		{ID: "a1", Parent: "a"},
		{ID: "other", Parent: "boss"},
	}
}

func TestProgressTree(t *testing.T) {
	t.Run("sums own steps and descendants' up the tree", func(t *testing.T) {
		tree := ProgressTree(progressList(), "plan", map[string]*Progress{
			"plan":  {Total: 4, Done: 1},
			"a":     {Total: 3, Done: 3},
			"a1":    {Total: 2, Done: 1},
			"other": {Total: 9, Done: 9},
		}, nil, nil)
		assert.Equal(t, Rollup{Total: 9, Done: 5}, tree.Rollup)
		require.Len(t, tree.Children, 2)
		assert.Equal(t, "a", tree.Children[0].ID)
		assert.Equal(t, Rollup{Total: 5, Done: 4}, tree.Children[0].Rollup)
	})
	t.Run("a workspace with no record passes its children's steps up", func(t *testing.T) {
		tree := ProgressTree(progressList(), "plan", map[string]*Progress{"a1": {Total: 2, Done: 2}}, nil, nil)
		assert.Nil(t, tree.Progress)
		assert.Equal(t, Rollup{Total: 2, Done: 2}, tree.Rollup)
	})
	t.Run("a finished child with no record counts as one step, done only if it passed", func(t *testing.T) {
		tree := ProgressTree(progressList(), "plan", nil, map[string]Outcome{"a": OutcomePass, "b": OutcomeFail}, nil)
		assert.Equal(t, Rollup{Total: 2, Done: 1}, tree.Rollup)
	})
	t.Run("a declared record wins over the implicit step", func(t *testing.T) {
		tree := ProgressTree(progressList(), "plan", map[string]*Progress{"a": {Total: 3, Done: 1}}, map[string]Outcome{"a": OutcomePass}, nil)
		assert.Equal(t, Rollup{Total: 3, Done: 1}, tree.Rollup)
	})
	t.Run("ends at a cycle in parents", func(t *testing.T) {
		list := []workspace.Workspace{{ID: "x", Parent: "y"}, {ID: "y", Parent: "x"}}
		tree := ProgressTree(list, "x", nil, nil, nil)
		assert.Equal(t, []string{"x", "y"}, tree.IDs())
	})
}

func TestRollup_Fraction(t *testing.T) {
	t.Run("is false with no steps", func(t *testing.T) {
		_, ok := Rollup{}.Fraction()
		assert.False(t, ok)
	})
	t.Run("is done over total", func(t *testing.T) {
		f, ok := Rollup{Total: 4, Done: 1}.Fraction()
		assert.True(t, ok)
		assert.InDelta(t, 0.25, f, 0.0001)
	})
}

func TestProgress_Complete(t *testing.T) {
	t.Run("finishes the declared steps", func(t *testing.T) {
		p := Progress{Total: 4, Done: 3}
		assert.True(t, p.Complete())
		assert.Equal(t, 4, p.Done)
	})
	t.Run("leaves a record with no steps or all done alone", func(t *testing.T) {
		assert.False(t, (&Progress{}).Complete())
		assert.False(t, (&Progress{Total: 2, Done: 2}).Complete())
	})
}

func TestProgressNode_AddRemote(t *testing.T) {
	t.Run("adds to the parent and every ancestor", func(t *testing.T) {
		root := &ProgressNode{ID: "plan", Rollup: Rollup{Total: 3, Done: 1}, Children: []*ProgressNode{
			{ID: "a", Rollup: Rollup{Total: 2, Done: 1}, Children: []*ProgressNode{
				{ID: "a1", Rollup: Rollup{Total: 1}},
			}},
		}}
		require.True(t, root.AddRemote("a1", Rollup{Total: 2, Done: 1}))
		assert.Equal(t, Rollup{Total: 5, Done: 2}, root.Rollup)
		assert.Equal(t, Rollup{Total: 4, Done: 2}, root.Children[0].Rollup)
		assert.Equal(t, Rollup{Total: 3, Done: 1}, root.Children[0].Children[0].Rollup)
	})
	t.Run("reports false for an unknown parent", func(t *testing.T) {
		root := &ProgressNode{ID: "plan", Rollup: Rollup{Total: 3, Done: 1}}
		assert.False(t, root.AddRemote("zz", Rollup{Total: 2, Done: 1}))
		assert.Equal(t, Rollup{Total: 3, Done: 1}, root.Rollup)
	})
	t.Run("leaves other branches alone", func(t *testing.T) {
		root := &ProgressNode{ID: "plan", Children: []*ProgressNode{
			{ID: "a"},
			{ID: "b"},
		}}
		require.True(t, root.AddRemote("a", Rollup{Total: 2, Done: 1}))
		assert.Equal(t, Rollup{Total: 2, Done: 1}, root.Rollup)
		assert.Equal(t, Rollup{Total: 2, Done: 1}, root.Children[0].Rollup)
		assert.Equal(t, Rollup{}, root.Children[1].Rollup)
	})
}

func TestRemoved_Steps(t *testing.T) {
	t.Run("keeps the done steps as both total and done", func(t *testing.T) {
		assert.Equal(t, Rollup{Total: 4, Done: 4, Retained: 4}, (&Removed{Progress: &Progress{Total: 4, Done: 4}}).Steps())
		assert.Equal(t, Rollup{Total: 2, Done: 2, Retained: 2}, (&Removed{Progress: &Progress{Total: 4, Done: 2}}).Steps())
	})
	t.Run("counts a child with no record as one step, done only if it passed", func(t *testing.T) {
		assert.Equal(t, Rollup{Total: 1, Done: 1, Retained: 1}, (&Removed{Outcome: OutcomePass}).Steps())
		assert.Equal(t, Rollup{}, (&Removed{Outcome: OutcomeFail}).Steps())
	})
	t.Run("keeps nothing once forgotten", func(t *testing.T) {
		assert.Equal(t, Rollup{}, (&Removed{Progress: &Progress{Total: 4, Done: 4}, Forgotten: true}).Steps())
	})
}

// writeRaw writes body as the progress record of child under boss, for
// records that Store can't write itself.
func writeRaw(t *testing.T, store *Store, child, body string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(store.Dir("boss", child), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(store.Dir("boss", child), progressFile), []byte(body), 0o600))
}

func removedIDs(removed []Removed) []string {
	ids := make([]string, 0, len(removed))
	for i := range removed {
		ids = append(ids, removed[i].ID)
	}
	return ids
}

func TestStore_RemovedUnder(t *testing.T) {
	t.Run("lists removed workspaces in name order, ignoring live ones, remote and dot directories", func(t *testing.T) {
		store := NewStore(t.TempDir())
		require.NoError(t, store.WriteProgress("boss", "a", &Progress{Total: 1}))
		require.NoError(t, store.WriteProgress("boss", "b", &Progress{Total: 1, Ancestors: []string{"boss"}}))
		require.NoError(t, store.WriteProgress("boss", "c", &Progress{Total: 1, Ancestors: []string{"boss"}}))
		writeRaw(t, store, "remote", "version = 1\nancestors = [\"boss\"]\n")
		writeRaw(t, store, ".tmp", "version = 1\nancestors = [\"boss\"]\n")
		removed, skipped, truncated, err := store.RemovedUnder("boss", map[string]bool{"a": true})
		require.NoError(t, err)
		assert.False(t, truncated)
		assert.Empty(t, skipped)
		assert.Equal(t, []string{"b", "c"}, removedIDs(removed))
	})
	t.Run("takes ancestors from progress first, then result, then spawn", func(t *testing.T) {
		store := NewStore(t.TempDir())
		when := testTime()
		require.NoError(t, store.WriteProgress("boss", "b", &Progress{Total: 4, Done: 3, Ancestors: []string{"plan", "boss"}, UpdatedAt: when}))
		require.NoError(t, store.WriteResult("boss", "b", &Result{Verdict: "PASS", Ancestors: []string{"other"}, RecordedAt: when}, nil))
		require.NoError(t, store.WriteResult("boss", "c", &Result{Verdict: "PASS", Ancestors: []string{"x"}, RecordedAt: when}, nil))
		require.NoError(t, store.WriteSpawn("boss", "c", &Spawn{Role: "impl", Ancestors: []string{"y"}, SpawnedAt: when}))
		require.NoError(t, store.WriteSpawn("boss", "d", &Spawn{Role: "impl", Ancestors: []string{"plan", "boss"}, SpawnedAt: when}))
		removed, skipped, _, err := store.RemovedUnder("boss", nil)
		require.NoError(t, err)
		assert.Empty(t, skipped)
		require.Len(t, removed, 3)
		assert.NotNil(t, removed[0].Progress)
		got := map[string][]string{}
		for i := range removed {
			got[removed[i].ID] = removed[i].Ancestors
		}
		assert.Equal(t, map[string][]string{"b": {"plan", "boss"}, "c": {"x"}, "d": {"plan", "boss"}}, got)
	})
	t.Run("skips a workspace whose records don't parse, fail Check, or have no ancestors", func(t *testing.T) {
		store := NewStore(t.TempDir())
		writeRaw(t, store, "d", "version = 1\ntotal = [\n")
		require.NoError(t, store.WriteProgress("boss", "e", &Progress{Total: 1}))
		writeRaw(t, store, "h", "version = 1\ntotal = 1\ndone = 2\nancestors = [\"boss\"]\n")
		removed, skipped, _, err := store.RemovedUnder("boss", nil)
		require.NoError(t, err)
		assert.Empty(t, removed)
		assert.Equal(t, []string{"d", "e", "h"}, skipped)
	})
	t.Run("counts forgotten.toml only when it is not older than the records", func(t *testing.T) {
		store := NewStore(t.TempDir())
		when := testTime()
		before := when.Add(-time.Hour)
		require.NoError(t, store.WriteProgress("boss", "f1", &Progress{Total: 2, Done: 2, Ancestors: []string{"boss"}, UpdatedAt: before}))
		require.NoError(t, store.WriteForgotten("boss", "f1", &Forgotten{ForgottenAt: when, By: "boss"}))
		require.NoError(t, store.WriteProgress("boss", "f2", &Progress{Total: 2, Done: 2, Ancestors: []string{"boss"}, UpdatedAt: when}))
		require.NoError(t, store.WriteForgotten("boss", "f2", &Forgotten{ForgottenAt: before, By: "boss"}))
		require.NoError(t, store.WriteProgress("boss", "f3", &Progress{Total: 2, Done: 2, Ancestors: []string{"boss"}, UpdatedAt: when}))
		require.NoError(t, store.WriteForgotten("boss", "f3", &Forgotten{ForgottenAt: when, By: "boss"}))
		// g1: a result newer than the forget undoes it, even with an older progress.
		require.NoError(t, store.WriteProgress("boss", "g1", &Progress{Total: 2, Done: 2, Ancestors: []string{"boss"}, UpdatedAt: before}))
		require.NoError(t, store.WriteResult("boss", "g1", &Result{Verdict: "PASS", RecordedAt: when.Add(time.Minute)}, nil))
		require.NoError(t, store.WriteForgotten("boss", "g1", &Forgotten{ForgottenAt: when, By: "boss"}))
		// g2: a forget newer than both an older progress and an older result stands.
		require.NoError(t, store.WriteProgress("boss", "g2", &Progress{Total: 2, Done: 2, Ancestors: []string{"boss"}, UpdatedAt: before}))
		require.NoError(t, store.WriteResult("boss", "g2", &Result{Verdict: "PASS", RecordedAt: before}, nil))
		require.NoError(t, store.WriteForgotten("boss", "g2", &Forgotten{ForgottenAt: when, By: "boss"}))
		removed, _, _, err := store.RemovedUnder("boss", nil)
		require.NoError(t, err)
		require.Len(t, removed, 5)
		assert.True(t, removed[0].Forgotten)
		assert.False(t, removed[1].Forgotten)
		assert.True(t, removed[2].Forgotten)
		assert.False(t, removed[3].Forgotten, "a result newer than forgotten.toml undoes the forget")
		assert.True(t, removed[4].Forgotten, "an older result does not undo a forget newer than both records")
	})
	t.Run("cuts ancestors at MaxAncestors", func(t *testing.T) {
		store := NewStore(t.TempDir())
		ancestors := make([]string, 0, MaxAncestors+1)
		for i := range MaxAncestors + 1 {
			ancestors = append(ancestors, fmt.Sprintf("a%d", i))
		}
		require.NoError(t, store.WriteProgress("boss", "deep", &Progress{Total: 1, Ancestors: ancestors}))
		removed, _, _, err := store.RemovedUnder("boss", nil)
		require.NoError(t, err)
		require.Len(t, removed, 1)
		assert.Equal(t, ancestors[:MaxAncestors], removed[0].Ancestors)
	})
	t.Run("reports truncation past MaxRemoved", func(t *testing.T) {
		store := NewStore(t.TempDir())
		for i := range MaxRemoved + 1 {
			require.NoError(t, os.MkdirAll(store.Dir("boss", fmt.Sprintf("w%05d", i)), 0o700))
		}
		removed, skipped, truncated, err := store.RemovedUnder("boss", nil)
		require.NoError(t, err)
		assert.True(t, truncated)
		assert.Empty(t, removed)
		assert.Len(t, skipped, MaxRemoved)
	})
	t.Run("a missing machine directory is no error", func(t *testing.T) {
		removed, skipped, truncated, err := NewStore(t.TempDir()).RemovedUnder("boss", nil)
		require.NoError(t, err)
		assert.Empty(t, removed)
		assert.Empty(t, skipped)
		assert.False(t, truncated)
	})
}

func TestStore_RemoveForgotten(t *testing.T) {
	t.Run("removes forgotten.toml, and a missing file is fine", func(t *testing.T) {
		store := NewStore(t.TempDir())
		require.NoError(t, store.WriteForgotten("boss", "a", &Forgotten{ForgottenAt: testTime()}))
		require.NoError(t, store.RemoveForgotten("boss", "a"))
		_, err := os.Stat(filepath.Join(store.Dir("boss", "a"), forgottenFile))
		require.ErrorIs(t, err, os.ErrNotExist)
		assert.NoError(t, store.RemoveForgotten("boss", "a"))
	})
}

func TestStore_WriteForgotten(t *testing.T) {
	t.Run("writes forgotten.toml with version 1, whatever version the caller set", func(t *testing.T) {
		store := NewStore(t.TempDir())
		require.NoError(t, store.WriteForgotten("boss", "a", &Forgotten{Version: 0, ForgottenAt: testTime(), By: "boss"}))
		raw, err := os.ReadFile(filepath.Join(store.Dir("boss", "a"), forgottenFile))
		require.NoError(t, err)
		assert.Contains(t, string(raw), "version = 1\n")
	})
}

// nodeByID is the node with id in the tree under n, or nil.
func nodeByID(n *ProgressNode, id string) *ProgressNode {
	if n.ID == id {
		return n
	}
	for _, c := range n.Children {
		if found := nodeByID(c, id); found != nil {
			return found
		}
	}
	return nil
}

func TestProgressTree_removed(t *testing.T) {
	// o has live children c1 to c3; c4 is a removed child of o.
	family := func() []workspace.Workspace {
		return []workspace.Workspace{{ID: "o"}, {ID: "c1", Parent: "o"}, {ID: "c2", Parent: "o"}, {ID: "c3", Parent: "o"}}
	}
	t.Run("keeps a finished child's steps as the live tree counts them", func(t *testing.T) {
		live := ProgressTree(append(family(), workspace.Workspace{ID: "c4", Parent: "o"}), "o", map[string]*Progress{
			"c1": {Total: 4, Done: 4}, "c2": {Total: 4, Done: 4}, "c3": {Total: 4, Done: 4}, "c4": {Total: 4, Done: 4},
		}, nil, nil)
		assert.Equal(t, Rollup{Total: 16, Done: 16}, live.Rollup)
		tree := ProgressTree(family(), "o", map[string]*Progress{
			"c1": {Total: 4, Done: 4}, "c2": {Total: 4, Done: 4}, "c3": {Total: 4, Done: 4},
		}, nil, []Removed{{ID: "c4", Ancestors: []string{"o"}, Progress: &Progress{Total: 4, Done: 4}}})
		assert.Equal(t, Rollup{Total: 16, Done: 16, Retained: 4}, tree.Rollup)
	})
	t.Run("a child removed before it finished keeps its done steps and drops the rest", func(t *testing.T) {
		live := ProgressTree(append(family(), workspace.Workspace{ID: "c4", Parent: "o"}), "o", map[string]*Progress{
			"c1": {Total: 4, Done: 2}, "c2": {Total: 4, Done: 2}, "c3": {Total: 4, Done: 2}, "c4": {Total: 4, Done: 2},
		}, nil, nil)
		assert.Equal(t, Rollup{Total: 16, Done: 8}, live.Rollup)
		tree := ProgressTree(family(), "o", map[string]*Progress{
			"c1": {Total: 4, Done: 2}, "c2": {Total: 4, Done: 2}, "c3": {Total: 4, Done: 2},
		}, nil, []Removed{{ID: "c4", Ancestors: []string{"o"}, Progress: &Progress{Total: 4, Done: 2}}})
		assert.Equal(t, Rollup{Total: 14, Done: 8, Retained: 2}, tree.Rollup)
	})
	t.Run("a removed grandchild attaches to its removed parent", func(t *testing.T) {
		removed := []Removed{
			{ID: "c4", Ancestors: []string{"o"}, Progress: &Progress{Total: 2, Done: 2}},
			{ID: "g", Ancestors: []string{"c4", "o"}, Progress: &Progress{Total: 3, Done: 1}},
		}
		tree := ProgressTree(family(), "o", nil, nil, removed)
		c4 := nodeByID(tree, "c4")
		require.NotNil(t, c4)
		require.Len(t, c4.Children, 1)
		assert.Equal(t, "g", c4.Children[0].ID)
		assert.Equal(t, Rollup{Total: 3, Done: 3, Retained: 3}, tree.Rollup)
	})
	t.Run("a removed child attaches to the next ancestor that is a node", func(t *testing.T) {
		removed := []Removed{{ID: "c4", Ancestors: []string{"gone", "o"}, Progress: &Progress{Total: 2, Done: 2}}}
		tree := ProgressTree(family(), "o", nil, nil, removed)
		require.NotNil(t, nodeByID(tree, "c4"))
		assert.Equal(t, Rollup{Total: 2, Done: 2, Retained: 2}, tree.Rollup)
	})
	t.Run("an id that is live and removed counts once, as live", func(t *testing.T) {
		tree := ProgressTree(family(), "o", map[string]*Progress{"c1": {Total: 4, Done: 4}}, nil,
			[]Removed{{ID: "c1", Ancestors: []string{"o"}, Progress: &Progress{Total: 9, Done: 9}}})
		assert.Equal(t, Rollup{Total: 4, Done: 4}, tree.Rollup)
		assert.Equal(t, []string{"o", "c1", "c2", "c3"}, tree.IDs())
	})
	t.Run("a removed workspace with no known ancestor is left out", func(t *testing.T) {
		removed := []Removed{{ID: "lost", Ancestors: []string{"gone"}, Progress: &Progress{Total: 3, Done: 3}}}
		tree := ProgressTree(family(), "o", nil, nil, removed)
		assert.Equal(t, Rollup{}, tree.Rollup)
		assert.NotContains(t, tree.IDs(), "lost")
	})
	t.Run("marks removed nodes only", func(t *testing.T) {
		tree := ProgressTree(family(), "o", nil, nil, []Removed{{ID: "c4", Ancestors: []string{"o"}, Progress: &Progress{Total: 1, Done: 1}}})
		require.NotNil(t, nodeByID(tree, "c4"))
		assert.True(t, nodeByID(tree, "c4").Removed)
		assert.False(t, nodeByID(tree, "c1").Removed)
		assert.False(t, tree.Removed)
	})
}

func TestRollup_Add_retained(t *testing.T) {
	t.Run("sums retained steps and keeps them within done", func(t *testing.T) {
		assert.Equal(t, Rollup{Total: 8, Done: 6, Retained: 4}, Rollup{Total: 4, Done: 4, Retained: 4}.Add(Rollup{Total: 4, Done: 2}))
		assert.Equal(t, Rollup{Total: 8, Done: 6, Retained: 6}, Rollup{Total: 4, Done: 4, Retained: 4}.Add(Rollup{Total: 4, Done: 2, Retained: 2}))
	})
	t.Run("stays within done at saturation", func(t *testing.T) {
		big := Rollup{Total: envscope.MaxRollupSteps, Done: envscope.MaxRollupSteps, Retained: envscope.MaxRollupSteps}
		assert.Equal(t, big, big.Add(Rollup{Total: 5, Done: 5, Retained: 5}))
	})
}
