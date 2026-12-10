package claudehost

import (
	"context"
	"io"
	"io/fs"
	"syscall"
	"time"

	"github.com/bobcob7/workspaces/internal/claude"
)

// fileReader reads a token file. osFiles is the real one.
// headlessStarter starts a headless claude; ClientStarter is the real one.
// headlessProcess is a running one.
//
//go:generate go tool moq -out moq_test.go . fileReader headlessStarter headlessProcess processReader
type fileReader interface {
	Stat(path string) (fs.FileInfo, error)
	// Open opens a token file; its checks and its read use the one handle.
	Open(path string) (fs.File, error)
	// Glob lists the paths matching pattern, to find a conversation on disk.
	Glob(pattern string) ([]string, error)
}

// processReader reads a process's start time; proc.Reader is the real one.
type processReader interface {
	StartTime(pid int) (time.Time, error)
}

type headlessStarter interface {
	StartHeadless(ctx context.Context, spec *claude.HeadlessSpec) (headlessProcess, error)
}

type headlessProcess interface {
	Stdin() io.WriteCloser
	Stdout() io.Reader
	Stderr() io.Reader
	PID() int
	// Signal sends sig to the process's whole group.
	Signal(sig syscall.Signal) error
	Wait() (int, error)
}
