package claudehost

import (
	"bufio"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/claude"
	"github.com/bobcob7/workspaces/internal/runner"
)

const (
	testConversation = "11111111-2222-4333-8444-555555555555"
	testAPIKey       = "sk-ant-fake-key-0001"
	waitFor          = 10 * time.Second
)

var fakeClaudePath string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "fakeclaude")
	if err != nil {
		panic(err)
	}
	fakeClaudePath = filepath.Join(dir, "fakeclaude")
	out, err := exec.CommandContext(context.Background(), "go", "build", "-o", fakeClaudePath, "./testdata/fakeclaude").CombinedOutput()
	if err != nil {
		_ = os.RemoveAll(dir)
		panic(string(out))
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code) //nolint:forbidigo // TestMain exits with the tests' code.
}

// rig is one host's files, config and fake environment.
type rig struct {
	files runner.Files
	cfg   Config
	argv  string
}

// newRig makes a rig for policy; the host env carries a fake API key.
func newRig(t *testing.T, policy string) *rig {
	t.Helper()
	state := t.TempDir()
	files := runner.FilesFor(state, "ws-1")
	argv := filepath.Join(t.TempDir(), "argv")
	run := runner.Run{
		Session: "rn-1", Kind: runner.KindClaudeHeadless, Prompt: "hi",
		Claude: &runner.ClaudeRun{Conversation: testConversation, Model: "haiku", Policy: policy},
	}
	return &rig{files: files, argv: argv, cfg: Config{
		Files: files, Run: run, Dir: t.TempDir(), ConfigDir: t.TempDir(),
		HostEnv: map[string]string{"PATH": os.Getenv("PATH"), "ANTHROPIC_API_KEY": testAPIKey, "FAKECLAUDE_ARGV": argv},
		Grace:   5 * time.Second, KillWait: 5 * time.Second, Poll: 10 * time.Millisecond,
	}}
}

// running is a host started in the background.
type running struct {
	cancel func()
	done   chan error
}

func (r *rig) start(t *testing.T) *running {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := New(r.cfg, ClientStarter{Client: claude.New(log, fakeClaudePath, nil)}, nil, nil, log)
	ctx, cancel := contextWithCancel(t)
	run := &running{cancel: cancel, done: make(chan error, 1)}
	go func() { run.done <- h.Run(ctx) }()
	t.Cleanup(func() {
		_ = r.files.RequestStop()
		select {
		case err := <-run.done:
			run.done <- err
		case <-time.After(waitFor):
			cancel()
		}
	})
	return run
}

// wait returns the error Run returned, failing the test after waitFor.
func (r *running) wait(t *testing.T) error {
	t.Helper()
	select {
	case err := <-r.done:
		r.done <- err
		return err
	case <-time.After(waitFor):
		require.FailNow(t, "the host did not return")
		return nil
	}
}

// awaitStatus waits until ok accepts status.json.
func (r *rig) awaitStatus(t *testing.T, what string, ok func(*runner.Status) bool) runner.Status {
	t.Helper()
	var st runner.Status
	require.Eventually(t, func() bool {
		got, err := r.files.ReadStatus()
		if err != nil {
			return false
		}
		st = got
		return ok(&st)
	}, waitFor, 10*time.Millisecond, what)
	return st
}

func idleWithTurns(n int) func(*runner.Status) bool {
	return func(st *runner.Status) bool { return st.State == "idle" && st.Turns == n }
}

// seedConversation writes the transcript claude keeps for testConversation
// and returns the config dir it is in, as claude has it once it took a turn.
func seedConversation(t *testing.T) string {
	t.Helper()
	base := t.TempDir()
	seedIn(t, base)
	return base
}

// seedIn writes testConversation's transcript under the config dir base.
func seedIn(t *testing.T, base string) {
	t.Helper()
	dir := filepath.Join(base, "projects", "-work-x")
	require.NoError(t, os.MkdirAll(dir, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, testConversation+".jsonl"), []byte("{}\n"), 0o600))
}

func TestConversationOnDisk(t *testing.T) {
	t.Parallel()
	t.Run("the run's config dir is searched first", func(t *testing.T) {
		t.Parallel()
		base := t.TempDir()
		seedIn(t, base)
		assert.True(t, conversationOnDisk(map[string]string{"CLAUDE_CONFIG_DIR": t.TempDir()}, base, testConversation))
	})
	t.Run("the host env's CLAUDE_CONFIG_DIR is the default", func(t *testing.T) {
		t.Parallel()
		base := t.TempDir()
		seedIn(t, base)
		assert.True(t, conversationOnDisk(map[string]string{"CLAUDE_CONFIG_DIR": base, "HOME": t.TempDir()}, "", testConversation))
	})
	t.Run("without CLAUDE_CONFIG_DIR the default is HOME's .claude", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		seedIn(t, filepath.Join(home, ".claude"))
		assert.True(t, conversationOnDisk(map[string]string{"HOME": home}, "", testConversation))
	})
	t.Run("a missing transcript is false", func(t *testing.T) {
		t.Parallel()
		assert.False(t, conversationOnDisk(map[string]string{"CLAUDE_CONFIG_DIR": t.TempDir()}, "", testConversation))
	})
	t.Run("an empty conversation id is false even when a .jsonl exists", func(t *testing.T) {
		t.Parallel()
		base := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(base, "projects", "-work-x"), 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(base, "projects", "-work-x", ".jsonl"), []byte("{}\n"), 0o600))
		assert.False(t, conversationOnDisk(map[string]string{"CLAUDE_CONFIG_DIR": base}, "", ""))
	})
	t.Run("no config dir at all is false", func(t *testing.T) {
		t.Parallel()
		assert.False(t, conversationOnDisk(map[string]string{}, "", testConversation))
	})
}

// kinds lists the transcript's event kinds in order.
func (r *rig) kinds(t *testing.T) []string {
	t.Helper()
	var kinds []string
	for _, ev := range r.transcript(t) {
		kinds = append(kinds, fmt.Sprint(ev["kind"]))
	}
	return kinds
}

func (r *rig) transcript(t *testing.T) []map[string]any {
	t.Helper()
	f, err := os.Open(r.files.Transcript())
	require.NoError(t, err)
	defer f.Close()
	var out []map[string]any
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		var ev map[string]any
		require.NoError(t, json.Unmarshal(sc.Bytes(), &ev))
		out = append(out, ev)
	}
	return out
}

// events returns the transcript events of one kind.
func (r *rig) events(t *testing.T, kind string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, ev := range r.transcript(t) {
		if ev["kind"] == kind {
			out = append(out, ev)
		}
	}
	return out
}

// starts returns each claude start's argv recorded by the fake.
func (r *rig) starts(t *testing.T) [][]string {
	t.Helper()
	data, err := os.ReadFile(r.argv)
	require.NoError(t, err)
	var out [][]string
	for line := range strings.SplitSeq(strings.TrimSpace(string(data)), "\n") {
		if line == "START" {
			out = append(out, nil)
			continue
		}
		out[len(out)-1] = append(out[len(out)-1], line)
	}
	return out
}

func (r *rig) inbox() Inbox { return Inbox{Dir: filepath.Join(r.files.Dir, "inbox")} }

func TestHost_Run(t *testing.T) {
	t.Parallel()
	t.Run("a first start passes --session-id, writes the prompt and reaches idle", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "auto")
		h := r.start(t)
		st := r.awaitStatus(t, "idle with one result", idleWithTurns(1))
		assert.Equal(t, os.Getpid(), st.PID)
		assert.True(t, st.ConversationStarted)
		assert.Equal(t, "env", st.TokenSource)
		assert.Equal(t, testConversation, st.Conversation)
		assert.Equal(t, "claude", st.Provider)
		assert.Nil(t, st.Exit)
		starts := r.starts(t)
		require.Len(t, starts, 1)
		assert.Contains(t, starts[0], "--session-id")
		assert.Contains(t, starts[0], testConversation)
		assert.NotContains(t, starts[0], "--resume")
		assert.Equal(t, []string{"user", "start", "response", "result"}, r.kinds(t)[0:4])
		require.NoError(t, r.files.RequestStop())
		require.NoError(t, h.wait(t))
	})
	t.Run("a resume with no conversation on disk starts it fresh and writes the prompt", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "auto")
		r.cfg.Resume = true
		r.cfg.HostEnv["CLAUDE_CONFIG_DIR"] = t.TempDir()
		r.start(t)
		st := r.awaitStatus(t, "idle with one result", idleWithTurns(1))
		assert.True(t, st.ConversationStarted)
		starts := r.starts(t)
		require.Len(t, starts, 1)
		assert.Contains(t, starts[0], "--session-id")
		assert.NotContains(t, starts[0], "--resume")
		assert.Len(t, r.events(t, "user"), 1)
	})
	t.Run("a host killed after claude's init and before its first turn starts fresh", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "auto")
		r.cfg.Run.Prompt = "init-hang"
		h := r.start(t)
		require.Eventually(t, func() bool {
			data, err := os.ReadFile(r.files.Transcript())
			return err == nil && strings.Contains(string(data), `"kind":"start"`)
		}, waitFor, 10*time.Millisecond, "claude's init was not recorded")
		h.cancel()
		_ = h.wait(t)
		r.cfg.Resume = true
		r.cfg.Run.Prompt = "hi"
		r.start(t)
		r.awaitStatus(t, "idle with one result", idleWithTurns(1))
		starts := r.starts(t)
		require.Len(t, starts, 2)
		assert.Contains(t, starts[1], "--session-id")
		assert.NotContains(t, starts[1], "--resume")
	})
	t.Run("a resume passes --resume and writes no prompt", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "auto")
		r.cfg.Resume = true
		r.cfg.HostEnv["CLAUDE_CONFIG_DIR"] = seedConversation(t)
		r.start(t)
		st := r.awaitStatus(t, "idle without a turn", func(st *runner.Status) bool { return st.State == "idle" })
		assert.Zero(t, st.Turns)
		assert.Equal(t, 1, st.Restarts)
		starts := r.starts(t)
		require.Len(t, starts, 1)
		assert.Contains(t, starts[0], "--resume")
		assert.NotContains(t, starts[0], "--session-id")
		assert.Empty(t, r.events(t, "user"))
		assert.Equal(t, "resume", r.events(t, "restart")[0]["reason"])
	})
	t.Run("an inbox user item reaches claude and a second result follows", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "auto")
		r.start(t)
		r.awaitStatus(t, "first result", idleWithTurns(1))
		require.NoError(t, r.inbox().Put(InboxItem{Type: "user", Text: "again"}))
		r.awaitStatus(t, "second result", idleWithTurns(2))
		users := r.events(t, "user")
		require.Len(t, users, 2)
		assert.Equal(t, "again", users[1]["text"])
	})
	t.Run("ask with no rule parks the session until an approve item allows it", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "ask")
		r.cfg.Run.Prompt = "ask touch x"
		r.start(t)
		st := r.awaitStatus(t, "needs approval", func(st *runner.Status) bool { return st.State == "needs_approval" })
		require.NotNil(t, st.Pending)
		assert.Equal(t, "req-1", st.Pending.RequestID)
		assert.Equal(t, "Bash", st.Pending.Tool)
		require.NoError(t, r.inbox().Put(InboxItem{Type: "approve", RequestID: "req-1", Allow: true}))
		r.awaitStatus(t, "idle after the answer", idleWithTurns(1))
		approvals := r.events(t, "approval")
		require.Len(t, approvals, 1)
		assert.Equal(t, "person", approvals[0]["by"])
		assert.Equal(t, true, approvals[0]["allow"])
		assert.Equal(t, "allowed touch x", r.events(t, "result")[0]["text"])
	})
	t.Run("ask answers by policy from an allow rule, and a deny rule wins", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "ask")
		r.cfg.Run.Prompt = "ask go test ./..."
		r.cfg.Run.Claude.Allow = []string{"Bash(go *)", "Bash(rm *)"}
		r.cfg.Run.Claude.Deny = []string{"Bash(rm *)"}
		r.start(t)
		r.awaitStatus(t, "first turn", idleWithTurns(1))
		require.NoError(t, r.inbox().Put(InboxItem{Type: "user", Text: "ask rm -rf x"}))
		r.awaitStatus(t, "second turn", idleWithTurns(2))
		approvals := r.events(t, "approval")
		require.Len(t, approvals, 2)
		assert.Equal(t, "policy", approvals[0]["by"])
		assert.Equal(t, true, approvals[0]["allow"])
		assert.Equal(t, "policy", approvals[1]["by"])
		assert.Equal(t, false, approvals[1]["allow"])
	})
	t.Run("an unanswered approval is denied after approval_timeout", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "ask")
		r.cfg.Run.Prompt = "ask touch x"
		r.cfg.Run.Claude.ApprovalTimeout = 100 * time.Millisecond
		r.start(t)
		r.awaitStatus(t, "idle after the timeout", idleWithTurns(1))
		approvals := r.events(t, "approval")
		require.Len(t, approvals, 1)
		assert.Equal(t, "timeout", approvals[0]["by"])
		assert.Equal(t, false, approvals[0]["allow"])
		assert.Contains(t, r.events(t, "result")[0]["text"], "denied")
	})
	t.Run("an approve item for another request leaves the session parked", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "ask")
		r.cfg.Run.Prompt = "ask touch x"
		r.start(t)
		r.awaitStatus(t, "needs approval", func(st *runner.Status) bool { return st.State == "needs_approval" })
		require.NoError(t, r.inbox().Put(InboxItem{Type: "approve", RequestID: "other", Allow: true}))
		time.Sleep(150 * time.Millisecond)
		st, err := r.files.ReadStatus()
		require.NoError(t, err)
		assert.Equal(t, "needs_approval", st.State)
		assert.Empty(t, r.events(t, "approval"))
	})
	t.Run("a stop with an approval pending denies it first", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "ask")
		r.cfg.Run.Prompt = "ask touch x"
		h := r.start(t)
		r.awaitStatus(t, "needs approval", func(st *runner.Status) bool { return st.State == "needs_approval" })
		require.NoError(t, r.files.RequestStop())
		require.NoError(t, h.wait(t))
		approvals := r.events(t, "approval")
		require.Len(t, approvals, 1)
		assert.Equal(t, false, approvals[0]["allow"])
	})
	t.Run("a late approve item for a request that timed out changes nothing", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "ask")
		r.cfg.Run.Prompt = "ask touch x"
		r.cfg.Run.Claude.ApprovalTimeout = 50 * time.Millisecond
		r.start(t)
		r.awaitStatus(t, "idle after the timeout", idleWithTurns(1))
		require.NoError(t, r.inbox().Put(InboxItem{Type: "approve", RequestID: "req-1", Allow: true}))
		time.Sleep(100 * time.Millisecond)
		assert.Len(t, r.events(t, "approval"), 1)
	})
	t.Run("the stop file closes stdin and records exit stopped", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "auto")
		h := r.start(t)
		r.awaitStatus(t, "idle", idleWithTurns(1))
		require.NoError(t, r.files.RequestStop())
		require.NoError(t, h.wait(t))
		st, err := r.files.ReadStatus()
		require.NoError(t, err)
		require.NotNil(t, st.Exit)
		assert.Equal(t, "stopped", *st.Exit)
		assert.Equal(t, "stopped", st.State)
		exits := r.events(t, "exit")
		require.Len(t, exits, 1)
		assert.Equal(t, "stopped", exits[0]["reason"])
		assert.InDelta(t, 0, exits[0]["code"], 0)
	})
	t.Run("a claude that ignores SIGTERM is killed after the kill wait", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "auto")
		r.cfg.HostEnv["FAKECLAUDE_TERM_MS"] = "2000"
		r.cfg.Grace = 100 * time.Millisecond
		r.cfg.KillWait = 200 * time.Millisecond
		r.cfg.Run.Prompt = "hang"
		h := r.start(t)
		r.awaitStatus(t, "working", func(st *runner.Status) bool { return st.State == "working" || st.State == "starting" })
		require.Eventually(t, func() bool { return len(r.starts2(t)) == 1 }, waitFor, 10*time.Millisecond)
		begin := time.Now()
		require.NoError(t, r.files.RequestStop())
		require.NoError(t, h.wait(t))
		assert.Less(t, time.Since(begin), 1500*time.Millisecond, "SIGKILL ended it before the 2 s SIGTERM wait")
		st, err := r.files.ReadStatus()
		require.NoError(t, err)
		require.NotNil(t, st.Exit)
		assert.Equal(t, "stopped", *st.Exit)
	})
	t.Run("a context that ends runs the same stop", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "auto")
		h := r.start(t)
		r.awaitStatus(t, "idle", idleWithTurns(1))
		h.cancel()
		require.NoError(t, h.wait(t))
		st, err := r.files.ReadStatus()
		require.NoError(t, err)
		require.NotNil(t, st.Exit)
		assert.Equal(t, "stopped", *st.Exit)
	})
	t.Run("claude dying is an error and leaves exit unset", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "auto")
		r.cfg.Run.Prompt = "die"
		h := r.start(t)
		err := h.wait(t)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "code 3")
		st, readErr := r.files.ReadStatus()
		require.NoError(t, readErr)
		assert.Nil(t, st.Exit)
		require.NotNil(t, st.ExitMessage)
		assert.Contains(t, r.kinds(t), "exit")
		assert.Equal(t, "crashed", r.events(t, "exit")[0]["reason"])
	})
	t.Run("a missing conversation is a failed exit and not an error", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "auto")
		r.cfg.Resume = true
		r.cfg.HostEnv["FAKECLAUDE_MISSING"] = "1"
		r.cfg.Run.Claude.ConfigDir = "/cfg/x"
		require.NoError(t, r.files.WriteStatus(&runner.Status{ConversationStarted: true}))
		h := r.start(t)
		require.NoError(t, h.wait(t))
		st, err := r.files.ReadStatus()
		require.NoError(t, err)
		require.NotNil(t, st.Exit)
		assert.Equal(t, "failed", *st.Exit)
		assert.Equal(t, "conversation missing in /cfg/x", st.Detail)
		assert.Equal(t, "failed", st.State)
	})
	t.Run("a token file's value appears in no file under the state dir", func(t *testing.T) {
		t.Parallel()
		const canary = "CANARY-oauth-token-8f3a1c"
		r := newRig(t, "auto")
		delete(r.cfg.HostEnv, "ANTHROPIC_API_KEY")
		path := DefaultTokenFile(r.cfg.ConfigDir)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
		require.NoError(t, os.WriteFile(path, []byte(canary+"\n"), 0o600))
		r.cfg.Run.Prompt = "leak"
		h := r.start(t)
		st := r.awaitStatus(t, "idle", idleWithTurns(1))
		assert.Equal(t, "file", st.TokenSource)
		require.NoError(t, r.files.RequestStop())
		require.NoError(t, h.wait(t))
		assert.Contains(t, r.events(t, "result")[0]["text"], "[redacted]")
		found := 0
		stateDir := filepath.Dir(r.files.Dir)
		require.NoError(t, filepath.WalkDir(stateDir, func(p string, d os.DirEntry, err error) error {
			require.NoError(t, err)
			if d.IsDir() {
				return nil
			}
			data, readErr := os.ReadFile(p)
			require.NoError(t, readErr)
			if strings.Contains(string(data), canary) {
				found++
				t.Errorf("the token appears in %s", p)
			}
			return nil
		}))
		assert.Zero(t, found)
		raw, err := os.ReadFile(filepath.Join(r.files.Dir, "stream.jsonl"))
		require.NoError(t, err)
		assert.Contains(t, string(raw), "token=[redacted]")
	})
	t.Run("an unreadable token file is a failed exit and not an error", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "auto")
		delete(r.cfg.HostEnv, "ANTHROPIC_API_KEY")
		path := DefaultTokenFile(r.cfg.ConfigDir)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
		require.NoError(t, os.WriteFile(path, []byte("tok-1234"), 0o644))
		require.NoError(t, r.start(t).wait(t))
		st, err := r.files.ReadStatus()
		require.NoError(t, err)
		require.NotNil(t, st.Exit)
		assert.Equal(t, "failed", *st.Exit)
		assert.Empty(t, r.starts2(t), "claude was never started")
	})
	t.Run("an idle session closes claude after idle_exit and restarts it on a message", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "auto")
		r.cfg.Run.Claude.IdleExit = 200 * time.Millisecond
		r.start(t)
		r.awaitStatus(t, "first result", idleWithTurns(1))
		require.Eventually(t, func() bool {
			for _, ev := range r.transcript(t) {
				if ev["kind"] == "exit" && ev["reason"] == "idle_exit" {
					return true
				}
			}
			return false
		}, waitFor, 10*time.Millisecond)
		st, err := r.files.ReadStatus()
		require.NoError(t, err)
		assert.Nil(t, st.Exit)
		assert.Equal(t, "idle", st.State)
		require.NoError(t, r.inbox().Put(InboxItem{Type: "user", Text: "wake"}))
		r.awaitStatus(t, "second result", idleWithTurns(2))
		starts := r.starts(t)
		require.Len(t, starts, 2)
		assert.Contains(t, starts[1], "--resume")
	})
	t.Run("an unknown policy is an error before anything starts", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "yolo")
		err := r.start(t).wait(t)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "unknown policy")
	})
	t.Run("a run without a claude table is an error", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "auto")
		r.cfg.Run.Claude = nil
		require.Error(t, r.start(t).wait(t))
	})
}

// starts2 is starts that tolerates a missing argv file.
func (r *rig) starts2(t *testing.T) [][]string {
	t.Helper()
	if _, err := os.Stat(r.argv); err != nil {
		return nil
	}
	return r.starts(t)
}

func TestHost_Run_argv(t *testing.T) {
	t.Parallel()
	tests := []struct {
		policy string
		want   []string
		not    []string
	}{
		{"auto", []string{"--permission-mode", "auto", "--permission-prompts", "none"}, []string{"--permission-prompt-tool"}},
		{"accept-edits", []string{"acceptEdits", "--permission-prompts", "none"}, []string{"--permission-prompt-tool"}},
		{"bypass", []string{"bypassPermissions"}, []string{"--permission-prompts", "--permission-prompt-tool"}},
		{"ask", []string{"--permission-mode", "default", "--permission-prompt-tool", "stdio"}, []string{"--permission-prompts"}},
	}
	for _, tt := range tests {
		t.Run(tt.policy, func(t *testing.T) {
			t.Parallel()
			r := newRig(t, tt.policy)
			r.start(t)
			r.awaitStatus(t, "idle", idleWithTurns(1))
			starts := r.starts(t)
			require.Len(t, starts, 1)
			for _, w := range tt.want {
				assert.Contains(t, starts[0], w)
			}
			for _, n := range tt.not {
				assert.NotContains(t, starts[0], n)
			}
		})
	}
}

func TestRuleMatches(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, rule, tool, command string
		want                      bool
	}{
		{"a bare tool name matches the tool", "Read", "Read", "", true},
		{"a bare tool name does not match another tool", "Read", "Edit", "", false},
		{"a bash prefix glob matches", "Bash(git *)", "Bash", "git status", true},
		{"a bash prefix glob needs the prefix", "Bash(git *)", "Bash", "sgit status", false},
		{"a glob without a space matches the bare command", "Bash(ws restart*)", "Bash", "ws restart", true},
		{"a bash rule does not match another tool", "Bash(git *)", "Read", "git status", false},
		{"a pattern with no star must match exactly", "Bash(make)", "Bash", "make", true},
		{"a pattern with no star does not match a longer command", "Bash(make)", "Bash", "make all", false},
		{"a star in the middle matches", "Bash(go * ./...)", "Bash", "go test ./...", true},
		{"a pattern on another tool never matches", "Read(/x/*)", "Read", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, ruleMatches(tt.rule, tt.tool, tt.command))
		})
	}
}

func TestDecide(t *testing.T) {
	t.Parallel()
	req := func(tool, input string) *claude.StreamControl {
		return &claude.StreamControl{Tool: tool, Input: []byte(input)}
	}
	t.Run("an allow rule allows", func(t *testing.T) {
		t.Parallel()
		allow, ok := decide(req("Bash", `{"command":"go test"}`), []string{"Bash(go *)"}, nil)
		assert.True(t, ok)
		assert.True(t, allow)
	})
	t.Run("a deny rule wins over an allow rule", func(t *testing.T) {
		t.Parallel()
		allow, ok := decide(req("Bash", `{"command":"rm -rf /"}`), []string{"Bash(rm *)"}, []string{"Bash(rm *)"})
		assert.True(t, ok)
		assert.False(t, allow)
	})
	t.Run("no rule leaves the decision to a person", func(t *testing.T) {
		t.Parallel()
		_, ok := decide(req("Bash", `{"command":"curl x"}`), []string{"Bash(go *)"}, nil)
		assert.False(t, ok)
	})
	t.Run("a tool name rule allows any input", func(t *testing.T) {
		t.Parallel()
		allow, ok := decide(req("Write", `{"file_path":"/x"}`), []string{"Write"}, nil)
		assert.True(t, ok)
		assert.True(t, allow)
	})
}

func TestStreamLog_write(t *testing.T) {
	t.Parallel()
	t.Run("rotates to stream.1.jsonl at the limit", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		l, err := openStreamLog(filepath.Join(dir, "stream.jsonl"), 20)
		require.NoError(t, err)
		require.NoError(t, l.write("0123456789")) // 11 bytes
		require.NoError(t, l.write("abcdefghij")) // would pass 20: rotates
		require.NoError(t, l.close())
		old, err := os.ReadFile(filepath.Join(dir, "stream.1.jsonl"))
		require.NoError(t, err)
		assert.Equal(t, "0123456789\n", string(old))
		cur, err := os.ReadFile(filepath.Join(dir, "stream.jsonl"))
		require.NoError(t, err)
		assert.Equal(t, "abcdefghij\n", string(cur))
	})
}

func contextWithCancel(t *testing.T) (context.Context, func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	return ctx, cancel
}
