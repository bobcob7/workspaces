package mqttbroker

import (
	"net"
	"testing"

	mqtt "github.com/mochi-mqtt/server/v2"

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
	go func() { _, _ = net.Conn(client).Read(make([]byte, 1<<16)) }()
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

// Track records a connection the way an earlier version did, with no takeover.
func (b *Broker) Track(t *testing.T, cn string) *Attempt {
	t.Helper()
	a := b.newAttempt(t, cn)
	b.track(a.Client, peerFor(cn))
	return a
}

// Open reports whether the attempt's connection is still open.
func (a *Attempt) Open() bool { return !a.Client.Closed() }

// SetQueueSize sets the capacity of the queue of each later Subscribe.
func (b *Broker) SetQueueSize(n int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.queueSize = n
}

// Workers is how many subscription goroutines are running.
func (b *Broker) Workers() int { return int(b.workers.Load()) }
