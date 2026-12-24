package claude

import (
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
	"permission-bash":   screenOther,
	"permission-edit":   screenOther,
	"trust":             screenOther,
	"typed-multiline":   screenTyped,
	"typed-short":       screenTyped,
	"unsent-text":       screenTyped,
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
				s := newScreen(ptyCols, ptyRows)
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
		s := newScreen(ptyCols, ptyRows)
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
		s := newScreen(ptyCols, ptyRows)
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
