package claude

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeAttach is a fakeClaude body for `claude agents` and `claude attach`.
// agents prints the file $AGENTS. attach records its arguments in $ARGS, its
// terminal's name in $TTY and its directory in $DIR, lists $ON_ATTACH from
// then on if set, and draws $SCREEN. With $PASTE it then takes that many
// bytes, lists $THEN_AGENTS if set, draws $THEN and, 0.3 s on, $LATER,
// takes one more byte and adds $ENTRY to $TRANSCRIPT. Everything typed goes to $RAW.
// With $EXIT it exits once it has drawn $SCREEN, and with $EXIT_PASTED once it
// has read the paste. With $ON_AGENTS, agents draws it on attach's terminal once attach runs.
const fakeAttach = `if [ "$1" = agents ]; then
  [ -z "$ON_AGENTS" ] || [ ! -s "$TTY" ] || { cat "$ON_AGENTS" > "$(cat "$TTY")"; sleep 0.3; }
  exec cat "$AGENTS"
fi
printf '%s\n' "$@" > "$ARGS"
tty > "$TTY"
pwd > "$DIR"
stty raw -echo
[ -z "$ON_ATTACH" ] || cp "$ON_ATTACH" "$AGENTS"
cat "$SCREEN"
[ -z "$EXIT" ] || exit 1
if [ -n "$PASTE" ]; then
  head -c "$PASTE" >> "$RAW"
  [ -z "$EXIT_PASTED" ] || exit 1
  [ -z "$THEN_AGENTS" ] || cp "$THEN_AGENTS" "$AGENTS"
  [ -z "$THEN" ] || cat "$THEN"
  [ -z "$LATER" ] || { sleep 0.3; cat "$LATER"; }
  head -c 1 >> "$RAW"
  [ -z "$ENTRY" ] || cat "$ENTRY" >> "$TRANSCRIPT"
fi
exec cat >> "$RAW"`

// fastTimings keep Send's waits short in tests.
var fastTimings = sendTimings{
	prompt: 5 * time.Second,
	settle: 20 * time.Millisecond,
	paste:  5 * time.Second,
	record: 5 * time.Second,
	poll:   10 * time.Millisecond,
	hangUp: 2 * time.Second,
}

const sendID = "d12c2de1"

// listed is what claude agents --json prints for one background session.
func listed(cwd, status, waitingFor string) string {
	data, err := json.Marshal(map[string]any{"id": sendID, "sessionId": "d12c2de1-edad-4531-93c1-885ee54e3448", "kind": "background", "cwd": cwd, "status": status, "waitingFor": waitingFor})
	if err != nil {
		panic(err)
	}
	return "[" + string(data) + "]"
}

// drawn is the output that shows the input box holding text, with the
// cursor after it.
func drawn(text ...string) string {
	rule := strings.Repeat("─", ptyCols)
	rows := append([]string{rule}, text...)
	rows[1] = "❯\u00a0" + rows[1]
	rows = append(rows, rule)
	var b strings.Builder
	b.WriteString("\x1b[2J")
	for i, row := range rows {
		fmt.Fprintf(&b, "\x1b[%d;1H%s", 10+i, row)
	}
	fmt.Fprintf(&b, "\x1b[%d;%dH", 9+len(rows)-1, ansi.StringWidth(rows[len(rows)-2])+1)
	return b.String()
}

// sendFixture is a Client running fakeAttach on a trusted session folder.
type sendFixture struct {
	c                                 *Client
	s                                 *Session
	cfg, cwd, transcript, agents, raw string
	args                              func() []string
}

func newSendFixture(t *testing.T) *sendFixture {
	t.Helper()
	cfg, cwd := t.TempDir(), resolved(t.TempDir())
	f := &sendFixture{cfg: cfg, cwd: cwd, s: &Session{ID: sendID}}
	f.transcript = filepath.Join(cfg, "projects", projectDirName(cwd), "d12c2de1-edad-4531-93c1-885ee54e3448.jsonl")
	require.NoError(t, os.MkdirAll(filepath.Dir(f.transcript), 0o700))
	f.agents = f.file(t, "agents", listed(cwd, statusIdle, ""))
	f.raw = filepath.Join(t.TempDir(), "raw")
	f.trust(t, cwd)
	argsEnv, args := argsFile(t)
	f.args = args
	env := append(slices.Clone(argsEnv), "CLAUDE_CONFIG_DIR="+cfg, "TRANSCRIPT="+f.transcript, "AGENTS="+f.agents, "RAW="+f.raw,
		"TTY="+filepath.Join(cfg, "tty"), "DIR="+filepath.Join(cfg, "dir"), "PATH="+os.Getenv("PATH"))
	f.c = New(discardLogger(), fakeClaude(t, fakeAttach), env)
	f.c.sendTimings = fastTimings
	f.set(t, "SCREEN", drawn(""))
	return f
}

func (f *sendFixture) trust(t *testing.T, dir string) {
	t.Helper()
	data, err := json.Marshal(map[string]any{"projects": map[string]any{dir: map[string]any{trustKey: true}}})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(f.cfg, ".claude.json"), data, 0o600))
}

func (*sendFixture) file(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

// set points the fake's variable name at a file holding content.
func (f *sendFixture) set(t *testing.T, name, content string) {
	t.Helper()
	f.c.environ = append(f.c.environ, name+"="+f.file(t, name, content))
}

// pastes makes the fake take message's paste, then show box, and record
// entry, if not empty, after one more byte.
func (f *sendFixture) pastes(t *testing.T, message, box, entry string) {
	t.Helper()
	f.c.environ = append(f.c.environ, "PASTE="+strconv.Itoa(len(pasteStart+message+pasteEnd)))
	f.set(t, "THEN", box)
	if entry == "" {
		return
	}
	data, err := json.Marshal(map[string]any{"type": "user", "timestamp": time.Now().UTC().Format(time.RFC3339), "message": map[string]string{"content": entry}})
	require.NoError(t, err)
	f.set(t, "ENTRY", string(data)+"\n")
}

// typed is everything typed into the fake's terminal.
func (f *sendFixture) typed(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(f.raw)
	if os.IsNotExist(err) {
		return ""
	}
	require.NoError(t, err)
	return string(data)
}

func (f *sendFixture) send(t *testing.T, message string) error {
	t.Helper()
	return f.c.Send(t.Context(), f.s, message)
}

// requireDialog requires err to be ErrDialogOpen saying waiting.
func requireDialog(t *testing.T, err error, waiting string) {
	t.Helper()
	require.ErrorIs(t, err, ErrDialogOpen)
	var dialog *DialogError
	require.ErrorAs(t, err, &dialog)
	assert.Equal(t, waiting, dialog.Waiting)
}

const enter = "\r"

func paste(message string) string { return pasteStart + message + pasteEnd }

// longLine is a line long enough for the box to show a placeholder.
var longLine = strings.TrimSpace(strings.Repeat("a long single line of words ", 40))

// pastedRecordings is, for each recording of a placeholder, a message with
// as many line breaks as the one that was pasted.
var pastedRecordings = map[string]string{
	"pasted-one-line":                    longLine,
	"pasted-one-line-reattached":         longLine,
	"pasted-second":                      longLine,
	"pasted-one-line-newline":            longLine + "\n",
	"pasted-one-line-newline-reattached": longLine + "\n",
	"pasted-two-lines":                   longLine + "\n" + longLine,
	"pasted-many-lines":                  strings.TrimSpace(strings.Repeat("one of many lines\n", 200)),
}

func TestStandsFor(t *testing.T) {
	for _, tc := range []struct {
		box, message string
		want         bool
	}{
		{"[Pasted text #1]", "a", true},
		{"[Pasted text #12]", "a", true},
		{"[Pasted text #1 +1 line]", "a\n", true},
		{"[Pasted text #1 +1 line]", "a\nb", true},
		{"[Pasted text #1 +3 lines]", "a\nb\nc\nd", true},
		{"[Pasted text #1]", "a\nb", false},
		{"[Pasted text #1 +1 line]", "a", false},
		{"[Pasted text #1 +1 lines]", "a\nb", false},
		{"[Pasted text #1 +2 line]", "a\nb\nc", false},
		{"[Pasted text #1 +2 lines]", "a\nb", false},
		{"[Pasted text #1] a", "a", false},
		{"[Pasted text]", "a", false},
	} {
		assert.Equal(t, tc.want, standsFor(tc.box, tc.message), "%q for %q", tc.box, tc.message)
	}
}

func TestClient_Send(t *testing.T) {
	t.Parallel()
	for _, status := range []string{statusIdle, statusBusy} {
		t.Run("pastes once, presses Enter once and waits for the record when "+status, func(t *testing.T) {
			t.Parallel()
			f := newSendFixture(t)
			require.NoError(t, os.WriteFile(f.agents, []byte(listed(f.cwd, status, "")), 0o600))
			f.pastes(t, testMessage, drawn(testMessage), testMessage)
			require.NoError(t, f.send(t, testMessage))
			assert.Equal(t, paste(testMessage)+enter, f.typed(t))
			assert.Equal(t, []string{"attach", sendID}, f.args())
		})
	}
	t.Run("attaches on a terminal from the config folder", func(t *testing.T) {
		t.Parallel()
		f := newSendFixture(t)
		f.pastes(t, testMessage, drawn(testMessage), testMessage)
		require.NoError(t, f.send(t, testMessage))
		tty, err := os.ReadFile(filepath.Join(f.cfg, "tty"))
		require.NoError(t, err)
		assert.True(t, strings.HasPrefix(string(tty), "/dev/"), "tty printed %q", tty)
		dir, err := os.ReadFile(filepath.Join(f.cfg, "dir"))
		require.NoError(t, err)
		assert.Equal(t, resolved(f.cfg), strings.TrimSpace(string(dir)))
	})
	t.Run("a wrapped box holds the message", func(t *testing.T) {
		t.Parallel()
		f := newSendFixture(t)
		f.pastes(t, "one two\nthree", drawn("one", "  two", "  three"), "one two\nthree")
		require.NoError(t, f.send(t, "one two\r\nthree"))
		assert.Equal(t, paste("one two\nthree")+enter, f.typed(t))
	})
	t.Run("control characters can't end the paste or submit it", func(t *testing.T) {
		t.Parallel()
		f := newSendFixture(t)
		const clean = "a[201~\nb\ncd"
		f.pastes(t, clean, drawn("a[201~", "  b", "  cd"), clean)
		require.NoError(t, f.send(t, "a\x1b[201~\rb\nc\x1b\x7f\u0085\u009bd"))
		got := f.typed(t)
		assert.Equal(t, paste(clean)+enter, got)
		assert.Equal(t, 1, strings.Count(got, pasteEnd))
		assert.Equal(t, 1, strings.Count(got, enter))
	})
	t.Run("a message that would switch the box's mode is pasted as plain text", func(t *testing.T) {
		t.Parallel()
		f := newSendFixture(t)
		const plain = "> !touch x"
		f.pastes(t, plain, drawn(plain), plain)
		require.NoError(t, f.send(t, "\u200b!touch x"))
		assert.Equal(t, paste(plain)+enter, f.typed(t))
	})
	t.Run("a dialog drawn while claude lists the sessions gets no paste", func(t *testing.T) {
		t.Parallel()
		f := newSendFixture(t)
		f.c.sendTimings.prompt = 600 * time.Millisecond
		f.c.environ = append(f.c.environ, "ON_AGENTS="+recording(t, "permission-bash"))
		require.ErrorIs(t, f.send(t, testMessage), ErrDialogOpen)
		assert.Empty(t, f.typed(t))
	})
	for name, message := range pastedRecordings {
		t.Run("the recorded "+name+" screen after its paste gets Enter", func(t *testing.T) {
			t.Parallel()
			f := newSendFixture(t)
			screen, err := os.ReadFile(recording(t, name))
			require.NoError(t, err)
			// The record holds the message inside Claude Code's wrapper.
			f.pastes(t, message, string(screen), "\n\n<pasted_content id=\"9df5\">\n"+message+"\n</pasted_content id=\"9df5\">\n")
			require.NoError(t, f.send(t, message))
			assert.Equal(t, paste(message)+enter, f.typed(t))
		})
		t.Run("a "+name+" screen left in the box gets no second paste", func(t *testing.T) {
			t.Parallel()
			f := newSendFixture(t)
			f.c.sendTimings.prompt = 600 * time.Millisecond
			f.c.environ = append(f.c.environ, "SCREEN="+recording(t, name))
			requireDialog(t, f.send(t, message), waitingText)
			assert.Empty(t, f.typed(t))
		})
	}
	t.Run("a box that doesn't hold the message gets no Enter", func(t *testing.T) {
		t.Parallel()
		for _, box := range []string{
			"something else", "x [Pasted text #1]", "[Pasted text #1][Pasted text #2]", "",
			// Counts that aren't testMessage's, which has no line break.
			"[Pasted text #1 +1 line]", "[Pasted text #2 +40 lines]", "[Pasted text #1 +0 lines]",
		} {
			f := newSendFixture(t)
			f.c.sendTimings.paste = 200 * time.Millisecond
			f.pastes(t, testMessage, drawn(box), testMessage)
			requireDialog(t, f.send(t, testMessage), waitingScreen)
			assert.Equal(t, paste(testMessage), f.typed(t), box)
		}
	})
	for name := range recordings {
		if recordings[name] == screenReady {
			continue
		}
		t.Run("types nothing over the "+name+" screen", func(t *testing.T) {
			t.Parallel()
			f := newSendFixture(t)
			f.c.sendTimings.prompt = 600 * time.Millisecond
			f.c.environ = append(f.c.environ, "SCREEN="+recording(t, name))
			started := time.Now()
			err := f.send(t, testMessage)
			require.ErrorIs(t, err, ErrDialogOpen)
			assert.GreaterOrEqual(t, time.Since(started), f.c.sendTimings.prompt)
			assert.Empty(t, f.typed(t))
			assert.NotEmpty(t, f.args(), "claude attach didn't run")
		})
		if _, ok := pastedRecordings[name]; ok {
			continue // What a paste leaves: tested with its own message above.
		}
		t.Run("a "+name+" screen after the paste gets no Enter", func(t *testing.T) {
			t.Parallel()
			f := newSendFixture(t)
			f.c.sendTimings.paste = 600 * time.Millisecond
			screen, err := os.ReadFile(recording(t, name))
			require.NoError(t, err)
			f.pastes(t, testMessage, string(screen), testMessage)
			require.ErrorIs(t, f.send(t, testMessage), ErrDialogOpen)
			assert.Equal(t, paste(testMessage), f.typed(t))
		})
	}
	t.Run("a dialog drawn after the box showed the message gets no Enter", func(t *testing.T) {
		t.Parallel()
		f := newSendFixture(t)
		// Long enough for the dialog to be drawn between the box and Enter.
		f.c.sendTimings.settle = 2 * time.Second
		f.pastes(t, testMessage, drawn(testMessage), testMessage)
		f.c.environ = append(f.c.environ, "LATER="+recording(t, "permission-bash"))
		requireDialog(t, f.send(t, testMessage), waitingScreen)
		assert.Equal(t, paste(testMessage), f.typed(t))
	})
	t.Run("types nothing over a starting session's screen", func(t *testing.T) {
		t.Parallel()
		f := newSendFixture(t)
		f.c.sendTimings.prompt = 300 * time.Millisecond
		f.set(t, "SCREEN", "Session is starting…\r\n")
		requireDialog(t, f.send(t, testMessage), waitingScreen)
		assert.Empty(t, f.typed(t))
	})
	t.Run("says the box holds unsent text", func(t *testing.T) {
		t.Parallel()
		f := newSendFixture(t)
		f.c.sendTimings.prompt = 300 * time.Millisecond
		f.set(t, "SCREEN", drawn("half typed by a person"))
		requireDialog(t, f.send(t, testMessage), waitingText)
		assert.Empty(t, f.typed(t))
	})
	t.Run("types nothing while the box is empty for less than the settle time", func(t *testing.T) {
		t.Parallel()
		f := newSendFixture(t)
		f.c.sendTimings.prompt, f.c.sendTimings.settle = 300*time.Millisecond, time.Minute
		require.ErrorIs(t, f.send(t, testMessage), ErrDialogOpen)
		assert.Empty(t, f.typed(t))
	})
	for name, tc := range map[string]struct{ status, waitingFor, want string }{
		"no status":       {"", "", waitingStatus},
		"unknown status":  {"compacting", "", waitingStatus},
		"waiting":         {statusIdle, "permission prompt", "permission prompt"},
		"unknown waiting": {statusBusy, "something new", "something new"},
	} {
		t.Run("types nothing with a ready screen and "+name, func(t *testing.T) {
			t.Parallel()
			f := newSendFixture(t)
			f.c.sendTimings.prompt = 600 * time.Millisecond
			// Listed like this only once attach runs, past the first check.
			f.set(t, "ON_ATTACH", listed(f.cwd, tc.status, tc.waitingFor))
			requireDialog(t, f.send(t, testMessage), tc.want)
			assert.Empty(t, f.typed(t))
		})
		t.Run("presses no Enter when the listing after the paste has "+name, func(t *testing.T) {
			t.Parallel()
			f := newSendFixture(t)
			f.pastes(t, testMessage, drawn(testMessage), testMessage)
			f.set(t, "THEN_AGENTS", listed(f.cwd, tc.status, tc.waitingFor))
			requireDialog(t, f.send(t, testMessage), tc.want)
			assert.Equal(t, paste(testMessage), f.typed(t))
		})
	}
	t.Run("a session already waiting isn't attached", func(t *testing.T) {
		t.Parallel()
		f := newSendFixture(t)
		require.NoError(t, os.WriteFile(f.agents, []byte(listed(f.cwd, statusIdle, "input needed")), 0o600))
		requireDialog(t, f.send(t, testMessage), "input needed")
		assert.NoFileExists(t, lookup(f.c.environ, "ARGS"))
	})
	t.Run("a session claude no longer lists is ErrNoSession", func(t *testing.T) {
		t.Parallel()
		f := newSendFixture(t)
		require.NoError(t, os.WriteFile(f.agents, []byte("[]"), 0o600))
		require.ErrorIs(t, f.send(t, testMessage), ErrNoSession)
		assert.NoFileExists(t, lookup(f.c.environ, "ARGS"))
	})
	t.Run("a session that goes after the paste gets no Enter", func(t *testing.T) {
		t.Parallel()
		f := newSendFixture(t)
		f.pastes(t, testMessage, drawn(testMessage), testMessage)
		f.set(t, "THEN_AGENTS", "[]")
		require.ErrorIs(t, f.send(t, testMessage), ErrNoSession)
		assert.Equal(t, paste(testMessage), f.typed(t))
	})
	t.Run("an untrusted session folder is ErrUntrusted and isn't attached", func(t *testing.T) {
		t.Parallel()
		f := newSendFixture(t)
		f.trust(t, filepath.Dir(f.cwd))
		err := f.send(t, testMessage)
		require.ErrorIs(t, err, ErrUntrusted)
		require.ErrorIs(t, err, ErrNothingTyped)
		assert.NoFileExists(t, lookup(f.c.environ, "ARGS"))
	})
	t.Run("a message that isn't recorded is ErrNotDelivered", func(t *testing.T) {
		t.Parallel()
		f := newSendFixture(t)
		f.c.sendTimings.record = 200 * time.Millisecond
		f.pastes(t, testMessage, drawn(testMessage), "")
		err := f.send(t, testMessage)
		require.ErrorIs(t, err, ErrNotDelivered)
		require.NotErrorIs(t, err, ErrNothingTyped)
	})
	t.Run("an earlier copy of the message doesn't count", func(t *testing.T) {
		t.Parallel()
		f := newSendFixture(t)
		f.c.sendTimings.record = 200 * time.Millisecond
		f.pastes(t, testMessage, drawn(testMessage), "")
		writeTranscript(t, f.transcript, userLine("2026-10-28T23:31:00Z", testMessage))
		require.ErrorIs(t, f.send(t, testMessage), ErrNotDelivered)
	})
	t.Run("a claude attach that exits is reported at once", func(t *testing.T) {
		t.Parallel()
		f := newSendFixture(t)
		f.c.sendTimings.prompt = time.Minute
		f.c.environ = append(f.c.environ, "EXIT=1")
		f.set(t, "SCREEN", "Couldn't wake it\r\n")
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		err := f.c.Send(ctx, f.s, testMessage)
		require.ErrorIs(t, err, ErrAttachExited)
		require.ErrorIs(t, err, ErrNothingTyped)
		require.NotErrorIs(t, err, ErrDialogOpen)
		assert.NotContains(t, err.Error(), textLeft, "nothing was pasted")
		assert.Empty(t, f.typed(t))
	})
	t.Run("a claude attach that exits after the paste is reported at once", func(t *testing.T) {
		t.Parallel()
		f := newSendFixture(t)
		f.c.sendTimings.paste = time.Minute
		f.pastes(t, testMessage, drawn(testMessage), testMessage)
		f.c.environ = append(f.c.environ, "EXIT_PASTED=1")
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		err := f.c.Send(ctx, f.s, testMessage)
		require.ErrorIs(t, err, ErrAttachExited)
		require.NotErrorIs(t, err, ErrDialogOpen)
		require.ErrorContains(t, err, textLeft)
		assert.Equal(t, paste(testMessage), f.typed(t))
	})
	t.Run("a failure after the paste says the text may be left in the box", func(t *testing.T) {
		t.Parallel()
		f := newSendFixture(t)
		f.pastes(t, testMessage, drawn(testMessage), testMessage)
		f.set(t, "THEN_AGENTS", listed(f.cwd, statusIdle, "permission prompt"))
		err := f.send(t, testMessage)
		requireDialog(t, err, "permission prompt")
		require.ErrorContains(t, err, textLeft)
	})
	t.Run("ctx ending after the paste says the text may be left in the box", func(t *testing.T) {
		t.Parallel()
		f := newSendFixture(t)
		// Long enough for ctx to end between the box and Enter.
		f.c.sendTimings.settle = 2 * time.Second
		f.pastes(t, testMessage, drawn(testMessage), testMessage)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go func() {
			for ctx.Err() == nil {
				if data, err := os.ReadFile(f.raw); err == nil && string(data) == paste(testMessage) {
					cancel()
				}
				time.Sleep(10 * time.Millisecond)
			}
		}()
		err := f.c.Send(ctx, f.s, testMessage)
		require.ErrorIs(t, err, context.Canceled)
		require.ErrorContains(t, err, textLeft)
		assert.Equal(t, paste(testMessage), f.typed(t))
	})
	t.Run("a failure before the paste doesn't say text is left", func(t *testing.T) {
		t.Parallel()
		f := newSendFixture(t)
		f.c.sendTimings.prompt = 600 * time.Millisecond
		f.set(t, "ON_ATTACH", listed(f.cwd, statusIdle, "permission prompt"))
		err := f.send(t, testMessage)
		requireDialog(t, err, "permission prompt")
		assert.NotContains(t, err.Error(), textLeft)
	})
	t.Run("names what claude waits for over an unrecognised screen", func(t *testing.T) {
		t.Parallel()
		f := newSendFixture(t)
		f.c.sendTimings.prompt = 600 * time.Millisecond
		f.c.environ = append(f.c.environ, "SCREEN="+recording(t, "permission-bash"))
		f.set(t, "ON_ATTACH", listed(f.cwd, statusIdle, "permission prompt"))
		requireDialog(t, f.send(t, testMessage), "permission prompt")
		assert.Empty(t, f.typed(t))
	})
	t.Run("a box holding emoji, wide and combined text gets Enter", func(t *testing.T) {
		t.Parallel()
		// A ZWJ emoji, a flag of two regional indicators, a tag flag, wide
		// CJK text and a combining mark that doesn't compose, over two lines.
		const first, second = "\U0001f469\u200d\U0001f4bb \U0001f1eb\U0001f1f7 \U0001f3f4\U000e0067\U000e0062\U000e007f", "日本語 q\u0303 \u26a0\ufe0f"
		const message = first + "\n" + second
		f := newSendFixture(t)
		f.pastes(t, message, drawn(first, "  "+second), message)
		require.NoError(t, f.send(t, message))
		assert.Equal(t, paste(message)+enter, f.typed(t))
	})
	t.Run("a message of only removed characters isn't attached", func(t *testing.T) {
		t.Parallel()
		f := newSendFixture(t)
		for _, message := range []string{"\u200b", " \x1b\n"} {
			require.ErrorIs(t, f.send(t, message), ErrBlankMessage, "%q", message)
		}
		assert.NoFileExists(t, lookup(f.c.environ, "ARGS"))
	})
	t.Run("stops when ctx ends", func(t *testing.T) {
		t.Parallel()
		f := newSendFixture(t)
		f.c.sendTimings.prompt = time.Minute
		f.set(t, "SCREEN", "nothing")
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		require.ErrorIs(t, f.c.Send(ctx, f.s, testMessage), context.DeadlineExceeded)
		assert.Empty(t, f.typed(t))
	})
	t.Run("refuses an id that could be an option", func(t *testing.T) {
		t.Parallel()
		f := newSendFixture(t)
		f.s.ID = "--all"
		require.ErrorIs(t, f.send(t, testMessage), errBadID)
	})
	t.Run("claude missing is ErrNotInstalled", func(t *testing.T) {
		t.Parallel()
		c := New(discardLogger(), filepath.Join(t.TempDir(), "claude"), nil)
		err := c.Send(t.Context(), &Session{ID: sendID}, testMessage)
		require.ErrorIs(t, err, ErrNotInstalled)
	})
}

func TestRecorded_blank(t *testing.T) {
	t.Parallel()
	c, s, transcript := transcriptClient(t)
	entry := `{"type":"user","timestamp":"2099-01-01T00:00:00Z","message":{"content":"hello"}}` + "\n" +
		`{"type":"queue-operation","operation":"dequeue","timestamp":"2099-01-01T00:00:00Z"}` + "\n"
	writeTranscript(t, transcript, entry)
	ok, err := c.Recorded(s, " \n", time.Time{})
	require.NoError(t, err)
	assert.False(t, ok)
}

func TestSanitize(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ in, want string }{
		"0x1f dropped":                   {"a\x1fb", "ab"},
		"0x20 kept":                      {"a b", "a b"},
		"tab kept":                       {"a\tb", "a\tb"},
		"LF kept":                        {"a\nb", "a\nb"},
		"NUL dropped":                    {"a\x00b", "ab"},
		"BEL, BS and VT dropped":         {"a\x07\x08\x0bb", "ab"},
		"ESC dropped":                    {"a\x1b[31mb", "a[31mb"},
		"ESC outside a fence, multiline": {"x\x1b\ny\x1b[201~z", "x\ny[201~z"},
		"DEL dropped":                    {"a\x7fb", "ab"},
		"0x7e kept":                      {"a~b", "a~b"},
		"U+0080 dropped":                 {"a\u0080b", "ab"},
		"U+0085 dropped":                 {"a\u0085b", "ab"},
		"U+009F dropped":                 {"a\u009fb", "ab"},
		"U+00A0 kept":                    {"a b", "a b"},
		"U+00FF kept":                    {"aÿb", "aÿb"},
		"wide text kept":                 {"é日本🙂", "é日本🙂"},
		"lone CR becomes LF":             {"a\rb", "a\nb"},
		"CRLF becomes one LF":            {"a\r\nb", "a\nb"},
		"CR CR LF becomes two LFs":       {"a\r\r\nb", "a\n\nb"},
		"zero width space dropped":       {"a\u200bb", "ab"},
		"byte order mark dropped":        {"\ufeffab", "ab"},
		"soft hyphen dropped":            {"a\u00adb", "ab"},
		"bidi override dropped":          {"a\u202eb", "ab"},
		"line separator becomes LF":      {"a\u2028b\u2029c", "a\nb\nc"},
		"emoji joiner kept":              {"👩\u200d💻", "👩\u200d💻"},
		"non-joiner kept at the end":     {"a\u200c", "a\u200c"},
		"flag tags kept":                 {"🏴\U000e0067\U000e007f", "🏴\U000e0067\U000e007f"},
		"Kaithi number sign dropped":     {"ex\U0001107fit", "exit"},
		"Khitan filler dropped":          {"\U00016fe4exit", "exit"},
		"grapheme joiner dropped":        {"a\u034fb", "ab"},
		"Hangul fillers dropped":         {"a\u115f\u1160\u3164\uffa0b", "ab"},
		"Khmer inherent vowels dropped":  {"a\u17b4\u17b5b", "ab"},
		"Mongolian selectors dropped":    {"a\u180b\u180c\u180d\u180fb", "ab"},
		"reserved ignorables dropped":    {"a\u2065\ufff0\ufff8b", "ab"},
		"emoji selector kept":            {"⚠\ufe0f 1\ufe0f\u20e3", "⚠\ufe0f 1\ufe0f\u20e3"},
		"accents composed":               {"cafe\u0301 au lait", "café au lait"},
		"Vietnamese tones composed":      {"Tie\u0302\u0301ng", "Tiếng"},
		"Hangul jamo composed":           {"\u1112\u1161\u11ab", "한"},
		"angstrom sign composed":         {"\u212b", "Å"},
		"composed past a dropped mark":   {"e\u034f\u0301", "é"},
		"non-joiner between Latin":       {"non\u200cjoiner", "nonjoiner"},
		"joiner between Latin":           {"ex\u200dit", "exit"},
		"leading joiner kept":            {"\u200dab", "\u200dab"},
		"leading non-joiners kept":       {"\u200c\u200cab", "\u200c\u200cab"},
		"joiners between Latin":          {"a\u200c\u200db", "ab"},
		"joiner after a composed letter": {"e\u0301\u200cx", "éx"},
		"Persian non-joiner kept":        {"می\u200cخواهم", "می\u200cخواهم"},
		"Devanagari joiner kept":         {"क\u094d\u200dष", "क\u094d\u200dष"},
		"joiner beside one Latin kept":   {"a\u200c \u200db", "a\u200c \u200db"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, sanitize(tc.in))
		})
	}
}

func TestPlainText(t *testing.T) {
	t.Parallel()
	for name, in := range map[string]string{
		"shell mode":                 "!touch x",
		"a slash command":            "/help",
		"a command after a space":    "  /help",
		"a command after a line":     "\n/help",
		"a command after a tab":      "\t!ls",
		"an ideographic space":       "\u3000/help",
		"an invisible filler":        "\u3164!ls",
		"a joiner":                   "\u200d/clear",
		"a variation selector":       "\ufe0f/help",
		"a blank braille cell":       "\u2800/clear",
		"exit":                       "exit",
		"quit with space around":     " quit\n",
		"vi's quit":                  ":q",
		"vi's forced quit":           ":q!",
		"vi's write and quit":        ":wq",
		"vi's forced write and quit": ":wq!",
		"exit split by a filler":     "ex\u3164it",
	} {
		assert.Equal(t, "> "+in, plainText(in), name)
	}
	for _, in := range []string{"", "hello", "exit now", "do not quit", "Exit the loop", "a /help", "stop!", "#1", "&co", "?", "> /help", "！x"} {
		assert.Equal(t, in, plainText(in))
	}
}
