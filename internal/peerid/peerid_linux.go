package peerid

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"

	"golang.org/x/sys/unix"
)

var errNotUnixConn = errors.New("the connection is not a unix socket")

// PeerPID is the pid of the process on the other end of conn (SO_PEERCRED).
func PeerPID(conn net.Conn) (int, error) {
	unixConn, ok := conn.(*net.UnixConn)
	if !ok {
		return 0, errNotUnixConn
	}
	raw, err := unixConn.SyscallConn()
	if err != nil {
		return 0, fmt.Errorf("reading the peer: %w", err)
	}
	var cred *unix.Ucred
	var credErr error
	err = raw.Control(func(fd uintptr) {
		cred, credErr = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
	})
	if err != nil {
		return 0, fmt.Errorf("reading the peer: %w", err)
	}
	if credErr != nil {
		return 0, fmt.Errorf("reading the peer: %w", credErr)
	}
	return int(cred.Pid), nil
}

// Lookup reads pid's parent, group, session and start from /proc/<pid>/stat.
func Lookup(pid int) (Proc, error) {
	if pid <= 0 {
		return Proc{}, fmt.Errorf("invalid pid %d", pid)
	}
	stat, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return Proc{}, fmt.Errorf("reading process %d: %w", pid, err)
	}
	p, err := parseStat(stat)
	if err != nil {
		return Proc{}, fmt.Errorf("reading process %d: %w", pid, err)
	}
	p.PID = pid
	return p, nil
}

// parseStat reads a /proc/<pid>/stat line. The command name may hold spaces and
// parentheses, so the fields are counted from its last closing parenthesis:
// state, ppid, pgrp, session, ..., starttime (field 22).
func parseStat(stat []byte) (Proc, error) {
	_, rest, ok := bytes.CutLast(stat, []byte(")"))
	if !ok {
		return Proc{}, errors.New("no command name in stat")
	}
	fields := bytes.Fields(rest)
	const startField = 22 - 3
	if len(fields) <= startField {
		return Proc{}, fmt.Errorf("%d fields in stat", len(fields))
	}
	num := func(i int) (int64, error) { return strconv.ParseInt(string(fields[i]), 10, 64) }
	ppid, err1 := num(1)
	pgid, err2 := num(2)
	sid, err3 := num(3)
	start, err4 := num(startField)
	if err := errors.Join(err1, err2, err3, err4); err != nil {
		return Proc{}, fmt.Errorf("malformed stat: %w", err)
	}
	return Proc{PPID: int(ppid), PGID: int(pgid), SID: int(sid), Start: start}, nil
}
