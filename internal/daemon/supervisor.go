package daemon

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/bobcob7/workspaces/internal/config"
	"github.com/bobcob7/workspaces/internal/peerid"
	"github.com/bobcob7/workspaces/internal/runner"
	"github.com/bobcob7/workspaces/internal/session"
)

// Exit reasons the daemon records for a runner it ends (reference.md).
const (
	exitStopped = "stopped"
	exitCrashed = "crashed"
)

// Defaults for SupervisorConfig's zero values (ADR 0068).
const (
	defaultPoll      = 2 * time.Second
	defaultStartWait = 10 * time.Second
	defaultStopWait  = 10 * time.Second
	// stepInterval is how often a wait looks again.
	stepInterval = 50 * time.Millisecond
	// logTailBytes is how much of runner.log a runner_failed answer quotes.
	logTailBytes = 4 << 10
)

// defaultBackoffs are the waits before a dead runner's first, second and third
// resume.
func defaultBackoffs() []time.Duration {
	return []time.Duration{5 * time.Second, 30 * time.Second, 2 * time.Minute}
}

// SupervisorConfig is what a Supervisor needs from its daemon. Zero durations
// take the defaults; Backoff nil takes 5 s, 30 s and 2 min.
type SupervisorConfig struct {
	StateDir, ConfigDir, Exe string
	BaseEnv                  []string                      // os.Environ() at daemon start
	LoadConfig               func() (config.Config, error) // re-read at each start
	Poll                     time.Duration                 // 2 s
	Backoff                  []time.Duration               // 5 s, 30 s, 2 min
	ResumeOnStart            bool
	StartWait                time.Duration // 10 s: how long a start waits for status.json
	StopWait                 time.Duration // 10 s: how long a stop waits before SIGKILL
	Now                      func() time.Time
	Store                    RunnerRecords
}

// Supervisor starts, watches, resumes and stops the runner sessions under
// StateDir (ADR 0068).
type Supervisor struct {
	cfg     SupervisorConfig
	procs   processReader
	starter processStarter
	// headless holds the claude-headless sessions, which live in the daemon.
	headless headlessSessions
	log      *slog.Logger

	mu                sync.Mutex
	runners           map[string]*watchedRunner
	starting          map[string]*startCall
	lastConfigWarning string
	// afterInFlightWait, when set, runs each time a Stop wakes from waiting on
	// an in-flight start, before it looks again. Tests plant races with it.
	afterInFlightWait func()
	// onWait, when set, runs once a Start or Stop holds the in-flight start it
	// is about to wait on. Tests use it to know a waiter is really waiting.
	onWait func()
}

// startCall is a Start in flight for one workspace, which a second Start for
// it waits on instead of starting another runner.
type startCall struct {
	done chan struct{}
	pid  int
	err  error
}

// watchedRunner is one runner session the supervisor holds: its pid, its
// state at the last check, and when it was first seen dead.
type watchedRunner struct {
	workspace string
	session   string
	run       runner.Run
	pid       int
	state     string
	restarts  int
	adopted   bool
	stopping  bool // a Stop is acting on it, so poll leaves it alone
	deadSince time.Time
}

// NewSupervisor returns a supervisor of the runner sessions under cfg.StateDir.
// It starts nothing until Reconcile or Start. headless holds the
// claude-headless sessions (claudehost.Manager); nil refuses such runs.
//
//nolint:gocritic // hugeParam: the config is taken by value, as the daemon hands it over once.
func NewSupervisor(cfg SupervisorConfig, procs processReader, starter processStarter, headless headlessSessions, log *slog.Logger) *Supervisor {
	withDefaults(&cfg)
	return &Supervisor{
		cfg:      cfg,
		procs:    procs,
		starter:  starter,
		headless: headless,
		log:      log,
		runners:  map[string]*watchedRunner{},
		starting: map[string]*startCall{},
	}
}

func withDefaults(cfg *SupervisorConfig) {
	if cfg.Poll <= 0 {
		cfg.Poll = defaultPoll
	}
	if cfg.Backoff == nil {
		cfg.Backoff = defaultBackoffs()
	}
	if cfg.StartWait <= 0 {
		cfg.StartWait = defaultStartWait
	}
	if cfg.StopWait <= 0 {
		cfg.StopWait = defaultStopWait
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.LoadConfig == nil {
		cfg.LoadConfig = func() (config.Config, error) { return config.Config{}, nil }
	}
}

func (s *Supervisor) files(id string) runner.Files {
	return runner.FilesFor(s.cfg.StateDir, id)
}

// Reconcile runs before the daemon listens. It adopts the live runners under
// StateDir, resumes the stopped ones when ResumeOnStart is set, and leaves
// the finished ones alone.
func (s *Supervisor) Reconcile(ctx context.Context) error {
	entries, err := os.ReadDir(s.cfg.StateDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("listing runner sessions: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, entry := range entries {
		if entry.IsDir() {
			s.reconcileOne(ctx, entry.Name())
		}
	}
	return nil
}

func (s *Supervisor) reconcileOne(ctx context.Context, id string) {
	files := s.files(id)
	run, err := files.ReadRun()
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	if err != nil {
		s.log.WarnContext(ctx, "reading a runner session", "workspace", id, "error", err)
		return
	}
	state, pid, _ := files.State(s.cfg.Now(), run.CreatedAt, s.procs)
	switch state {
	case runner.StateWorking:
		s.track(id, &run, pid, runner.StateWorking).adopted = true
	case runner.StateStarting:
		s.track(id, &run, 0, runner.StateStarting)
	case runner.StateStopped:
		s.resumeAtStart(ctx, id, &run)
	}
}

// resumeAtStart resumes a stopped runner found at start, when the config says
// to. A resume that fails is retried by Watch after its backoff.
func (s *Supervisor) resumeAtStart(ctx context.Context, id string, run *runner.Run) {
	if !s.cfg.ResumeOnStart {
		return
	}
	if run.Kind == runner.KindClaudeHeadless {
		s.resumeHeadlessAtStart(ctx, id, run)
		return
	}
	w := s.track(id, run, 0, runner.StateStopped)
	if err := s.resume(ctx, w); err != nil {
		s.log.WarnContext(ctx, "resuming a runner at start", "session", w.session, "error", err)
		w.deadSince = s.cfg.Now()
	}
}

// resumeHeadlessAtStart reopens the session of a headless run found at start:
// it comes back idle, an interrupted turn recorded, and is no restart to count.
// One that can't be reopened is left as it is; a person's send or stop finds
// it stopped.
func (s *Supervisor) resumeHeadlessAtStart(ctx context.Context, id string, run *runner.Run) {
	if _, _, err := s.spawn(ctx, id, run.Kind, true); err != nil {
		s.log.WarnContext(ctx, "resuming a headless session at start", "workspace", id, "error", err)
		return
	}
	s.track(id, run, os.Getpid(), runner.StateWorking)
}

// Watch checks every runner each Poll until ctx ends.
func (s *Supervisor) Watch(ctx context.Context) {
	ticker := time.NewTicker(s.cfg.Poll)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.poll(ctx)
		}
	}
}

// poll checks every runner under the lock, then starts the resumes that came
// due without it, so a slow resume doesn't block Runners, Stop and the rest.
// A workspace with a start or resume in flight is left to that one.
func (s *Supervisor) poll(ctx context.Context) {
	s.mu.Lock()
	var jobs []resumeJob
	for id, w := range s.runners {
		if s.starting[id] != nil || w.stopping {
			continue
		}
		if w.run.Kind == runner.KindClaudeHeadless {
			// The session handles its own claude; only forget it once it ends.
			if s.headless == nil || !s.headless.Live(id) {
				delete(s.runners, id)
			}
			continue
		}
		gone, due := s.check(ctx, id, w)
		if gone {
			delete(s.runners, id)
			continue
		}
		if due {
			if job, ok := s.beginResume(ctx, w); ok {
				jobs = append(jobs, job)
			}
		}
	}
	s.mu.Unlock()
	for _, job := range jobs {
		s.finishResume(ctx, job)
	}
}

// check updates w from its files. It reports whether w is no longer watched,
// and whether it is dead and due to be resumed.
func (s *Supervisor) check(ctx context.Context, id string, w *watchedRunner) (gone, due bool) {
	now := s.cfg.Now()
	state, pid, st := s.files(id).State(now, w.run.CreatedAt, s.procs)
	w.state = state
	if st != nil {
		w.restarts = st.Restarts
	}
	switch state {
	case runner.StateWorking:
		w.pid = pid
		w.deadSince = time.Time{}
		return false, false
	case runner.StateIdle:
		return true, false
	case runner.StateStopped:
		return s.deadOrStopped(ctx, id, w, now)
	case runner.StateStarting:
		// A runner this supervisor resumed reads starting for the restart
		// window after its last write, even when it has died again; the
		// daemon is the one that resumes it, so it must see the death.
		if s.diedWithoutExit(ctx, st) {
			return s.deadOrStopped(ctx, id, w, now)
		}
	}
	return false, false
}

// deadOrStopped finalizes a dead runner whose stop was asked for, as a Stop
// that couldn't finish leaves it, and otherwise hands it to handleDeath.
func (s *Supervisor) deadOrStopped(ctx context.Context, id string, w *watchedRunner, now time.Time) (gone, due bool) {
	files := s.files(id)
	if !files.StopRequested() {
		return s.handleDeath(ctx, id, w, now)
	}
	if err := s.finish(files, &w.run, exitStopped, "stopped after the process had died"); err != nil {
		s.log.WarnContext(ctx, "finalizing a stopped runner", "session", w.session, "error", err)
		return false, false
	}
	return true, false
}

// diedWithoutExit reports whether status st names a process that is gone and
// recorded no exit. Only a process that doesn't exist counts as gone: any other
// error (a permission or /proc read failure) leaves it unknown, and a live
// runner must not be resumed a second time.
func (s *Supervisor) diedWithoutExit(ctx context.Context, st *runner.Status) bool {
	if st == nil || st.Exit != nil || st.PID == 0 {
		return false
	}
	_, err := s.procs.StartTime(st.PID)
	if err == nil {
		return false
	}
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ESRCH) {
		return true
	}
	s.log.DebugContext(ctx, "couldn't tell whether a runner is alive", "pid", st.PID, "error", err)
	return false
}

// handleDeath reports a dead runner as due to resume once its backoff has
// passed, and finalizes it as crashed, reporting it gone, once the backoff is
// spent.
func (s *Supervisor) handleDeath(ctx context.Context, id string, w *watchedRunner, now time.Time) (gone, due bool) {
	if w.deadSince.IsZero() {
		w.deadSince = now
		s.log.WarnContext(ctx, "runner stopped without an exit", "session", w.session, "restarts", w.restarts)
	}
	if w.restarts >= len(s.cfg.Backoff) {
		s.crash(id, w)
		return true, false
	}
	return false, now.Sub(w.deadSince) >= s.cfg.Backoff[w.restarts]
}

func (s *Supervisor) crash(id string, w *watchedRunner) {
	message := fmt.Sprintf("the runner died %d times; the daemon gave up", w.restarts+1)
	s.log.Error("runner crashed", "session", w.session)
	if err := s.finish(s.files(id), &w.run, exitCrashed, message); err != nil {
		s.log.Error("finalizing a crashed runner", "session", w.session, "error", err)
	}
}

// resumeJob is a resume begun under the lock and spawned without it.
type resumeJob struct {
	w        *watchedRunner
	call     *startCall
	restarts int
}

// countRestart counts a resume of w in status.json before the start and
// returns the restarts now counted.
func (s *Supervisor) countRestart(w *watchedRunner) (int, error) {
	files := s.files(w.workspace)
	st, err := readStatusOrNew(files, &w.run)
	if err != nil {
		return 0, err
	}
	st.Restarts++
	if err = files.WriteStatus(&st); err != nil {
		return 0, fmt.Errorf("counting the restart: %w", err)
	}
	return st.Restarts, nil
}

// beginResume, with s.mu held, counts the restart and marks w's workspace as
// starting, so a Start, Stop or poll meanwhile waits on or leaves this resume.
// A restart that can't be counted is logged and waits out another backoff.
func (s *Supervisor) beginResume(ctx context.Context, w *watchedRunner) (resumeJob, bool) {
	restarts, err := s.countRestart(w)
	if err != nil {
		s.log.WarnContext(ctx, "resuming a runner", "session", w.session, "error", err)
		w.deadSince = s.cfg.Now()
		return resumeJob{}, false
	}
	call := &startCall{done: make(chan struct{})}
	s.starting[w.workspace] = call
	return resumeJob{w: w, call: call, restarts: restarts}, true
}

// uncountRestart takes back the restart countRestart counted, when status.json
// still holds it, for a resume that never got to start the runner.
func (s *Supervisor) uncountRestart(w *watchedRunner, restarts int) error {
	files := s.files(w.workspace)
	st, err := files.ReadStatus()
	if err != nil || st.Restarts != restarts {
		return err
	}
	st.Restarts--
	return files.WriteStatus(&st)
}

// markResumed records that w's runner is working again at pid, with restarts
// counted.
func (w *watchedRunner) markResumed(pid, restarts int) {
	w.pid, w.restarts, w.deadSince, w.state = pid, restarts, time.Time{}, runner.StateWorking
}

// finishResume spawns the runner without s.mu, then records the result under it.
// A resume cut short by ctx, the daemon's shutdown, is not a restart: it is
// taken back, and w's backoff clock is left as it was.
func (s *Supervisor) finishResume(ctx context.Context, job resumeJob) {
	w := job.w
	pid, warning, err := s.spawn(ctx, w.workspace, w.run.Kind, true)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastConfigWarning = warning
	delete(s.starting, w.workspace)
	switch {
	case err == nil:
		w.markResumed(pid, job.restarts)
	case ctx.Err() != nil:
		if undoErr := s.uncountRestart(w, job.restarts); undoErr != nil {
			s.log.WarnContext(ctx, "taking back a cancelled resume's restart", "session", w.session, "error", undoErr)
		}
	default:
		s.log.WarnContext(ctx, "resuming a runner", "session", w.session, "error", err)
		w.deadSince = s.cfg.Now()
	}
	job.call.pid, job.call.err = pid, err
	close(job.call.done)
}

// resume starts w's runner again with --resume, counting the restart in
// status.json before the start. The caller holds s.mu throughout, which only
// Reconcile does, before the daemon listens; poll uses beginResume and
// finishResume to spawn without the lock.
func (s *Supervisor) resume(ctx context.Context, w *watchedRunner) error {
	restarts, err := s.countRestart(w)
	if err != nil {
		return err
	}
	pid, warning, err := s.spawn(ctx, w.workspace, w.run.Kind, true)
	s.lastConfigWarning = warning
	if err != nil {
		return err
	}
	w.markResumed(pid, restarts)
	return nil
}

func readStatusOrNew(files runner.Files, run *runner.Run) (runner.Status, error) {
	st, err := files.ReadStatus()
	if errors.Is(err, fs.ErrNotExist) {
		return runner.Status{Session: run.Session, MaxSteps: run.MaxSteps}, nil
	}
	return st, err
}

// Start starts workspace id's runner, or returns the pid of one that is
// already working. It doesn't hold the supervisor's lock while it waits for
// the runner's status.json, and it gives up when ctx ends. A Start that finds
// another for the same workspace in flight waits for that one's answer, and
// starts the runner itself when that start ended with its caller's context.
func (s *Supervisor) Start(ctx context.Context, id string, resume bool) (int, error) {
	run, err := s.readSession(id)
	if err != nil {
		return 0, err
	}
	pid, shared, err := s.startOnce(ctx, id, &run, resume)
	if shared && ctx.Err() == nil && isContextError(err) {
		// The start this call waited on ended with its first caller's
		// context, not ours: start again, once.
		pid, _, err = s.startOnce(ctx, id, &run, resume)
	}
	return pid, err
}

func isContextError(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

// startOnce is one attempt to start workspace id's runner. shared reports that
// it waited on another Start's answer instead of starting a runner itself.
func (s *Supervisor) startOnce(ctx context.Context, id string, run *runner.Run, resume bool) (pid int, shared bool, err error) {
	s.mu.Lock()
	if call, ok := s.starting[id]; ok {
		s.mu.Unlock()
		if s.onWait != nil {
			s.onWait()
		}
		pid, err = awaitStart(ctx, call)
		return pid, true, err
	}
	if live, liveErr := s.liveRunner(ctx, id, run); liveErr != nil || live != 0 {
		s.mu.Unlock()
		return live, false, liveErr
	}
	call := &startCall{done: make(chan struct{})}
	s.starting[id] = call
	s.mu.Unlock()
	pid, warning, err := s.spawn(ctx, id, run.Kind, resume)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastConfigWarning = warning
	delete(s.starting, id)
	if err == nil {
		s.track(id, run, pid, runner.StateWorking)
	}
	call.pid, call.err = pid, err
	close(call.done)
	return pid, false, err
}

// liveRunner, with s.mu held, is the pid of workspace id's runner when its
// files say one is already working, whether or not this supervisor started it:
// a daemon restart or a stop that timed out leaves one. It tracks that runner.
// A runner this supervisor found still starting, or whose state can't be told,
// is an error,
// and 0 with no error means there is none and a new one may start.
func (s *Supervisor) liveRunner(ctx context.Context, id string, run *runner.Run) (int, error) {
	state, pid, st := s.files(id).State(s.cfg.Now(), run.CreatedAt, s.procs)
	switch state {
	case runner.StateWorking:
		if w, ok := s.runners[id]; ok {
			w.pid, w.state = pid, runner.StateWorking
		} else {
			s.track(id, run, pid, runner.StateWorking)
		}
		return pid, nil
	case runner.StateStarting:
		// A run no one has launched yet, as a first `ws start` finds it, reads
		// starting too. Only one this supervisor already holds as starting, which
		// Reconcile found, may have a runner on its way.
		if w, held := s.runners[id]; !held || w.state != runner.StateStarting || s.diedWithoutExit(ctx, st) {
			return 0, nil
		}
		return 0, &RemoteError{Code: "runner_starting", Message: fmt.Sprintf("runner %s is still starting", id)}
	case runner.StateUnknown:
		return 0, &RemoteError{Code: "runner_state_unknown", Message: fmt.Sprintf("can't tell whether runner %s is running", id)}
	}
	return 0, nil
}

func awaitStart(ctx context.Context, call *startCall) (int, error) {
	select {
	case <-call.done:
		return call.pid, call.err
	case <-ctx.Done():
		return 0, fmt.Errorf("waiting for a runner start: %w", ctx.Err())
	}
}

// track holds workspace id's runner, which is at pid in state.
func (s *Supervisor) track(id string, run *runner.Run, pid int, state string) *watchedRunner {
	w := &watchedRunner{workspace: id, session: run.Session, run: *run, pid: pid, state: state}
	s.runners[id] = w
	return w
}

// beginStop waits for any start or resume of workspace id to finish, so a Stop
// acts on the runner it started and not on the one before it, then keeps poll
// off that runner while the Stop acts on it. The last look and the mark happen
// under one hold of s.mu, so no start or poll slips in between. It returns
// ctx's error, having touched nothing, when ctx ends first.
func (s *Supervisor) beginStop(ctx context.Context, id string) error {
	for {
		s.mu.Lock()
		call := s.starting[id]
		if call == nil {
			if w, ok := s.runners[id]; ok {
				w.stopping = true
			}
			s.mu.Unlock()
			return nil
		}
		s.mu.Unlock()
		if s.onWait != nil {
			s.onWait()
		}
		if _, err := awaitStart(ctx, call); err != nil && ctx.Err() != nil {
			return ctx.Err()
		}
		if s.afterInFlightWait != nil {
			s.afterInFlightWait()
		}
	}
}

// endStop untracks workspace id's runner once it is stopped. A runner that has
// only had its stop file written stays tracked, so poll sees how it ends.
func (s *Supervisor) endStop(id string, stopped bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if stopped {
		delete(s.runners, id)
	} else if w, ok := s.runners[id]; ok {
		w.stopping = false
	}
}

// spawn starts workspace id's runner process and waits for it to write
// status.json under its pid. A runner that doesn't is runner_failed. It also
// returns the config warning the start met, for the caller to record under
// s.mu: spawn itself doesn't touch the supervisor's state.
func (s *Supervisor) spawn(ctx context.Context, id, kind string, resume bool) (pid int, warning string, err error) {
	files := s.files(id)
	if kind == runner.KindClaudeHeadless {
		return s.spawnHeadless(ctx, id, resume)
	}
	env, warning, err := s.runnerEnv(id)
	if err != nil {
		return 0, warning, runnerFailed(files, err)
	}
	if err = files.ClearStop(); err != nil {
		return 0, warning, runnerFailed(files, err)
	}
	pid, err = s.starter.Start(s.cfg.Exe, runnerArgs(id, resume), files.Dir, files.Log(), env)
	if err != nil {
		return 0, warning, runnerFailed(files, err)
	}
	if err := s.awaitStatus(ctx, files, pid); err != nil {
		_ = s.starter.Signal(pid, syscall.SIGTERM)
		if ctx.Err() != nil {
			return 0, warning, fmt.Errorf("waiting for runner %s to start: %w", id, ctx.Err())
		}
		return 0, warning, runnerFailed(files, err)
	}
	return pid, warning, nil
}

// spawnHeadless opens workspace id's session in the daemon instead of starting
// a process. The pid is the daemon's own: status.json names it as the owner.
func (s *Supervisor) spawnHeadless(ctx context.Context, id string, resume bool) (pid int, warning string, err error) {
	if s.headless == nil {
		return 0, "", runnerFailed(s.files(id), errors.New("this daemon holds no headless sessions"))
	}
	open := s.headless.Start
	if resume {
		open = s.headless.Resume
	}
	if err = open(ctx, id); err != nil {
		if ctx.Err() != nil {
			return 0, "", fmt.Errorf("opening the session of %s: %w", id, ctx.Err())
		}
		return 0, "", runnerFailed(s.files(id), err)
	}
	return os.Getpid(), "", nil
}

// runnerArgs is the command line of workspace id's ws runner.
func runnerArgs(id string, resume bool) []string {
	args := []string{"runner", "run"}
	if resume {
		args = append(args, "--resume")
	}
	return append(args, id)
}

// runnerEnv is workspace id's runner environment, built as RunnerEnv documents
// from the daemon's own, the config's [runner.env] and secrets.env. The warning
// is the config problem the start met, "" when there was none.
func (s *Supervisor) runnerEnv(id string) (env []string, warning string, err error) {
	secrets, _, err := config.ReadSecrets(s.cfg.ConfigDir)
	if err != nil {
		return nil, "", fmt.Errorf("reading secrets.env: %w", err)
	}
	cfg, warning := s.runnerConfig()
	return RunnerEnv(s.cfg.BaseEnv, cfg, secrets, id, s.cfg.ConfigDir), warning, nil
}

// runnerConfig re-reads config.toml for a start. One it can't use comes back
// as a warning, and the runner starts without its [runner.env].
func (s *Supervisor) runnerConfig() (config.Runner, string) {
	cfg, err := s.cfg.LoadConfig()
	if err == nil {
		err = cfg.RunnerError()
	}
	if err != nil {
		s.log.Warn("config.toml can't be used for a runner", "error", err)
		return config.Runner{}, fmt.Sprintf("config.toml: %v", err)
	}
	return cfg.Runner, ""
}

// awaitStatus waits up to StartWait, or until ctx ends, for pid to write
// status.json.
func (s *Supervisor) awaitStatus(ctx context.Context, files runner.Files, pid int) error {
	deadline := time.NewTimer(s.cfg.StartWait)
	defer deadline.Stop()
	ticker := time.NewTicker(stepInterval)
	defer ticker.Stop()
	for {
		if st, err := files.ReadStatus(); err == nil && st.PID == pid {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return fmt.Errorf("no status.json from pid %d within %s", pid, s.cfg.StartWait)
		case <-ticker.C:
		}
	}
}

// runnerFailed is the answer for a runner that didn't start.
func runnerFailed(files runner.Files, cause error) error {
	return &RemoteError{
		Code:    "runner_failed",
		Message: fmt.Sprintf("runner %s didn't start: %v", files.ID, cause),
		Details: map[string]any{"log": files.Log(), "stderr": logTail(files.Log())},
	}
}

// logTail is the end of the log at path, for a runner_failed answer.
func logTail(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	if len(data) > logTailBytes {
		data = data[len(data)-logTailBytes:]
	}
	return string(data)
}

// readSession reads workspace id's run.toml. An id that isn't one path element,
// or has no runner session, is workspace_not_found.
func (s *Supervisor) readSession(id string) (runner.Run, error) {
	if !ValidWorkspaceID(id) {
		return runner.Run{}, sessionError(id, fs.ErrNotExist)
	}
	run, err := s.files(id).ReadRun()
	if err != nil {
		return runner.Run{}, sessionError(id, err)
	}
	return run, nil
}

// ValidWorkspaceID reports whether id names one state directory.
func ValidWorkspaceID(id string) bool {
	return id != "" && id != "." && id != ".." && !strings.ContainsAny(id, `/\`)
}

// sessionError is workspace_not_found when id has no runner session.
func sessionError(id string, err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return &RemoteError{Code: "workspace_not_found", Message: fmt.Sprintf("workspace %s has no runner session", id)}
	}
	return fmt.Errorf("reading runner session %s: %w", id, err)
}

// Stop ends workspace id's runner. It writes the stop file, interrupts the
// process group, and kills it when it is still alive after StopWait. A runner
// that had already exited is left alone and reports false. A runner whose stop wasn't seen
// through (ctx ended first) stays tracked, so poll finalizes it when it exits.
func (s *Supervisor) Stop(ctx context.Context, id string) (bool, error) {
	files := s.files(id)
	run, err := s.readSession(id)
	if err != nil {
		return false, err
	}
	if err = s.beginStop(ctx, id); err != nil {
		return false, err
	}
	stopped := false
	defer func() { s.endStop(id, stopped) }()
	state, pid, _ := files.State(s.cfg.Now(), run.CreatedAt, s.procs)
	if run.Kind == runner.KindClaudeHeadless {
		stopped, err = s.stopHeadless(ctx, files, &run, state)
		return stopped, err
	}
	switch state {
	case runner.StateIdle:
		stopped = true
		return false, nil
	case runner.StateStopped:
		if err := s.finish(files, &run, exitStopped, "stopped after the process had died"); err != nil {
			return false, err
		}
		stopped = true
		return true, nil
	}
	if err := files.RequestStop(); err != nil {
		return false, err
	}
	if state == runner.StateWorking {
		if err := s.terminate(ctx, files, &run, pid); err != nil {
			return false, err
		}
		stopped = true
	}
	return true, nil
}

// stopHeadless is Stop for a claude-headless run: the person's stop of its
// session. One that is finished reports false; one with no session running (a
// daemon restart left it) is finalized as stopped. It reports whether the run
// is stopped and so no longer tracked.
func (s *Supervisor) stopHeadless(ctx context.Context, files runner.Files, run *runner.Run, state string) (bool, error) {
	if state == runner.StateIdle {
		return false, nil
	}
	if s.headless != nil && s.headless.Live(files.ID) {
		if err := s.headless.Stop(ctx, files.ID); err != nil {
			return false, fmt.Errorf("stopping the session of %s: %w", files.ID, err)
		}
		return true, nil
	}
	if err := s.finish(files, run, exitStopped, "stopped with no session running"); err != nil {
		return false, err
	}
	return true, nil
}

// terminate interrupts the runner at pid and waits StopWait for it to exit. One
// still alive then is killed and finalized as stopped. When ctx ends first it
// stops waiting and leaves the runner to the stop file and the interrupt.
func (s *Supervisor) terminate(ctx context.Context, files runner.Files, run *runner.Run, pid int) error {
	if err := s.starter.Signal(pid, syscall.SIGTERM); err != nil && !errors.Is(err, syscall.ESRCH) {
		s.log.WarnContext(ctx, "interrupting a runner", "session", run.Session, "error", err)
	}
	exited, err := s.awaitExit(ctx, files, run.CreatedAt)
	if err != nil {
		return fmt.Errorf("waiting for runner %s to stop: %w", files.ID, err)
	}
	if exited {
		return nil
	}
	_ = s.starter.Signal(pid, syscall.SIGKILL)
	if err := s.finish(files, run, exitStopped, "killed after the stop wait"); err != nil {
		s.log.ErrorContext(ctx, "finalizing a killed runner", "session", run.Session, "error", err)
	}
	return nil
}

// awaitExit reports whether the runner leaves the working state within
// StopWait. It returns ctx's error when ctx ends first.
func (s *Supervisor) awaitExit(ctx context.Context, files runner.Files, recordedAt time.Time) (bool, error) {
	deadline := time.NewTimer(s.cfg.StopWait)
	defer deadline.Stop()
	ticker := time.NewTicker(stepInterval)
	defer ticker.Stop()
	for {
		if state, _, _ := files.State(s.cfg.Now(), recordedAt, s.procs); state != runner.StateWorking {
			return true, nil
		}
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-deadline.C:
			return false, nil
		case <-ticker.C:
		}
	}
}

// StopAll interrupts every working ws runner, or with keep leaves them
// running. It lists the sessions it stopped or kept. It ends every headless
// session whatever keep says, since they live in the daemon: their exit stays
// unset and the next daemon resumes them, so a turn in flight is interrupted.
// A session that did not end is listed as kept and stays tracked. The sessions
// are shut down before the lock is taken, as that can take seconds.
func (s *Supervisor) StopAll(ctx context.Context, keep bool) (stopped, kept []string) {
	var unfinished []string
	if s.headless != nil {
		unfinished = s.headless.Shutdown(ctx)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	stopped, kept = []string{}, []string{}
	for id, w := range s.runners {
		state, pid, _ := s.files(id).State(s.cfg.Now(), w.run.CreatedAt, s.procs)
		if state != runner.StateWorking {
			continue
		}
		if w.run.Kind == runner.KindClaudeHeadless {
			if slices.Contains(unfinished, id) {
				kept = append(kept, w.session)
				continue
			}
			stopped = append(stopped, w.session)
			delete(s.runners, id)
			continue
		}
		if keep {
			kept = append(kept, w.session)
			continue
		}
		if err := s.starter.Signal(pid, syscall.SIGTERM); err != nil {
			s.log.WarnContext(ctx, "interrupting a runner at shutdown", "session", w.session, "error", err)
		}
		stopped = append(stopped, w.session)
		delete(s.runners, id)
	}
	return stopped, kept
}

// Send writes text as the next user turn of workspace id's claude-headless
// session. A workspace with no run, or whose run isn't claude-headless, is
// workspace_not_found; one with no live session is session_not_running.
func (s *Supervisor) Send(ctx context.Context, id, text string) (session.Sent, error) {
	if err := s.checkHeadless(id); err != nil {
		return session.Sent{}, err
	}
	sent, err := s.headless.Send(ctx, id, text)
	return sent, headlessError(id, err)
}

// Approve answers the pending approval of workspace id's claude-headless
// session, with Send's errors.
func (s *Supervisor) Approve(ctx context.Context, id string, d session.Decision) error {
	if err := s.checkHeadless(id); err != nil {
		return err
	}
	return headlessError(id, s.headless.Approve(ctx, id, d))
}

// Notify wakes the delivery loop of workspace id's claude-headless session: it
// is the mail service's Notifier, so it never blocks and a workspace with no
// live session has nothing to wake.
func (s *Supervisor) Notify(id string) {
	if s.headless != nil {
		s.headless.Notify(id)
	}
}

// Interrupt ends the turn in flight of workspace id's claude-headless session,
// with Send's errors.
func (s *Supervisor) Interrupt(ctx context.Context, id string) error {
	if err := s.checkHeadless(id); err != nil {
		return err
	}
	return headlessError(id, s.headless.Interrupt(ctx, id))
}

// checkHeadless is nil when workspace id is a claude-headless run with a live
// session.
func (s *Supervisor) checkHeadless(id string) error {
	run, err := s.readSession(id)
	if err != nil {
		return err
	}
	if run.Kind != runner.KindClaudeHeadless {
		return sessionError(id, fs.ErrNotExist)
	}
	if s.headless == nil || !s.headless.Live(id) {
		return notRunning(id)
	}
	return nil
}

// headlessError is session_not_running for a session that ended on the way.
func headlessError(id string, err error) error {
	if errors.Is(err, session.ErrNotRunning) || errors.Is(err, session.ErrNoSession) {
		return notRunning(id)
	}
	if errors.Is(err, session.ErrNoApproval) {
		return &RemoteError{Code: "no_approval", Message: fmt.Sprintf("runner %s has no approval pending with that id", id)}
	}
	if errors.Is(err, session.ErrInputNotShown) {
		return &RemoteError{Code: "input_not_shown", Message: fmt.Sprintf("runner %s: %v", id, err)}
	}
	return err
}

func notRunning(id string) error {
	return &RemoteError{Code: "session_not_running", Message: fmt.Sprintf("runner %s is not running", id)}
}

// Idle reports whether no runner is watched.
func (s *Supervisor) Idle() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.runners) == 0
}

// Runners lists the watched runners, by workspace. A claude-headless runner is
// always a live session here, so its state is read from the status.json the
// session host keeps: working only while a turn runs.
func (s *Supervisor) Runners() []RunnerStatus {
	s.mu.Lock()
	watched := make([]watchedRunner, 0, len(s.runners))
	for _, id := range slices.Sorted(maps.Keys(s.runners)) {
		watched = append(watched, *s.runners[id])
	}
	s.mu.Unlock()
	out := make([]RunnerStatus, 0, len(watched))
	for i := range watched {
		w := &watched[i]
		out = append(out, RunnerStatus{
			Workspace: w.workspace,
			Session:   w.session,
			PID:       w.pid,
			State:     s.runnerState(w),
			Restarts:  w.restarts,
			Adopted:   w.adopted,
		})
	}
	return out
}

// Sessions lists the processes of the runners the supervisor holds, for mail
// identity (design §4.10): a headless run's claude (its own process group) and
// a ws runner's process. A runner with no live process is left out.
func (s *Supervisor) Sessions() []Session {
	s.mu.Lock()
	watched := make([]watchedRunner, 0, len(s.runners))
	for _, id := range slices.Sorted(maps.Keys(s.runners)) {
		watched = append(watched, *s.runners[id])
	}
	s.mu.Unlock()
	out := make([]Session, 0, len(watched))
	for i := range watched {
		w := &watched[i]
		pid := w.pid
		if w.run.Kind == runner.KindClaudeHeadless {
			st, err := s.files(w.workspace).ReadStatus()
			if err != nil {
				continue
			}
			pid = st.ChildPID
		}
		if pid <= 0 {
			continue
		}
		pgid := pid
		if p, err := peerid.Lookup(pid); err == nil {
			pgid = p.PGID
		}
		out = append(out, Session{Workspace: w.workspace, PID: pid, PGID: pgid})
	}
	return out
}

// runnerState is w's state for Runners: the process state, except that a
// claude-headless session waiting for a message, an approval, a sign-in or a
// limit is idle, as ws machine children judges it.
func (s *Supervisor) runnerState(w *watchedRunner) string {
	if w.run.Kind != runner.KindClaudeHeadless || w.state != runner.StateWorking {
		return w.state
	}
	st, err := s.files(w.workspace).ReadStatus()
	if err != nil {
		return w.state
	}
	switch session.State(st.State) {
	case session.StateStarting:
		return runner.StateStarting
	case session.StateIdle, session.StateNeedsApproval, session.StateSignedOut, session.StateLimited:
		return runner.StateIdle
	case session.StateWorking, session.StateStopped, session.StateFailed:
		return w.state
	}
	return w.state
}

// Warnings are secrets.env's own warning and the config problem the last
// runner start met.
func (s *Supervisor) Warnings() []string {
	warnings := []string{}
	if _, secretWarnings, err := config.ReadSecrets(s.cfg.ConfigDir); err == nil {
		warnings = append(warnings, secretWarnings...)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lastConfigWarning != "" {
		warnings = append(warnings, s.lastConfigWarning)
	}
	return warnings
}

// finish ends the run in files with exit and message: it records the verdict
// it has, if any, and writes usage.json and the final status.json.
func (s *Supervisor) finish(files runner.Files, run *runner.Run, exit, message string) error {
	st, err := files.ReadStatus()
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	verdict, err := s.recordedVerdict(files, run)
	if err != nil {
		return err
	}
	in := runner.FinalizeInput{
		Verdict:   verdict,
		Steps:     st.Step,
		Restarts:  st.Restarts,
		Usage:     st.Usage,
		Endpoints: st.Endpoints,
		StartedAt: st.ProcessStartedAt,
		EndedAt:   s.cfg.Now(),
	}
	return runner.Finalize(files, run, exit, message, &in, s.cfg.Store)
}

// recordedVerdict is the verdict the run already has: result.toml's with a
// parent or a loop, as runner.Files.Record stores it, else status.json's. ""
// when there is none.
func (s *Supervisor) recordedVerdict(files runner.Files, run *runner.Run) (string, error) {
	if run.Parent == "" && run.Loop == "" {
		st, err := files.ReadStatus()
		if errors.Is(err, fs.ErrNotExist) || (err == nil && st.Verdict == nil) {
			return "", nil
		}
		if err != nil {
			return "", err
		}
		return *st.Verdict, nil
	}
	root, _, err := s.cfg.Store.Lineage(files.ID)
	if err != nil {
		return "", fmt.Errorf("finding %s's root: %w", files.ID, err)
	}
	rec, err := s.cfg.Store.Read(root, files.ID)
	if err != nil {
		return "", fmt.Errorf("reading %s's result: %w", files.ID, err)
	}
	if rec.Result == nil {
		return "", nil
	}
	return rec.Result.Verdict, nil
}
