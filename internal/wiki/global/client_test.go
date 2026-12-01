package global

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/wiki"
	"github.com/bobcob7/workspaces/internal/wiki/fsstore"
	"github.com/bobcob7/workspaces/internal/wiki/wikihttp"
)

// newTestStore is a global wiki store in a temporary directory.
func newTestStore(t *testing.T) *fsstore.Store {
	t.Helper()
	dir := t.TempDir()
	store, err := fsstore.Open(globalScope(), filepath.Join(dir, "pages"), dir, fsstore.Options{})
	require.NoError(t, err)
	return store
}

// newTestServer serves store over TLS with token, as ws wiki serve does.
func newTestServer(t *testing.T, store wikihttp.Backend, token string) *httptest.Server {
	t.Helper()
	srv := httptest.NewTLSServer(wikihttp.NewHandler(store, wikihttp.HandlerOptions{Token: token, Version: "test"}))
	t.Cleanup(srv.Close)
	return srv
}

// newTestClient is a client of srv that trusts its certificate.
func newTestClient(t *testing.T, srv *httptest.Server, token string) *Client {
	t.Helper()
	client, err := NewClient(ClientOptions{URL: srv.URL, Token: token, HTTPClient: srv.Client()})
	require.NoError(t, err)
	return client
}

// putTestPage writes a page to store and returns its id.
func putTestPage(t *testing.T, store *fsstore.Store, path, title, body string) string {
	t.Helper()
	res, err := store.Put(t.Context(), &wiki.PutRequest{Path: path, Title: title, Body: body})
	require.NoError(t, err)
	return res.Page.ID
}

// unreachableReason is the reason of err when it is an UnreachableError, or "".
func unreachableReason(err error) string {
	if ue, ok := errors.AsType[*wiki.UnreachableError](err); ok {
		return ue.Reason
	}
	return ""
}

// fakeServer answers every request with handler, over TLS, and returns a client of it.
func fakeServer(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewTLSServer(handler)
	t.Cleanup(srv.Close)
	return newTestClient(t, srv, "")
}

func TestNewClient(t *testing.T) {
	t.Parallel()
	t.Run("refuses plain http to a remote host", func(t *testing.T) {
		t.Parallel()
		_, err := NewClient(ClientOptions{URL: "http://wiki.example.com"})
		require.ErrorIs(t, err, wiki.ErrUnreachable)
		assert.Equal(t, reasonTLS, unreachableReason(err))
	})
	t.Run("accepts plain http to a loopback host", func(t *testing.T) {
		t.Parallel()
		_, err := NewClient(ClientOptions{URL: "http://127.0.0.1:8890"})
		require.NoError(t, err)
	})
	t.Run("an empty URL is not configured", func(t *testing.T) {
		t.Parallel()
		_, err := NewClient(ClientOptions{})
		assert.Equal(t, reasonNotConfigured, unreachableReason(err))
	})
	t.Run("a CA file that does not exist is a tls failure", func(t *testing.T) {
		t.Parallel()
		_, err := NewClient(ClientOptions{URL: "https://wiki.example.com", CAFile: filepath.Join(t.TempDir(), "missing.pem")})
		assert.Equal(t, reasonTLS, unreachableReason(err))
	})
	t.Run("a CA file with no certificate is a tls failure", func(t *testing.T) {
		t.Parallel()
		empty := filepath.Join(t.TempDir(), "empty.pem")
		require.NoError(t, os.WriteFile(empty, []byte("not pem"), 0o600))
		_, err := NewClient(ClientOptions{URL: "https://wiki.example.com", CAFile: empty})
		assert.Equal(t, reasonTLS, unreachableReason(err))
	})
}

func TestIsLoopbackHost(t *testing.T) {
	t.Parallel()
	t.Run("localhost and loopback addresses are loopback", func(t *testing.T) {
		t.Parallel()
		assert.True(t, IsLoopbackHost("localhost"))
		assert.True(t, IsLoopbackHost("127.0.0.1"))
		assert.True(t, IsLoopbackHost("::1"))
	})
	t.Run("the wildcard and other hosts are not loopback", func(t *testing.T) {
		t.Parallel()
		assert.False(t, IsLoopbackHost("0.0.0.0"))
		assert.False(t, IsLoopbackHost(""))
		assert.False(t, IsLoopbackHost("wiki.example.com"))
	})
}

func TestClient_Health(t *testing.T) {
	t.Parallel()
	client := newTestClient(t, newTestServer(t, newTestStore(t), ""), "")
	health, err := client.Health(t.Context())
	require.NoError(t, err)
	assert.Equal(t, wikihttp.Protocol, health.Protocol)
}

func TestClient_GetPage(t *testing.T) {
	t.Parallel()
	store := newTestStore(t)
	id := putTestPage(t, store, "notes/a", "A", "# A\n\nhello")
	client := newTestClient(t, newTestServer(t, store, ""), "")
	t.Run("returns the page with its body", func(t *testing.T) {
		t.Parallel()
		page, err := client.GetPage(t.Context(), id)
		require.NoError(t, err)
		assert.Equal(t, "notes/a", page.Path)
		assert.Contains(t, page.Body, "hello")
	})
	t.Run("an unknown page is wiki_unknown", func(t *testing.T) {
		t.Parallel()
		_, err := client.GetPage(t.Context(), "wp-000000000000")
		require.ErrorIs(t, err, wiki.ErrNotFound)
	})
	t.Run("an invalid id is refused before the server is asked", func(t *testing.T) {
		t.Parallel()
		_, err := client.GetPage(t.Context(), "../etc")
		require.ErrorIs(t, err, wiki.ErrInvalid)
	})
}

// padded is payload followed by spaces, size bytes long: valid JSON of exactly size bytes.
func padded(payload string, size int) string {
	return payload + strings.Repeat(" ", size-len(payload))
}

func TestClient_Write(t *testing.T) {
	t.Parallel()
	store := newTestStore(t)
	client := newTestClient(t, newTestServer(t, store, ""), "")
	t.Run("a put creates the page and the answer says so", func(t *testing.T) {
		t.Parallel()
		id := "wp-aaaaaaaaaaaa"
		answer, err := client.PutPage(t.Context(), id, pageWrite{Path: "made/one", Title: "One", Body: "# One"})
		require.NoError(t, err)
		assert.True(t, answer.Created)
		assert.Equal(t, "made/one", answer.Page.Path)
	})
	t.Run("a create at a taken path is wiki_exists", func(t *testing.T) {
		t.Parallel()
		putTestPage(t, store, "taken/page", "Taken", "# Taken")
		_, err := client.PutPage(t.Context(), "wp-bbbbbbbbbbbb", pageWrite{Path: "taken/page", Title: "Other", Body: "x", CreateOnly: true})
		require.ErrorIs(t, err, wiki.ErrExists)
	})
	t.Run("a delete with a stale etag is wiki_conflict", func(t *testing.T) {
		t.Parallel()
		id := putTestPage(t, store, "stale/page", "Stale", "# Stale")
		_, err := client.DeletePage(t.Context(), id, "\"not-the-etag\"")
		require.ErrorIs(t, err, wiki.ErrConflict)
	})
}

func TestClient_Auth(t *testing.T) {
	t.Parallel()
	store := newTestStore(t)
	id := putTestPage(t, store, "secret/page", "Secret", "# Secret")
	srv := newTestServer(t, store, "s3cret")
	t.Run("the bearer token is sent with each request", func(t *testing.T) {
		t.Parallel()
		_, err := newTestClient(t, srv, "s3cret").GetPage(t.Context(), id)
		require.NoError(t, err)
	})
	t.Run("a missing token is refused as auth", func(t *testing.T) {
		t.Parallel()
		_, err := newTestClient(t, srv, "").GetPage(t.Context(), id)
		assert.Equal(t, reasonAuth, unreachableReason(err))
	})
	t.Run("a wrong token is refused as auth", func(t *testing.T) {
		t.Parallel()
		_, err := newTestClient(t, srv, "guess").GetPage(t.Context(), id)
		assert.Equal(t, reasonAuth, unreachableReason(err))
	})
}

func TestClient_Protocol(t *testing.T) {
	t.Parallel()
	t.Run("an answer without the protocol header is a protocol failure", func(t *testing.T) {
		t.Parallel()
		client := fakeServer(t, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{}`))
		})
		_, err := client.Health(t.Context())
		assert.Equal(t, reasonProtocol, unreachableReason(err))
	})
	t.Run("a higher protocol is a protocol failure", func(t *testing.T) {
		t.Parallel()
		client := fakeServer(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set(wikihttp.HeaderProtocol, "2")
			_, _ = w.Write([]byte(`{}`))
		})
		_, err := client.Health(t.Context())
		assert.Equal(t, reasonProtocol, unreachableReason(err))
	})
	t.Run("an answer at the limit is read", func(t *testing.T) {
		t.Parallel()
		client := fakeServer(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set(wikihttp.HeaderProtocol, "1")
			_, _ = w.Write([]byte(padded(`{"protocol":1}`, maxJSONBytes)))
		})
		_, err := client.Health(t.Context())
		require.NoError(t, err)
	})
	t.Run("an answer one byte over the limit is a protocol failure", func(t *testing.T) {
		t.Parallel()
		client := fakeServer(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set(wikihttp.HeaderProtocol, "1")
			_, _ = w.Write([]byte(padded(`{"protocol":1}`, maxJSONBytes+1)))
		})
		_, err := client.Health(t.Context())
		assert.Equal(t, reasonProtocol, unreachableReason(err))
	})
	t.Run("a page answer at its limit is read", func(t *testing.T) {
		t.Parallel()
		client := fakeServer(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set(wikihttp.HeaderProtocol, "1")
			_, _ = w.Write([]byte(padded(`{"created":true,"warnings":[]}`, maxPageBytes)))
		})
		answer, err := client.PutPage(t.Context(), "wp-aaaaaaaaaaaa", pageWrite{Path: "made/one", Title: "One", Body: "# One"})
		require.NoError(t, err)
		assert.True(t, answer.Created)
	})
	t.Run("a page answer one byte over its limit is a protocol failure", func(t *testing.T) {
		t.Parallel()
		client := fakeServer(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set(wikihttp.HeaderProtocol, "1")
			_, _ = w.Write([]byte(padded(`{"created":true,"warnings":[]}`, maxPageBytes+1)))
		})
		_, err := client.PutPage(t.Context(), "wp-aaaaaaaaaaaa", pageWrite{Path: "made/one", Title: "One", Body: "# One"})
		assert.Equal(t, reasonProtocol, unreachableReason(err))
	})
	t.Run("an error answer with an unknown code is a protocol failure", func(t *testing.T) {
		t.Parallel()
		client := fakeServer(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set(wikihttp.HeaderProtocol, "1")
			w.WriteHeader(http.StatusTeapot)
			_, _ = w.Write([]byte(`{"error":{"code":"mystery","message":"?"}}`))
		})
		_, err := client.Health(t.Context())
		assert.Equal(t, reasonProtocol, unreachableReason(err))
	})
}

func TestClient_Dial(t *testing.T) {
	t.Parallel()
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	client := newTestClient(t, srv, "")
	srv.Close()
	t.Run("a stopped server is a dial failure", func(t *testing.T) {
		t.Parallel()
		_, err := client.Health(t.Context())
		assert.Equal(t, reasonDial, unreachableReason(err))
		require.ErrorIs(t, err, wiki.ErrUnreachable)
	})
}

func TestClient_MutualTLS(t *testing.T) {
	t.Parallel()
	certs := newTestCerts(t)
	store := newTestStore(t)
	srv := httptest.NewUnstartedServer(wikihttp.NewHandler(store, wikihttp.HandlerOptions{Version: "test"}))
	srv.TLS = &tls.Config{
		Certificates: []tls.Certificate{certs.server},
		ClientCAs:    certs.pool,
		ClientAuth:   tls.RequireAndVerifyClientCert,
		MinVersion:   tls.VersionTLS13,
	}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	t.Run("a client certificate from the CA is accepted", func(t *testing.T) {
		t.Parallel()
		client, err := NewClient(ClientOptions{URL: srv.URL, CAFile: certs.caFile, CertFile: certs.clientCert, KeyFile: certs.clientKey})
		require.NoError(t, err)
		_, err = client.Health(t.Context())
		require.NoError(t, err)
	})
	t.Run("a client without a certificate is refused", func(t *testing.T) {
		t.Parallel()
		client, err := NewClient(ClientOptions{URL: srv.URL, CAFile: certs.caFile})
		require.NoError(t, err)
		_, err = client.Health(t.Context())
		require.ErrorIs(t, err, wiki.ErrUnreachable)
	})
}

// testCerts is a CA, a server certificate for 127.0.0.1 and a client certificate, all in files.
type testCerts struct {
	caFile, clientCert, clientKey string
	server                        tls.Certificate
	pool                          *x509.CertPool
}

func newTestCerts(t *testing.T) testCerts {
	t.Helper()
	dir := t.TempDir()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "test ca"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	require.NoError(t, err)
	caCert, err := x509.ParseCertificate(caDER)
	require.NoError(t, err)
	caFile := filepath.Join(dir, "ca.pem")
	require.NoError(t, os.WriteFile(caFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER}), 0o600))
	serverPEM, serverKeyPEM := issueTestCert(t, caCert, caKey, 2, x509.ExtKeyUsageServerAuth, net.ParseIP("127.0.0.1"))
	server, err := tls.X509KeyPair(serverPEM, serverKeyPEM)
	require.NoError(t, err)
	clientPEM, clientKeyPEM := issueTestCert(t, caCert, caKey, 3, x509.ExtKeyUsageClientAuth, nil)
	clientCert := filepath.Join(dir, "client.pem")
	clientKey := filepath.Join(dir, "client-key.pem")
	require.NoError(t, os.WriteFile(clientCert, clientPEM, 0o600))
	require.NoError(t, os.WriteFile(clientKey, clientKeyPEM, 0o600))
	pool := x509.NewCertPool()
	pool.AddCert(caCert)
	return testCerts{caFile: caFile, clientCert: clientCert, clientKey: clientKey, server: server, pool: pool}
}

// issueTestCert is a certificate for usage signed by ca, as PEM.
func issueTestCert(t *testing.T, ca *x509.Certificate, caKey *ecdsa.PrivateKey, serial int64, usage x509.ExtKeyUsage, ip net.IP) (certPEM, keyPEM []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(serial),
		Subject:      pkix.Name{CommonName: "test"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		ExtKeyUsage:  []x509.ExtKeyUsage{usage},
	}
	if ip != nil {
		tmpl.IPAddresses = []net.IP{ip}
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca, &key.PublicKey, caKey)
	require.NoError(t, err)
	keyDER, err := x509.MarshalECPrivateKey(key)
	require.NoError(t, err)
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
}

func TestClient_Timeout(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		<-release
	}))
	t.Cleanup(func() {
		close(release)
		srv.Close()
	})
	client, err := NewClient(ClientOptions{URL: srv.URL, HTTPClient: srv.Client(), Timeout: 50 * time.Millisecond})
	require.NoError(t, err)
	t.Run("a request past its timeout is a timeout failure", func(t *testing.T) {
		t.Parallel()
		_, err := client.Health(t.Context())
		assert.Equal(t, reasonTimeout, unreachableReason(err))
	})
}
