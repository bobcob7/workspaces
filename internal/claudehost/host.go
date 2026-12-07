package claudehost

import (
	"bufio"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/bobcob7/workspaces/internal/agent"
	"github.com/bobcob7/workspaces/internal/agent/tools"
	"github.com/bobcob7/workspaces/internal/claude"
	"github.com/bobcob7/workspaces/internal/proc"
	"github.com/bobcob7/workspaces/internal/runner"
	"github.com/bobcob7/workspaces/internal/session"
)

const (
	defaultGrace           = 30 * time.Second
	defaultKillWait        = 10 * time.Second
	defaultPoll            = 250 * time.Millisecond
	defaultApprovalTimeout = 10 * time.Minute
	maxStreamLine          = 8 << 20
	maxStreamFile          = 32 << 20
	stderrTailLines        = 20
	conversationMissing    = "No conversation found"
	streamFile             = "stream.jsonl"
	streamRotated          = "stream.1.jsonl"
	settingsFile           = "settings.json"
	exitStopped            = "stopped"
	exitFailed             = "failed"
	approvedByPolicy       = "policy"
	approvedByPerson       = "person"
	approvedByTimeout      = "timeout"
)

// Config is what one host runs with.
type Config struct {
	Files     runner.Files
	Run       runner.Run
	Dir       string            // workspace dir
	HostEnv   map[string]string // the host's own environment
	ConfigDir string            // ws CONFIG_DIR, for the default token file
	Resume    bool
	Grace     time.Duration // 30 s
	KillWait  time.Duration // 10 s
	Poll      time.Duration // 250 ms
}

// Host runs one headless claude session (design 5.2).
type Host struct {
	cfg     Config
	starter headlessStarter
	files   fileReader
	clock   func() time.Time
	log     *slog.Logger
}

// ClientStarter starts headless claudes with a claude.Client.
type ClientStarter struct {
	Client *claude.Client
}

// StartHeadless starts claude per spec.
//
//nolint:revive // unexported-return: the host consumes the interface; callers only pass the starter in.
func (s ClientStarter) StartHeadless(ctx context.Context, spec *claude.HeadlessSpec) (headlessProcess, error) {
	p, err := s.Client.StartHeadless(ctx, spec)
	if err != nil {
		return nil, fmt.Errorf("starting claude: %w", err)
	}
	return p, nil
}

// New returns a Host. files reads the token file; clock gives the time.
func New(cfg Config, starter headlessStarter, files fileReader, clock func() time.Time, log *slog.Logger) *Host { //nolint:gocritic // hugeParam: the spec fixes the by-value signature.
	if clock == nil {
		clock = time.Now
	}
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	if files == nil {
		files = osFiles{}
	}
	if cfg.Grace <= 0 {
		cfg.Grace = defaultGrace
	}
	if cfg.KillWait <= 0 {
		cfg.KillWait = defaultKillWait
	}
	if cfg.Poll <= 0 {
		cfg.Poll = defaultPoll
	}
	return &Host{cfg: cfg, starter: starter, files: files, clock: clock, log: log}
}

// Run runs the session until stop, a failure, or ctx ends; design 5.2. It
// returns nil when the session was stopped or ended in a state recorded in
// status.json's exit; it returns an error when claude died by itself, which
// leaves exit unset so the supervisor resumes the host.
func (h *Host) Run(ctx context.Context) error {
	s, err := h.setup()
	if err != nil || s == nil {
		return err
	}
	defer s.close()
	return s.loop(ctx)
}

// childEvent is one thing a claude process's reader goroutines found.
type childEvent struct {
	gen      int
	line     []byte
	overflow bool
	exit     *childExit
}

type childExit struct {
	code   int
	err    error
	stderr string
}

// child is the running claude and what the host has done to it.
type child struct {
	gen         int
	proc        headlessProcess
	stdinClosed bool
	idleExit    bool // stdin closed because the session was idle
	termAt      time.Time
	killAt      time.Time
	termSent    bool
}

// pendingAsk is an approval the host is waiting on.
type pendingAsk struct {
	requestID string
	input     jsontext.Value
	deadline  time.Time
}

// hostSession is the state of one Run call. Only run's goroutine touches it,
// except for the reader goroutines, which send on events.
type hostSession struct {
	h          *Host
	run        runner.Run
	claudeRun  runner.ClaudeRun
	token      Resolved
	red        *tools.Redactor
	redact     func(string) string
	tracker    *Tracker
	transcript *agent.Transcript
	stream     *streamLog
	inbox      Inbox
	status     runner.Status
	spec       claude.HeadlessSpec
	prompt     string

	events      chan childEvent
	done        chan struct{}
	wg          sync.WaitGroup
	gen         int
	child       *child
	queue       []InboxItem
	ask         *pendingAsk
	started     bool // the conversation exists: claude saw its first turn
	resumeNext  bool // the next claude start uses --resume
	wantPrompt  bool // the first start's prompt has not been written
	idleSince   time.Time
	stopping    bool
	stopReason  string
	lastWritten runner.Status
	lastExit    *childExit
}

// setup does steps 1 and 2 of design 5.2: it reads what the run needs and
// writes the first status.json, the supervisor's start handshake.
func (h *Host) setup() (*hostSession, error) {
	run := h.cfg.Run
	if run.Claude == nil {
		return nil, errors.New("run.toml has no [claude] table")
	}
	policy, err := policyFlags(run.Claude.Policy)
	if err != nil {
		return nil, err
	}
	token, err := ResolveToken(h.cfg.HostEnv, h.cfg.ConfigDir, h.files)
	if err != nil {
		return nil, h.failEarly(&run, fmt.Errorf("resolving the token: %w", err))
	}
	if token.Warning != "" {
		h.log.Warn("token file mode", "detail", token.Warning)
	}
	red := tools.NewRedactor(secretValues(h.cfg.HostEnv, token)...)
	prev, _ := h.cfg.Files.ReadStatus()
	started := prev.ConversationStarted || conversationOnDisk(h.cfg.HostEnv, run.Claude.ConfigDir, run.Claude.Conversation)
	s := &hostSession{
		h:          h,
		run:        run,
		claudeRun:  *run.Claude,
		token:      token,
		red:        red,
		redact:     red.Redact,
		tracker:    NewTracker(h.clock),
		inbox:      Inbox{Dir: filepath.Join(h.cfg.Files.Dir, "inbox"), Log: h.log},
		events:     make(chan childEvent, 64),
		done:       make(chan struct{}),
		started:    started,
		resumeNext: started,
		wantPrompt: !started,
		prompt:     run.Prompt,
		idleSince:  h.clock(),
	}
	s.tracker.SetRedactor(red.Redact)
	if err = os.MkdirAll(h.cfg.Files.Dir, 0o700); err != nil {
		return nil, fmt.Errorf("creating the runner directory: %w", err)
	}
	s.transcript, err = agent.OpenTranscript(h.cfg.Files.Transcript(), red)
	if err != nil {
		return nil, fmt.Errorf("opening the transcript: %w", err)
	}
	if err = s.prepare(policy); err != nil {
		return nil, err
	}
	s.status = h.initialStatus(&run, &prev, token)
	s.status.ConversationStarted = started
	if h.cfg.Resume {
		s.status.Restarts = prev.Restarts + 1
	}
	if err = s.writeStatus(true); err != nil {
		s.close()
		return nil, err
	}
	if h.cfg.Resume {
		s.writeEvent(RestartEvent(s.status.Restarts, "resume", 0, h.clock()))
	}
	return s, nil
}

// prepare opens the stream log, writes settings.json and builds claude's
// spec. On an error it closes what it opened.
func (s *hostSession) prepare(policy policyFlag) error {
	h := s.h
	var err error
	s.stream, err = openStreamLog(filepath.Join(h.cfg.Files.Dir, streamFile), maxStreamFile)
	if err != nil {
		_ = s.transcript.Close()
		return err
	}
	settingsPath := filepath.Join(h.cfg.Files.Dir, settingsFile)
	err = WriteSettings(settingsPath, Settings{
		Permissions: Permissions{Allow: s.claudeRun.Allow, Deny: s.claudeRun.Deny},
	})
	if err != nil {
		s.close()
		return err
	}
	s.spec = claude.HeadlessSpec{
		Dir:            h.cfg.Dir,
		Conversation:   s.claudeRun.Conversation,
		Model:          s.claudeRun.Model,
		Tools:          s.claudeRun.Tools,
		SettingsFile:   settingsPath,
		Instructions:   s.claudeRun.Instructions,
		PermissionMode: policy.mode,
		PromptsNone:    policy.promptsNone,
		PromptTool:     policy.promptTool,
		Env:            ChildEnv(h.cfg.HostEnv, s.token, s.claudeRun.ConfigDir, h.cfg.Files.ID),
	}
	return nil
}

// failEarly records a setup failure that retrying cannot fix as the run's exit
// and returns nil (setup then returns no session), so the supervisor doesn't resume a host that cannot start.
func (h *Host) failEarly(run *runner.Run, cause error) error {
	st := h.initialStatus(run, &runner.Status{}, Resolved{})
	msg := cause.Error()
	exit := exitFailed
	st.Exit = &exit
	st.ExitMessage = &msg
	st.State = string(session.StateFailed)
	st.Detail = msg
	if err := h.cfg.Files.WriteStatus(&st); err != nil {
		return fmt.Errorf("recording the failure %q: %w", msg, err)
	}
	h.log.Error("the host cannot start", "error", msg)
	return nil
}

func (h *Host) initialStatus(run *runner.Run, prev *runner.Status, token Resolved) runner.Status {
	started, err := (proc.Reader{}).StartTime(os.Getpid())
	if err != nil {
		started = h.clock()
	}
	st := runner.Status{
		Session:          run.Session,
		PID:              os.Getpid(),
		ProcessStartedAt: started.Truncate(time.Second),
		State:            string(session.StateStarting),
		Restarts:         prev.Restarts,
		Provider:         "claude",
		TokenSource:      string(token.Source),
		UpdatedAt:        h.clock().UTC(),
	}
	if run.Claude != nil {
		st.Conversation = run.Claude.Conversation
		st.Model = run.Claude.Model
	}
	return st
}

// close releases the files.
func (s *hostSession) close() {
	close(s.done)
	s.wg.Wait()
	_ = s.stream.close()
	_ = s.transcript.Close()
}

// loop is the loop of design 5.2 steps 3 to 7.
func (s *hostSession) loop(ctx context.Context) error {
	ticker := time.NewTicker(s.h.cfg.Poll)
	defer ticker.Stop()
	if err := s.start(ctx); err != nil {
		return s.crashed(fmt.Errorf("starting claude: %w", err))
	}
	ctxDone := ctx.Done()
	for {
		select {
		case <-ctxDone:
			s.beginStop("context")
			ctxDone = nil
		case ev := <-s.events:
			if done, err := s.onEvent(&ev); done {
				return err
			}
		case <-ticker.C:
			if done, err := s.tick(ctx); done {
				return err
			}
		}
		if s.stopping && s.child == nil {
			return s.stopped()
		}
	}
}

// start starts claude (step 3) and, on a first start, writes the prompt (step 4).
func (s *hostSession) start(ctx context.Context) error {
	s.gen++
	spec := s.spec
	spec.Resume = s.resumeNext
	p, err := s.h.starter.StartHeadless(ctx, &spec)
	if err != nil {
		return err
	}
	c := &child{gen: s.gen, proc: p}
	s.child = c
	var readers sync.WaitGroup
	var stderrTail string
	readers.Go(func() { s.readStdout(c.gen, p.Stdout()) })
	readers.Go(func() { stderrTail = s.readStderr(p.Stderr()) })
	s.wg.Go(func() {
		readers.Wait()
		code, waitErr := p.Wait()
		s.send(childEvent{gen: c.gen, exit: &childExit{code: code, err: waitErr, stderr: stderrTail}})
	})
	if !s.resumeNext {
		s.tracker.Wrote()
	} else if s.tracker.Status().State == session.StateStarting {
		s.tracker.Waiting()
	}
	s.idleSince = s.h.clock()
	if s.wantPrompt && s.prompt != "" {
		s.wantPrompt = false
		if err = s.writeUser(s.prompt); err != nil {
			return err
		}
	}
	return s.writeStatus(true)
}

// send delivers ev to the loop unless the loop is gone.
func (s *hostSession) send(ev childEvent) {
	select {
	case s.events <- ev:
	case <-s.done:
	}
}

// readStdout sends each stdout line, up to maxStreamLine bytes, to the loop.
func (s *hostSession) readStdout(gen int, r io.Reader) {
	br := bufio.NewReaderSize(r, 64<<10)
	var line []byte
	overflow := false
	for {
		frag, isPrefix, err := br.ReadLine()
		if err != nil {
			if len(line) > 0 && !overflow {
				s.send(childEvent{gen: gen, line: line})
			}
			return
		}
		if !overflow {
			line = append(line, frag...)
			if len(line) > maxStreamLine {
				overflow = true
				line = nil
			}
		}
		if isPrefix {
			continue
		}
		if overflow {
			s.send(childEvent{gen: gen, overflow: true})
		} else if len(line) > 0 {
			s.send(childEvent{gen: gen, line: line})
		}
		line, overflow = nil, false
	}
}

// readStderr keeps the last lines of stderr, redacted, for exit_message.
func (s *hostSession) readStderr(r io.Reader) string {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), maxStreamLine)
	var lines []string
	for sc.Scan() {
		lines = append(lines, sc.Text())
		if len(lines) > stderrTailLines {
			lines = lines[1:]
		}
	}
	_, _ = io.Copy(io.Discard, r)
	return clip(s.redact(strings.Join(lines, "\n")), textLimit)
}

// onEvent handles one reader event. It reports true when Run is over.
func (s *hostSession) onEvent(ev *childEvent) (bool, error) {
	if s.child == nil || ev.gen != s.child.gen {
		return false, nil
	}
	switch {
	case ev.exit != nil:
		return s.childExited(ev.exit)
	case ev.overflow:
		s.h.log.Warn("a stream line was too long and was skipped", "event", "stream_overflow")
		return false, nil
	}
	s.onLine(ev.line)
	return false, nil
}

// onLine is step 5's read: log the raw line, parse it, write the events and
// move the status.
func (s *hostSession) onLine(line []byte) {
	if err := s.stream.write(s.redact(string(line))); err != nil {
		s.h.log.Warn("writing stream.jsonl failed", "error", err.Error())
	}
	ev, err := claude.ParseStreamEvent(line)
	if err != nil {
		s.h.log.Warn("skipping an unparsable stream line", "error", err.Error())
		return
	}
	changed := s.tracker.Observe(ev)
	now := s.h.clock()
	for _, out := range Events(ev, s.tracker.Status().Turns, now, s.redact) {
		if out.Kind == kindStart {
			s.markStart(&out)
		}
		s.writeEvent(out)
	}
	if ev.Control != nil && ev.Control.Subtype == "can_use_tool" {
		s.onControl(ev.Control)
	}
	if ev.Result != nil {
		s.started = true
		s.resumeNext = true
		s.idleSince = now
		if s.tracker.Status().State == session.StateIdle {
			s.status.Step = s.tracker.Status().Turns
		}
	}
	if changed || ev.Init != nil || ev.Result != nil || ev.Control != nil {
		s.persist(ev.Init != nil)
	}
}

// markStart says in the start event whether this process resumes. It does
// not mark the conversation started: claude's init comes before its first
// turn is on disk, and a host killed in that gap must start fresh.
func (s *hostSession) markStart(out *agent.Event) {
	if p, ok := out.Payload.(map[string]any); ok {
		p["resume"] = s.spec.Resume || s.resumeNext
	}
}

// conversationOnDisk reports whether claude has the transcript of
// conversation id, the file it writes once it has taken a turn. claude keeps
// it under <config dir>/projects/<project>/<id>.jsonl; an empty configDir is
// claude's default, CLAUDE_CONFIG_DIR from the host env or else ~/.claude.
func conversationOnDisk(hostEnv map[string]string, configDir, id string) bool {
	base := configDir
	if base == "" {
		base = hostEnv["CLAUDE_CONFIG_DIR"]
	}
	if base == "" && hostEnv["HOME"] != "" {
		base = filepath.Join(hostEnv["HOME"], ".claude")
	}
	if base == "" || id == "" {
		return false
	}
	matches, _ := filepath.Glob(filepath.Join(base, "projects", "*", id+".jsonl"))
	return len(matches) > 0
}

// persist writes status.json, logging a failure.
func (s *hostSession) persist(force bool) {
	if err := s.writeStatus(force); err != nil {
		s.h.log.Warn("writing status.json failed", "error", err.Error())
	}
}

// writeStatus fills status.json from the tracker and writes it. A write of
// an unchanged status is skipped unless force.
func (s *hostSession) writeStatus(force bool) error {
	t := s.tracker.Status()
	st := s.status
	st.State = string(t.State)
	st.Detail = t.Detail
	st.Turns = t.Turns
	st.Step = t.Turns
	st.Pending = t.Pending
	st.ProfileTokens = t.ProfileTokens
	st.ResetsAt = t.ResetsAt
	st.ConversationStarted = s.started
	st.Usage = agent.Usage{
		Requests:         t.Turns,
		PromptTokens:     t.Usage.InputTokens + t.Usage.CacheCreationTokens + t.Usage.CacheReadTokens,
		CompletionTokens: t.Usage.OutputTokens,
	}
	st.UpdatedAt = t.UpdatedAt.UTC()
	if !force && sameStatus(&st, &s.lastWritten) {
		return nil
	}
	s.status = st
	if err := s.h.cfg.Files.WriteStatus(&st); err != nil {
		return fmt.Errorf("writing status: %w", err)
	}
	s.lastWritten = st
	return nil
}

func sameStatus(a, b *runner.Status) bool {
	ap, bp := a.Pending, b.Pending
	if (ap == nil) != (bp == nil) || (ap != nil && ap.RequestID != bp.RequestID) {
		return false
	}
	return a.State == b.State && a.Detail == b.Detail && a.Turns == b.Turns &&
		a.ProfileTokens == b.ProfileTokens && a.ConversationStarted == b.ConversationStarted &&
		a.Exit == b.Exit
}

func (s *hostSession) writeEvent(ev agent.Event) {
	if err := s.transcript.Write(ev); err != nil {
		s.h.log.Warn("writing the transcript failed", "error", err.Error())
	}
}

// tick is step 5's 250 ms work: the inbox, the stop file, approval timeouts,
// idle exit and the stop escalation.
func (s *hostSession) tick(ctx context.Context) (bool, error) {
	now := s.h.clock()
	if s.stopping {
		s.escalate(now)
		return false, nil
	}
	if s.h.cfg.Files.StopRequested() {
		s.beginStop("stop file")
		return false, nil
	}
	items, err := s.inbox.Take()
	if err != nil {
		s.h.log.WarnContext(ctx, "reading the inbox failed", "error", err.Error())
	}
	s.queue = append(s.queue, items...)
	if err = s.drain(ctx); err != nil {
		return true, s.crashed(err)
	}
	s.checkApprovalTimeout(now)
	s.checkIdle(now)
	return false, nil
}

// drain writes the queued inbox items that can be handled now: an approval
// answer needs a live claude; a user turn starts one when there is none, but
// waits while one is closing its stdin.
func (s *hostSession) drain(ctx context.Context) error {
	var rest []InboxItem
	for i := range s.queue {
		item := s.queue[i]
		handled, err := s.handle(ctx, &item)
		if err != nil {
			return err
		}
		if !handled {
			rest = append(rest, item)
		}
	}
	s.queue = rest
	return nil
}

func (s *hostSession) handle(ctx context.Context, item *InboxItem) (bool, error) {
	switch item.Type {
	case "user":
		if s.child != nil && s.child.stdinClosed {
			return false, nil
		}
		if s.child == nil {
			if err := s.start(ctx); err != nil {
				return false, fmt.Errorf("restarting claude: %w", err)
			}
		}
		return true, s.writeUser(item.Text)
	case "approve":
		s.answer(item)
		return true, nil
	}
	s.h.log.WarnContext(ctx, "ignoring an inbox item of an unknown type", "type", item.Type)
	return true, nil
}

// writeUser writes one user turn to claude's stdin (step 4 and the inbox).
func (s *hostSession) writeUser(text string) error {
	line, err := json.Marshal(map[string]any{
		"type":    "user",
		"message": map[string]any{"role": "user", "content": text},
	})
	if err != nil {
		return fmt.Errorf("encoding a user turn: %w", err)
	}
	if err = s.writeLine(line); err != nil {
		return err
	}
	s.writeEvent(UserEvent(text, s.tracker.Status().Turns, s.h.clock(), s.redact))
	s.tracker.Wrote()
	s.persist(false)
	return nil
}

func (s *hostSession) writeLine(line []byte) error {
	if s.child == nil || s.child.stdinClosed {
		return errors.New("claude's stdin is closed")
	}
	if _, err := s.child.proc.Stdin().Write(append(line, '\n')); err != nil {
		return fmt.Errorf("writing to claude: %w", err)
	}
	return nil
}

// onControl applies the policy (design 5.5) to a can_use_tool request.
func (s *hostSession) onControl(c *claude.StreamControl) {
	if allow, ok := decide(c, s.claudeRun.Allow, s.claudeRun.Deny); ok {
		message := ""
		if !allow {
			message = "denied by ws policy"
		}
		s.respond(c.RequestID, c.Input, allow, message, approvedByPolicy)
		return
	}
	timeout := s.claudeRun.ApprovalTimeout
	if timeout <= 0 {
		timeout = defaultApprovalTimeout
	}
	s.ask = &pendingAsk{requestID: c.RequestID, input: c.Input, deadline: s.h.clock().Add(timeout)}
}

// answer applies a person's approve item to the pending request.
func (s *hostSession) answer(item *InboxItem) {
	if s.ask == nil || s.ask.requestID != item.RequestID {
		s.h.log.Warn("ignoring an approval for no pending request", "request_id", item.RequestID)
		return
	}
	message := item.Message
	if !item.Allow && message == "" {
		message = "denied by a person"
	}
	s.respond(item.RequestID, s.ask.input, item.Allow, message, approvedByPerson)
}

// checkApprovalTimeout denies a request nobody answered in time.
func (s *hostSession) checkApprovalTimeout(now time.Time) {
	if s.ask != nil && !now.Before(s.ask.deadline) {
		s.respond(s.ask.requestID, s.ask.input, false, "no one answered in time", approvedByTimeout)
	}
}

// respond writes the control_response for requestID and records it.
func (s *hostSession) respond(requestID string, input jsontext.Value, allow bool, message, by string) {
	inner := map[string]any{"behavior": "deny", "message": message}
	if allow {
		inner = map[string]any{"behavior": "allow", "updatedInput": input}
		if len(input) == 0 {
			inner["updatedInput"] = map[string]any{}
		}
	}
	line, err := json.Marshal(map[string]any{
		"type": "control_response",
		"response": map[string]any{
			"subtype":    "success",
			"request_id": requestID,
			"response":   inner,
		},
	})
	if err == nil {
		err = s.writeLine(line)
	}
	if err != nil {
		s.h.log.Warn("answering an approval failed", "request_id", requestID, "error", err.Error())
		return
	}
	s.ask = nil
	s.writeEvent(ApprovalEvent(requestID, allow, by, s.tracker.Status().Turns, s.h.clock()))
	s.tracker.Answered(requestID)
	s.persist(false)
}

// checkIdle closes claude's stdin once the session has been idle for idle_exit.
func (s *hostSession) checkIdle(now time.Time) {
	c := s.child
	if c == nil || c.stdinClosed || s.claudeRun.IdleExit <= 0 || len(s.queue) > 0 || s.ask != nil {
		return
	}
	if s.tracker.Status().State != session.StateIdle || now.Sub(s.idleSince) < s.claudeRun.IdleExit {
		return
	}
	c.idleExit = true
	s.closeStdin()
}

func (s *hostSession) closeStdin() {
	c := s.child
	if c == nil || c.stdinClosed {
		return
	}
	c.stdinClosed = true
	if err := c.proc.Stdin().Close(); err != nil {
		s.h.log.Warn("closing claude's stdin failed", "error", err.Error())
	}
}

// beginStop starts step 6: close stdin and let the turn finish.
func (s *hostSession) beginStop(reason string) {
	s.stopping = true
	s.stopReason = reason
	if s.ask != nil {
		s.respond(s.ask.requestID, s.ask.input, false, "the host is stopping", approvedByPolicy)
	}
	c := s.child
	if c == nil {
		return
	}
	now := s.h.clock()
	c.termAt = now.Add(s.h.cfg.Grace)
	c.killAt = c.termAt.Add(s.h.cfg.KillWait)
	s.closeStdin()
}

// escalate is step 6's SIGTERM after the grace and SIGKILL after that, both to
// the group, never to claude alone.
func (s *hostSession) escalate(now time.Time) {
	c := s.child
	if c == nil {
		return
	}
	if !c.termSent && !now.Before(c.termAt) {
		c.termSent = true
		s.signal(c, syscall.SIGTERM)
	}
	if c.termSent && !now.Before(c.killAt) {
		s.signal(c, syscall.SIGKILL)
	}
}

func (s *hostSession) signal(c *child, sig syscall.Signal) {
	if err := c.proc.Signal(sig); err != nil {
		s.h.log.Warn("signalling claude's group failed", "signal", sig.String(), "error", err.Error())
	}
}

// childExited is step 7 and the end of step 6.
func (s *hostSession) childExited(x *childExit) (bool, error) {
	c := s.child
	s.child = nil
	s.ask = nil
	if x.err != nil {
		s.h.log.Warn("waiting for claude failed", "error", x.err.Error())
	}
	switch {
	case s.stopping:
		s.lastExit = x
		return false, nil
	case c.idleExit && x.code == 0:
		s.writeEvent(ExitEvent("idle_exit", x.code, "", s.tracker.Status().Turns, s.h.clock(), s.redact))
		s.persist(true)
		return false, nil
	case strings.Contains(x.stderr, conversationMissing):
		return true, s.conversationMissing(x)
	}
	return true, s.crashed(fmt.Errorf("claude exited with code %d: %s", x.code, x.stderr))
}

// stopped records the end of a stop.
func (s *hostSession) stopped() error {
	x := s.lastExit
	code := 0
	if x != nil {
		code = x.code
	}
	s.writeEvent(ExitEvent(exitStopped, code, "", s.tracker.Status().Turns, s.h.clock(), s.redact))
	return s.recordExit(exitStopped, string(session.StateStopped), "", "")
}

// conversationMissing is the one exit 1 the host does not retry.
func (s *hostSession) conversationMissing(x *childExit) error {
	where := s.claudeRun.ConfigDir
	if where == "" {
		where = "the default config dir"
	}
	detail := "conversation missing in " + where
	s.writeEvent(ExitEvent(exitFailed, x.code, detail, s.tracker.Status().Turns, s.h.clock(), s.redact))
	return s.recordExit(exitFailed, string(session.StateFailed), detail, x.stderr)
}

// crashed records claude's death without setting exit, so the supervisor
// resumes the host; it returns cause for the host's exit status.
func (s *hostSession) crashed(cause error) error {
	msg := clip(s.redact(cause.Error()), textLimit)
	code := -1
	if s.lastExit != nil {
		code = s.lastExit.code
	}
	s.writeEvent(ExitEvent("crashed", code, msg, s.tracker.Status().Turns, s.h.clock(), s.redact))
	s.status.ExitMessage = &msg
	s.persist(true)
	return errors.New(msg)
}

// recordExit writes the final status: exit set, the process gone.
func (s *hostSession) recordExit(exit, state, detail, message string) error {
	if err := s.writeStatus(true); err != nil {
		return err
	}
	st := s.status
	st.State = state
	st.Exit = &exit
	if detail != "" {
		st.Detail = detail
	}
	if message != "" {
		st.ExitMessage = &message
	} else if detail != "" {
		st.ExitMessage = &detail
	}
	st.Pending = nil
	st.UpdatedAt = s.h.clock().UTC()
	if err := s.h.cfg.Files.WriteStatus(&st); err != nil {
		return fmt.Errorf("writing the final status: %w", err)
	}
	s.status = st
	return nil
}

// policyFlag is the claude flags of one policy (design 5.5).
type policyFlag struct {
	mode                    string
	promptsNone, promptTool bool
}

func policyFlags(name string) (policyFlag, error) {
	switch name {
	case "", "auto":
		return policyFlag{mode: "auto", promptsNone: true}, nil
	case "accept-edits":
		return policyFlag{mode: "acceptEdits", promptsNone: true}, nil
	case "bypass":
		return policyFlag{mode: "bypassPermissions"}, nil
	case "ask":
		return policyFlag{mode: "default", promptTool: true}, nil
	}
	return policyFlag{}, fmt.Errorf("unknown policy %q", name)
}

// secretValues are the values the redactor hides: the token and the values
// of the names the host's env lists as secrets.
func secretValues(env map[string]string, token Resolved) []string {
	values := []string{token.Value, env["ANTHROPIC_API_KEY"], env[tokenEnvName]}
	for name := range strings.SplitSeq(env["WS_RUNNER_SECRET_NAMES"], ",") {
		if name = strings.TrimSpace(name); name != "" {
			values = append(values, env[name])
		}
	}
	return values
}

// decide applies the allow and deny rules to a request: deny wins. ok is
// false when no rule matches.
func decide(c *claude.StreamControl, allow, deny []string) (allowed, ok bool) {
	command := bashCommand(c)
	for _, rule := range deny {
		if ruleMatches(rule, c.Tool, command) {
			return false, true
		}
	}
	for _, rule := range allow {
		if ruleMatches(rule, c.Tool, command) {
			return true, true
		}
	}
	return false, false
}

// bashCommand is the command of a Bash request, else "".
func bashCommand(c *claude.StreamControl) string {
	if c.Tool != "Bash" {
		return ""
	}
	var in struct {
		Command string `json:"command"`
	}
	if err := json.Unmarshal(c.Input, &in); err != nil {
		return ""
	}
	return in.Command
}

// ruleMatches reports whether rule covers a tool use: "Tool" matches the tool
// by name, "Bash(pattern)" matches a Bash command against pattern, where *
// stands for any text. Other Tool(pattern) rules never match here; Claude Code
// applies them itself.
func ruleMatches(rule, tool, command string) bool {
	name, pattern, hasPattern := strings.Cut(rule, "(")
	if !hasPattern {
		return rule == tool
	}
	if name != "Bash" || tool != "Bash" || !strings.HasSuffix(pattern, ")") {
		return false
	}
	return glob(strings.TrimSuffix(pattern, ")"), command)
}

// glob matches s against pattern, where * stands for any run of characters.
func glob(pattern, s string) bool {
	parts := strings.Split(pattern, "*")
	if len(parts) == 1 {
		return pattern == s
	}
	if !strings.HasPrefix(s, parts[0]) {
		return false
	}
	s = s[len(parts[0]):]
	last := parts[len(parts)-1]
	for _, mid := range parts[1 : len(parts)-1] {
		i := strings.Index(s, mid)
		if i < 0 {
			return false
		}
		s = s[i+len(mid):]
	}
	return strings.HasSuffix(s, last)
}

// streamLog is stream.jsonl, rotated to stream.1.jsonl at a size limit.
type streamLog struct {
	path  string
	limit int64
	file  *os.File
	size  int64
}

func openStreamLog(path string, limit int64) (*streamLog, error) {
	l := &streamLog{path: path, limit: limit}
	if err := l.open(); err != nil {
		return nil, err
	}
	return l, nil
}

func (l *streamLog) open() error {
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("opening stream.jsonl: %w", err)
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return fmt.Errorf("reading stream.jsonl's size: %w", err)
	}
	l.file, l.size = f, info.Size()
	return nil
}

// write appends line, rotating first when it would pass the limit.
func (l *streamLog) write(line string) error {
	n := int64(len(line) + 1)
	if l.size > 0 && l.size+n > l.limit {
		if err := l.rotate(); err != nil {
			return err
		}
	}
	if _, err := l.file.WriteString(line + "\n"); err != nil {
		return fmt.Errorf("writing stream.jsonl: %w", err)
	}
	l.size += n
	return nil
}

func (l *streamLog) rotate() error {
	if err := l.file.Close(); err != nil {
		return fmt.Errorf("closing stream.jsonl: %w", err)
	}
	if err := os.Rename(l.path, filepath.Join(filepath.Dir(l.path), streamRotated)); err != nil {
		return fmt.Errorf("rotating stream.jsonl: %w", err)
	}
	return l.open()
}

func (l *streamLog) close() error { return l.file.Close() }
