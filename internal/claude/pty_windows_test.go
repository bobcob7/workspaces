package claude

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/windows"
)

// fakeClaudeEnv makes this test binary act as claude (fakeClaudeMain).
const fakeClaudeEnv = "WS_TEST_FAKE_CLAUDE"

// TestMain runs the tests, or, when fakeClaudeEnv is set, acts as claude:
// Windows can't run the #!/bin/sh fakes the other tests use.
func TestMain(m *testing.M) {
	if os.Getenv(fakeClaudeEnv) == "1" {
		os.Exit(fakeClaudeMain(os.Stdin, os.Stdout, os.Args[1:])) //nolint:forbidigo // A test binary run as claude exits with the fake's code.
	}
	os.Exit(m.Run()) //nolint:forbidigo // TestMain exits with the tests' code.
}

// fakeClaudeMain is fakeAttach for Windows: --version prints a supported
// version; agents prints $AGENTS; attach records its arguments to $ARGS, and
// like claude takes its input raw, as VT sequences: in the console's default
// mode a paste arrives without its markers. It draws an empty input box, or
// with $DIALOG a box that isn't focused, adds everything it reads to $RAW,
// shows the paste in the box, and on Enter appends it to $TRANSCRIPT as a user
// entry and waits to be closed.
func fakeClaudeMain(stdin io.Reader, stdout io.Writer, args []string) int {
	if len(args) == 1 && args[0] == "--version" {
		_, _ = fmt.Fprintln(stdout, "2.1.303 (Claude Code)")
		return 0
	}
	if len(args) > 0 && args[0] == "agents" {
		_, _ = fmt.Fprint(stdout, os.Getenv("AGENTS"))
		return 0
	}
	if err := os.WriteFile(os.Getenv("ARGS"), []byte(strings.Join(args, "\n")+"\n"), 0o600); err != nil {
		return 2
	}
	dir, err := os.Getwd()
	if err != nil || os.WriteFile(os.Getenv("ARGS")+".dir", []byte(dir), 0o600) != nil {
		return 2
	}
	if err = rawConsole(stdin, stdout); err != nil {
		return 6
	}
	raw, err := os.OpenFile(os.Getenv("RAW"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return 7
	}
	if os.Getenv("DIALOG") == "1" {
		_, _ = fmt.Fprint(stdout, drawnWindows("Yes, I trust this folder", ""))
	} else {
		_, _ = fmt.Fprint(stdout, drawnWindows("", drawnAt))
	}
	in := bufio.NewReader(io.TeeReader(stdin, raw))
	typed, err := in.ReadString('~')
	for err == nil && !strings.HasSuffix(typed, pasteEnd) {
		var more string
		more, err = in.ReadString('~')
		typed += more
	}
	if err != nil {
		return 3
	}
	_, line, _ := strings.Cut(strings.TrimSuffix(typed, pasteEnd), pasteStart)
	_, _ = fmt.Fprint(stdout, drawnWindows(line, drawnAt))
	if _, err = in.ReadString('\r'); err != nil {
		return 3
	}
	entry, err := json.Marshal(map[string]any{"type": "user", "timestamp": time.Now().UTC().Format(time.RFC3339), "message": map[string]string{"content": line}})
	if err != nil {
		return 4
	}
	f, err := os.OpenFile(os.Getenv("TRANSCRIPT"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return 5
	}
	_, _ = f.Write(append(entry, '\n'))
	_ = f.Close()
	time.Sleep(30 * time.Second)
	return 0
}

// rawConsole puts the console in the mode claude reads it in.
func rawConsole(stdin io.Reader, stdout io.Writer) error {
	inFile, isIn := stdin.(*os.File)
	outFile, isOut := stdout.(*os.File)
	if !isIn || !isOut {
		return errors.New("not a console")
	}
	in, out := windows.Handle(inFile.Fd()), windows.Handle(outFile.Fd())
	var inMode, outMode uint32
	if err := errors.Join(windows.GetConsoleMode(in, &inMode), windows.GetConsoleMode(out, &outMode)); err != nil {
		return err
	}
	inMode &^= windows.ENABLE_LINE_INPUT | windows.ENABLE_ECHO_INPUT | windows.ENABLE_PROCESSED_INPUT
	return errors.Join(windows.SetConsoleMode(in, inMode|windows.ENABLE_VIRTUAL_TERMINAL_INPUT),
		windows.SetConsoleMode(out, outMode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING))
}

// drawnAt is the cursor Claude Code draws.
const drawnAt = "\x1b[7m \x1b[27m"

// drawnWindows draws as claude does: the terminal's cursor hidden, an input
// box holding text and then cursor, a footer, and the hidden cursor moved back
// into the box, which ConPTY doesn't pass on.
func drawnWindows(text, cursor string) string {
	rule := strings.Repeat("─", ptyCols)
	lines := strings.Split(text, "\n")
	rows := []string{rule}
	for i, line := range lines {
		lead := "  "
		if i == 0 {
			lead = "❯\u00a0"
		}
		rows = append(rows, lead+strings.ReplaceAll(line, "\t", "    "))
	}
	rows[len(rows)-1] += cursor
	rows = append(rows, rule, "  ? for shortcuts")
	var b strings.Builder
	b.WriteString("\x1b[?25l\x1b[2J")
	for i, row := range rows {
		fmt.Fprintf(&b, "\x1b[%d;1H%s", 10+i, row)
	}
	b.WriteString("\x1b[11;3H")
	return b.String()
}

// windowsSendClient is a Client whose claude is this test binary acting as
// fakeClaudeMain, the session it sends to, its recorded arguments and what was
// typed into it.
func windowsSendClient(t *testing.T, extra ...string) (c *Client, s *Session, args func() []string, typed func() string) {
	t.Helper()
	exe, err := os.Executable()
	require.NoError(t, err)
	cfg, cwd := t.TempDir(), resolved(t.TempDir())
	s = &Session{ID: sendID, SessionID: "d12c2de1-edad-4531-93c1-885ee54e3448", Cwd: cwd}
	transcript := filepath.Join(cfg, "projects", projectDirName(cwd), s.SessionID+".jsonl")
	require.NoError(t, os.MkdirAll(filepath.Dir(transcript), 0o700))
	trust, err := json.Marshal(map[string]any{"projects": map[string]any{cwd: map[string]any{trustKey: true}}})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(cfg, ".claude.json"), trust, 0o600))
	argsEnv, args := argsFile(t)
	raw := filepath.Join(t.TempDir(), "raw")
	env := append(os.Environ(), argsEnv...)
	env = append(env, "RAW="+raw, fakeClaudeEnv+"=1", "CLAUDE_CONFIG_DIR="+cfg, "TRANSCRIPT="+transcript, "AGENTS="+listed(cwd, statusIdle, ""))
	c = New(discardLogger(), exe, append(env, extra...))
	c.sendTimings = fastTimings
	return c, s, args, func() string {
		data, err := os.ReadFile(raw)
		require.NoError(t, err)
		return string(data)
	}
}

func TestClient_Send_windows(t *testing.T) {
	t.Run("types the message at the prompt and returns once it's recorded", func(t *testing.T) {
		c, s, args, typed := windowsSendClient(t)
		c.sendTimings.prompt = time.Minute
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		started := time.Now()
		const message = "first ~ line\nsecond\tline"
		require.NoError(t, c.Send(ctx, s, message))
		assert.Equal(t, pasteStart+message+pasteEnd+"\r", typed())
		assert.Equal(t, []string{"attach", "d12c2de1"}, args())
		assert.Less(t, time.Since(started), 25*time.Second, "hang-up didn't end the fake's 30 s sleep")
	})
	t.Run("attaches from the config folder, never the session's", func(t *testing.T) {
		c, s, _, _ := windowsSendClient(t)
		c.sendTimings.prompt = time.Minute
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		require.NoError(t, c.Send(ctx, s, testMessage))
		dir, err := os.ReadFile(lookup(c.environ, "ARGS") + ".dir")
		require.NoError(t, err)
		ran, err := os.Stat(string(dir))
		require.NoError(t, err)
		want, err := os.Stat(filepath.Dir(c.configFile))
		require.NoError(t, err)
		assert.True(t, os.SameFile(want, ran), "attached from %s", dir)
	})
	t.Run("a message that isn't recorded is ErrNotDelivered", func(t *testing.T) {
		c, s, _, _ := windowsSendClient(t, "TRANSCRIPT="+filepath.Join(t.TempDir(), "elsewhere.jsonl"))
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		require.ErrorIs(t, c.Send(ctx, s, testMessage), ErrNotDelivered)
	})
	t.Run("nothing is typed into a box with no cursor drawn in it", func(t *testing.T) {
		c, s, _, typed := windowsSendClient(t, "DIALOG=1")
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		require.ErrorIs(t, c.Send(ctx, s, testMessage), ErrDialogOpen)
		assert.Empty(t, typed())
	})
	t.Run("a missing claude is ErrNotInstalled", func(t *testing.T) {
		c := New(discardLogger(), filepath.Join(t.TempDir(), "claude.exe"), os.Environ())
		c.checked = true
		s := &Session{ID: "d12c2de1"}
		require.ErrorIs(t, c.Send(t.Context(), s, testMessage), ErrNotInstalled)
	})
}

func TestIsBatchFile(t *testing.T) {
	cases := []struct {
		path string
		want bool
	}{
		{`C:\nodejs\claude.cmd`, true},
		{`C:\nodejs\claude.CMD`, true},
		{`C:\bin\claude.bat`, true},
		{`C:\bin\Claude.Bat`, true},
		{`C:\bin\claude.exe`, false},
		{`C:\bin\claude.cmd.exe`, false},
		{`C:\bin\claude`, false},
	}
	for _, tc := range cases {
		assert.Equal(t, tc.want, isBatchFile(tc.path), tc.path)
	}
}
