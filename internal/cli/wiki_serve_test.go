package cli

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/wiki/wikihttp"
)

// lockedBuffer is a buffer a server goroutine and a test can both use.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

// Write appends p.
func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

// String is what has been written.
func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestCheckServeListen(t *testing.T) {
	t.Parallel()
	t.Run("plain http on a loopback address is allowed", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, checkServeListen("127.0.0.1:0", false, false))
	})
	t.Run("plain http on the wildcard address is refused", func(t *testing.T) {
		t.Parallel()
		err := checkServeListen("0.0.0.0:8890", false, true)
		require.Error(t, err)
		assert.Equal(t, codeUsage, asCLIError(err).code)
	})
	t.Run("plain http on a remote address is refused", func(t *testing.T) {
		t.Parallel()
		err := checkServeListen("192.0.2.10:8890", false, true)
		assert.Equal(t, codeUsage, asCLIError(err).code)
	})
	t.Run("loopback without a token or client CA is allowed", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, checkServeListen("127.0.0.1:8890", true, false))
	})
	t.Run("TLS with a token may listen on any address", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, checkServeListen("0.0.0.0:8890", true, true))
	})
	t.Run("TLS without a token or client CA is refused on a remote address", func(t *testing.T) {
		t.Parallel()
		err := checkServeListen("0.0.0.0:8890", true, false)
		require.Error(t, err)
		assert.Equal(t, codeUsage, asCLIError(err).code)
	})
	t.Run("an address without a port is a usage error", func(t *testing.T) {
		t.Parallel()
		err := checkServeListen("localhost", false, false)
		assert.Equal(t, codeUsage, asCLIError(err).code)
	})
}

func TestWikiServeOptions_hasAuth(t *testing.T) {
	t.Parallel()
	t.Run("a token file is auth", func(t *testing.T) {
		t.Parallel()
		assert.True(t, (&wikiServeOptions{tokenFile: "token"}).hasAuth())
	})
	t.Run("a client CA is auth", func(t *testing.T) {
		t.Parallel()
		assert.True(t, (&wikiServeOptions{clientCA: "ca.pem"}).hasAuth())
	})
	t.Run("neither is no auth", func(t *testing.T) {
		t.Parallel()
		assert.False(t, (&wikiServeOptions{tlsCert: "cert.pem", tlsKey: "key.pem"}).hasAuth())
	})
}

func TestReadWikiToken(t *testing.T) {
	t.Parallel()
	write := func(t *testing.T, content string, mode os.FileMode) string {
		t.Helper()
		path := filepath.Join(t.TempDir(), "token")
		require.NoError(t, os.WriteFile(path, []byte(content), mode))
		require.NoError(t, os.Chmod(path, mode))
		return path
	}
	t.Run("no token file means no token", func(t *testing.T) {
		t.Parallel()
		token, err := readWikiToken("")
		require.NoError(t, err)
		assert.Empty(t, token)
	})
	t.Run("reads the first line of a 0600 file", func(t *testing.T) {
		t.Parallel()
		token, err := readWikiToken(write(t, "s3cret\nignored\n", 0o600))
		require.NoError(t, err)
		assert.Equal(t, "s3cret", token)
	})
	t.Run("a file readable by others is refused", func(t *testing.T) {
		t.Parallel()
		_, err := readWikiToken(write(t, "s3cret\n", 0o644))
		assert.Equal(t, codeUsage, asCLIError(err).code)
	})
	t.Run("an empty file is refused", func(t *testing.T) {
		t.Parallel()
		_, err := readWikiToken(write(t, "\n", 0o600))
		assert.Equal(t, codeUsage, asCLIError(err).code)
	})
}

func TestServeTLS(t *testing.T) {
	t.Parallel()
	t.Run("no TLS flags means plain http", func(t *testing.T) {
		t.Parallel()
		assert.False(t, (&wikiServeOptions{}).usesTLS())
	})
	t.Run("a certificate without its key is a usage error", func(t *testing.T) {
		t.Parallel()
		_, err := buildServeTLS(wikiServeOptions{tlsCert: "cert.pem"})
		assert.Equal(t, codeUsage, asCLIError(err).code)
	})
	t.Run("a client CA without a certificate is a usage error", func(t *testing.T) {
		t.Parallel()
		_, err := buildServeTLS(wikiServeOptions{clientCA: "ca.pem"})
		assert.Equal(t, codeUsage, asCLIError(err).code)
	})
}

func TestApp_WikiServe(t *testing.T) {
	t.Parallel()
	t.Run("serves the health answer on loopback, and stops when its context ends", func(t *testing.T) {
		t.Parallel()
		stdout := &lockedBuffer{}
		app := New("test", nil, stdout, io.Discard, &configLoaderMock{}, nil)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan error, 1)
		go func() {
			done <- app.runWikiServe(ctx, wikiServeOptions{dir: t.TempDir(), listen: "127.0.0.1:0"})
		}()
		listening := waitForListening(t, stdout)
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+listening.Listening+"/v1/wiki/health", http.NoBody)
		require.NoError(t, err)
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, "1", resp.Header.Get(wikihttp.HeaderProtocol))
		assert.False(t, listening.TLS)
		cancel()
		require.NoError(t, <-done)
	})
	t.Run("refuses a wildcard plain-http listener before it starts", func(t *testing.T) {
		t.Parallel()
		app := New("test", nil, io.Discard, io.Discard, &configLoaderMock{}, nil)
		err := app.runWikiServe(t.Context(), wikiServeOptions{dir: t.TempDir(), listen: "0.0.0.0:0"})
		assert.Equal(t, codeUsage, asCLIError(err).code)
	})
	t.Run("requires a directory", func(t *testing.T) {
		t.Parallel()
		app := New("test", nil, io.Discard, io.Discard, &configLoaderMock{}, nil)
		err := app.runWikiServe(t.Context(), wikiServeOptions{listen: "127.0.0.1:0"})
		assert.Equal(t, codeUsage, asCLIError(err).code)
	})
}

// waitForListening is the listening line the server printed, once it has printed it.
func waitForListening(t *testing.T, stdout *lockedBuffer) wikiListeningJSON {
	t.Helper()
	var line wikiListeningJSON
	require.Eventually(t, func() bool {
		text := strings.TrimSpace(stdout.String())
		return text != "" && json.Unmarshal([]byte(text), &line) == nil
	}, 10*time.Second, 10*time.Millisecond)
	return line
}
