//go:build linux || darwin

package peerid

import (
	"net"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPeerPIDNotUnix(t *testing.T) {
	a, b := net.Pipe()
	t.Cleanup(func() { _ = a.Close(); _ = b.Close() })
	_, err := PeerPID(a)
	require.ErrorIs(t, err, errNotUnixConn)
}
