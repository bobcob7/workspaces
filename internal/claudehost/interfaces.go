package claudehost

import (
	"context"
	"io"
	"io/fs"
	"syscall"
	"time"

	"github.com/bobcob7/workspaces/internal/claude"
	"github.com/bobcob7/workspaces/internal/mail"
)

// fileReader reads a token file. osFiles is the real one.
// headlessStarter starts a headless claude; ClientStarter is the real one.
// headlessProcess is a running one.
//
//go:generate go tool moq -out moq_test.go . fileReader headlessStarter headlessProcess processReader mailbox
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

// mailbox is the part of mail.Store a session uses: it stores a person's
// message before writing it and records each state it reaches (design §6.2).
type mailbox interface {
	Append(ctx context.Context, root string, m mail.Message) (mail.Message, error)
	Query(ctx context.Context, root string, q mail.Query) ([]mail.Entry, error)
	Receipt(ctx context.Context, root string, r mail.Receipt) error
}
