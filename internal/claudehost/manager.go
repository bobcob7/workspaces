package claudehost

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/bobcob7/workspaces/internal/session"
)

var errManagerClosed = errors.New("the daemon is shutting down")

// SessionFactory builds the Session of workspace id: its files, run and
// environment. The daemon supplies it.
type SessionFactory func(ctx context.Context, id string) (*Session, error)

// Manager holds the daemon's headless sessions, one per workspace id.
type Manager struct {
	factory      SessionFactory
	shutdownWait time.Duration

	mu       sync.Mutex
	sessions map[string]*Session
	starting map[string]chan struct{} // ids being built and opened; closed when done
	cancels  map[string]context.CancelFunc
	closing  bool // Shutdown has begun: no new start
}

// NewManager returns a Manager that builds sessions with factory. Shutdown
// waits at most shutdownWait (0 = 10 s) for the sessions to end.
func NewManager(factory SessionFactory, shutdownWait time.Duration) *Manager {
	if shutdownWait <= 0 {
		shutdownWait = defaultShutdownWait
	}
	return &Manager{factory: factory, shutdownWait: shutdownWait, sessions: map[string]*Session{}, starting: map[string]chan struct{}{}, cancels: map[string]context.CancelFunc{}}
}

// Start opens the session of workspace id: a new run starts its first turn.
// A session that is already live is left alone. Starts of one id are
// serialized, so two callers never build and open it twice; a caller that
// waited on another's start finds it live, or tries itself if it failed.
func (m *Manager) Start(ctx context.Context, id string) error {
	var (
		cancel   context.CancelFunc
		startCtx context.Context
	)
	for {
		m.mu.Lock()
		if m.closing {
			m.mu.Unlock()
			return fmt.Errorf("starting the session of %s: %w", id, errManagerClosed)
		}
		if s := m.sessions[id]; s != nil && s.Live() {
			m.mu.Unlock()
			return nil
		}
		wait, busy := m.starting[id]
		if !busy {
			m.starting[id] = make(chan struct{})
			// Shutdown cancels this start; the caller's ctx still bounds it.
			startCtx, cancel = context.WithCancel(ctx) //nolint:fatcontext // ctx is the caller's; this runs once, then the loop breaks.
			m.cancels[id] = cancel
			m.mu.Unlock()
			break
		}
		m.mu.Unlock()
		select {
		case <-wait:
		case <-ctx.Done():
			return fmt.Errorf("waiting for the session of %s to start: %w", id, ctx.Err())
		}
	}
	defer func() {
		cancel()
		m.mu.Lock()
		close(m.starting[id])
		delete(m.starting, id)
		delete(m.cancels, id)
		m.mu.Unlock()
	}()
	s, err := m.factory(startCtx, id)
	if err != nil {
		return fmt.Errorf("building the session of %s: %w", id, err)
	}
	if err = s.Open(startCtx); err != nil {
		return fmt.Errorf("opening the session of %s: %w", id, err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if s.Live() {
		m.sessions[id] = s
	} else {
		delete(m.sessions, id)
	}
	return nil
}

// Resume reopens the session of workspace id after a daemon boot: it comes
// back idle, with an interrupted turn recorded if one was cut off.
func (m *Manager) Resume(ctx context.Context, id string) error { return m.Start(ctx, id) }

// Send writes text as the next user turn of workspace id's session.
func (m *Manager) Send(ctx context.Context, id, text string) (session.Sent, error) {
	s, err := m.get(id)
	if err != nil {
		return session.Sent{}, err
	}
	return s.Send(ctx, text)
}

// Deliver writes the messages the mailbox holds for workspace id's session now.
func (m *Manager) Deliver(ctx context.Context, id string) (session.Delivery, error) {
	s, err := m.get(id)
	if err != nil {
		return session.Delivery{}, err
	}
	return s.Deliver(ctx)
}

// Notify wakes the delivery loop of workspace id's session. A workspace with
// no session has nothing to wake.
func (m *Manager) Notify(id string) {
	if s, err := m.get(id); err == nil {
		s.Notify()
	}
}

// Interrupt ends the turn in flight of workspace id's session.
func (m *Manager) Interrupt(ctx context.Context, id string) error {
	s, err := m.get(id)
	if err != nil {
		return err
	}
	return s.Interrupt(ctx)
}

// Approve answers the pending approval of workspace id's session.
func (m *Manager) Approve(ctx context.Context, id string, d session.Decision) error {
	s, err := m.get(id)
	if err != nil {
		return err
	}
	return s.Approve(ctx, d)
}

// Stop is the person's stop of workspace id's session; the session is
// forgotten once it ends.
func (m *Manager) Stop(ctx context.Context, id string) error {
	s, err := m.get(id)
	if err != nil {
		return err
	}
	if err = s.Stop(ctx); err != nil {
		return err
	}
	m.mu.Lock()
	delete(m.sessions, id)
	m.mu.Unlock()
	return nil
}

// Shutdown ends every session for the daemon's own shutdown, in parallel,
// bounded by the shutdown wait. Their exit stays unset. New starts are
// refused from the first call, and starts in flight are cancelled and waited
// for first. It returns the ids
// of the sessions that did not end, sorted.
func (m *Manager) Shutdown(ctx context.Context) (unfinished []string) {
	m.mu.Lock()
	m.closing = true
	waits := make([]chan struct{}, 0, len(m.starting))
	for id, wait := range m.starting {
		m.cancels[id]()
		waits = append(waits, wait)
	}
	m.mu.Unlock()
	// A start in flight registers its session before it closes its channel,
	// so once they are all done the snapshot below holds every session.
	for _, wait := range waits {
		select {
		case <-wait:
		case <-ctx.Done():
		}
	}
	m.mu.Lock()
	all := make(map[string]*Session, len(m.sessions))
	maps.Copy(all, m.sessions)
	m.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, m.shutdownWait+time.Second)
	defer cancel()
	var (
		wg sync.WaitGroup
		mu sync.Mutex
	)
	for id, s := range all {
		wg.Go(func() {
			if err := s.Shutdown(ctx); err != nil && s.Live() {
				mu.Lock()
				unfinished = append(unfinished, id)
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	slices.Sort(unfinished)
	return unfinished
}

// Live reports whether workspace id has a running session.
func (m *Manager) Live(id string) bool {
	m.mu.Lock()
	s := m.sessions[id]
	m.mu.Unlock()
	return s != nil && s.Live()
}

func (m *Manager) get(id string) (*Session, error) {
	m.mu.Lock()
	s := m.sessions[id]
	m.mu.Unlock()
	if s == nil {
		return nil, fmt.Errorf("session %s: %w", id, session.ErrNoSession)
	}
	return s, nil
}
