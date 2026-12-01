// Package mqttbroker embeds an MQTT 5 broker, mochi-mqtt/server, in the ws
// daemon (ADR 0074). One mTLS listener serves the agents; the controller is
// the module's in-process client. The broker knows nothing about topics: it
// asks envproto.Rules.
package mqttbroker

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	mqtt "github.com/mochi-mqtt/server/v2"
	"github.com/mochi-mqtt/server/v2/listeners"
	"github.com/mochi-mqtt/server/v2/packets"

	"github.com/bobcob7/workspaces/internal/envproto"
)

const (
	listenerID = "agents"
	// controllerID is the client id of the in-process controller.
	controllerID = "ws-controller"
	// maxPacketSlack is room for a topic and properties around a request body.
	maxPacketSlack = 16 << 10
	// maxClientWritesPending is how many packets the broker queues for a
	// client that doesn't read before it drops QoS 0 messages (about 4 MiB of
	// 16 KiB terminal chunks). mochi's default, 8192, is 128 MiB.
	maxClientWritesPending = 256
	// maxSessionExpiry caps the session expiry a client may ask for.
	maxSessionExpiry = 10 * 60
	// subscriptionQueue is how many messages a subscription holds for its
	// handler. On overflow the oldest message is dropped; see Subscribe.
	subscriptionQueue = 1024
	// takeOverWait bounds how long a new connection waits for the old one of
	// the same environment to finish.
	takeOverWait = 2 * time.Second
)

var (
	errNotRunning       = errors.New("mqttbroker: not running")
	errAlreadyStarted   = errors.New("mqttbroker: already started")
	errNoTLSConfig      = errors.New("mqttbroker: no TLS config")
	errWillRefused      = errors.New("will topic not allowed")
	errNoClientIdentity = errors.New("no client identity")
)

// Broker is the embedded MQTT broker. The zero value isn't usable; call New.
type Broker struct {
	log *slog.Logger

	mu      sync.Mutex
	started bool
	srv     *mqtt.Server
	ctl     *mqtt.Client
	rules   envproto.Rules
	live    map[*mqtt.Client]*session
	nextSub int
	subs    map[*subscription]struct{}
	// queueSize is the capacity of a new subscription's queue.
	queueSize int
	// workers counts running subscription goroutines.
	workers atomic.Int64
	// running lets Close wait for the handlers a stopped subscription was still in.
	handlers sync.WaitGroup
	// afterRunning, set only by tests, runs in Subscribe between its check that
	// the broker is running and its registration of the subscription.
	afterRunning func()
}

// session is one live connection: who it is and when it is gone.
type session struct {
	peer envproto.Peer
	gone chan struct{}
	// established is true once mochi has sent CONNACK. From then on mochi
	// always calls OnDisconnect, which closes gone. Before that it doesn't: a
	// failed CONNACK or resend returns without a hook, so such a session ends
	// with its client closed and is pruned instead.
	established bool
	// superseded is true once a newer connection with the same CN was admitted.
	superseded bool
	// replaced are the older connections of the same CN this session took over.
	// They are gone from b.live (admit closed them, so they were pruned), but
	// their goroutines may still reach mochi's hooks; see isReplacedLocked.
	// The list moves on to the next session that takes this one over.
	replaced []*mqtt.Client
}

// New returns a broker that isn't started.
func New(log *slog.Logger) *Broker {
	return &Broker{
		log:       log,
		live:      map[*mqtt.Client]*session{},
		subs:      map[*subscription]struct{}{},
		queueSize: subscriptionQueue,
	}
}

// Start listens on addr with tlsConfig and serves until Close. It returns the
// address it is bound to.
func (b *Broker) Start(ctx context.Context, addr string, tlsConfig *tls.Config, rules envproto.Rules) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if tlsConfig == nil {
		return "", errNoTLSConfig
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.started {
		return "", errAlreadyStarted
	}
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", addr)
	if err != nil {
		return "", fmt.Errorf("listen %s: %w", addr, err)
	}
	caps := mqtt.NewDefaultServerCapabilities()
	caps.MaximumPacketSize = envproto.MaxRequestBytes + maxPacketSlack
	caps.MaximumClientWritesPending = maxClientWritesPending
	caps.MaximumSessionExpiryInterval = maxSessionExpiry
	srv := mqtt.New(&mqtt.Options{Capabilities: caps, InlineClient: true, Logger: b.log})
	b.srv, b.rules = srv, rules
	if err := srv.AddHook(&hook{b: b, srv: srv}, nil); err != nil {
		_ = ln.Close()
		return "", fmt.Errorf("add hook: %w", err)
	}
	tlsLn := tls.NewListener(ln, tlsConfig)
	if err := srv.AddListener(listeners.NewNet(listenerID, tlsLn)); err != nil {
		_ = ln.Close()
		return "", fmt.Errorf("add listener: %w", err)
	}
	if err := srv.Serve(); err != nil {
		_ = ln.Close()
		return "", fmt.Errorf("serve: %w", err)
	}
	ctl := srv.NewClient(nil, "inline", controllerID, true)
	ctl.Properties.ProtocolVersion = 5
	b.ctl, b.started = ctl, true
	return ln.Addr().String(), nil
}

// running returns the server and controller client, or errNotRunning.
func (b *Broker) running() (*mqtt.Server, *mqtt.Client, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.started {
		return nil, nil, errNotRunning
	}
	return b.srv, b.ctl, nil
}

// Publish publishes as the controller: no ACL check. Response Topic,
// Correlation Data, Message Expiry and Retain are kept.
func (b *Broker) Publish(ctx context.Context, msg envproto.Message) error { //nolint:gocritic // hugeParam: the envproto.Message value is the fixed API.
	if err := ctx.Err(); err != nil {
		return err
	}
	srv, ctl, err := b.running()
	if err != nil {
		return err
	}
	pk := packets.Packet{
		FixedHeader: packets.FixedHeader{Type: packets.Publish, Qos: msg.QoS, Retain: msg.Retain},
		TopicName:   msg.Topic,
		Payload:     msg.Payload,
		PacketID:    uint16(msg.QoS),
		Properties: packets.Properties{
			ResponseTopic:         msg.ResponseTopic,
			CorrelationData:       msg.CorrelationData,
			MessageExpiryInterval: expirySeconds(msg.Expiry),
		},
	}
	if err := srv.InjectPacket(ctl, pk); err != nil {
		return fmt.Errorf("publish %s: %w", msg.Topic, err)
	}
	return nil
}

// Subscribe subscribes the controller to filter, retained messages first.
// The returned func unsubscribes.
//
// mochi calls a subscription handler on the publishing client's read
// goroutine, so a slow fn would stall that client's reads until its keep-alive
// expired. Messages therefore go to a queue of subscriptionQueue messages that
// a goroutine of its own drains into fn, in the order they arrived. When the
// queue is full the oldest message is dropped, because the newest state
// (status, snapshot) supersedes it, and the drops are counted and logged: the
// first one, then every 1000th. The goroutine ends on unsubscribe or Close;
// messages still queued then are discarded, and a call of fn already running
// is not waited for, so fn may itself unsubscribe.
func (b *Broker) Subscribe(ctx context.Context, filter string, fn func(envproto.Message)) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	srv, _, err := b.running()
	if err != nil {
		return nil, err
	}
	if b.afterRunning != nil {
		b.afterRunning()
	}
	b.mu.Lock()
	// Close may have run since running(); only a broker still serving srv may
	// take the subscription, or its worker would outlive the Close.
	if !b.started || b.srv != srv {
		b.mu.Unlock()
		return nil, errNotRunning
	}
	b.nextSub++
	id := b.nextSub
	sub := newSubscription(filter, b.queueSize, b.log)
	b.subs[sub] = struct{}{}
	b.workers.Add(1)
	b.handlers.Add(1)
	go func() {
		defer b.handlers.Done()
		defer b.workers.Add(-1)
		sub.run(fn)
	}()
	b.mu.Unlock()
	handler := func(_ *mqtt.Client, _ packets.Subscription, pk packets.Packet) { sub.enqueue(messageOf(&pk)) }
	if err := srv.Subscribe(filter, id, handler); err != nil {
		b.release(sub)
		return nil, fmt.Errorf("subscribe %s: %w", filter, err)
	}
	return func() {
		_ = srv.Unsubscribe(filter, id)
		b.release(sub)
	}, nil
}

// release stops sub and forgets it.
func (b *Broker) release(sub *subscription) {
	sub.stop()
	b.mu.Lock()
	delete(b.subs, sub)
	b.mu.Unlock()
}

// subscription is a bounded queue between mochi's delivery and a handler.
type subscription struct {
	filter  string
	log     *slog.Logger
	queue   chan envproto.Message
	done    chan struct{}
	dropped atomic.Uint64

	mu      sync.Mutex // serializes enqueue and stop
	stopped bool
}

func newSubscription(filter string, size int, log *slog.Logger) *subscription {
	return &subscription{
		filter: filter,
		log:    log,
		queue:  make(chan envproto.Message, max(size, 1)),
		done:   make(chan struct{}),
	}
}

// enqueue adds msg, dropping the oldest queued message when the queue is full.
// It never blocks.
func (s *subscription) enqueue(msg envproto.Message) { //nolint:gocritic // hugeParam: the envproto.Message value is the fixed API.
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		return
	}
	for {
		select {
		case s.queue <- msg:
			return
		default:
		}
		select {
		case <-s.queue:
			if n := s.dropped.Add(1); n == 1 || n%1000 == 0 {
				s.log.Warn("subscription queue full, dropped the oldest message", "filter", s.filter, "dropped", n)
			}
		default:
		}
	}
}

// run calls fn for each queued message until stop.
func (s *subscription) run(fn func(envproto.Message)) {
	for {
		select {
		case <-s.done:
			return
		case msg := <-s.queue:
			select {
			case <-s.done:
				return
			default:
			}
			fn(msg)
		}
	}
}

// stop ends run and discards what is queued.
func (s *subscription) stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.stopped {
		s.stopped = true
		close(s.done)
	}
}

// Clients lists the connected peers, ClientID set.
func (b *Broker) Clients() []envproto.Peer {
	b.mu.Lock()
	defer b.mu.Unlock()
	live := b.liveLocked()
	peers := make([]envproto.Peer, 0, len(live))
	for _, s := range live {
		peers = append(peers, s.peer)
	}
	return peers
}

// Disconnect drops every client whose certificate has serial, publishing its
// will, and returns how many.
func (b *Broker) Disconnect(serial string) int {
	b.mu.Lock()
	srv := b.srv
	var matched []*mqtt.Client
	for cl, s := range b.liveLocked() {
		if s.peer.Serial == serial {
			matched = append(matched, cl)
		}
	}
	b.mu.Unlock()
	for _, cl := range matched {
		_ = srv.DisconnectClient(cl, packets.ErrAdministrativeAction)
	}
	return len(matched)
}

// Close stops the listener and every connection, and resets the broker so
// Start can run again. It is safe to call twice.
func (b *Broker) Close() error {
	b.mu.Lock()
	srv := b.srv
	b.started = false
	b.srv, b.ctl = nil, nil
	b.live = map[*mqtt.Client]*session{}
	subs := b.subs
	b.subs = map[*subscription]struct{}{}
	b.mu.Unlock()
	for sub := range subs {
		sub.stop()
	}
	var err error
	if srv != nil {
		err = srv.Close()
	}
	// A handler mid-call outlives sub.stop; Close returns only once none runs,
	// so a caller can tear down what the handlers write to. Handlers must not call Close.
	b.handlers.Wait()
	return err
}

// messageOf maps a delivered packet to an envproto.Message.
func messageOf(pk *packets.Packet) envproto.Message {
	return envproto.Message{
		Topic:           pk.TopicName,
		Payload:         bytes.Clone(pk.Payload),
		QoS:             pk.FixedHeader.Qos,
		Retain:          pk.FixedHeader.Retain,
		ResponseTopic:   pk.Properties.ResponseTopic,
		CorrelationData: bytes.Clone(pk.Properties.CorrelationData),
		Expiry:          time.Duration(pk.Properties.MessageExpiryInterval) * time.Second,
	}
}

// liveLocked is the only reader of b.live that lists or searches it: it first
// forgets the connections that ended before CONNACK, which mochi never reports
// to OnDisconnect. b.mu must be held.
func (b *Broker) liveLocked() map[*mqtt.Client]*session {
	b.pruneLocked()
	return b.live
}

// pruneLocked forgets the connections that closed before CONNACK. A session
// past CONNACK is never pruned, even with its client closed: mochi always
// calls OnDisconnect for it, and that is what forgets it. b.mu must be held.
func (b *Broker) pruneLocked() {
	for cl, s := range b.live {
		if !s.established && cl.Closed() {
			delete(b.live, cl)
			close(s.gone)
			b.forgetRegistered(cl)
		}
	}
}

// forgetRegistered removes cl from the server's client table when mochi filed
// it there before its CONNACK failed. b.mu must be held.
func (b *Broker) forgetRegistered(cl *mqtt.Client) {
	if b.srv == nil {
		return
	}
	if current, ok := b.srv.Clients.Get(cl.ID); ok && current == cl {
		b.srv.UnsubscribeClient(cl)
		b.srv.Clients.Delete(cl.ID)
	}
}

// supersededID is the id under which mochi files a connection that a newer one
// of the same CN has replaced, so the table entry of the newer one stays.
func (b *Broker) supersededID(cl *mqtt.Client) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.isReplacedLocked(cl) {
		b.nextSub++
		return fmt.Sprintf("%s#superseded-%d", cl.ID, b.nextSub)
	}
	return ""
}

// isReplacedLocked reports whether a newer connection of cl's CN was admitted
// after cl. b.mu must be held.
func (b *Broker) isReplacedLocked(cl *mqtt.Client) bool {
	if s, ok := b.live[cl]; ok && s.superseded {
		return true
	}
	for _, s := range b.live {
		if slices.Contains(s.replaced, cl) {
			return true
		}
	}
	return false
}

// establish marks a connection as past CONNACK and reports whether a newer
// connection of the same CN replaced it meanwhile.
func (b *Broker) establish(cl *mqtt.Client) (superseded bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if s, ok := b.live[cl]; ok {
		s.established = true
	}
	return b.isReplacedLocked(cl)
}

// untrack forgets a connection and wakes whoever waits for it.
func (b *Broker) untrack(cl *mqtt.Client) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if s, ok := b.live[cl]; ok {
		delete(b.live, cl)
		close(s.gone)
	}
}

// peerOf is the peer of a connection. A client the broker no longer tracks
// still holds a session (deliveries to it are ACL-checked), and its client
// id is its certificate's CN.
func (b *Broker) peerOf(cl *mqtt.Client) envproto.Peer {
	b.mu.Lock()
	defer b.mu.Unlock()
	if s, ok := b.live[cl]; ok {
		return s.peer
	}
	return envproto.Peer{ClientID: cl.ID, CN: cl.ID}
}

// admit tracks the new connection cl of peer and ends every old connection of
// the same environment before cl is admitted. mochi's own takeover can lose
// the new client's messages (its issue 562), so the old sessions are removed
// here. Finding the old connections and tracking cl is one critical section,
// so two concurrent connects of one CN can't both stay tracked: the later one
// takes over the earlier.
func (b *Broker) admit(cl *mqtt.Client, peer envproto.Peer) {
	b.mu.Lock()
	srv := b.srv
	live := b.liveLocked()
	var old []*mqtt.Client
	var waits []chan struct{}
	for other, s := range live {
		if s.peer.CN == peer.CN {
			// An old connection still in its handshake isn't in srv.Clients
			// yet, so the cleanup below can't reach it. Marking it here, in the
			// same critical section that admits cl, lets its own hooks keep it
			// out of the table and disconnect it.
			s.superseded = true
			old = append(old, other)
			waits = append(waits, s.gone)
		}
	}
	next := &session{peer: peer, gone: make(chan struct{})}
	for _, o := range old {
		next.replaced = append(next.replaced, o)
		next.replaced = append(next.replaced, live[o].replaced...)
	}
	live[cl] = next
	b.mu.Unlock()
	for i, o := range old {
		_ = srv.DisconnectClient(o, packets.ErrSessionTakenOver)
		b.waitGone(o, waits[i], peer.CN)
		if current, ok := srv.Clients.Get(peer.CN); ok && current == o {
			srv.UnsubscribeClient(o)
			o.ClearInflights()
			srv.Clients.Delete(peer.CN)
		}
	}
}

// waitGone waits up to takeOverWait for the OnDisconnect of old. A connection
// that never got CONNACK has none, so it is forgotten at once.
func (b *Broker) waitGone(old *mqtt.Client, gone <-chan struct{}, id string) {
	b.mu.Lock()
	s, tracked := b.liveLocked()[old]
	pending := tracked && !s.established
	b.mu.Unlock()
	if pending {
		return
	}
	select {
	case <-gone:
	case <-time.After(takeOverWait):
		b.log.Warn("old connection did not end", "client", id)
	}
}

// hook is the module's hook: identity, ACL and the connection map.
type hook struct {
	mqtt.HookBase
	b *Broker
	// srv is the server this hook serves, which outlives b.srv across a restart.
	srv *mqtt.Server
}

// ID names the hook.
func (*hook) ID() string { return "ws-environments" }

// Provides lists the hook points this hook implements.
func (*hook) Provides(point byte) bool {
	return slices.Contains([]byte{mqtt.OnConnect, mqtt.OnConnectAuthenticate, mqtt.OnSessionEstablish, mqtt.OnSessionEstablished, mqtt.OnACLCheck, mqtt.OnDisconnect}, point)
}

// OnConnect checks the will topic with the publish ACL: mochi publishes a
// will without asking, so a client could otherwise set one on another
// environment's status. An error closes the connection.
func (h *hook) OnConnect(cl *mqtt.Client, pk packets.Packet) error { //nolint:gocritic // hugeParam: the module fixes the hook signature.
	if !pk.Connect.WillFlag {
		return nil
	}
	peer, err := peerOfConn(cl)
	if err != nil {
		return err
	}
	if h.b.rules.Allow != nil && !h.b.rules.Allow(peer, envproto.AccessPublish, pk.Connect.WillTopic) {
		h.b.log.Warn("acl violation", "client", peer.ClientID, "topic", pk.Connect.WillTopic)
		return errWillRefused
	}
	return nil
}

// OnConnectAuthenticate sets the client id to the certificate CN, ignores the
// claimed id, username and password, and asks rules.Connect.
func (h *hook) OnConnectAuthenticate(cl *mqtt.Client, _ packets.Packet) bool { //nolint:gocritic // hugeParam: the module fixes the hook signature.
	peer, err := peerOfConn(cl)
	if err != nil {
		h.b.log.Warn("connection refused", "error", err)
		return false
	}
	if h.b.rules.Connect != nil {
		if err := h.b.rules.Connect(peer); err != nil {
			h.b.log.Warn("connection refused", "client", peer.ClientID, "error", err)
			return false
		}
	}
	cl.ID = peer.ClientID
	cl.Properties.Username = nil
	h.b.admit(cl, peer)
	return true
}

// OnACLCheck asks rules.Allow. A refusal disconnects the client.
func (h *hook) OnACLCheck(cl *mqtt.Client, topic string, write bool) bool {
	access := envproto.AccessSubscribe
	if write {
		access = envproto.AccessPublish
	}
	peer := h.b.peerOf(cl)
	if h.b.rules.Allow == nil || h.b.rules.Allow(peer, access, topic) {
		return true
	}
	h.b.log.Warn("acl violation", "client", peer.ClientID, "topic", topic)
	_ = h.srv.DisconnectClient(cl, packets.ErrNotAuthorized)
	return false
}

// OnSessionEstablish runs just before mochi files the client under its id. A
// connection that a newer one replaced is filed under another id, so it can't
// overwrite the newer one's entry.
func (h *hook) OnSessionEstablish(cl *mqtt.Client, _ packets.Packet) { //nolint:gocritic // hugeParam: the module fixes the hook signature.
	if id := h.b.supersededID(cl); id != "" {
		cl.ID = id
	}
}

// OnSessionEstablished marks the connection as past CONNACK. One that a newer
// connection replaced while it was connecting is disconnected and cleaned up.
func (h *hook) OnSessionEstablished(cl *mqtt.Client, _ packets.Packet) { //nolint:gocritic // hugeParam: the module fixes the hook signature.
	if !h.b.establish(cl) {
		return
	}
	_ = h.srv.DisconnectClient(cl, packets.ErrSessionTakenOver)
	h.srv.UnsubscribeClient(cl)
	cl.ClearInflights()
	if current, ok := h.srv.Clients.Get(cl.ID); ok && current == cl {
		h.srv.Clients.Delete(cl.ID)
	}
}

// OnDisconnect forgets the connection.
func (h *hook) OnDisconnect(cl *mqtt.Client, _ error, _ bool) {
	h.b.untrack(cl)
}

// peerOfConn reads the verified client certificate of a connection. The
// client id is the certificate's CN.
func peerOfConn(cl *mqtt.Client) (envproto.Peer, error) {
	conn, ok := cl.Net.Conn.(*tls.Conn)
	if !ok {
		return envproto.Peer{}, errNoClientIdentity
	}
	state := conn.ConnectionState()
	peer, err := envproto.PeerFromState(&state)
	if err != nil {
		return envproto.Peer{}, fmt.Errorf("client identity: %w", err)
	}
	peer.ClientID = peer.CN
	return peer, nil
}

// expirySeconds is d in whole seconds, rounded up, for a Message Expiry
// Interval; 0 means none.
func expirySeconds(d time.Duration) uint32 {
	if d <= 0 {
		return 0
	}
	return uint32(min((d+time.Second-1)/time.Second, math.MaxUint32))
}
