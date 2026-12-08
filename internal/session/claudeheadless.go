package session

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	json "encoding/json/v2"
)

// ProviderClaude is Ref.Provider of a Claude Code session.
const ProviderClaude = "claude"

// runnerDir, statusFile and transcriptFile are where a runner keeps its
// files: state/<workspace id>/runner/ (ADR 0063).
const (
	runnerDir      = "runner"
	statusFile     = "status.json"
	transcriptFile = "transcript.jsonl"
)

// ClaudeHeadless is the Provider of claude-headless runners (ADR 0093): a
// Claude Code driven over stream-json by the daemon, which holds its pipes.
// It reads the session's files under the state directory and acts through the
// daemon. A session's Ref is {"claude", <conversation uuid>}.
//
// Start isn't supported yet: ws machine spawn starts these sessions, in the
// CLI (internal/cli/headless_start.go), because the start also creates the
// workspace and the session record, which this package doesn't own.
type ClaudeHeadless struct {
	daemon   runnerDaemon
	stateDir string
	mu       sync.Mutex
	// workspaces is each conversation's workspace id, found once by scanning
	// the state directory.
	workspaces map[string]string
}

var (
	_ Interrupter = (*ClaudeHeadless)(nil)
	_ Deliverer   = (*ClaudeHeadless)(nil)
)

// NewClaudeHeadless is the provider over daemon, for the runners under
// stateDir (CONFIG_DIR/state).
func NewClaudeHeadless(daemon runnerDaemon, stateDir string) *ClaudeHeadless {
	return &ClaudeHeadless{daemon: daemon, stateDir: stateDir, workspaces: map[string]string{}}
}

// Name is "claude-headless".
func (*ClaudeHeadless) Name() string { return "claude-headless" }

// Start is ErrUnsupported: the CLI starts these sessions (see the type).
func (*ClaudeHeadless) Start(context.Context, Spec) (Ref, error) {
	return Ref{}, fmt.Errorf("starting a claude-headless session from the provider: %w", ErrUnsupported)
}

// Resume reopens ref's session in the daemon, which continues the conversation.
func (p *ClaudeHeadless) Resume(ctx context.Context, ref Ref) error {
	id, err := p.workspace(ref)
	if err != nil {
		return err
	}
	if _, err := p.daemon.StartRunner(ctx, id, true); err != nil {
		return fmt.Errorf("resuming %s: %w", ref.ID, p.translate(ref, err))
	}
	return nil
}

// Send queues a user turn for the session.
func (p *ClaudeHeadless) Send(ctx context.Context, ref Ref, msg Message) error {
	id, err := p.workspace(ref)
	if err != nil {
		return err
	}
	if _, err := p.daemon.SendRunner(ctx, id, msg.Text); err != nil {
		return fmt.Errorf("sending to %s: %w", ref.ID, p.translate(ref, err))
	}
	return nil
}

// Interrupt ends the session's turn in flight, leaving claude running.
func (p *ClaudeHeadless) Interrupt(ctx context.Context, ref Ref) error {
	id, err := p.workspace(ref)
	if err != nil {
		return err
	}
	if err := p.daemon.InterruptRunner(ctx, id); err != nil {
		return fmt.Errorf("interrupting %s: %w", ref.ID, p.translate(ref, err))
	}
	return nil
}

// Deliver asks the daemon to write what the mailbox holds for the session now.
func (p *ClaudeHeadless) Deliver(ctx context.Context, ref Ref) (Delivery, error) {
	id, err := p.workspace(ref)
	if err != nil {
		return Delivery{}, err
	}
	d, err := p.daemon.DeliverRunner(ctx, id)
	if err != nil {
		return Delivery{}, fmt.Errorf("delivering to %s: %w", ref.ID, p.translate(ref, err))
	}
	return d, nil
}

// Approve answers the session's pending approval. ErrNoApproval when none is
// pending, or not with d's request id.
func (p *ClaudeHeadless) Approve(ctx context.Context, ref Ref, d Decision) error {
	id, err := p.workspace(ref)
	if err != nil {
		return err
	}
	st, err := p.readStatus(id)
	if err != nil {
		return err
	}
	if st.Pending == nil || st.Pending.RequestID != d.RequestID {
		return ErrNoApproval
	}
	if err := p.daemon.ApproveRunner(ctx, id, d); err != nil {
		return fmt.Errorf("approving for %s: %w", ref.ID, p.translate(ref, err))
	}
	return nil
}

// Stop ends the session's claude. The conversation is always kept:
// opts.Discard and opts.Grace aren't used yet, the daemon's stop applies its
// own grace.
func (p *ClaudeHeadless) Stop(ctx context.Context, ref Ref, _ StopOptions) error {
	id, err := p.workspace(ref)
	if err != nil {
		return err
	}
	if _, err := p.daemon.StopRunner(ctx, id); err != nil {
		return fmt.Errorf("stopping %s: %w", ref.ID, p.translate(ref, err))
	}
	return nil
}

// headlessStatus is the part of status.json the provider reads.
type headlessStatus struct {
	PID   int    `json:"pid"`
	State string `json:"state"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
	UpdatedAt     time.Time  `json:"updated_at"`
	Conversation  string     `json:"conversation"`
	Detail        string     `json:"detail"`
	Pending       *Approval  `json:"pending"`
	ProfileTokens int        `json:"profile_tokens"`
	TokenSource   string     `json:"token_source"`
	ResetsAt      *time.Time `json:"resets_at"`
	Turns         int        `json:"turns"`
}

// Status reads the session's status.json.
func (p *ClaudeHeadless) Status(_ context.Context, ref Ref) (Status, error) {
	id, err := p.workspace(ref)
	if err != nil {
		return Status{}, err
	}
	st, err := p.readStatus(id)
	if err != nil {
		return Status{}, err
	}
	out := Status{
		Ref: ref, State: State(st.State), Detail: st.Detail, PID: st.PID, Turns: st.Turns, Pending: st.Pending,
		ProfileTokens: st.ProfileTokens, TokenSource: st.TokenSource, ResetsAt: st.ResetsAt, UpdatedAt: st.UpdatedAt,
	}
	out.Usage.InputTokens, out.Usage.OutputTokens = st.Usage.PromptTokens, st.Usage.CompletionTokens
	return out, nil
}

// maxEventsBytes bounds what one Events call reads of transcript.jsonl.
const maxEventsBytes = 8 << 20

// Events reads transcript.jsonl from byte offset cursor (0 = the start), at
// most limit events (0 = as many as fit in maxEventsBytes), and returns the cursor after the last one. A
// line still being written is left for the next call. Payload is the event's
// fields besides time, step and kind, as decoded JSON.
func (p *ClaudeHeadless) Events(_ context.Context, ref Ref, cursor int64, limit int) ([]Event, int64, error) {
	id, err := p.workspace(ref)
	if err != nil {
		return nil, cursor, err
	}
	f, err := os.Open(filepath.Join(p.stateDir, id, runnerDir, transcriptFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, cursor, nil
	}
	if err != nil {
		return nil, cursor, fmt.Errorf("opening the transcript: %w", err)
	}
	defer f.Close()
	if _, err = f.Seek(cursor, io.SeekStart); err != nil {
		return nil, cursor, fmt.Errorf("seeking the transcript: %w", err)
	}
	r := bufio.NewReader(io.LimitReader(f, maxEventsBytes))
	var events []Event
	for limit <= 0 || len(events) < limit {
		line, err := r.ReadBytes('\n')
		if err != nil {
			if errors.Is(err, io.EOF) {
				if len(line) >= maxEventsBytes {
					return events, cursor, fmt.Errorf("a transcript line is longer than %d bytes", maxEventsBytes)
				}
				// No newline: a line still being written, or the byte cap.
				break
			}
			return events, cursor, fmt.Errorf("reading the transcript: %w", err)
		}
		size := int64(len(line))
		line = line[:len(line)-1]
		if len(line) == 0 {
			cursor += size
			continue
		}
		ev, err := decodeNeutral(line)
		if err != nil {
			return events, cursor, err
		}
		cursor += size
		events = append(events, ev)
	}
	return events, cursor, nil
}

// decodeNeutral reads one transcript line.
func decodeNeutral(line []byte) (Event, error) {
	var fields map[string]any
	if err := json.Unmarshal(line, &fields); err != nil {
		return Event{}, fmt.Errorf("decoding a transcript line: %w", err)
	}
	ev := Event{Payload: fields}
	if text, ok := fields["time"].(string); ok {
		t, err := time.Parse(time.RFC3339Nano, text)
		if err != nil {
			return Event{}, fmt.Errorf("decoding an event's time: %w", err)
		}
		ev.Time = t
	}
	if step, ok := fields["step"].(float64); ok {
		ev.Step = int(step)
	}
	if v, ok := fields["v"].(float64); ok {
		ev.V = int(v)
	}
	if seq, ok := fields["seq"].(float64); ok {
		ev.Seq = int64(seq)
	}
	ev.Kind, _ = fields["kind"].(string)
	delete(fields, "v")
	delete(fields, "seq")
	delete(fields, "time")
	delete(fields, "step")
	delete(fields, "kind")
	return ev, nil
}

// readStatus reads workspace id's status.json; ErrNoSession when there is none.
func (p *ClaudeHeadless) readStatus(id string) (headlessStatus, error) {
	data, err := os.ReadFile(filepath.Join(p.stateDir, id, runnerDir, statusFile))
	if errors.Is(err, fs.ErrNotExist) {
		return headlessStatus{}, ErrNoSession
	}
	if err != nil {
		return headlessStatus{}, fmt.Errorf("reading status.json: %w", err)
	}
	var st headlessStatus
	if err := json.Unmarshal(data, &st); err != nil {
		return headlessStatus{}, fmt.Errorf("parsing status.json: %w", err)
	}
	return st, nil
}

// translate maps the code of a daemon error to the session error it means, so
// errors.Is works across the daemon boundary; the daemon's error stays in the
// chain. A workspace_not_found answer also drops ref's cached workspace.
func (p *ClaudeHeadless) translate(ref Ref, err error) error {
	var coded interface{ ErrorCode() string }
	if !errors.As(err, &coded) {
		return err
	}
	switch coded.ErrorCode() {
	case "session_not_running":
		return fmt.Errorf("%w: %w", ErrNotRunning, err)
	case "workspace_not_found":
		p.mu.Lock()
		delete(p.workspaces, ref.ID)
		p.mu.Unlock()
		return fmt.Errorf("%w: %w", ErrNoSession, err)
	case "no_approval":
		return fmt.Errorf("%w: %w", ErrNoApproval, err)
	}
	return err
}

// workspace is the id of the workspace that holds ref's conversation: found
// by reading each runner's status.json, then remembered. ErrNoSession for a
// ref that isn't Claude's or isn't found.
func (p *ClaudeHeadless) workspace(ref Ref) (string, error) {
	if ref.Provider != ProviderClaude || ref.ID == "" {
		return "", ErrNoSession
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if id, ok := p.workspaces[ref.ID]; ok {
		if _, err := os.Stat(filepath.Join(p.stateDir, id, runnerDir, statusFile)); err == nil {
			return id, nil
		}
		delete(p.workspaces, ref.ID) // the workspace is gone: look again
	}
	entries, err := os.ReadDir(p.stateDir)
	if err != nil {
		return "", fmt.Errorf("reading the state directory: %w", err)
	}
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		st, err := p.readStatus(e.Name())
		if err == nil && st.Conversation == ref.ID {
			p.workspaces[ref.ID] = e.Name()
			return e.Name(), nil
		}
	}
	return "", ErrNoSession
}
