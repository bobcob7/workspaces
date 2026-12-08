// Package peerid tells which process is on the other end of a unix socket, and
// where it sits in the process table (design §4.10 of agent-comms).
//
// The daemon uses it to bind a mail request to a session it started. The
// ADR 0096 security note applies to everything here: this is a guardrail
// against mistakes and against a child under the strict permission policy, not
// a boundary against arbitrary code of the same user, which can leave its
// process group and then claim any workspace that has no daemon-held session.
// On Windows there is no peer pid, so every connection is unbound.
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
