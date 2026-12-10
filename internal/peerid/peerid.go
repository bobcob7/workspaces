// Package peerid tells which process is on the other end of a unix socket, and
// where it sits in the process table (design §4.10 of agent-comms).
//
// The daemon uses it to bind a mail request to a session it started. The
// ADR 0096 security note applies to everything here, and is quoted: "a
// guardrail against mistakes and against a child under the strict policy, not a
// boundary against arbitrary code of the same OS user (it can connect to the
// socket, detach from its process group and claim an unbound identity, or read
// files the policy does not deny), nor against a child under `auto` or
// `bypass` acting on its parent's request. Not isolated at all on Windows,
// where the socket has no peer pid." A process that detaches from the
// session's process tree (a double fork that reparents it to init) is unbound;
// on Windows every connection is unbound
// (ErrUnsupported).
package peerid

import "errors"

// ErrUnsupported is returned where the platform can't tell a peer's pid or
// read the process table (Windows).
var ErrUnsupported = errors.New("peer identity is not supported on this platform")

// Proc is one process as the operating system describes it.
type Proc struct {
	PID  int
	PPID int
	PGID int // process group id
	SID  int // session id
	// Start identifies the process's start in an opaque, comparable unit (clock
	// ticks since boot on Linux): two reads of one process agree, and a
	// different process that reuses the pid differs.
	Start int64
}
