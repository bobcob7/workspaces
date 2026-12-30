package claudehost

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/bobcob7/workspaces/internal/agent"
	"github.com/bobcob7/workspaces/internal/agent/tools"
	"github.com/bobcob7/workspaces/internal/claude"
	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/proc"
	"github.com/bobcob7/workspaces/internal/procgroup"
	"github.com/bobcob7/workspaces/internal/runner"
	"github.com/bobcob7/workspaces/internal/session"
)

const (
	defaultGrace           = 5 * time.Second
	defaultKillWait        = 5 * time.Second
	defaultShutdownWait    = 10 * time.Second
	defaultPoll            = 250 * time.Millisecond
	defaultApprovalTimeout = 10 * time.Minute
	maxEchoed              = 1024
	maxStreamLine          = 8 << 20
	maxStreamFile          = 32 << 20
	stderrTailLines        = 20
	maxInitFailures        = 3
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

// defaultBackoff is the wait before a start after a claude that died before
// system/init, by how many have died in a row (design §5.2 step 8).
//
//nolint:gochecknoglobals // a read-only default.
var defaultBackoff = []time.Duration{5 * time.Second, 30 * time.Second, 2 * time.Minute}

// SessionConfig is what one session runs with.
type SessionConfig struct {
	Files          runner.Files
	Run            runner.Run
	Dir            string            // workspace dir
	RunnerEnv      map[string]string // daemon env plus RunnerEnv (secrets.env)
	Hooks          map[string]any    // the settings' hooks; nil for none
	ConfigDir      string            // ws CONFIG_DIR, for the default token file
	OwnerPID       int               // the daemon's pid, written as status.json pid
	OwnerStartedAt time.Time
	Grace          time.Duration   // stop: interrupt and stdin closed to SIGTERM; 5 s
	KillWait       time.Duration   // stop: SIGTERM to SIGKILL; 5 s (10 s in all)
	ShutdownWait   time.Duration   // shutdown: SIGTERM to SIGKILL; 10 s
	Poll           time.Duration   // housekeeping tick; 250 ms
	Backoff        []time.Duration // waits after a claude died before init; 5 s, 30 s, 2 min
	Mail           mailbox         // the mailbox; nil sends without storing a message
	Root           string          // the mailbox root: the tree's root workspace id
	Ancestors      []string        // this workspace's ancestors, nearest (the parent) first: the senders whose mail is framed into its input
}

// Session is one headless claude session, driven by one goroutine (design
// §5.2). Open starts the goroutine; the other methods hand it a command.
type Session struct {
	cfg     SessionConfig
	starter headlessStarter
	files   fileReader
	procs   processReader
	signal  func(pgid int, sig syscall.Signal) error
	clock   func() time.Time
	log     *slog.Logger

	cmds chan command
	wake chan struct{} // capacity 1: a Notify the loop has not yet taken
	mu   sync.Mutex
	done chan struct{} // closed when the goroutine has ended; nil before Open
}

// command is one request to the session's goroutine. run returns wait true
// when the reply comes at the end of the loop (stop and shutdown).
type command struct {
	run   func(l *loop) (wait bool, err error)
	reply chan error
}

// ClientStarter starts headless claudes with a claude.Client.
type ClientStarter struct {
	Client *claude.Client
}

// StartHeadless starts claude per spec.
//
//nolint:revive // unexported-return: the session consumes the interface; callers only pass the starter in.
func (s ClientStarter) StartHeadless(ctx context.Context, spec *claude.HeadlessSpec) (headlessProcess, error) {
	p, err := s.Client.StartHeadless(ctx, spec)
	if err != nil {
		return nil, fmt.Errorf("starting claude: %w", err)
	}
	return p, nil
}

// NewSession returns a Session. files reads the token file and finds the
// conversation on disk; clock gives the time.
func NewSession(cfg SessionConfig, starter headlessStarter, files fileReader, clock func() time.Time, log *slog.Logger) *Session { //nolint:gocritic // hugeParam: the spec fixes the by-value signature.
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
	if cfg.ShutdownWait <= 0 {
		cfg.ShutdownWait = defaultShutdownWait
	}
	if cfg.Poll <= 0 {
		cfg.Poll = defaultPoll
	}
	if len(cfg.Backoff) == 0 {
		cfg.Backoff = defaultBackoff
	}
	return &Session{
		cfg: cfg, starter: starter, files: files, procs: proc.Reader{}, signal: procgroup.Signal,
		clock: clock, log: log, cmds: make(chan command), wake: make(chan struct{}, 1),
	}
}

// Live reports whether the session's goroutine is running.
func (s *Session) Live() bool {
	s.mu.Lock()
	done := s.done
	s.mu.Unlock()
	if done == nil {
		return false
	}
	select {
	case <-done:
		return false
	default:
		return true
	}
}

// Open recovers the session at daemon boot or after Start (design §8) and
// leaves it idle with no claude, or starts the first turn for a new run. A
// setup failure that retrying cannot fix is recorded as the run's exit and
// returns nil, leaving the session not live.
func (s *Session) Open(ctx context.Context) error {
	if s.Live() {
		return nil
	}
	l, err := s.setup(ctx)
	if err != nil || l == nil {
		return err
	}
	done := make(chan struct{})
	s.mu.Lock()
	s.done = done
	s.mu.Unlock()
	go func() {
		defer close(done)
		l.run()
	}()
	return nil
}

// Send writes text as the next user turn, starting claude with --resume first
// when none runs.
//
// The text is stored as a person's instruction first, then written with a uuid.
// The state returned is "written" once the line is on claude's stdin and
// "queued" when a closing claude holds it; it is "delivered" only after the
// replay echo, which a later receipt records (design §6.2).
func (s *Session) Send(ctx context.Context, text string) (session.Sent, error) {
	var sent session.Sent
	err := s.do(ctx, func(l *loop) (bool, error) {
		var err error
		sent, err = l.send(ctx, text)
		return false, err
	})
	return sent, err
}

// Deliver writes the messages the mailbox holds for this workspace now (design
// §6.2, §6.5): framed, in seq order, once each. It answers how many it wrote
// and how many stay queued.
func (s *Session) Deliver(ctx context.Context) (session.Delivery, error) {
	var d session.Delivery
	err := s.do(ctx, func(l *loop) (bool, error) {
		var err error
		d, err = l.deliver()
		return false, err
	})
	return d, err
}

// Notify wakes the delivery loop: mail for this workspace was stored or a
// cancel is due (design §6.2). It never blocks and answers nothing; a wake
// that is already pending covers this one, and a session that is not open
// has no loop to wake.
func (s *Session) Notify() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Interrupt ends the turn in flight without ending claude. A session with no
// claude process is session.ErrNotRunning. The mail service calls it before it
// stores a cancel, so the queue stays held until the cancel arrives or the hold
// times out.
func (s *Session) Interrupt(ctx context.Context) error {
	return s.do(ctx, func(l *loop) (bool, error) { return false, l.interruptForCancel() })
}

// Approve answers the pending approval request.
func (s *Session) Approve(ctx context.Context, d session.Decision) error {
	return s.do(ctx, func(l *loop) (bool, error) { return false, l.approve(&d) })
}

// Stop is the person's stop: interrupt the turn, close stdin, Grace, SIGTERM
// the group, KillWait, SIGKILL the group; exit = "stopped" and the marker is removed.
func (s *Session) Stop(ctx context.Context) error {
	return s.end(ctx, func(l *loop) (bool, error) {
		l.beginStop(false)
		return true, nil
	})
}

// Shutdown is the daemon's: SIGTERM the group now, ShutdownWait, SIGKILL; exit
// stays unset and the marker stays, so the next daemon resumes.
func (s *Session) Shutdown(ctx context.Context) error {
	return s.end(ctx, func(l *loop) (bool, error) {
		l.beginStop(true)
		return true, nil
	})
}

// end runs a command that ends the loop and waits until the goroutine is gone.
func (s *Session) end(ctx context.Context, run func(l *loop) (bool, error)) error {
	if err := s.do(ctx, run); err != nil {
		return err
	}
	s.mu.Lock()
	done := s.done
	s.mu.Unlock()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("waiting for the session to end: %w", ctx.Err())
	}
}

// do hands c to the goroutine and waits for its reply.
func (s *Session) do(ctx context.Context, run func(l *loop) (bool, error)) error {
	s.mu.Lock()
	done := s.done
	s.mu.Unlock()
	if done == nil {
		return session.ErrNotRunning
	}
	c := command{run: run, reply: make(chan error, 1)}
	select {
	case s.cmds <- c:
	case <-done:
		return session.ErrNotRunning
	case <-ctx.Done():
		return fmt.Errorf("sending to the session: %w", ctx.Err())
	}
	select {
	case err := <-c.reply:
		return err
	case <-ctx.Done():
		return fmt.Errorf("waiting for the session: %w", ctx.Err())
	}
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

// child is the running claude and what the session has done to it.
type child struct {
	gen         int
	proc        headlessProcess
	stdinClosed bool
	idleExit    bool // stdin closed because the session was idle
	sawInit     bool
	termAt      time.Time
	killAt      time.Time
	termSent    bool
}

// pendingAsk is an approval the session is waiting on.
type pendingAsk struct {
	requestID string
	input     jsontext.Value
	deadline  time.Time
	toParent  bool // an approval_request went to the parent
}

// loop is the state of the session's goroutine. Only that goroutine touches
// it, except for the reader goroutines, which send on events.
type loop struct {
	s          *Session
	ctx        context.Context //nolint:containedctx // the goroutine outlives Open; starts it makes use this, detached from Open's cancellation.
	claudeRun  runner.ClaudeRun
	token      Resolved
	redact     func(string) string
	tracker    *Tracker
	transcript *eventWriter
	mapper     Mapper
	stream     *streamLog
	status     runner.Status
	spec       claude.HeadlessSpec
	prompt     string
	scope      pathScope // where a file tool may go without a person

	events        chan childEvent
	done          chan struct{}
	wg            sync.WaitGroup
	gen           int
	child         *child
	queue         []turn              // user turns that wait for a closing claude to exit
	pending       map[string]string   // uuid of a line written and not yet echoed -> its mailbox id ("" for a line with none)
	echoed        map[string]struct{} // uuids already echoed, so a late second echo is ignored
	ask           *pendingAsk
	started       bool // the conversation exists: claude saw its first turn
	wantPrompt    bool // the first turn's prompt has not been written
	idleSince     time.Time
	interrupted   *session.Interrupted
	initFails     int
	retry         *retryStart
	lastText      string // the turn in flight, in memory only, for a start that died before init
	lastID        string // the mailbox id of lastText, if it came from a message
	stopping      bool
	stopSeq       int
	shutdown      bool
	waiters       []chan error
	lastWritten   runner.Status
	lastExit      *childExit
	policy        policyFlag
	violation     string    // the policy claude did not apply: the run fails instead of stopping
	interruptSent bool      // the turn in flight was interrupted; its result clears it
	holdUntil     time.Time // a cancel is in progress until its turn's result or this time; zero = none
	cancelDue     bool      // the service interrupted and has not stored its cancel: a result keeps the hold
	lastDeliver   time.Time // when the delivery loop last ran
	interrupts    int       // interrupts written, for their request ids
	noticedAt     time.Time // when the last notice to this parent was written; zero = none
	noticedSeq    int64     // the seq of the newest message the last notice named
}

// turn is one user turn: its text and the mailbox message it came from, if any.
// A ws notice is a turn too: about names its subject and ids the messages it
// names, and it is recorded as a notice rather than as the user's text.
type turn struct {
	text  string
	id    string
	about string
	ids   []string
}

// retryStart is a start that waits out its backoff.
type retryStart struct {
	at   time.Time
	text string
	id   string
}

// setup is Open's work: the boot step of design §8, then the first status.
func (s *Session) setup(ctx context.Context) (*loop, error) {
	run := s.cfg.Run
	if run.Claude == nil {
		return nil, errors.New("run.toml has no [claude] table")
	}
	prev, _ := s.cfg.Files.ReadStatus()
	policy, perms, err := s.checkPolicy(&run)
	if err != nil {
		return nil, s.setupFailure(&run, &prev, err)
	}
	token, err := ResolveToken(s.cfg.RunnerEnv, s.cfg.ConfigDir, s.files)
	if err != nil {
		return nil, s.failEarly(&run, &prev, fmt.Errorf("resolving the token: %w", err))
	}
	if token.Warning != "" {
		s.log.WarnContext(ctx, "token file mode", "detail", token.Warning)
	}
	if err = os.MkdirAll(s.cfg.Files.Dir, 0o700); err != nil {
		return nil, fmt.Errorf("creating the runner directory: %w", err)
	}
	s.stopStale(ctx, &prev)
	red := tools.NewRedactor(secretValues(s.cfg.RunnerEnv, token)...)
	l := &loop{
		s: s, ctx: context.WithoutCancel(ctx), claudeRun: *run.Claude, token: token, redact: red.Redact,
		tracker: NewTracker(s.clock), prompt: run.Prompt,
		events: make(chan childEvent, 64), done: make(chan struct{}),
		idleSince: s.clock(), interrupted: prev.Interrupted,
		pending: map[string]string{}, echoed: map[string]struct{}{},
	}
	l.tracker.SetRedactor(red.Redact)
	l.transcript, err = newEventWriter(s.cfg.Files.Transcript(), red.Redact)
	if err != nil {
		return nil, fmt.Errorf("opening the transcript: %w", err)
	}
	if err = l.prepare(policy, &perms); err != nil {
		return nil, s.setupFailure(&run, &prev, err)
	}
	l.started = prev.ConversationStarted || s.conversationOnDisk(run.Claude)
	l.status = s.initialStatus(&run, &prev, token)
	if err = l.recover(); err != nil {
		l.close()
		return nil, err
	}
	l.status.ConversationStarted = l.started
	l.wantPrompt = !l.started
	l.resumeCounts(&prev)
	if err = l.writeStatus(true); err != nil {
		l.close()
		return nil, err
	}
	if l.wantPrompt && l.prompt != "" {
		if err = l.firstTurn(ctx); err != nil {
			l.close()
			return nil, err
		}
	}
	l.drain()
	return l, nil
}

// resumeCounts restores the turn and usage totals of a started conversation,
// then reconciles the mailbox against them.
func (l *loop) resumeCounts(prev *runner.Status) {
	if l.started {
		l.tracker.Resume(prev.Turns, prev.ProfileTokens, session.Usage{
			InputTokens: prev.Usage.PromptTokens, OutputTokens: prev.Usage.CompletionTokens, CostUSD: prev.CostUSD,
		})
	}
	l.reconcile()
}

// stopStale stops a claude a dead daemon left running, by child_pid and its
// start time, the way a shutdown does (design §8).
func (s *Session) stopStale(ctx context.Context, prev *runner.Status) {
	if prev.ChildPID == 0 || prev.ChildStartedAt.IsZero() {
		return
	}
	start, err := s.procs.StartTime(prev.ChildPID)
	if err != nil || !sameStartTime(start, prev.ChildStartedAt) {
		return
	}
	if err = s.signal(prev.ChildPID, syscall.SIGTERM); err != nil {
		s.log.WarnContext(ctx, "stopping a stale claude failed", "pid", prev.ChildPID, "error", err.Error())
	}
	// A cancelled ctx ends the wait early; the stale claude is killed either
	// way, since leaving it running is worse than not waiting.
	timer := time.NewTimer(s.cfg.ShutdownWait)
	defer timer.Stop()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
wait:
	for s.alive(prev) {
		select {
		case <-ctx.Done():
			break wait
		case <-timer.C:
			break wait
		case <-tick.C:
		}
	}
	if s.alive(prev) {
		if err = s.signal(prev.ChildPID, syscall.SIGKILL); err != nil {
			s.log.WarnContext(ctx, "killing a stale claude failed", "pid", prev.ChildPID, "error", err.Error())
		}
	}
}

func (s *Session) alive(prev *runner.Status) bool {
	start, err := s.procs.StartTime(prev.ChildPID)
	return err == nil && sameStartTime(start, prev.ChildStartedAt)
}

func sameStartTime(a, b time.Time) bool {
	d := a.Sub(b)
	return d < time.Second && d > -time.Second
}

// conversationOnDisk reports whether claude recorded the conversation under
// its config dir (CLAUDE_CONFIG_DIR, else ~/.claude).
func (s *Session) conversationOnDisk(c *runner.ClaudeRun) bool {
	base := c.ConfigDir
	if base == "" {
		base = s.cfg.RunnerEnv["CLAUDE_CONFIG_DIR"]
	}
	if base == "" {
		base = filepath.Join(s.cfg.RunnerEnv["HOME"], ".claude")
	}
	matches, err := s.files.Glob(filepath.Join(base, "projects", "*", c.Conversation+".jsonl"))
	return err == nil && len(matches) > 0
}

// recover is the marker half of the boot step: a marker with the conversation
// on disk is an interrupted turn, which is never resent; a marker with no
// conversation means claude never recorded the turn, so the first turn starts
// again with --session-id and the prompt.
func (l *loop) recover() error {
	dir := l.s.cfg.Files.Dir
	marker, err := ReadInFlight(dir)
	if err != nil {
		return err
	}
	if marker == nil {
		return nil
	}
	if l.started {
		l.interrupted = &session.Interrupted{Step: marker.Step, Since: marker.Since, Reason: session.InterruptedDaemonRestart}
		l.writeEvent(InterruptedEvent(marker.Step, marker.Since, session.InterruptedDaemonRestart, l.s.clock()))
	}
	return ClearInFlight(dir)
}

// checkPolicy resolves the run's policy and the rules ws writes for it; an
// error is ErrPolicyInvalid and nothing may start.
func (s *Session) checkPolicy(run *runner.Run) (policyFlag, Permissions, error) {
	policy, err := policyFlags(run.Claude.Policy)
	if err != nil {
		return policyFlag{}, Permissions{}, err
	}
	cfg := s.cfg
	perms, err := RunPermissions(run.Claude.Allow, run.Claude.Deny, cfg.Dir, cfg.ConfigDir, cfg.Files.Dir, cfg.RunnerEnv["WS_CLAUDE_TOKEN_FILE"])
	return policy, perms, err
}

// setupFailure records a policy ws refuses as the run's failed exit, so that
// nothing starts and the reason is in status.json; any other error is
// returned as it is.
func (s *Session) setupFailure(run *runner.Run, prev *runner.Status, err error) error {
	if errors.Is(err, ErrPolicyInvalid) {
		return s.failEarly(run, prev, err)
	}
	return err
}

// prepare opens the stream log, writes settings.json and builds claude's
// spec. On an error it closes what it opened. A policy ws cannot show to be
// what it meant is ErrPolicyInvalid and nothing is written or started.
func (l *loop) prepare(policy policyFlag, perms *Permissions) error {
	cfg := l.s.cfg
	var err error
	l.stream, err = openStreamLog(filepath.Join(cfg.Files.Dir, streamFile), maxStreamFile)
	if err != nil {
		_ = l.transcript.Close()
		return err
	}
	l.policy = policy
	l.scope = newPathScope(cfg.Dir, cfg.ConfigDir, cfg.Files.Dir, cfg.RunnerEnv["WS_CLAUDE_TOKEN_FILE"])
	settingsPath := filepath.Join(cfg.Files.Dir, settingsFile)
	settings := Settings{Permissions: *perms, EnabledPlugins: DisabledBuiltinPlugins(), Hooks: cfg.Hooks}
	if err = writeAndVerify(settingsPath, &settings, WriteSettings); err != nil {
		_ = l.stream.close()
		_ = l.transcript.Close()
		return err
	}
	l.spec = claude.HeadlessSpec{
		Dir:            cfg.Dir,
		Conversation:   l.claudeRun.Conversation,
		Model:          l.claudeRun.Model,
		Tools:          l.claudeRun.Tools,
		SettingsFile:   settingsPath,
		Instructions:   l.claudeRun.Instructions,
		PermissionMode: policy.mode,
		PromptsNone:    policy.promptsNone,
		PromptTool:     policy.promptTool,
		Env:            ChildEnv(cfg.RunnerEnv, l.token, l.claudeRun.ConfigDir, cfg.Files.ID),
	}
	return nil
}

// failEarly records a setup failure that retrying cannot fix as the run's
// exit and returns nil, so the session is not live and nothing resumes it.
func (s *Session) failEarly(run *runner.Run, prev *runner.Status, cause error) error {
	st := s.initialStatus(run, prev, Resolved{})
	msg := cause.Error()
	exit := exitFailed
	st.Exit = &exit
	st.ExitMessage = &msg
	st.State = string(session.StateFailed)
	st.Detail = msg
	if err := s.cfg.Files.WriteStatus(&st); err != nil {
		return fmt.Errorf("recording the failure %q: %w", msg, err)
	}
	s.log.Error("the session cannot start", "error", msg)
	return nil
}

func (s *Session) initialStatus(run *runner.Run, prev *runner.Status, token Resolved) runner.Status {
	started := s.cfg.OwnerStartedAt
	if started.IsZero() {
		started = s.clock()
	}
	st := runner.Status{
		Session:          run.Session,
		PID:              s.cfg.OwnerPID,
		ProcessStartedAt: started.Truncate(time.Second),
		State:            string(session.StateIdle),
		Restarts:         prev.Restarts,
		Provider:         "claude",
		TokenSource:      string(token.Source),
		Turns:            prev.Turns,
		Usage:            prev.Usage,
		CostUSD:          prev.CostUSD,
		ClaudeVersion:    prev.ClaudeVersion,
		Interrupted:      prev.Interrupted,
		UpdatedAt:        s.clock().UTC(),
	}
	if run.Claude != nil {
		st.PermissionPolicy = run.Claude.Policy
		if p, err := policyFlags(run.Claude.Policy); err == nil {
			st.PermissionPolicy = p.name
		}
		st.Conversation = run.Claude.Conversation
		st.Model = run.Claude.Model
	}
	return st
}

// close releases the files.
func (l *loop) close() {
	// A claude still running here (a start that failed after the spawn) would
	// keep the wait goroutine, and so wg.Wait, for as long as it lives.
	if c := l.child; c != nil {
		l.signalGroup(c, syscall.SIGKILL)
		l.closeStdin()
	}
	close(l.done)
	l.wg.Wait()
	_ = l.stream.close()
	_ = l.transcript.Close()
}

// run is the loop of design §5.2 steps 5 to 8.
func (l *loop) run() {
	defer l.close()
	ticker := time.NewTicker(l.s.cfg.Poll)
	defer ticker.Stop()
	l.deliverQuiet()
	for {
		select {
		case c := <-l.s.cmds:
			wait, err := c.run(l)
			if wait && err == nil {
				l.waiters = append(l.waiters, c.reply)
			} else {
				c.reply <- err
			}
		case ev := <-l.events:
			if l.onEvent(&ev) {
				l.release()
				return
			}
		case <-l.s.wake:
			if !l.stopping {
				l.deliverQuiet()
				l.notifyQuiet()
			}
		case <-ticker.C:
			l.tick()
		}
		if l.stopping && l.child == nil {
			l.finishStop()
			l.release()
			return
		}
	}
}

// release answers the stop and shutdown calls waiting for the end.
func (l *loop) release() {
	for _, w := range l.waiters {
		w <- nil
	}
	l.waiters = nil
}

// firstTurn starts claude with --session-id and writes the run's prompt.
func (l *loop) firstTurn(ctx context.Context) error {
	l.wantPrompt = false
	if err := l.start(ctx, false); err != nil {
		return fmt.Errorf("starting claude: %w", err)
	}
	l.writeFresh(turn{text: l.prompt})
	return nil
}

// writeFresh writes a turn to a claude that has just started. If that fails
// the claude is already gone; its exit is handled like any other, so the
// error is only logged.
func (l *loop) writeFresh(t turn) {
	if err := l.writeUser(t); err != nil {
		l.s.log.Warn("writing to a new claude failed", "error", err.Error())
	}
}

// start starts claude (design §5.2 step 3).
func (l *loop) start(ctx context.Context, resume bool) error {
	l.gen++
	spec := l.spec
	spec.Resume = resume
	p, err := l.s.starter.StartHeadless(ctx, &spec)
	if err != nil {
		return err
	}
	c := &child{gen: l.gen, proc: p}
	l.child = c
	l.status.ChildPID = p.PID()
	started, err := l.s.procs.StartTime(p.PID())
	if err != nil {
		started = l.s.clock()
	}
	l.status.ChildStartedAt = started.Truncate(time.Second)
	var readers sync.WaitGroup
	var stderrTail string
	readers.Go(func() { l.readStdout(c.gen, p.Stdout()) })
	readers.Go(func() { stderrTail = l.readStderr(p.Stderr()) })
	l.wg.Go(func() {
		readers.Wait()
		code, waitErr := p.Wait()
		l.emit(childEvent{gen: c.gen, exit: &childExit{code: code, err: waitErr, stderr: stderrTail}})
	})
	l.idleSince = l.s.clock()
	return l.writeStatus(true)
}

// emit delivers ev to the loop unless the loop is gone.
func (l *loop) emit(ev childEvent) {
	select {
	case l.events <- ev:
	case <-l.done:
	}
}

// readStdout sends each stdout line, up to maxStreamLine bytes, to the loop.
func (l *loop) readStdout(gen int, r io.Reader) {
	br := bufio.NewReaderSize(r, 64<<10)
	var line []byte
	overflow := false
	for {
		frag, isPrefix, err := br.ReadLine()
		if err != nil {
			if len(line) > 0 && !overflow {
				l.emit(childEvent{gen: gen, line: line})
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
			l.emit(childEvent{gen: gen, overflow: true})
		} else if len(line) > 0 {
			l.emit(childEvent{gen: gen, line: line})
		}
		line, overflow = nil, false
	}
}

// readStderr keeps the last lines of stderr, redacted, for exit_message.
func (l *loop) readStderr(r io.Reader) string {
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
	return clip(l.redact(strings.Join(lines, "\n")), textLimit)
}

// onEvent handles one reader event. It reports true when the loop is over.
func (l *loop) onEvent(ev *childEvent) bool {
	if l.child == nil || ev.gen != l.child.gen {
		return false
	}
	switch {
	case ev.exit != nil:
		return l.childExited(ev.exit)
	case ev.overflow:
		l.s.log.Warn("a stream line was too long and was skipped", "event", "stream_overflow")
		return false
	}
	l.onLine(ev.line)
	return false
}

// onLine is step 5's read: log the raw line, parse it, write the events and
// move the status. A result ends the turn, so the marker goes.
func (l *loop) onLine(line []byte) {
	if err := l.stream.write(l.redact(string(line))); err != nil {
		l.s.log.Warn("writing stream.jsonl failed", "error", err.Error())
	}
	ev, err := claude.ParseStreamEvent(line)
	if err != nil {
		l.s.log.Warn("skipping an unparsable stream line", "error", err.Error())
		return
	}
	changed := l.tracker.Observe(ev)
	now := l.s.clock()
	for _, out := range l.mapper.Events(ev, l.tracker.Status().Turns, now, l.redact) {
		if out.Kind == kindStart {
			l.markStart(&out)
		}
		l.writeEvent(out)
	}
	l.noteEcho(&ev)
	if ev.Init != nil {
		l.child.sawInit = true
		l.initFails = 0
		l.checkInitMode(ev.Init)
		l.status.ClaudeVersion = ev.Init.Version
	}
	if ev.Control != nil && ev.Control.Subtype == "can_use_tool" {
		l.onControl(ev.Control)
	}
	if ev.Result != nil {
		l.idleSince = now
		l.lastText = ""
		l.lastID = ""
		if err = ClearInFlight(l.s.cfg.Files.Dir); err != nil {
			l.s.log.Warn("removing the in-flight marker failed", "error", err.Error())
		}
		if !l.cancelDue {
			l.holdUntil = time.Time{}
		}
		l.interruptSent = false
		l.deliverQuiet()
	}
	if changed || ev.Init != nil || ev.Result != nil || ev.Control != nil {
		l.persist(ev.Init != nil)
	}
}

// checkInitMode stops a strict child whose claude reports another permission
// mode than dontAsk: the settings or the flag were dropped, and the child
// would run under a looser mode than the policy says. The run fails.
func (l *loop) checkInitMode(in *claude.StreamInit) {
	if l.policy.name != PolicyStrict || in.PermissionMode == l.policy.mode || l.stopping {
		return
	}
	l.violation = fmt.Sprintf("%s: claude runs in permission mode %q, not %q: stopping the child", ErrPolicyInvalid, in.PermissionMode, l.policy.mode)
	l.s.log.Error("the permission mode is not the policy's", "got", in.PermissionMode, "want", l.policy.mode)
	l.beginStop(false)
}

// markStart notes the conversation exists once claude has begun its first
// turn, and says in the start event whether it was a resume.
func (l *loop) markStart(out *agent.Event) {
	if p, ok := out.Payload.(map[string]any); ok {
		p["resume"] = l.started
	}
	l.started = true
}

// persist writes status.json, logging a failure.
func (l *loop) persist(force bool) {
	if err := l.writeStatus(force); err != nil {
		l.s.log.Warn("writing status.json failed", "error", err.Error())
	}
}

// writeStatus fills status.json from the tracker and writes it. A write of
// an unchanged status is skipped unless force.
func (l *loop) writeStatus(force bool) error {
	t := l.tracker.Status()
	st := l.status
	st.State = string(t.State)
	st.Detail = t.Detail
	st.Turns = t.Turns
	st.Step = t.Turns
	st.Pending = t.Pending
	st.ProfileTokens = t.ProfileTokens
	st.ResetsAt = t.ResetsAt
	st.ConversationStarted = l.started
	st.Interrupted = l.interrupted
	st.CostUSD = t.Usage.CostUSD
	st.Usage = agent.Usage{
		Requests:         t.Turns,
		PromptTokens:     t.Usage.InputTokens + t.Usage.CacheCreationTokens + t.Usage.CacheReadTokens,
		CompletionTokens: t.Usage.OutputTokens,
	}
	st.UpdatedAt = t.UpdatedAt.UTC()
	if !force && sameStatus(&st, &l.lastWritten) {
		return nil
	}
	l.status = st
	if err := l.s.cfg.Files.WriteStatus(&st); err != nil {
		return fmt.Errorf("writing status: %w", err)
	}
	l.lastWritten = st
	return nil
}

func sameStatus(a, b *runner.Status) bool {
	ap, bp := a.Pending, b.Pending
	if (ap == nil) != (bp == nil) || (ap != nil && ap.RequestID != bp.RequestID) {
		return false
	}
	return a.State == b.State && a.Detail == b.Detail && a.Turns == b.Turns &&
		a.ProfileTokens == b.ProfileTokens && a.ConversationStarted == b.ConversationStarted &&
		a.Exit == b.Exit && a.ChildPID == b.ChildPID && (a.Interrupted == nil) == (b.Interrupted == nil)
}

func (l *loop) writeEvent(ev agent.Event) { //nolint:gocritic // hugeParam: Event is passed by value, as design section 3.4 states.
	if err := l.transcript.write(ev); err != nil {
		l.s.log.Warn("writing the transcript failed", "error", err.Error())
	}
}

// tick is the housekeeping: a start waiting out its backoff, queued turns,
// approval timeouts, idle exit and the stop escalation.
func (l *loop) tick() {
	now := l.s.clock()
	if l.stopping {
		l.escalate(now)
		return
	}
	if l.retry != nil && !now.Before(l.retry.at) {
		r := l.retry
		l.retry = nil
		l.restartAfterFailure(turn{text: r.text, id: r.id})
	}
	l.drain()
	if now.Sub(l.lastDeliver) >= deliverEvery {
		l.deliverQuiet()
		l.notifyQuiet()
	}
	l.checkApprovalTimeout(now)
	l.checkIdle(now)
}

// restartAfterFailure starts claude again after one died before system/init
// and writes the held turn once more: no tool can have run before init.
func (l *loop) restartAfterFailure(t turn) {
	if err := l.start(l.ctx, l.started); err != nil {
		l.s.log.Warn("restarting claude failed", "error", err.Error())
		l.fail("starting claude: "+err.Error(), "")
		return
	}
	if err := l.writeUser(t); err != nil {
		l.s.log.Warn("writing the held turn failed", "error", err.Error())
	}
}

// drain writes the turns that waited for a closing claude to exit.
func (l *loop) drain() {
	if len(l.queue) == 0 || (l.child != nil && l.child.stdinClosed) || l.retry != nil {
		return
	}
	queue := l.queue
	l.queue = nil
	for _, t := range queue {
		if err := l.send1(l.ctx, t); err != nil {
			l.s.log.Warn("writing a queued turn failed", "error", err.Error())
		}
	}
}

// send handles Send: it stores the text as a person's instruction, then a
// closing claude queues the turn, else it is written.
func (l *loop) send(ctx context.Context, text string) (session.Sent, error) {
	if l.stopping {
		return session.Sent{}, session.ErrNotRunning
	}
	t := turn{text: text}
	if l.s.cfg.Mail != nil {
		m, err := l.s.cfg.Mail.Append(ctx, l.s.cfg.Root, mail.Message{
			Kind: mail.KindInstruction,
			From: mail.Party{Kind: mail.PartyPerson},
			To:   mail.Party{Kind: mail.PartyAgent, Workspace: l.s.cfg.Files.ID},
			Body: text,
		})
		if err != nil {
			return session.Sent{}, fmt.Errorf("storing the message: %w", err)
		}
		t.id = m.ID
	}
	if l.child != nil && l.child.stdinClosed || l.retry != nil {
		l.queue = append(l.queue, t)
		return session.Sent{ID: t.id, State: string(mail.StateQueued)}, nil
	}
	if err := l.send1(ctx, t); err != nil {
		return session.Sent{}, err
	}
	return session.Sent{ID: t.id, State: string(mail.StateWritten)}, nil
}

func (l *loop) send1(ctx context.Context, t turn) error {
	if l.child == nil {
		resume := l.started
		if err := l.start(ctx, resume); err != nil {
			return fmt.Errorf("restarting claude: %w", err)
		}
		l.status.Restarts++
		l.writeEvent(RestartEvent(l.status.Restarts, "message", l.tracker.Status().Turns, l.s.clock()))
		l.writeFresh(t)
		return nil
	}
	return l.writeUser(t)
}

// writeUser writes the in-flight marker, then one user turn to claude's stdin.
// The line carries a uuid, so claude's replay echo names the message: from the
// mailbox id when the turn has one, else a fresh one. A mailbox message gets
// its "written" receipt here; "delivered" waits for the echo (design §6.2).
func (l *loop) writeUser(t turn) error {
	if l.child == nil || l.child.stdinClosed {
		return errors.New("claude's stdin is closed")
	}
	uuid := newUUID()
	if t.id != "" {
		uuid = mail.UUIDFor(t.id)
	}
	line, err := json.Marshal(map[string]any{
		"type":    "user",
		"uuid":    uuid,
		"message": map[string]any{"role": "user", "content": t.text},
	})
	if err != nil {
		return fmt.Errorf("encoding a user turn: %w", err)
	}
	step := l.tracker.Status().Turns + 1
	marker := InFlight{Step: step, Since: l.s.clock().UTC(), Message: l.markerMessage(t.id)}
	if err = WriteInFlight(l.s.cfg.Files.Dir, marker); err != nil {
		return err
	}
	l.lastText = t.text
	l.lastID = t.id
	if err = l.writeLine(line); err != nil {
		return err
	}
	l.pending[uuid] = t.id
	l.receipt(t.id, mail.StateWritten, "")
	l.interrupted = nil
	if t.about != "" {
		l.writeEvent(NoticeEvent(t.about, t.ids, t.text, l.tracker.Status().Turns, l.s.clock(), l.redact))
	} else {
		l.writeEvent(UserEvent(t.text, l.tracker.Status().Turns, l.s.clock(), l.redact))
	}
	l.tracker.Wrote()
	l.persist(true)
	return nil
}

// receipt records state for mailbox message id; a failure is logged, since
// the line is already written.
func (l *loop) receipt(id string, state mail.State, detail string) {
	if id == "" || l.s.cfg.Mail == nil {
		return
	}
	r := mail.Receipt{ID: id, State: state, At: l.s.clock().UTC(), By: "claude-headless", Detail: detail}
	if err := l.s.cfg.Mail.Receipt(l.ctx, l.s.cfg.Root, r); err != nil {
		l.s.log.Warn("recording a receipt failed", "message", id, "state", string(state), "error", err.Error())
	}
}

// noteEcho passes the replay echo of a user line to onEcho; other lines are not echoes.
func (l *loop) noteEcho(ev *claude.StreamEvent) {
	if ev.Type == "user" && ev.Message != nil && ev.Message.Replay {
		l.onEcho(ev.Message.UUID)
	}
}

// onEcho handles claude's replay echo of a user line: the model took it. A
// known uuid records "delivered" and a message_in event, once; an echo that was
// seen before is ignored, and one with a uuid ws never wrote is ignored with a
// warning.
func (l *loop) onEcho(uuid string) {
	id, ok := l.pending[uuid]
	if !ok {
		if _, seen := l.echoed[uuid]; !seen {
			l.s.log.Warn("an echo with an unknown uuid was ignored", "uuid", uuid)
		}
		return
	}
	delete(l.pending, uuid)
	if len(l.echoed) >= maxEchoed {
		clear(l.echoed)
	}
	l.echoed[uuid] = struct{}{}
	if id == "" || l.s.cfg.Mail == nil {
		return
	}
	l.markTurnStart(id)
	got, err := l.s.cfg.Mail.Query(l.ctx, l.s.cfg.Root, mail.Query{ID: id})
	if err != nil || len(got) != 1 {
		l.s.log.Warn("reading a delivered message failed", "message", id, "error", fmt.Sprint(err))
		return
	}
	l.receipt(id, mail.StateDelivered, "")
	l.writeEvent(MessageInEvent(&got[0], l.tracker.Status().Turns, l.s.clock(), l.redact))
}

// markerMessage is the Message of the marker a write of message id puts down:
// the message when it starts the turn, the running turn's own message when it
// is absorbed into one that is in flight.
func (l *loop) markerMessage(id string) string {
	cur, err := ReadInFlight(l.s.cfg.Files.Dir)
	if err == nil && cur != nil {
		return cur.Message
	}
	return id
}

// markTurnStart writes the marker for a turn that the echo of message id
// started by itself (C2): the result of the answer before it cleared the
// marker, and claude begins the next turn with no write from ws. A turn that
// has a marker already keeps it.
func (l *loop) markTurnStart(id string) {
	dir := l.s.cfg.Files.Dir
	cur, err := ReadInFlight(dir)
	if err != nil || cur != nil {
		return
	}
	m := InFlight{Step: l.tracker.Status().Turns + 1, Since: l.s.clock().UTC(), Message: id}
	if err = WriteInFlight(dir, m); err != nil {
		l.s.log.Warn("writing the in-flight marker failed", "error", err.Error())
	}
}

// reconcile is the mailbox half of the boot step (design §6.2, §4.8): a message
// written to the dead claude with no delivered receipt is delivered when the
// raw stream holds its echo, and queued again otherwise. The queue is written
// once the conversation is resumed, in seq order, with the message's own uuid.
func (l *loop) reconcile() {
	if l.s.cfg.Mail == nil {
		return
	}
	got, err := l.s.cfg.Mail.Query(l.ctx, l.s.cfg.Root, mail.Query{To: l.s.cfg.Files.ID, States: []mail.State{mail.StateWritten}})
	if err != nil {
		l.s.log.Warn("reading the written messages failed", "error", err.Error())
		return
	}
	if len(got) == 0 {
		return
	}
	want := make(map[string]struct{}, len(got))
	for i := range got {
		want[mail.UUIDFor(got[i].ID)] = struct{}{}
	}
	seen := l.echoesInStream(want)
	for i := range got {
		e := &got[i]
		uuid := mail.UUIDFor(e.ID)
		if _, ok := seen[uuid]; ok {
			l.echoed[uuid] = struct{}{}
			l.receipt(e.ID, mail.StateDelivered, "")
			l.writeEvent(MessageInEvent(e, l.tracker.Status().Turns, l.s.clock(), l.redact))
			continue
		}
		l.receipt(e.ID, mail.StateQueued, "resent after a restart")
		if text, ok := l.textOf(e); ok {
			l.queue = append(l.queue, turn{text: text, id: e.ID})
		}
	}
}

// echoesInStream returns the uuids among want that stream.jsonl (and its
// rotated half) holds a replay echo for.
func (l *loop) echoesInStream(want map[string]struct{}) map[string]struct{} {
	seen := map[string]struct{}{}
	dir := l.s.cfg.Files.Dir
	for _, name := range []string{streamRotated, streamFile} {
		f, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 64<<10), maxStreamLine)
		for sc.Scan() {
			line := sc.Bytes()
			if !bytes.Contains(line, []byte("isReplay")) {
				continue
			}
			ev, perr := claude.ParseStreamEvent(line)
			if perr != nil || ev.Message == nil || !ev.Message.Replay {
				continue
			}
			if _, ok := want[ev.Message.UUID]; ok {
				seen[ev.Message.UUID] = struct{}{}
			}
		}
		if err := sc.Err(); err != nil {
			l.s.log.Warn("scanning the stream for echoes stopped early", "file", name, "error", err.Error())
		}
		_ = f.Close()
	}
	return seen
}

func (l *loop) writeLine(line []byte) error {
	if l.child == nil || l.child.stdinClosed {
		return errors.New("claude's stdin is closed")
	}
	if _, err := l.child.proc.Stdin().Write(append(line, '\n')); err != nil {
		return fmt.Errorf("writing to claude: %w", err)
	}
	return nil
}

// onControl applies the policy (design 5.5) to a can_use_tool request.
func (l *loop) onControl(c *claude.StreamControl) {
	if allow, ok := decide(c, l.claudeRun.Allow, l.claudeRun.Deny, l.scope); ok {
		message := ""
		if !allow {
			message = "denied by ws policy"
		}
		l.respond(c.RequestID, c.Input, allow, message, approvedByPolicy)
		return
	}
	timeout := l.claudeRun.ApprovalTimeout
	if timeout <= 0 {
		timeout = defaultApprovalTimeout
	}
	l.ask = &pendingAsk{requestID: c.RequestID, input: c.Input, deadline: l.s.clock().Add(timeout)}
	if parent := l.parentID(); parent != "" {
		if _, err := l.askParent(c, parent); err != nil {
			l.s.log.Warn("asking the parent failed; the person decides", "request_id", c.RequestID, "error", err.Error())
		} else {
			l.ask.toParent = true
		}
	}
}

// approve applies a person's decision to the pending request.
func (l *loop) approve(d *session.Decision) error {
	if l.ask == nil || l.ask.requestID != d.RequestID {
		return session.ErrNoApproval
	}
	by, err := l.decider(d)
	if err != nil {
		return err
	}
	if d.Allow && l.inputClipped(l.ask.input) {
		return session.ErrInputNotShown
	}
	message := d.Message
	if !d.Allow && message == "" {
		message = "denied by a person"
		if by != approvedByPerson {
			message = "denied by the parent"
		}
	}
	l.respond(d.RequestID, l.ask.input, d.Allow, message, by)
	return nil
}

// checkApprovalTimeout denies a request nobody answered in time.
func (l *loop) checkApprovalTimeout(now time.Time) {
	if l.ask != nil && !now.Before(l.ask.deadline) {
		l.respond(l.ask.requestID, l.ask.input, false, "no one answered in time", approvedByTimeout)
	}
}

// respond writes the control_response for requestID and records it.
func (l *loop) respond(requestID string, input jsontext.Value, allow bool, message, by string) {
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
		err = l.writeLine(line)
	}
	if err != nil {
		l.s.log.Warn("answering an approval failed", "request_id", requestID, "error", err.Error())
		return
	}
	l.ask = nil
	l.writeEvent(ApprovalEvent(requestID, allow, by, l.tracker.Status().Turns, l.s.clock()))
	l.tracker.Answered(requestID)
	l.persist(false)
}

// checkIdle closes claude's stdin once the session has been idle for idle_exit.
func (l *loop) checkIdle(now time.Time) {
	c := l.child
	if c == nil || c.stdinClosed || l.claudeRun.IdleExit <= 0 || len(l.queue) > 0 || l.ask != nil {
		return
	}
	if l.tracker.Status().State != session.StateIdle || now.Sub(l.idleSince) < l.claudeRun.IdleExit {
		return
	}
	c.idleExit = true
	l.closeStdin()
}

func (l *loop) closeStdin() {
	c := l.child
	if c == nil || c.stdinClosed {
		return
	}
	c.stdinClosed = true
	if err := c.proc.Stdin().Close(); err != nil {
		l.s.log.Warn("closing claude's stdin failed", "error", err.Error())
	}
}

// beginStop starts step 6 (the person's stop: interrupt the turn, close stdin) or step 7 (the daemon's shutdown: SIGTERM the group now).
func (l *loop) beginStop(shutdown bool) {
	l.stopping = true
	l.shutdown = shutdown
	l.retry = nil
	if l.ask != nil {
		l.respond(l.ask.requestID, l.ask.input, false, "the session is stopping", approvedByPolicy)
	}
	c := l.child
	if c == nil {
		return
	}
	now := l.s.clock()
	if shutdown {
		c.termAt = now
		c.killAt = now.Add(l.s.cfg.ShutdownWait)
		l.escalate(now)
		return
	}
	c.termAt = now.Add(l.s.cfg.Grace)
	c.killAt = c.termAt.Add(l.s.cfg.KillWait)
	l.interrupt()
	l.closeStdin()
}

// interrupt asks claude to abort the turn in flight, so a stop does not wait
// for it (a running tool dies at once). Claude answers with an
// error_during_execution result, which the session reads as an ended turn
// (idle), and the stop then records exit = "stopped". A failed write is only
// logged: the grace and the signals still end the process.
func (l *loop) interrupt() {
	c := l.child
	if c == nil || c.stdinClosed {
		return
	}
	l.stopSeq++
	if err := l.writeLine(claude.InterruptRequest(fmt.Sprintf("ws-stop-%d", l.stopSeq))); err != nil {
		l.s.log.Warn("interrupting claude failed", "error", err.Error())
	}
}

// escalate is SIGTERM after the grace and SIGKILL after that, both to the
// group, never to claude alone.
func (l *loop) escalate(now time.Time) {
	c := l.child
	if c == nil {
		return
	}
	if !c.termSent && !now.Before(c.termAt) {
		c.termSent = true
		l.signalGroup(c, syscall.SIGTERM)
	}
	if c.termSent && !now.Before(c.killAt) {
		l.signalGroup(c, syscall.SIGKILL)
	}
}

func (l *loop) signalGroup(c *child, sig syscall.Signal) {
	if err := c.proc.Signal(sig); err != nil {
		l.s.log.Warn("signalling claude's group failed", "signal", sig.String(), "error", err.Error())
	}
}

// childExited is step 8 and the end of steps 6 and 7. It reports true when
// the loop is over.
func (l *loop) childExited(x *childExit) bool {
	c := l.child
	l.child = nil
	l.ask = nil
	l.interruptSent = false // the result that would clear it will not come
	l.status.ChildPID = 0
	l.status.ChildStartedAt = time.Time{}
	if x.err != nil {
		l.s.log.Warn("waiting for claude failed", "error", x.err.Error())
	}
	switch {
	case l.stopping:
		l.lastExit = x
	case c.idleExit && x.code == 0:
		l.writeEvent(ExitEvent("idle_exit", x.code, "", l.tracker.Status().Turns, l.s.clock(), l.redact))
		l.persist(true)
	case strings.Contains(x.stderr, conversationMissing):
		l.conversationMissing(x)
		return true
	case !c.sawInit:
		return l.diedBeforeInit(x)
	default:
		l.diedMidSession(x)
	}
	return false
}

// diedBeforeInit retries a claude that exited before system/init after a
// backoff, and fails the session on the third in a row (design §5.2 step 8).
func (l *loop) diedBeforeInit(x *childExit) bool {
	l.initFails++
	msg := fmt.Sprintf("claude exited with code %d before it started: %s", x.code, x.stderr)
	if l.initFails >= maxInitFailures {
		l.fail(msg, x.stderr)
		return true
	}
	wait := l.s.cfg.Backoff[min(l.initFails-1, len(l.s.cfg.Backoff)-1)]
	l.retry = &retryStart{at: l.s.clock().Add(wait), text: l.lastText, id: l.lastID}
	l.status.ExitMessage = &msg
	l.persist(true)
	return false
}

// diedMidSession handles a claude that exited by itself after it started: a
// marker means the turn is interrupted; the session waits idle for a message.
func (l *loop) diedMidSession(x *childExit) {
	msg := clip(l.redact(fmt.Sprintf("claude exited with code %d: %s", x.code, x.stderr)), textLimit)
	l.status.ExitMessage = &msg
	dir := l.s.cfg.Files.Dir
	marker, err := ReadInFlight(dir)
	if err != nil {
		l.s.log.Warn("reading the in-flight marker failed", "error", err.Error())
	}
	if marker != nil {
		l.interrupted = &session.Interrupted{Step: marker.Step, Since: marker.Since, Reason: session.InterruptedClaudeExited}
		l.writeEvent(InterruptedEvent(marker.Step, marker.Since, session.InterruptedClaudeExited, l.s.clock()))
		if err = ClearInFlight(dir); err != nil {
			l.s.log.Warn("removing the in-flight marker failed", "error", err.Error())
		}
	}
	l.tracker.Halted()
	l.persist(true)
}

// finishStop records the end of a stop: exit stopped and the marker gone; a
// shutdown records nothing but the dead child, so the next daemon resumes.
func (l *loop) finishStop() {
	if l.shutdown {
		l.persist(true)
		return
	}
	if l.violation != "" {
		l.fail(l.violation, "")
		return
	}
	x := l.lastExit
	code := 0
	if x != nil {
		code = x.code
	}
	l.writeEvent(ExitEvent(exitStopped, code, "", l.tracker.Status().Turns, l.s.clock(), l.redact))
	if err := ClearInFlight(l.s.cfg.Files.Dir); err != nil {
		l.s.log.Warn("removing the in-flight marker failed", "error", err.Error())
	}
	l.interrupted = nil
	if err := l.recordExit(exitStopped, string(session.StateStopped), "", ""); err != nil {
		l.s.log.Error("recording the stop failed", "error", err.Error())
	}
}

// conversationMissing is the one exit 1 the session does not retry.
func (l *loop) conversationMissing(x *childExit) {
	where := l.claudeRun.ConfigDir
	if where == "" {
		where = "the default config dir"
	}
	detail := "conversation missing in " + where
	l.writeEvent(ExitEvent(exitFailed, x.code, detail, l.tracker.Status().Turns, l.s.clock(), l.redact))
	if err := l.recordExit(exitFailed, string(session.StateFailed), detail, x.stderr); err != nil {
		l.s.log.Error("recording the failure failed", "error", err.Error())
	}
}

// fail records exit = failed with msg.
func (l *loop) fail(msg, stderr string) {
	msg = clip(l.redact(msg), textLimit)
	l.writeEvent(ExitEvent(exitFailed, -1, msg, l.tracker.Status().Turns, l.s.clock(), l.redact))
	if err := l.recordExit(exitFailed, string(session.StateFailed), msg, stderr); err != nil {
		l.s.log.Error("recording the failure failed", "error", err.Error())
	}
}

// recordExit writes the final status: exit set, the process gone.
func (l *loop) recordExit(exit, state, detail, message string) error {
	if err := l.writeStatus(true); err != nil {
		return err
	}
	st := l.status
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
	st.ChildPID = 0
	st.UpdatedAt = l.s.clock().UTC()
	if err := l.s.cfg.Files.WriteStatus(&st); err != nil {
		return fmt.Errorf("writing the final status: %w", err)
	}
	l.status = st
	return nil
}

// policyFlag is the claude flags of one policy (design 5.5).
type policyFlag struct {
	name                    string
	mode                    string
	promptsNone, promptTool bool
}

// policyFlags maps a policy name to claude's flags. "" is the default,
// strict; a name it does not know is ErrPolicyInvalid, never a fallback to a
// looser mode.
func policyFlags(name string) (policyFlag, error) {
	switch name {
	case "", PolicyStrict:
		return policyFlag{name: PolicyStrict, mode: "dontAsk", promptsNone: true}, nil
	case PolicyAuto:
		return policyFlag{name: PolicyAuto, mode: "auto", promptsNone: true}, nil
	case PolicyAcceptEdits:
		return policyFlag{name: PolicyAcceptEdits, mode: "acceptEdits", promptsNone: true}, nil
	case PolicyBypass:
		return policyFlag{name: PolicyBypass, mode: "bypassPermissions"}, nil
	case PolicyAsk:
		return policyFlag{name: PolicyAsk, mode: "manual", promptTool: true}, nil
	}
	return policyFlag{}, policyInvalid("unknown policy %q: use strict, auto, accept-edits, bypass or ask", name)
}

// secretValues are the values the redactor hides: the token and the values
// of the names the daemon's env lists as secrets.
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
//
// A Bash command is judged per simple command (see splitBash): a deny rule
// that matches any of them, or the whole string, denies; an allow rule only
// allows when every simple command matches one and the command has no
// substitution, redirection or subshell, which no prefix rule can vouch for.
// A command that cannot be parsed with confidence is never auto-allowed.
//
// A file tool (Read, Edit, Write, Glob, Grep) is only auto-allowed when every
// path it names lies in the workspace and clear of ws's own dirs (scope).
func decide(c *claude.StreamControl, allow, deny []string, scope pathScope) (allowed, ok bool) {
	command := bashCommand(c)
	segments, safe := []string{command}, true
	if c.Tool == "Bash" {
		segments, safe = splitBash(command)
		if len(segments) == 0 {
			return false, false // nothing parseable: no rule can vouch for it
		}
	}
	// A deny rule is a glob over text, so it cannot cover every spelling of a
	// command (git -C . push --force, git push -f, env ws restart): it sees
	// the raw and the normalized text of each segment, nothing more.
	for _, rule := range deny {
		if ruleMatches(rule, c.Tool, command) {
			return false, true
		}
		for _, seg := range segments {
			if ruleMatches(rule, c.Tool, seg) || ruleMatches(rule, c.Tool, normalizeBash(seg)) {
				return false, true
			}
		}
	}
	if !safe {
		return false, false
	}
	if fileTool(c.Tool) {
		// A file tool is allowed by name only inside the workspace; a path in
		// ws's own dirs is denied outright, anything else is a person's call.
		switch scope.judge(c) {
		case pathProtected:
			return false, true
		case pathUnknown:
			return false, false
		case pathInside:
		}
	}
	for _, seg := range segments {
		if !slices.ContainsFunc(allow, func(rule string) bool { return ruleMatches(rule, c.Tool, seg) }) {
			return false, false
		}
	}
	return true, true
}

// normalizeBash is a segment as the shell sees its words: quotes removed,
// backslash escapes dropped, runs of blanks collapsed to one space.
func normalizeBash(seg string) string {
	var out strings.Builder
	rs := []rune(seg)
	space := false
	for i := 0; i < len(rs); i++ {
		switch r := rs[i]; {
		case r == '\\' && i+1 < len(rs):
			i++
			out.WriteRune(rs[i])
			space = false
		case r == '\'' || r == '"':
			i = copyQuoted(&out, rs, i)
			space = false
		case r == ' ' || r == '\t':
			if !space {
				out.WriteByte(' ')
			}
			space = true
		default:
			out.WriteRune(r)
			space = false
		}
	}
	return strings.TrimSpace(out.String())
}

// copyQuoted writes the text of the quoted string opening at rs[i], without
// its quotes, and returns the index of its closing quote.
func copyQuoted(out *strings.Builder, rs []rune, i int) int {
	quote := rs[i]
	for i++; i < len(rs) && rs[i] != quote; i++ {
		if quote == '"' && rs[i] == '\\' && i+1 < len(rs) {
			i++
		}
		out.WriteRune(rs[i])
	}
	return i
}

// isShellKeyword reports whether word starts a segment without being its
// command.
func isShellKeyword(word string) bool {
	switch word {
	case "if", "then", "else", "elif", "fi", "do", "done", "while", "until",
		"for", "case", "esac", "select", "time", "function", "coproc":
		return true
	}
	return false
}

// firstWord splits seg at its first blank.
func firstWord(seg string) (word, rest string) {
	if i := strings.IndexAny(seg, " \t"); i >= 0 {
		return seg[:i], seg[i+1:]
	}
	return seg, ""
}

// plainCommandWord reports whether the first word of seg is written out
// plainly: no quote, escape or expansion that could hide the command.
func plainCommandWord(seg string) bool {
	word, _ := firstWord(seg)
	return !strings.ContainsAny(word, "'\"\\$`")
}

// splitBash splits a shell command into its simple commands at ; & && || | and
// newlines outside quotes. safe is false when the command holds a construct a
// prefix rule cannot cover: $( ), backticks, <( ), >( ), redirections, subshell
// parentheses or braces, or an unclosed quote or trailing backslash. Segments
// are still returned then, for deny rules.
func splitBash(command string) (segments []string, safe bool) {
	sp := bashSplitter{rs: []rune(command), safe: true}
	for sp.i = 0; sp.i < len(sp.rs); sp.i++ {
		switch r := sp.rs[sp.i]; r {
		case '\\':
			sp.escape()
		case '$':
			if sp.i+1 < len(sp.rs) && (sp.rs[sp.i+1] == '\'' || sp.rs[sp.i+1] == '"') {
				sp.safe = false // $'..' and $".." quote by other rules
			}
			sp.cur.WriteRune(r)
		case '#':
			if sp.wordStart() {
				sp.comment()
				break
			}
			sp.cur.WriteRune(r)
		case '\'':
			sp.singleQuoted()
		case '"':
			sp.doubleQuoted()
		case '`', '(', ')':
			// Never allowable, but what is inside is a command a deny rule
			// must see.
			sp.safe = false
			sp.flush()
		case '<', '>', '{', '}':
			sp.safe = false
			sp.cur.WriteRune(r)
		case ';', '&', '|', '\n':
			sp.flush()
		default:
			sp.cur.WriteRune(r)
		}
	}
	sp.flush()
	return sp.segments, sp.safe
}

// bashSplitter is the state of splitBash: rs[i] is the rune being read.
type bashSplitter struct {
	rs       []rune
	i        int
	cur      strings.Builder
	segments []string
	safe     bool
}

// flush ends the segment being read.
func (sp *bashSplitter) flush() {
	seg := strings.TrimLeft(strings.TrimSpace(sp.cur.String()), "({! \t")
	sp.cur.Reset()
	for {
		word, rest := firstWord(seg)
		if !isShellKeyword(word) {
			break
		}
		// The command after a keyword is what a deny rule must see; the
		// keyword itself puts the command out of any allow rule's reach.
		sp.safe = false
		seg = strings.TrimLeft(rest, " \t")
	}
	if seg == "" {
		return
	}
	if !plainCommandWord(seg) {
		sp.safe = false
	}
	sp.segments = append(sp.segments, seg)
}

// wordStart reports whether the next rune begins a word: nothing, or a blank,
// precedes it in the segment.
func (sp *bashSplitter) wordStart() bool {
	s := sp.cur.String()
	return s == "" || s[len(s)-1] == ' ' || s[len(s)-1] == '\t'
}

// comment skips a # comment up to the newline that ends it. The comment is no
// command, but nothing a prefix rule covers either, so the command is never
// auto-allowed; the lines after it are still read for deny rules.
func (sp *bashSplitter) comment() {
	sp.safe = false
	for sp.i+1 < len(sp.rs) && sp.rs[sp.i+1] != '\n' {
		sp.i++
	}
}

// escape copies a backslash and the rune it escapes. A backslash and newline
// join two lines and are dropped.
func (sp *bashSplitter) escape() {
	if sp.i+1 < len(sp.rs) && sp.rs[sp.i+1] == '\n' {
		sp.i++
		return
	}
	sp.cur.WriteRune(sp.rs[sp.i])
	if sp.i+1 >= len(sp.rs) {
		sp.safe = false
		return
	}
	sp.i++
	sp.cur.WriteRune(sp.rs[sp.i])
}

// singleQuoted copies a '...' string, which holds no substitution.
func (sp *bashSplitter) singleQuoted() {
	j := slices.Index(sp.rs[sp.i+1:], '\'')
	if j < 0 {
		sp.safe = false
		sp.cur.WriteString(string(sp.rs[sp.i:]))
		sp.i = len(sp.rs)
		return
	}
	sp.cur.WriteString(string(sp.rs[sp.i : sp.i+j+2]))
	sp.i += j + 1
}

// doubleQuoted copies a "..." string; $( ) and backticks still substitute in it.
func (sp *bashSplitter) doubleQuoted() {
	sp.cur.WriteRune(sp.rs[sp.i])
	for sp.i++; sp.i < len(sp.rs); sp.i++ {
		c := sp.rs[sp.i]
		sp.cur.WriteRune(c)
		switch {
		case c == '\\' && sp.i+1 < len(sp.rs):
			sp.i++
			if sp.rs[sp.i] == '\n' {
				// A line continuation: drop it with the backslash written above.
				cut := sp.cur.String()
				sp.cur.Reset()
				sp.cur.WriteString(cut[:len(cut)-1])
				continue
			}
			sp.cur.WriteRune(sp.rs[sp.i])
		case c == '`' || (c == '$' && sp.i+1 < len(sp.rs) && sp.rs[sp.i+1] == '('):
			sp.safe = false
		case c == '"':
			return
		}
	}
	sp.safe = false // never closed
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

// newUUID returns a random version 4 uuid, for a line that has no mailbox
// message to name it.
func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:]) // crypto/rand's Read does not fail on supported platforms.
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
