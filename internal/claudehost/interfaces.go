package claudehost

import (
	"context"
	"io"
	"io/fs"
	"syscall"

	"github.com/bobcob7/workspaces/internal/claude"
)

// fileReader reads a token file. osFiles is the real one.
// headlessStarter starts a headless claude; ClientStarter is the real one.
// headlessProcess is a running one.
//
//go:generate go tool moq -out moq_test.go . fileReader headlessStarter headlessProcess
type fileReader interface {
	Stat(path string) (fs.FileInfo, error)
	ReadFile(path string) ([]byte, error)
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
