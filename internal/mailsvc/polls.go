package mailsvc

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/bobcob7/workspaces/internal/mailapi"
)

// maxLongPolls is how many blocked long-polls (inbox, wait, watch) one
// identity may hold at once (design §4.9).
const maxLongPolls = 4

// pollSet counts the blocked long-polls of each identity.
type pollSet struct {
	mu    sync.Mutex
	slots map[string]int
}

func newPollSet() *pollSet { return &pollSet{slots: map[string]int{}} }

func (p *pollSet) active(key string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.slots[key]
}

// acquire takes a slot for key, or is rate_limited when it holds the maximum.
// The release func gives the slot back; call it once.
func (p *pollSet) acquire(key string) (release func(), err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.slots[key] >= maxLongPolls {
		return nil, mailapi.Errorf(mailapi.CodeRateLimited, "%d long-polls are already waiting for you; finish one first", maxLongPolls)
	}
	p.slots[key]++
	var once sync.Once
	return func() {
		once.Do(func() {
			p.mu.Lock()
			defer p.mu.Unlock()
			p.slots[key]--
			if p.slots[key] == 0 {
				delete(p.slots, key)
			}
		})
	}, nil
}

// pollKey is the identity a long-poll is counted against.
func pollKey(c Identity) string {
	if c.Kind == mailapi.KindPerson {
		return mailapi.KindPerson
	}
	return c.Kind + ":" + c.Workspace
}

// longPoll is one blocking request: its slot, its timer and its wake-ups.
type longPoll struct {
	polls   *pollSet
	key     string
	wait    time.Duration
	timer   *time.Timer
	release func()
}

// newPoll starts a long-poll of at most wait for c. Call done when finished.
func (s *Service) newPoll(c Identity, wait time.Duration) *longPoll {
	return &longPoll{polls: s.polls, key: pollKey(c), wait: wait}
}

// block waits for a wake-up on changed, the end of the wait or ctx. It takes
// the identity's slot the first time it is called (rate_limited when all are
// taken). timedOut is true when the wait has passed.
func (p *longPoll) block(ctx context.Context, changed <-chan struct{}) (timedOut bool, err error) {
	if p.release == nil {
		if p.release, err = p.polls.acquire(p.key); err != nil {
			return false, err
		}
		p.timer = time.NewTimer(p.wait)
	}
	select {
	case <-changed:
		return false, nil
	case <-p.timer.C:
		return true, nil
	case <-ctx.Done():
		return false, fmt.Errorf("waiting for mail: %w", ctx.Err())
	}
}

// done gives the slot back and stops the timer.
func (p *longPoll) done() {
	if p.timer != nil {
		p.timer.Stop()
	}
	if p.release != nil {
		p.release()
	}
}
