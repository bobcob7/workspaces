package workspace

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// memSessionStore is a SessionStore that keeps records in memory.
type memSessionStore struct {
	records map[string]Session
}

func (m *memSessionStore) Session(id string) (Session, error) {
	sess, ok := m.records[id]
	if !ok {
		return Session{}, ErrNoSession
	}
	return sess, nil
}

//nolint:gocritic // hugeParam: implements SessionStore.
func (m *memSessionStore) Put(id string, sess Session) error {
	m.records[id] = sess
	return nil
}

func newMemStore(t *testing.T) (*Store, *memSessionStore) {
	t.Helper()
	m := &memSessionStore{records: map[string]Session{}}
	s := newTestStore(t, nil, nil).WithSessionStore(m)
	return s, m
}

const headlessUUID = "0b9f2c1e-5d7a-4c3b-8e21-9a6f4d2b7c10"

func TestStore_Session_versionsOnDisk(t *testing.T) {
	t.Parallel()
	started := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	tests := []struct {
		name string
		toml string
		want Session
	}{
		{
			"version 1 has no version key", "kind = \"claude\"\nclaude_session_id = \"e8cdf5d8\"\nstarted_at = 2026-12-01T10:00:00Z\n",
			Session{Version: 1, Kind: SessionClaude, ClaudeSessionID: "e8cdf5d8", StartedAt: started},
		},
		{
			"version 2 runner", "version = 2\nkind = \"runner\"\nrunner_session_id = \"rn-3f2a9c1e\"\nstarted_at = 2026-12-01T10:00:00Z\n",
			Session{Version: 2, Kind: SessionRunner, RunnerSessionID: "rn-3f2a9c1e", StartedAt: started},
		},
		{
			"version 3 headless", "version = 3\nkind = \"runner\"\nrunner_session_id = \"rn-3f2a9c1e\"\nstarted_at = 2026-12-01T10:00:00Z\nprovider = \"claude\"\nprovider_session = \"" + headlessUUID + "\"\nrunner = \"claude-headless\"\nconversation = \"" + headlessUUID + "\"\nconfig_dir = \"/cfg/state/x/claude\"\n",
			Session{Version: 3, Kind: SessionRunner, RunnerSessionID: "rn-3f2a9c1e", StartedAt: started, Provider: ProviderClaude, ProviderSession: headlessUUID, Runner: RunnerClaudeHeadless, Conversation: headlessUUID, ConfigDir: "/cfg/state/x/claude"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := newTestStore(t, nil, nil)
			putWorkspace(t, s, "x", testNow())
			writeFile(t, testSessionPath(s), tt.toml)
			got, err := s.Session("x")
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestStore_inMemorySessionStore(t *testing.T) {
	t.Parallel()
	t.Run("records and reads with no file", func(t *testing.T) {
		t.Parallel()
		s, m := newMemStore(t)
		putWorkspace(t, s, "x", testNow())
		require.NoError(t, s.RecordSession("x", SessionClaude, "e8cdf5d8"))
		got, err := s.Session("x")
		require.NoError(t, err)
		assert.Equal(t, Session{Version: 1, Kind: SessionClaude, ClaudeSessionID: "e8cdf5d8", StartedAt: testNow()}, got)
		assert.Contains(t, m.records, "x")
		assert.NoFileExists(t, testSessionPath(s))
		assert.NoDirExists(t, filepath.Join(s.stateOf("x"), "session"))
	})
	t.Run("agent and runner records", func(t *testing.T) {
		t.Parallel()
		s, m := newMemStore(t)
		require.NoError(t, s.RecordRunnerSession("r", "rn-3f2a9c1e"))
		assert.Equal(t, 2, m.records["r"].Version)
		require.NoError(t, s.RecordAgentSession("a", AgentSession{Kind: SessionClaude, ClaudeSessionID: "e8", Ref: Ref{Provider: ProviderClaude, ID: "e8"}, Runner: RunnerClaudeBG}))
		got, err := s.Session("a")
		require.NoError(t, err)
		assert.Equal(t, 3, got.Version)
	})
	t.Run("no record", func(t *testing.T) {
		t.Parallel()
		s, _ := newMemStore(t)
		_, err := s.Session("x")
		assert.ErrorIs(t, err, ErrNoSession)
	})
	t.Run("abandoned goes through the store", func(t *testing.T) {
		t.Parallel()
		s, m := newMemStore(t)
		putWorkspace(t, s, "x", testNow())
		m.records["x"] = Session{Version: 1, Kind: SessionShell}
		abandoned, err := s.Abandoned("x")
		require.NoError(t, err)
		assert.False(t, abandoned)
	})
	t.Run("checks run above the store", func(t *testing.T) {
		t.Parallel()
		s, m := newMemStore(t)
		m.records["v4"] = Session{Version: 4, Kind: SessionShell}
		m.records["nope"] = Session{Version: 1, Kind: "nope"}
		_, err := s.Session("v4")
		require.ErrorContains(t, err, "version 4")
		_, err = s.Session("nope")
		assert.ErrorContains(t, err, `unknown session kind "nope"`)
	})
	t.Run("zero version defaults to 1", func(t *testing.T) {
		t.Parallel()
		s, m := newMemStore(t)
		m.records["x"] = Session{Kind: SessionShell}
		got, err := s.Session("x")
		require.NoError(t, err)
		assert.Equal(t, 1, got.Version)
	})
}

func TestFileSessionStore(t *testing.T) {
	t.Parallel()
	t.Run("round trip, 0600", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(dir, "x"), 0o750))
		f := NewFileSessionStore(dir)
		in := Session{Version: 3, Kind: SessionShell, StartedAt: testNow()}
		require.NoError(t, f.Put("x", in))
		info, err := os.Stat(filepath.Join(dir, "x", "session"))
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
		got, err := f.Session("x")
		require.NoError(t, err)
		assert.Equal(t, in, got)
	})
	t.Run("absent", func(t *testing.T) {
		t.Parallel()
		_, err := NewFileSessionStore(t.TempDir()).Session("x")
		assert.ErrorIs(t, err, ErrNoSession)
	})
	t.Run("unknown key", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "x", "session"), "kind = \"shell\"\npid = 3\n")
		_, err := NewFileSessionStore(dir).Session("x")
		assert.ErrorContains(t, err, "unknown key pid")
	})
	t.Run("the store does not check versions", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "x", "session"), "version = 4\nkind = \"shell\"\n")
		got, err := NewFileSessionStore(dir).Session("x")
		require.NoError(t, err)
		assert.Equal(t, 4, got.Version)
	})
}

func TestFileSessionStore_newerVersionKeysAreStoresToReject(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "x", "session"), "version = 4\nkind = \"shell\"\nhost = \"h\"\n")
	got, err := NewFileSessionStore(dir).Session("x")
	require.NoError(t, err)
	assert.Equal(t, 4, got.Version)
}
