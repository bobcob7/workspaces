package envscope

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/lockfile"
)

func newTestRetained(t *testing.T) *RetainedStore {
	t.Helper()
	return NewRetainedStore(t.TempDir())
}

// validRetainedBody is an empty retained.json with pad (whitespace) before the closing brace.
func validRetainedBody(pad string) string {
	return `{"version":1,"seen":[],"retained":[]` + pad + `}`
}

func retainedAt() time.Time {
	return time.Unix(1_800_000_000, 0).UTC()
}

func TestRetainedStore_Load(t *testing.T) {
	t.Parallel()
	t.Run("a missing file is empty", func(t *testing.T) {
		t.Parallel()
		seen, retained, err := newTestRetained(t).Load(t.Context())
		require.NoError(t, err)
		assert.Empty(t, seen)
		assert.Empty(t, retained)
	})
	t.Run("a version other than 1 is ErrRetainedVersion and is left alone", func(t *testing.T) {
		t.Parallel()
		r := newTestRetained(t)
		body := `{"version":2,"seen":[],"retained":[],"future":true}`
		require.NoError(t, os.WriteFile(r.path, []byte(body), 0o600))
		_, _, err := r.Load(t.Context())
		require.ErrorIs(t, err, ErrRetainedVersion)
		data, err := os.ReadFile(r.path)
		require.NoError(t, err)
		assert.Equal(t, body, string(data))
	})
	t.Run("a malformed file is ErrInvalid", func(t *testing.T) {
		t.Parallel()
		bad := map[string]string{
			"not json":         `{`,
			"not an object":    `[]`,
			"unknown key":      `{"version":1,"seen":[],"retained":[],"extra":1}`,
			"data after":       `{"version":1,"seen":[],"retained":[]} {}`,
			"unknown seen key": `{"version":1,"seen":[{"environment":"` + envA + `","workspace":"c-1","done":1,"seen_at":"2026-12-06T10:00:00Z","x":1}],"retained":[]}`,
		}
		for name, body := range bad {
			r := newTestRetained(t)
			require.NoError(t, os.WriteFile(r.path, []byte(body), 0o600), name)
			_, _, err := r.Load(t.Context())
			require.ErrorIs(t, err, ErrInvalid, name)
		}
	})
	t.Run("a file over 1 MiB is ErrInvalid even when it parses", func(t *testing.T) {
		t.Parallel()
		r := newTestRetained(t)
		// Valid JSON, so only the size check can reject it.
		body := validRetainedBody(strings.Repeat(" ", maxRetainedBytes))
		require.Greater(t, len(body), maxRetainedBytes)
		require.NoError(t, os.WriteFile(r.path, []byte(body), 0o600))
		_, _, err := r.Load(t.Context())
		require.ErrorIs(t, err, ErrInvalid)
		assert.ErrorContains(t, err, "is over")
	})
	t.Run("a file of exactly 1 MiB is read", func(t *testing.T) {
		t.Parallel()
		r := newTestRetained(t)
		body := validRetainedBody(strings.Repeat(" ", maxRetainedBytes-len(validRetainedBody(""))))
		require.Len(t, body, maxRetainedBytes)
		require.NoError(t, os.WriteFile(r.path, []byte(body), 0o600))
		_, _, err := r.Load(t.Context())
		require.NoError(t, err)
	})
	t.Run("a file without a version, or with version 0, is ErrRetainedVersion", func(t *testing.T) {
		t.Parallel()
		for _, body := range []string{`{"seen":[],"retained":[]}`, `{"version":0,"seen":[],"retained":[]}`} {
			r := newTestRetained(t)
			require.NoError(t, os.WriteFile(r.path, []byte(body), 0o600), body)
			_, _, err := r.Load(t.Context())
			require.ErrorIs(t, err, ErrRetainedVersion, body)
		}
	})
	t.Run("more than MaxLedgerEntries entries in a list is ErrInvalid", func(t *testing.T) {
		t.Parallel()
		r := newTestRetained(t)
		var b strings.Builder
		b.WriteString(`{"version":1,"seen":[],"retained":[`)
		for i := range MaxLedgerEntries + 1 {
			if i > 0 {
				b.WriteString(",")
			}
			fmt.Fprintf(&b, `{"environment":%q,"workspace":"w-%d","parent":{"environment":"local","workspace":"p"},"done":1,"removed_at":"2026-12-06T10:00:00Z"}`, envA, i)
		}
		b.WriteString(`]}`)
		require.NoError(t, os.WriteFile(r.path, []byte(b.String()), 0o600))
		_, _, err := r.Load(t.Context())
		require.ErrorIs(t, err, ErrInvalid)
	})
	t.Run("a bad id, an out of range done or a duplicate is ErrInvalid", func(t *testing.T) {
		t.Parallel()
		seenAt := `"seen_at":"2026-12-06T10:00:00Z"`
		bad := map[string]string{
			"environment id": `{"environment":"local","workspace":"c-1","done":1,` + seenAt + `}`,
			"workspace id":   `{"environment":"` + envA + `","workspace":"c\u0007","done":1,` + seenAt + `}`,
			"done over cap":  fmt.Sprintf(`{"environment":%q,"workspace":"c-1","done":%d,`, envA, MaxRollupSteps+1) + seenAt + `}`,
			"negative done":  `{"environment":"` + envA + `","workspace":"c-1","done":-1,` + seenAt + `}`,
			"duplicate seen": `{"environment":"` + envA + `","workspace":"c-1","done":1,` + seenAt + `},{"environment":"` + envA + `","workspace":"c-1","done":2,` + seenAt + `}`,
		}
		for name, entry := range bad {
			r := newTestRetained(t)
			body := `{"version":1,"seen":[` + entry + `],"retained":[]}`
			require.NoError(t, os.WriteFile(r.path, []byte(body), 0o600), name)
			_, _, err := r.Load(t.Context())
			require.ErrorIs(t, err, ErrInvalid, name)
		}
	})
	t.Run("a bad retained entry, parent, done or duplicate is ErrInvalid", func(t *testing.T) {
		t.Parallel()
		removedAt := `"removed_at":"2026-12-06T10:00:00Z"`
		parent := `"parent":{"environment":"` + envB + `","workspace":"orch-1"}`
		entry := func(env, ws, parent string, done int) string {
			return fmt.Sprintf(`{"environment":%q,"workspace":%q,%s,"done":%d,%s}`, env, ws, parent, done, removedAt)
		}
		bad := map[string]string{
			"environment id":   entry("local", "c-1", parent, 1),
			"workspace id":     `{"environment":"` + envA + `","workspace":"c\u0007",` + parent + `,"done":1,` + removedAt + `}`,
			"parent env id":    entry(envA, "c-1", `"parent":{"environment":"Bad Env!","workspace":"orch-1"}`, 1),
			"parent workspace": `{"environment":"` + envA + `","workspace":"c-1","parent":{"environment":"` + envB + `","workspace":"c\u0007"},"done":1,` + removedAt + `}`,
			"done over cap":    entry(envA, "c-1", parent, MaxRollupSteps+1),
			"negative done":    entry(envA, "c-1", parent, -1),
			"duplicate":        entry(envA, "c-1", parent, 1) + "," + entry(envA, "c-1", parent, 2),
		}
		for name, e := range bad {
			r := newTestRetained(t)
			body := `{"version":1,"seen":[],"retained":[` + e + `]}`
			require.NoError(t, os.WriteFile(r.path, []byte(body), 0o600), name)
			_, _, err := r.Load(t.Context())
			require.ErrorIs(t, err, ErrInvalid, name)
		}
	})
	t.Run("a retained parent on the local environment is accepted", func(t *testing.T) {
		t.Parallel()
		r := newTestRetained(t)
		require.NoError(t, r.See(t.Context(), envA, "c-1", 3, retainedAt()))
		require.NoError(t, r.Drop(t.Context(), envA, "c-1", &Parent{Environment: Local, Workspace: "orch-1"}, true, retainedAt()))
		_, retained, err := r.Load(t.Context())
		require.NoError(t, err)
		require.Len(t, retained, 1)
	})
}

func TestRetainedStore_See(t *testing.T) {
	t.Parallel()
	t.Run("records the done steps of a child", func(t *testing.T) {
		t.Parallel()
		r := newTestRetained(t)
		require.NoError(t, r.See(t.Context(), envA, "c-1", 3, retainedAt()))
		seen, _, err := r.Load(t.Context())
		require.NoError(t, err)
		assert.Equal(t, []Seen{{Environment: envA, Workspace: "c-1", Done: 3, SeenAt: retainedAt()}}, seen)
	})
	t.Run("replaces the done steps of the same child", func(t *testing.T) {
		t.Parallel()
		r := newTestRetained(t)
		require.NoError(t, r.See(t.Context(), envA, "c-1", 1, retainedAt()))
		require.NoError(t, r.See(t.Context(), envA, "c-1", 4, retainedAt().Add(time.Minute)))
		seen, _, err := r.Load(t.Context())
		require.NoError(t, err)
		require.Len(t, seen, 1)
		assert.Equal(t, 4, seen[0].Done)
	})
	t.Run("the same done steps write nothing", func(t *testing.T) {
		t.Parallel()
		r := newTestRetained(t)
		require.NoError(t, r.See(t.Context(), envA, "c-1", 3, retainedAt()))
		old := time.Unix(1_600_000_000, 0)
		require.NoError(t, os.Chtimes(r.path, old, old))
		require.NoError(t, r.See(t.Context(), envA, "c-1", 3, retainedAt().Add(time.Minute)))
		info, err := os.Stat(r.path)
		require.NoError(t, err)
		assert.Equal(t, old.Unix(), info.ModTime().Unix())
	})
	t.Run("a file of another version is refused and not rewritten", func(t *testing.T) {
		t.Parallel()
		r := newTestRetained(t)
		body := `{"version":2,"seen":[],"retained":[]}`
		require.NoError(t, os.WriteFile(r.path, []byte(body), 0o600))
		require.ErrorIs(t, r.See(t.Context(), envA, "c-1", 3, retainedAt()), ErrRetainedVersion)
		data, err := os.ReadFile(r.path)
		require.NoError(t, err)
		assert.Equal(t, body, string(data))
	})
	t.Run("an invalid child is refused", func(t *testing.T) {
		t.Parallel()
		r := newTestRetained(t)
		require.ErrorIs(t, r.See(t.Context(), "local", "c-1", 1, retainedAt()), ErrInvalid)
		require.ErrorIs(t, r.See(t.Context(), envA, "c-1", MaxRollupSteps+1, retainedAt()), ErrInvalid)
		_, err := os.Stat(r.path)
		assert.ErrorIs(t, err, os.ErrNotExist)
	})
	t.Run("a new child past MaxLedgerEntries is refused", func(t *testing.T) {
		t.Parallel()
		r := newTestRetained(t)
		var b strings.Builder
		b.WriteString(`{"version":1,"seen":[`)
		for i := range MaxLedgerEntries {
			if i > 0 {
				b.WriteString(",")
			}
			fmt.Fprintf(&b, `{"environment":%q,"workspace":"w-%d","done":1,"seen_at":"2026-12-06T10:00:00Z"}`, envA, i)
		}
		b.WriteString(`],"retained":[]}`)
		require.NoError(t, os.WriteFile(r.path, []byte(b.String()), 0o600))
		require.ErrorIs(t, r.See(t.Context(), envA, "one-more", 1, retainedAt()), ErrInvalid)
	})
}

func TestRetainedStore_Drop(t *testing.T) {
	t.Parallel()
	parent := &Parent{Environment: envB, Workspace: "orch-1"}
	t.Run("a dropped child with done steps is retained under its parent", func(t *testing.T) {
		t.Parallel()
		r := newTestRetained(t)
		require.NoError(t, r.See(t.Context(), envA, "c-1", 3, retainedAt()))
		require.NoError(t, r.Drop(t.Context(), envA, "c-1", parent, true, retainedAt().Add(time.Minute)))
		seen, retained, err := r.Load(t.Context())
		require.NoError(t, err)
		assert.Empty(t, seen)
		assert.Equal(t, []RetainedEntry{{
			Environment: envA, Workspace: "c-1", Parent: *parent, Done: 3, RemovedAt: retainedAt().Add(time.Minute),
		}}, retained)
	})
	t.Run("without retain the seen child is forgotten and nothing is kept", func(t *testing.T) {
		t.Parallel()
		r := newTestRetained(t)
		require.NoError(t, r.See(t.Context(), envA, "c-1", 3, retainedAt()))
		require.NoError(t, r.Drop(t.Context(), envA, "c-1", parent, false, retainedAt()))
		seen, retained, err := r.Load(t.Context())
		require.NoError(t, err)
		assert.Empty(t, seen)
		assert.Empty(t, retained)
	})
	t.Run("a child without a parent is not retained", func(t *testing.T) {
		t.Parallel()
		r := newTestRetained(t)
		require.NoError(t, r.See(t.Context(), envA, "c-1", 3, retainedAt()))
		require.NoError(t, r.Drop(t.Context(), envA, "c-1", nil, true, retainedAt()))
		_, retained, err := r.Load(t.Context())
		require.NoError(t, err)
		assert.Empty(t, retained)
	})
	t.Run("a child whose last seen done is zero is not retained", func(t *testing.T) {
		t.Parallel()
		r := newTestRetained(t)
		require.NoError(t, r.See(t.Context(), envA, "c-1", 0, retainedAt()))
		require.NoError(t, r.Drop(t.Context(), envA, "c-1", parent, true, retainedAt()))
		_, retained, err := r.Load(t.Context())
		require.NoError(t, err)
		assert.Empty(t, retained)
	})
	t.Run("a child never seen is not retained", func(t *testing.T) {
		t.Parallel()
		r := newTestRetained(t)
		require.NoError(t, r.Drop(t.Context(), envA, "c-1", parent, true, retainedAt()))
		_, err := os.Stat(r.path)
		assert.ErrorIs(t, err, os.ErrNotExist)
	})
	t.Run("dropping the same child again replaces its retained entry", func(t *testing.T) {
		t.Parallel()
		r := newTestRetained(t)
		require.NoError(t, r.See(t.Context(), envA, "c-1", 2, retainedAt()))
		require.NoError(t, r.Drop(t.Context(), envA, "c-1", parent, true, retainedAt()))
		require.NoError(t, r.See(t.Context(), envA, "c-1", 5, retainedAt()))
		require.NoError(t, r.Drop(t.Context(), envA, "c-1", parent, true, retainedAt()))
		_, retained, err := r.Load(t.Context())
		require.NoError(t, err)
		require.Len(t, retained, 1)
		assert.Equal(t, 5, retained[0].Done)
	})
}

func TestRetainedStore_Forget(t *testing.T) {
	t.Parallel()
	t.Run("deletes only the retained entries under the given parents and counts them", func(t *testing.T) {
		t.Parallel()
		r := newTestRetained(t)
		under := &Parent{Environment: Local, Workspace: "orch-1"}
		deeper := &Parent{Environment: envB, Workspace: "plan-2"}
		other := &Parent{Environment: Local, Workspace: "orch-2"}
		sameNameElsewhere := &Parent{Environment: envB, Workspace: "orch-1"}
		for _, c := range []struct {
			ws     string
			parent *Parent
		}{{"c-1", under}, {"c-2", deeper}, {"c-3", other}, {"c-4", sameNameElsewhere}} {
			require.NoError(t, r.See(t.Context(), envA, c.ws, 2, retainedAt()))
			require.NoError(t, r.Drop(t.Context(), envA, c.ws, c.parent, true, retainedAt()))
		}
		n, err := r.Forget(t.Context(), Local, []string{"orch-1", "plan-9"})
		require.NoError(t, err)
		assert.Equal(t, 1, n)
		_, retained, err := r.Load(t.Context())
		require.NoError(t, err)
		require.Len(t, retained, 3)
		assert.Equal(t, "c-2", retained[0].Workspace)
		assert.Equal(t, "c-3", retained[1].Workspace)
		assert.Equal(t, "c-4", retained[2].Workspace)
	})
	t.Run("nothing matching writes nothing and counts zero", func(t *testing.T) {
		t.Parallel()
		r := newTestRetained(t)
		n, err := r.Forget(t.Context(), Local, []string{"orch-1"})
		require.NoError(t, err)
		assert.Equal(t, 0, n)
		_, err = os.Stat(filepath.Join(filepath.Dir(r.path), retainedName))
		assert.ErrorIs(t, err, os.ErrNotExist)
	})
	t.Run("a file of another version is refused", func(t *testing.T) {
		t.Parallel()
		r := newTestRetained(t)
		require.NoError(t, os.WriteFile(r.path, []byte(`{"version":3}`), 0o600))
		_, err := r.Forget(t.Context(), Local, []string{"orch-1"})
		require.ErrorIs(t, err, ErrRetainedVersion)
	})
}

func TestRetainedOf(t *testing.T) {
	t.Parallel()
	t.Run("is the retained store in the ledger's directory", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		r := RetainedOf(NewLedger(dir))
		assert.Equal(t, filepath.Join(dir, retainedName), r.path)
		assert.Equal(t, filepath.Join(dir, retainedLockName), r.lock)
	})
}

func TestRetainedStore_loadHonoursContext(t *testing.T) {
	t.Parallel()
	r := newTestRetained(t)
	unlock, err := lockfile.Exclusive(t.Context(), r.lock)
	require.NoError(t, err)
	defer unlock()
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, _, loadErr := r.Load(ctx)
		done <- loadErr
	}()
	select {
	case loadErr := <-done:
		require.ErrorIs(t, loadErr, context.DeadlineExceeded)
	case <-time.After(5 * time.Second):
		t.Fatal("Load ignored its context while the lock was held")
	}
}
