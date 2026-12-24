package claude

import (
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/vt" //nolint:staticcheck // v0.1.2 is what design.md section 5 was tried with; its successor is charm.land/cvt.
)

// boxGlyph starts Claude Code's input box, and ruleGlyph draws the rules
// above and below it.
const (
	boxGlyph  = "❯"
	ruleGlyph = "─"
)

// screenState is what Claude Code's screen shows.
type screenState int

const (
	screenOther screenState = iota // a dialog, a redraw, or anything not recognised
	screenReady                    // the input box, empty
	screenTyped                    // the input box, with text
)

// classifyScreen tells what a screen of ptyCols columns shows. lines are its rows
// with dim placeholder text blanked, and cursorRow the row of the cursor, the
// terminal's or the one Claude Code draws (screen.drawnCursor).
func classifyScreen(lines []string, cursorRow int) screenState {
	text, ok := inputBox(lines, cursorRow)
	switch {
	case !ok:
		return screenOther
	case strings.TrimSpace(text) == "":
		return screenReady
	default:
		return screenTyped
	}
}

// inputBox is the text of the input box that holds the cursor: the block
// between two full-width rules that starts with the glyph, without it.
func inputBox(lines []string, cursorRow int) (string, bool) {
	if cursorRow < 0 || cursorRow >= len(lines) || isTopRule(lines[cursorRow]) {
		return "", false
	}
	top, bottom := cursorRow-1, cursorRow+1
	for top >= 0 && !isTopRule(lines[top]) {
		top--
	}
	for bottom < len(lines) && !isBottomRule(lines[bottom]) {
		bottom++
	}
	if top < 0 || bottom >= len(lines) {
		return "", false
	}
	return strings.CutPrefix(strings.Join(lines[top+1:bottom], "\n"), boxGlyph)
}

// isTopRule reports whether line is a full-width rule, which above the input
// box may end in the session's title, as in "──── ok ─".
func isTopRule(line string) bool {
	return ansi.StringWidth(line) == ptyCols && strings.HasPrefix(line, ruleGlyph+ruleGlyph) && strings.HasSuffix(line, ruleGlyph)
}

func isBottomRule(line string) bool {
	return ansi.StringWidth(line) == ptyCols && strings.Trim(line, ruleGlyph) == ""
}

// screen renders what claude attach draws. Safe for concurrent use. What it
// holds is the conversation, so it is never logged.
type screen struct {
	mu   sync.Mutex
	term *vt.Emulator
	// titles drops what the emulator mustn't see.
	titles oscFilter
	// drawnCursor finds the box by the cursor Claude Code draws, a cell in
	// reverse video, and not by the terminal's. Claude Code hides the
	// terminal's cursor and then puts it in the box, and ConPTY doesn't say
	// where a hidden cursor was put: it stays where the last draw ended.
	drawnCursor bool
	// last is the state after the latest write, and since when it began.
	last  screenState
	since time.Time
}

func newScreen(cols, rows int) *screen { //nolint:unparam // the terminal's size is the caller's.
	s := &screen{term: vt.NewEmulator(cols, rows), since: time.Now()}
	// The emulator answers queries, such as the cursor position, on a pipe
	// that blocks its writer until read. The answers aren't sent to Claude.
	go func(replies io.Reader) { _, _ = io.Copy(io.Discard, replies) }(s.term)
	return s
}

func (s *screen) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.term.Write(s.titles.strip(p)); err != nil {
		return 0, err
	}
	if now := classifyScreen(s.linesLocked()); now != s.last {
		s.last, s.since = now, time.Now()
	}
	return len(p), nil
}

func (s *screen) state() screenState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last
}

// ready reports whether the input box has been empty for at least settle:
// Claude Code redraws, so one frame isn't enough.
func (s *screen) ready(settle time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last == screenReady && time.Since(s.since) >= settle
}

// box is the text in the input box, and whether there is a box.
func (s *screen) box() (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return inputBox(s.linesLocked())
}

func (s *screen) close() error { return s.term.Close() }

// linesLocked is the screen's rows and the cursor's row. Dim text is a
// placeholder, not input, so it is blanked, as is the reverse-video cell
// Claude Code draws as its cursor over a placeholder's first letter.
//
// With drawnCursor the row is the lowest one of an input box that has a
// reverse-video cell, or -1, so a box nothing draws a cursor in isn't one.
func (s *screen) linesLocked() ([]string, int) {
	cursor := s.term.CursorPosition()
	lines := make([]string, s.term.Height())
	var reversed []int
	for y := range lines {
		var inReverse bool
		if lines[y], inReverse = s.rowLocked(y, cursor); inReverse {
			reversed = append(reversed, y)
		}
	}
	if !s.drawnCursor {
		return lines, cursor.Y
	}
	for _, y := range slices.Backward(reversed) {
		if _, ok := inputBox(lines, y); ok {
			return lines, y
		}
	}
	return lines, -1
}

// rowLocked is row y, blanked as linesLocked says, and whether a cell of it
// is in reverse video.
func (s *screen) rowLocked(y int, cursor uv.Position) (string, bool) {
	var b strings.Builder
	var inReverse bool
	for x := range s.term.Width() {
		cell := s.term.CellAt(x, y)
		if cell == nil {
			continue
		}
		inReverse = inReverse || cell.Style.Attrs&uv.AttrReverse != 0
		atCursor := s.drawnCursor || (x == cursor.X && y == cursor.Y)
		if cell.Style.Attrs&uv.AttrFaint != 0 || (atCursor && s.overPlaceholder(cell, x, y)) {
			b.WriteString(strings.Repeat(" ", cell.Width))
		} else {
			b.WriteString(cell.Content)
		}
	}
	return strings.TrimRight(b.String(), " "), inReverse
}

// overPlaceholder reports whether cell, at x and y, is in reverse video and
// everything after it on its row is dim text, with at least some.
func (s *screen) overPlaceholder(cell *uv.Cell, x, y int) bool {
	if cell.Style.Attrs&uv.AttrReverse == 0 {
		return false
	}
	dim := false
	for x += max(cell.Width, 1); x < s.term.Width(); x++ {
		next := s.term.CellAt(x, y)
		if next == nil || strings.TrimSpace(next.Content) == "" {
			continue
		}
		if next.Style.Attrs&uv.AttrFaint == 0 {
			return false
		}
		dim = true
	}
	return dim
}

// oscFilter drops operating system commands, such as the window title, from
// a terminal's output: they draw nothing, and the emulator ends one at the
// byte 0x9C inside a character such as "✳", then draws the rest of the title
// where the cursor is, in the input box.
type oscFilter struct {
	// escape is an ESC seen but not passed on, and inside is being within a
	// command; both carry over to the next write.
	escape, inside bool
}

const (
	esc = 0x1b
	bel = 0x07
	can = 0x18
	sub = 0x1a
)

// strip is p without the commands, or parts of them, it holds.
func (f *oscFilter) strip(p []byte) []byte {
	out := make([]byte, 0, len(p)+1)
	for _, b := range p {
		switch {
		case f.escape:
			f.escape = false
			switch {
			case b == ']':
				f.inside = true
			case f.inside && b == '\\':
				f.inside = false
			case b == esc:
				f.inside, f.escape = false, true
				out = append(out, esc)
			default:
				f.inside = false
				out = append(out, esc, b)
			}
		case b == esc:
			f.escape = true
		case !f.inside:
			out = append(out, b)
		case b == bel || b == can || b == sub:
			f.inside = false
		}
	}
	return out
}
