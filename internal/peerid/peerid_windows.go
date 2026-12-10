package peerid

import "net"

// PeerPID is unsupported on Windows: AF_UNIX there has no peer pid.
func PeerPID(net.Conn) (int, error) { return 0, ErrUnsupported }

// Lookup is unsupported on Windows.
func Lookup(int) (Proc, error) { return Proc{}, ErrUnsupported }
