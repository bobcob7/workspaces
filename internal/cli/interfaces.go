package cli

import (
	"context"
	"crypto/tls"

	"github.com/bobcob7/workspaces/internal/cache"
	"github.com/bobcob7/workspaces/internal/claude"
	"github.com/bobcob7/workspaces/internal/config"
	"github.com/bobcob7/workspaces/internal/daemon"
	"github.com/bobcob7/workspaces/internal/envproto"
	"github.com/bobcob7/workspaces/internal/gate"
	"github.com/bobcob7/workspaces/internal/gh"
	"github.com/bobcob7/workspaces/internal/lifetime"
	"github.com/bobcob7/workspaces/internal/lockfile"
	"github.com/bobcob7/workspaces/internal/loop"
	"github.com/bobcob7/workspaces/internal/mailapi"
	"github.com/bobcob7/workspaces/internal/repo"
	"github.com/bobcob7/workspaces/internal/session"
	"github.com/bobcob7/workspaces/internal/shell"
	"github.com/bobcob7/workspaces/internal/workspace"
)

//go:generate go tool moq -out moq_test.go . configLoader repoCache workspaceStore lifetimeManager shellRunner claudeClient ghClient runnerDaemon envBroker envClient environmentCaller scopeCaller terminalOpener remoteTerminal mailClient

// configLoader resolves CONFIG_DIR and reads config.toml.
type configLoader interface {
	Load(configDir string) (config.Paths, config.Config, error)
}

// repoCache is the repo cache the ws cache commands work on.
type repoCache interface {
	Resolve(ctx context.Context, sp *repo.Spec) (cache.Resolution, error)
	Lookup(ctx context.Context, sp *repo.Spec) (cache.Resolution, error)
	Add(ctx context.Context, id repo.ID, upstream string) (bool, error)
	Fetch(ctx context.Context, id repo.ID) error
	ResolveRef(ctx context.Context, id repo.ID, ref string) (cache.Ref, error)
	ChangedFiles(ctx context.Context, id repo.ID, base, head string) ([]string, error)
	PullHead(ctx context.Context, id repo.ID, number int) (string, error)
	FetchEach(ctx context.Context, ids []repo.ID) []error
	IDs() ([]repo.ID, error)
	List(ctx context.Context) ([]cache.Entry, error)
	Search(ctx context.Context, query string, limit int, refs bool) ([]cache.Match, error)
	Refs(ctx context.Context, id repo.ID) (cache.RefListing, error)
	Remove(ctx context.Context, id repo.ID) error
	Prune(ctx context.Context, keep func(id repo.ID, commit string) (bool, error), dryRun bool) ([]cache.PrunedRef, error)
	Publish(ctx context.Context, id repo.ID, name, srcDir, owner string, force bool) (cache.PublishedBranch, error)
	Branches(ctx context.Context, id repo.ID) ([]cache.Branch, error)
	PruneBranches(ctx context.Context, keep func(b cache.Branch) (bool, error), dryRun bool) ([]cache.PrunedBranch, error)
	Path(id repo.ID) string
	Warnings() []string
}

// workspaceStore is the set of workspaces.
type workspaceStore interface {
	UsesCommit(id, commit string) (bool, error)
	UsesBranch(id, name, owner string) (bool, error)
	Create(ctx context.Context, opts workspace.CreateOptions) (workspace.Workspace, *lockfile.Lock, error)
	List() ([]workspace.Workspace, error)
	Find(arg string) (workspace.Workspace, error)
	Containing(dir string) (workspace.Workspace, error)
	Session(id string) (workspace.Session, error)
	RecordSession(id string, kind workspace.SessionKind, claudeSessionID string) error
	RecordRunnerSession(id, runnerSessionID string) error
	RecordAgentSession(id string, a workspace.AgentSession) error
	RecordTrust(id, dir string, createdEntry bool) error
	Trust(id string) (workspace.Trust, error)
	Remove(id string, opts workspace.RemoveOptions) error
	Rename(id, name string) (workspace.Workspace, error)
	SetHidden(id string, hidden bool) (workspace.Workspace, error)
	Warnings() []string
}

// runnerDaemon is what ws uses of the daemon's client to check, start and
// stop runners (ADR 0068). dialDaemon starts the daemon when none runs.
type runnerDaemon interface {
	Preflight(ctx context.Context, req daemon.PreflightRequest) (daemon.PreflightResponse, error)
	StartRunner(ctx context.Context, id string, resume bool) (int, error)
	StopRunner(ctx context.Context, id string) (bool, error)
	// SendRunner writes text as the next user turn of a claude-headless run.
	SendRunner(ctx context.Context, id, text string) (session.Sent, error)
	// ApproveRunner answers the pending approval of a claude-headless run.
	ApproveRunner(ctx context.Context, id string, d session.Decision) error
}

// mailClient is the daemon's mail service (daemon.Client; design §4.9): the one
// door to the mailbox for every verb, for `ws message` and for the hint.
type mailClient interface {
	MailSend(ctx context.Context, r mailapi.SendRequest) (mailapi.Sent, error)
	MailAsk(ctx context.Context, r mailapi.AskRequest) (mailapi.Sent, error)
	MailReply(ctx context.Context, r mailapi.ReplyRequest) (mailapi.Sent, error)
	MailInbox(ctx context.Context, r mailapi.InboxRequest) (mailapi.Inbox, error)
	MailCount(ctx context.Context, r mailapi.InboxRequest) (mailapi.Counts, error)
	MailWait(ctx context.Context, r mailapi.WaitRequest) (mailapi.Waited, error)
	// MailReceipt records that the caller took or read messages (the ws runner).
	MailReceipt(ctx context.Context, r mailapi.ReceiptRequest) (int, error)
	MailWatch(ctx context.Context, r mailapi.WatchRequest) (mailapi.Watched, error)
	MailFeed(ctx context.Context, r mailapi.FeedRequest) (mailapi.Feed, error)
	MailItem(ctx context.Context, r mailapi.ItemRequest) (mailapi.FeedItem, error)
	MailWithdraw(ctx context.Context, r mailapi.WithdrawRequest) (mailapi.Sent, error)
	// MailReport records what ws found out about the caller for the person.
	MailReport(ctx context.Context, r mailapi.ReportRequest) (mailapi.Sent, error)
	// MailAllow approves a blocked action for the person.
	MailAllow(ctx context.Context, r mailapi.AllowRequest) (mailapi.Sent, error)
	// MailRemote appends a message that crossed environments (design §4.4).
	MailRemote(ctx context.Context, r mailapi.RemoteRequest) (mailapi.RemoteResult, error)
}

// environmentCaller is the daemon's call endpoint (daemon.Client).
type environmentCaller interface {
	CallEnvironment(ctx context.Context, name string, req daemon.CallRequest) (daemon.CallReply, error)
}

// scopeCaller is the scope endpoint of the daemon, or of an agent's socket
// (daemon.Client; ADR 0082).
type scopeCaller interface {
	Scope(ctx context.Context, op string, args any) (envproto.Reply, error)
}

// terminalOpener opens a remote terminal through the daemon (daemon.Client).
type terminalOpener interface {
	OpenTerminal(ctx context.Context, name string, args envproto.TerminalOpenArgs) (remoteTerminal, envproto.TerminalOpenResult, error)
}

// remoteTerminal is the CLI's side of an open remote terminal
// (daemon.TerminalConn).
type remoteTerminal interface {
	Next() ([]byte, *envproto.TerminalExit, error)
	Input(p []byte) error
	Resize(cols, rows int) error
	Close() error
}

// envBroker is the MQTT broker the daemon embeds (ADR 0074). It has the
// same method set as the controller's broker, so the cli can hold one.
type envBroker interface {
	Start(ctx context.Context, addr string, tlsConfig *tls.Config, rules envproto.Rules) (string, error)
	Publish(ctx context.Context, msg envproto.Message) error
	Subscribe(ctx context.Context, filter string, fn func(envproto.Message)) (func(), error)
	Clients() []envproto.Peer
	Disconnect(serial string) int
	Close() error
}

// envClient is the agent's MQTT connection (ADR 0074). It has the same
// method set as envagent's mqttClient, so the cli can hand it to the agent.
type envClient interface {
	Connect(ctx context.Context, opts envproto.ConnectOptions) error
	Publish(ctx context.Context, msg envproto.Message) error
	Subscribe(ctx context.Context, filter string, fn func(envproto.Message)) error
	Done() <-chan struct{}
	Close() error
}

// lifetimeManager keeps each workspace as long as its session: the
// removal pass, ws list, ws rm, ws restore, and ws restart (ADRs 0015,
// 0018, 0027).
type lifetimeManager interface {
	Sweep(ctx context.Context) []lifetime.Removed
	List(ctx context.Context) (lifetime.Listing, error)
	RemoveTree(ctx context.Context, ws *workspace.Workspace, opts lifetime.TreeOptions) ([]lifetime.TreeItem, error)
	Restore(ctx context.Context, opts lifetime.RestoreOptions) ([]lifetime.Restored, error)
	Restart(ctx context.Context, opts lifetime.RestartOptions) ([]lifetime.Restarted, error)
	Continue(ctx context.Context, opts lifetime.ContinueOptions) ([]lifetime.Continued, error)
	Warnings() []string
}

// shellRunner runs an interactive shell in the foreground and returns its
// exit status.
type shellRunner interface {
	Run(ctx context.Context, sess shell.Session) (int, error)
}

// claudeClient runs the Claude Code CLI: background sessions and the
// background service they run under (ADRs 0015, 0018, 0024).
type claudeClient interface {
	Check(ctx context.Context) error
	// Version is claude's release number, such as "2.1.337".
	Version(ctx context.Context) (string, error)
	Start(ctx context.Context, opts claude.StartOptions) (claude.Started, error)
	// SignedIn reports whether claude is signed in with dir and extra (ADR 0085).
	SignedIn(ctx context.Context, dir string, extra []string) (bool, string, error)
	Trust(ctx context.Context, dir, parent string, record func(dir string, created bool) error) error
	Untrust(dir string, created bool) error
	Attach(ctx context.Context, id string) error
	Agents(ctx context.Context, opts claude.ListOptions) ([]claude.Session, error)
	Stop(ctx context.Context, id string) error
	Remove(ctx context.Context, id string) error
	Respawn(ctx context.Context, id string) error
	// Route makes the next call for session id use config directory dir, ""
	// for the base (ADR 0085).
	Route(id, dir string)
	JobExists(id string) (bool, error)
	DaemonStatus(ctx context.Context) (claude.DaemonStatus, error)
	DaemonStatusIn(ctx context.Context, configDir string) (claude.DaemonStatus, error)
	StopDaemon(ctx context.Context) error
	RunDaemon(ctx context.Context) (int, error)
	UsageLimit(s *claude.Session, message string) (*claude.Limit, error)
	Model(s *claude.Session) (string, error)
	Send(ctx context.Context, s *claude.Session, message string) error
	Logs(ctx context.Context, id string) (string, error)
}

// ghClient runs the GitHub CLI; nothing else in ws does (ADR 0039).
type ghClient interface {
	PRView(ctx context.Context, repo string, number int) (gh.PR, error)
	PRContext(ctx context.Context, repo string, number int) ([]byte, error)
}

// awakeReader reports whether the Mac is fully awake (ADR 0047).
type awakeReader interface {
	Awake(ctx context.Context) (bool, error)
}

// loopStore keeps agent loops (ADR 0048).
type loopStore interface {
	Lock(ctx context.Context) (func(), error)
	RLock(ctx context.Context) (func(), error)
	List() ([]loop.Loop, []string, error)
	Get(name string) (loop.Loop, error)
	Create(l *loop.Loop) error
	Save(l *loop.Loop) error
	Remove(name string) error
}

// gateRunner runs a loop's gate script (ADR 0049).
type gateRunner interface {
	Run(ctx context.Context, req gate.Request) (gate.Result, error)
}
