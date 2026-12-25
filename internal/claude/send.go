package claude

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"regexp"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// ErrNotDelivered means a message typed into a session wasn't recorded in
// its transcript in time (ADR 0047).
var ErrNotDelivered = errors.New("Claude Code didn't record the message") //nolint:staticcheck // ST1005: "Claude Code" is a name.

// ErrDialogOpen means Send didn't type, or didn't press Enter, because the
// session wasn't seen at its input box (ADR 0103).
var ErrDialogOpen = errors.New("Claude Code isn't at its prompt") //nolint:staticcheck // ST1005: "Claude Code" is a name.

// ErrAttachExited means claude attach exited before Send pressed Enter.
var ErrAttachExited = errors.New("claude attach exited before the message was sent; run it in a terminal to see why")

// ErrNothingTyped matches an error of Send from before it typed anything.
var ErrNothingTyped = errors.New("nothing was typed")

// untypedError is an error of Send that is also ErrNothingTyped.
type untypedError struct{ error }

func (untypedError) Is(target error) bool { return target == ErrNothingTyped }
func (e untypedError) Unwrap() error      { return e.error }

// ErrBlankMessage means a message holds nothing but white space and the
// characters Send removes.
var ErrBlankMessage = errors.New("the message has no text to type")

// textLeft is what a failure after the paste and before Enter adds: the
// message may still be in the input box, where it counts as unsent text.
const textLeft = "the text may be left in the input box"

// DialogError is ErrDialogOpen with what was seen.
type DialogError struct {
	// Waiting is the session's waitingFor, or what else was wrong.
	Waiting string
	// Pasted means the message was pasted, and may be left in the box.
	Pasted bool
}

func (e *DialogError) Error() string {
	msg := ErrDialogOpen.Error() + ": " + e.Waiting
	if e.Pasted {
		msg += "; " + textLeft
	}
	return msg
}

// Is makes a DialogError match ErrDialogOpen.
func (*DialogError) Is(target error) bool { return target == ErrDialogOpen }

// What a DialogError says when Claude Code names nothing it waits for.
const (
	waitingScreen = "unrecognised screen"
	waitingText   = "unsent text in the box"
	waitingStatus = "status is neither idle nor busy"
)

// statusIdle is the status of a session that is between turns.
const statusIdle = "idle"

// pasteStart and pasteEnd fence a bracketed paste.
const (
	pasteStart = "\x1b[200~"
	pasteEnd   = "\x1b[201~"
)

// pastePlaceholder is what the input box shows for a long paste (2.1.358):
// "[Pasted text #2]", and after the number the count of the paste's line
// breaks, if it has any: " +1 line" or " +30 lines".
var pastePlaceholder = regexp.MustCompile(`^\[Pasted text #\d+( \+\d+ lines?)?\]$`)

// ptyRows and ptyCols are the terminal's size: room for Claude Code to
// draw its prompt.
const (
	ptyRows = 40
	ptyCols = 120
)

// attachTerm is claude attach running on a terminal: Read is what it draws,
// Write types into it.
type attachTerm interface {
	io.ReadWriter
	// hangUp closes the terminal, which detaches claude attach, and waits
	// for it to exit, killing it if it takes longer than grace.
	hangUp(ctx context.Context, log *slog.Logger, grace time.Duration)
}

// sendTimings are how long Send waits at each step.
type sendTimings struct {
	// prompt is the longest wait for an idle or busy session at an empty
	// input box, after which nothing is typed.
	prompt time.Duration
	// settle is how long the box must stay empty, and the pause between
	// seeing the message in it and pressing Enter.
	settle time.Duration
	// paste is the longest wait for the box to show the pasted message.
	paste time.Duration
	// record is the longest wait for the transcript to record the message.
	record time.Duration
	// poll is how often the screen and transcript are read while waiting.
	poll time.Duration
	// hangUp is how long claude attach has to exit once its terminal is
	// closed, before it is killed.
	hangUp time.Duration
}

func defaultSendTimings() sendTimings {
	return sendTimings{
		prompt: 10 * time.Second,
		settle: 500 * time.Millisecond,
		paste:  2 * time.Second,
		record: 15 * time.Second,
		poll:   100 * time.Millisecond,
		hangUp: 2 * time.Second,
	}
}

// Send types message into s at its prompt, as a person replying would: it
// runs `claude attach <id>` in a pseudo-terminal and, once the session is
// idle or busy, has no waitingFor and shows an empty input box, pastes
// message there, checks all of that again and presses Enter. The message is always
// a prompt: one that Claude Code would take for a command is pasted as a
// quotation (plainText). Then it waits until
// the transcript records message, and closes the terminal, which detaches
// and leaves the session running (ADRs 0047, 0103). A session not seen at
// its prompt is a DialogError, and no further key is sent; a folder Claude
// Code doesn't trust is ErrUntrusted; an attach that exits before Enter is
// ErrAttachExited; a message with nothing to type is ErrBlankMessage; a
// message that isn't recorded in time is ErrNotDelivered. A failure after the
// paste and before Enter says the text may be left in the input box. A
// failure before the paste is also ErrNothingTyped.
func (c *Client) Send(ctx context.Context, s *Session, message string) error {
	typed := false
	err := c.send(ctx, s, message, &typed)
	if err != nil && !typed {
		return untypedError{err}
	}
	return err
}

// send is Send; it sets typed once it starts to write the message.
func (c *Client) send(ctx context.Context, s *Session, message string, typed *bool) error {
	if !validID(s.ID) {
		return fmt.Errorf("%w: %q", errBadID, s.ID)
	}
	message = sanitize(message)
	if strings.TrimSpace(message) == "" {
		return ErrBlankMessage
	}
	message = plainText(message)
	if err := c.ensureVersion(ctx); err != nil {
		return err
	}
	now, err := c.current(ctx, s.ID)
	if err != nil {
		return err
	}
	if now.WaitingFor != "" {
		return &DialogError{Waiting: now.WaitingFor}
	}
	trusted, err := c.Trusted(now.Cwd)
	if err != nil {
		return err
	}
	if !trusted {
		return fmt.Errorf("%w: %s", ErrUntrusted, now.Cwd)
	}
	term, err := c.startAttach(ctx, s.ID)
	if err != nil {
		return err
	}
	c.log.DebugContext(ctx, "claude", slog.Any("args", []string{"attach", s.ID}), slog.String("via", "pty"))
	scr := newScreen()
	scr.drawnCursor = drawnCursor
	defer func() { _ = scr.close() }()
	defer term.hangUp(ctx, c.log, c.sendTimings.hangUp)
	gone := make(chan struct{})
	// It reads until the terminal ends, so the terminal never fills. That is
	// when claude attach exits, or hangUp closes it. The error is how this
	// system says so (EIO on Linux), and tells no more.
	go func() {
		defer close(gone)
		_, _ = io.Copy(scr, term)
	}()
	return c.typeMessage(ctx, now, term, scr, gone, message, typed)
}

// exited reports whether gone, closed when claude attach's terminal ends, is.
func exited(gone <-chan struct{}) bool {
	select {
	case <-gone:
		return true
	default:
		return false
	}
}

// current is the session id as claude lists it now, or ErrNoSession.
func (c *Client) current(ctx context.Context, id string) (*Session, error) {
	sessions, err := c.Agents(ctx, ListOptions{All: true})
	if err != nil {
		return nil, err
	}
	for i := range sessions {
		if sessions[i].ID == id {
			return &sessions[i], nil
		}
	}
	return nil, fmt.Errorf("%w: %s", ErrNoSession, id)
}

// atPrompt lists session id again and fails unless it takes typed text:
// idle, or busy, which queues it, and waiting for nothing.
func (c *Client) atPrompt(ctx context.Context, id string) error {
	s, err := c.current(ctx, id)
	switch {
	case err != nil:
		return err
	case s.WaitingFor != "":
		return &DialogError{Waiting: s.WaitingFor}
	case s.Status != statusIdle && s.Status != statusBusy:
		return &DialogError{Waiting: waitingStatus}
	}
	return nil
}

// Sanitize is message as Send keeps it: what it changes or removes is never
// typed. It is exported so that a caller can prove a text reaches Claude whole.
func Sanitize(message string) string { return sanitize(message) }

// sanitize is message with line breaks as LF, every control character
// removed except LF and tab, every format character removed except those
// emoji and words need, and the rest composed (NFC). ESC, a stray CR, DEL and
// the C1 range would otherwise be typed as keystrokes, and ESC[201~ would end
// the bracketed paste early. Claude Code drops and composes characters itself,
// so the box and the transcript wouldn't hold the message as typed.
func sanitize(message string) string {
	message = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\u2028", "\n", "\u2029", "\n").Replace(message)
	message = strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t' || isJoiner(r):
			return r
		case unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || isStripped(r):
			return -1
		}
		return r
	}, message)
	return dropLatinJoiners(norm.NFC.String(message))
}

// isStripped reports whether r is one of the characters, other than controls
// and format characters, that Claude Code always drops (2.1.358). Variation
// selectors aren't here: emoji keep theirs.
func isStripped(r rune) bool {
	switch {
	case r == '\u034f', r == '\u115f', r == '\u1160', r == '\u17b4', r == '\u17b5':
		return true
	case r >= '\u180b' && r <= '\u180d', r == '\u180f', r == '\u2065', r == '\u3164':
		return true
	}
	return r == '\uffa0' || (r >= '\ufff0' && r <= '\ufff8') || r == 0x1107f || r == 0x16fe4
}

// dropLatinJoiners is message without the joiners and non-joiners between two
// Latin letters, which Claude Code drops (2.1.358). Other scripts and emoji
// need theirs.
func dropLatinJoiners(message string) string {
	runes := []rune(message)
	kept := runes[:0]
	for i := 0; i < len(runes); i++ {
		end := i
		for end < len(runes) && (runes[end] == '\u200c' || runes[end] == '\u200d') {
			end++
		}
		if end > i && end < len(runes) && len(kept) > 0 && isLatinLetter(kept[len(kept)-1]) && isLatinLetter(runes[end]) {
			i = end
		}
		kept = append(kept, runes[i])
	}
	return string(kept)
}

func isLatinLetter(r rune) bool { return unicode.IsLetter(r) && unicode.Is(unicode.Latin, r) }

// isJoiner reports whether r is a format character that changes how its
// neighbours are drawn: the joiners, and the tags that spell a flag.
func isJoiner(r rune) bool {
	return r == '\u200c' || r == '\u200d' || (r >= 0xe0020 && r <= 0xe007f)
}

// quotePrefix makes a message that would be a command a prompt: a space
// does for "!" alone, since Claude Code trims one before a slash command or
// an exit word (2.1.358).
const quotePrefix = "> "

// isExitWord reports whether Claude Code ends the session when the box holds
// only word (2.1.358).
func isExitWord(word string) bool {
	switch word {
	case "exit", "quit", ":q", ":q!", ":wq", ":wq!":
		return true
	}
	return false
}

// plainText is message as Claude Code takes it for a prompt. One that starts
// with "!" turns the box into a shell, one that starts with "/" runs a
// command, and an exit word ends the session, so those get quotePrefix. They
// are looked for with every unseen character left out, as Claude Code drops
// many of them.
func plainText(message string) string {
	seen := strings.TrimSpace(strings.Map(func(r rune) rune {
		if IsUnseen(r) {
			return -1
		}
		return r
	}, message))
	if strings.HasPrefix(seen, "!") || strings.HasPrefix(seen, "/") || isExitWord(seen) {
		return quotePrefix + message
	}
	return message
}

// IsUnseen reports whether r draws nothing and isn't white space: format,
// private and unassigned characters, fillers, variation selectors and the
// blank braille cell.
func IsUnseen(r rune) bool {
	if unicode.IsSpace(r) {
		return false
	}
	return !unicode.IsGraphic(r) || r == '\u2800' || unicode.In(r, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector)
}

// typeMessage waits for s's prompt on scr, pastes message into term, presses
// Enter once both still agree, and waits for s's transcript to record it.
// gone is closed when claude attach's terminal ends.
func (c *Client) typeMessage(ctx context.Context, s *Session, term io.Writer, scr *screen, gone <-chan struct{}, message string, typed *bool) error {
	t := c.sendTimings
	if err := c.awaitPrompt(ctx, s.ID, scr, gone); err != nil {
		return err
	}
	since := time.Now().Truncate(time.Second).Add(-time.Second)
	*typed = true
	if _, err := io.WriteString(term, pasteStart+message+pasteEnd); err != nil {
		return leftInBox(fmt.Errorf("typing into claude attach %s: %w", s.ID, err))
	}
	if err := c.pressEnter(ctx, s.ID, term, scr, gone, message); err != nil {
		return leftInBox(err)
	}
	ok, err := c.await(ctx, t.record, func() (bool, error) { return c.Recorded(s, message, since) })
	if err == nil && !ok {
		return fmt.Errorf("%w: session %s, within %s", ErrNotDelivered, s.ID, t.record)
	}
	return err
}

// pressEnter presses Enter on the pasted message, once scr shows it in the
// box and session id still takes it.
func (c *Client) pressEnter(ctx context.Context, id string, term io.Writer, scr *screen, gone <-chan struct{}, message string) error {
	t := c.sendTimings
	held := func() bool { return holds(scr, message) }
	ok, err := c.await(ctx, t.paste, func() (bool, error) {
		if exited(gone) {
			return false, ErrAttachExited
		}
		return held(), nil
	})
	if err != nil {
		return err
	}
	if !ok {
		return &DialogError{Waiting: waitingScreen}
	}
	if err := pause(ctx, t.settle); err != nil {
		return err
	}
	if err := c.atPrompt(ctx, id); err != nil {
		return err
	}
	if exited(gone) {
		return ErrAttachExited
	}
	if !held() {
		return &DialogError{Waiting: waitingScreen}
	}
	if _, err := io.WriteString(term, "\r"); err != nil {
		return fmt.Errorf("typing into claude attach %s: %w", id, err)
	}
	return nil
}

// leftInBox is err, saying that the pasted text may be left in the input box.
func leftInBox(err error) error {
	if dialog, ok := errors.AsType[*DialogError](err); ok {
		return &DialogError{Waiting: dialog.Waiting, Pasted: true}
	}
	return fmt.Errorf("%w; %s", err, textLeft)
}

// awaitPrompt waits until session id takes typed text and scr has shown an
// empty input box for the settle time.
func (c *Client) awaitPrompt(ctx context.Context, id string, scr *screen, gone <-chan struct{}) error {
	t := c.sendTimings
	var refused error
	ok, err := c.await(ctx, t.prompt, func() (bool, error) {
		if exited(gone) {
			return false, ErrAttachExited
		}
		if !scr.ready(t.settle) {
			return false, nil
		}
		refused = c.atPrompt(ctx, id)
		if refused != nil && !errors.Is(refused, ErrDialogOpen) {
			return false, refused
		}
		// The screen may have changed while claude listed the sessions.
		return refused == nil && scr.ready(t.settle), nil
	})
	switch {
	case err != nil || ok:
		return err
	case scr.state() == screenTyped:
		return &DialogError{Waiting: waitingText}
	case scr.state() == screenReady && refused != nil:
		return refused
	}
	// Claude may say what the unrecognised screen is.
	if err := c.atPrompt(ctx, id); err != nil {
		return err
	}
	return &DialogError{Waiting: waitingScreen}
}

// await calls done every poll until it reports true or fails, or limit has
// passed, which is (false, nil).
func (c *Client) await(ctx context.Context, limit time.Duration, done func() (bool, error)) (bool, error) {
	deadline := time.Now().Add(limit)
	for {
		ok, err := done()
		if err != nil || ok {
			return ok, err
		}
		if !time.Now().Before(deadline) {
			return false, nil
		}
		if err := pause(ctx, c.sendTimings.poll); err != nil {
			return false, err
		}
	}
}

// holds reports whether the input box holds message, white space ignored
// since the box wraps and indents it, or nothing but one paste placeholder
// that counts message's line breaks. The box was empty before the paste.
func holds(scr *screen, message string) bool {
	text, ok := scr.box()
	if !ok || strings.TrimSpace(text) == "" {
		return false
	}
	return squash(text) == squash(message) || standsFor(strings.TrimSpace(text), message)
}

// standsFor reports whether box is one paste placeholder that could be
// message's: the count it shows, or its absence, matches message.
func standsFor(box, message string) bool {
	m := pastePlaceholder.FindStringSubmatch(box)
	if m == nil {
		return false
	}
	var count string
	switch n := strings.Count(message, "\n"); n {
	case 0:
	case 1:
		count = " +1 line"
	default:
		count = fmt.Sprintf(" +%d lines", n)
	}
	return m[1] == count
}

// squash is s without its white space.
func squash(s string) string { return strings.Join(strings.Fields(s), "") }

// pause waits for d, or until ctx is done.
func pause(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
