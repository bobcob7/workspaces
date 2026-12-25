package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/bobcob7/workspaces/internal/artifact"
	"github.com/bobcob7/workspaces/internal/claude"
	"github.com/bobcob7/workspaces/internal/config"
	"github.com/bobcob7/workspaces/internal/daemon"
	"github.com/bobcob7/workspaces/internal/envproto"
	"github.com/bobcob7/workspaces/internal/lifetime"
	"github.com/bobcob7/workspaces/internal/lockfile"
	"github.com/bobcob7/workspaces/internal/wiki/convo"
	"github.com/bobcob7/workspaces/internal/workspace"
)

type claudeOptions struct {
	name     string
	offline  bool
	hidden   bool
	parent   string
	env      string
	runner   string
	endpoint string
	envScope []string
	// claudeConfigDir is --claude-config-dir: the mode, "" for the variable and key (ADR 0085).
	claudeConfigDir string
	specs           []string
	claudeArgs      []string
	// scope, when set, is the scope the new workspace gets; ws machine spawn
	// sets it. Otherwise it comes from the parent or the person's grant (ADR 0082).
	scope *childScope
	// started, when set, runs after the session is recorded and before the
	// result is printed (ADR 0050).
	started func(ws *workspace.Workspace, session string)
	// result, when set, is what --json prints instead of r.
	result func(r claudeResult) any
	// cited is the artifacts the prompt cites, recorded for the new
	// workspace once it exists (ADR 0084).
	cited []artifact.Ref
	// wikiPages is the wiki pages the prompt names, recorded as cited by the
	// new workspace once it exists (ADR 0088).
	wikiPages []convo.PageInfo
	// project is --project: the project the new workspace gets, "" to clear
	// it, or nil for none (W12).
	project *string
	// noPeerTools makes the session's Claude Code lack SendMessage and
	// ListAgents (ADR 0096 decision 5). ws machine spawn sets it unless the
	// role opts in; a person's own session keeps them.
	noPeerTools bool
	// contextDir is --context: a directory whose trusted.md and untrusted.md
	// are copied into the new workspace's .ws-context/ before Claude starts.
	contextDir string
}

func (a *App) newClaudeCmd() *cobra.Command {
	var opts claudeOptions
	var project string
	cmd := &cobra.Command{
		Use:   "claude [OPTIONS] [<SPEC>...] [-- <CLAUDE ARGS>...]",
		Short: "New workspace with a Claude Code background agent",
		Long:  "New workspace with a Claude Code background agent.\n\nFor people and the desktop app. Agents use ws machine spawn instead; see `ws llm machine spawn`.",
		Args:  allArgs(specsBeforeDash, claudeArgsAfterDash, claudeRunnerArgs(&opts)),
		RunE: runE(a.withConfig(func(cmd *cobra.Command, args []string) error {
			opts.specs, opts.claudeArgs = splitAtDash(cmd, args)
			opts.result = claudeAgentResult(opts.claudeArgs)
			opts.project = changedString(cmd, "project", project)
			return a.runClaude(cmd.Context(), &opts)
		})),
	}
	addCreateFlags(cmd, &opts.name, &opts.offline)
	cmd.Flags().BoolVar(&opts.hidden, "hidden", false, "hide the workspace from ws list and the desktop app's default views")
	cmd.Flags().BoolVar(&opts.noPeerTools, "no-peer-tools", false, "start the session without Claude Code's SendMessage and ListAgents")
	_ = cmd.Flags().MarkHidden("no-peer-tools") // the environment agent's flag for a child; not for people
	cmd.Flags().StringVar(&project, "project", "", "set the new workspace's wiki project (\"\" clears it); a name is created if new")
	cmd.Flags().StringVar(&opts.contextDir, "context", "", "copy DIR/trusted.md and DIR/untrusted.md into the new workspace's .ws-context/ before Claude starts")
	cmd.Flags().StringVar(&opts.parent, "parent", "", "the workspace this one is removed with, or none; default: the one ws runs in")
	cmd.Flags().StringVar(&opts.env, "env", "", "run it on this environment (ws env list); default: local, or the parent's")
	cmd.Flags().StringVar(&opts.runner, "runner", config.RunnerClaude, "claude, ws or claude-headless: which agent runs it; the latter two need a prompt and can't be attached")
	cmd.Flags().StringVar(&opts.claudeConfigDir, "claude-config-dir", "", "auto, workspace or shared: the Claude Code config the session runs under (ADR 0085); default: WS_CLAUDE_CONFIG_DIR, then [claude] config_dir, then auto")
	cmd.Flags().StringVar(&opts.endpoint, "endpoint", "", "with --runner ws, another endpoint from config.toml")
	cmd.Flags().StringSliceVar(&opts.envScope, "env-scope", nil, "environments the new workspace may start children on (ws env list, or local); repeatable")
	return cmd
}

// claudeResult is ws claude's output (docs/tools/ws-claude.md).
type claudeResult struct {
	ID      string `json:"id"`
	Session string `json:"session"`
	Path    string `json:"path"`
	// Parent is the workspace this one is removed with (ADR 0044).
	Parent   *string      `json:"parent"`
	Repos    []claudeRepo `json:"repos"`
	Warnings []string     `json:"warnings"`
	// Runner is what runs the agent: claude, or ws (ADR 0070).
	Runner string `json:"runner"`
	// Model is a Claude agent's --model, or a ws agent's model id; null when none.
	Model *string `json:"model"`
	// WSRunner is a ws agent's runner details; null for a Claude agent.
	WSRunner *spawnWSRunnerJSON `json:"ws_runner"`
}

// claudeAgentResult is ws claude's JSON for a Claude agent: runner "claude",
// the --model after "--" or null, and no ws_runner (ADR 0070).
func claudeAgentResult(claudeArgs []string) func(claudeResult) any {
	return func(r claudeResult) any {
		r.Runner = lifetime.RunnerClaude
		r.Model = optional(claudeModel(claudeArgs))
		return r
	}
}

// claudeRunnerArgs checks ws claude's arguments before anything is created.
func claudeRunnerArgs(opts *claudeOptions) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		_, after := splitAtDash(cmd, args)
		if err := checkClaudeContext(opts.contextDir, opts.runner, opts.env); err != nil {
			return err
		}
		if err := checkClaudeSettings(opts.runner, opts.env, after); err != nil {
			return err
		}
		return checkClaudeRunner(opts.runner, opts.endpoint, after)
	}
}

// checkClaudeSettings is usage when after carries a --settings but the agent
// isn't a local claude --bg session, which is the only one that passes it on.
func checkClaudeSettings(runner, env string, after []string) error {
	caller, _, err := claude.SplitSettings(after)
	if err != nil {
		return newError(codeUsage, err)
	}
	if caller == nil {
		return nil
	}
	if (runner != "" && runner != config.RunnerClaude) || (env != "" && env != localEnvironment) {
		return usageErrorf("--settings is only passed to a local claude --bg session")
	}
	return nil
}

// checkClaudeContext is usage unless --context (dir, "" for none) names a
// directory with regular trusted.md and untrusted.md files, and the agent is a
// local claude --bg session, which is the only one that copies them in.
func checkClaudeContext(dir, runner, env string) error {
	if dir == "" {
		return nil
	}
	if (runner != "" && runner != config.RunnerClaude) || (env != "" && env != localEnvironment) {
		return usageErrorf("--context is only copied into a local claude --bg session")
	}
	for _, name := range contextFiles {
		path := filepath.Join(dir, name)
		info, err := os.Lstat(path)
		if err != nil {
			return usageErrorf("--context: %s: %v", path, err)
		}
		if !info.Mode().IsRegular() {
			return usageErrorf("--context: %s isn't a regular file", path)
		}
		if info.Size() > maxContextFile {
			return usageErrorf("--context: %s is %d bytes; the limit is %d", path, info.Size(), maxContextFile)
		}
	}
	return nil
}

// contextFiles are the two files --context copies, and maxContextFile each one's size limit.
var contextFiles = []string{"trusted.md", "untrusted.md"} //nolint:gochecknoglobals // a read-only list.

const maxContextFile = 1 << 20

// copyContext copies src's two context files into dir/.ws-context, 0700, as
// 0600 files. dir is a checkout of the pull request, so its author controls
// what is already at .ws-context: a symlink there, or a symlink in place of a
// file, is refused or replaced and never written through.
func copyContext(src, dir string) error {
	dst := filepath.Join(dir, ".ws-context")
	info, err := os.Lstat(dst)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if err = os.Mkdir(dst, 0o700); err != nil {
			return fmt.Errorf("creating %s: %w", dst, err)
		}
	case err != nil:
		return fmt.Errorf("creating %s: %w", dst, err)
	case !info.IsDir():
		return fmt.Errorf("creating %s: it exists and isn't a directory (a symlink or file the repository tracks); remove it from the repository to use --context", dst)
	}
	for _, name := range contextFiles {
		data, err := readRegular(filepath.Join(src, name), maxContextFile)
		if err != nil {
			return err
		}
		path := filepath.Join(dst, name)
		// Remove doesn't follow a symlink; O_EXCL|O_NOFOLLOW then refuses one planted since.
		if err = os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("writing %s: %w", path, err)
		}
		f, err := openNoFollow(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
		if err == nil {
			err = writeAndClose(f, string(data))
		}
		if err != nil {
			return fmt.Errorf("writing %s: %w", path, err)
		}
	}
	return nil
}

// readRegular reads path, refusing a symlink or other non-regular file and
// anything over limit bytes.
func readRegular(path string, limit int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("reading %s: not a regular file", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("reading %s: over %d bytes", path, limit)
	}
	return data, nil
}

// checkClaudeRunner is usage unless the runner's arguments fit it: a ws agent
// takes a prompt and then only --model, and --endpoint needs a ws agent (ADR 0070).
func checkClaudeRunner(runner, endpoint string, after []string) error {
	switch runner {
	case "", config.RunnerClaude:
		if endpoint != "" {
			return usageErrorf("--endpoint needs --runner ws")
		}
		return nil
	case config.RunnerWS:
		_, _, err := runnerPromptArgs(after)
		return err
	case config.RunnerClaudeHeadless:
		if endpoint != "" {
			return usageErrorf("--endpoint needs --runner ws")
		}
		_, _, err := runnerPromptArgs(after)
		return err
	}
	return usageErrorf("--runner must be claude, ws or claude-headless, not %q", runner)
}

// runnerPromptArgs reads a ws agent's arguments after "--": the prompt, which
// is required, then only --model <m>.
func runnerPromptArgs(after []string) (prompt, model string, err error) {
	if len(after) == 0 || strings.TrimSpace(after[0]) == "" {
		return "", "", usageErrorf("a ws runner agent needs a prompt; it can't be attached")
	}
	model, err = runnerModelArgs(after[1:])
	return after[0], model, err
}

type claudeRepo struct {
	ID      string `json:"id"`
	Path    string `json:"path"`
	Ref     string `json:"ref"`
	RefKind string `json:"ref_kind"`
	Commit  string `json:"commit"`
}

// changedString is value when the flag name was given, and nil when it wasn't.
func changedString(cmd *cobra.Command, name, value string) *string {
	if !cmd.Flags().Changed(name) {
		return nil
	}
	return &value
}

// chainStarted is one started hook that runs first, then second. A nil first
// is skipped.
func chainStarted(first, second func(*workspace.Workspace, string)) func(*workspace.Workspace, string) {
	if first == nil {
		return second
	}
	return func(ws *workspace.Workspace, session string) {
		first(ws, session)
		second(ws, session)
	}
}

// artifactHints appends the hint line for the @artifact: references in the
// prompt, the first argument when it isn't a flag (ADR 0078). Every
// referenced artifact must exist (artifact_unknown), except on an enrolled
// agent machine whose controller's API can't be reached: there it warns and
// the prompt goes on unchecked (ADR 0087). For a prompt bound for an
// environment remote, that environment's agent is warned when it runs a
// protocol below 5, since it can't read artifacts (ADR 0087).
func (a *App) artifactHints(ctx context.Context, args []string, remote string) ([]string, error) {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return args, nil
	}
	ids := artifact.FindRefs(args[0])
	if len(ids) == 0 {
		return args, nil
	}
	if remote != "" {
		a.warnOldAgent(ctx, remote)
	}
	if err := a.checkArtifactsExist(ctx, ids); err != nil {
		return nil, err
	}
	prompt, _ := artifact.AppendHint(args[0])
	return slices.Concat([]string{prompt}, args[1:]), nil
}

// warnOldAgent warns that environment name's agent can't read artifacts
// when it is known to run a protocol below ProtocolArtifacts.
func (a *App) warnOldAgent(ctx context.Context, name string) {
	protocol, known := a.environmentProtocol(ctx, name)
	if !known || protocol >= envproto.ProtocolArtifacts {
		return
	}
	a.warned = append(a.warned, fmt.Sprintf("%s runs ws with protocol %d; its agents can't read artifacts until ws there is upgraded (protocol %d)", name, protocol, envproto.ProtocolArtifacts))
}

// environmentProtocol is the protocol of environment name's last hello, from
// the daemon's status. known is false when it isn't known: no daemon, the
// environment offline, not enrolled, or on an agent machine. It never warns.
func (a *App) environmentProtocol(ctx context.Context, name string) (protocol int, known bool) {
	if a.enrolledAgent() {
		return 0, false
	}
	st, err := daemon.Dial(a.daemonPaths()).Status(ctx)
	if err != nil || st.Environments == nil {
		return 0, false
	}
	for _, p := range st.Environments.Environments {
		if p.Name == name && p.Status == "online" && p.Hello != nil {
			return p.Hello.Protocol, true
		}
	}
	return 0, false
}

// checkArtifactsExist is artifact_unknown for the first of ids that isn't
// in the store. On an enrolled agent machine the store is the controller's,
// asked through its API; when that can't be reached, it warns and passes
// (ADR 0087).
func (a *App) checkArtifactsExist(ctx context.Context, ids []string) error {
	if a.enrolledAgent() {
		return a.checkRemoteArtifactsExist(ctx, ids)
	}
	store := a.artifactStore()
	for _, id := range ids {
		if _, err := store.Show(id); err != nil {
			return artifactError(err)
		}
	}
	return nil
}

// checkRemoteArtifactsExist asks the controller's API whether each of ids
// exists. An artifact_unreachable answer is a warning, and nil.
func (a *App) checkRemoteArtifactsExist(ctx context.Context, ids []string) error {
	c, err := a.machineCaller()
	if err != nil {
		a.warned = append(a.warned, fmt.Sprintf("couldn't check the @artifact references: %v", err))
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, artifactRequestTimeout)
	defer cancel()
	for _, id := range ids {
		if _, err = c.remote.call(ctx, &c, http.MethodGet, artifactPath(id), nil, nil, 0); err != nil {
			if asCLIError(err).code == codeArtifactUnreachable {
				a.warned = append(a.warned, fmt.Sprintf("couldn't check the @artifact references: %v", err))
				return nil
			}
			return err
		}
	}
	return nil
}

// promptCitations is the artifacts the prompt, the first argument when it
// isn't a flag, cites.
func promptCitations(args []string) []artifact.Ref {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return nil
	}
	return artifact.FindCitations(args[0])
}

// runClaude creates the workspace and hands it to a new Claude Code
// background session, started in the workspace directory (ADRs 0015, 0025,
// 0091; a legacy one-repo workspace's repo directory is ADR 0028).
// Creation's lock stays held until the session record, with the session's
// id, is written, so the workspace never looks abandoned while
// `claude --bg` runs. If the session can't start, or can't be recorded,
// the workspace is removed. A session started without a prompt is
// attached to when ws runs on a terminal without --json and wasn't
// interrupted or hung up on; otherwise ws prints the result and exits.
// With --runner ws it starts a runner agent instead (runWSClaude).
func (a *App) runClaude(ctx context.Context, opts *claudeOptions) error {
	wsStarted := a.now()
	if err := checkClaudeContext(opts.contextDir, opts.runner, opts.env); err != nil {
		return err
	}
	if err := a.refuseScopeFlagsInWorkspace("ws claude", opts.env, opts.envScope); err != nil {
		return err
	}
	runOn, parentID, err := a.remoteParent(ctx, opts.env, opts.parent)
	if err != nil {
		return err
	}
	if err = a.refuseRemoteInWorkspace(runOn); err != nil {
		return err
	}
	if err = a.prepareClaude(ctx, opts, runOn); err != nil {
		return err
	}
	if runOn != "" {
		return a.runRemoteClaude(ctx, opts, runOn, parentID)
	}
	if start := a.ownRunnerClaude(opts.runner); start != nil {
		return start(ctx, opts)
	}
	if err = a.claude.Check(ctx); err != nil {
		return domainError(err)
	}
	parent, err := a.enclosingOr(opts.parent)
	if err != nil {
		return err
	}
	scope, err := a.startScope(opts, parent)
	if err != nil {
		return err
	}
	ws, lock, err := a.workspaces.Create(ctx, workspace.CreateOptions{Name: opts.name, Specs: parseSpecs(opts.specs), Offline: opts.offline, Hidden: opts.hidden, Parent: parent, Environment: a.environment})
	if err != nil {
		a.printWarnings()
		return domainError(err)
	}
	marks := claudeTimings{WSStarted: wsStarted.UnixMilli(), WorkspaceReady: a.now().UnixMilli()}
	defer lock.Unlock()
	return a.startedClaude(ctx, opts, &ws, lock, scope, marks)
}

// startedClaude hands ws off to claude --bg and records the start: the
// session's timings (marks carries the ws ones), the scope, the project and
// the citations. Then it attaches, or prints the result. lock is released
// once the session is recorded; runClaude's deferred Unlock may release it
// again, which is safe (Lock.Unlock is idempotent).
func (a *App) startedClaude(ctx context.Context, opts *claudeOptions, ws *workspace.Workspace, lock *lockfile.Lock, scope childScope, marks claudeTimings) error {
	if opts.contextDir != "" {
		if err := copyContext(opts.contextDir, ws.Path); err != nil {
			// removeWorkspace only prints a failure; the caller needs it in the error.
			return errors.Join(err, a.workspaces.Remove(ws.ID, workspace.RemoveOptions{}))
		}
	}
	started, hungUp, err := a.handOff(ctx, ws, opts.claudeArgs, opts.claudeConfigDir, opts.noPeerTools)
	if err != nil {
		return err
	}
	// The session mark includes RecordAgentSession, a few ms inside handOff.
	marks.SessionStarted = a.now().UnixMilli()
	a.writeTimings(ws.ID, marks)
	lock.Unlock()
	a.writeChildScope(ws.ID, scope)
	a.writeProjectFlag(ws.ID, opts.project)
	a.recordStartCited(ctx, ws, opts.cited)
	a.recordWikiCited(ctx, ws, opts.wikiPages)
	if opts.started != nil {
		opts.started(ws, started.ID)
	}
	if a.shouldAttach(ctx, started, hungUp) && a.attach(ctx, ws, started.ID) {
		return nil
	}
	return a.printClaudeResult(ws, started.ID, opts.result)
}

// prepareClaude fills in the prompt's artifact hints and citations, and
// refuses a --claude-config-dir that the remote or the ws runner decides.
func (a *App) prepareClaude(ctx context.Context, opts *claudeOptions, runOn string) error {
	var err error
	opts.claudeArgs, err = a.artifactHints(ctx, opts.claudeArgs, runOn)
	if err != nil {
		return err
	}
	opts.claudeArgs, opts.wikiPages, err = a.wikiHints(ctx, opts.claudeArgs)
	if err != nil {
		return err
	}
	opts.cited = promptCitations(opts.claudeArgs)
	if err = checkClaudeProject(runOn, opts.project); err != nil {
		return err
	}
	return a.checkClaudeConfigFlag(opts.claudeConfigDir, runOn != "", opts.runner)
}

// refuseRemoteInWorkspace refuses a start on environment runOn from inside a
// workspace, however it was reached (--env, or a --parent found on one): an
// agent picks environments only with ws machine spawn --env (ADR 0082,
// design 1.1).
func (a *App) refuseRemoteInWorkspace(runOn string) error {
	if runOn == "" {
		return nil
	}
	id, err := a.enclosingOr("")
	if err != nil {
		return err
	}
	if id == "" {
		return nil
	}
	return usageErrorf("an agent never picks an environment with ws claude; use ws machine spawn --env")
}

// startScope is the scope of a workspace ws claude starts: the one opts
// carries; else, inside a workspace, the enclosing workspace's, whatever
// --parent says; else the parent's when it has one, else what the person
// granted with --env-scope or default_scope (ADR 0082, design 1.1). Only a
// person starting a workspace with no parent grants: no agent ever widens
// its child's scope.
func (a *App) startScope(opts *claudeOptions, parent string) (childScope, error) {
	if opts.scope != nil {
		return *opts.scope, nil
	}
	enclosing, err := a.enclosingOr("")
	if err != nil {
		return childScope{}, err
	}
	if enclosing != "" {
		return childScope{scope: a.workspaceScope(enclosing), source: "inherited"}, nil
	}
	if parent != "" && len(opts.envScope) == 0 {
		return childScope{scope: a.workspaceScope(parent), source: "inherited"}, nil
	}
	grant, err := a.grantScope(opts.envScope)
	if err != nil {
		return childScope{}, err
	}
	return childScope{scope: grant, source: "granted"}, nil
}

// runRemoteClaude builds envproto.CreateArgs from opts (kind runner for
// --runner ws; the prompt and --model from after "--"), creates the workspace
// on environment env, and prints the agent's result with "environment" added
// (D9). It never attaches.
func (a *App) runRemoteClaude(ctx context.Context, opts *claudeOptions, env, parent string) error {
	args, err := remoteCreateArgs(opts, parent)
	if err != nil {
		return err
	}
	names, err := a.remoteGrant(opts.envScope, env)
	if err != nil {
		return err
	}
	result, err := a.createRemote(ctx, env, args, names)
	if err != nil {
		return err
	}
	a.recordRemoteCited(ctx, result, env, opts.cited)
	return a.printRemoteCreated(result, env)
}

// remoteGrant is the environments a person grants a workspace started on env,
// besides env itself: names, or [environments] default_scope when names is
// empty, each local or enrolled. The implicit self of the controller is never
// added: the scope is {env} plus what was asked for. Inside a workspace
// nothing is granted and default_scope is not read (ADR 0082, design 1.1).
func (a *App) remoteGrant(names []string, env string) ([]string, error) {
	enclosing, err := a.enclosingOr("")
	if err != nil {
		return nil, err
	}
	if enclosing != "" {
		return nil, nil
	}
	refs, err := a.requestedRefs(names)
	if err != nil {
		return nil, err
	}
	var granted []string
	for _, ref := range refs {
		if ref.Name != env && !slices.Contains(granted, ref.Name) {
			granted = append(granted, ref.Name)
		}
	}
	return granted, nil
}

// createRemote creates a workspace on env. A grant of more than env goes
// through scope.spawn, so the ledger records the child; anything else is the
// environment's workspace.create (ADR 0082).
func (a *App) createRemote(ctx context.Context, env string, args *envproto.CreateArgs, granted []string) (json.RawMessage, error) {
	if len(granted) == 0 {
		return a.callEnvironment(ctx, env, envproto.OpWorkspaceCreate, args)
	}
	return a.callScope(ctx, localRef(), "spawn", envproto.ScopeSpawnArgs{Target: env, Narrow: granted, Create: *args})
}

// printRemoteCreated prints the result of a workspace created on env, with
// "environment" added in JSON (D9).
func (a *App) printRemoteCreated(result json.RawMessage, env string) error {
	object, err := remoteObject(result, env)
	if err != nil {
		return err
	}
	if !a.global.json {
		return a.printRemoteClaude(object, env)
	}
	name, err := json.Marshal(env)
	if err != nil {
		return fmt.Errorf("encoding the environment name: %w", err)
	}
	object["environment"] = name
	if err := addWarnings(object, a.warned); err != nil {
		return err
	}
	return a.writeJSON(object)
}

// remoteObject reads an agent's result, which must be a JSON object.
func remoteObject(result json.RawMessage, env string) (map[string]json.RawMessage, error) {
	var object map[string]json.RawMessage
	if err := json.Unmarshal(result, &object); err != nil {
		return nil, newError(codeInternal, fmt.Errorf("reading the result of %s: %w", env, err))
	}
	if object == nil {
		return nil, newError(codeInternal, fmt.Errorf("reading the result of %s: not a JSON object", env))
	}
	return object, nil
}

// addWarnings appends warnings to the "warnings" list of the agent's result,
// which is always a list.
func addWarnings(object map[string]json.RawMessage, warnings []string) error {
	all := []string{}
	if raw, ok := object["warnings"]; ok {
		if err := json.Unmarshal(raw, &all); err != nil {
			return newError(codeInternal, fmt.Errorf("reading the warnings of the result: %w", err))
		}
	}
	merged := slices.Concat(all, warnings)
	if merged == nil {
		merged = []string{}
	}
	data, err := json.Marshal(merged)
	if err != nil {
		return fmt.Errorf("encoding the warnings: %w", err)
	}
	object["warnings"] = data
	return nil
}

// printRemoteClaude prints "<id>  <session>  <path>  (on <name>)", with the
// agent's warnings and ws's own on stderr.
func (a *App) printRemoteClaude(object map[string]json.RawMessage, env string) error {
	var shown struct {
		ID       string   `json:"id"`
		Session  string   `json:"session"`
		Path     string   `json:"path"`
		Warnings []string `json:"warnings"`
	}
	raw, err := json.Marshal(object)
	if err != nil {
		return fmt.Errorf("encoding the result: %w", err)
	}
	if err := json.Unmarshal(raw, &shown); err != nil {
		return newError(codeInternal, fmt.Errorf("reading the result of %s: %w", env, err))
	}
	for _, w := range slices.Concat(a.warned, shown.Warnings) {
		fmt.Fprintf(a.stderr, "ws: warning: %s\n", w)
	}
	fmt.Fprintf(a.stdout, "%s  %s  %s  (on %s)\n", shown.ID, shown.Session, shown.Path, env)
	return nil
}

// remoteCreateArgs is workspace.create's arguments for opts: kind runner for
// --runner ws, with the prompt and --model from after "--". Any other
// argument there is usage.
func remoteCreateArgs(opts *claudeOptions, parent string) (*envproto.CreateArgs, error) {
	args := &envproto.CreateArgs{
		Kind: envproto.KindClaude, Specs: slices.Clone(opts.specs), Name: optional(opts.name),
		Parent: optional(parent), Hidden: opts.hidden, Offline: opts.offline,
	}
	if args.Specs == nil {
		args.Specs = []string{}
	}
	if opts.runner == config.RunnerWS {
		prompt, model, err := runnerPromptArgs(opts.claudeArgs)
		if err != nil {
			return nil, err
		}
		args.Kind, args.Prompt, args.Model, args.Endpoint = envproto.KindRunner, &prompt, optional(model), optional(opts.endpoint)
		return args, nil
	}
	prompt, model, err := remotePromptArgs(opts.claudeArgs)
	if err != nil {
		return nil, err
	}
	args.Prompt, args.Model = optional(prompt), optional(model)
	// Absent means no peer tools on the environment, so only a start that keeps them says so.
	if !opts.noPeerTools {
		keep := true
		args.PeerTools = &keep
	}
	return args, nil
}

// remotePromptArgs reads the arguments after "--" for an agent on an
// environment: an optional prompt, then an optional --model <m>.
func remotePromptArgs(after []string) (prompt, model string, err error) {
	rest := after
	if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
		prompt, rest = rest[0], rest[1:]
	}
	switch {
	case len(rest) == 0:
		return prompt, "", nil
	case len(rest) == 2 && rest[0] == "--model" && rest[1] != "":
		return prompt, rest[1], nil
	}
	return "", "", usageErrorf("only a prompt and --model can be passed to an agent on an environment")
}

// runWSClaude starts ws's own runner agent in a new workspace, with the
// parent ws claude chooses (ADR 0070). It never attaches a terminal.
func (a *App) runWSClaude(ctx context.Context, opts *claudeOptions) error {
	prompt, model, err := runnerPromptArgs(opts.claudeArgs)
	if err != nil {
		return err
	}
	parent, err := a.enclosingOr(opts.parent)
	if err != nil {
		return err
	}
	scope, err := a.startScope(opts, parent)
	if err != nil {
		return err
	}
	started, err := a.startRunnerAgent(ctx, runnerStart{
		Name: opts.name, Parent: parent, Endpoint: opts.endpoint, Model: model,
		Specs: opts.specs, Hidden: opts.hidden, Offline: opts.offline, Prompt: prompt,
	})
	if err != nil {
		return err
	}
	a.writeChildScope(started.Workspace.ID, scope)
	a.writeProjectFlag(started.Workspace.ID, opts.project)
	a.recordStartCited(ctx, &started.Workspace, opts.cited)
	return a.printClaudeResult(&started.Workspace, started.Session, func(r claudeResult) any {
		r.Runner = lifetime.RunnerWS
		r.Model = optional(started.Resolved.ModelID)
		r.WSRunner = wsRunnerJSON(&started.Resolved)
		return r
	})
}

// ownRunnerClaude is the start of an agent that ws itself hosts, for the ws
// and claude-headless runners; nil for claude.
func (a *App) ownRunnerClaude(which string) func(context.Context, *claudeOptions) error {
	switch which {
	case config.RunnerWS:
		return a.runWSClaude
	case config.RunnerClaudeHeadless:
		return a.runHeadlessClaude
	}
	return nil
}

// runHeadlessClaude starts a claude-headless agent in a new workspace, with
// the parent ws claude chooses. It never attaches a terminal.
func (a *App) runHeadlessClaude(ctx context.Context, opts *claudeOptions) error {
	prompt, model, err := runnerPromptArgs(opts.claudeArgs)
	if err != nil {
		return err
	}
	parent, err := a.enclosingOr(opts.parent)
	if err != nil {
		return err
	}
	scope, err := a.startScope(opts, parent)
	if err != nil {
		return err
	}
	started, err := a.startHeadlessAgent(ctx, runnerStart{
		Name: opts.name, Parent: parent, Model: model,
		Specs: opts.specs, Hidden: opts.hidden, Offline: opts.offline, Prompt: prompt,
	})
	if err != nil {
		return err
	}
	a.writeChildScope(started.Workspace.ID, scope)
	a.writeProjectFlag(started.Workspace.ID, opts.project)
	a.recordStartCited(ctx, &started.Workspace, opts.cited)
	return a.printClaudeResult(&started.Workspace, started.Session, func(r claudeResult) any {
		r.Runner = lifetime.RunnerClaudeHeadless
		r.Model = optional(started.Model)
		return r
	})
}

// handOff runs startAgent while catching SIGHUP, so closing the terminal
// can't kill ws between starting `claude --bg` and writing the session
// record (ADR 0025). hungUp reports whether SIGHUP arrived meanwhile.
// SIGQUIT isn't caught: it stays the way out of a `claude --bg` that hangs.
func (a *App) handOff(ctx context.Context, ws *workspace.Workspace, args []string, mode string, noPeerTools bool) (started claude.Started, hungUp bool, err error) {
	hangups := make(chan os.Signal, 1)
	a.notify(hangups, syscall.SIGHUP)
	started, err = a.startAgent(ctx, ws, args, mode, noPeerTools)
	a.stopNotify(hangups)
	return started, len(hangups) > 0, err
}

// startAgent starts the session in the workspace and records it, while
// the caller holds the workspace's lock. On failure the workspace, and a
// session that started but couldn't be recorded, are removed. Once
// started, `claude --bg` runs to its end whatever happens to ctx, so an
// interruption before then removes the workspace instead of starting it.
// noPeerTools starts it without Claude Code's SendMessage and ListAgents.
func (a *App) startAgent(ctx context.Context, ws *workspace.Workspace, args []string, mode string, noPeerTools bool) (claude.Started, error) {
	if err := ctx.Err(); err != nil {
		a.removeWorkspace(ws.ID)
		return claude.Started{}, fmt.Errorf("creating workspace %s: %w", ws.ID, err)
	}
	configMode, err := a.claudeConfigMode(mode)
	if err != nil {
		a.removeWorkspace(ws.ID)
		return claude.Started{}, err
	}
	configDir, extra, err := a.claudeStart(ctx, ws, configMode)
	if err != nil {
		a.removeWorkspace(ws.ID)
		return claude.Started{}, err
	}
	dir, trustErr := a.agentDir(ctx, ws)
	var disallowed []string
	if noPeerTools {
		disallowed = claude.PeerTools()
	}
	if ws.Environment == "" {
		disallowed = append(disallowed, claude.QuestionTools()...)
	}
	started, err := a.claude.Start(ctx, claude.StartOptions{
		Dir: dir, Name: ws.ID, Args: args, ConfigDir: configDir, Env: extra, DisallowedTools: disallowed,
		Instructions:     sessionInstructions(ws, excludesRepoSettings(args), ws.Parent != "", a.isLoopRun(ws)),
		InstructionsFile: filepath.Join(a.paths.State, ws.ID, instructionsFile),
		Hooks:            a.sessionHooks(ws),
	})
	if err != nil {
		a.removeWorkspace(ws.ID)
		return claude.Started{}, a.startError(err, dir, trustErr)
	}
	record := workspace.AgentSession{
		Kind: workspace.SessionClaude, ClaudeSessionID: started.ID, Runner: workspace.RunnerClaudeBG,
		Ref:          workspace.Ref{Provider: workspace.ProviderClaude, ID: started.ID},
		Conversation: started.SessionID, ConfigDir: configDir,
	}
	if err := a.workspaces.RecordAgentSession(ws.ID, record); err != nil {
		a.removeSession(ctx, started.ID)
		a.removeWorkspace(ws.ID)
		return claude.Started{}, err
	}
	if trustErr != nil {
		a.reportTrust(ctx, ws, trustErr, a.warnConcurrently)
	}
	return started, nil
}

// isLoopRun is whether ws is a loop's run: a root with a run mark, as the
// daemon decides who may ask the person (mailTree.LoopRun). A mark that can't
// be read counts, with a warning.
func (a *App) isLoopRun(ws *workspace.Workspace) bool {
	if ws.Parent != "" {
		return false
	}
	_, found, err := a.loopData.ReadRunMark(ws.ID)
	if err != nil {
		a.warned = append(a.warned, fmt.Sprintf("reading the run mark of %s: %v", ws.ID, err))
		return true
	}
	return found
}

// instructionsFile is the file in a workspace's state directory that holds
// the appended system prompt of its `claude --bg` session.
const instructionsFile = "system-prompt.md"

// agentDir is the directory the session starts in: the workspace's session
// directory (Workspace.TrustDir), which is the workspace directory except for
// an old one-repo workspace whose session runs in its repo (ADR 0028). ws
// trusts it in Claude Code first (ADR 0101). A trust ws adds is recorded
// first, so removing the workspace, on any path, takes it back. The returned
// error is why trusting failed, for startError. Any failure is also a
// warning, so a caller that reads only warnings sees an untrusted workspace
// (issue 166).
func (a *App) agentDir(ctx context.Context, ws *workspace.Workspace) (string, error) {
	dir := ws.TrustDir()
	record := func(dir string, created bool) error { return a.workspaces.RecordTrust(ws.ID, dir, created) }
	err := a.claude.Trust(ctx, dir, a.paths.Workspaces, record)
	if err != nil {
		a.warned = append(a.warned, fmt.Sprintf("couldn't trust the workspace directory %s in Claude Code: %v", dir, err))
	}
	return dir, err
}

// startError is the error for a failed `claude --bg` in dir. An untrusted
// workspace names dir, with why ws couldn't trust it (trustErr), or, when ws
// had trusted it, asks for a bug report (ADR 0101).
func (*App) startError(err error, dir string, trustErr error) error {
	if !errors.Is(err, claude.ErrUntrusted) {
		return domainError(err)
	}
	cause := fmt.Errorf("the workspace was removed: Claude Code refused %s, a folder ws had trusted\n"+
		"Please report this as a bug, with the output of `claude --version`", dir)
	if trustErr != nil {
		cause = fmt.Errorf("the workspace was removed: Claude Code doesn't trust %s, and ws couldn't trust it: %w", dir, trustErr)
	}
	ce := newError(codeClaudeUntrusted, cause)
	ce.details = map[string]any{"directory": dir, "stderr": commandStderr(err)}
	return ce
}

// removeSession deletes a session whose workspace is being removed, even
// if ctx has ended. A failure is reported, with the command that finishes
// the job.
func (a *App) removeSession(ctx context.Context, id string) {
	if err := a.claude.Remove(context.WithoutCancel(ctx), id); err != nil {
		fmt.Fprintf(a.stderr, "ws: couldn't remove Claude Code session %s; run `claude rm %s`: %v\n", id, id, err)
	}
}

// shouldAttach reports whether ws attaches to the session instead of
// printing: the session is waiting for a prompt, a person is at the
// terminal, --json wasn't asked for, and ws hasn't been interrupted or
// hung up on.
func (a *App) shouldAttach(ctx context.Context, started claude.Started, hungUp bool) bool {
	return started.Idle && a.interactive && !a.global.json && ctx.Err() == nil && !hungUp
}

// attach says on stderr which workspace the session is in, then hands
// the terminal to `claude attach`, which replaces ws, so it returns only
// if that couldn't happen. Then ws says so and returns false, to print its
// result instead: the session and workspace exist either way.
func (a *App) attach(ctx context.Context, ws *workspace.Workspace, id string) bool {
	if !a.global.quiet {
		fmt.Fprintf(a.stderr, "ws: workspace %s at %s; attaching to Claude Code session %s\n", ws.ID, ws.Path, id)
	}
	err := a.claude.Attach(ctx, id)
	if err == nil {
		return true
	}
	fmt.Fprintf(a.stderr, "ws: warning: couldn't attach to session %s; run `claude attach %s`: %v\n", id, id, err)
	return false
}

// printClaudeResult prints the workspace id, the session id, and the
// workspace path, or with --json the result object, which result, when
// set, turns into the object to print.
func (a *App) printClaudeResult(ws *workspace.Workspace, session string, result func(claudeResult) any) error {
	if a.global.json {
		r := a.claudeResultOf(ws, session)
		if result != nil {
			return a.writeJSON(result(r))
		}
		return a.writeJSON(r)
	}
	for _, w := range a.warnings() {
		fmt.Fprintf(a.stderr, "ws: warning: %s\n", w)
	}
	fmt.Fprintf(a.stdout, "%s  %s  %s\n", ws.ID, session, ws.Path)
	return nil
}

// claudeResultOf is ws claude's JSON result for session in ws.
func (a *App) claudeResultOf(ws *workspace.Workspace, session string) claudeResult {
	repos := make([]claudeRepo, 0, len(ws.Repos))
	for _, r := range ws.Repos {
		repos = append(repos, claudeRepo{ID: r.ID, Path: r.Path, Ref: r.Ref, RefKind: r.RefKind, Commit: r.Commit})
	}
	return claudeResult{ID: ws.ID, Session: session, Path: ws.Path, Parent: optional(ws.Parent), Repos: repos, Warnings: a.warnings(), Runner: lifetime.RunnerClaude}
}

// specsBeforeDash checks the repo specs before "--". There may be none,
// for an empty workspace.
func specsBeforeDash(cmd *cobra.Command, args []string) error {
	specs, _ := splitAtDash(cmd, args)
	return validSpecs(cmd, specs)
}

// claudeArgsAfterDash refuses a --settings among the arguments for claude that
// isn't one inline JSON object, or a second one, before anything is created
// (ADR 0024). One inline object passes, for the caller's own settings;
// noSettingsAfterDash, below, refuses every --settings.
func claudeArgsAfterDash(cmd *cobra.Command, args []string) error {
	_, after := splitAtDash(cmd, args)
	if err := claude.CheckArgs(after); err != nil {
		return newError(codeUsage, err)
	}
	return nil
}

// noSettingsAfterDash refuses any --settings among the arguments for claude:
// an agent's child, or a review, doesn't take the caller's settings.
func noSettingsAfterDash(cmd *cobra.Command, args []string) error {
	_, after := splitAtDash(cmd, args)
	caller, _, err := claude.SplitSettings(after)
	if err != nil {
		return newError(codeUsage, err)
	}
	if caller != nil {
		return newError(codeUsage, claude.ErrSettingsArg)
	}
	return nil
}

// splitAtDash separates the arguments before "--" from those after it.
func splitAtDash(cmd *cobra.Command, args []string) (before, after []string) {
	n := cmd.ArgsLenAtDash()
	if n < 0 {
		return args, nil
	}
	return args[:n], args[n:]
}

// addCreateFlags adds the flags shared by commands that create a workspace.
func addCreateFlags(cmd *cobra.Command, name *string, offline *bool) {
	cmd.Flags().StringVar(name, "name", "", "derive the workspace id from this name")
	cmd.Flags().BoolVar(offline, "offline", false, "don't fetch; use the cache as-is")
}
