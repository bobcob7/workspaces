package claude

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// recordings is what each screen claude attach was recorded drawing shows.
var recordings = map[string]screenState{
	"ask-user-question": screenOther,
	"busy":              screenReady,
	"busy-queued":       screenReady,
	"idle":              screenReady,
	"login":             screenReady,
	// A long paste, not submitted: the placeholder is text in the box.
	"pasted-many-lines":                  screenTyped,
	"pasted-one-line":                    screenTyped,
	"pasted-one-line-newline":            screenTyped,
	"pasted-one-line-newline-reattached": screenTyped,
	"pasted-one-line-reattached":         screenTyped,
	"pasted-second":                      screenTyped,
	"pasted-two-lines":                   screenTyped,
	"permission-bash":                    screenOther,
	"permission-edit":                    screenOther,
	"trust":                              screenOther,
	"typed-multiline":                    screenTyped,
	"typed-short":                        screenTyped,
	"unsent-text":                        screenTyped,
}

// recording is the path of the recorded screen name.
func recording(t *testing.T, name string) string {
	t.Helper()
	path, err := filepath.Abs(filepath.Join("testdata", "screens", name+".raw"))
	require.NoError(t, err)
	return path
}

func TestScreen_Write(t *testing.T) {
	t.Parallel()
	t.Run("every recording is listed", func(t *testing.T) {
		t.Parallel()
		files, err := filepath.Glob(filepath.Join("testdata", "screens", "*.raw"))
		require.NoError(t, err)
		require.Len(t, files, len(recordings))
	})
	for name, want := range recordings {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			data, err := os.ReadFile(recording(t, name))
			require.NoError(t, err)
			for _, size := range []int{len(data), 1, 7} {
				s := newScreen()
				for chunk := range slices.Chunk(data, size) {
					_, err := s.Write(chunk)
					require.NoError(t, err)
				}
				assert.Equal(t, want, s.state(), "fed in chunks of %d", size)
				require.NoError(t, s.close())
			}
		})
	}
	t.Run("a query doesn't block the writer", func(t *testing.T) {
		t.Parallel()
		s := newScreen()
		defer func() { _ = s.close() }()
		done := make(chan struct{})
		go func() {
			defer close(done)
			_, _ = s.Write([]byte(strings.Repeat("\x1b[6n\x1b[c", 10_000)))
		}()
		select {
		case <-done:
		case <-time.After(20 * time.Second):
			require.Fail(t, "Write blocked on the emulator's replies")
		}
	})
}

func TestScreen_box(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]string{
		"typed-short":     "\u00a0Your question was answered; run `ws machine inbox`",
		"typed-multiline": "\u00a0first line\n  second line\n  third line",
	} {
		s := newScreen()
		data, err := os.ReadFile(recording(t, name))
		require.NoError(t, err)
		_, err = s.Write(data)
		require.NoError(t, err)
		got, ok := s.box()
		assert.True(t, ok, name)
		assert.Equal(t, want, got, name)
		require.NoError(t, s.close())
	}
}

func TestClassifyScreen(t *testing.T) {
	t.Parallel()
	rule := strings.Repeat("─", ptyCols)
	titled := strings.Repeat("─", ptyCols-5) + " ok ─"
	for name, tc := range map[string]struct {
		lines []string
		row   int
		want  screenState
	}{
		"nothing":                   {nil, 0, screenOther},
		"empty screen":              {[]string{"", "", ""}, 1, screenOther},
		"empty box":                 {[]string{rule, "❯\u00a0", rule}, 1, screenReady},
		"titled rule":               {[]string{titled, "❯", rule}, 1, screenReady},
		"text":                      {[]string{rule, "❯ hi", rule}, 1, screenTyped},
		"text below the glyph":      {[]string{rule, "❯", "  hi", rule}, 1, screenTyped},
		"shell mode":                {[]string{rule, "! ls", rule}, 1, screenOther},
		"indented glyph":            {[]string{rule, " ❯ 1. Yes", rule}, 1, screenOther},
		"glyph below the top":       {[]string{rule, "Ask", "❯", rule}, 2, screenOther},
		"cursor outside the box":    {[]string{rule, "❯", rule, "footer"}, 3, screenOther},
		"cursor on a rule":          {[]string{rule, "❯", rule}, 2, screenOther},
		"cursor past the screen":    {[]string{rule, "❯", rule}, 3, screenOther},
		"no rule below":             {[]string{rule, "❯", ""}, 1, screenOther},
		"no rule above":             {[]string{"", "❯", rule}, 1, screenOther},
		"short rules":               {[]string{rule[:30], "❯", rule[:30]}, 1, screenOther},
		"a title on the rule below": {[]string{rule, "❯", titled}, 1, screenOther},
	} {
		assert.Equal(t, tc.want, classifyScreen(tc.lines, tc.row), name)
	}
}

func TestScreen_Write_sequences(t *testing.T) {
	t.Parallel()
	rule := strings.Repeat("─", ptyCols)
	box := "\x1b[1;1H" + rule + "\x1b[2;1H❯\u00a0\x1b[3;1H" + rule + "\x1b[2;3H"
	feed := func(t *testing.T, output string, size int) *screen {
		t.Helper()
		s := newScreen()
		t.Cleanup(func() { _ = s.close() })
		for chunk := range slices.Chunk([]byte(output), size) {
			n, err := s.Write(chunk)
			require.NoError(t, err)
			require.Equal(t, len(chunk), n)
		}
		return s
	}
	// "✳" holds the byte 0x9C, which the emulator takes for the end of the title.
	for name, title := range map[string]string{
		"a title ending in BEL": "\x1b]0;✳ ok\x07",
		"a title ending in ST":  "\x1b]0;✳ ok\x1b\\",
		"an abandoned title":    "\x1b]0;✳ ok\x18",
		"a title cut by CSI":    "\x1b]0;✳ ok\x1b[2;3H",
	} {
		t.Run(name+" doesn't reach the box", func(t *testing.T) {
			t.Parallel()
			for _, size := range []int{1, 7, 4096} {
				s := feed(t, box+title, size)
				assert.Equal(t, screenReady, s.state(), "chunks of %d", size)
			}
		})
	}
	t.Run("text after a title is drawn", func(t *testing.T) {
		t.Parallel()
		s := feed(t, box+"\x1b]0;✳ ok\x07hi", 1)
		assert.Equal(t, screenTyped, s.state())
	})
	t.Run("the dim box of a starting session isn't ready", func(t *testing.T) {
		t.Parallel()
		// As 2.1.358 drew it while waking a stopped session.
		s := feed(t, "\x1b[2m"+rule+"\x1b[0m\r\r\n\x1b[2m❯\x1b[0m\r\r\n\x1b[2m"+rule+"\x1b[0m\r\r\n\x1b[2m  Session is starting\x1b[0m\x1b[2;3H", 4096)
		assert.Equal(t, screenOther, s.state())
	})
}

func TestScreen_ready(t *testing.T) {
	t.Parallel()
	t.Run("counts from when the box last became empty", func(t *testing.T) {
		t.Parallel()
		s := newScreen()
		defer func() { _ = s.close() }()
		const settle = 500 * time.Millisecond
		for _, output := range []string{drawn(""), drawn("text"), drawn("")} {
			time.Sleep(settle)
			_, err := s.Write([]byte(output))
			require.NoError(t, err)
		}
		assert.False(t, s.ready(settle))
		assert.Eventually(t, func() bool { return s.ready(settle) }, 20*time.Second, 10*time.Millisecond)
	})
}

func TestScreen_overPlaceholder(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		text, box string
		want      screenState
		// cursor is the cursor's column, when not 3, the box's first cell.
		cursor int
	}{
		"a cursor over dim text":                  {"\x1b[7mT\x1b[27m\x1b[2mry this\x1b[22m", "\u00a0", screenReady, 0},
		"a reverse cell with nothing after it":    {"\x1b[7mx\x1b[27m", "\u00a0x", screenTyped, 0},
		"a reverse cell followed by normal text":  {"\x1b[7ma\x1b[27mbc", "\u00a0abc", screenTyped, 0},
		"a reverse cell, dim text and more input": {"\x1b[7ma\x1b[27m\x1b[2mb\x1b[22mc", "\u00a0a c", screenTyped, 0},
		"a plain cell followed by dim text":       {"a\x1b[2mry this\x1b[22m", "\u00a0a", screenTyped, 0},
		"a reverse cell away from the cursor":     {"\x1b[7ma\x1b[27m\x1b[2mry this\x1b[22m", "\u00a0a", screenTyped, 20},
	} {
		s := newScreen()
		// The cursor goes back to the box.
		_, err := s.Write([]byte(drawn("") + tc.text + fmt.Sprintf("\x1b[11;%dH", cmp.Or(tc.cursor, 3))))
		require.NoError(t, err)
		assert.Equal(t, tc.want, s.state(), name)
		box, _ := s.box()
		assert.Equal(t, tc.box, box, name)
		require.NoError(t, s.close())
	}
}

func TestScreen_linesLocked(t *testing.T) {
	t.Parallel()
	rule := strings.Repeat("─", ptyCols)
	// box draws content between two rules, then a footer, and leaves the
	// cursor on the footer, as ConPTY does.
	box := func(content string) string {
		return "\x1b[?25l\x1b[1;1H" + rule + "\x1b[2;1H❯\u00a0" + content + "\x1b[3;1H" + rule + "\x1b[4;1H  footer"
	}
	const drawnAt = "\x1b[7m \x1b[27m"
	for name, tc := range map[string]struct {
		output string
		want   screenState
	}{
		"an empty box":                        {box(drawnAt), screenReady},
		"text":                                {box("hi" + drawnAt), screenTyped},
		"a cursor over a placeholder":         {box("\x1b[7mT\x1b[27m\x1b[2mry this\x1b[22m"), screenReady},
		"a box with no drawn cursor":          {box(""), screenOther},
		"the terminal's cursor in that box":   {box("") + "\x1b[2;3H", screenOther},
		"a drawn cursor outside any box":      {box("") + "\x1b[5;1H" + drawnAt, screenOther},
		"a dialog under a box of no cursor":   {box("") + "\x1b[6;1H❯ \x1b[7m1. Yes\x1b[27m", screenOther},
		"a highlight below the box is passed": {box("hi"+drawnAt) + "\x1b[6;1H\x1b[7mnote\x1b[27m", screenTyped},
	} {
		s := newScreen()
		s.drawnCursor = true
		_, err := s.Write([]byte(tc.output))
		require.NoError(t, err)
		assert.Equal(t, tc.want, s.state(), name)
		require.NoError(t, s.close())
	}
	t.Run("recorded dialogs aren't the box by their drawn cursor either", func(t *testing.T) {
		t.Parallel()
		for name, want := range recordings {
			data, err := os.ReadFile(recording(t, name))
			require.NoError(t, err)
			s := newScreen()
			s.drawnCursor = true
			_, err = s.Write(data)
			require.NoError(t, err)
			assert.Equal(t, want, s.state(), name)
			require.NoError(t, s.close())
		}
	})
}
