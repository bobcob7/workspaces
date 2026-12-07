package workspace

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/lockfile"
)

func TestStore_RecordSession(t *testing.T) {
	t.Parallel()
	t.Run("writes kind and start time", func(t *testing.T) {
		t.Parallel()
		s := newTestStore(t, nil, nil)
		putWorkspace(t, s, "x", testNow())
		require.NoError(t, s.RecordSession("x", SessionShell, ""))
		var got Session
		_, err := toml.DecodeFile(testSessionPath(s, "x"), &got)
		require.NoError(t, err)
		assert.Equal(t, Session{Version: 1, Kind: SessionShell, StartedAt: testNow()}, got)
	})
	t.Run("keeps a Claude session id", func(t *testing.T) {
		t.Parallel()
		s := newTestStore(t, nil, nil)
		putWorkspace(t, s, "x", testNow())
		require.NoError(t, s.RecordSession("x", SessionClaude, "e8cdf5d8"))
		data, err := os.ReadFile(testSessionPath(s, "x"))
		require.NoError(t, err)
		assert.Contains(t, string(data), `claude_session_id = "e8cdf5d8"`)
	})
	t.Run("an invalid id", func(t *testing.T) {
		t.Parallel()
		assert.ErrorIs(t, newTestStore(t, nil, nil).RecordSession("../x", SessionShell, ""), ErrNotFound)
	})
	t.Run("no state directory", func(t *testing.T) {
		t.Parallel()
		assert.Error(t, newTestStore(t, nil, nil).RecordSession("x", SessionShell, ""))
	})
}

func TestStore_Session(t *testing.T) {
	t.Parallel()
	t.Run("reads what RecordSession wrote", func(t *testing.T) {
		t.Parallel()
		s := newTestStore(t, nil, nil)
		putWorkspace(t, s, "x", testNow())
		require.NoError(t, s.RecordSession("x", SessionClaude, "e8cdf5d8"))
		got, err := s.Session("x")
		require.NoError(t, err)
		assert.Equal(t, Session{Version: 1, Kind: SessionClaude, ClaudeSessionID: "e8cdf5d8", StartedAt: testNow()}, got)
	})
	t.Run("no record", func(t *testing.T) {
		t.Parallel()
		s := newTestStore(t, nil, nil)
		putWorkspace(t, s, "x", testNow())
		_, err := s.Session("x")
		assert.ErrorIs(t, err, ErrNoSession)
	})
	t.Run("a record without a version is version 1", func(t *testing.T) {
		t.Parallel()
		s := newTestStore(t, nil, nil)
		writeFile(t, testSessionPath(s, "x"), "kind = \"shell\"\n")
		got, err := s.Session("x")
		require.NoError(t, err)
		assert.Equal(t, Session{Version: 1, Kind: SessionShell}, got)
	})
	t.Run("a runner record is version 2", func(t *testing.T) {
		t.Parallel()
		s := newTestStore(t, nil, nil)
		writeFile(t, testSessionPath(s, "x"), "version = 2\nkind = \"runner\"\nrunner_session_id = \"rn-3f2a9c1e\"\n")
		got, err := s.Session("x")
		require.NoError(t, err)
		assert.Equal(t, Session{Version: 2, Kind: SessionRunner, RunnerSessionID: "rn-3f2a9c1e"}, got)
	})
	t.Run("a version 3 headless record", func(t *testing.T) {
		t.Parallel()
		s := newTestStore(t, nil, nil)
		writeFile(t, testSessionPath(s, "x"), "version = 3\nkind = \"runner\"\nrunner_session_id = \"rn-3f2a9c1e\"\nprovider = \"claude\"\nprovider_session = \"0b9f2c1e-5d7a-4c3b-8e21-9a6f4d2b7c10\"\nrunner = \"claude-headless\"\nconversation = \"0b9f2c1e-5d7a-4c3b-8e21-9a6f4d2b7c10\"\nconfig_dir = \"/cfg/state/x/claude\"\n")
		got, err := s.Session("x")
		require.NoError(t, err)
		assert.Equal(t, Session{
			Version: 3, Kind: SessionRunner, RunnerSessionID: "rn-3f2a9c1e", Provider: "claude",
			ProviderSession: "0b9f2c1e-5d7a-4c3b-8e21-9a6f4d2b7c10", Runner: "claude-headless",
			Conversation: "0b9f2c1e-5d7a-4c3b-8e21-9a6f4d2b7c10", ConfigDir: "/cfg/state/x/claude",
		}, got)
	})
	t.Run("a newer version", func(t *testing.T) {
		t.Parallel()
		s := newTestStore(t, nil, nil)
		writeFile(t, testSessionPath(s, "x"), "version = 4\nkind = \"shell\"\nhost = \"h\"\n")
		_, err := s.Session("x")
		assert.ErrorContains(t, err, "written by a newer ws (version 4; this ws reads up to 3); upgrade ws")
	})
	t.Run("a negative version", func(t *testing.T) {
		t.Parallel()
		s := newTestStore(t, nil, nil)
		writeFile(t, testSessionPath(s, "x"), "version = -1\nkind = \"shell\"\n")
		_, err := s.Session("x")
		assert.ErrorContains(t, err, "unsupported version -1")
	})
	t.Run("an invalid id", func(t *testing.T) {
		t.Parallel()
		_, err := newTestStore(t, nil, nil).Session("..")
		assert.ErrorIs(t, err, ErrNotFound)
	})
	t.Run("unparsable", func(t *testing.T) {
		t.Parallel()
		s := newTestStore(t, nil, nil)
		writeFile(t, testSessionPath(s, "x"), "kind = ")
		_, err := s.Session("x")
		require.Error(t, err)
		assert.NotErrorIs(t, err, ErrNoSession)
	})
	t.Run("unknown key", func(t *testing.T) {
		t.Parallel()
		s := newTestStore(t, nil, nil)
		writeFile(t, testSessionPath(s, "x"), "kind = \"shell\"\npid = 3\n")
		_, err := s.Session("x")
		assert.ErrorContains(t, err, "unknown key pid")
	})
	t.Run("unknown kind", func(t *testing.T) {
		t.Parallel()
		s := newTestStore(t, nil, nil)
		writeFile(t, testSessionPath(s, "x"), "kind = \"vm\"\n")
		_, err := s.Session("x")
		assert.ErrorContains(t, err, `unknown session kind "vm"`)
	})
	t.Run("an agent without its session id", func(t *testing.T) {
		t.Parallel()
		s := newTestStore(t, nil, nil)
		writeFile(t, testSessionPath(s, "x"), "kind = \"claude\"\nclaude_session_id = \"\"\n")
		_, err := s.Session("x")
		assert.ErrorContains(t, err, "without a claude_session_id")
	})
	t.Run("unreadable", func(t *testing.T) {
		t.Parallel()
		s := newTestStore(t, nil, nil)
		require.NoError(t, os.MkdirAll(testSessionPath(s, "x"), 0o750))
		_, err := s.Session("x")
		require.Error(t, err)
		assert.NotErrorIs(t, err, ErrNoSession)
	})
}

func TestStore_Locked(t *testing.T) {
	t.Parallel()
	t.Run("held", func(t *testing.T) {
		t.Parallel()
		s := newTestStore(t, nil, nil)
		unlock, ok, err := lockfile.TryExclusive(s.lockPath("x"))
		require.NoError(t, err)
		require.True(t, ok)
		defer unlock()
		locked, err := s.Locked("x")
		require.NoError(t, err)
		assert.True(t, locked)
	})
	t.Run("free", func(t *testing.T) {
		t.Parallel()
		s := newTestStore(t, nil, nil)
		writeFile(t, s.lockPath("x"), "")
		locked, err := s.Locked("x")
		require.NoError(t, err)
		assert.False(t, locked)
	})
	t.Run("no lock file, without creating one", func(t *testing.T) {
		t.Parallel()
		s := newTestStore(t, nil, nil)
		locked, err := s.Locked("x")
		require.NoError(t, err)
		assert.False(t, locked)
		assert.NoDirExists(t, s.stateOf("x"))
	})
	t.Run("an invalid id", func(t *testing.T) {
		t.Parallel()
		_, err := newTestStore(t, nil, nil).Locked("a/b")
		assert.ErrorIs(t, err, ErrNotFound)
	})
	t.Run("lock can't be opened", func(t *testing.T) {
		t.Parallel()
		s := newTestStore(t, nil, nil)
		require.NoError(t, os.MkdirAll(s.lockPath("x"), 0o750))
		_, err := s.Locked("x")
		assert.Error(t, err)
	})
}

func TestStore_Abandoned(t *testing.T) {
	t.Parallel()
	t.Run("no record, unlocked, and old", func(t *testing.T) {
		t.Parallel()
		s := newTestStore(t, nil, nil)
		putWorkspace(t, s, "x", testNow())
		age(t, s, "x", time.Hour)
		abandoned, err := s.Abandoned("x")
		require.NoError(t, err)
		assert.True(t, abandoned)
	})
	t.Run("no record but too new", func(t *testing.T) {
		t.Parallel()
		s := newTestStore(t, nil, nil)
		putWorkspace(t, s, "x", testNow())
		age(t, s, "x", time.Second)
		abandoned, err := s.Abandoned("x")
		require.NoError(t, err)
		assert.False(t, abandoned)
	})
	t.Run("no record but locked", func(t *testing.T) {
		t.Parallel()
		s := newTestStore(t, nil, nil)
		putWorkspace(t, s, "x", testNow())
		unlock, ok, err := lockfile.TryExclusive(s.lockPath("x"))
		require.NoError(t, err)
		require.True(t, ok)
		defer unlock()
		age(t, s, "x", time.Hour)
		abandoned, err := s.Abandoned("x")
		require.NoError(t, err)
		assert.False(t, abandoned)
	})
	t.Run("no record but the lock can't be checked", func(t *testing.T) {
		t.Parallel()
		s := newTestStore(t, nil, nil)
		putWorkspace(t, s, "x", testNow())
		require.NoError(t, os.MkdirAll(s.lockPath("x"), 0o750))
		age(t, s, "x", time.Hour)
		abandoned, err := s.Abandoned("x")
		require.NoError(t, err)
		assert.False(t, abandoned)
	})
	t.Run("recorded", func(t *testing.T) {
		t.Parallel()
		s := newTestStore(t, nil, nil)
		putWorkspace(t, s, "x", testNow())
		require.NoError(t, s.RecordSession("x", SessionShell, ""))
		age(t, s, "x", time.Hour)
		abandoned, err := s.Abandoned("x")
		require.NoError(t, err)
		assert.False(t, abandoned)
	})
	t.Run("unreadable record", func(t *testing.T) {
		t.Parallel()
		s := newTestStore(t, nil, nil)
		putWorkspace(t, s, "x", testNow())
		writeFile(t, testSessionPath(s, "x"), "kind = ")
		age(t, s, "x", time.Hour)
		_, err := s.Abandoned("x")
		assert.Error(t, err)
	})
}

func TestSession_check(t *testing.T) {
	t.Run("shell", func(t *testing.T) {
		assert.NoError(t, (&Session{Kind: SessionShell}).check())
	})
	t.Run("agent with its id", func(t *testing.T) {
		assert.NoError(t, (&Session{Kind: SessionClaude, ClaudeSessionID: "e8cdf5d8"}).check())
	})
	t.Run("agent without its id", func(t *testing.T) {
		assert.Error(t, (&Session{Kind: SessionClaude}).check())
	})
	t.Run("runner with its id", func(t *testing.T) {
		assert.NoError(t, (&Session{Kind: SessionRunner, RunnerSessionID: "rn-3f2a9c1e"}).check())
	})
	t.Run("runner without its id", func(t *testing.T) {
		assert.Error(t, (&Session{Kind: SessionRunner}).check())
	})
	t.Run("runner with another prefix", func(t *testing.T) {
		assert.Error(t, (&Session{Kind: SessionRunner, RunnerSessionID: "e8cdf5d8"}).check())
	})
	t.Run("unknown kind", func(t *testing.T) {
		assert.Error(t, (&Session{Kind: "vm"}).check())
	})
	t.Run("background claude session", func(t *testing.T) {
		assert.NoError(t, (&Session{Version: 3, Kind: SessionClaude, ClaudeSessionID: "fe9beab7", Runner: RunnerClaudeBG, Provider: ProviderClaude, ProviderSession: "fe9beab7"}).check())
	})
	t.Run("headless session with a uuid provider session", func(t *testing.T) {
		sess := &Session{Version: 3, Kind: SessionRunner, RunnerSessionID: "rn-3f2a9c1e", Runner: RunnerClaudeHeadless, Provider: ProviderClaude, ProviderSession: "0b9f2c1e-5d7a-4c3b-8e21-9a6f4d2b7c10"}
		assert.NoError(t, sess.check())
	})
	t.Run("headless session with another kind", func(t *testing.T) {
		sess := &Session{Version: 3, Kind: SessionClaude, ClaudeSessionID: "fe9beab7", Runner: RunnerClaudeHeadless, Provider: ProviderClaude, ProviderSession: "0b9f2c1e-5d7a-4c3b-8e21-9a6f4d2b7c10"}
		assert.Error(t, sess.check())
	})
	t.Run("headless session of another kind names the kind it wants", func(t *testing.T) {
		sess := &Session{Version: 3, Kind: SessionClaude, RunnerSessionID: "rn-3f2a9c1e", ClaudeSessionID: "fe9beab7", Runner: RunnerClaudeHeadless, Provider: ProviderClaude, ProviderSession: "0b9f2c1e-5d7a-4c3b-8e21-9a6f4d2b7c10"}
		assert.EqualError(t, sess.check(), `claude-headless session of kind "claude", want "runner"`)
	})
	t.Run("headless session whose provider session isn't a uuid", func(t *testing.T) {
		sess := &Session{Version: 3, Kind: SessionRunner, RunnerSessionID: "rn-3f2a9c1e", Runner: RunnerClaudeHeadless, Provider: ProviderClaude, ProviderSession: "nope"}
		assert.Error(t, sess.check())
	})
	t.Run("headless session without a provider session", func(t *testing.T) {
		sess := &Session{Version: 3, Kind: SessionRunner, RunnerSessionID: "rn-3f2a9c1e", Runner: RunnerClaudeHeadless, Provider: ProviderClaude}
		assert.Error(t, sess.check())
	})
}

func TestIsUUID(t *testing.T) {
	t.Run("accepts the 8-4-4-4-12 hex form", func(t *testing.T) {
		assert.True(t, isUUID("0b9f2c1e-5d7a-4c3b-8e21-9a6f4d2b7c10"))
	})
	t.Run("accepts upper-case hex", func(t *testing.T) {
		assert.True(t, isUUID("0B9F2C1E-5D7A-4C3B-8E21-9A6F4D2B7C10"))
	})
	t.Run("rejects a short id", func(t *testing.T) {
		assert.False(t, isUUID("fe9beab7"))
	})
	t.Run("rejects a uuid with trailing characters", func(t *testing.T) {
		assert.False(t, isUUID("0b9f2c1e-5d7a-4c3b-8e21-9a6f4d2b7c10a"))
	})
	t.Run("rejects a dash in another place", func(t *testing.T) {
		assert.False(t, isUUID("0b9f2c1e5-d7a-4c3b-8e21-9a6f4d2b7c10"))
	})
	t.Run("rejects a non-hex digit", func(t *testing.T) {
		assert.False(t, isUUID("0b9f2c1g-5d7a-4c3b-8e21-9a6f4d2b7c10"))
	})
}

func TestSession_Ref(t *testing.T) {
	t.Run("a version 1 claude record names its claude session", func(t *testing.T) {
		sess := Session{Version: 1, Kind: SessionClaude, ClaudeSessionID: "e8cdf5d8"}
		assert.Equal(t, Ref{Provider: ProviderClaude, ID: "e8cdf5d8"}, sess.Ref())
	})
	t.Run("a version 2 runner record names its runner session", func(t *testing.T) {
		sess := Session{Version: 2, Kind: SessionRunner, RunnerSessionID: "rn-3f2a9c1e"}
		assert.Equal(t, Ref{Provider: ProviderWS, ID: "rn-3f2a9c1e"}, sess.Ref())
	})
	t.Run("a version 3 record uses its provider fields", func(t *testing.T) {
		sess := Session{Version: 3, Kind: SessionRunner, RunnerSessionID: "rn-3f2a9c1e", Provider: ProviderClaude, ProviderSession: "0b9f2c1e-5d7a-4c3b-8e21-9a6f4d2b7c10"}
		assert.Equal(t, Ref{Provider: ProviderClaude, ID: "0b9f2c1e-5d7a-4c3b-8e21-9a6f4d2b7c10"}, sess.Ref())
	})
}

func TestStore_RecordAgentSession(t *testing.T) {
	t.Parallel()
	t.Run("writes a version 3 background record with every field, 0600", func(t *testing.T) {
		t.Parallel()
		s := newTestStore(t, nil, nil)
		putWorkspace(t, s, "x", testNow())
		a := AgentSession{
			Kind: SessionClaude, ClaudeSessionID: "fe9beab7", Runner: RunnerClaudeBG,
			Ref:          Ref{Provider: ProviderClaude, ID: "fe9beab7"},
			Conversation: "fe9beab7-022a-4e0f-875a-b183ded4c257", ConfigDir: "/cfg/state/x/claude",
		}
		require.NoError(t, s.RecordAgentSession("x", a))
		var got Session
		_, err := toml.DecodeFile(testSessionPath(s, "x"), &got)
		require.NoError(t, err)
		assert.Equal(t, Session{
			Version: 3, Kind: SessionClaude, ClaudeSessionID: "fe9beab7", StartedAt: testNow(),
			Provider: ProviderClaude, ProviderSession: "fe9beab7", Runner: RunnerClaudeBG,
			Conversation: "fe9beab7-022a-4e0f-875a-b183ded4c257", ConfigDir: "/cfg/state/x/claude",
		}, got)
		info, err := os.Stat(testSessionPath(s, "x"))
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	})
	t.Run("writes a headless record that reads back", func(t *testing.T) {
		t.Parallel()
		s := newTestStore(t, nil, nil)
		putWorkspace(t, s, "x", testNow())
		a := AgentSession{
			Kind: SessionRunner, RunnerSessionID: "rn-3f2a9c1e", Runner: RunnerClaudeHeadless,
			Ref:          Ref{Provider: ProviderClaude, ID: "0b9f2c1e-5d7a-4c3b-8e21-9a6f4d2b7c10"},
			Conversation: "0b9f2c1e-5d7a-4c3b-8e21-9a6f4d2b7c10",
		}
		require.NoError(t, s.RecordAgentSession("x", a))
		got, err := s.Session("x")
		require.NoError(t, err)
		assert.Equal(t, Session{
			Version: 3, Kind: SessionRunner, RunnerSessionID: "rn-3f2a9c1e", StartedAt: testNow(),
			Provider: ProviderClaude, ProviderSession: "0b9f2c1e-5d7a-4c3b-8e21-9a6f4d2b7c10",
			Runner: RunnerClaudeHeadless, Conversation: "0b9f2c1e-5d7a-4c3b-8e21-9a6f4d2b7c10",
		}, got)
	})
	t.Run("refuses a record it couldn't read back", func(t *testing.T) {
		t.Parallel()
		s := newTestStore(t, nil, nil)
		putWorkspace(t, s, "x", testNow())
		err := s.RecordAgentSession("x", AgentSession{Kind: SessionClaude, Runner: RunnerClaudeBG})
		require.Error(t, err)
		_, readErr := s.Session("x")
		assert.ErrorIs(t, readErr, ErrNoSession)
	})
	t.Run("an invalid id", func(t *testing.T) {
		t.Parallel()
		err := newTestStore(t, nil, nil).RecordAgentSession("..", AgentSession{Kind: SessionShell})
		assert.ErrorIs(t, err, ErrNotFound)
	})
}

func TestStore_RecordRunnerSession(t *testing.T) {
	t.Parallel()
	t.Run("writes version 2 with the runner id and start time", func(t *testing.T) {
		t.Parallel()
		s := newTestStore(t, nil, nil)
		putWorkspace(t, s, "x", testNow())
		require.NoError(t, s.RecordRunnerSession("x", "rn-3f2a9c1e"))
		var got Session
		_, err := toml.DecodeFile(testSessionPath(s, "x"), &got)
		require.NoError(t, err)
		assert.Equal(t, Session{Version: 2, Kind: SessionRunner, RunnerSessionID: "rn-3f2a9c1e", StartedAt: testNow()}, got)
	})
	t.Run("an invalid id", func(t *testing.T) {
		t.Parallel()
		err := newTestStore(t, nil, nil).RecordRunnerSession("..", "rn-3f2a9c1e")
		assert.ErrorIs(t, err, ErrNotFound)
	})
}

// testSessionPath is where the file store keeps workspace id's record.
func testSessionPath(s *Store, id string) string {
	return filepath.Join(s.stateOf(id), "session")
}
