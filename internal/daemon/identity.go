package daemon

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync"

	"github.com/bobcob7/workspaces/internal/mailapi"
	"github.com/bobcob7/workspaces/internal/mailsvc"
	"github.com/bobcob7/workspaces/internal/peerid"
)

// Session is a process the daemon itself started for a workspace: a headless
// claude (own process group, so PGID is its pid) or a ws runner. A request from
// inside it is bound to Workspace (design §4.10).
type Session struct {
	Workspace string
	PID       int
	PGID      int
}

// Limits of the socket (design §4.10).
const (
	// maxMailInFlightPerPID bounds the mail requests one peer process may have
	// open at once, long-polls included.
	maxMailInFlightPerPID = 16
	// maxLineageDepth bounds the walk up a process's ancestors.
	maxLineageDepth = 64
)

// peer is the process that opened a connection, as read when it was accepted.
type peer struct {
	pid   int
	start int64
	// unreadable: the peer exists but could not be read.
	unreadable bool
}

type peerKey struct{}

func withPeer(ctx context.Context, p peer) context.Context {
	return context.WithValue(ctx, peerKey{}, p)
}

func peerOf(ctx context.Context) peer {
	p, _ := ctx.Value(peerKey{}).(peer)
	return p
}

// connContext is http.Server.ConnContext: it records who connected, once, when
// the connection is accepted. Where the platform has no peer pid (Windows,
// peerid.ErrUnsupported) nothing is recorded and the connection is unbound.
// Anywhere else a peer that can't be read (it already exited, its pid is
// gone) is recorded as unreadable and its requests are refused: a process
// that sends and exits at once must not be taken for the unbound person.
func connContext(ctx context.Context, conn net.Conn) context.Context {
	pid, err := peerid.PeerPID(conn)
	if errors.Is(err, peerid.ErrUnsupported) {
		return ctx
	}
	if err != nil || pid <= 0 {
		return withPeer(ctx, peer{unreadable: true})
	}
	proc, err := peerid.Lookup(pid)
	if errors.Is(err, peerid.ErrUnsupported) {
		return ctx
	}
	if err != nil || proc.Start == 0 {
		return withPeer(ctx, peer{pid: pid, unreadable: true})
	}
	return withPeer(ctx, peer{pid: pid, start: proc.Start})
}

// identityResolver turns a request and its claim into an Identity.
//
// Honest limit (ADR 0096, security note): the binding is "a guardrail against
// mistakes and against a child under the strict policy, not a boundary against
// arbitrary code of the same OS user (it can connect to the socket, detach
// from its process group and claim an unbound identity, or read files the
// policy does not deny) ... Not isolated at all on Windows, where the socket
// has no peer pid." Any process in the session's own tree, including the shell
// of claude's Bash tool (its own session and group), acts as that session. A
// process that detaches (a double fork that reparents it to init) is unbound
// and may claim any workspace that has no daemon-held session.
type identityResolver struct {
	sessions func() []Session
	lookup   func(pid int) (peerid.Proc, error)
}

// errUnidentified is the refusal of a connection whose process can't be vouched
// for: unlike no peer pid at all (Windows), that is not "unbound".
var errUnidentified = mailapi.Errorf(mailapi.CodeCallerMismatch, "the process that opened this connection can't be identified (it may have exited); retry the request while it is running")

// identity is the MailIdentityFunc of a daemon that binds callers: the peer
// pid of the request's connection is looked up, checked against the pid's start
// time (a reused pid is not the process that connected), and matched against
// the sessions the daemon started. A peer that was recorded but can't be
// vouched for is refused; a connection with no record is unbound.
func (ir *identityResolver) identity(r *http.Request, claim mailapi.Caller) (mailsvc.Identity, error) {
	p := peerOf(r.Context())
	if p.unreadable {
		return mailsvc.Identity{}, errUnidentified
	}
	if p.pid <= 0 {
		return resolve(nil, ir.sessions(), claim)
	}
	lineage := ir.lineage(p)
	if lineage == nil {
		return mailsvc.Identity{}, errUnidentified
	}
	return resolve(lineage, ir.sessions(), claim)
}

// lineage is the process and its ancestors, nearest first, up to pid 1 (or the
// first process with no parent), or nil when the process can't be vouched for:
// unread, gone, its pid reused, an ancestor that can't be read, or a chain
// deeper than maxLineageDepth. Every failure is a refusal, never a shorter
// chain: a truncated lineage would turn a session's process into an unbound one.
func (ir *identityResolver) lineage(p peer) []peerid.Proc {
	if p.pid <= 0 || p.start == 0 {
		return nil
	}
	proc, err := ir.lookup(p.pid)
	if err != nil || proc.Start != p.start {
		return nil
	}
	out := []peerid.Proc{proc}
	for next := proc.PPID; next > 0; next = out[len(out)-1].PPID {
		if len(out) >= maxLineageDepth {
			return nil
		}
		parent, err := ir.lookup(next)
		if err != nil {
			return nil
		}
		out = append(out, parent)
		if parent.PID == 1 {
			break
		}
	}
	return out
}

// bound is the workspace of the session that lineage[0] belongs to, or "". A
// process belongs to a session when it is the session's process, is in its
// process group, or descends from the session's process: claude's Bash tool
// runs its shell in a session and group of its own (setsid), so the parent
// chain, not the session id, is what ties it to the claude it belongs to. A
// process that detaches (a double fork that reparents it to init) is no longer
// a descendant and is unbound. This is not a boundary against same-uid code;
// see identityResolver.
func bound(lineage []peerid.Proc, sessions []Session) string {
	if len(lineage) == 0 {
		return ""
	}
	proc := lineage[0]
	for _, s := range sessions {
		if proc.PID == s.PID || (s.PGID > 0 && proc.PGID == s.PGID) {
			return s.Workspace
		}
		for _, a := range lineage[1:] {
			if a.PID == s.PID {
				return s.Workspace
			}
		}
	}
	return ""
}

// resolve is the rule table of design §4.10: who the caller is, from the
// process lineage of the connection (nil when unknown), the sessions the
// daemon holds and the caller's claim.
func resolve(lineage []peerid.Proc, sessions []Session, claim mailapi.Caller) (mailsvc.Identity, error) {
	ws := bound(lineage, sessions)
	switch claim.Kind {
	case mailapi.KindPerson:
		if ws != "" {
			return mailsvc.Identity{}, mailapi.Errorf(mailapi.CodePersonOnly, "this connection belongs to an agent session; only a person may act as the person")
		}
		return mailsvc.Identity{Kind: mailapi.KindPerson}, nil
	case mailapi.KindAgent:
	default:
		return mailsvc.Identity{}, mailapi.Errorf(mailapi.CodeUsage, "caller kind %q is not agent or person", claim.Kind)
	}
	if ws != "" {
		if claim.Workspace != "" && claim.Workspace != ws {
			return mailsvc.Identity{}, mailapi.Errorf(mailapi.CodeCallerMismatch, "this connection belongs to the session of %q, not %q", ws, claim.Workspace)
		}
		return mailsvc.Identity{Kind: mailapi.KindAgent, Workspace: ws, Bound: true}, nil
	}
	if claim.Workspace == "" {
		return mailsvc.Identity{}, mailapi.Errorf(mailapi.CodeUsage, "an agent caller needs a workspace")
	}
	for _, s := range sessions {
		if s.Workspace == claim.Workspace {
			return mailsvc.Identity{}, mailapi.Errorf(mailapi.CodeCallerMismatch, "%q is a session this daemon runs; only a process of that session may speak as it", claim.Workspace)
		}
	}
	return mailsvc.Identity{Kind: mailapi.KindAgent, Workspace: claim.Workspace}, nil
}

// pidLimiter bounds the requests in flight per peer pid.
type pidLimiter struct {
	max int
	mu  sync.Mutex
	n   map[int]int
}

func newPidLimiter(maxInFlight int) *pidLimiter {
	return &pidLimiter{max: maxInFlight, n: map[int]int{}}
}

// acquire takes one place for pid. When it reports true, release gives it back
// (once). Pid 0 (unknown) is not limited.
func (l *pidLimiter) acquire(pid int) (release func(), ok bool) {
	if pid <= 0 {
		return func() {}, true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.n[pid] >= l.max {
		return nil, false
	}
	l.n[pid]++
	var once sync.Once
	return func() {
		once.Do(func() {
			l.mu.Lock()
			defer l.mu.Unlock()
			l.n[pid]--
			if l.n[pid] <= 0 {
				delete(l.n, pid)
			}
		})
	}, true
}
