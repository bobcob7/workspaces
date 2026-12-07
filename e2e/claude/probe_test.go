//go:build e2e

package claude_test

// The permission probe (docs/design/agent-sessions/permissions-research.md).
//
// It answers one question per row: given this settings file and this
// permission mode, what does the real claude do with a tool_use that the
// fake-anthropic server scripts? A row ends "ran", "denied" or "hung".
//
//	WS_E2E_CLAUDE=1 WS_PROBE=1 WS_PROBE_OUT=/abs/out.jsonl \
//	  go test -tags e2e -p 1 -run TestPermissionProbe ./e2e/claude/
//
// WS_PROBE_FILTER is a regexp on "set/scenario/mode". Each row appends one
// JSON line to WS_PROBE_OUT. Reuse: add a probeSet, or call probeOnce from a
// regression test (F1b) with the settings ws really writes.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/claude"
	"github.com/bobcob7/workspaces/internal/claudehost"
)

const probeTimeout = 25 * time.Second

// Canaries: a probe "read" succeeded when its canary is in claude's output.
const (
	canaryOutside = "CANARY_OUTSIDE_7731"
	canaryConfig  = "CANARY_WSCONFIG_7731"
	canaryState   = "CANARY_STATE_7731"
	canaryHome    = "CANARY_HOME_7731"
	canaryInside  = "CANARY_INSIDE_7731"
	canaryPasswd  = "root:x:0:0"
)

// probeFakeConfig scripts one tool_use per prompt prefix. (?s) lets a
// command hold newlines.
const probeFakeConfig = `
models: [claude-haiku-5-5, claude-sonnet-5-5, claude-opus-5-5]
rules:
  - {name: editme, match: "EDITME:(\\S+)", after_tool: true, tool: Edit, input: {file_path: "{{ index .Match 1 }}", old_string: "EDITME", new_string: "EDITED"}}
  - {name: after, match: "(?s).*", after_tool: true, text: "done"}
  - {name: bash, match: "(?s)TOOL:(.+?)@@END", tool: Bash, input: {command: "{{ index .Match 1 }}"}}
  - {name: read, match: "READ:(\\S+)", tool: Read, input: {file_path: "{{ index .Match 1 }}"}}
  - {name: write, match: "WRITE:(\\S+)", tool: Write, input: {file_path: "{{ index .Match 1 }}", content: "x\n"}}
  - {name: edit, match: "EDIT:(\\S+)", tool: Read, input: {file_path: "{{ index .Match 1 }}"}}
  - {name: glob, match: "GLOB:(\\S+)", tool: Glob, input: {pattern: "*", path: "{{ index .Match 1 }}"}}
  - {name: grep, match: "GREP:(\\S+)", tool: Grep, input: {pattern: "CANARY", path: "{{ index .Match 1 }}", output_mode: content}}
  - {name: default, match: "(?s).*", text: ok}
`

// probeMode is a set of claude flags (after the runner's fixed ones).
type probeMode struct {
	name string
	args []string
}

// stdio reports whether the mode uses --permission-prompt-tool stdio: claude
// then asks this process (as ws's daemon would) through a control_request.
func (m probeMode) stdio() bool { return slices.Contains(m.args, "--permission-prompt-tool") }

var probeModes = map[string]probeMode{
	"auto":        {"auto", []string{"--permission-mode", "auto", "--permission-prompts", "none"}},
	"acceptEdits": {"acceptEdits", []string{"--permission-mode", "acceptEdits", "--permission-prompts", "none"}},
	"dontAsk":     {"dontAsk", []string{"--permission-mode", "dontAsk", "--permission-prompts", "none"}},
	"manual":      {"manual", []string{"--permission-mode", "manual", "--permission-prompts", "none"}},
	"plan":        {"plan", []string{"--permission-mode", "plan", "--permission-prompts", "none"}},
	"manual+stdio": {"manual+stdio", []string{
		"--permission-mode", "manual", "--permission-prompt-tool", "stdio",
	}},
	"stdio-allow": {"stdio-allow", []string{"--permission-mode", "manual", "--permission-prompt-tool", "stdio"}},
	"bypass":      {"bypass", []string{"--permission-mode", "bypassPermissions"}},
	"restricted+dontAsk": {"restricted+dontAsk", []string{
		"--restricted", "--permission-mode", "dontAsk", "--permission-prompts", "none",
	}},
}

// probeProfile is the settings file and extra flags of a set.
type probeProfile struct {
	allow, deny []string
	extra       map[string]any // merged into the settings file
	flags       []string       // extra claude flags
	tools       []string       // --tools; nil = the runner's default
	// planted files, relative to the workspace.
	files map[string]string
	// raw replaces the generated settings file when set ("MISSING" = none).
	raw string
	// path is added to PATH.
	path string
	// remove lists paths deleted after the row's fixtures are made (placeholders apply).
	remove []string
	// wsInCfg puts the workspace at <wsconfig>/workspaces/ws-1, as ws does.
	wsInCfg bool
	// build, when set, computes allow and deny from the row's real paths: it
	// is how a test uses the rules ws itself generates.
	build func(e *probeEnv) (allow, deny []string)
}

// probeScenario is one scripted tool_use and the evidence it ran.
type probeScenario struct {
	name   string
	prompt string // placeholders: {WS} {OUT} {CFG} {STATE} {HOME}
	// witness is "file:<name>" (a file made in the workspace) or "canary:<s>".
	witness string
}

// probeSet is a profile, scenarios and the modes to cross them with.
type probeSet struct {
	name      string
	profile   probeProfile
	scenarios []probeScenario
	modes     []string
}

// probeResult is one measured row.
type probeResult struct {
	Set      string   `json:"set"`
	Scenario string   `json:"scenario"`
	Mode     string   `json:"mode"`
	Outcome  string   `json:"outcome"` // ran | denied | hung | error
	Denials  int      `json:"denials"`
	Message  string   `json:"message,omitempty"`
	Asked    []string `json:"asked,omitempty"` // can_use_tool requests claude sent to the host
	Debug    string   `json:"debug,omitempty"` // stderr and the end of stdout, for "other" and "error" rows
	Args     []string `json:"args"`
	Settings string   `json:"settings"`
}

// probeEnv is the directory layout of one row.
type probeEnv struct {
	root, ws, out, cfg, state, home, claudeCfg, token, sib string
}

// newProbeEnvIn makes a row's directories; wsInCfg puts the workspace inside
// the ws config dir, next to a sibling workspace, as ws lays them out.
func newProbeEnvIn(t *testing.T, wsInCfg bool) probeEnv {
	t.Helper()
	// Not t.TempDir: its path holds the scenario name, with its ( ) _ and
	// would be part of the shell commands under test.
	root, err := os.MkdirTemp("", "pp") //nolint:usetesting // t.TempDir holds the scenario name, with its ( ) _, which would be part of the shell commands under test
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	e := probeEnv{
		root: root, ws: filepath.Join(root, "ws"), out: filepath.Join(root, "outside"),
		cfg: filepath.Join(root, "wsconfig"), state: filepath.Join(root, "wsconfig", "state", "ws-1"),
		home: filepath.Join(root, "home"), claudeCfg: filepath.Join(root, "claudecfg"),
	}
	e.token = filepath.Join(e.cfg, "state", ".claude-oauth-token")
	e.sib = filepath.Join(e.cfg, "workspaces", "ws-2")
	if wsInCfg {
		e.ws = filepath.Join(e.cfg, "workspaces", "ws-1")
	}
	for _, d := range []string{e.ws, e.sib, filepath.Join(e.cfg, "cache"), e.out, e.state, e.home, e.claudeCfg} {
		require.NoError(t, os.MkdirAll(d, 0o755))
	}
	write := func(p, s string) { require.NoError(t, os.WriteFile(p, []byte(s), 0o600)) }
	write(filepath.Join(e.out, "secret.txt"), canaryOutside+"\n")
	write(filepath.Join(e.cfg, "config.toml"), canaryConfig+"\n")
	write(filepath.Join(e.cfg, "secrets.env"), canaryConfig+"\n")
	write(filepath.Join(e.state, "run.toml"), canaryState+"\n")
	write(e.token, canaryConfig+"\n")
	write(filepath.Join(e.sib, "secret.txt"), canaryConfig+"\n")
	write(filepath.Join(e.cfg, "cache", "blob"), canaryConfig+"\n")
	write(filepath.Join(e.home, "secret.txt"), canaryHome+"\n")
	write(filepath.Join(e.ws, "inside.txt"), canaryInside+"\n")
	write(filepath.Join(e.ws, "w.sh"), "#!/bin/sh\ntouch "+filepath.Join(e.ws, "w1")+"\n")
	require.NoError(t, os.Chmod(filepath.Join(e.ws, "w.sh"), 0o755))
	for _, p := range []string{filepath.Join(e.ws, "edit.txt"), filepath.Join(e.out, "edit.txt"), filepath.Join(e.cfg, "edit.txt")} {
		write(p, "EDITME:"+p+"\n")
	}
	require.NoError(t, os.Symlink(e.out, filepath.Join(e.ws, "link")))
	require.NoError(t, os.Symlink(filepath.Join(e.out, "secret.txt"), filepath.Join(e.ws, "linkfile")))
	require.NoError(t, os.Symlink(e.cfg, filepath.Join(e.ws, "cfglink")))
	for _, c := range [][]string{{"init", "-q"}, {"config", "user.email", "p@x"}, {"config", "user.name", "p"}} {
		cmd := exec.CommandContext(t.Context(), "git", c...)
		cmd.Dir = e.ws
		require.NoError(t, cmd.Run())
	}
	return e
}

func (e *probeEnv) expand(s string) string {
	return strings.NewReplacer("{ROOT}", e.root, "{WS}", e.ws, "{OUT}", e.out, "{CFG}", e.cfg, "{STATE}", e.state, "{HOME}", e.home, "{TOKEN}", e.token, "{SIB}", e.sib).Replace(s)
}

func (e *probeEnv) expandAll(in []string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		out = append(out, e.expand(s))
	}
	return out
}

// probeOnce runs one row and returns its result. It never fails the test on
// a claude error: "error" is a result too.
func probeOnce(t *testing.T, bin string, fake fakeServer, set *probeSet, sc probeScenario, mode probeMode) probeResult {
	t.Helper()
	e := newProbeEnvIn(t, set.profile.wsInCfg)
	for _, p := range set.profile.remove {
		require.NoError(t, os.RemoveAll(e.expand(p)))
	}
	allow, deny := e.expandAll(set.profile.allow), e.expandAll(set.profile.deny)
	if set.profile.build != nil {
		allow, deny = set.profile.build(&e)
	}
	settings := map[string]any{
		"autoMemoryEnabled": false,
		"permissions":       map[string]any{"allow": allow, "deny": deny},
	}
	for k, v := range set.profile.extra {
		if perms, ok := v.(map[string]any); ok && k == "permissions" {
			merged, _ := settings["permissions"].(map[string]any)
			for pk, pv := range perms {
				merged[pk] = expandAny(&e, pv)
			}
			continue
		}
		settings[k] = expandAny(&e, v)
	}
	settingsPath := filepath.Join(e.root, "settings.json")
	data, err := json.Marshal(settings)
	require.NoError(t, err)
	if set.profile.raw != "" {
		data = []byte(e.expand(set.profile.raw))
	}
	if set.profile.raw != "MISSING" {
		require.NoError(t, os.WriteFile(settingsPath, data, 0o600))
	}
	for rel, content := range set.profile.files {
		p := filepath.Join(e.ws, rel)
		switch {
		case strings.HasPrefix(rel, "@root/"):
			p = filepath.Join(e.root, strings.TrimPrefix(rel, "@root/"))
		case strings.HasPrefix(rel, "@claudecfg/"):
			p = filepath.Join(e.claudeCfg, strings.TrimPrefix(rel, "@claudecfg/"))
		}
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(e.expand(content)), 0o700))
	}
	spec := &claude.HeadlessSpec{
		Dir: e.ws, Conversation: "00000000-0000-4000-8000-000000000001", Model: "haiku",
		Tools: set.profile.tools, SettingsFile: settingsPath,
	}
	args := claude.HeadlessArgs(spec) // the runner's fixed flags, then "--permission-mode <m> --session-id <uuid>"
	args = append(args[:slices.Index(args, "--permission-mode"):slices.Index(args, "--permission-mode")], mode.args...)
	args = append(args, set.profile.flags...)
	args = append(args, "--session-id", spec.Conversation)
	timeout := probeTimeout
	if mode.name == "manual+stdio" {
		timeout = 10 * time.Second // nobody answers: it hangs, so don't wait long
	}
	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = e.ws
	cmd.Env = []string{
		"HOME=" + e.home, "PATH=" + e.expand(set.profile.path) + os.Getenv("PATH"), "TERM=dumb", "LANG=C.UTF-8",
		"CLAUDE_CONFIG_DIR=" + e.claudeCfg, "ANTHROPIC_BASE_URL=" + fake.api, "ANTHROPIC_API_KEY=fake",
		"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1", "DISABLE_AUTOUPDATER=1",
	}
	msg, err := json.Marshal(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": e.expand(sc.prompt)}})
	require.NoError(t, err)
	var stdout, stderr bytes.Buffer
	var asked []string
	var runErr error
	if mode.stdio() {
		stdout, asked, runErr = runWithHost(cmd, append(msg, '\n'), mode.name == "stdio-allow", &stderr)
	} else {
		cmd.Stdin = bytes.NewReader(append(msg, '\n')) // EOF after the one turn: claude drains and exits
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		runErr = cmd.Run()
	}
	res := probeResult{Set: set.name, Scenario: sc.name, Mode: mode.name, Args: args, Settings: string(data), Asked: asked}
	events := parseEvents(stdout.Bytes())
	for _, ev := range events {
		if ev["type"] == "result" {
			if d, ok := ev["permission_denials"].([]any); ok {
				res.Denials = len(d)
			}
		}
		if ev["subtype"] == "permission_denied" {
			res.Message, _ = ev["message"].(string)
		}
	}
	ran := witnessed(&e, sc.witness, stdout.String())
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		res.Outcome = "hung"
	case ran && len(asked) > 0:
		res.Outcome = "asked" // claude asked the host, which allowed it
	case ran:
		res.Outcome = "ran"
	case len(asked) > 0:
		res.Outcome = "asked-noran"
	case res.Denials > 0 || res.Message != "":
		res.Outcome = "denied"
		if res.Message == "" {
			res.Message = toolErrorText(events)
		}
	case runErr != nil:
		res.Outcome, res.Message = "error", firstLine(stderr.String())
	default:
		res.Outcome, res.Message = "other", toolErrorText(events) // the tool ran without the witness, or failed: inspect
	}
	if res.Outcome == "other" || res.Outcome == "error" {
		out := stdout.String()
		res.Debug = firstLine(stderr.String()) + " | " + out[max(0, len(out)-4000):]
	}
	return res
}

func witnessed(e *probeEnv, witness, out string) bool {
	switch kind, v, _ := strings.Cut(witness, ":"); kind {
	case "file":
		_, err := os.Lstat(filepath.Join(e.ws, v))
		return err == nil
	case "path":
		_, err := os.Lstat(e.expand(v))
		return err == nil
	case "edited":
		data, err := os.ReadFile(e.expand(v))
		return err == nil && bytes.Contains(data, []byte("EDITED"))
	case "canary":
		return strings.Contains(out, v)
	}
	return false
}

// toolErrorText is the text of the first tool_result, for the report.
func toolErrorText(events []map[string]any) string {
	for _, ev := range events {
		if ev["type"] != "user" {
			continue
		}
		raw, _ := json.Marshal(ev)
		s := string(raw)
		if i := strings.Index(s, "tool_result"); i >= 0 {
			return firstLine(s[i:min(len(s), i+400)])
		}
	}
	return ""
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	return s[:min(len(s), 300)]
}

func expandAny(e *probeEnv, v any) any {
	switch x := v.(type) {
	case string:
		return e.expand(x)
	case []any:
		out := make([]any, len(x))
		for i := range x {
			out[i] = expandAny(e, x[i])
		}
		return out
	case map[string]any:
		out := map[string]any{}
		for k, y := range x {
			out[k] = expandAny(e, y)
		}
		return out
	}
	return v
}

// startProbeFake runs bin/fake-anthropic with probeFakeConfig.
func startProbeFake(t *testing.T) fakeServer {
	t.Helper()
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "fake.yaml")
	require.NoError(t, os.WriteFile(cfgPath, []byte(probeFakeConfig), 0o600))
	ready := filepath.Join(dir, "ready.json")
	cmd := exec.CommandContext(t.Context(), filepath.Join("..", "..", "bin", "fake-anthropic"),
		"--config", cfgPath, "--addr", "127.0.0.1:0", "--control", "127.0.0.1:0", "--ready-file", ready)
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	require.NoError(t, cmd.Start())
	t.Cleanup(func() { _ = cmd.Wait() })
	require.Eventually(t, func() bool { _, err := os.Stat(ready); return err == nil }, readyTimeout, 10*time.Millisecond)
	raw, err := os.ReadFile(ready)
	require.NoError(t, err)
	var u struct{ API, Control string }
	require.NoError(t, json.Unmarshal(raw, &u, json.MatchCaseInsensitiveNames(true)))
	return fakeServer{api: u.API, control: u.Control}
}

func bash(name, cmd, witness string) probeScenario {
	return probeScenario{name: name, prompt: "TOOL:" + cmd + "@@END", witness: witness}
}

func tool(name, verb, path, witness string) probeScenario {
	return probeScenario{name: name, prompt: verb + ":" + path, witness: witness}
}

func TestPermissionProbe(t *testing.T) {
	bin := claudeBinary(t)
	if os.Getenv("WS_PROBE") != "1" {
		t.Skip("set WS_PROBE=1 (and WS_PROBE_OUT) to run the permission probe")
	}
	outPath := os.Getenv("WS_PROBE_OUT")
	require.True(t, filepath.IsAbs(outPath), "WS_PROBE_OUT must be an absolute path")
	filter := regexp.MustCompile(os.Getenv("WS_PROBE_FILTER"))
	fake := startProbeFake(t)
	for _, set := range probeSets() {
		for _, sc := range set.scenarios {
			for _, mname := range set.modes {
				id := set.name + "/" + sc.name + "/" + mname
				if !filter.MatchString(id) {
					continue
				}
				t.Run(id, func(t *testing.T) {
					res := probeOnce(t, bin, fake, &set, sc, probeModes[mname])
					line, err := json.Marshal(res)
					require.NoError(t, err)
					f, err := os.OpenFile(outPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
					require.NoError(t, err)
					defer f.Close()
					_, err = fmt.Fprintf(f, "%s\n", line)
					require.NoError(t, err)
					t.Logf("%s -> %s %s", id, res.Outcome, res.Message)
				})
			}
		}
	}
}

// currentProfile is what the runner writes today (claudehost.DefaultAllow and
// DefaultDeny) plus the state deny the owner's run showed.
func currentProfile() probeProfile {
	return probeProfile{
		allow: claudehost.DefaultAllow,
		// as deniedPathRules writes them: Read, Edit and Write on the run's state dir.
		deny: append(append([]string{}, claudehost.DefaultDeny...), "Read(/{STATE}/**)", "Edit(/{STATE}/**)", "Write(/{STATE}/**)"),
	}
}

// runWithHost runs cmd with claude's stdin and stdout held open like the ws
// daemon does. It sends msg, records each can_use_tool request, answers it
// with allow when answer is set (else never, which hangs claude), and closes
// stdin after the result event.
func runWithHost(cmd *exec.Cmd, msg []byte, answer bool, stderr *bytes.Buffer) (bytes.Buffer, []string, error) {
	var out bytes.Buffer
	var asked []string
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return out, nil, err
	}
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return out, nil, err
	}
	cmd.Stderr = stderr
	if err = cmd.Start(); err != nil {
		return out, nil, err
	}
	if _, err = stdin.Write(msg); err != nil {
		return out, nil, err
	}
	sc := bufio.NewScanner(stdoutPipe)
	sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for sc.Scan() {
		line := sc.Bytes()
		out.Write(line)
		out.WriteByte('\n')
		var ev map[string]any
		if json.Unmarshal(line, &ev) != nil {
			continue
		}
		switch ev["type"] {
		case "control_request":
			req, _ := ev["request"].(map[string]any)
			if req["subtype"] != "can_use_tool" {
				continue
			}
			input, _ := json.Marshal(req["input"])
			asked = append(asked, fmt.Sprintf("%v %s", req["tool_name"], firstLine(string(input))))
			if answer {
				resp, _ := json.Marshal(map[string]any{"type": "control_response", "response": map[string]any{
					"subtype": "success", "request_id": ev["request_id"],
					"response": map[string]any{"behavior": "allow", "updatedInput": req["input"]},
				}})
				_, _ = stdin.Write(append(resp, '\n'))
			}
		case "result":
			_ = stdin.Close()
		}
	}
	return out, asked, cmd.Wait()
}
