package claudehost

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/bobcob7/workspaces/internal/atomicfile"
)

const (
	// maxInboxFile is the most one inbox file may hold (design 5.3).
	maxInboxFile = 64 << 10
	inboxBadDir  = "bad"
)

var errInboxItemTooBig = errors.New("the inbox item is larger than 64 KiB")

// inboxSeq orders items put in the same nanosecond by one process.
var inboxSeq atomic.Uint64 //nolint:gochecknoglobals // a process-wide counter for file names.

// Inbox is the runner's inbox directory, state/<id>/runner/inbox: the
// daemon's routes put items in it and the host takes them out.
type Inbox struct {
	Dir string
	Log *slog.Logger // for files moved to bad/; nil logs nothing
}

// InboxItem is one message to the host: a user turn (Type "user") or the
// answer to an approval request (Type "approve").
type InboxItem struct {
	Type      string `json:"type"`
	Text      string `json:"text,omitzero"`
	RequestID string `json:"request_id,omitzero"`
	Allow     bool   `json:"allow,omitzero"`
	Message   string `json:"message,omitzero"`
}

// Put writes item as <unix-nanos>-<seq>.json through a temp file and a
// rename, so Take never reads half an item.
func (b Inbox) Put(item InboxItem) error {
	data, err := json.Marshal(item)
	if err != nil {
		return fmt.Errorf("encoding the inbox item: %w", err)
	}
	if len(data) > maxInboxFile {
		return errInboxItemTooBig
	}
	if err = os.MkdirAll(b.Dir, 0o700); err != nil {
		return fmt.Errorf("creating the inbox: %w", err)
	}
	name := fmt.Sprintf("%d-%06d.json", time.Now().UnixNano(), inboxSeq.Add(1))
	if err = atomicfile.Write(filepath.Join(b.Dir, name), data, 0o600); err != nil {
		return fmt.Errorf("writing the inbox item: %w", err)
	}
	return nil
}

// Take reads and deletes every item, in name order. A file that is too big
// or isn't an item is moved to bad/ and logged, and the rest are still
// returned.
func (b Inbox) Take() ([]InboxItem, error) {
	entries, err := os.ReadDir(b.Dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading the inbox: %w", err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") && !strings.HasPrefix(e.Name(), ".") {
			names = append(names, e.Name())
		}
	}
	slices.Sort(names)
	var items []InboxItem
	for _, name := range names {
		item, ok, err := b.take(name)
		if err != nil {
			return items, err
		}
		if ok {
			items = append(items, item)
		}
	}
	return items, nil
}

// take reads and removes one file. ok is false for a file it moved to bad/
// or that is already gone.
func (b Inbox) take(name string) (InboxItem, bool, error) {
	path := filepath.Join(b.Dir, name)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return InboxItem{}, false, nil
	}
	if err != nil {
		return InboxItem{}, false, fmt.Errorf("reading inbox file %s: %w", name, err)
	}
	var item InboxItem
	switch {
	case len(data) > maxInboxFile:
		err = errInboxItemTooBig
	default:
		err = json.Unmarshal(data, &item)
	}
	if err != nil {
		return InboxItem{}, false, b.quarantine(name, err)
	}
	if err = os.Remove(path); err != nil {
		return InboxItem{}, false, fmt.Errorf("removing inbox file %s: %w", name, err)
	}
	return item, true, nil
}

// quarantine moves a bad file to bad/ and logs why. It returns nil: a bad
// file is not the caller's failure.
func (b Inbox) quarantine(name string, cause error) error {
	bad := filepath.Join(b.Dir, inboxBadDir)
	if err := os.MkdirAll(bad, 0o700); err != nil {
		return fmt.Errorf("creating the inbox's bad directory: %w", err)
	}
	if err := os.Rename(filepath.Join(b.Dir, name), filepath.Join(bad, name)); err != nil {
		return fmt.Errorf("moving inbox file %s to bad: %w", name, err)
	}
	if b.Log != nil {
		b.Log.Warn("moved an unreadable inbox file to bad", "file", name, "error", cause.Error())
	}
	return nil
}
