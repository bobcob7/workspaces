package claude

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"regexp"
	"strings"
	"time"
)

// ErrNotDelivered means a message typed into a session wasn't recorded in
// its transcript in time (ADR 0047).
var ErrNotDelivered = errors.New("Claude Code didn't record the message") //nolint:staticcheck // ST1005: "Claude Code" is a name.

// ErrDialogOpen means Send didn't type, or didn't press Enter, because the
// session wasn't seen at its input box (ADR 0103).
var ErrDialogOpen = errors.New("Claude Code isn't at its prompt") //nolint:staticcheck // ST1005: "Claude Code" is a name.

// DialogError is ErrDialogOpen with what was seen.
type DialogError struct {
	// Waiting is the session's waitingFor, or what else was wrong.
	Waiting string
}

func (e *DialogError) Error() string { return ErrDialogOpen.Error() + ": " + e.Waiting }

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

// pastePlaceholder is what the input box shows for a long paste.
var pastePlaceholder = regexp.MustCompile(`^\[Pasted text #\d+( \+\d+ lines)?\]$`)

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
// idle or busy, waits for nothing and shows an empty input box, pastes
// message there, checks both again and presses Enter. Then it waits until
// the transcript records message, and closes the terminal, which detaches
// and leaves the session running (ADRs 0047, 0103). A session not seen at
// its prompt is a DialogError, and no further key is sent; a folder Claude
// Code doesn't trust is ErrUntrusted; a message that isn't recorded in time
// is ErrNotDelivered.
func (c *Client) Send(ctx context.Context, s *Session, message string) error {
	if !validID(s.ID) {
		return fmt.Errorf("%w: %q", errBadID, s.ID)
	}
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
	trusted, err := c.folderTrusted(now.Cwd)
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
	scr := newScreen(ptyCols, ptyRows)
	defer func() { _ = scr.close() }()
	defer term.hangUp(ctx, c.log, c.sendTimings.hangUp)
	// It reads until the terminal is closed, so the terminal never fills.
	go func() { _, _ = io.Copy(scr, term) }()
	return c.typeMessage(ctx, now, term, scr, sanitize(message))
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

// folderTrusted reports whether dir itself is trusted in Claude Code's
// global config.
func (c *Client) folderTrusted(dir string) (bool, error) {
	if c.configFile == "" {
		return false, errors.New("reading a directory's trust: neither CLAUDE_CONFIG_DIR nor HOME is set")
	}
	cfg, err := readConfig(c.configFile)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("reading the trust of %s: %w", dir, err)
	}
	return trusted(cfg.projects[resolved(dir)]), nil
}

// sanitize is message with line breaks as LF and every control character
// removed except LF and tab: ESC, a stray CR, DEL and the C1 range would
// otherwise be typed as keystrokes, and ESC[201~ would end the bracketed
// paste early.
func sanitize(message string) string {
	message = strings.ReplaceAll(message, "\r\n", "\n")
	message = strings.ReplaceAll(message, "\r", "\n")
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || (r >= 0x20 && r != 0x7f && (r < 0x80 || r > 0x9f)) {
			return r
		}
		return -1
	}, message)
}

// typeMessage waits for s's prompt on scr, pastes message into term, presses
// Enter once both still agree, and waits for s's transcript to record it.
func (c *Client) typeMessage(ctx context.Context, s *Session, term io.Writer, scr *screen, message string) error {
	t := c.sendTimings
	if err := c.awaitPrompt(ctx, s.ID, scr); err != nil {
		return err
	}
	since := time.Now().Truncate(time.Second).Add(-time.Second)
	if _, err := io.WriteString(term, pasteStart+message+pasteEnd); err != nil {
		return fmt.Errorf("typing into claude attach %s: %w", s.ID, err)
	}
	held := func() bool { return holds(scr, message) }
	if ok, err := c.await(ctx, t.paste, func() (bool, error) { return held(), nil }); err != nil {
		return err
	} else if !ok {
		return &DialogError{Waiting: waitingScreen}
	}
	if err := pause(ctx, t.settle); err != nil {
		return err
	}
	if err := c.atPrompt(ctx, s.ID); err != nil {
		return err
	}
	if !held() {
		return &DialogError{Waiting: waitingScreen}
	}
	if _, err := io.WriteString(term, "\r"); err != nil {
		return fmt.Errorf("typing into claude attach %s: %w", s.ID, err)
	}
	ok, err := c.await(ctx, t.record, func() (bool, error) { return c.Recorded(s, message, since) })
	if err == nil && !ok {
		return fmt.Errorf("%w: session %s, within %s", ErrNotDelivered, s.ID, t.record)
	}
	return err
}

// awaitPrompt waits until session id takes typed text and scr has shown an
// empty input box for the settle time.
func (c *Client) awaitPrompt(ctx context.Context, id string, scr *screen) error {
	t := c.sendTimings
	var refused error
	ok, err := c.await(ctx, t.prompt, func() (bool, error) {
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
// since the box wraps and indents it, or nothing but one paste placeholder.
// The box was empty before the paste.
func holds(scr *screen, message string) bool {
	text, ok := scr.box()
	if !ok || strings.TrimSpace(text) == "" {
		return false
	}
	return squash(text) == squash(message) || pastePlaceholder.MatchString(strings.TrimSpace(text))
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
