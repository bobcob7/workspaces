package daemon

import (
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/mailapi"
	"github.com/bobcob7/workspaces/internal/peerid"
)

func mailCode(t *testing.T, err error) string {
	t.Helper()
	me, ok := errors.AsType[*mailapi.Error](err)
	require.True(t, ok, "not a mail error: %v", err)
	return me.Code
}

func TestResolve(t *testing.T) {
	t.Parallel()
	sessions := []Session{{Workspace: "parent", PID: 100, PGID: 100}, {Workspace: "kid", PID: 200, PGID: 200}}
	inKid := []peerid.Proc{{PID: 210, PPID: 200, PGID: 200, SID: 7}}
	agent := func(ws string) mailapi.Caller { return mailapi.Caller{Kind: mailapi.KindAgent, Workspace: ws} }
	t.Run("bound with an empty claim is the bound workspace", func(t *testing.T) {
		t.Parallel()
		id, err := resolve(inKid, sessions, agent(""))
		require.NoError(t, err)
		assert.Equal(t, "kid", id.Workspace)
		assert.True(t, id.Bound)
		assert.Equal(t, mailapi.KindAgent, id.Kind)
	})
	t.Run("bound with an equal claim is the bound workspace", func(t *testing.T) {
		t.Parallel()
		id, err := resolve(inKid, sessions, agent("kid"))
		require.NoError(t, err)
		assert.Equal(t, "kid", id.Workspace)
		assert.True(t, id.Bound)
	})
	t.Run("bound with another claim is caller_mismatch", func(t *testing.T) {
		t.Parallel()
		_, err := resolve(inKid, sessions, agent("parent"))
		require.Error(t, err)
		assert.Equal(t, mailapi.CodeCallerMismatch, mailCode(t, err))
	})
	t.Run("unbound claiming a daemon-held workspace is caller_mismatch", func(t *testing.T) {
		t.Parallel()
		outside := []peerid.Proc{{PID: 900, PPID: 1, PGID: 900, SID: 900}}
		_, err := resolve(outside, sessions, agent("kid"))
		require.Error(t, err)
		assert.Equal(t, mailapi.CodeCallerMismatch, mailCode(t, err))
	})
	t.Run("unbound claiming a workspace that is not held is accepted and not bound", func(t *testing.T) {
		t.Parallel()
		id, err := resolve(nil, sessions, agent("bg-child"))
		require.NoError(t, err)
		assert.Equal(t, "bg-child", id.Workspace)
		assert.False(t, id.Bound)
	})
	t.Run("unbound agent with no claim is usage", func(t *testing.T) {
		t.Parallel()
		_, err := resolve(nil, sessions, agent(""))
		require.Error(t, err)
		assert.Equal(t, mailapi.CodeUsage, mailCode(t, err))
	})
	t.Run("a bound person is person_only", func(t *testing.T) {
		t.Parallel()
		_, err := resolve(inKid, sessions, mailapi.Caller{Kind: mailapi.KindPerson})
		require.Error(t, err)
		assert.Equal(t, mailapi.CodePersonOnly, mailCode(t, err))
	})
	t.Run("an unbound person with no claim is the person", func(t *testing.T) {
		t.Parallel()
		id, err := resolve(nil, sessions, mailapi.Caller{Kind: mailapi.KindPerson})
		require.NoError(t, err)
		assert.Equal(t, mailapi.KindPerson, id.Kind)
		assert.False(t, id.Bound)
		assert.Empty(t, id.Workspace)
	})
	t.Run("an unknown kind is usage", func(t *testing.T) {
		t.Parallel()
		_, err := resolve(nil, sessions, mailapi.Caller{Kind: "root"})
		require.Error(t, err)
		assert.Equal(t, mailapi.CodeUsage, mailCode(t, err))
	})
	t.Run("a descendant in the same session as the session's process is bound", func(t *testing.T) {
		t.Parallel()
		// kid's bash moved to a group of its own (setpgid) but kept the session.
		lineage := []peerid.Proc{{PID: 300, PPID: 210, PGID: 300, SID: 7}, {PID: 210, PPID: 200, PGID: 200, SID: 7}, {PID: 200, PPID: 1, PGID: 200, SID: 7}}
		id, err := resolve(lineage, sessions, agent(""))
		require.NoError(t, err)
		assert.Equal(t, "kid", id.Workspace)
		assert.True(t, id.Bound)
	})
	t.Run("a descendant that called setsid (a Bash tool shell) is still bound", func(t *testing.T) {
		t.Parallel()
		lineage := []peerid.Proc{{PID: 300, PPID: 210, PGID: 300, SID: 300}, {PID: 210, PPID: 200, PGID: 200, SID: 7}, {PID: 200, PPID: 1, PGID: 200, SID: 7}}
		id, err := resolve(lineage, sessions, agent(""))
		require.NoError(t, err)
		assert.Equal(t, "kid", id.Workspace)
		assert.True(t, id.Bound)
	})
	t.Run("a descendant reparented to init is not bound", func(t *testing.T) {
		t.Parallel()
		lineage := []peerid.Proc{{PID: 300, PPID: 1, PGID: 300, SID: 300}, {PID: 1, PPID: 0, PGID: 1, SID: 1}}
		_, err := resolve(lineage, sessions, agent("kid"))
		require.Error(t, err)
		assert.Equal(t, mailapi.CodeCallerMismatch, mailCode(t, err))
	})
	t.Run("an unrelated process is not bound", func(t *testing.T) {
		t.Parallel()
		lineage := []peerid.Proc{{PID: 900, PPID: 800, PGID: 900, SID: 800}, {PID: 800, PPID: 1, PGID: 800, SID: 800}, {PID: 1, PGID: 1, SID: 1}}
		id, err := resolve(lineage, sessions, agent("elsewhere"))
		require.NoError(t, err)
		assert.False(t, id.Bound)
	})
}

func TestIdentityResolver(t *testing.T) {
	t.Parallel()
	sessions := []Session{{Workspace: "kid", PID: 200, PGID: 200}}
	table := map[int]peerid.Proc{
		210: {PID: 210, PPID: 200, PGID: 200, SID: 7, Start: 5000},
		200: {PID: 200, PPID: 1, PGID: 200, SID: 7, Start: 4000},
		1:   {PID: 1, PPID: 0, PGID: 1, SID: 1, Start: 1},
	}
	newResolver := func(t *testing.T) *identityResolver {
		t.Helper()
		return &identityResolver{
			sessions: func() []Session { return sessions },
			lookup: func(pid int) (peerid.Proc, error) {
				p, ok := table[pid]
				if !ok {
					return peerid.Proc{}, errors.New("no such process")
				}
				return p, nil
			},
		}
	}
	connWith := func(pid int, start int64) *http.Request {
		r, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/mail/send", http.NoBody)
		require.NoError(t, err)
		return r.WithContext(withPeer(r.Context(), peer{pid: pid, start: start}))
	}
	t.Run("a process of the session is bound", func(t *testing.T) {
		t.Parallel()
		id, err := newResolver(t).identity(connWith(210, 5000), mailapi.Caller{Kind: mailapi.KindAgent})
		require.NoError(t, err)
		assert.True(t, id.Bound)
		assert.Equal(t, "kid", id.Workspace)
	})
	t.Run("a pid reused by an unrelated process is unbound", func(t *testing.T) {
		t.Parallel()
		// the connection was accepted from a process that started at 4999; the
		// pid now belongs to one that started at 5000.
		_, err := newResolver(t).identity(connWith(210, 4999), mailapi.Caller{Kind: mailapi.KindAgent, Workspace: "kid"})
		require.Error(t, err)
		assert.Equal(t, mailapi.CodeCallerMismatch, mailCode(t, err), "the reused pid must not be bound to the session")
	})
	t.Run("a connection whose start time was not read is refused, whatever it claims", func(t *testing.T) {
		t.Parallel()
		for _, claim := range []mailapi.Caller{{Kind: mailapi.KindPerson}, {Kind: mailapi.KindAgent, Workspace: "elsewhere"}, {Kind: mailapi.KindAgent, Workspace: "kid"}} {
			_, err := newResolver(t).identity(connWith(210, 0), claim)
			require.Error(t, err, claim)
			assert.Equal(t, mailapi.CodeCallerMismatch, mailCode(t, err), claim)
		}
	})
	t.Run("a peer that exited before it could be read is refused, not unbound", func(t *testing.T) {
		t.Parallel()
		// pid 4242 is in no table: Lookup fails, as for a process that is gone.
		for _, claim := range []mailapi.Caller{{Kind: mailapi.KindPerson}, {Kind: mailapi.KindAgent, Workspace: "elsewhere"}} {
			_, err := newResolver(t).identity(connWith(4242, 777), claim)
			require.Error(t, err, claim)
			assert.Equal(t, mailapi.CodeCallerMismatch, mailCode(t, err), claim)
		}
	})
	t.Run("an ancestor that can't be read refuses the request, whatever it claims", func(t *testing.T) {
		t.Parallel()
		r := newResolver(t)
		inner := r.lookup
		r.lookup = func(pid int) (peerid.Proc, error) {
			if pid == 200 {
				return peerid.Proc{}, errors.New("permission denied")
			}
			return inner(pid)
		}
		for _, claim := range []mailapi.Caller{{Kind: mailapi.KindPerson}, {Kind: mailapi.KindAgent, Workspace: "elsewhere"}} {
			_, err := r.identity(connWith(210, 5000), claim)
			require.Error(t, err, claim)
			assert.Equal(t, mailapi.CodeCallerMismatch, mailCode(t, err), claim)
		}
	})
	t.Run("an ancestry deeper than the bound is refused", func(t *testing.T) {
		t.Parallel()
		r := newResolver(t)
		r.lookup = func(pid int) (peerid.Proc, error) {
			return peerid.Proc{PID: pid, PPID: pid + 1, PGID: pid, SID: pid, Start: 9}, nil
		}
		_, err := r.identity(connWith(5000, 9), mailapi.Caller{Kind: mailapi.KindPerson})
		require.Error(t, err)
		assert.Equal(t, mailapi.CodeCallerMismatch, mailCode(t, err))
	})
	t.Run("a connection marked unreadable is refused", func(t *testing.T) {
		t.Parallel()
		r, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "/", http.NoBody)
		require.NoError(t, err)
		r = r.WithContext(withPeer(r.Context(), peer{unreadable: true}))
		_, err = newResolver(t).identity(r, mailapi.Caller{Kind: mailapi.KindPerson})
		require.Error(t, err)
		assert.Equal(t, mailapi.CodeCallerMismatch, mailCode(t, err))
	})
	t.Run("a connection with no peer pid on a platform without one is unbound", func(t *testing.T) {
		t.Parallel()
		id, err := newResolver(t).identity(connWith(0, 0), mailapi.Caller{Kind: mailapi.KindAgent, Workspace: "elsewhere"})
		require.NoError(t, err)
		assert.False(t, id.Bound)
	})
	t.Run("a request with no connection record is unbound", func(t *testing.T) {
		t.Parallel()
		r, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "/", http.NoBody)
		require.NoError(t, err)
		id, err := newResolver(t).identity(r, mailapi.Caller{Kind: mailapi.KindPerson})
		require.NoError(t, err)
		assert.False(t, id.Bound)
	})
}

func TestPidLimiter(t *testing.T) {
	t.Parallel()
	t.Run("the 17th request of one pid is refused until one ends", func(t *testing.T) {
		t.Parallel()
		l := newPidLimiter(16)
		var releases []func()
		for range 16 {
			release, ok := l.acquire(42)
			require.True(t, ok)
			releases = append(releases, release)
		}
		_, ok := l.acquire(42)
		assert.False(t, ok)
		other, ok := l.acquire(43)
		assert.True(t, ok, "another pid has its own budget")
		other()
		releases[0]()
		releases[0]() // a second release changes nothing
		_, ok = l.acquire(42)
		assert.True(t, ok)
		_, ok = l.acquire(42)
		assert.False(t, ok, "a double release must not free two places")
	})
	t.Run("pid 0 is never limited", func(t *testing.T) {
		t.Parallel()
		l := newPidLimiter(1)
		for range 5 {
			_, ok := l.acquire(0)
			assert.True(t, ok)
		}
	})
}
