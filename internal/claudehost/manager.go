package claudehost

import (
	"context"
	"fmt"
	"maps"
	"slices"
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
	starting map[string]chan struct{} // ids being built and opened; closed when done
}

// NewManager returns a Manager that builds sessions with factory. Shutdown
// waits at most shutdownWait (0 = 10 s) for the sessions to end.
func NewManager(factory SessionFactory, shutdownWait time.Duration) *Manager {
	if shutdownWait <= 0 {
		shutdownWait = defaultShutdownWait
	}
	return &Manager{factory: factory, shutdownWait: shutdownWait, sessions: map[string]*Session{}, starting: map[string]chan struct{}{}}
}

// Start opens the session of workspace id: a new run starts its first turn.
// A session that is already live is left alone. Starts of one id are
// serialized, so two callers never build and open it twice; a caller that
// waited on another's start finds it live, or tries itself if it failed.
func (m *Manager) Start(ctx context.Context, id string) error {
	for {
		m.mu.Lock()
		if s := m.sessions[id]; s != nil && s.Live() {
			m.mu.Unlock()
			return nil
		}
		wait, busy := m.starting[id]
		if !busy {
			m.starting[id] = make(chan struct{})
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
		m.mu.Lock()
		close(m.starting[id])
		delete(m.starting, id)
		m.mu.Unlock()
	}()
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
// bounded by the shutdown wait. Their exit stays unset. It returns the ids
// of the sessions that did not end, sorted.
func (m *Manager) Shutdown(ctx context.Context) (unfinished []string) {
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
