package peerid

import (
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/socktest"
)

func TestPeerPID(t *testing.T) {
	t.Run("a unix connection reports the pid of the peer", func(t *testing.T) {
		sock := filepath.Join(socktest.ShortDir(t), "s")
		ln, err := new(net.ListenConfig).Listen(t.Context(), "unix", sock)
		require.NoError(t, err)
		t.Cleanup(func() { _ = ln.Close() })
		accepted := make(chan net.Conn, 1)
		go func() {
			c, _ := ln.Accept()
			accepted <- c
		}()
		client, err := new(net.Dialer).DialContext(t.Context(), "unix", sock)
		require.NoError(t, err)
		t.Cleanup(func() { _ = client.Close() })
		server := <-accepted
		t.Cleanup(func() { _ = server.Close() })
		pid, err := PeerPID(server)
		if err != nil {
			require.ErrorIs(t, err, ErrUnsupported)
			return
		}
		assert.Equal(t, os.Getpid(), pid)
	})
	t.Run("a connection that is not a unix socket has no peer pid", func(t *testing.T) {
		a, b := net.Pipe()
		t.Cleanup(func() { _ = a.Close(); _ = b.Close() })
		_, err := PeerPID(a)
		require.Error(t, err)
	})
}

func TestLookup(t *testing.T) {
	t.Run("the test process", func(t *testing.T) {
		p, err := Lookup(os.Getpid())
		if err != nil {
			require.ErrorIs(t, err, ErrUnsupported)
			return
		}
		assert.Equal(t, os.Getpid(), p.PID)
		assert.Equal(t, os.Getppid(), p.PPID)
		assert.NotZero(t, p.PGID)
		assert.NotZero(t, p.SID)
		assert.NotZero(t, p.Start)
		again, err := Lookup(os.Getpid())
		require.NoError(t, err)
		assert.Equal(t, p.Start, again.Start, "the start time of a process is stable")
	})
	t.Run("a pid that does not exist is an error", func(t *testing.T) {
		_, err := Lookup(1<<30 + 7)
		require.Error(t, err)
	})
	t.Run("a pid below one is an error", func(t *testing.T) {
		_, err := Lookup(0)
		require.Error(t, err)
	})
}
