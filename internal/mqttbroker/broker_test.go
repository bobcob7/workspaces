package mqttbroker_test

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/envproto"
	"github.com/bobcob7/workspaces/internal/mqttbroker"
	"github.com/bobcob7/workspaces/internal/mqttclient"
)

var errBadClient = errors.New("bad client")

// syncBuffer is a log sink the broker's goroutines and the test may share.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// testCA issues certificates for the tests.
type testCA struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
	pool *x509.CertPool
}

func newTestCA(t *testing.T, name string) *testCA {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: name},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	require.NoError(t, err)
	cert, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	return &testCA{cert: cert, key: key, pool: pool}
}

var serials = struct {
	sync.Mutex
	next int64
}{next: 100}

func nextSerial() *big.Int {
	serials.Lock()
	defer serials.Unlock()
	serials.next++
	return big.NewInt(serials.next)
}

// issue returns a certificate signed by ca with the given common name.
func (c *testCA) issue(t *testing.T, cn string, usage x509.ExtKeyUsage) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	template := &x509.Certificate{
		SerialNumber: nextSerial(),
		Subject:      pkix.Name{CommonName: cn},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{usage},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, c.cert, &key.PublicKey, c.key)
	require.NoError(t, err)
	return tls.Certificate{Certificate: [][]byte{der, c.cert.Raw}, PrivateKey: key}
}

// serial is the certificate's serial as the broker reports it.
func serial(t *testing.T, cert *tls.Certificate) string {
	t.Helper()
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	require.NoError(t, err)
	return leaf.SerialNumber.Text(16)
}

// testRules lets a client publish and subscribe under env/<its CN>/ and
// refuses the CN "bad".
func testRules() envproto.Rules {
	return envproto.Rules{
		Connect: func(p envproto.Peer) error {
			if p.CN == "bad" {
				return errBadClient
			}
			return nil
		},
		Allow: func(p envproto.Peer, _ envproto.Access, topic string) bool {
			return strings.HasPrefix(topic, "env/"+p.CN+"/")
		},
	}
}

// brokerFixture is a started broker and the CA its clients use.
type brokerFixture struct {
	broker    *mqttbroker.Broker
	tlsConfig *tls.Config
	addr      string
	ca        *testCA
	logs      *syncBuffer
}

func startBroker(t *testing.T) *brokerFixture {
	t.Helper()
	logs := &syncBuffer{}
	ca := newTestCA(t, "test ca")
	server := ca.issue(t, "broker", x509.ExtKeyUsageServerAuth)
	cfg := &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{server},
		ClientCAs:    ca.pool,
		ClientAuth:   tls.RequireAndVerifyClientCert,
	}
	b := mqttbroker.New(slog.New(slog.NewTextHandler(logs, nil)))
	t.Cleanup(func() { assert.NoError(t, b.Close()) })
	addr, err := b.Start(t.Context(), "127.0.0.1:0", cfg, testRules())
	require.NoError(t, err)
	return &brokerFixture{broker: b, tlsConfig: cfg, addr: addr, ca: ca, logs: logs}
}

// connect connects a client with cn's certificate, claiming claimedID.
func (f *brokerFixture) connect(t *testing.T, cn, claimedID string, will *envproto.Message) (*mqttclient.Client, error) {
	t.Helper()
	cert := f.ca.issue(t, cn, x509.ExtKeyUsageClientAuth)
	return f.connectWith(t, &cert, claimedID, will)
}

func (f *brokerFixture) connectWith(t *testing.T, cert *tls.Certificate, claimedID string, will *envproto.Message) (*mqttclient.Client, error) {
	t.Helper()
	client := mqttclient.New(slog.New(slog.NewTextHandler(&syncBuffer{}, nil)))
	t.Cleanup(func() { assert.NoError(t, client.Close()) })
	err := client.Connect(t.Context(), envproto.ConnectOptions{
		Address:   f.addr,
		TLS:       &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: f.ca.pool, Certificates: []tls.Certificate{*cert}, ServerName: "127.0.0.1"},
		ClientID:  claimedID,
		KeepAlive: 30 * time.Second,
		Will:      will,
		WillDelay: time.Second,
	})
	return client, err
}

func receiver() (func(envproto.Message), <-chan envproto.Message) {
	ch := make(chan envproto.Message, 16)
	return func(msg envproto.Message) { ch <- msg }, ch
}

func waitMessage(t *testing.T, ch <-chan envproto.Message) envproto.Message {
	t.Helper()
	select {
	case msg := <-ch:
		return msg
	case <-time.After(10 * time.Second):
		require.FailNow(t, "no message arrived")
		return envproto.Message{}
	}
}

func waitClosed(t *testing.T, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		require.FailNow(t, "the connection stayed open")
	}
}

func TestBroker_Start(t *testing.T) {
	t.Run("returns the bound address and a second Start fails", func(t *testing.T) {
		f := startBroker(t)
		host, port, err := net.SplitHostPort(f.addr)
		require.NoError(t, err)
		assert.Equal(t, "127.0.0.1", host)
		assert.NotEqual(t, "0", port)
		_, err = f.broker.Start(t.Context(), "127.0.0.1:0", &tls.Config{MinVersion: tls.VersionTLS13}, testRules())
		assert.Error(t, err)
	})
	t.Run("a cancelled context or a missing TLS config fails", func(t *testing.T) {
		b := mqttbroker.New(slog.New(slog.NewTextHandler(&syncBuffer{}, nil)))
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, err := b.Start(ctx, "127.0.0.1:0", &tls.Config{MinVersion: tls.VersionTLS13}, testRules())
		require.ErrorIs(t, err, context.Canceled)
		_, err = b.Start(t.Context(), "127.0.0.1:0", nil, testRules())
		assert.Error(t, err)
	})
	t.Run("a client without a certificate or with another CA's can't connect", func(t *testing.T) {
		f := startBroker(t)
		client := mqttclient.New(slog.New(slog.NewTextHandler(&syncBuffer{}, nil)))
		err := client.Connect(t.Context(), envproto.ConnectOptions{
			Address:  f.addr,
			TLS:      &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: f.ca.pool, ServerName: "127.0.0.1"},
			ClientID: "a",
		})
		require.Error(t, err)
		other := newTestCA(t, "other ca")
		foreign := other.issue(t, "a", x509.ExtKeyUsageClientAuth)
		_, err = f.connectWith(t, &foreign, "a", nil)
		assert.Error(t, err)
	})
}

func TestBroker_connect(t *testing.T) {
	t.Run("the client id is the certificate CN, whatever the client claims", func(t *testing.T) {
		f := startBroker(t)
		cert := f.ca.issue(t, "a", x509.ExtKeyUsageClientAuth)
		_, err := f.connectWith(t, &cert, "someone-else", nil)
		require.NoError(t, err)
		peers := f.broker.Clients()
		require.Len(t, peers, 1)
		assert.Equal(t, "a", peers[0].ClientID)
		assert.Equal(t, "a", peers[0].CN)
		assert.Equal(t, serial(t, &cert), peers[0].Serial)
		assert.Equal(t, envproto.Fingerprint(f.ca.cert), peers[0].Issuer)
	})
	t.Run("rules.Connect refusing a client keeps it out", func(t *testing.T) {
		f := startBroker(t)
		_, err := f.connect(t, "bad", "bad", nil)
		require.Error(t, err)
		assert.Empty(t, f.broker.Clients())
	})
	t.Run("a will on another client's topic is refused and logged", func(t *testing.T) {
		f := startBroker(t)
		_, err := f.connect(t, "a", "a", &envproto.Message{Topic: "env/b/status", Payload: []byte("offline"), QoS: 1})
		require.Error(t, err)
		assert.Empty(t, f.broker.Clients())
		assert.Contains(t, f.logs.String(), "acl violation")
		assert.Contains(t, f.logs.String(), "env/b/status")
	})
	t.Run("a reconnect of the same CN replaces the old connection", func(t *testing.T) {
		f := startBroker(t)
		first, err := f.connect(t, "a", "a", nil)
		require.NoError(t, err)
		_, err = f.connect(t, "a", "a", nil)
		require.NoError(t, err)
		waitClosed(t, first.Done())
		assert.Len(t, f.broker.Clients(), 1)
	})
}

func TestBroker_ACL(t *testing.T) {
	t.Run("publishing to another client's topic disconnects and logs", func(t *testing.T) {
		f := startBroker(t)
		client, err := f.connect(t, "a", "a", nil)
		require.NoError(t, err)
		_ = client.Publish(t.Context(), envproto.Message{Topic: "env/b/status", Payload: []byte("x"), QoS: 1})
		waitClosed(t, client.Done())
		assert.Contains(t, f.logs.String(), "acl violation")
		assert.Contains(t, f.logs.String(), "client=a")
	})
	t.Run("a QoS 0 publish to another client's topic disconnects too", func(t *testing.T) {
		f := startBroker(t)
		client, err := f.connect(t, "a", "a", nil)
		require.NoError(t, err)
		_ = client.Publish(t.Context(), envproto.Message{Topic: "env/b/status", Payload: []byte("x")})
		waitClosed(t, client.Done())
	})
	t.Run("subscribing to a wildcard that reaches other clients disconnects", func(t *testing.T) {
		f := startBroker(t)
		client, err := f.connect(t, "a", "a", nil)
		require.NoError(t, err)
		_ = client.Subscribe(t.Context(), "env/#", func(envproto.Message) {})
		waitClosed(t, client.Done())
	})
	t.Run("an allowed publish keeps the client connected", func(t *testing.T) {
		f := startBroker(t)
		client, err := f.connect(t, "a", "a", nil)
		require.NoError(t, err)
		require.NoError(t, client.Publish(t.Context(), envproto.Message{Topic: "env/a/status", Payload: []byte("x"), QoS: 1}))
		select {
		case <-client.Done():
			require.FailNow(t, "the client was disconnected")
		case <-time.After(200 * time.Millisecond):
		}
	})
}

func TestBroker_Publish(t *testing.T) {
	t.Run("keeps Response Topic, Correlation Data, Message Expiry and Retain to a client", func(t *testing.T) {
		f := startBroker(t)
		client, err := f.connect(t, "a", "a", nil)
		require.NoError(t, err)
		fn, got := receiver()
		require.NoError(t, client.Subscribe(t.Context(), "env/a/req", fn))
		sent := envproto.Message{
			Topic:           "env/a/req",
			Payload:         []byte(`{"op":"x"}`),
			QoS:             1,
			ResponseTopic:   "env/a/res/r1",
			CorrelationData: []byte{0, 1, 2, 0xff, 0xfe},
			Expiry:          30 * time.Second,
		}
		require.NoError(t, f.broker.Publish(t.Context(), sent))
		msg := waitMessage(t, got)
		assert.Equal(t, sent.Payload, msg.Payload)
		assert.Equal(t, sent.ResponseTopic, msg.ResponseTopic)
		assert.Equal(t, sent.CorrelationData, msg.CorrelationData)
		assert.InDelta(t, sent.Expiry.Seconds(), msg.Expiry.Seconds(), 2)
	})
	t.Run("a retained message reaches a client that subscribes later", func(t *testing.T) {
		f := startBroker(t)
		require.NoError(t, f.broker.Publish(t.Context(), envproto.Message{Topic: "env/a/req", Payload: []byte("kept"), QoS: 1, Retain: true}))
		client, err := f.connect(t, "a", "a", nil)
		require.NoError(t, err)
		fn, got := receiver()
		require.NoError(t, client.Subscribe(t.Context(), "env/a/req", fn))
		msg := waitMessage(t, got)
		assert.Equal(t, []byte("kept"), msg.Payload)
		assert.True(t, msg.Retain)
	})
	t.Run("fails when the broker isn't running", func(t *testing.T) {
		b := mqttbroker.New(slog.New(slog.NewTextHandler(&syncBuffer{}, nil)))
		assert.Error(t, b.Publish(t.Context(), envproto.Message{Topic: "env/a/req"}))
	})
}

func TestBroker_Subscribe(t *testing.T) {
	t.Run("the controller receives a client's message with its properties", func(t *testing.T) {
		f := startBroker(t)
		fn, got := receiver()
		unsubscribe, err := f.broker.Subscribe(t.Context(), "env/+/res/#", fn)
		require.NoError(t, err)
		client, err := f.connect(t, "a", "a", nil)
		require.NoError(t, err)
		sent := envproto.Message{
			Topic:           "env/a/res/r1",
			Payload:         []byte("done"),
			QoS:             1,
			ResponseTopic:   "env/a/req",
			CorrelationData: []byte("corr"),
			Expiry:          20 * time.Second,
		}
		require.NoError(t, client.Publish(t.Context(), sent))
		msg := waitMessage(t, got)
		assert.Equal(t, sent.Topic, msg.Topic)
		assert.Equal(t, sent.Payload, msg.Payload)
		assert.Equal(t, sent.ResponseTopic, msg.ResponseTopic)
		assert.Equal(t, sent.CorrelationData, msg.CorrelationData)
		assert.InDelta(t, sent.Expiry.Seconds(), msg.Expiry.Seconds(), 2)
		unsubscribe()
		require.NoError(t, client.Publish(t.Context(), envproto.Message{Topic: "env/a/res/r2", Payload: []byte("late"), QoS: 1}))
		select {
		case msg := <-got:
			require.FailNow(t, "a message arrived after unsubscribe", string(msg.Payload))
		case <-time.After(200 * time.Millisecond):
		}
	})
	t.Run("retained messages are delivered first", func(t *testing.T) {
		f := startBroker(t)
		client, err := f.connect(t, "a", "a", nil)
		require.NoError(t, err)
		require.NoError(t, client.Publish(t.Context(), envproto.Message{Topic: "env/a/status", Payload: []byte("online"), QoS: 1, Retain: true}))
		fn, got := receiver()
		_, err = f.broker.Subscribe(t.Context(), "env/+/status", fn)
		require.NoError(t, err)
		msg := waitMessage(t, got)
		assert.Equal(t, []byte("online"), msg.Payload)
		assert.True(t, msg.Retain)
	})
}

func TestBroker_Subscribe_slowHandler(t *testing.T) {
	t.Run("a handler that blocks does not delay the publisher, and order is kept", func(t *testing.T) {
		f := startBroker(t)
		gate := make(chan struct{})
		var release sync.Once
		open := func() { release.Do(func() { close(gate) }) }
		t.Cleanup(open) // runs before the broker closes, so a failure can't hang Close
		var mu sync.Mutex
		var seen []string
		fn := func(m envproto.Message) {
			<-gate
			mu.Lock()
			seen = append(seen, string(m.Payload))
			mu.Unlock()
		}
		_, err := f.broker.Subscribe(t.Context(), "env/+/snapshot", fn)
		require.NoError(t, err)
		client, err := f.connect(t, "a", "a", nil)
		require.NoError(t, err)
		const n = 20
		start := time.Now()
		for i := range n {
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			err := client.Publish(ctx, envproto.Message{Topic: "env/a/snapshot", Payload: []byte(fmt.Sprintf("m%02d", i)), QoS: 1})
			cancel()
			require.NoError(t, err, "publish %d was held up by the handler", i)
		}
		assert.Less(t, time.Since(start), 2*time.Second)
		open()
		require.Eventually(t, func() bool {
			mu.Lock()
			defer mu.Unlock()
			return len(seen) == n
		}, 5*time.Second, 5*time.Millisecond)
		mu.Lock()
		defer mu.Unlock()
		for i, got := range seen {
			assert.Equal(t, fmt.Sprintf("m%02d", i), got)
		}
	})
}

func TestBroker_Subscribe_queue(t *testing.T) {
	t.Run("a full queue drops the oldest messages, keeps order and logs it", func(t *testing.T) {
		f := startBroker(t)
		f.broker.SetQueueSize(4)
		gate := make(chan struct{})
		var release sync.Once
		open := func() { release.Do(func() { close(gate) }) }
		t.Cleanup(open)
		entered := make(chan struct{}, 1)
		var mu sync.Mutex
		var seen []string
		_, err := f.broker.Subscribe(t.Context(), "env/+/snapshot", func(m envproto.Message) {
			select {
			case entered <- struct{}{}:
			default:
			}
			<-gate
			mu.Lock()
			seen = append(seen, string(m.Payload))
			mu.Unlock()
		})
		require.NoError(t, err)
		client, err := f.connect(t, "a", "a", nil)
		require.NoError(t, err)
		publish := func(i int) {
			require.NoError(t, client.Publish(t.Context(), envproto.Message{Topic: "env/a/snapshot", Payload: []byte(fmt.Sprintf("m%02d", i)), QoS: 1}))
		}
		publish(0)
		waitClosedSignal(t, entered) // m00 is in the handler, so the queue is empty
		for i := 1; i < 10; i++ {
			publish(i)
		}
		// Publish returns on the PUBACK, which mochi sends before it delivers:
		// wait until all nine are queued (m01 to m05 dropped) before draining.
		require.Eventually(t, func() bool { return f.broker.Dropped() == 5 }, 5*time.Second, 5*time.Millisecond)
		open()
		require.Eventually(t, func() bool {
			mu.Lock()
			defer mu.Unlock()
			return len(seen) == 5
		}, 5*time.Second, 5*time.Millisecond)
		mu.Lock()
		assert.Equal(t, []string{"m00", "m06", "m07", "m08", "m09"}, seen)
		mu.Unlock()
		assert.Contains(t, f.logs.String(), "subscription queue full")
	})
	t.Run("unsubscribing stops the goroutine and discards the queue", func(t *testing.T) {
		f := startBroker(t)
		assert.Zero(t, f.broker.Workers())
		gate := make(chan struct{})
		var release sync.Once
		open := func() { release.Do(func() { close(gate) }) }
		t.Cleanup(open)
		entered := make(chan struct{}, 1)
		var mu sync.Mutex
		var seen []string
		unsubscribe, err := f.broker.Subscribe(t.Context(), "env/+/res/#", func(m envproto.Message) {
			select {
			case entered <- struct{}{}:
			default:
			}
			<-gate
			mu.Lock()
			seen = append(seen, string(m.Payload))
			mu.Unlock()
		})
		require.NoError(t, err)
		assert.Equal(t, 1, f.broker.Workers())
		client, err := f.connect(t, "a", "a", nil)
		require.NoError(t, err)
		publish := func(payload string) {
			require.NoError(t, client.Publish(t.Context(), envproto.Message{Topic: "env/a/res/x", Payload: []byte(payload), QoS: 1}))
		}
		publish("in-handler")
		waitClosedSignal(t, entered) // the handler holds m0, so the next ones queue
		publish("queued-1")
		publish("queued-2")
		unsubscribe()
		unsubscribe()
		open()
		require.Eventually(t, func() bool { return f.broker.Workers() == 0 }, 5*time.Second, time.Millisecond)
		publish("after") // no longer subscribed
		require.NoError(t, f.broker.Publish(t.Context(), envproto.Message{Topic: "env/a/res/x", Payload: []byte("from-controller"), QoS: 1}))
		time.Sleep(100 * time.Millisecond)
		mu.Lock()
		defer mu.Unlock()
		assert.Equal(t, []string{"in-handler"}, seen, "the queued messages must be discarded and nothing may arrive after unsubscribe")
	})
	t.Run("Subscribe racing Close leaves no goroutine and no subscription", func(t *testing.T) {
		f := startBroker(t)
		for range 300 {
			var wg sync.WaitGroup
			wg.Go(func() {
				_, err := f.broker.Subscribe(t.Context(), "env/+/status", func(envproto.Message) {})
				_ = err // either outcome is fine; a leak is not
			})
			wg.Go(func() { assert.NoError(t, f.broker.Close()) })
			wg.Wait()
			require.Eventually(t, func() bool { return f.broker.Workers() == 0 }, 5*time.Second, time.Millisecond)
			_, err := f.broker.Start(t.Context(), "127.0.0.1:0", f.tlsConfig, testRules())
			require.NoError(t, err)
		}
	})
	t.Run("a Close between Subscribe's running check and its registration starts no goroutine", func(t *testing.T) {
		f := startBroker(t)
		f.broker.OnSubscribeChecked(func() { assert.NoError(t, f.broker.Close()) })
		_, err := f.broker.Subscribe(t.Context(), "env/+/status", func(envproto.Message) {})
		require.Error(t, err)
		assert.Zero(t, f.broker.Workers())
	})
	t.Run("Subscribe after Close fails and starts no goroutine", func(t *testing.T) {
		f := startBroker(t)
		require.NoError(t, f.broker.Close())
		_, err := f.broker.Subscribe(t.Context(), "env/+/status", func(envproto.Message) {})
		require.Error(t, err)
		assert.Zero(t, f.broker.Workers())
	})
	t.Run("a failed Subscribe leaves no goroutine", func(t *testing.T) {
		f := startBroker(t)
		_, err := f.broker.Subscribe(t.Context(), "", func(envproto.Message) {})
		require.Error(t, err)
		require.Eventually(t, func() bool { return f.broker.Workers() == 0 }, 5*time.Second, time.Millisecond)
	})
	t.Run("Close stops every subscription goroutine", func(t *testing.T) {
		f := startBroker(t)
		for _, filter := range []string{"env/+/status", "env/+/snapshot"} {
			_, err := f.broker.Subscribe(t.Context(), filter, func(envproto.Message) {})
			require.NoError(t, err)
		}
		assert.Equal(t, 2, f.broker.Workers())
		require.NoError(t, f.broker.Close())
		require.Eventually(t, func() bool { return f.broker.Workers() == 0 }, 5*time.Second, time.Millisecond)
	})
	t.Run("a handler may unsubscribe itself", func(t *testing.T) {
		f := startBroker(t)
		var unsubscribe func()
		ready := make(chan struct{})
		var once sync.Once
		unsubscribe, err := f.broker.Subscribe(t.Context(), "env/+/status", func(envproto.Message) {
			<-ready
			unsubscribe()
			once.Do(func() { close(ready) })
		})
		require.NoError(t, err)
		client, err := f.connect(t, "a", "a", nil)
		require.NoError(t, err)
		require.NoError(t, client.Publish(t.Context(), envproto.Message{Topic: "env/a/status", Payload: []byte("x"), QoS: 1}))
		ready <- struct{}{}
		require.Eventually(t, func() bool { return f.broker.Workers() == 0 }, 5*time.Second, time.Millisecond)
	})
}

func waitClosedSignal(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		require.FailNow(t, "timed out")
	}
}

func TestBroker_Disconnect(t *testing.T) {
	t.Run("drops the client with the serial and publishes its will", func(t *testing.T) {
		f := startBroker(t)
		fn, got := receiver()
		_, err := f.broker.Subscribe(t.Context(), "env/a/status", fn)
		require.NoError(t, err)
		cert := f.ca.issue(t, "a", x509.ExtKeyUsageClientAuth)
		client, err := f.connectWith(t, &cert, "a", &envproto.Message{Topic: "env/a/status", Payload: []byte("offline"), QoS: 1, Retain: true})
		require.NoError(t, err)
		other, err := f.connect(t, "b", "b", nil)
		require.NoError(t, err)
		assert.Equal(t, 1, f.broker.Disconnect(serial(t, &cert)))
		waitClosed(t, client.Done())
		msg := waitMessage(t, got)
		assert.Equal(t, []byte("offline"), msg.Payload)
		select {
		case <-other.Done():
			require.FailNow(t, "another client was disconnected")
		default:
		}
		assert.Len(t, f.broker.Clients(), 1)
	})
	t.Run("an unknown serial drops nobody", func(t *testing.T) {
		f := startBroker(t)
		assert.Zero(t, f.broker.Disconnect("ffff"))
	})
}

func TestBroker_Close(t *testing.T) {
	t.Run("closes every connection and refuses new ones", func(t *testing.T) {
		f := startBroker(t)
		client, err := f.connect(t, "a", "a", nil)
		require.NoError(t, err)
		require.NoError(t, f.broker.Close())
		waitClosed(t, client.Done())
		_, err = f.connect(t, "a", "a", nil)
		require.Error(t, err)
		assert.Error(t, f.broker.Publish(t.Context(), envproto.Message{Topic: "env/a/req"}))
	})
	t.Run("waits for a handler that is mid-call", func(t *testing.T) {
		f := startBroker(t)
		entered := make(chan struct{})
		gate := make(chan struct{})
		var finished atomic.Bool
		var open sync.Once
		t.Cleanup(func() { open.Do(func() { close(gate) }) })
		_, err := f.broker.Subscribe(t.Context(), "env/+/snapshot", func(envproto.Message) {
			close(entered)
			<-gate
			finished.Store(true)
		})
		require.NoError(t, err)
		client, err := f.connect(t, "a", "a", nil)
		require.NoError(t, err)
		require.NoError(t, client.Publish(t.Context(), envproto.Message{Topic: "env/a/snapshot", Payload: []byte("x"), QoS: 1}))
		waitClosedSignal(t, entered)
		closed := make(chan error, 1)
		go func() { closed <- f.broker.Close() }()
		select {
		case err := <-closed:
			require.FailNow(t, "Close returned while a handler was still running", "Close error: %v", err)
		case <-time.After(100 * time.Millisecond):
		}
		open.Do(func() { close(gate) })
		require.NoError(t, <-closed)
		assert.True(t, finished.Load())
	})
	t.Run("a second Close is harmless", func(t *testing.T) {
		f := startBroker(t)
		require.NoError(t, f.broker.Close())
		assert.NoError(t, f.broker.Close())
	})
}

func TestBroker_restart(t *testing.T) {
	f := startBroker(t)
	require.NoError(t, f.broker.Close())
	server := f.ca.issue(t, "broker", x509.ExtKeyUsageServerAuth)
	cfg := &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{server},
		ClientCAs:    f.ca.pool,
		ClientAuth:   tls.RequireAndVerifyClientCert,
	}
	addr, err := f.broker.Start(t.Context(), "127.0.0.1:0", cfg, testRules())
	require.NoError(t, err)
	f.addr = addr
	client, err := f.connect(t, "a", "a", nil)
	require.NoError(t, err)
	handler, ch := receiver()
	_, err = f.broker.Subscribe(t.Context(), "env/a/up", handler)
	require.NoError(t, err)
	require.NoError(t, client.Publish(t.Context(), envproto.Message{Topic: "env/a/up", Payload: []byte("x"), QoS: 1}))
	assert.Equal(t, "x", string(waitMessage(t, ch).Payload))
}

func TestBroker_admission(t *testing.T) {
	t.Run("a connection that died before CONNACK does not stall or linger", func(t *testing.T) {
		f := startBroker(t)
		dead := f.broker.Authenticate(t, "env-a")
		dead.Client.Stop(nil) // mochi stops it when SendConnack fails; no OnDisconnect follows
		start := time.Now()
		live := f.broker.Authenticate(t, "env-a")
		assert.Less(t, time.Since(start), time.Second, "the dead entry must not make takeOver wait")
		assert.True(t, live.Open())
		assert.Len(t, f.broker.Clients(), 1)
	})
	t.Run("Clients and Disconnect skip a connection that died before CONNACK", func(t *testing.T) {
		f := startBroker(t)
		dead := f.broker.Authenticate(t, "env-a")
		dead.Client.Stop(nil)
		assert.Empty(t, f.broker.Clients())
		assert.Zero(t, f.broker.Disconnect("s-env-a"))
	})
	t.Run("concurrent connects with one CN leave exactly one open and tracked", func(t *testing.T) {
		f := startBroker(t)
		const n = 8
		for round := range 40 {
			cn := fmt.Sprintf("env-%d", round)
			attempts := make([]*mqttbroker.Attempt, n)
			var wg sync.WaitGroup
			for i := range n {
				wg.Go(func() { attempts[i] = f.broker.Authenticate(t, cn) })
			}
			wg.Wait()
			open := 0
			for _, a := range attempts {
				if a.Open() {
					open++
				}
			}
			require.Equal(t, 1, open, "round %d", round)
		}
		assert.Len(t, f.broker.Clients(), 40)
	})
	t.Run("takeOver ends every earlier connection of the CN, not only one", func(t *testing.T) {
		f := startBroker(t)
		first := f.broker.Track(t, "env-a")
		second := f.broker.Track(t, "env-a")
		other := f.broker.Track(t, "env-b")
		last := f.broker.Authenticate(t, "env-a")
		assert.False(t, first.Open())
		assert.False(t, second.Open())
		assert.True(t, other.Open())
		assert.True(t, last.Open())
	})
	t.Run("a real connection passes through every hook: authenticate, established, disconnect", func(t *testing.T) {
		f := startBroker(t)
		client, err := f.connect(t, "env-a", "env-a", nil)
		require.NoError(t, err)
		require.Eventually(t, func() bool {
			tracked, established := f.broker.Session("env-a")
			return tracked && established
		}, 5*time.Second, time.Millisecond, "OnSessionEstablished must mark the session")
		require.NoError(t, client.Close())
		require.Eventually(t, func() bool {
			tracked, _ := f.broker.Session("env-a")
			return !tracked
		}, 5*time.Second, time.Millisecond, "OnDisconnect must forget the session")
		assert.Empty(t, f.broker.Clients())
	})
	t.Run("an established session whose client closed stays until OnDisconnect", func(t *testing.T) {
		f := startBroker(t)
		a := f.broker.Authenticate(t, "env-a")
		a.Established()
		a.Client.Stop(nil) // closed, but mochi has not called OnDisconnect yet
		assert.Len(t, f.broker.Clients(), 1)
		assert.Equal(t, 1, f.broker.Disconnect("s-env-a"))
		tracked, established := f.broker.Session("env-a")
		assert.True(t, tracked)
		assert.True(t, established)
	})
	t.Run("an older connection still in its handshake cannot displace the newer one", func(t *testing.T) {
		f := startBroker(t)
		old := f.broker.Authenticate(t, "env-a") // past authentication, not yet registered
		newer := f.broker.Authenticate(t, "env-a")
		newer.BeforeConnack()
		newer.Register()
		newer.Established()
		old.BeforeConnack() // the old connection reaches mochi's registration last
		old.Register()
		assert.True(t, newer.Registered("env-a"), "the old connection must not replace the new one in the server's table")
		assert.True(t, newer.Open())
		assert.False(t, old.Open())
	})
	t.Run("a superseded session that reaches CONNACK is disconnected", func(t *testing.T) {
		f := startBroker(t)
		old := f.broker.Authenticate(t, "env-a")
		old.Supersede()
		assert.True(t, old.Open())
		old.Established()
		assert.False(t, old.Open())
	})
}
