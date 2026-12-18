package git

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

// gitIn runs git in dir with a test identity and returns its trimmed stdout.
func gitIn(t *testing.T, r *Runner, dir string, args ...string) string {
	t.Helper()
	out, err := r.Run(t.Context(), dir, append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
	require.NoError(t, err)
	return strings.TrimSpace(string(out))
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
	t.Run("stops git once maxBytes is reached", func(t *testing.T) {
		t.Parallel()
		path := fakeGit(t, versionPassthrough+`{ head -c 100000 /dev/zero | tr '\0' 'a'; sleep 30; }`)
		start := time.Now()
		out, err := NewRunner(discardLogger(), path, os.Environ()).Diff(t.Context(), t.TempDir(), "a", "b", 1000)
		require.NoError(t, err)
		assert.Len(t, out, 1000)
		assert.Less(t, time.Since(start), 15*time.Second)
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
	t.Run("diffs from the merge-base, not the tip of base", func(t *testing.T) {
		t.Parallel()
		repo, tip := diffRepo(t, r)
		// main moves on after feat branched, touching a file feat does not have.
		gitIn(t, r, repo, "checkout", "-q", "main")
		require.NoError(t, os.WriteFile(filepath.Join(repo, "c.txt"), []byte("main-only\n"), 0o600))
		gitIn(t, r, repo, "add", ".")
		gitIn(t, r, repo, "commit", "-qm", "main moves on")
		out, err := r.Diff(t.Context(), repo, "refs/heads/main", tip, 4<<20)
		require.NoError(t, err)
		assert.Contains(t, out, "two-added")
		assert.NotContains(t, out, "main-only")
		assert.NotContains(t, out, "c.txt")
	})
	t.Run("ignores external diff drivers and textconv filters", func(t *testing.T) {
		t.Parallel()
		repo, _ := diffRepo(t, r)
		// A .gitattributes diff driver whose textconv prints a marker; it is committed so it applies to both sides.
		require.NoError(t, os.WriteFile(filepath.Join(repo, ".gitattributes"), []byte("*.txt diff=marker\n"), 0o600))
		gitIn(t, r, repo, "add", ".gitattributes")
		gitIn(t, r, repo, "commit", "-qm", "attributes")
		tip := gitIn(t, r, repo, "rev-parse", "HEAD")
		external := NewRunner(discardLogger(), "git", append(os.Environ(), "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=diff.external", "GIT_CONFIG_VALUE_0=echo EXT-MARKER"))
		out, err := external.Diff(t.Context(), repo, "refs/heads/main", tip, 4<<20)
		require.NoError(t, err)
		assert.NotContains(t, out, "EXT-MARKER")
		textconv := NewRunner(discardLogger(), "git", append(os.Environ(), "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=diff.marker.textconv", "GIT_CONFIG_VALUE_0=echo TEXTCONV-MARKER"))
		out, err = textconv.Diff(t.Context(), repo, "refs/heads/main", tip, 4<<20)
		require.NoError(t, err)
		assert.NotContains(t, out, "TEXTCONV-MARKER")
		assert.Contains(t, out, "two-added")
	})
	t.Run("prints no colour even when color.diff is always", func(t *testing.T) {
		t.Parallel()
		environ := append(os.Environ(), "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=color.diff", "GIT_CONFIG_VALUE_0=always")
		out, err := NewRunner(discardLogger(), "git", environ).Diff(t.Context(), dir, "refs/heads/main", head, 4<<20)
		require.NoError(t, err)
		assert.Contains(t, out, "two-added")
		assert.NotContains(t, out, "\x1b[")
	})
}
