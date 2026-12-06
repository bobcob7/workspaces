package workspace

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/bobcob7/workspaces/internal/lockfile"
)

// SessionKind is what kind of session a workspace has (ADR 0015).
type SessionKind string

const (
	// SessionShell is an interactive shell run by ws shell.
	SessionShell SessionKind = "shell"
	// SessionClaude is a Claude Code background session started by ws
	// claude.
	SessionClaude SessionKind = "claude"
	// SessionRunner is a runner session started by ws machine spawn or ws
	// loop with the ws runner (ADR 0063).
	SessionRunner SessionKind = "runner"
)

// sessionVersion is the newest session record format this ws reads and
// writes; version 3 adds the provider, runner and conversation fields
// that every agent records (design §3).
const sessionVersion = 3

// runnerSessionVersion is the version RecordRunnerSession writes: a runner
// record without the version 3 provider fields, which older ws reads. Runner
// starts write version 3 through RecordAgentSession instead.
const runnerSessionVersion = 2

// runnerSessionPrefix starts every runner session id (internal/runner).
const runnerSessionPrefix = "rn-"

// How an agent session runs (Session.Runner).
const (
	// RunnerClaudeBG is a Claude Code background session (claude --bg).
	RunnerClaudeBG = "claude-bg"
	// RunnerClaudeHeadless is a Claude Code session the ws runner drives
	// over stream-json.
	RunnerClaudeHeadless = "claude-headless"
	// RunnerWS is a ws runner session.
	RunnerWS = "ws"
)

// Providers that own an agent session (Session.Provider, Ref.Provider).
const (
	// ProviderClaude is Claude Code.
	ProviderClaude = "claude"
	// ProviderWS is the ws runner.
	ProviderWS = "ws"
)

// Session is a workspace's state/<id>/session record (ADR 0027).
type Session struct {
	// Version is the record's format version; a record written without
	// one is version 1.
	Version int         `toml:"version"`
	Kind    SessionKind `toml:"kind"`
	// ClaudeSessionID is the Claude Code session's id; empty for a shell.
	ClaudeSessionID string `toml:"claude_session_id"`
	// RunnerSessionID is the runner session's id ("rn-" and hex); set for a
	// runner session only.
	RunnerSessionID string    `toml:"runner_session_id,omitempty"`
	StartedAt       time.Time `toml:"started_at"`
	// Provider is ProviderClaude or ProviderWS; empty for a shell.
	Provider string `toml:"provider,omitempty"`
	// ProviderSession is the id the provider knows the session by: the
	// --bg short id, a headless uuid, or the runner's rn- id.
	ProviderSession string `toml:"provider_session,omitempty"`
	// Runner is RunnerClaudeBG, RunnerClaudeHeadless or RunnerWS.
	Runner string `toml:"runner,omitempty"`
	// Conversation is Claude's conversation uuid; empty when unknown.
	Conversation string `toml:"conversation,omitempty"`
	// ConfigDir is the CLAUDE_CONFIG_DIR the session runs with; empty is
	// the base config.
	ConfigDir string `toml:"config_dir,omitempty"`
}

// Ref names a session by its provider and the provider's id for it.
type Ref struct {
	// Provider is ProviderClaude or ProviderWS.
	Provider string
	ID       string
}

// AgentSession is what an agent's start records beyond its kind.
type AgentSession struct {
	Kind            SessionKind
	ClaudeSessionID string // background Claude sessions only
	RunnerSessionID string // runner kinds only
	Ref             Ref
	Runner          string
	Conversation    string
	ConfigDir       string
}

// RecordSession writes workspace id's session record, started now,
// through a temp file and a rename.
func (s *Store) RecordSession(id string, kind SessionKind, claudeSessionID string) error {
	if !validID(id) {
		return fmt.Errorf("%w: %q", ErrNotFound, id)
	}
	sess := Session{Version: formatVersion, Kind: kind, ClaudeSessionID: claudeSessionID, StartedAt: s.now().UTC().Truncate(time.Second)}
	if err := writeTOML(s.sessionPath(id), &sess); err != nil {
		return fmt.Errorf("writing session record for %s: %w", id, err)
	}
	return nil
}

// RecordRunnerSession writes workspace id's version 2 runner session record,
// started now, through a temp file and a rename. Runner starts record
// version 3 with RecordAgentSession.
func (s *Store) RecordRunnerSession(id, runnerSessionID string) error {
	if !validID(id) {
		return fmt.Errorf("%w: %q", ErrNotFound, id)
	}
	sess := Session{Version: runnerSessionVersion, Kind: SessionRunner, RunnerSessionID: runnerSessionID, StartedAt: s.now().UTC().Truncate(time.Second)}
	if err := writeTOML(s.sessionPath(id), &sess); err != nil {
		return fmt.Errorf("writing session record for %s: %w", id, err)
	}
	return nil
}

// RecordAgentSession writes workspace id's version 3 session record for an
// agent, started now, through a temp file and a rename. It refuses a record
// that check would reject, so ws never writes one it can't read back.
//
//nolint:gocritic // hugeParam: AgentSession is passed by value through workspaceStore, as the other record writers take their values.
func (s *Store) RecordAgentSession(id string, a AgentSession) error {
	if !validID(id) {
		return fmt.Errorf("%w: %q", ErrNotFound, id)
	}
	sess := Session{
		Version: sessionVersion, Kind: a.Kind, ClaudeSessionID: a.ClaudeSessionID,
		RunnerSessionID: a.RunnerSessionID, StartedAt: s.now().UTC().Truncate(time.Second),
		Provider: a.Ref.Provider, ProviderSession: a.Ref.ID, Runner: a.Runner,
		Conversation: a.Conversation, ConfigDir: a.ConfigDir,
	}
	if err := sess.check(); err != nil {
		return fmt.Errorf("session record for %s: %w", id, err)
	}
	if err := writeTOML(s.sessionPath(id), &sess); err != nil {
		return fmt.Errorf("writing session record for %s: %w", id, err)
	}
	return nil
}

// Ref is the session's provider reference. A version 3 record names it in
// its provider fields; an older record derives it: a claude record is
// {claude, claude_session_id}, a runner record {ws, runner_session_id}.
func (sess *Session) Ref() Ref {
	if sess.Version >= sessionVersion {
		return Ref{Provider: sess.Provider, ID: sess.ProviderSession}
	}
	switch sess.Kind {
	case SessionClaude:
		return Ref{Provider: ProviderClaude, ID: sess.ClaudeSessionID}
	case SessionRunner:
		return Ref{Provider: ProviderWS, ID: sess.RunnerSessionID}
	case SessionShell:
		return Ref{}
	}
	return Ref{}
}

// Session reads workspace id's session record. A workspace without one
// fails with ErrNoSession.
func (s *Store) Session(id string) (Session, error) {
	if !validID(id) {
		return Session{}, fmt.Errorf("%w: %q", ErrNotFound, id)
	}
	path := s.sessionPath(id)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Session{}, fmt.Errorf("%w: %s", ErrNoSession, id)
	}
	if err != nil {
		return Session{}, fmt.Errorf("reading %s: %w", path, err)
	}
	var sess Session
	meta, err := toml.Decode(string(data), &sess)
	if err != nil {
		return Session{}, fmt.Errorf("parsing %s: %w", path, err)
	}
	if sess.Version == 0 {
		sess.Version = formatVersion
	}
	if err := checkVersion(sess.Version, sessionVersion); err != nil {
		return Session{}, fmt.Errorf("parsing %s: %w", path, err)
	}
	if undecoded := meta.Undecoded(); len(undecoded) > 0 {
		return Session{}, fmt.Errorf("parsing %s: unknown key %s", path, undecoded[0])
	}
	if err := sess.check(); err != nil {
		return Session{}, fmt.Errorf("parsing %s: %w", path, err)
	}
	return sess, nil
}

// check rejects a record ws couldn't have written: an unknown kind, or an
// agent without its Claude session id.
func (sess *Session) check() error {
	if sess.Runner == RunnerClaudeHeadless {
		return sess.checkHeadless()
	}
	switch sess.Kind {
	case SessionShell:
		return nil
	case SessionClaude:
		if sess.ClaudeSessionID == "" {
			return errors.New("claude session without a claude_session_id")
		}
		return nil
	case SessionRunner:
		if !strings.HasPrefix(sess.RunnerSessionID, runnerSessionPrefix) {
			return errors.New("runner session without a runner_session_id")
		}
		return nil
	}
	return fmt.Errorf("unknown session kind %q", sess.Kind)
}

// checkHeadless checks a headless record: a runner session whose provider
// session is the conversation uuid ws chose for it (design §3).
func (sess *Session) checkHeadless() error {
	switch {
	case sess.Kind != SessionRunner:
		return fmt.Errorf("%s session of kind %q, want %q", RunnerClaudeHeadless, sess.Kind, SessionRunner)
	case !strings.HasPrefix(sess.RunnerSessionID, runnerSessionPrefix):
		return errors.New("runner session without a runner_session_id")
	case !isUUID(sess.ProviderSession):
		return fmt.Errorf("%s session with provider_session %q, want a uuid", RunnerClaudeHeadless, sess.ProviderSession)
	}
	return nil
}

// isUUID reports whether s is a uuid in the 8-4-4-4-12 hex form Claude Code
// uses for conversations.
func isUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i := range len(s) {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if s[i] != '-' {
				return false
			}
			continue
		}
		if !strings.ContainsRune("0123456789abcdefABCDEF", rune(s[i])) {
			return false
		}
	}
	return true
}

// Locked reports whether workspace id's lock is held: by its shell, or by
// a creation or hand-off still in progress (ADRs 0023, 0025). It never
// creates the lock file or the state directory.
func (s *Store) Locked(id string) (bool, error) {
	if !validID(id) {
		return false, fmt.Errorf("%w: %q", ErrNotFound, id)
	}
	return lockfile.HeldExclusively(s.lockPath(id))
}

// Abandoned reports whether workspace id was left without a session: it
// has no session record, its lock is free, and its state hasn't changed
// for a minute, so no creation is still between moving it into place and
// recording its session (ADR 0023).
func (s *Store) Abandoned(id string) (bool, error) {
	_, err := s.Session(id)
	if err == nil {
		return false, nil
	}
	if !errors.Is(err, ErrNoSession) {
		return false, err
	}
	return s.abandoned(id), nil
}

func (s *Store) sessionPath(id string) string {
	return filepath.Join(s.stateOf(id), "session")
}
