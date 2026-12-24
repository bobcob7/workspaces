package claude

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// Overlay is a workspace's own Claude Code config directory (ADR 0085).
type Overlay struct {
	ConfigDir    string // CONFIG_DIR/state/<id>/claude
	WorkspaceDir string // CONFIG_DIR/workspaces/<id>
}

// ErrRouteUnknown is returned for a call on a session id that no listing
// has routed while a config directory's sessions couldn't be listed, the
// base's or an overlay's: the session may be in that directory, so the call
// isn't sent to the base. The CLI reports it as claude_failed.
var ErrRouteUnknown = errors.New("can't tell which Claude Code config directory runs the session")

// maxAgentLists is how many `claude agents` run at once across the overlays.
const maxAgentLists = 8

// Pool is a Client for the base config directory and one per overlay. Each
// call goes to the config directory that owns its session or directory
// (ADR 0085).
type Pool struct {
	base     *Client
	overlays func() ([]Overlay, error)
	// extraEnv is the environment, besides CLAUDE_CONFIG_DIR, that the
	// Client for a config directory runs claude with; it may be nil.
	extraEnv func(configDir string) []string
	mu       sync.Mutex
	// clients is the overlay Client for each config directory, made again
	// when its extra environment changes.
	clients map[string]poolClientEntry
	// routes is the config directory ("" for the base) that owns each
	// session id (ownerOf).
	routes map[string]string
}

// NewPool returns a Pool that routes to base and to the overlays overlays
// lists. extraEnv, when not nil, gives the environment each overlay's
// Client runs claude with besides CLAUDE_CONFIG_DIR, such as the sign-in
// token the overlay's daemon needs; Start's own environment is not enough,
// as Respawn, Send and the rest can start that daemon again (ADR 0085).
// It is called for every use of an overlay, without the pool's lock held,
// possibly from several goroutines at once, so it must be safe for that.
func NewPool(base *Client, overlays func() ([]Overlay, error), extraEnv func(configDir string) []string) *Pool {
	return &Pool{base: base, overlays: overlays, extraEnv: extraEnv, clients: map[string]poolClientEntry{}, routes: map[string]string{}}
}

// poolClientEntry is an overlay's Client and the extra environment it was
// made with.
type poolClientEntry struct {
	extra  []string
	client *Client
}

// client is the Client for config directory dir, or the base when dir is "".
// extraEnv is asked on every call, outside the pool's lock, so a rotated
// token reaches the next call; the Client is kept while the environment
// is unchanged, so its version check isn't repeated.
func (p *Pool) client(dir string) *Client {
	if dir == "" {
		return p.base
	}
	var extra []string
	if p.extraEnv != nil {
		extra = p.extraEnv(dir)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if e, ok := p.clients[dir]; ok && slices.Equal(e.extra, extra) {
		return e.client
	}
	c := p.base.WithConfigDir(dir, extra)
	p.clients[dir] = poolClientEntry{extra: extra, client: c}
	return c
}

// Route makes the next call for session id use config directory dir, the
// base's when dir is "", without listing sessions first. A caller whose
// record says which directory the session runs in routes it before the
// call, so ownership doesn't depend on listing order (ADR 0085).
func (p *Pool) Route(id, dir string) {
	p.setRoute(id, dir)
}

func (p *Pool) setRoute(id, dir string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.routes[id] = dir
}

func (p *Pool) route(id string) (string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	dir, ok := p.routes[id]
	return dir, ok
}

// overlayListed reports whether config directory dir is the base or an
// overlay that still exists. A route to one that is gone is evicted, so the
// id is looked up again and falls to the base. When the overlays can't be
// listed, the route is kept.
func (p *Pool) overlayListed(dir string) bool {
	if dir == "" {
		return true
	}
	overlays, err := p.overlays()
	if err != nil {
		return true
	}
	if slices.ContainsFunc(overlays, func(o Overlay) bool { return o.ConfigDir == dir }) {
		return true
	}
	p.dropRoutesTo(dir)
	return false
}

// dropRoutesTo forgets the routes to config directory dir.
func (p *Pool) dropRoutesTo(dir string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for id, d := range p.routes {
		if d == dir {
			delete(p.routes, id)
		}
	}
}

// clientFor is the Client that runs session id. An unknown id, or one routed
// to an overlay that is gone, is looked up once by listing every session;
// one still unknown is the base's, but only when every config directory
// was listed. Otherwise the session may be in one that failed, and a call
// to the base would answer ErrNoSession, which callers such as `ws rm`
// take for a session that is gone: the result is ErrRouteUnknown.
func (p *Pool) clientFor(ctx context.Context, id string) (*Client, error) {
	if dir, ok := p.route(id); ok && p.overlayListed(dir) {
		return p.client(dir), nil
	}
	_, failed, err := p.listAll(ctx, ListOptions{All: true})
	if err != nil {
		return nil, fmt.Errorf("%w %s: %w", ErrRouteUnknown, id, err)
	}
	if dir, ok := p.route(id); ok {
		return p.client(dir), nil
	}
	if len(failed) > 0 {
		return nil, fmt.Errorf("%w %s: listing %s failed", ErrRouteUnknown, id, strings.Join(failed, ", "))
	}
	return p.base, nil
}

// clientForWorkspace is the Client whose config owns dir: the overlay whose
// workspace directory contains dir, else the base.
func (p *Pool) clientForWorkspace(dir string) (*Client, error) {
	overlays, err := p.sortedOverlays()
	if err != nil {
		return nil, err
	}
	want := resolved(dir)
	for _, o := range overlays {
		if withinDir(want, resolved(o.WorkspaceDir)) {
			return p.client(o.ConfigDir), nil
		}
	}
	return p.base, nil
}

// sortedOverlays is the overlays in ConfigDir order.
func (p *Pool) sortedOverlays() ([]Overlay, error) {
	overlays, err := p.overlays()
	if err != nil {
		return nil, err
	}
	slices.SortFunc(overlays, func(a, b Overlay) int {
		return cmp.Compare(a.ConfigDir, b.ConfigDir)
	})
	return overlays, nil
}

// withinDir reports whether dir is root or below it.
func withinDir(dir, root string) bool {
	return dir == root || strings.HasPrefix(dir, root+string(filepath.Separator))
}

// ownerOf is the config directory that owns a session whose cwd is cwd: the
// ConfigDir of the overlay whose workspace directory contains cwd (symlinks
// resolved), else "" for the base. overlays is in ConfigDir order.
func ownerOf(overlays []Overlay, cwd string) string {
	want := resolved(cwd)
	for _, o := range overlays {
		if withinDir(want, resolved(o.WorkspaceDir)) {
			return o.ConfigDir
		}
	}
	return ""
}

// Agents lists every session once: the base's, then the overlays' that the
// base didn't list, each under the config directory that owns it (ownerOf).
// At most maxAgentLists overlays are listed at a time. A base error is
// returned; an overlay's error is logged and its sessions are left out.
func (p *Pool) Agents(ctx context.Context, opts ListOptions) ([]Session, error) {
	sessions, _, err := p.listAll(ctx, opts)
	return sessions, err
}

// listAll is Agents, and the config directories of the overlays whose
// listing failed. It routes each session it returns to its owner.
func (p *Pool) listAll(ctx context.Context, opts ListOptions) (sessions []Session, failed []string, err error) {
	base, err := p.base.Agents(ctx, opts)
	if err != nil {
		return nil, nil, err
	}
	overlays, err := p.sortedOverlays()
	if err != nil {
		return nil, nil, err
	}
	p.dropRoutesExcept(overlays)
	listed := make([][]Session, len(overlays))
	errs := make([]error, len(overlays))
	runLimited(len(overlays), maxAgentLists, func(i int) {
		listed[i], errs[i] = p.listOverlay(ctx, overlays[i].ConfigDir, opts)
	})
	for i := range errs {
		if errs[i] != nil {
			failed = append(failed, overlays[i].ConfigDir)
		}
	}
	sessions = ownedSessions(overlays, append([][]Session{base}, listed...))
	for i := range sessions {
		p.setRoute(sessions[i].ID, sessions[i].ConfigDir)
	}
	return sessions, failed, nil
}

// ownedSessions is one entry per session id, in the order the listings first
// give it. listings[0] is the base's, the rest the overlays' in overlay order,
// each session marked with the config directory it was listed under. A
// session is taken from its owner's listing (ownerOf), when that has it,
// else from the first listing that does; either way its ConfigDir is the
// owner, so the result never depends on which listing answered first.
func ownedSessions(overlays []Overlay, listings [][]Session) []Session {
	var ids []string
	copies := make(map[string][]Session)
	for _, group := range listings {
		for i := range group {
			if _, ok := copies[group[i].ID]; !ok {
				ids = append(ids, group[i].ID)
			}
			copies[group[i].ID] = append(copies[group[i].ID], group[i])
		}
	}
	sessions := make([]Session, 0, len(ids))
	for _, id := range ids {
		cs := copies[id]
		owner := ownerOf(overlays, cs[0].Cwd)
		pick := cs[0]
		for i := range cs {
			if cs[i].ConfigDir == owner {
				pick = cs[i]
				break
			}
		}
		pick.ConfigDir = owner
		sessions = append(sessions, pick)
	}
	return sessions
}

// dropRoutesExcept forgets the routes to overlays missing from overlays.
func (p *Pool) dropRoutesExcept(overlays []Overlay) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for id, dir := range p.routes {
		if dir != "" && !slices.ContainsFunc(overlays, func(o Overlay) bool { return o.ConfigDir == dir }) {
			delete(p.routes, id)
		}
	}
}

// listOverlay lists the sessions of the config directory dir, each marked
// with it. An error is logged and returned, with no sessions.
func (p *Pool) listOverlay(ctx context.Context, dir string, opts ListOptions) ([]Session, error) {
	sessions, err := p.client(dir).Agents(ctx, opts)
	if err != nil {
		p.base.log.DebugContext(ctx, "listing an overlay's sessions", slog.String("config_dir", dir), slog.Any("error", err))
		return nil, err
	}
	for i := range sessions {
		sessions[i].ConfigDir = dir
	}
	return sessions, nil
}

// runLimited calls fn for each index in [0, n), at most limit at a time,
// and returns once all have returned.
func runLimited(n, limit int, fn func(i int)) {
	slots := make(chan struct{}, limit)
	var wg sync.WaitGroup
	for i := range n {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			fn(i)
		})
	}
	wg.Wait()
}

// Start starts a session in opts.ConfigDir's config, or the base's when it
// is empty, and routes the new session there.
//
//nolint:gocritic // hugeParam: claudeClient.Start takes StartOptions by value.
func (p *Pool) Start(ctx context.Context, opts StartOptions) (Started, error) {
	started, err := p.client(opts.ConfigDir).Start(ctx, opts)
	if err == nil {
		p.setRoute(started.ID, opts.ConfigDir)
	}
	return started, err
}

// Attach runs `claude attach` for session id in the config that lists it.
// It returns ErrRouteUnknown when id is unrouted and a listing failed (the
// base's or an overlay's).
func (p *Pool) Attach(ctx context.Context, id string) error {
	c, err := p.clientFor(ctx, id)
	if err != nil {
		return err
	}
	return c.Attach(ctx, id)
}

// Stop stops session id in the config that lists it.
// It returns ErrRouteUnknown when id is unrouted and a listing failed (the
// base's or an overlay's).
func (p *Pool) Stop(ctx context.Context, id string) error {
	c, err := p.clientFor(ctx, id)
	if err != nil {
		return err
	}
	return c.Stop(ctx, id)
}

// Remove removes session id in the config that lists it.
// It returns ErrRouteUnknown when id is unrouted and a listing failed (the
// base's or an overlay's).
func (p *Pool) Remove(ctx context.Context, id string) error {
	c, err := p.clientFor(ctx, id)
	if err != nil {
		return err
	}
	return c.Remove(ctx, id)
}

// Respawn respawns session id in the config that lists it.
// It returns ErrRouteUnknown when id is unrouted and a listing failed (the
// base's or an overlay's).
func (p *Pool) Respawn(ctx context.Context, id string) error {
	c, err := p.clientFor(ctx, id)
	if err != nil {
		return err
	}
	return c.Respawn(ctx, id)
}

// Logs returns session id's log from the config that lists it.
// It returns ErrRouteUnknown when id is unrouted and a listing failed (the
// base's or an overlay's).
func (p *Pool) Logs(ctx context.Context, id string) (string, error) {
	c, err := p.clientFor(ctx, id)
	if err != nil {
		return "", err
	}
	return c.Logs(ctx, id)
}

// Send sends a message to s in s.ConfigDir's config when it is set, else in
// the config that lists s.ID.
// In the latter case it returns ErrRouteUnknown when s.ID is unrouted and a
// listing failed (the base's or an overlay's).
func (p *Pool) Send(ctx context.Context, s *Session, message string) error {
	if s.ConfigDir != "" {
		return p.client(s.ConfigDir).Send(ctx, s, message)
	}
	c, err := p.clientFor(ctx, s.ID)
	if err != nil {
		return err
	}
	return c.Send(ctx, s, message)
}

// Trust trusts dir in the config of the overlay whose workspace contains
// it, else in the base's.
func (p *Pool) Trust(ctx context.Context, dir, root string, record func(dir string, created bool) error) error {
	c, err := p.clientForWorkspace(dir)
	if err != nil {
		return err
	}
	return c.Trust(ctx, dir, root, record)
}

// Trusted reports whether dir is trusted in the config Trust writes for it.
func (p *Pool) Trusted(dir string) (bool, error) {
	c, err := p.clientForWorkspace(dir)
	if err != nil {
		return false, err
	}
	return c.Trusted(dir)
}

// Untrust undoes Trust for dir in the same config Trust used. It finds the
// overlay by listing them, so callers must untrust before they remove the
// workspace's overlay; after that it reaches the base's config instead.
func (p *Pool) Untrust(dir string, created bool) error {
	c, err := p.clientForWorkspace(dir)
	if err != nil {
		return err
	}
	return c.Untrust(dir, created)
}

// StopDaemon stops the base's background service, then each overlay's. It
// tries all of them and returns the first error.
func (p *Pool) StopDaemon(ctx context.Context) error {
	first := p.base.StopDaemon(ctx)
	overlays, err := p.sortedOverlays()
	if err != nil {
		return keepFirst(first, err)
	}
	for _, o := range overlays {
		first = keepFirst(first, p.client(o.ConfigDir).StopDaemon(ctx))
	}
	return first
}

// keepFirst is first when it is set, else err.
func keepFirst(first, err error) error {
	if first != nil {
		return first
	}
	return err
}

// Check checks the base's claude (ADR 0024).
func (p *Pool) Check(ctx context.Context) error {
	return p.base.Check(ctx)
}

// Version is the base's claude release number (see Client.Version).
func (p *Pool) Version(ctx context.Context) (string, error) {
	return p.base.Version(ctx)
}

// SignedIn reports whether claude is signed in with dir and extra (see
// Client.SignedIn). It always uses the base.
func (p *Pool) SignedIn(ctx context.Context, dir string, extra []string) (bool, string, error) {
	return p.base.SignedIn(ctx, dir, extra)
}

// RunDaemon runs the base's background service.
func (p *Pool) RunDaemon(ctx context.Context) (int, error) {
	return p.base.RunDaemon(ctx)
}

// DaemonStatus reports the base's background service.
func (p *Pool) DaemonStatus(ctx context.Context) (DaemonStatus, error) {
	return p.base.DaemonStatus(ctx)
}

// DaemonStatusIn reports the background service of config directory dir:
// an overlay's own, or the base's when dir is "".
func (p *Pool) DaemonStatusIn(ctx context.Context, dir string) (DaemonStatus, error) {
	return p.client(dir).DaemonStatus(ctx)
}

// JobExists reports whether the base has session id's directory.
func (p *Pool) JobExists(id string) (bool, error) {
	return p.base.JobExists(id)
}

// UsageLimit is the base's UsageLimit.
func (p *Pool) UsageLimit(s *Session, message string) (*Limit, error) {
	return p.base.UsageLimit(s, message)
}

// Model is the base's Model.
func (p *Pool) Model(s *Session) (string, error) {
	return p.base.Model(s)
}

// Recorded is the base's Recorded.
func (p *Pool) Recorded(s *Session, message string, since time.Time) (bool, error) {
	return p.base.Recorded(s, message, since)
}
