//go:build e2e && unix

package claude_test

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/daemon"
)

// The claude-headless scenarios (design section 10, rows 3-6): the built ws
// and its own daemon, in temporary directories, run a real claude against
// fake-anthropic. The credential is a canary in a token file, and
// ANTHROPIC_API_KEY is never set, so nothing reaches Anthropic.

const (
	canary     = "sk-ant-oat01-CANARY-e2e-0123456789"
	wsWait     = 2 * time.Minute
	signedOut  = 15 * time.Second
	pollEvery  = 100 * time.Millisecond
	resumeWait = 90 * time.Second
)

// hlEnv is one scenario's world: a config dir, a home, a Claude config dir,
// a daemon socket dir, a bare upstream o/n and a parent workspace.
type hlEnv struct {
	root, configDir, home, claudeDir, runtime, bin, gitConf, upstream string
	fake                                                              fakeServer
	parent                                                            string
	outputs                                                           []string
	// extraEnv is appended to the environment of every ws and daemon the
	// scenario starts (WS_DAEMON_AUTOSTART=0 for the daemon-down scenarios).
	extraEnv []string
	// daemonPID is the pid of the daemon startDaemon started last.
	daemonPID int
}

// wsRun is the outcome of one ws invocation.
type hlRun struct {
	Stdout, Stderr string
	Code           int
}

func newHLEnv(t *testing.T) *hlEnv {
	t.Helper()
	claudeBin := claudeBinary(t)
	fake := startFake(t)
	root, err := os.MkdirTemp("", "wshl") //nolint:usetesting // short: unix socket paths are limited.
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	e := &hlEnv{
		root: root, fake: fake,
		configDir: filepath.Join(root, "cfg"), home: filepath.Join(root, "home"),
		claudeDir: filepath.Join(root, "claudecfg"), runtime: filepath.Join(root, "run"),
		bin:     filepath.Join(root, "bin"),
		gitConf: filepath.Join(root, "gitconfig"), upstream: filepath.Join(root, "up"),
	}
	for _, dir := range []string{e.configDir, e.home, e.claudeDir, e.bin, e.upstream} {
		require.NoError(t, os.MkdirAll(dir, 0o755))
	}
	require.NoError(t, os.Mkdir(e.runtime, 0o700))
	ws, err := filepath.Abs(filepath.Join("..", "..", "bin", "ws"))
	require.NoError(t, err)
	_, err = os.Stat(ws)
	require.NoError(t, err, "build it first: make build")
	require.NoError(t, os.Symlink(ws, filepath.Join(e.bin, "ws")))
	e.writeClaude(t, claudeBin, "2.1.337")
	body := fmt.Sprintf("[url %q]\n\tinsteadOf = https://example.test/\n[user]\n\tname = t\n\temail = t@example.test\n[init]\n\tdefaultBranch = main\n", e.upstream+"/")
	require.NoError(t, os.WriteFile(e.gitConf, []byte(body), 0o600))
	repo, seed := filepath.Join(e.upstream, "o", "n.git"), filepath.Join(e.upstream, "seed")
	e.git(t, "init", "-q", "--bare", repo)
	e.git(t, "init", "-q", seed)
	e.git(t, "-C", seed, "commit", "-q", "--allow-empty", "-m", "init")
	e.git(t, "-C", seed, "push", "-q", repo, "HEAD:refs/heads/main")
	require.NoError(t, os.WriteFile(filepath.Join(e.configDir, "config.toml"), []byte("[defaults]\nowners = [\"o\"]\nhost = \"example.test\"\n\n[runner.roles.busy]\nrunner = \"claude-headless\"\nclaude_policy = \"bypass\"\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(e.configDir, "secrets.env"), nil, 0o600))
	tokenFile := filepath.Join(root, "token")
	require.NoError(t, os.WriteFile(tokenFile, []byte(canary+"\n"), 0o600))
	e.startDaemon(t, tokenFile)
	t.Cleanup(func() { e.logRunnerFiles(t) })
	e.parent = e.makeParent(t)
	return e
}

// writeClaude installs bin/claude: a wrapper that answers the version and the
// background-session commands of a person's `ws claude` itself, so the parent
// workspace never starts a real --bg session, and runs the real claude at
// target for everything else, which is what the headless host starts.
func (e *hlEnv) writeClaude(t *testing.T, target, version string) {
	t.Helper()
	script := fmt.Sprintf(`#!/bin/sh
case "$1" in
--version) echo "%s (Claude Code)"; exit 0;;
agents) printf '[{"id":"0a1b2c3d1","sessionId":"s-1","name":"fake","cwd":"/","kind":"background","state":"idle","status":"idle","pid":1,"startedAt":1}]\n'; exit 0;;
--bg) echo "backgrounded · 0a1b2c3d1 · parent"; exit 0;;
esac
exec %q "$@"
`, version, target)
	require.NoError(t, os.WriteFile(filepath.Join(e.bin, "claude"), []byte(script), 0o700))
}

// logRunnerFiles logs each child's runner.log and status.json when the test
// failed, for the person reading the failure.
func (e *hlEnv) logRunnerFiles(t *testing.T) {
	t.Helper()
	if !t.Failed() {
		return
	}
	if data, err := os.ReadFile(filepath.Join(e.root, "daemon.log")); err == nil {
		t.Logf("daemon.log:\n%s", data)
	}
	files, _ := filepath.Glob(filepath.Join(e.configDir, "state", "*", "runner", "*"))
	for _, f := range files {
		if base := filepath.Base(f); base == "runner.log" || base == "status.json" || base == "transcript.jsonl" {
			data, _ := os.ReadFile(f)
			t.Logf("%s:\n%s", f, data)
		}
	}
}

func (e *hlEnv) git(t *testing.T, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", args...)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + e.home, "GIT_CONFIG_GLOBAL=" + e.gitConf, "GIT_CONFIG_NOSYSTEM=1"}
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "git %v: %s", args, out)
}

// environ is the whole environment of ws and of the daemon: ANTHROPIC_API_KEY
// is not in it, WS_CLAUDE_TOKEN_FILE is, and claude is the real one.
func (e *hlEnv) environ(tokenFile, path string) []string {
	env := []string{
		"PATH=" + path, "HOME=" + e.home, "TERM=dumb", "LANG=C.UTF-8",
		"XDG_RUNTIME_DIR=" + e.runtime, "WS_CONFIG_DIR=" + e.configDir,
		"CLAUDE_CONFIG_DIR=" + e.claudeDir,
		"GIT_CONFIG_GLOBAL=" + e.gitConf, "GIT_CONFIG_NOSYSTEM=1",
		"ANTHROPIC_BASE_URL=" + e.fake.api,
		"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1", "DISABLE_AUTOUPDATER=1",
	}
	if tokenFile != "" {
		env = append(env, "WS_CLAUDE_TOKEN_FILE="+tokenFile)
	}
	return append(env, e.extraEnv...)
}

func (e *hlEnv) path() string {
	return e.bin + string(os.PathListSeparator) + "/usr/bin:/bin:" + filepath.Dir(mustLookPath("git"))
}

func mustLookPath(name string) string {
	p, err := exec.LookPath(name)
	if err != nil {
		return "/usr/bin/" + name
	}
	return p
}

// startDaemon runs `ws daemon run` in the scenario's world, so every host it
// starts has the fake's URL and the token file in its environment, and stops
// it with `ws daemon stop` against the same temp config dir when the test ends.
func (e *hlEnv) startDaemon(t *testing.T, tokenFile string) {
	t.Helper()
	log, err := os.OpenFile(filepath.Join(e.root, "daemon.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	require.NoError(t, err)
	ws := filepath.Join(e.bin, "ws")
	cmd := exec.Command(ws, "daemon", "run") //nolint:noctx // stopped by ws daemon stop below.
	cmd.Env = e.environ(tokenFile, e.path())
	cmd.Dir = e.home
	cmd.Stdout, cmd.Stderr = log, log
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	require.NoError(t, cmd.Start())
	e.daemonPID = cmd.Process.Pid
	exited := make(chan struct{})
	go func() { _ = cmd.Wait(); close(exited) }()
	t.Cleanup(func() {
		stop := exec.Command(ws, "daemon", "stop") //nolint:noctx // bounded by the daemon.
		stop.Env = e.environ(tokenFile, e.path())
		_ = stop.Run()
		select {
		case <-exited:
		case <-time.After(30 * time.Second):
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		_ = log.Close()
	})
	require.Eventually(t, func() bool {
		res := e.run(t, e.home, e.path(), "daemon", "status")
		return res.Code == 0 && strings.Contains(res.Stdout, "running")
	}, 30*time.Second, 200*time.Millisecond, "the daemon did not start")
}

// makeParent makes the workspace ws commands act for, with the stand-in claude.
func (e *hlEnv) makeParent(t *testing.T) string {
	t.Helper()
	res := e.run(t, e.home, e.path(), "claude", "--json", "--name", "parent", "o/n", "--", "x")
	require.Zero(t, res.Code, res.Stderr)
	var got struct {
		Path string `json:"path"`
	}
	require.NoError(t, json.Unmarshal([]byte(res.Stdout), &got))
	require.NotEmpty(t, got.Path)
	_, statErr := os.Stat(got.Path)
	require.NoError(t, statErr, "stdout %s", res.Stdout)
	return got.Path
}

// run runs ws in dir with PATH path. Output goes to files, and is kept for
// the canary check.
func (e *hlEnv) run(t *testing.T, dir, path string, args ...string) hlRun {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), wsWait)
	defer cancel()
	out, errf := filepath.Join(t.TempDir(), "out"), filepath.Join(t.TempDir(), "err")
	of, err := os.Create(out)
	require.NoError(t, err)
	ef, err := os.Create(errf)
	require.NoError(t, err)
	cmd := exec.CommandContext(ctx, filepath.Join(e.bin, "ws"), args...)
	cmd.Dir = dir
	cmd.Env = e.environ(filepath.Join(e.root, "token"), path)
	cmd.Stdout, cmd.Stderr = of, ef
	code := 0
	var exitErr *exec.ExitError
	if runErr := cmd.Run(); errors.As(runErr, &exitErr) {
		code = exitErr.ExitCode()
	} else {
		require.NoError(t, runErr)
	}
	require.NoError(t, of.Close())
	require.NoError(t, ef.Close())
	stdout, err := os.ReadFile(out)
	require.NoError(t, err)
	stderr, err := os.ReadFile(errf)
	require.NoError(t, err)
	e.outputs = append(e.outputs, string(stdout), string(stderr))
	return hlRun{Stdout: string(stdout), Stderr: string(stderr), Code: code}
}

// ws runs ws in the parent workspace, as the scenario's agent would.
func (e *hlEnv) ws(t *testing.T, args ...string) hlRun {
	t.Helper()
	return e.run(t, e.parent, e.path(), args...)
}

// spawn starts a claude-headless child with prompt and returns its workspace id.
func (e *hlEnv) spawn(t *testing.T, prompt string) string {
	t.Helper()
	id, _, _ := e.spawnIDs(t, prompt)
	return id
}

// spawnIDs is spawn, and also the session and conversation_id spawn printed.
func (e *hlEnv) spawnIDs(t *testing.T, prompt string) (id, session, conversation string) {
	t.Helper()
	res := e.ws(t, "machine", "spawn", "--json", "--runner", "claude-headless", "--name", "child", "o/n", "--", prompt)
	require.Zero(t, res.Code, "stdout %s stderr %s", res.Stdout, res.Stderr)
	var got struct {
		ID             string `json:"id"`
		Runner         string `json:"runner"`
		Session        string `json:"session"`
		ConversationID string `json:"conversation_id"`
	}
	require.NoError(t, json.Unmarshal([]byte(res.Stdout), &got))
	require.Equal(t, "claude-headless", got.Runner)
	require.NotEmpty(t, got.Session)
	require.NotEmpty(t, got.ID)
	return got.ID, got.Session, got.ConversationID
}

// childSession is the session id and claude_headless object ws machine
// children shows for child id.
func (e *hlEnv) childSession(t *testing.T, id string) (session string, headless map[string]any) {
	t.Helper()
	res := e.ws(t, "machine", "children", "--json")
	require.Zero(t, res.Code, "stdout %s stderr %s", res.Stdout, res.Stderr)
	var out struct {
		Workspaces []struct {
			ID      string `json:"id"`
			Session *struct {
				ID             string         `json:"id"`
				ClaudeHeadless map[string]any `json:"claude_headless"`
			} `json:"session"`
		} `json:"workspaces"`
	}
	require.NoError(t, json.Unmarshal([]byte(res.Stdout), &out), "stdout %s", res.Stdout)
	for _, w := range out.Workspaces {
		if w.ID == id && w.Session != nil {
			return w.Session.ID, w.Session.ClaudeHeadless
		}
	}
	require.Failf(t, "child not listed", "%s in %s", id, res.Stdout)
	return "", nil
}

// waitItem is one child of ws machine wait's output.
type waitItem struct {
	ID             string         `json:"id"`
	Session        string         `json:"session"`
	ClaudeHeadless map[string]any `json:"claude_headless"`
	Outcome        string         `json:"outcome"`
	// PermissionPolicy is the child's policy (additive key).
	PermissionPolicy string `json:"permission_policy"`
	Result           *struct {
		Verdict string `json:"verdict"`
	} `json:"result"`
	Blocked *struct {
		Reason string `json:"reason"`
	} `json:"blocked"`
}

// wait runs ws machine wait on id and returns the child it reports.
func (e *hlEnv) wait(t *testing.T, id string) (waitItem, hlRun) {
	t.Helper()
	res := e.ws(t, "machine", "wait", "--json", "--timeout", "60s", id)
	var out struct {
		Children []waitItem `json:"children"`
	}
	require.NoError(t, json.Unmarshal([]byte(res.Stdout), &out), "stdout %s stderr %s", res.Stdout, res.Stderr)
	items := out.Children
	require.Len(t, items, 1, "stdout %s", res.Stdout)
	return items[0], res
}

// status reads a child's runner status.json, or nil while it can't be read.
func (e *hlEnv) status(id string) map[string]any {
	data, err := os.ReadFile(filepath.Join(e.configDir, "state", id, "runner", "status.json"))
	if errors.Is(err, fs.ErrNotExist) || err != nil {
		return nil
	}
	var status map[string]any
	if json.Unmarshal(data, &status) != nil {
		return nil
	}
	return status
}

// requests are the API requests the fake has recorded.
func (e *hlEnv) requests(t *testing.T) []jsontext.Value {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, e.fake.control+"/requests", http.NoBody)
	require.NoError(t, err)
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = res.Body.Close() }()
	var out []jsontext.Value
	require.NoError(t, json.UnmarshalRead(res.Body, &out))
	return out
}

// client is the daemon client of the scenario's own config dir.
func (e *hlEnv) client() *daemon.Client {
	getenv := func(name string) string {
		for _, entry := range e.environ("", e.path()) {
			if key, value, ok := strings.Cut(entry, "="); ok && key == name {
				return value
			}
		}
		return ""
	}
	return daemon.Dial(daemon.PathsFor(e.configDir, getenv, os.Getuid()))
}

// noCanary fails when the canary token is in any file under the config dirs
// or in anything ws printed.
func (e *hlEnv) noCanary(t *testing.T) {
	t.Helper()
	for _, out := range e.outputs {
		assert.NotContains(t, out, canary, "a ws command printed the token")
	}
	for _, dir := range []string{e.configDir, e.claudeDir} {
		_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || d.Type()&fs.ModeSocket != 0 {
				return nil //nolint:nilerr // unreadable entries can't hold it.
			}
			data, readErr := os.ReadFile(path)
			if readErr == nil {
				assert.NotContains(t, string(data), canary, "the token is in %s", path)
			}
			return nil
		})
	}
}

func TestHeadless(t *testing.T) {
	t.Run("a child finishes with RESULT:PASS and wait reports pass", func(t *testing.T) {
		e := newHLEnv(t)
		id := e.spawn(t, "RESULT:PASS")
		item, res := e.wait(t, id)
		require.Zero(t, res.Code, "stdout %s stderr %s", res.Stdout, res.Stderr)
		assert.Equal(t, "pass", item.Outcome)
		assert.Equal(t, "strict", item.PermissionPolicy, "the default policy, in wait's output")
		assert.Equal(t, "strict", e.status(id)["permission_policy"], "and in status.json")
		settings, err := os.ReadFile(filepath.Join(e.configDir, "state", id, "runner", "settings.json"))
		require.NoError(t, err)
		assert.Contains(t, string(settings), "Read(//", "file tools are scoped to the workspace")
		assert.Contains(t, string(settings), "config.toml", "the config dir is denied")
		assert.NotContains(t, string(settings), `"Read",`, "no bare file tool in the allow list")
		e.noCanary(t)
	})
	t.Run("a top-level agent asks the person and ends its turn; the answer starts the next turn", func(t *testing.T) {
		e := newHLEnv(t)
		res := e.run(t, e.home, e.path(), "claude", "--json", "--runner", "claude-headless", "o/n", "--", "ASKPERSON:which database?")
		require.Zero(t, res.Code, "stdout %s stderr %s", res.Stdout, res.Stderr)
		var started struct {
			ID string `json:"id"`
		}
		require.NoError(t, json.Unmarshal([]byte(res.Stdout), &started), "stdout %s", res.Stdout)
		require.NotEmpty(t, started.ID)
		e.waitIdle(t, started.ID)
		var question mailRow
		require.Eventually(t, func() bool {
			list := e.run(t, e.home, e.path(), "message", "list", "--open", "--json")
			var out struct {
				Messages []mailRow `json:"messages"`
			}
			if json.Unmarshal([]byte(list.Stdout), &out) != nil {
				return false
			}
			for _, m := range out.Messages {
				if m.Kind == "question" && m.Body == "which database?" {
					question = m
					return true
				}
			}
			return false
		}, commsWait, pollEvery, "the question never reached the person's open list")
		before := len(e.requests(t))
		reply := e.run(t, e.home, e.path(), "message", "reply", "--json", question.ID, "use sqlite")
		require.Zero(t, reply.Code, "stdout %s stderr %s", reply.Stdout, reply.Stderr)
		// The fake keeps no request bodies, so the answer is read where ws wrote
		// it: the user event of the next turn, a <ws-message> of kind answer.
		require.Eventually(t, func() bool {
			for _, text := range e.userTexts(t, started.ID) {
				if strings.Contains(text, `kind="answer"`) && strings.Contains(text, "use sqlite") {
					return true
				}
			}
			return false
		}, commsWait, pollEvery, "the answer never started the next turn")
		// ws writes that event as it hands claude the text, before claude has sent
		// its request.
		require.Eventually(t, func() bool { return len(e.requests(t)) > before }, commsWait, pollEvery, "the answer reached the fake in no new request")
		e.waitIdle(t, started.ID)
		e.noCanary(t)
	})
	t.Run("a 401 is signed_out within 15 s", func(t *testing.T) {
		e := newHLEnv(t)
		require.Equal(t, 200, putFault(t, e.fake.control, `{"effect":"status","status":401}`).StatusCode)
		id := e.spawn(t, "say hi")
		start := time.Now()
		item, res := e.wait(t, id)
		assert.Equal(t, "signed_out", item.Outcome, "stdout %s stderr %s", res.Stdout, res.Stderr)
		assert.NotZero(t, res.Code)
		assert.Less(t, time.Since(start), signedOut)
		e.noCanary(t)
	})
	t.Run("a daemon restart interrupts the turn, resends nothing, and a message goes on", func(t *testing.T) {
		e := newHLEnv(t)
		require.Equal(t, 200, putFault(t, e.fake.control, `{"effect":"slow_first_token","delay_ms":30000}`).StatusCode)
		id, session, conversation := e.spawnIDs(t, "RESULT:PASS")
		assert.True(t, strings.HasPrefix(session, "rn-"), "spawn's session %q is the ws-owned id", session)
		assert.NotEqual(t, conversation, session)
		assert.Regexp(t, `^[0-9a-f-]{36}$`, conversation)
		sameIDs := func(when string) {
			t.Helper()
			child, headless := e.childSession(t, id)
			assert.Equal(t, session, child, "children's session %s", when)
			assert.Equal(t, conversation, headless["conversation_id"], "conversation_id %s", when)
			assert.Equal(t, "shared", headless["config_dir_mode"], "config_dir_mode %s", when)
			assert.Nil(t, headless["config_dir"], "config_dir %s", when)
		}
		sameIDs("before the restart")
		require.Eventually(t, func() bool {
			return e.status(id)["state"] == "working"
		}, 30*time.Second, pollEvery, "the child never read working")
		require.Eventually(t, func() bool { return len(e.requests(t)) > 0 }, 30*time.Second, pollEvery, "the fake saw no request")
		before := len(e.requests(t))
		stop := e.run(t, e.home, e.path(), "daemon", "stop")
		require.Zero(t, stop.Code, "stdout %s stderr %s", stop.Stdout, stop.Stderr)
		e.startDaemon(t, filepath.Join(e.root, "token"))
		item, res := e.wait(t, id)
		assert.Equal(t, "interrupted", item.Outcome, "stdout %s stderr %s", res.Stdout, res.Stderr)
		assert.Equal(t, session, item.Session, "wait's session after the restart")
		assert.Equal(t, conversation, item.ClaudeHeadless["conversation_id"], "wait's conversation_id after the restart")
		sameIDs("after the restart")
		assert.Equal(t, session, e.status(id)["session"], "status.json's session after the restart")
		require.NotNil(t, item.Blocked, "stdout %s", res.Stdout)
		assert.Equal(t, "interrupted", item.Blocked.Reason)
		assert.Len(t, e.requests(t), before, "a request reached the fake after the restart")
		require.Equal(t, 204, deleteFaults(t, e.fake.control).StatusCode)
		cont := e.run(t, e.home, e.path(), "continue", "--json", id)
		assert.Zero(t, cont.Code, "stdout %s stderr %s", cont.Stdout, cont.Stderr)
		assert.Contains(t, cont.Stdout, "continued")
		require.Eventually(t, func() bool { return e.status(id)["interrupted"] == nil }, 30*time.Second, pollEvery, "the message didn't clear interrupted")
		_, sendErr := e.client().SendRunner(t.Context(), id, "RESULT:PASS")
		require.NoError(t, sendErr)
		item, res = e.wait(t, id)
		assert.Equal(t, "pass", item.Outcome, "stdout %s stderr %s", res.Stdout, res.Stderr)
		e.noCanary(t)
	})
	t.Run("usage totals and the profile survive a daemon restart and keep growing", func(t *testing.T) {
		e := newHLEnv(t)
		id := e.spawn(t, "RESULT:PASS")
		item, res := e.wait(t, id)
		require.Equal(t, "pass", item.Outcome, "stdout %s stderr %s", res.Stdout, res.Stderr)
		require.Eventually(t, func() bool { return numField(e.status(id), "turns") == 1 }, 30*time.Second, pollEvery, "no first turn")
		first := e.status(id)
		firstUsage, _ := first["usage"].(map[string]any)
		require.NotZero(t, numField(firstUsage, "prompt_tokens"), "the fake reported no tokens: %v", first)
		profile := numField(first, "profile_tokens")
		require.NotZero(t, profile)
		stop := e.run(t, e.home, e.path(), "daemon", "stop")
		require.Zero(t, stop.Code, "stdout %s stderr %s", stop.Stdout, stop.Stderr)
		e.startDaemon(t, filepath.Join(e.root, "token"))
		item, res = e.wait(t, id)
		require.Equal(t, "pass", item.Outcome, "stdout %s stderr %s", res.Stdout, res.Stderr)
		back, _ := e.status(id)["usage"].(map[string]any)
		assert.InDelta(t, numField(firstUsage, "prompt_tokens"), numField(back, "prompt_tokens"), 0, "the restart lost the totals")
		_, sendErr := e.client().SendRunner(t.Context(), id, "RESULT:PASS")
		require.NoError(t, sendErr)
		require.Eventually(t, func() bool { return numField(e.status(id), "turns") == 2 }, 30*time.Second, pollEvery, "no second turn")
		second := e.status(id)
		secondUsage, _ := second["usage"].(map[string]any)
		assert.InDelta(t, float64(2), numField(secondUsage, "requests"), 0)
		assert.Greater(t, numField(secondUsage, "prompt_tokens"), numField(firstUsage, "prompt_tokens"))
		assert.Greater(t, numField(secondUsage, "completion_tokens"), numField(firstUsage, "completion_tokens"))
		assert.InDelta(t, profile, numField(second, "profile_tokens"), 0, "the profile is the session's first request")
		listed := e.ws(t, "machine", "wait", "--json", "--timeout", "60s", id)
		assert.Contains(t, listed.Stdout, `"claude_headless"`)
		assert.Contains(t, listed.Stdout, `"ws_runner":null`)
		e.noCanary(t)
	})
	t.Run("a spawn refuses a claude older than 2.1.337", func(t *testing.T) {
		e := newHLEnv(t)
		e.writeClaude(t, "/bin/false", "2.1.336")
		res := e.run(t, e.parent, e.path(), "machine", "spawn", "--json", "--runner", "claude-headless", "--name", "old", "o/n", "--", "x")
		assert.Equal(t, 1, res.Code)
		assert.Contains(t, res.Stderr+res.Stdout, "claude_too_old")
	})
}

// numField reads a JSON number from m, 0 when it is missing.
func numField(m map[string]any, key string) float64 {
	n, _ := m[key].(float64)
	return n
}

// stopBound is well under the 5 s grace: the interrupt ends a busy child in
// about 1 s, so a bound near the grace would pass without the interrupt.
const (
	stopBound = 4 * time.Second
	toolWait  = 60 * time.Second
)

// markerRunning reports whether a process with marker in its command line
// exists. It is one `ps` snapshot, never a pgrep -f wait loop.
func markerRunning(t *testing.T, marker string) bool {
	t.Helper()
	out, err := exec.CommandContext(context.Background(), "ps", "-eo", "args=").Output()
	require.NoError(t, err)
	for line := range strings.SplitSeq(string(out), "\n") {
		if strings.Contains(line, marker) && !strings.HasPrefix(line, "ps ") {
			return true
		}
	}
	return false
}

// writeRole writes the ws machine role name, whose body is its prompt. The
// role's config sets the bypass policy, so the tool runs with no approval.
func (e *hlEnv) writeRole(t *testing.T, name, body string) {
	t.Helper()
	dir := filepath.Join(e.configDir, "machine", "roles")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	text := "---\ndescription: " + name + " role for the stop scenarios\n---\n\n" + body + "\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, name+".md"), []byte(text), 0o600))
}

// busyChild spawns a child whose turn is a Bash tool that sleeps 300 s, and
// returns once that tool runs. The marker is unique to this test's command.
func (e *hlEnv) busyChild(t *testing.T) (id, marker string) {
	t.Helper()
	marker = fmt.Sprintf("WSSTOPMARK%d", time.Now().UnixNano())
	e.writeRole(t, "busy", `TOOL:python3 -c "import time;time.sleep(300)" `+marker)
	res := e.ws(t, "machine", "spawn", "--json", "--runner", "claude-headless", "--role", "busy", "--name", "child", "o/n")
	require.Zero(t, res.Code, "stdout %s stderr %s", res.Stdout, res.Stderr)
	var got struct {
		ID string `json:"id"`
	}
	require.NoError(t, json.Unmarshal([]byte(res.Stdout), &got))
	id = got.ID
	require.Eventually(t, func() bool { return markerRunning(t, marker) }, toolWait, pollEvery, "the tool never started; status %v", e.status(id))
	t.Cleanup(func() {
		if markerRunning(t, marker) {
			_ = exec.CommandContext(context.Background(), "pkill", "-KILL", "-f", marker).Run()
		}
	})
	return id, marker
}

func TestHeadlessStop(t *testing.T) {
	t.Run("ws machine rm of a child running a 300 s tool returns in under 4 s and leaves no tool", func(t *testing.T) {
		e := newHLEnv(t)
		id, marker := e.busyChild(t)
		start := time.Now()
		res := e.ws(t, "machine", "rm", "--json", id)
		took := time.Since(start)
		assert.Zero(t, res.Code, "stdout %s stderr %s", res.Stdout, res.Stderr)
		assert.Less(t, took, stopBound, "rm took %s", took)
		assert.False(t, markerRunning(t, marker), "the tool outlived the stop")
		e.noCanary(t)
	})
	t.Run("an explicit stop ends the turn as stopped, not as a failure", func(t *testing.T) {
		e := newHLEnv(t)
		id, marker := e.busyChild(t)
		start := time.Now()
		_, err := e.client().StopRunner(t.Context(), id)
		require.NoError(t, err)
		assert.Less(t, time.Since(start), stopBound)
		assert.False(t, markerRunning(t, marker), "the tool outlived the stop")
		status := e.status(id)
		assert.Equal(t, "stopped", status["state"])
		assert.Equal(t, "stopped", status["exit"])
		assert.Nil(t, status["interrupted"], "a person's stop is not an interrupted turn")
		item, res := e.wait(t, id)
		t.Logf("wait after stop: outcome=%q stdout %s", item.Outcome, res.Stdout)
		assert.Equal(t, "missing", item.Outcome, "design 7: a stopped child has no verdict; it is never interrupted or a failure of the turn")
		assert.Nil(t, item.Blocked)
		e.noCanary(t)
	})
}
