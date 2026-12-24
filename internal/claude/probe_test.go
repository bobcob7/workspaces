package claude

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TEMPORARY probe: Send against a real claude. Set WS_PROBE_CLAUDE to its path.
func TestProbeRealClaude(t *testing.T) {
	bin := os.Getenv("WS_PROBE_CLAUDE")
	if bin == "" {
		t.Skip("WS_PROBE_CLAUDE is unset")
	}
	root, err := os.MkdirTemp("", "probe")
	require.NoError(t, err)
	root = resolved(root)
	cfg, cwd, home := filepath.Join(root, "cfg"), filepath.Join(root, "work"), filepath.Join(root, "home")
	for _, d := range []string{cfg, cwd, home} {
		require.NoError(t, os.MkdirAll(d, 0o700))
	}
	key := "sk-ant-api03-" + strings.Repeat("x", 40) + "probeprobeprobeprobe"
	trusted := map[string]any{trustKey: true, "hasCompletedProjectOnboarding": true}
	conf, err := json.Marshal(map[string]any{
		"hasCompletedOnboarding": true, "theme": "dark", "bypassPermissionsModeAccepted": true,
		"customApiKeyResponses": map[string]any{"approved": []string{key[len(key)-20:]}, "rejected": []string{}},
		"projects":              map[string]any{cwd: trusted, filepath.ToSlash(cwd): trusted},
	})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(cfg, ".claude.json"), conf, 0o600))
	var env []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if u := strings.ToUpper(k); strings.HasPrefix(u, "CLAUDE") || strings.HasPrefix(u, "ANTHROPIC") || u == "HOME" || u == "WS_PROBE_CLAUDE" {
			continue
		}
		env = append(env, kv)
	}
	env = append(env, "HOME="+home, "CLAUDE_CONFIG_DIR="+cfg, "ANTHROPIC_API_KEY="+key, "ANTHROPIC_BASE_URL=http://127.0.0.1:9",
		"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1", "DISABLE_AUTOUPDATER=1", "CLAUDE_CODE_MAX_RETRIES=0")
	run := func(args ...string) string {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, bin, args...)
		cmd.Env, cmd.Dir = env, cwd
		cmd.WaitDelay = 5 * time.Second
		out, err := cmd.CombinedOutput()
		t.Logf("claude %v: %v\n%s", args, err, out)
		return string(out)
	}
	run("--version")
	c := New(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelDebug})), bin, env)
	started, err := c.Start(t.Context(), StartOptions{Dir: cwd, Name: "probe"})
	require.NoError(t, err)
	t.Logf("started %+v", started)
	defer func() {
		run("stop", started.ID)
		logFiles(t, cfg)
	}()
	time.Sleep(8 * time.Second)
	run("agents", "--json", "--all")

	// What attach draws, and what a bracketed paste turns into, seen directly.
	look := func(message string) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		term, err := c.startAttach(ctx, started.ID)
		require.NoError(t, err)
		scr := newScreen()
		scr.drawnCursor = drawnCursor
		var mu sync.Mutex
		var raw bytes.Buffer
		go func() {
			_, _ = io.Copy(io.MultiWriter(scr, writerFunc(func(p []byte) (int, error) {
				mu.Lock()
				defer mu.Unlock()
				return raw.Write(p)
			})), term)
		}()
		defer func() {
			term.hangUp(ctx, c.log, 2*time.Second)
			_ = scr.close()
		}()
		time.Sleep(6 * time.Second)
		dump := func(when string) {
			lines, row := scr.linesLocked()
			mu.Lock()
			defer mu.Unlock()
			text := raw.String()
			t.Logf("%s: state=%d cursorRow=%d bytes=%d ?2004h=%t SGR2=%t\n%s", when, scr.state(), row, len(text),
				strings.Contains(text, "\x1b[?2004h"), strings.Contains(text, "\x1b[2m"), strings.Join(lines, "\n"))
			probeTail(t, text)
			i := strings.LastIndex(text, "❯")
			if i >= 0 {
				t.Logf("%s: after the glyph: %s", when, strconv.Quote(text[i:min(i+400, len(text))]))
			}
		}
		dump("empty")
		if message == "" {
			return
		}
		_, err = io.WriteString(term, pasteStart+message+pasteEnd)
		require.NoError(t, err)
		time.Sleep(3 * time.Second)
		dump("pasted " + strconv.Quote(message))
		t.Logf("holds=%t", holds(scr, message))
		// Ctrl+C clears the box.
		_, _ = io.WriteString(term, "\x03")
		time.Sleep(time.Second)
	}
	look("")
	look("alpha\nbravo\tcharlie")
	look(strings.Repeat("long line of words\n", 30) + "end")

	for _, message := range []string{
		"carry on",
		"first line\nsecond line\nthird ~ line",
		"/help me",
		"tab\there, héllo ✓ 日本 👍",
		strings.Repeat("word ", 500) + "end",
		strings.Repeat("long line of words\n", 30) + "end",
	} {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		s, err := c.current(ctx, started.ID)
		require.NoError(t, err)
		err = c.Send(ctx, s, message)
		cancel()
		t.Logf("SEND %s: err=%v status=%q waitingFor=%q", strconv.Quote(message[:min(len(message), 60)]), err, s.Status, s.WaitingFor)
		time.Sleep(5 * time.Second)
	}
	transcripts, _ := filepath.Glob(filepath.Join(cfg, "projects", "*", "*.jsonl"))
	for _, path := range transcripts {
		data, _ := os.ReadFile(path)
		for _, line := range strings.Split(string(data), "\n") {
			if strings.Contains(line, `"type":"user"`) {
				t.Logf("TRANSCRIPT %s", line[:min(len(line), 700)])
			}
		}
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

func logFiles(t *testing.T, cfg string) {
	for _, pattern := range []string{"daemon*", filepath.Join("daemon", "*")} {
		found, _ := filepath.Glob(filepath.Join(cfg, pattern))
		for _, p := range found {
			data, err := os.ReadFile(p)
			if err == nil {
				t.Logf("%s:\n%s", p, data[max(0, len(data)-1500):])
			}
		}
	}
}

// TEMPORARY: where the cursor is left, and whether it is shown, with and
// without CLAUDE_CODE_ACCESSIBILITY.
func probeTail(t *testing.T, text string) {
	t.Logf("tail: %s", strconv.Quote(text[max(0, len(text)-700):]))
	t.Logf("last ?25h=%d last ?25l=%d len=%d", strings.LastIndex(text, "\x1b[?25h"), strings.LastIndex(text, "\x1b[?25l"), len(text))
}
