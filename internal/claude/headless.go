package claude

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"syscall"

	"github.com/bobcob7/workspaces/internal/procgroup"
)

// HeadlessSpec is one headless claude start.
type HeadlessSpec struct {
	Dir            string
	Conversation   string // uuid
	Resume         bool   // --resume instead of --session-id
	Model          string
	Tools          []string // --tools=<a,b,…>; nil = DefaultHeadlessTools
	SettingsFile   string
	Instructions   string // --append-system-prompt; "" = none
	PermissionMode string // "auto", "acceptEdits", "bypassPermissions", "default"
	PromptsNone    bool   // --permission-prompts none
	PromptTool     bool   // --permission-prompt-tool stdio
	Env            []string
}

// DefaultHeadlessTools is the built-in tool set of the minimal profile.
//
//nolint:gochecknoglobals // a read-only default, the same for every start (design §6.2).
var DefaultHeadlessTools = []string{"Bash", "Read", "Edit", "Write", "Glob", "Grep"}

// HeadlessArgs is claude's argv after the binary for spec. The prompt is not
// in it: it goes on stdin, because --tools is variadic (constraints C§a).
func HeadlessArgs(spec *HeadlessSpec) []string {
	tools := spec.Tools
	if tools == nil {
		tools = DefaultHeadlessTools
	}
	args := []string{
		"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose",
		"--replay-user-messages", "--setting-sources=", "--strict-mcp-config", "--disable-slash-commands",
		"--tools=" + strings.Join(tools, ","), "--disallowedTools=AskUserQuestion",
		"--settings", spec.SettingsFile,
	}
	if spec.Model != "" {
		args = append(args, "--model", spec.Model)
	}
	// A resumed session keeps the system prompt of its first start (C§e R2).
	if !spec.Resume && spec.Instructions != "" {
		args = append(args, "--append-system-prompt", spec.Instructions)
	}
	args = append(args, "--permission-mode", spec.PermissionMode)
	if spec.PromptsNone {
		args = append(args, "--permission-prompts", "none")
	}
	if spec.PromptTool {
		args = append(args, "--permission-prompt-tool", "stdio")
	}
	if spec.Resume {
		return append(args, "--resume", spec.Conversation)
	}
	return append(args, "--session-id", spec.Conversation)
}

// HeadlessProcess is a running headless claude. Read Stdout until it ends
// before calling Wait, which closes the pipes.
type HeadlessProcess struct {
	pid    int
	stdin  io.WriteCloser
	stdout io.ReadCloser
	stderr io.ReadCloser
	wait   func() error
}

// StartHeadless starts claude per spec in its own process group. Unlike
// Start, it doesn't kill claude when ctx ends: the caller stops it by closing
// stdin, then signalling the group, so a stop never leaves its children.
func (c *Client) StartHeadless(ctx context.Context, spec *HeadlessSpec) (*HeadlessProcess, error) {
	ctx = context.WithoutCancel(ctx)
	//nolint:gosec // G204: running claude with arguments is this package's purpose.
	cmd := exec.CommandContext(ctx, c.path, HeadlessArgs(spec)...)
	cmd.Dir = spec.Dir
	cmd.Env = spec.Env
	cmd.SysProcAttr = procgroup.OwnGroup()
	stdin, stdout, stderr, err := headlessPipes(cmd)
	if err != nil {
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, fmt.Errorf("starting headless claude: %w", err)
	}
	return &HeadlessProcess{
		pid:    cmd.Process.Pid,
		stdin:  stdin,
		stdout: stdout,
		stderr: stderr,
		wait:   cmd.Wait,
	}, nil
}

// headlessPipes opens the three pipes, closing those already open on error.
func headlessPipes(cmd *exec.Cmd) (io.WriteCloser, io.ReadCloser, io.ReadCloser, error) {
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, nil, nil, fmt.Errorf("opening claude's stdin: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, nil, nil, fmt.Errorf("opening claude's stdout: %w", err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, nil, nil, fmt.Errorf("opening claude's stderr: %w", err)
	}
	return stdin, stdout, stderr, nil
}

// PID is the process id, which is also its process group's id.
func (p *HeadlessProcess) PID() int { return p.pid }

// Stdin is claude's stdin; closing it asks claude to finish its turn and exit.
func (p *HeadlessProcess) Stdin() io.WriteCloser { return p.stdin }

// Stdout is claude's stdout.
func (p *HeadlessProcess) Stdout() io.Reader { return p.stdout }

// Stderr is claude's stderr.
func (p *HeadlessProcess) Stderr() io.Reader { return p.stderr }

// Signal sends sig to claude's whole process group, so tool processes get it
// too.
func (p *HeadlessProcess) Signal(sig syscall.Signal) error {
	if err := procgroup.Signal(p.pid, sig); err != nil {
		return fmt.Errorf("signalling headless claude's group: %w", err)
	}
	return nil
}

// Wait waits for the process and returns its exit code. A process that
// exits with any code, including by a signal, is not an error here.
func (p *HeadlessProcess) Wait() (int, error) {
	err := p.wait()
	if err == nil {
		return 0, nil
	}
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		return exitErr.ExitCode(), nil
	}
	return -1, fmt.Errorf("waiting for headless claude: %w", err)
}
