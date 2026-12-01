//go:build e2e

package wiki_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json/v2"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const (
	repoRoot       = "../.."
	cmdWait        = 2 * time.Minute
	serveStartWait = 15 * time.Second
	serveStopWait  = 15 * time.Second
	certValidity   = time.Hour
)

// harness is one scenario's world: a built ws, the global wiki's directory,
// the client's config directory and the certificates the two sides trust.
type harness struct {
	bin    string
	srvDir string
	cfgDir string
	home   string
	certs  certFiles
	server *serveProcess
}

// certFiles are the PEM files of the scenario's CA, server and client.
type certFiles struct {
	ca, serverCert, serverKey, clientCert, clientKey string
}

// serveProcess is a running ws wiki serve. done closes once it has exited.
type serveProcess struct {
	cmd     *exec.Cmd
	done    chan struct{}
	waitErr error
	stderr  *bytes.Buffer
}

// wsResult is the outcome of one ws invocation.
type wsResult struct {
	stdout string
	stderr string
	code   int
}

// newHarness builds ws, makes the certificates and sets up empty directories.
func newHarness(t *testing.T) *harness {
	t.Helper()
	root := t.TempDir()
	h := &harness{
		bin:    buildWS(t, filepath.Join(root, "bin")),
		srvDir: filepath.Join(root, "srv"),
		cfgDir: filepath.Join(root, "cfg"),
		home:   filepath.Join(root, "home"),
	}
	for _, dir := range []string{h.srvDir, h.cfgDir, h.home} {
		require.NoError(t, os.MkdirAll(dir, 0o700))
	}
	h.certs = writeCerts(t, filepath.Join(root, "certs"))
	return h
}

// buildWS compiles ws into dir the way make build does, and returns its path.
func buildWS(t *testing.T, dir string) string {
	t.Helper()
	require.NoError(t, os.MkdirAll(dir, 0o700))
	bin := filepath.Join(dir, "ws")
	ctx, cancel := context.WithTimeout(t.Context(), cmdWait)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "build", "-o", bin, "./cmd/ws")
	cmd.Dir = repoRoot
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
	return bin
}

// issued is a certificate with its key, in the form the files need.
type issued struct {
	cert    *x509.Certificate
	key     *ecdsa.PrivateKey
	certPEM []byte
	keyPEM  []byte
}

// writeCerts makes a CA, a server certificate for 127.0.0.1 and a client
// certificate, all signed by that CA, and writes them into dir.
func writeCerts(t *testing.T, dir string) certFiles {
	t.Helper()
	require.NoError(t, os.MkdirAll(dir, 0o700))
	ca := issue(t, &x509.Certificate{
		Subject:               pkix.Name{CommonName: "ws e2e wiki CA"},
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}, nil)
	server := issue(t, &x509.Certificate{
		Subject:     pkix.Name{CommonName: "127.0.0.1"},
		DNSNames:    []string{"localhost"},
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		KeyUsage:    x509.KeyUsageDigitalSignature,
	}, ca)
	client := issue(t, &x509.Certificate{
		Subject:     pkix.Name{CommonName: "ws e2e client"},
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
		KeyUsage:    x509.KeyUsageDigitalSignature,
	}, ca)
	return certFiles{
		ca:         writeFile(t, dir, "ca.pem", ca.certPEM),
		serverCert: writeFile(t, dir, "server.pem", server.certPEM),
		serverKey:  writeFile(t, dir, "server.key", server.keyPEM),
		clientCert: writeFile(t, dir, "client.pem", client.certPEM),
		clientKey:  writeFile(t, dir, "client.key", client.keyPEM),
	}
}

// issue makes a P-256 certificate from tmpl, signed by parent, or by itself
// when parent is nil.
func issue(t *testing.T, tmpl *x509.Certificate, parent *issued) *issued {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	serial, err := rand.Int(rand.Reader, big.NewInt(1<<62))
	require.NoError(t, err)
	tmpl.SerialNumber = serial
	tmpl.NotBefore = time.Now().Add(-time.Minute)
	tmpl.NotAfter = time.Now().Add(certValidity)
	signer, signerKey := tmpl, any(key)
	if parent != nil {
		signer, signerKey = parent.cert, parent.key
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, signer, &key.PublicKey, signerKey)
	require.NoError(t, err)
	cert, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	keyDER, err := x509.MarshalECPrivateKey(key)
	require.NoError(t, err)
	return &issued{
		cert:    cert,
		key:     key,
		certPEM: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		keyPEM:  pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}),
	}
}

// writeFile writes data to dir/name with mode 0600 and returns the path.
func writeFile(t *testing.T, dir, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(dir, name)
	require.NoError(t, os.WriteFile(path, data, 0o600))
	return path
}

// startServe runs ws wiki serve over mutual TLS on a free loopback port and
// returns the https URL it listens on.
func (h *harness) startServe(t *testing.T) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), h.bin, "wiki", "serve",
		"--dir", h.srvDir,
		"--listen", "127.0.0.1:0",
		"--tls-cert", h.certs.serverCert,
		"--tls-key", h.certs.serverKey,
		"--client-ca", h.certs.ca,
	)
	cmd.Env = h.environ()
	stdout, err := cmd.StdoutPipe()
	require.NoError(t, err)
	stderr := &bytes.Buffer{}
	cmd.Stderr = stderr
	require.NoError(t, cmd.Start())
	s := &serveProcess{cmd: cmd, done: make(chan struct{}), stderr: stderr}
	go func() {
		s.waitErr = cmd.Wait()
		close(s.done)
	}()
	t.Cleanup(s.kill)
	h.server = s
	return "https://" + readListening(t, stdout, s)
}

// readListening waits for the listening line ws wiki serve prints and returns
// its address.
func readListening(t *testing.T, r io.Reader, s *serveProcess) string {
	t.Helper()
	lines := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(r).ReadString('\n')
		lines <- line
	}()
	select {
	case line := <-lines:
		var got struct {
			Listening string `json:"listening"`
		}
		require.NoError(t, json.Unmarshal([]byte(line), &got), "listening line: %q, stderr: %s", line, s.stderr.String())
		require.NotEmpty(t, got.Listening)
		return got.Listening
	case <-time.After(serveStartWait):
		t.Fatalf("ws wiki serve did not print its listening line within %s: %s", serveStartWait, s.stderr.String())
		return ""
	}
}

// stopServe sends SIGTERM to the server and waits for it to exit cleanly.
func (h *harness) stopServe(t *testing.T) {
	t.Helper()
	s := h.server
	require.NoError(t, s.cmd.Process.Signal(syscall.SIGTERM))
	select {
	case <-s.done:
		require.NoError(t, s.waitErr, s.stderr.String())
	case <-time.After(serveStopWait):
		t.Fatalf("ws wiki serve did not stop within %s: %s", serveStopWait, s.stderr.String())
	}
}

// kill stops the server if the scenario didn't.
func (s *serveProcess) kill() {
	select {
	case <-s.done:
	default:
		_ = s.cmd.Process.Kill()
		<-s.done
	}
}

// writeClientConfig points the client's [wiki.global] at url with the
// scenario's certificates.
func (h *harness) writeClientConfig(t *testing.T, url string) {
	t.Helper()
	body := fmt.Sprintf(`[wiki.global]
url = %q
ca_file = %q
cert_file = %q
key_file = %q
timeout = "5s"
`, url, h.certs.ca, h.certs.clientCert, h.certs.clientKey)
	require.NoError(t, os.WriteFile(filepath.Join(h.cfgDir, "config.toml"), []byte(body), 0o600))
}

// environ is the environment ws runs in: its own config directory and home,
// and the caller's PATH.
func (h *harness) environ() []string {
	return []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + h.home,
		"WS_CONFIG_DIR=" + h.cfgDir,
	}
}

// run runs ws with args, feeding stdin, and returns its output and exit code.
func (h *harness) run(t *testing.T, stdin string, args ...string) wsResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), cmdWait)
	defer cancel()
	cmd := exec.CommandContext(ctx, h.bin, args...)
	cmd.Env = h.environ()
	cmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	res := wsResult{stdout: stdout.String(), stderr: stderr.String()}
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		res.code = exitErr.ExitCode()
		return res
	}
	require.NoError(t, err)
	return res
}

// jsonOK runs ws --json with args, requires exit 0 and returns the JSON object
// it printed.
func (h *harness) jsonOK(t *testing.T, stdin string, args ...string) map[string]any {
	t.Helper()
	res := h.run(t, stdin, append([]string{"--json"}, args...)...)
	require.Zero(t, res.code, res.stderr)
	var out map[string]any
	require.NoError(t, json.Unmarshal([]byte(res.stdout), &out), res.stdout)
	return out
}

// errorCode returns the error code of the one-line JSON error ws wrote to stderr.
func errorCode(t *testing.T, stderr string) string {
	t.Helper()
	var got struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	require.NoError(t, json.Unmarshal([]byte(stderr), &got), stderr)
	return got.Error.Code
}
