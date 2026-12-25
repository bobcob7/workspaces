package mailsvc

import (
	"context"
	"sync"

	"github.com/bobcob7/workspaces/internal/mail"
)

// NotifyingStore is a Store that broadcasts, per root, after an Append or a
// Receipt succeeds, so a long-poll blocks on a channel instead of polling the
// mailbox (design §4.8). The daemon hands this one store to the service and to
// delivery, so a write by either wakes the other's waiters.
type NotifyingStore struct {
	Store

	mu    sync.Mutex
	waits map[string]chan struct{}
	// any is closed at the next write to any root; nil when nobody asked.
	any chan struct{}
	// awaiting counts the blocked ask --wait calls per root and question id.
	awaiting map[string]int
	// items makes "read the state of an item ws wrote, then write it" one step,
	// for the service and the typist. It is taken after a root's lock.
	items sync.Mutex
	// approvals are the taps on "Allow" not yet typed, by root and item id.
	// They are only here, so a restarted daemon types none.
	approvals map[string]*pendingApproval
}

// NewNotifyingStore returns s wrapped so that every successful Append or
// Receipt closes the channel Changed handed out for that root, waking the
// long-polls blocked on it. A failed or duplicate write wakes nobody.
func NewNotifyingStore(s Store) *NotifyingStore {
	return &NotifyingStore{Store: s, waits: map[string]chan struct{}{}, awaiting: map[string]int{}, approvals: map[string]*pendingApproval{}}
}

// Changed returns a channel that is closed at the next successful write to
// root's mailbox. Ask for it before reading, then read, then wait on it: a
// write between the read and the wait still closes it.
func (n *NotifyingStore) Changed(root string) <-chan struct{} {
	n.mu.Lock()
	defer n.mu.Unlock()
	ch, ok := n.waits[root]
	if !ok {
		ch = make(chan struct{})
		n.waits[root] = ch
	}
	return ch
}

// ChangedAny is Changed for every root: the channel is closed at the next
// successful write to any mailbox.
func (n *NotifyingStore) ChangedAny() <-chan struct{} {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.any == nil {
		n.any = make(chan struct{})
	}
	return n.any
}

// broadcast wakes everyone waiting on root, or on any root.
func (n *NotifyingStore) broadcast(root string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if ch, ok := n.waits[root]; ok {
		close(ch)
		delete(n.waits, root)
	}
	if n.any != nil {
		close(n.any)
		n.any = nil
	}
}

// Append stores m and wakes root's waiters. A duplicate or a refusal wakes nobody.
func (n *NotifyingStore) Append(ctx context.Context, root string, m mail.Message) (mail.Message, error) { //nolint:gocritic // hugeParam: the signature of mail.Store.
	got, err := n.Store.Append(ctx, root, m)
	if err == nil {
		n.broadcast(root)
	}
	return got, err //nolint:wrapcheck // the store's error is the answer, unchanged.
}

// Receipt records r and wakes root's waiters.
func (n *NotifyingStore) Receipt(ctx context.Context, root string, r mail.Receipt) error { //nolint:gocritic // hugeParam: the signature of mail.Store.
	err := n.Store.Receipt(ctx, root, r)
	if err == nil {
		n.broadcast(root)
	}
	return err //nolint:wrapcheck // the store's error is the answer, unchanged.
}

// awaitKey names a question within a root's mailbox.
func awaitKey(root, id string) string { return root + "\x00" + id }

// Await marks question id of root as awaited by a blocked ask --wait. Call the
// returned func once the wait is over, after it has taken any answer.
func (n *NotifyingStore) Await(root, id string) (release func()) {
	key := awaitKey(root, id)
	n.mu.Lock()
	n.awaiting[key]++
	n.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			n.mu.Lock()
			defer n.mu.Unlock()
			n.awaiting[key]--
			if n.awaiting[key] <= 0 {
				delete(n.awaiting, key)
			}
		})
	}
}

// Awaited reports whether an ask --wait is blocked on question id of root. The
// answer then belongs to that pull verb: delivery must not also frame it into
// the asker's input (design §4.3: delivered once).
func (n *NotifyingStore) Awaited(root, id string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.awaiting[awaitKey(root, id)] > 0
}
