//go:build unix

package claude

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// backgroundedOutput is what `claude --bg` printed in Claude Code 2.1.303
// for a session started without a prompt.
const backgroundedOutput = "backgrounded · f381de70 · fix-login (idle — send a prompt to start)\n" +
	"  claude agents             list sessions\n" +
	"  claude attach f381de70    open in this terminal\n" +
	"  claude logs f381de70      show recent output\n" +
	"  claude stop f381de70      stop this session\n"

// startedIn returns a fakeClaude body that prints junk for --bg and lists
// one background session in dir.
func startedIn(dir string) string {
	return `if [ "$1" = --bg ]; then echo started; exit 0; fi
printf '%s' '[{"id":"b2","kind":"background","cwd":"` + dir + `"}]'`
}

func TestClient_Start(t *testing.T) {
	t.Parallel()
	t.Run("passes ws's options, then the caller's", func(t *testing.T) {
		t.Parallel()
		environ, args := argsFile(t)
		c := New(discardLogger(), fakeClaude(t, recordArgs+"; printf '%s' '"+backgroundedOutput+"'"), environ)
		_, err := c.Start(t.Context(), StartOptions{Dir: t.TempDir(), Name: "fix-login", Args: []string{"--model", "opus", "fix it"}})
		require.NoError(t, err)
		assert.Equal(t, []string{
			"--bg", "-n", "fix-login", "--settings", `{"worktree":{"bgIsolation":"none"}}`,
			"--model", "opus", "fix it",
		}, args())
	})
	t.Run("disallows the tools it is given before the caller's args", func(t *testing.T) {
		t.Parallel()
		environ, args := argsFile(t)
		c := New(discardLogger(), fakeClaude(t, recordArgs+"; printf '%s' '"+backgroundedOutput+"'"), environ)
		_, err := c.Start(t.Context(), StartOptions{Dir: t.TempDir(), Name: "fix-login", DisallowedTools: PeerTools(), Args: []string{"--model", "opus", "fix it"}})
		require.NoError(t, err)
		assert.Equal(t, []string{
			"--bg", "-n", "fix-login", "--settings", `{"worktree":{"bgIsolation":"none"}}`,
			"--disallowedTools=SendMessage,ListAgents",
			"--model", "opus", "fix it",
		}, args())
	})
	t.Run("keeps --disallowedTools one token so the variadic option can't swallow the prompt", func(t *testing.T) {
		t.Parallel()
		environ, args := argsFile(t)
		c := New(discardLogger(), fakeClaude(t, recordArgs+"; printf '%s' '"+backgroundedOutput+"'"), environ)
		_, err := c.Start(t.Context(), StartOptions{Dir: t.TempDir(), DisallowedTools: PeerTools(), Args: []string{"say hi"}})
		require.NoError(t, err)
		got := args()
		assert.NotContains(t, got, "--disallowedTools")
		assert.Equal(t, "say hi", got[len(got)-1])
		assert.True(t, strings.HasPrefix(got[len(got)-2], "--disallowedTools="), got)
	})
	t.Run("disallows the question tools after the peer tools, and keeps the caller's own flag", func(t *testing.T) {
		t.Parallel()
		environ, args := argsFile(t)
		c := New(discardLogger(), fakeClaude(t, recordArgs+"; printf '%s' '"+backgroundedOutput+"'"), environ)
		_, err := c.Start(t.Context(), StartOptions{Dir: t.TempDir(), DisallowedTools: slices.Concat(PeerTools(), QuestionTools()), Args: []string{"--disallowedTools=Bash", "say hi"}})
		require.NoError(t, err)
		assert.Equal(t, []string{"--bg", "--settings", noWorktreeSettings, "--disallowedTools=SendMessage,ListAgents,AskUserQuestion", "--disallowedTools=Bash", "say hi"}, args())
	})
	t.Run("passes no --disallowedTools when it is given none", func(t *testing.T) {
		t.Parallel()
		environ, args := argsFile(t)
		c := New(discardLogger(), fakeClaude(t, recordArgs+"; printf '%s' '"+backgroundedOutput+"'"), environ)
		_, err := c.Start(t.Context(), StartOptions{Dir: t.TempDir(), Args: []string{"fix it"}})
		require.NoError(t, err)
		assert.NotContains(t, args(), "--disallowedTools")
	})
	t.Run("adds ws's hooks to the caller's settings", func(t *testing.T) {
		environ, args := argsFile(t)
		c := New(discardLogger(), fakeClaude(t, recordArgs+"; printf '%s' '"+backgroundedOutput+"'"), environ)
		_, err := c.Start(t.Context(), StartOptions{
			Dir: t.TempDir(), Name: "x", Args: []string{"--settings", `{"a":1}`, "fix it"},
			Hooks: map[string]any{"PermissionDenied": []any{"ours"}},
		})
		require.NoError(t, err)
		assert.Equal(t, []string{
			"--bg", "-n", "x", "--settings", `{"a":1,"hooks":{"PermissionDenied":["ours"]},"worktree":{"bgIsolation":"none"}}`, "fix it",
		}, args())
	})
	t.Run("merges the caller's inline --settings", func(t *testing.T) {
		t.Parallel()
		environ, args := argsFile(t)
		c := New(discardLogger(), fakeClaude(t, recordArgs+"; printf '%s' '"+backgroundedOutput+"'"), environ)
		_, err := c.Start(t.Context(), StartOptions{Dir: t.TempDir(), Name: "x", Args: []string{"--model", "opus", "--settings", `{"a":1}`, "fix it"}})
		require.NoError(t, err)
		assert.Equal(t, []string{
			"--bg", "-n", "x", "--settings", `{"a":1,"worktree":{"bgIsolation":"none"}}`, "--model", "opus", "fix it",
		}, args())
	})
	t.Run("no name", func(t *testing.T) {
		t.Parallel()
		environ, args := argsFile(t)
		c := New(discardLogger(), fakeClaude(t, recordArgs+"; printf '%s' '"+backgroundedOutput+"'"), environ)
		_, err := c.Start(t.Context(), StartOptions{Dir: t.TempDir()})
		require.NoError(t, err)
		assert.Equal(t, []string{"--bg", "--settings", `{"worktree":{"bgIsolation":"none"}}`}, args())
	})
	t.Run("takes the conversation id from the listing when --bg prints no id", func(t *testing.T) {
		t.Parallel()
		dir := resolved(t.TempDir())
		body := `printf '%s' '[{"id":"b2","kind":"background","cwd":"` + dir + `","sessionId":"0b9f2c1e-5d7a-4c3b-8e21-9a6f4d2b7c10"}]'`
		c := New(discardLogger(), fakeClaude(t, body), nil)
		started, err := c.Start(t.Context(), StartOptions{Dir: dir})
		require.NoError(t, err)
		assert.Equal(t, Started{ID: "b2", SessionID: "0b9f2c1e-5d7a-4c3b-8e21-9a6f4d2b7c10"}, started)
	})
	t.Run("leaves the conversation id empty when the backgrounded line gives only the short id", func(t *testing.T) {
		t.Parallel()
		c := New(discardLogger(), fakeClaude(t, "printf '%s' '"+backgroundedOutput+"'"), nil)
		started, err := c.Start(t.Context(), StartOptions{Dir: t.TempDir()})
		require.NoError(t, err)
		assert.Empty(t, started.SessionID)
	})
	t.Run("passes the extra environment to claude", func(t *testing.T) {
		t.Parallel()
		environ, read := argsFile(t)
		body := `printf '%s' "$FROM_OPTS" > "$ARGS"; printf '%s' '` + backgroundedOutput + `'`
		c := New(discardLogger(), fakeClaude(t, body), environ)
		_, err := c.Start(t.Context(), StartOptions{Dir: t.TempDir(), Env: []string{"FROM_OPTS=set"}})
		require.NoError(t, err)
		assert.Equal(t, []string{"set"}, read())
	})
	t.Run("runs under the overlay's config directory", func(t *testing.T) {
		t.Parallel()
		environ, read := argsFile(t)
		overlay := t.TempDir()
		body := `printf '%s' "$CLAUDE_CONFIG_DIR" > "$ARGS"; printf '%s' '` + backgroundedOutput + `'`
		c := New(discardLogger(), fakeClaude(t, body), environ)
		_, err := c.Start(t.Context(), StartOptions{Dir: t.TempDir(), ConfigDir: overlay})
		require.NoError(t, err)
		assert.Equal(t, []string{overlay}, read())
	})
	t.Run("runs in the directory", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		c := New(discardLogger(), fakeClaude(t, `echo "backgrounded · a1 · x"; pwd > "$ARGS"`), []string{"ARGS=" + filepath.Join(dir, "pwd")})
		_, err := c.Start(t.Context(), StartOptions{Dir: dir})
		require.NoError(t, err)
		data, err := os.ReadFile(filepath.Join(dir, "pwd"))
		require.NoError(t, err)
		assert.Equal(t, resolved(dir), strings.TrimSpace(string(data)))
	})
	t.Run("returns the printed id", func(t *testing.T) {
		t.Parallel()
		c := New(discardLogger(), fakeClaude(t, "printf '%s' '"+backgroundedOutput+"'"), nil)
		started, err := c.Start(t.Context(), StartOptions{Dir: t.TempDir(), Name: "fix-login"})
		require.NoError(t, err)
		assert.Equal(t, Started{ID: "f381de70", Idle: true}, started)
	})
	t.Run("looks the id up when none is printed", func(t *testing.T) {
		t.Parallel()
		dir := resolved(t.TempDir())
		c := New(discardLogger(), fakeClaude(t, startedIn(dir)), nil)
		started, err := c.Start(t.Context(), StartOptions{Dir: dir})
		require.NoError(t, err)
		assert.Equal(t, Started{ID: "b2"}, started)
	})
	t.Run("refuses the caller's --settings", func(t *testing.T) {
		t.Parallel()
		environ, count := countCalls(t)
		c := New(discardLogger(), fakeClaude(t, "echo ran"), environ)
		_, err := c.Start(t.Context(), StartOptions{Dir: t.TempDir(), Args: []string{"--settings", "s.json", "fix it"}})
		require.ErrorIs(t, err, ErrSettingsArg)
		assert.Zero(t, count(), "claude didn't run")
	})
	t.Run("isn't stopped when ctx ends", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(t.Context())
		dir := t.TempDir()
		running, cancelled := filepath.Join(dir, "running"), filepath.Join(dir, "cancelled")
		body := `touch "$RUNNING"; while [ ! -e "$CANCELLED" ]; do sleep 0.01; done; echo "backgrounded · a1 · x"`
		c := New(discardLogger(), fakeClaude(t, body), []string{"RUNNING=" + running, "CANCELLED=" + cancelled})
		require.NoError(t, c.Check(ctx))
		go func() {
			for {
				if _, err := os.Stat(running); err == nil {
					break
				}
				time.Sleep(5 * time.Millisecond)
			}
			cancel()
			_ = os.WriteFile(cancelled, nil, 0o600)
		}()
		started, err := c.Start(ctx, StartOptions{Dir: t.TempDir(), Name: "x"})
		require.NoError(t, err)
		require.Error(t, ctx.Err(), "ctx ended while claude ran")
		assert.Equal(t, "a1", started.ID)
	})
	t.Run("runs in a process group of its own", func(t *testing.T) {
		t.Parallel()
		environ, args := argsFile(t)
		body := `ps -o pgid= -p $$ | tr -d ' ' > "$ARGS"; echo "backgrounded · a1 · x"`
		c := New(discardLogger(), fakeClaude(t, body), environ)
		_, err := c.Start(t.Context(), StartOptions{Dir: t.TempDir()})
		require.NoError(t, err)
		assert.NotEqual(t, strconv.Itoa(syscall.Getpgrp()), args()[0])
	})
	t.Run("untrusted directory", func(t *testing.T) {
		t.Parallel()
		body := "echo 'Workspace not trusted. Run `claude` in /w once and accept the trust prompt, then retry.' >&2; exit 1"
		c := New(discardLogger(), fakeClaude(t, body), nil)
		_, err := c.Start(t.Context(), StartOptions{Dir: t.TempDir()})
		assert.ErrorIs(t, err, ErrUntrusted)
	})
	t.Run("other failure", func(t *testing.T) {
		t.Parallel()
		c := New(discardLogger(), fakeClaude(t, "echo 'error: bad flag' >&2; exit 1"), nil)
		_, err := c.Start(t.Context(), StartOptions{Dir: t.TempDir()})
		var cmdErr *CommandError
		require.ErrorAs(t, err, &cmdErr)
		assert.Equal(t, "error: bad flag", cmdErr.Stderr)
	})
}

func TestPeerTools(t *testing.T) {
	assert.Equal(t, []string{"SendMessage", "ListAgents"}, PeerTools())
}

func TestParseBackgrounded(t *testing.T) {
	t.Run("idle, with hints after it", func(t *testing.T) {
		started, ok := parseBackgrounded([]byte(backgroundedOutput), "fix-login")
		require.True(t, ok)
		assert.Equal(t, Started{ID: "f381de70", Idle: true}, started)
	})
	t.Run("with a prompt", func(t *testing.T) {
		started, ok := parseBackgrounded([]byte("backgrounded · 5d8d652c · ws-bgsid\n"), "ws-bgsid")
		require.True(t, ok)
		assert.Equal(t, Started{ID: "5d8d652c"}, started)
	})
	t.Run("a generated workspace id, idle", func(t *testing.T) {
		started, ok := parseBackgrounded([]byte("backgrounded · 5d8d652c · ws-20261019-k3f9qa (idle — send a prompt to start)\n"), "ws-20261019-k3f9qa")
		require.True(t, ok)
		assert.Equal(t, Started{ID: "5d8d652c", Idle: true}, started)
	})
	t.Run("a name that looks idle", func(t *testing.T) {
		started, ok := parseBackgrounded([]byte("backgrounded · 5d8d652c · try (idle) it\n"), "try (idle) it")
		require.True(t, ok)
		assert.False(t, started.Idle)
	})
	t.Run("a different name isn't read as idle", func(t *testing.T) {
		started, ok := parseBackgrounded([]byte("backgrounded · 5d8d652c · other (idle — send a prompt to start)\n"), "fix-login")
		require.True(t, ok)
		assert.Equal(t, Started{ID: "5d8d652c"}, started)
	})
	t.Run("without a name, idle isn't known", func(t *testing.T) {
		started, ok := parseBackgrounded([]byte("backgrounded · 5d8d652c · quiet-fox (idle — send a prompt to start)\n"), "")
		require.True(t, ok)
		assert.Equal(t, Started{ID: "5d8d652c"}, started)
	})
	t.Run("a longer name that starts with the session's", func(t *testing.T) {
		started, ok := parseBackgrounded([]byte("backgrounded · 5d8d652c · fix-login-2 (idle — send a prompt to start)\n"), "fix-login")
		require.True(t, ok)
		assert.False(t, started.Idle)
	})
	t.Run("id only", func(t *testing.T) {
		started, ok := parseBackgrounded([]byte("backgrounded · 5d8d652c"), "x")
		require.True(t, ok)
		assert.Equal(t, Started{ID: "5d8d652c"}, started)
	})
	t.Run("after a warning", func(t *testing.T) {
		started, ok := parseBackgrounded([]byte("warning: --bg manages the session id; ignoring --session-id\nbackgrounded · 5d8d652c · x\n"), "x")
		require.True(t, ok)
		assert.Equal(t, "5d8d652c", started.ID)
	})
	t.Run("no backgrounded line", func(t *testing.T) {
		_, ok := parseBackgrounded([]byte("started\n  claude agents  list sessions\n"), "x")
		assert.False(t, ok)
	})
	t.Run("ascii dots aren't the separator", func(t *testing.T) {
		_, ok := parseBackgrounded([]byte("backgrounded . 5d8d652c . x\n"), "x")
		assert.False(t, ok)
	})
	t.Run("an id that is an option", func(t *testing.T) {
		_, ok := parseBackgrounded([]byte("backgrounded · --all · x\n"), "x")
		assert.False(t, ok)
	})
	t.Run("no id", func(t *testing.T) {
		_, ok := parseBackgrounded([]byte("backgrounded · · x"), "x")
		assert.False(t, ok)
	})
	t.Run("empty", func(t *testing.T) {
		_, ok := parseBackgrounded(nil, "x")
		assert.False(t, ok)
	})
}

func TestIdleAfter(t *testing.T) {
	t.Run("idle marker after the name", func(t *testing.T) {
		assert.True(t, idleAfter("a1 · n (idle — send a prompt to start)", "a1", "n"))
	})
	t.Run("nothing after the name", func(t *testing.T) {
		assert.False(t, idleAfter("a1 · n", "a1", "n"))
	})
	t.Run("no separator after the id", func(t *testing.T) {
		assert.False(t, idleAfter("a1", "a1", "n"))
	})
	t.Run("no name", func(t *testing.T) {
		assert.False(t, idleAfter("a1 · n (idle — send a prompt to start)", "a1", ""))
	})
}

func TestCheckArgs(t *testing.T) {
	t.Run("refuses a settings file", func(t *testing.T) {
		require.ErrorIs(t, CheckArgs([]string{"--settings", "s.json"}), ErrSettingsArg)
		assert.NoError(t, CheckArgs([]string{"--settings", "{}"}))
	})
	t.Run("accepts other arguments", func(t *testing.T) {
		assert.NoError(t, CheckArgs([]string{"--model", "opus", "fix it"}))
	})
}

func TestClient_findStarted(t *testing.T) {
	t.Parallel()
	t.Run("lists every session under the directory", func(t *testing.T) {
		t.Parallel()
		environ, args := argsFile(t)
		c := New(discardLogger(), fakeClaude(t, recordArgs+"; echo '[]'"), environ)
		_, err := c.findStarted(t.Context(), "/w/a")
		require.Error(t, err)
		assert.Equal(t, []string{"agents", "--json", "--all", "--cwd", "/w/a"}, args())
	})
	t.Run("matches the directory through symlinks", func(t *testing.T) {
		t.Parallel()
		dir := resolved(t.TempDir())
		link := filepath.Join(t.TempDir(), "link")
		require.NoError(t, os.Symlink(dir, link))
		c := New(discardLogger(), fakeClaude(t, startedIn(dir)), nil)
		started, err := c.findStarted(t.Context(), link)
		require.NoError(t, err)
		assert.Equal(t, "b2", started.ID)
	})
	t.Run("ignores sessions below the directory", func(t *testing.T) {
		t.Parallel()
		body := `printf '%s' '[{"id":"b1","kind":"background","cwd":"/w/a/repo"},{"id":"b2","kind":"background","cwd":"/w/a"}]'`
		c := New(discardLogger(), fakeClaude(t, body), nil)
		started, err := c.findStarted(t.Context(), "/w/a")
		require.NoError(t, err)
		assert.Equal(t, "b2", started.ID)
	})
	t.Run("reports the conversation's uuid from the listing", func(t *testing.T) {
		t.Parallel()
		body := `printf '%s' '[{"id":"b2","kind":"background","cwd":"/w/a","sessionId":"0b9f2c1e-5d7a-4c3b-8e21-9a6f4d2b7c10"}]'`
		c := New(discardLogger(), fakeClaude(t, body), nil)
		started, err := c.findStarted(t.Context(), "/w/a")
		require.NoError(t, err)
		assert.Equal(t, Started{ID: "b2", SessionID: "0b9f2c1e-5d7a-4c3b-8e21-9a6f4d2b7c10"}, started)
	})
	t.Run("none", func(t *testing.T) {
		t.Parallel()
		c := New(discardLogger(), fakeClaude(t, "echo '[]'"), nil)
		_, err := c.findStarted(t.Context(), "/w/a")
		assert.ErrorIs(t, err, ErrUnexpectedOutput)
	})
	t.Run("more than one", func(t *testing.T) {
		t.Parallel()
		body := `printf '%s' '[{"id":"b1","kind":"background","cwd":"/w/a"},{"id":"b2","kind":"background","cwd":"/w/a"}]'`
		c := New(discardLogger(), fakeClaude(t, body), nil)
		_, err := c.findStarted(t.Context(), "/w/a")
		assert.ErrorIs(t, err, ErrUnexpectedOutput)
	})
	t.Run("listing fails", func(t *testing.T) {
		t.Parallel()
		c := New(discardLogger(), fakeClaude(t, "exit 1"), nil)
		_, err := c.findStarted(t.Context(), "/w/a")
		var cmdErr *CommandError
		assert.ErrorAs(t, err, &cmdErr)
	})
}

func TestResolved(t *testing.T) {
	t.Parallel()
	t.Run("follows symlinks", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		link := filepath.Join(t.TempDir(), "link")
		require.NoError(t, os.Symlink(dir, link))
		want, err := filepath.EvalSymlinks(dir)
		require.NoError(t, err)
		assert.Equal(t, want, resolved(link))
	})
	t.Run("cleans a missing path", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "/no/such/dir", resolved("/no/such//dir/"))
	})
}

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
			"nothing of ws's, with the caller's own, as they are", "",
			[]string{"--append-system-prompt=", "--append-system-prompt-file", "not-there", "--append-system-prompt", "mine", "fix it"},
			[]string{"--bg", "-n", "x", "--settings", worktree, "--append-system-prompt=", "--append-system-prompt-file", "not-there", "--append-system-prompt", "mine", "fix it"},
		},
		{
			"an empty text from the caller", "ws text",
			[]string{"--append-system-prompt=", "fix it"},
			[]string{"--bg", "-n", "x", "--settings", worktree, "--append-system-prompt=ws text", "fix it"},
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
	t.Run("puts the caller's text and ws's in a private file, not in the arguments", func(t *testing.T) {
		t.Parallel()
		dir, file := t.TempDir(), filepath.Join(t.TempDir(), "system-prompt.md")
		big := strings.Repeat("a", maxInstructionsBytes)
		require.NoError(t, os.WriteFile(filepath.Join(dir, "p.md"), []byte(big), 0o600))
		abs := filepath.Join(dir, "p.md")
		got, err := start(t, StartOptions{Dir: dir, Name: "x", Instructions: "ws text", InstructionsFile: file, Args: []string{
			"--append-system-prompt-file", "p.md", "--append-system-prompt-file=" + abs, "--settings", `{"a":1}`, "--append-system-prompt", "mine", "fix it",
		}})
		require.NoError(t, err)
		assert.Equal(t, []string{"--bg", "-n", "x", "--settings", `{"a":1,"worktree":{"bgIsolation":"none"}}`, "--append-system-prompt-file=" + file, "fix it"}, got)
		data, err := os.ReadFile(file)
		require.NoError(t, err)
		assert.Equal(t, "ws text\n\n"+big+"\n\n"+big+"\n\nmine", string(data))
		info, err := os.Stat(file)
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	})
	t.Run("a failed start's error names the file, not its text", func(t *testing.T) {
		t.Parallel()
		file := filepath.Join(t.TempDir(), "system-prompt.md")
		c := New(discardLogger(), fakeClaude(t, "echo boom >&2; exit 1"), nil)
		_, err := c.Start(t.Context(), StartOptions{Dir: t.TempDir(), Instructions: "ws text", InstructionsFile: file, Args: []string{"--append-system-prompt", "PRIVATE"}})
		require.Error(t, err)
		assert.Contains(t, err.Error(), file)
		assert.NotContains(t, err.Error(), "PRIVATE")
	})
	t.Run("fails without running claude when it has nowhere to put the text", func(t *testing.T) {
		t.Parallel()
		for _, file := range []string{"", filepath.Join(t.TempDir(), "missing", "p.md")} {
			_, err := start(t, StartOptions{Dir: t.TempDir(), Instructions: "ws text", InstructionsFile: file, Args: []string{"--append-system-prompt", "PRIVATE"}})
			require.Error(t, err)
			assert.NotContains(t, err.Error(), "PRIVATE")
		}
	})
	t.Run("refuses a file that isn't a regular file of at most 64 KiB, without blocking", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "big"), []byte(strings.Repeat("a", maxInstructionsBytes+1)), 0o600))
		require.NoError(t, syscall.Mkfifo(filepath.Join(dir, "fifo"), 0o600))
		require.NoError(t, os.Mkdir(filepath.Join(dir, "sub"), 0o700))
		for _, name := range []string{"big", "fifo", "sub", "missing"} {
			_, err := start(t, StartOptions{Dir: dir, Instructions: "ws text", Args: []string{"--append-system-prompt-file=" + name}})
			require.ErrorIs(t, err, ErrInstructionsArg, name)
		}
	})
	t.Run("CheckArgs refuses an option with no value, and doesn't read files", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, CheckArgs([]string{"--append-system-prompt"}), ErrInstructionsArg)
		assert.NoError(t, CheckArgs([]string{"--append-system-prompt-file", "not-there-yet"}))
	})
}
