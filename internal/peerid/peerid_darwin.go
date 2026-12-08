package peerid

import (
	"errors"
	"fmt"
	"net"

	"golang.org/x/sys/unix"
)

var errNotUnixConn = errors.New("the connection is not a unix socket")

// PeerPID is the pid of the process on the other end of conn (LOCAL_PEERPID).
func PeerPID(conn net.Conn) (int, error) {
	unixConn, ok := conn.(*net.UnixConn)
	if !ok {
		return 0, errNotUnixConn
	}
	raw, err := unixConn.SyscallConn()
	if err != nil {
		return 0, fmt.Errorf("reading the peer: %w", err)
	}
	var pid int
	var pidErr error
	err = raw.Control(func(fd uintptr) {
		pid, pidErr = unix.GetsockoptInt(int(fd), unix.SOL_LOCAL, unix.LOCAL_PEERPID)
	})
	if err != nil {
		return 0, fmt.Errorf("reading the peer: %w", err)
	}
	if pidErr != nil {
		return 0, fmt.Errorf("reading the peer: %w", pidErr)
	}
	return pid, nil
}

// Lookup reads pid's parent, group, session and start from the process table.
func Lookup(pid int) (Proc, error) {
	if pid <= 0 {
		return Proc{}, fmt.Errorf("invalid pid %d", pid)
	}
	ki, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil {
		return Proc{}, fmt.Errorf("reading process %d: %w", pid, err)
	}
	sid, err := unix.Getsid(pid)
	if err != nil {
		return Proc{}, fmt.Errorf("reading the session of process %d: %w", pid, err)
	}
	start := ki.Proc.P_starttime
	return Proc{
		PID:   pid,
		PPID:  int(ki.Eproc.Ppid),
		PGID:  int(ki.Eproc.Pgid),
		SID:   sid,
		Start: int64(start.Sec)*1_000_000 + int64(start.Usec),
	}, nil
}
