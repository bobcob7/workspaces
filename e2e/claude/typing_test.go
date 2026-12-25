//go:build e2e

// Typing into a real claude's input box (ADR 0103). Claude Code doesn't
// document what Enter does when a dialog opens over text already in the box,
// so these tests are what notices a change.
package claude_test

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/charmbracelet/x/vt" //nolint:staticcheck // As internal/claude uses it.
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/claude"
	"github.com/bobcob7/workspaces/internal/ptyproc"
)

const (
	typingWait = 30 * time.Second
	holdMark   = "HOLD-REPLY"
	askMark    = "ASK-QUESTION"
)

// gateway is fake-anthropic behind a proxy that holds back the reply to a
// prompt with holdMark or askMark until release, and answers askMark with an
// AskUserQuestion call, which the fake's string-only rules can't make.
type gateway struct {
	url      string
	held     chan struct{}
	release  func()
	mu       sync.Mutex
	requests []string
}

func startGateway(t *testing.T) *gateway {
	t.Helper()
	target, err := url.Parse(startFake(t).api)
	require.NoError(t, err)
	proxy := httputil.NewSingleHostReverseProxy(target)
	released := make(chan struct{})
	g := &gateway{held: make(chan struct{}, 1), release: sync.OnceFunc(func() { close(released) })}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		g.mu.Lock()
		g.requests = append(g.requests, string(body))
		g.mu.Unlock()
		var req struct {
			Messages []map[string]any `json:"messages"`
			Tools    []map[string]any `json:"tools"`
		}
		_ = json.Unmarshal(body, &req)
		var last []byte
		for i := len(req.Messages) - 1; i >= 0 && last == nil; i-- {
			if req.Messages[i]["role"] == "user" {
				last, _ = json.Marshal(req.Messages[i]["content"])
			}
		}
		turn := len(req.Tools) > 0 && !bytes.Contains(last, []byte("tool_result"))
		ask := turn && bytes.Contains(last, []byte(askMark))
		if ask || turn && bytes.Contains(last, []byte(holdMark)) {
			select {
			case g.held <- struct{}{}:
			default:
			}
			select {
			case <-released:
			case <-r.Context().Done():
				return
			}
		}
		if ask {
			writeQuestion(w)
			return
		}
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	t.Cleanup(g.release)
	g.url = server.URL
	return g
}

// saw reports whether a request to the model held text.
func (g *gateway) saw(text string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, body := range g.requests {
		if strings.Contains(body, text) {
			return true
		}
	}
	return false
}

// forget drops the requests seen so far.
func (g *gateway) forget() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.requests = nil
}

// writeQuestion streams a reply that calls AskUserQuestion.
func writeQuestion(w http.ResponseWriter) {
	input, _ := json.Marshal(map[string]any{"questions": []any{map[string]any{
		"question": "Merge now?", "header": "Merge", "multiSelect": false,
		"options": []any{map[string]any{"label": "Yes", "description": "merge"}, map[string]any{"label": "Wait", "description": "hold"}},
	}}})
	w.Header().Set("Content-Type", "text/event-stream")
	event := func(name string, data map[string]any) {
		data["type"] = name
		out, _ := json.Marshal(data)
		_, _ = io.WriteString(w, "event: "+name+"\ndata: "+string(out)+"\n\n")
	}
	usage := map[string]any{"input_tokens": 1, "output_tokens": 1}
	event("message_start", map[string]any{"message": map[string]any{"id": "msg_question", "type": "message", "role": "assistant", "model": "claude-sonnet-5-5", "content": []any{}, "usage": usage}})
	event("content_block_start", map[string]any{"index": 0, "content_block": map[string]any{"type": "tool_use", "id": "toolu_question", "name": "AskUserQuestion", "input": map[string]any{}}})
	event("content_block_delta", map[string]any{"index": 0, "delta": map[string]any{"type": "input_json_delta", "partial_json": string(input)}})
	event("content_block_stop", map[string]any{"index": 0})
	event("message_delta", map[string]any{"delta": map[string]any{"stop_reason": "tool_use"}, "usage": usage})
	event("message_stop", map[string]any{})
}

// typingEnv is a real claude with a config, home and session folder of its
// own, talking to a gateway.
type typingEnv struct {
	bin, config, work string
	environ           []string
	client            *claude.Client
	gateway           *gateway
}

func newTypingEnv(t *testing.T) *typingEnv {
	t.Helper()
	bin := claudeBinary(t)
	home, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	e := &typingEnv{bin: bin, config: filepath.Join(home, "config"), work: filepath.Join(home, "w"), gateway: startGateway(t)}
	require.NoError(t, os.MkdirAll(e.config, 0o700))
	require.NoError(t, os.MkdirAll(e.work, 0o700))
	env := map[string]string{
		"ANTHROPIC_BASE_URL":                       e.gateway.url,
		"ANTHROPIC_AUTH_TOKEN":                     "fake",
		"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC": "1",
		"DISABLE_AUTOUPDATER":                      "1",
	}
	e.environ = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "LANG=C.UTF-8", "CLAUDE_CONFIG_DIR=" + e.config}
	for k, v := range env {
		e.environ = append(e.environ, k+"="+v)
	}
	writeJSON(t, filepath.Join(e.config, "settings.json"), map[string]any{"env": env})
	e.trust(t, true)
	e.client = claude.New(slog.New(slog.NewJSONHandler(io.Discard, nil)), bin, e.environ)
	// Stops this config folder's background service and its sessions.
	t.Cleanup(func() {
		if out, err := e.command("daemon", "stop", "--any").CombinedOutput(); err != nil {
			t.Logf("stopping claude's daemon: %v: %s", err, out)
		}
	})
	return e
}

func writeJSON(t *testing.T, path string, v any) {
	t.Helper()
	data, err := json.Marshal(v)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, data, 0o600))
}

func (e *typingEnv) trust(t *testing.T, trusted bool) {
	t.Helper()
	writeJSON(t, filepath.Join(e.config, ".claude.json"), map[string]any{
		"hasCompletedOnboarding": true,
		"projects":               map[string]any{e.work: map[string]any{"hasTrustDialogAccepted": trusted}},
	})
}

func (e *typingEnv) command(args ...string) *exec.Cmd {
	cmd := exec.CommandContext(context.Background(), e.bin, args...)
	cmd.Dir, cmd.Env = e.work, e.environ
	return cmd
}

// start runs a background session with prompt.
func (e *typingEnv) start(t *testing.T, prompt string) *claude.Session {
	t.Helper()
	out, err := e.command("--bg", "--settings", `{"worktree":{"bgIsolation":"none"}}`, "--model", "claude-sonnet-5-5", "--permission-mode", "default", "--", prompt).CombinedOutput()
	require.NoError(t, err, "%s", out)
	var found claude.Session
	require.Eventually(t, func() bool {
		sessions, err := e.client.Agents(t.Context(), claude.ListOptions{All: true})
		if err != nil || len(sessions) != 1 {
			return false
		}
		found = sessions[0]
		return found.HasProcess()
	}, typingWait, 200*time.Millisecond, "the session didn't start: %s", out)
	return &found
}

// waitFor waits until the session's status and waitingFor are these.
func (e *typingEnv) waitFor(t *testing.T, status, waitingFor string) {
	t.Helper()
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		sessions, err := e.client.Agents(t.Context(), claude.ListOptions{All: true})
		if assert.NoError(c, err) && assert.Len(c, sessions, 1) {
			assert.Equal(c, status, sessions[0].Status)
			assert.Equal(c, waitingFor, sessions[0].WaitingFor)
		}
	}, typingWait, 200*time.Millisecond)
}

// terminal is claude attach driven by the test, as a person would.
type terminal struct {
	proc *ptyproc.Proc
	mu   sync.Mutex
	term *vt.Emulator
}

func (e *typingEnv) attach(t *testing.T, id string) *terminal {
	t.Helper()
	proc, err := ptyproc.Start(ptyproc.Spec{Path: e.bin, Args: []string{"attach", id}, Dir: e.config, Env: append([]string{"TERM=xterm-256color"}, e.environ...), Cols: 120, Rows: 40})
	require.NoError(t, err)
	term := &terminal{proc: proc, term: vt.NewEmulator(120, 40)}
	go func() { _, _ = io.Copy(io.Discard, term.term) }()
	go func() { _, _ = io.Copy(term, proc) }()
	t.Cleanup(term.close)
	return term
}

func (term *terminal) Write(p []byte) (int, error) {
	term.mu.Lock()
	defer term.mu.Unlock()
	return term.term.Write(p)
}

func (term *terminal) close() {
	_ = term.proc.Close()
	term.proc.Wait()
}

func (term *terminal) typeText(t *testing.T, text string) {
	t.Helper()
	_, err := io.WriteString(term.proc, text)
	require.NoError(t, err)
}

// shows waits until the screen holds text.
func (term *terminal) shows(t *testing.T, text string) {
	t.Helper()
	var screen string
	ok := assert.Eventually(t, func() bool {
		term.mu.Lock()
		defer term.mu.Unlock()
		screen = term.term.String()
		return strings.Contains(strings.ReplaceAll(screen, "\u00a0", " "), text)
	}, typingWait, 100*time.Millisecond)
	require.True(t, ok, "no %q on the screen:\n%s", text, screen)
}

// userEntries is every user message and queued message in the session's
// transcript, as Claude Code wrote it.
func (e *typingEnv) userEntries(t *testing.T, s *claude.Session) []string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(e.config, "projects", "*", s.SessionID+".jsonl"))
	require.NoError(t, err)
	require.Len(t, paths, 1)
	data, err := os.ReadFile(paths[0])
	require.NoError(t, err)
	var entries []string
	for line := range strings.SplitSeq(string(data), "\n") {
		if strings.Contains(line, `"type":"user"`) || strings.Contains(line, `"operation":"enqueue"`) {
			entries = append(entries, line)
		}
	}
	return entries
}

func TestTyping(t *testing.T) {
	claudeBinary(t)
	long := strings.TrimSpace(strings.Repeat("a long line with a <pasted_content> tag ", 60))
	lines := strings.TrimSpace(strings.Repeat("one of many lines\n", 200))
	t.Run("a message typed into an idle session is recorded", func(t *testing.T) {
		e := newTypingEnv(t)
		s := e.start(t, "hello")
		e.waitFor(t, "idle", "")
		for _, message := range []string{
			"Your question was answered; run `ws machine inbox`",
			"first line\nsecond line\nthird line",
			long,
			lines,
		} {
			err := e.client.Send(t.Context(), s, message)
			if err != nil {
				t.Errorf("%d bytes: %v", len(message), err)
				for _, entry := range e.userEntries(t, s) {
					t.Logf("transcript: %.600s", entry)
				}
				continue
			}
			e.waitFor(t, "idle", "")
			start, _, _ := strings.Cut(message, "\n")
			start = start[:min(12, len(start))]
			assert.Eventually(t, func() bool { return e.gateway.saw(start) }, typingWait, 100*time.Millisecond, "%q didn't reach the model", start)
		}
	})
	t.Run("a long one-line message is submitted once, with or without a line break", func(t *testing.T) {
		e := newTypingEnv(t)
		s := e.start(t, "hello")
		e.waitFor(t, "idle", "")
		// The box shows these as "[Pasted text #1]", "#2 +1 line" and
		// "#3 +1 line".
		for _, m := range []struct{ mark, message string }{
			{"ONE-LINE", "ONE-LINE " + long},
			{"ENDS-IN-BREAK", "ENDS-IN-BREAK " + long + "\n"},
			{"TWO-LINES", "TWO-LINES " + long + "\n" + long},
		} {
			require.NoError(t, e.client.Send(t.Context(), s, m.message), m.mark)
			require.Eventually(t, func() bool { return e.gateway.saw(m.mark) }, typingWait, 100*time.Millisecond, "%s didn't reach the model", m.mark)
			e.waitFor(t, "idle", "")
			count := 0
			for _, entry := range e.userEntries(t, s) {
				count += strings.Count(entry, m.mark)
			}
			assert.Equal(t, 1, count, m.mark)
		}
	})
	t.Run("a long paste left in the box isn't pasted again", func(t *testing.T) {
		e := newTypingEnv(t)
		s := e.start(t, "hello")
		e.waitFor(t, "idle", "")
		person := e.attach(t, s.ID)
		person.shows(t, "❯")
		time.Sleep(time.Second)
		person.typeText(t, "\x1b[200~"+long+"\x1b[201~")
		person.shows(t, "[Pasted text #1]")
		person.close()
		for range 2 {
			err := e.client.Send(t.Context(), s, long)
			require.ErrorIs(t, err, claude.ErrDialogOpen)
			assert.Contains(t, err.Error(), "unsent text")
		}
		person = e.attach(t, s.ID)
		person.shows(t, "[Pasted text #1]")
		person.mu.Lock()
		defer person.mu.Unlock()
		assert.Equal(t, 1, strings.Count(person.term.String(), "Pasted text"))
		assert.False(t, e.gateway.saw("a long line"))
	})
	t.Run("a message typed into a busy session is queued", func(t *testing.T) {
		e := newTypingEnv(t)
		s := e.start(t, holdMark)
		<-e.gateway.held
		e.waitFor(t, "busy", "")
		for _, message := range []string{"queued while you work", long} {
			err := e.client.Send(t.Context(), s, message)
			if err != nil {
				t.Errorf("%d bytes: %v", len(message), err)
				for _, entry := range e.userEntries(t, s) {
					t.Logf("transcript: %.600s", entry)
				}
			}
		}
		e.gateway.release()
		require.Eventually(t, func() bool { return e.gateway.saw("queued while you work") }, typingWait, 100*time.Millisecond)
	})
	t.Run("a message that reads as a command arrives as plain text", func(t *testing.T) {
		e := newTypingEnv(t)
		s := e.start(t, "hello")
		e.waitFor(t, "idle", "")
		// Typed as they are, these run a shell command, open a panel or end
		// the session.
		for _, message := range []string{
			"!touch armed-by-ws",
			"\u200b!touch armed-by-ws",
			"/help",
			"\n  /clear",
			"exit",
			" :wq!",
			"!touch armed-by-ws " + long,
			"a zero\u200bwidth space",
			"\U00016fe4exit",
			"\U0001107f/help",
			"ex\U0001107fit",
			"cafe\u0301 au lait, \u212b",
			"a non\u200cjoiner",
		} {
			require.NoError(t, e.client.Send(t.Context(), s, message), "%.40q", message)
			e.waitFor(t, "idle", "")
		}
		assert.NoFileExists(t, filepath.Join(e.work, "armed-by-ws"))
		for _, entry := range e.userEntries(t, s) {
			assert.NotContains(t, entry, "<bash-input>")
			assert.NotContains(t, entry, "<command-name>")
		}
	})
	t.Run("text a person left in the box is left alone", func(t *testing.T) {
		e := newTypingEnv(t)
		s := e.start(t, "hello")
		e.waitFor(t, "idle", "")
		person := e.attach(t, s.ID)
		person.shows(t, "❯")
		time.Sleep(time.Second)
		person.typeText(t, "half typed by a person")
		person.shows(t, "half typed by a person")
		person.close()
		err := e.client.Send(t.Context(), s, "from ws")
		require.ErrorIs(t, err, claude.ErrDialogOpen)
		assert.Contains(t, err.Error(), "unsent text")
		assert.False(t, e.gateway.saw("from ws"))
	})
	t.Run("an untrusted session folder is refused", func(t *testing.T) {
		e := newTypingEnv(t)
		s := e.start(t, "hello")
		e.waitFor(t, "idle", "")
		// A running session's Claude Code writes the config back, so stop it first.
		out, err := e.command("stop", s.ID).CombinedOutput()
		require.NoError(t, err, "%s", out)
		e.waitFor(t, "", "")
		e.trust(t, false)
		require.ErrorIs(t, e.client.Send(t.Context(), s, "from ws"), claude.ErrUntrusted)
	})
	t.Run("a stopped session is woken and typed into", func(t *testing.T) {
		e := newTypingEnv(t)
		s := e.start(t, "hello")
		e.waitFor(t, "idle", "")
		out, err := e.command("stop", s.ID).CombinedOutput()
		require.NoError(t, err, "%s", out)
		e.waitFor(t, "", "")
		require.NoError(t, e.client.Send(t.Context(), s, "typed after a wake"))
		require.Eventually(t, func() bool { return e.gateway.saw("typed after a wake") }, typingWait, 100*time.Millisecond)
	})
	for _, dialog := range []struct{ name, prompt, waitingFor, shown string }{
		{"a Bash permission prompt", holdMark + " TOOL:touch made-by-test", "permission prompt", "Do you want to proceed?"},
		{"an AskUserQuestion dialog", askMark, "input needed", "Merge now?"},
	} {
		t.Run("Enter doesn't answer "+dialog.name+" opened over pasted text", func(t *testing.T) {
			e := newTypingEnv(t)
			s := e.start(t, dialog.prompt)
			<-e.gateway.held
			person := e.attach(t, s.ID)
			person.shows(t, "esc to interrupt")
			const message = "pasted before the dialog opened"
			person.typeText(t, "\x1b[200~"+message+"\x1b[201~")
			person.shows(t, "❯ "+message)
			e.gateway.release()
			person.shows(t, dialog.shown)
			e.waitFor(t, "waiting", dialog.waitingFor)
			person.typeText(t, "\r")
			time.Sleep(3 * time.Second)
			e.waitFor(t, "waiting", dialog.waitingFor)
			assert.NoFileExists(t, filepath.Join(e.work, "made-by-test"))
			err := e.client.Send(t.Context(), s, "from ws")
			require.ErrorIs(t, err, claude.ErrDialogOpen)
			assert.Contains(t, err.Error(), dialog.waitingFor)
			e.waitFor(t, "waiting", dialog.waitingFor)
			person.typeText(t, "1")
			require.Eventually(t, func() bool { return e.gateway.saw(message) }, typingWait, 100*time.Millisecond, "the message didn't reach the model")
			assert.False(t, e.gateway.saw("from ws"))
		})
	}
}
