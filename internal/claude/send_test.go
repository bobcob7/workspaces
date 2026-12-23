package claude

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeAttach is a fakeClaude body for `claude attach`: it draws the prompt
// unless $NO_PROMPT is set, reads a line from its terminal, appends it to
// $TRANSCRIPT as a user entry unless $NO_RECORD is set, and waits to be
// hung up. Its arguments go to $ARGS and its terminal's name to $TTY.
const fakeAttach = `printf '%s\n' "$@" > "$ARGS"
tty > "$TTY"
[ -n "$NO_PROMPT" ] || printf '\342\235\257 '
IFS= read -r line
[ -n "$NO_RECORD" ] || printf '{"type":"user","timestamp":"%s","message":{"content":"%s"}}\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$line" >> "$TRANSCRIPT"
sleep 30`

// fastTimings keep Send's waits short in tests.
var fastTimings = sendTimings{
	prompt: 2 * time.Second,
	settle: 10 * time.Millisecond,
	record: 2 * time.Second,
	poll:   20 * time.Millisecond,
	hangUp: 2 * time.Second,
}

// sendClient is a Client running fakeAttach with a temporary Claude config
// directory, the session it sends to, and that session's transcript.
func sendClient(t *testing.T, extra ...string) (c *Client, s *Session, transcript string, args func() []string) {
	t.Helper()
	return sendClientRunning(t, fakeAttach, extra...)
}

// sendClientRunning is sendClient with body as the fake claude.
func sendClientRunning(t *testing.T, body string, extra ...string) (c *Client, s *Session, transcript string, args func() []string) {
	t.Helper()
	cfg := t.TempDir()
	s = &Session{ID: "d12c2de1", SessionID: "d12c2de1-edad-4531-93c1-885ee54e3448", Cwd: "/w/x"}
	transcript = filepath.Join(cfg, "projects", "-w-x", s.SessionID+".jsonl")
	require.NoError(t, os.MkdirAll(filepath.Dir(transcript), 0o700))
	argsEnv, args := argsFile(t)
	env := slices.Concat(argsEnv, []string{"CLAUDE_CONFIG_DIR=" + cfg, "TRANSCRIPT=" + transcript, "TTY=" + filepath.Join(t.TempDir(), "tty")})
	c = New(discardLogger(), fakeClaude(t, body), append(env, extra...))
	c.sendTimings = fastTimings
	return c, s, transcript, args
}

func TestClient_Send(t *testing.T) {
	t.Parallel()
	t.Run("types the message at the prompt and returns once it's recorded", func(t *testing.T) {
		t.Parallel()
		c, s, transcript, args := sendClient(t)
		c.sendTimings.prompt = time.Minute
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		require.NoError(t, c.Send(ctx, s, testMessage), "the prompt wasn't seen, or the message not recorded")
		assert.Equal(t, []string{"attach", "d12c2de1"}, args())
		data, err := os.ReadFile(transcript)
		require.NoError(t, err)
		assert.Contains(t, string(data), `"content":"`+testMessage+`"`)
	})
	t.Run("runs claude attach on a terminal", func(t *testing.T) {
		t.Parallel()
		c, s, _, _ := sendClient(t)
		require.NoError(t, c.Send(t.Context(), s, testMessage))
		tty, err := os.ReadFile(lookup(c.environ, "TTY"))
		require.NoError(t, err)
		assert.True(t, strings.HasPrefix(string(tty), "/dev/"), "tty printed %q", tty)
	})
	t.Run("types anyway when no prompt is drawn", func(t *testing.T) {
		t.Parallel()
		c, s, _, _ := sendClient(t, "NO_PROMPT=1")
		c.sendTimings.prompt = 100 * time.Millisecond
		require.NoError(t, c.Send(t.Context(), s, testMessage))
	})
	t.Run("a message that isn't recorded is ErrNotDelivered", func(t *testing.T) {
		t.Parallel()
		c, s, _, _ := sendClient(t, "NO_RECORD=1")
		c.sendTimings.record = 200 * time.Millisecond
		err := c.Send(t.Context(), s, testMessage)
		require.ErrorIs(t, err, ErrNotDelivered)
	})
	t.Run("an earlier copy of the message doesn't count", func(t *testing.T) {
		t.Parallel()
		c, s, transcript, _ := sendClient(t, "NO_RECORD=1")
		c.sendTimings.record = 200 * time.Millisecond
		writeTranscript(t, transcript, userLine("2026-10-28T23:31:00Z", testMessage))
		require.ErrorIs(t, c.Send(t.Context(), s, testMessage), ErrNotDelivered)
	})
	t.Run("stops when ctx ends", func(t *testing.T) {
		t.Parallel()
		c, s, _, _ := sendClient(t, "NO_PROMPT=1")
		c.sendTimings.prompt = time.Minute
		ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
		defer cancel()
		require.ErrorIs(t, c.Send(ctx, s, testMessage), context.DeadlineExceeded)
	})
	t.Run("refuses an id that could be an option", func(t *testing.T) {
		t.Parallel()
		c, s, _, _ := sendClient(t)
		s.ID = "--all"
		require.ErrorIs(t, c.Send(t.Context(), s, testMessage), errBadID)
	})
	t.Run("claude missing is ErrNotInstalled", func(t *testing.T) {
		t.Parallel()
		c := New(discardLogger(), filepath.Join(t.TempDir(), "claude"), nil)
		err := c.Send(t.Context(), &Session{ID: "d12c2de1"}, testMessage)
		require.ErrorIs(t, err, ErrNotInstalled)
	})
}

// fakeAttachRaw is a fakeClaude body that puts its terminal in raw mode,
// stores the first $WANT bytes typed into $RAW, then records a user entry
// of "ok" so Send returns. It draws the prompt only once the terminal is raw:
// what is typed before that has its CR turned into LF.
const fakeAttachRaw = `stty raw -echo
printf '\342\235\257 '
head -c "$WANT" > "$RAW"
printf '{"type":"user","timestamp":"%s","message":{"content":"%s"}}\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$REC" >> "$TRANSCRIPT"
sleep 30`

func TestClient_Send_multiline(t *testing.T) {
	t.Parallel()
	typedRec := func(t *testing.T, message, rec string, want int) string {
		t.Helper()
		raw := filepath.Join(t.TempDir(), "raw")
		c, s, _, _ := sendClientRunning(t, fakeAttachRaw, "RAW="+raw, "WANT="+strconv.Itoa(want), "REC="+rec)
		// Failure deadlines only: typing before the prompt is raw is what the fake can't take.
		c.sendTimings.prompt, c.sendTimings.record = time.Minute, time.Minute
		require.NoError(t, c.Send(t.Context(), s, message))
		data, err := os.ReadFile(raw)
		require.NoError(t, err)
		return string(data)
	}
	typed := func(t *testing.T, message string, want int) string {
		t.Helper()
		return typedRec(t, message, "a b", want)
	}
	t.Run("a multi-line message is one bracketed paste", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "\x1b[200~a\nb\x1b[201~\r", typed(t, "a\nb", 16))
	})
	t.Run("CRLF becomes LF inside the paste", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "\x1b[200~a\nb\x1b[201~\r", typed(t, "a\r\nb", 16))
	})
	t.Run("a one-line message is typed as is", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "a b\r", typed(t, "a b", 4))
	})
	t.Run("a fence in the message can't end the paste early", func(t *testing.T) {
		t.Parallel()
		got := typedRec(t, "a\x1b[201~\nb", "a[201~ b", 21)
		assert.Equal(t, "\x1b[200~a[201~\nb\x1b[201~\r", got)
		assert.Equal(t, 1, strings.Count(got, "\x1b[201~"))
		assert.True(t, strings.HasSuffix(got, "\x1b[201~\r"))
	})
	t.Run("a lone CR can't submit early", func(t *testing.T) {
		t.Parallel()
		got := typed(t, "a\rb", 16)
		assert.Equal(t, "\x1b[200~a\nb\x1b[201~\r", got)
		assert.Equal(t, 1, strings.Count(got, "\r"))
	})
	t.Run("control bytes are dropped from a one-line message", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "ab\r", typedRec(t, "a\x1b\x7f\u0085b", "ab", 3))
	})
}

func TestRecorded_blank(t *testing.T) {
	t.Parallel()
	c, s, transcript, _ := sendClient(t)
	entry := `{"type":"user","timestamp":"2099-01-01T00:00:00Z","message":{"content":"hello"}}` + "\n" +
		`{"type":"queue-operation","operation":"dequeue","timestamp":"2099-01-01T00:00:00Z"}` + "\n"
	require.NoError(t, os.WriteFile(transcript, []byte(entry), 0o600))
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
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, sanitize(tc.in))
		})
	}
}
