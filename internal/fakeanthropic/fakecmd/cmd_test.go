package fakecmd

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func discard() *slog.Logger {
	return slog.New(slog.NewJSONHandler(io.Discard, nil))
}

func TestNewCommand(t *testing.T) {
	t.Run("prints help without serving", func(t *testing.T) {
		var out bytes.Buffer
		c := NewCommand(discard())
		c.SetOut(&out)
		c.SetArgs([]string{"--help"})
		require.NoError(t, c.ExecuteContext(t.Context()))
		assert.Contains(t, out.String(), "--ready-file")
	})
}

func TestRun(t *testing.T) {
	t.Run("writes the ready file once both listeners are up and stops when cancelled", func(t *testing.T) {
		t.Parallel()
		ready := filepath.Join(t.TempDir(), "ready.json")
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() {
			done <- run(ctx, io.Discard, options{addr: "127.0.0.1:0", control: "127.0.0.1:0", readyFile: ready}, discard())
		}()
		require.Eventually(t, func() bool {
			_, err := os.Stat(ready)
			return err == nil
		}, 10*time.Second, 10*time.Millisecond)
		data, err := os.ReadFile(ready)
		require.NoError(t, err)
		var urls readyFile
		require.NoError(t, json.Unmarshal(data, &urls))
		assert.NotEmpty(t, urls.API)
		assert.NotEmpty(t, urls.Control)
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, urls.API+"/v1/models", http.NoBody)
		require.NoError(t, err)
		res, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer func() { _ = res.Body.Close() }()
		assert.Equal(t, http.StatusOK, res.StatusCode)
		cancel()
		require.NoError(t, <-done)
	})
	t.Run("fails and writes no ready file when an address is invalid", func(t *testing.T) {
		t.Parallel()
		ready := filepath.Join(t.TempDir(), "ready.json")
		err := run(t.Context(), io.Discard, options{addr: "not an address", control: "127.0.0.1:0", readyFile: ready}, discard())
		require.Error(t, err)
		_, statErr := os.Stat(ready)
		assert.ErrorIs(t, statErr, os.ErrNotExist)
	})
	t.Run("fails on a missing config file", func(t *testing.T) {
		t.Parallel()
		err := run(t.Context(), io.Discard, options{config: filepath.Join(t.TempDir(), "missing.yaml"), addr: "127.0.0.1:0", control: "127.0.0.1:0"}, discard())
		require.Error(t, err)
		assert.ErrorContains(t, err, "loading config")
	})
}

func TestURLOf(t *testing.T) {
	t.Run("uses loopback for an unspecified host", func(t *testing.T) {
		addr := &net.TCPAddr{IP: net.IPv4zero, Port: 8123}
		assert.Equal(t, "http://127.0.0.1:8123", urlOf(addr))
	})
	t.Run("keeps a specific host", func(t *testing.T) {
		addr := &net.TCPAddr{IP: net.IPv4(10, 0, 0, 5), Port: 9000}
		assert.Equal(t, "http://10.0.0.5:9000", urlOf(addr))
	})
}
