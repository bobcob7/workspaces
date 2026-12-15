// Package capwriter holds the capped stdout writer shared by the packages
// that run a child process (internal/git, internal/gh).
package capwriter

import "bytes"

// Writer keeps the first limit bytes written to it. A write past the limit
// sets Overflowed, calls onOverflow once and drops the excess, still
// reporting the write as complete so the child isn't cut off by an error.
// onOverflow is meant to cancel the child's context, so the child is killed
// instead of drained. Callers choose to truncate (keep Bytes) or to fail
// (check Overflowed). It isn't safe for concurrent use; exec calls Write from
// one goroutine.
type Writer struct {
	buf        bytes.Buffer
	limit      int
	overflow   bool
	onOverflow func()
}

// New returns a Writer capped at limit bytes. onOverflow may be nil.
func New(limit int, onOverflow func()) *Writer {
	return &Writer{limit: limit, onOverflow: onOverflow}
}

// Write implements io.Writer.
func (w *Writer) Write(p []byte) (int, error) {
	n := len(p)
	room := max(w.limit-w.buf.Len(), 0)
	if n > room {
		p = p[:room]
		if !w.overflow {
			w.overflow = true
			if w.onOverflow != nil {
				w.onOverflow()
			}
		}
	}
	w.buf.Write(p)
	return n, nil
}

// Bytes returns what was kept.
func (w *Writer) Bytes() []byte { return w.buf.Bytes() }

// Overflowed reports whether more than limit bytes were written.
func (w *Writer) Overflowed() bool { return w.overflow }
