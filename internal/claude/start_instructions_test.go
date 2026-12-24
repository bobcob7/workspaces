//go:build unix

package claude

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestClient_Start_instructions(t *testing.T) {
	t.Parallel()
	const worktree = `{"worktree":{"bgIsolation":"none"}}`
	// start runs Start in dir and returns claude's arguments, NUL-separated so
	// that a text with newlines stays one argument.
	start := func(t *testing.T, opts StartOptions) ([]string, error) {
		t.Helper()
		file := filepath.Join(t.TempDir(), "args")
		c := New(discardLogger(), fakeClaude(t, `printf '%s\0' "$@" > "$ARGS"; printf '%s' '`+backgroundedOutput+"'"), []string{"ARGS=" + file})
		_, err := c.Start(t.Context(), opts)
		if err != nil {
			assert.NoFileExists(t, file, "claude was run")
			return nil, err
		}
		data, err := os.ReadFile(file)
		require.NoError(t, err)
		return strings.Split(strings.TrimSuffix(string(data), "\x00"), "\x00"), nil
	}
	for _, tt := range []struct {
		name         string
		instructions string
		args         []string
		want         []string
	}{
		{
			"one repo", "Your repo is in ./a.",
			[]string{"--model", "opus", "fix it"},
			[]string{"--bg", "-n", "x", "--settings", worktree, "--append-system-prompt=Your repo is in ./a.", "--model", "opus", "fix it"},
		},
		{
			"two repos or none", "",
			[]string{"--model", "opus", "fix it"},
			[]string{"--bg", "-n", "x", "--settings", worktree, "--model", "opus", "fix it"},
		},
		{
			"an empty text from the caller", "",
			[]string{"--append-system-prompt=", "fix it"},
			[]string{"--bg", "-n", "x", "--settings", worktree, "fix it"},
		},
		{
			"one repo, with the caller's own instruction and settings", "ws text",
			[]string{"--append-system-prompt", "mine", "--settings", `{"a":1}`, "fix it"},
			[]string{"--bg", "-n", "x", "--settings", `{"a":1,"worktree":{"bgIsolation":"none"}}`, "--append-system-prompt=ws text\n\nmine", "fix it"},
		},
		{
			"a prompt that names the option", "ws text",
			[]string{"--", "--append-system-prompt"},
			[]string{"--bg", "-n", "x", "--settings", worktree, "--append-system-prompt=ws text", "--", "--append-system-prompt"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := start(t, StartOptions{Dir: t.TempDir(), Name: "x", Instructions: tt.instructions, Args: tt.args})
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
			for _, arg := range got {
				assert.False(t, strings.HasPrefix(arg, "--add-dir"), arg)
			}
		})
	}
	t.Run("reads a file relative to the session's directory, and by absolute path", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		path := filepath.Join(dir, "p.md")
		require.NoError(t, os.WriteFile(path, []byte(strings.Repeat("a", maxInstructionsBytes)), 0o600))
		for _, name := range []string{"p.md", path} {
			got, err := start(t, StartOptions{Dir: dir, Name: "x", Args: []string{"--append-system-prompt-file", name, "fix it"}})
			require.NoError(t, err)
			assert.Equal(t, "--append-system-prompt="+strings.Repeat("a", maxInstructionsBytes), got[5])
		}
	})
	t.Run("refuses a file that isn't a regular file of at most 64 KiB, without blocking", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "big"), []byte(strings.Repeat("a", maxInstructionsBytes+1)), 0o600))
		require.NoError(t, syscall.Mkfifo(filepath.Join(dir, "fifo"), 0o600))
		require.NoError(t, os.Mkdir(filepath.Join(dir, "sub"), 0o700))
		for _, name := range []string{"big", "fifo", "sub", "missing"} {
			_, err := start(t, StartOptions{Dir: dir, Args: []string{"--append-system-prompt-file=" + name}})
			require.ErrorIs(t, err, ErrInstructionsArg, name)
		}
	})
	t.Run("CheckArgs refuses an option with no value, and doesn't read files", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, CheckArgs([]string{"--append-system-prompt"}), ErrInstructionsArg)
		assert.NoError(t, CheckArgs([]string{"--append-system-prompt-file", "not-there-yet"}))
	})
}
