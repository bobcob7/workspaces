package claudehost

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/bobcob7/workspaces/internal/session"
)

// SessionFactory builds the Session of workspace id: its files, run and
// environment. The daemon supplies it.
type SessionFactory func(ctx context.Context, id string) (*Session, error)

// Manager holds the daemon's headless sessions, one per workspace id.
type Manager struct {
	factory      SessionFactory
	shutdownWait time.Duration

	mu       sync.Mutex
	sessions map[string]*Session
}

// NewManager returns a Manager that builds sessions with factory. Shutdown
// waits at most shutdownWait (0 = 10 s) for the sessions to end.
func NewManager(factory SessionFactory, shutdownWait time.Duration) *Manager {
	if shutdownWait <= 0 {
		shutdownWait = defaultShutdownWait
	}
	return &Manager{factory: factory, shutdownWait: shutdownWait, sessions: map[string]*Session{}}
}

// Start opens the session of workspace id: a new run starts its first turn.
// A session that is already live is left alone.
func (m *Manager) Start(ctx context.Context, id string) error {
	if m.Live(id) {
		return nil
	}
	s, err := m.factory(ctx, id)
	if err != nil {
		return fmt.Errorf("building the session of %s: %w", id, err)
	}
	if err = s.Open(ctx); err != nil {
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
func (m *Manager) Send(ctx context.Context, id, text string) error {
	s, err := m.get(id)
	if err != nil {
		return err
	}
	return s.Send(ctx, text)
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
// bounded by the shutdown wait. Their exit stays unset.
func (m *Manager) Shutdown(ctx context.Context) {
	m.mu.Lock()
	all := make([]*Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		all = append(all, s)
	}
	m.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, m.shutdownWait+time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for _, s := range all {
		wg.Go(func() { _ = s.Shutdown(ctx) })
	}
	wg.Wait()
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
