package mqttbroker

import (
	"net"
	"testing"

	mqtt "github.com/mochi-mqtt/server/v2"
	"github.com/mochi-mqtt/server/v2/packets"

	"github.com/bobcob7/workspaces/internal/envproto"
)

// Attempt is a connection attempt that has passed the authentication hook but
// not yet received its CONNACK.
type Attempt struct {
	b      *Broker
	Client *mqtt.Client
}

func (b *Broker) newAttempt(t *testing.T, cn string) *Attempt {
	t.Helper()
	b.mu.Lock()
	srv := b.srv
	b.mu.Unlock()
	server, client := net.Pipe()
	t.Cleanup(func() { _ = server.Close(); _ = client.Close() })
	go func() { _, _ = client.Read(make([]byte, 1<<16)) }()
	return &Attempt{b: b, Client: srv.NewClient(server, "agents", cn, false)}
}

func peerFor(cn string) envproto.Peer {
	return envproto.Peer{CN: cn, ClientID: cn, Serial: "s-" + cn}
}

// Authenticate runs what OnConnectAuthenticate does for a client whose
// certificate CN is cn, after the rules pass.
func (b *Broker) Authenticate(t *testing.T, cn string) *Attempt {
	t.Helper()
	a := b.newAttempt(t, cn)
	b.admit(a.Client, peerFor(cn))
	return a
}

// Track records a connection with no takeover, as if it had connected earlier.
func (b *Broker) Track(t *testing.T, cn string) *Attempt {
	t.Helper()
	a := b.newAttempt(t, cn)
	b.mu.Lock()
	defer b.mu.Unlock()
	b.live[a.Client] = &session{peer: peerFor(cn), gone: make(chan struct{})}
	return a
}

// Session reports whether a connection with certificate CN cn is tracked and
// whether it is past CONNACK.
func (b *Broker) Session(cn string) (tracked, established bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, s := range b.live {
		if s.peer.CN == cn {
			return true, s.established
		}
	}
	return false, false
}

func (a *Attempt) hook() *hook {
	a.b.mu.Lock()
	defer a.b.mu.Unlock()
	return &hook{b: a.b, srv: a.b.srv}
}

// BeforeConnack runs the hook mochi calls just before it registers the client.
func (a *Attempt) BeforeConnack() { a.hook().OnSessionEstablish(a.Client, packets.Packet{}) }

// Established runs the hook mochi calls after CONNACK.
func (a *Attempt) Established() { a.hook().OnSessionEstablished(a.Client, packets.Packet{}) }

// Register does what mochi does after BeforeConnack: it files the client
// under its id.
func (a *Attempt) Register() { a.hook().srv.Clients.Add(a.Client) }

// Registered reports whether the server's client table holds the attempt's
// client under the attempt's CN.
func (a *Attempt) Registered(cn string) bool {
	cur, ok := a.hook().srv.Clients.Get(cn)
	return ok && cur == a.Client
}

// Supersede marks the attempt's session as replaced by a newer connection,
// without closing it.
func (a *Attempt) Supersede() {
	a.b.mu.Lock()
	defer a.b.mu.Unlock()
	a.b.live[a.Client].superseded = true
}

// Open reports whether the attempt's connection is still open.
func (a *Attempt) Open() bool { return !a.Client.Closed() }

// SetQueueSize sets the capacity of the queue of each later Subscribe.
func (b *Broker) SetQueueSize(n int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.queueSize = n
}

// Dropped is how many messages the queues of the live subscriptions dropped.
func (b *Broker) Dropped() (n uint64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for sub := range b.subs {
		n += sub.dropped.Load()
	}
	return n
}

// Workers is how many subscription goroutines are running.
func (b *Broker) Workers() int { return int(b.workers.Load()) }

// OnSubscribeChecked makes Subscribe call fn after it has seen the broker
// running and before it registers the subscription.
func (b *Broker) OnSubscribeChecked(fn func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.afterRunning = fn
}
