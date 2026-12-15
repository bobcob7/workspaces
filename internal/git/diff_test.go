package git

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// diffRepo is a repo with main, and feat one commit ahead that adds a line
// and then renames the file; it returns the repo's dir and feat's commit.
func diffRepo(t *testing.T, r *Runner) (dir, head string) {
	t.Helper()
	dir = t.TempDir()
	run := func(args ...string) string {
		out, err := r.Run(t.Context(), dir, append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
		require.NoError(t, err)
		return strings.TrimSpace(string(out))
	}
	run("init", "-q", "-b", "main")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a.txt"), []byte("l1\nl2\nl3\nl4\nl5\nl6\nl7\nl8\n"), 0o600))
	run("add", ".")
	run("commit", "-q", "-m", "one")
	run("checkout", "-q", "-b", "feat")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a.txt"), []byte("l1\nl2\nl3\nl4\nl5\nl6\nl7\nl8\ntwo-added\n"), 0o600))
	run("commit", "-qam", "two")
	run("mv", "a.txt", "b.txt")
	run("commit", "-qm", "three")
	return dir, run("rev-parse", "HEAD")
}

func TestDiff(t *testing.T) {
	t.Parallel()
	r := NewRunner(discardLogger(), "git", os.Environ())
	dir, head := diffRepo(t, r)
	t.Run("detects renames", func(t *testing.T) {
		t.Parallel()
		// diff.renames=false makes -M the only thing asking for renames.
		environ := append(os.Environ(), "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=diff.renames", "GIT_CONFIG_VALUE_0=false")
		out, err := NewRunner(discardLogger(), "git", environ).Diff(t.Context(), dir, "refs/heads/main", head, 4<<20)
		require.NoError(t, err)
		assert.Contains(t, out, "two-added")
		assert.Contains(t, out, "rename from a.txt")
	})
	t.Run("keeps only the first maxBytes", func(t *testing.T) {
		t.Parallel()
		full, err := r.Diff(t.Context(), dir, "refs/heads/main", head, 4<<20)
		require.NoError(t, err)
		out, err := r.Diff(t.Context(), dir, "refs/heads/main", head, 40)
		require.NoError(t, err)
		assert.Len(t, out, 40)
		assert.True(t, strings.HasPrefix(full, out))
	})
	t.Run("a bad ref is a command error", func(t *testing.T) {
		t.Parallel()
		_, err := r.Diff(t.Context(), dir, "refs/heads/nope", head, 4<<20)
		var ce *CommandError
		require.ErrorAs(t, err, &ce)
		assert.NotEmpty(t, ce.Stderr)
	})
	t.Run("needs a directory", func(t *testing.T) {
		t.Parallel()
		_, err := r.Diff(t.Context(), "", "main", head, 10)
		require.ErrorIs(t, err, errNoDir)
	})
}
