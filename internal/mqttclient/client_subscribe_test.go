package mqttclient_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"io"
	"log/slog"
	"math/big"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/envproto"
	"github.com/bobcob7/workspaces/internal/mqttbroker"
	"github.com/bobcob7/workspaces/internal/mqttclient"
)

func discardLog() *slog.Logger {
	return slog.New(slog.NewJSONHandler(io.Discard, nil))
}

// issueCert returns a certificate for cn signed by the CA, and the CA.
func issueCert(t *testing.T, ca *x509.Certificate, caKey *ecdsa.PrivateKey, cn string, serial int64, usage x509.ExtKeyUsage) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	der, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{
		SerialNumber: big.NewInt(serial),
		Subject:      pkix.Name{CommonName: cn},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{usage},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}, ca, &key.PublicKey, caKey)
	require.NoError(t, err)
	return tls.Certificate{Certificate: [][]byte{der, ca.Raw}, PrivateKey: key}
}

func TestClient_Subscribe_duplicateFilter(t *testing.T) {
	t.Run("a failed second subscribe to the same filter removes only its own handler", func(t *testing.T) {
		caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		require.NoError(t, err)
		caTemplate := &x509.Certificate{
			SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "ca"},
			NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
			IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
		}
		caDER, err := x509.CreateCertificate(rand.Reader, caTemplate, caTemplate, &caKey.PublicKey, caKey)
		require.NoError(t, err)
		ca, err := x509.ParseCertificate(caDER)
		require.NoError(t, err)
		pool := x509.NewCertPool()
		pool.AddCert(ca)
		server := issueCert(t, ca, caKey, "broker", 2, x509.ExtKeyUsageServerAuth)
		clientCert := issueCert(t, ca, caKey, "a", 3, x509.ExtKeyUsageClientAuth)
		// The ACL lets the first subscribe through and holds the second until
		// the test ends, so the second Subscribe fails on its context.
		release := make(chan struct{})
		var subscribes atomic.Int32
		rules := envproto.Rules{Allow: func(_ envproto.Peer, access envproto.Access, _ string) bool {
			if access == envproto.AccessSubscribe && subscribes.Add(1) == 2 {
				<-release
			}
			return true
		}}
		broker := mqttbroker.New(discardLog())
		t.Cleanup(func() { assert.NoError(t, broker.Close()) })
		addr, err := broker.Start(t.Context(), "127.0.0.1:0", &tls.Config{
			MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{server},
			ClientCAs: pool, ClientAuth: tls.RequireAndVerifyClientCert,
		}, rules)
		require.NoError(t, err)
		client := mqttclient.New(discardLog())
		t.Cleanup(func() { assert.NoError(t, client.Close()) })
		t.Cleanup(func() { close(release) }) // runs first: unblocks the ACL before Close
		require.NoError(t, client.Connect(t.Context(), envproto.ConnectOptions{
			Address:   addr,
			TLS:       &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: pool, Certificates: []tls.Certificate{clientCert}, ServerName: "127.0.0.1"},
			ClientID:  "a",
			KeepAlive: 30 * time.Second,
		}))
		first := make(chan envproto.Message, 4)
		second := make(chan envproto.Message, 4)
		require.NoError(t, client.Subscribe(t.Context(), "env/a/x", func(m envproto.Message) { first <- m }))
		ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
		defer cancel()
		require.Error(t, client.Subscribe(ctx, "env/a/x", func(m envproto.Message) { second <- m }))
		require.NoError(t, broker.Publish(t.Context(), envproto.Message{Topic: "env/a/x", Payload: []byte("hi"), QoS: 1}))
		select {
		case m := <-first:
			assert.Equal(t, "hi", string(m.Payload))
		case <-time.After(5 * time.Second):
			require.FailNow(t, "the first caller's handler was removed by the failed second subscribe")
		}
		assert.Empty(t, second, "the failed subscribe's handler must be gone")
	})
}
