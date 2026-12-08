package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"time"

	"github.com/spf13/cobra"

	"github.com/bobcob7/workspaces/internal/agent"
	"github.com/bobcob7/workspaces/internal/lifetime"
	"github.com/bobcob7/workspaces/internal/machine"
	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
	"github.com/bobcob7/workspaces/internal/runner"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// waitGone is the status of a child whose workspace is no longer listed.
const waitGone = "gone"

// defaultMachinePoll is how often ws machine wait reads the sessions.
const defaultMachinePoll = 5 * time.Second

// defaultMachineWaitTimeout is ws machine wait's --timeout default.
const defaultMachineWaitTimeout = 60 * time.Minute

// printRefreshTimeout bounds the second listing of remote children that a wait
// makes before it prints, so a hung environment can't hold the output back.
const printRefreshTimeout = 5 * time.Second

type machineWaitOptions struct {
	any     bool
	timeout time.Duration
	// ignoreQuestions keeps waiting although a child has an open question or
	// approval request to the caller.
	ignoreQuestions bool
}

// waitTarget is a child ws machine wait waits on.
type waitTarget struct {
	id   string
	gone bool // named by id after its workspace was removed
	// quiet is whether the previous poll saw it idle or stopped with no
	// busy descendant.
	quiet bool
	// remote is the child on another environment, nil for a local one.
	remote *remoteChild
	// polled is when the environment was last asked, and last what it said.
	polled time.Time
	last   childState
	// warned is whether a failure to ask the environment was reported.
	warned bool
	// caller is the workspace that waits; a copy must name it as an ancestor.
	caller string
	// refused is the controller's refusal to let caller ask about the child.
	refused error
}

// machineWaitItemJSON is one child in ws machine wait's output.
type machineWaitItemJSON struct {
	ID          string                 `json:"id"`
	Environment string                 `json:"environment"`
	Session     *string                `json:"session"`
	Role        *string                `json:"role"`
	Status      string                 `json:"status"`
	Finished    bool                   `json:"finished"`
	Outcome     string                 `json:"outcome"`
	Result      *machineResultInfoJSON `json:"result"`
	Progress    *progressJSON          `json:"progress"`
	Rollup      *rollupJSON            `json:"rollup"`
	Error       *itemErrorJSON         `json:"error"`
	Runner      *string                `json:"runner"`
	Model       *string                `json:"model"`
	WSRunner    *machineWaitRunnerJSON `json:"ws_runner"`
	// ClaudeHeadless is a claude-headless child's details; absent otherwise.
	ClaudeHeadless *claudeHeadlessJSON `json:"claude_headless,omitzero"`
	Blocked        *listBlockedJSON    `json:"blocked"`
	// Messages are the open questions and approval requests that blocked the
	// wait: subject and options only.
	Messages []askMessageJSON `json:"messages,omitzero"`
	// PermissionPolicy is a claude-headless child's policy; absent for the others.
	PermissionPolicy string `json:"permission_policy,omitempty"`
}

// machineWaitRunnerJSON is a ws runner child's details in ws machine wait
// (ADR 0063): from its session while it's listed, and its usage.json once
// it has one.
type machineWaitRunnerJSON struct {
	ModelAlias string      `json:"model_alias"`
	Endpoint   string      `json:"endpoint"`
	Exit       *string     `json:"exit"`
	Steps      int         `json:"steps"`
	Restarts   int         `json:"restarts"`
	Usage      agent.Usage `json:"usage"`
	// WallSeconds and UsageFile are null until the child has a usage.json.
	WallSeconds     *int    `json:"wall_seconds"`
	UsageFile       *string `json:"usage_file"`
	EndpointChanges int     `json:"endpoint_changes"`
}

// progressSource is what a child's progress is read from: the records under
// root, the workspaces that give the tree its shape, and the remote children
// whose rollups count under it.
type progressSource struct {
	store  *machine.Store
	root   string
	list   []workspace.Workspace
	remote []remoteChild
}

// childState is one poll's view of a target.
type childState struct {
	status   string
	session  string
	runner   string
	model    string
	wsRunner *machineWaitRunnerJSON
	headless *claudeHeadlessJSON
	// permissionPolicy is a claude-headless child's policy.
	permissionPolicy string
	// blocked is why the child can't go on by itself, nil when it can.
	blocked  *lifetime.Blocked
	quiet    bool // idle or stopped, and no descendant working or starting
	finished bool
	record   machine.Record
	// progress and rollup are a remote child's, as its environment reported them.
	progress *progressJSON
	rollup   *rollupJSON
	// asks are the open questions and approval requests to the caller from
	// the child or its descendants, oldest first; empty when the child has a
	// verdict, is finished, or the wait ignores questions.
	asks []mailapi.Entry
}

func (a *App) newMachineWaitCmd() *cobra.Command {
	var opts machineWaitOptions
	cmd := &cobra.Command{
		Use:   "wait [--any] [--timeout <DURATION>] <WORKSPACE>...",
		Short: "Wait for children to finish, then print each one's verdict",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return usageErrorf("%s needs a workspace", commandName(cmd))
			}
			return nil
		},
		RunE: runE(a.withConfigUnswept(func(cmd *cobra.Command, args []string) error {
			return a.runMachineWait(cmd.Context(), args, &opts)
		})),
	}
	cmd.Flags().BoolVar(&opts.any, "any", false, "return when any one child has finished, not all of them")
	cmd.Flags().BoolVar(&opts.ignoreQuestions, "ignore-questions", false, "keep waiting although a child has asked you a question or for an approval")
	cmd.Flags().DurationVar(&opts.timeout, "timeout", defaultMachineWaitTimeout, "give up after this long, such as 90m")
	return cmd
}

// runMachineWait resolves the children named in args, then polls them until
// they are finished, and prints each one's status and result.
func (a *App) runMachineWait(ctx context.Context, args []string, opts *machineWaitOptions) error {
	if opts.timeout <= 0 {
		return usageErrorf("--timeout must be positive, got %s", opts.timeout)
	}
	if len(args) == 0 {
		return usageErrorf("ws machine wait needs a workspace")
	}
	caller, err := a.caller()
	if err != nil {
		return err
	}
	list, err := a.workspaces.List()
	if err != nil {
		return fmt.Errorf("listing workspaces: %w", err)
	}
	root := machine.Root(list, caller)
	store := machine.NewStore(a.paths.State)
	live, removed := a.listRemoteChildren(ctx, caller, descendantIDs(list, caller))
	targets, err := a.waitTargets(args, list, caller, root, store, live)
	if err != nil {
		return err
	}
	return a.waitForChildren(ctx, targets, root, store, opts, slices.Concat(live, removed))
}

// waitTargets resolves args, in order, without duplicates. Each must be a
// descendant of caller, or a child removed with its result kept under root.
func (a *App) waitTargets(args []string, list []workspace.Workspace, caller, root string, store *machine.Store, remote []remoteChild) ([]waitTarget, error) {
	below := descendants(list, caller)
	targets := make([]waitTarget, 0, len(args))
	listed := map[string]bool{}
	for _, arg := range args {
		t, err := a.waitTargetOf(arg, below, caller, root, store, remote)
		if err != nil {
			return nil, err
		}
		if listed[t.id] {
			continue
		}
		listed[t.id] = true
		targets = append(targets, t)
	}
	return targets, nil
}

// waitTargetOf resolves one argument of ws machine wait.
func (a *App) waitTargetOf(arg string, below map[string]bool, caller, root string, store *machine.Store, remote []remoteChild) (waitTarget, error) {
	ws, err := a.workspaces.Find(arg)
	switch {
	case err == nil && below[ws.ID]:
		return waitTarget{id: ws.ID}, nil
	case err == nil:
		return waitTarget{}, newError(codeNotDescendant, fmt.Errorf("%s is not a workspace this one started", ws.ID))
	case !errors.Is(err, workspace.ErrNotFound):
		return waitTarget{}, domainError(err)
	}
	if rc, ok := remoteByID(remote, arg); ok {
		return waitTarget{id: arg, caller: caller, remote: &rc}, nil
	}
	rec, readErr := store.Read(root, arg)
	if readErr != nil {
		return waitTarget{}, fmt.Errorf("reading %s's machine record: %w", arg, readErr)
	}
	if rec.Found() && slices.Contains(rec.Ancestors(), caller) {
		return waitTarget{id: arg, gone: true}, nil
	}
	return copiedWaitTarget(store, root, caller, arg, err)
}

// waitForChildren polls every target until they are finished (or one is,
// with --any), or the timeout passes, then prints them.
func (a *App) waitForChildren(ctx context.Context, targets []waitTarget, root string, store *machine.Store, opts *machineWaitOptions, remote []remoteChild) error {
	timer := time.NewTimer(opts.timeout)
	defer timer.Stop()
	warnedRead := map[string]bool{}
	for {
		listing, err := a.lifetime.List(ctx)
		if err != nil {
			return err
		}
		states := a.pollChildren(ctx, targets, listing.Workspaces, root, store, warnedRead)
		a.attachAsks(ctx, targets, states, entryWorkspaces(listing.Workspaces), root, opts, warnedRead)
		for i := range targets {
			if targets[i].refused != nil {
				return targets[i].refused
			}
		}
		src := progressSource{store: store, root: root, list: entryWorkspaces(listing.Workspaces)}
		if waitDone(states, opts) {
			return a.printWait(targets, states, opts, a.printSource(ctx, src, remote))
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("waiting for children: %w", ctx.Err())
		case <-timer.C:
			return a.printWait(targets, states, opts, a.printSource(ctx, src, remote))
		case <-time.After(a.machinePoll):
		}
	}
}

// pollChildren is one poll's state for each target, in order. A record that
// can't be read is one warning per target, and an empty record.
func (a *App) pollChildren(ctx context.Context, targets []waitTarget, entries []lifetime.Entry, root string, store *machine.Store, warnedRead map[string]bool) []childState {
	states := make([]childState, len(targets))
	for i := range targets {
		if targets[i].remote != nil {
			states[i] = a.pollRemoteTarget(ctx, &targets[i], root)
			continue
		}
		id := targets[i].id
		rec, err := store.Read(root, id)
		if err != nil {
			if !warnedRead[id] {
				warnedRead[id] = true
				a.warned = append(a.warned, fmt.Sprintf("couldn't read %s's machine record: %v", id, err))
			}
			rec = machine.Record{Child: id}
		}
		states[i] = pollChild(&targets[i], entries, rec)
		a.readUsage(&states[i], store.Dir(root, id), warnedRead)
	}
	return states
}

// readUsage fills a ws runner child's details from usage.json in dir, which
// is all there is of a removed child. A listed child keeps its session's
// details and gains where its usage is and how long it ran.
func (a *App) readUsage(st *childState, dir string, warnedRead map[string]bool) {
	path := filepath.Join(dir, runner.UsageName)
	usage, err := runner.ReadUsage(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return
	case err != nil:
		if !warnedRead[path] {
			warnedRead[path] = true
			a.warned = append(a.warned, fmt.Sprintf("couldn't read %s: %v", path, err))
		}
		return
	}
	wall := usage.WallSeconds
	if st.status == waitGone {
		st.runner, st.model = lifetime.RunnerWS, usage.Model
		st.wsRunner = usageRunnerJSON(&usage, path)
		return
	}
	if st.wsRunner != nil {
		st.wsRunner.WallSeconds, st.wsRunner.UsageFile = &wall, &path
	}
}

// usageRunnerJSON is a ws runner child's details from its usage.json.
func usageRunnerJSON(u *runner.Usage, path string) *machineWaitRunnerJSON {
	changes := max(len(u.Endpoints)-1, 0)
	wall := u.WallSeconds
	return &machineWaitRunnerJSON{
		ModelAlias:      u.ModelAlias,
		Endpoint:        u.Endpoint,
		Exit:            optional(u.Exit),
		Steps:           u.Steps,
		Restarts:        u.Restarts,
		Usage:           u.Usage,
		WallSeconds:     &wall,
		UsageFile:       &path,
		EndpointChanges: changes,
	}
}

// waitRunnerJSON is a listed ws runner's details in ws machine wait, nil for
// any other session.
func waitRunnerJSON(info *lifetime.RunnerInfo) *machineWaitRunnerJSON {
	if info == nil {
		return nil
	}
	return &machineWaitRunnerJSON{
		ModelAlias:      info.Alias,
		Endpoint:        info.Endpoint,
		Exit:            info.Exit,
		Steps:           info.Step,
		Restarts:        info.Restarts,
		Usage:           info.Usage,
		EndpointChanges: info.EndpointChanges,
	}
}

// pollChild is t's state from entries and its record, and records whether
// it was quiet for the next poll.
func pollChild(t *waitTarget, entries []lifetime.Entry, rec machine.Record) childState {
	entry, found := entryByID(entries, t.id)
	if t.gone || !found {
		return childState{status: waitGone, finished: true, record: rec}
	}
	var st childState
	st.record = rec
	if entry.Session == nil {
		st.status = string(lifetime.StateStarting)
	} else {
		st.status = string(entry.Session.State)
		st.session = entry.Session.ID
		st.runner = entry.Session.Runner
		st.model = entry.Session.Model
		st.permissionPolicy = entry.Session.PermissionPolicy
		st.wsRunner = waitRunnerJSON(entry.Session.WSRunner)
		st.headless = listClaudeHeadless(entry.Session.Headless)
		st.blocked = entry.Session.Blocked
	}
	idle := st.status == string(lifetime.StateIdle) || st.status == string(lifetime.StateStopped)
	st.quiet = idle && !busyDescendant(entries, t.id)
	st.finished = st.quiet && (rec.Result != nil || t.quiet)
	t.quiet = st.quiet
	return st
}

// entryByID is the entry for workspace id in entries, if there is one.
func entryByID(entries []lifetime.Entry, id string) (lifetime.Entry, bool) {
	for i := range entries {
		if entries[i].Workspace.ID == id {
			return entries[i], true
		}
	}
	return lifetime.Entry{}, false
}

// busyDescendant is whether a descendant of workspace id is working or
// starting, or has no session yet.
func busyDescendant(entries []lifetime.Entry, id string) bool {
	below := descendants(entryWorkspaces(entries), id)
	for i := range entries {
		if !below[entries[i].Workspace.ID] {
			continue
		}
		s := entries[i].Session
		if s == nil || s.State == lifetime.StateWorking || s.State == lifetime.StateStarting {
			return true
		}
	}
	return false
}

// waitDone is whether the wait can return: a child has asked the caller
// something, or every child is finished, or with --any one is.
func waitDone(states []childState, opts *machineWaitOptions) bool {
	if slices.ContainsFunc(states, func(s childState) bool { return len(s.asks) > 0 }) {
		return true
	}
	if opts.any {
		return slices.ContainsFunc(states, func(s childState) bool { return s.finished })
	}
	return !slices.ContainsFunc(states, func(s childState) bool { return !s.finished })
}

// printWait prints each target's item, and its error. A child not finished
// at the timeout is wait_timeout, except with --any when another finished.
func (a *App) printWait(targets []waitTarget, states []childState, opts *machineWaitOptions, src progressSource) error {
	anyFinished := slices.ContainsFunc(states, func(s childState) bool { return s.finished })
	returned := anyFinished && opts.any || slices.ContainsFunc(states, func(s childState) bool { return len(s.asks) > 0 })
	var items itemResults
	results := make([]machineWaitItemJSON, 0, len(targets))
	for i := range targets {
		id := targets[i].id
		s := &states[i]
		item := machineWaitItemJSON{
			ID:               id,
			Environment:      targets[i].environment(),
			Session:          optional(s.session),
			Role:             optional(s.record.Role()),
			Status:           s.status,
			Finished:         s.finished,
			Outcome:          waitOutcome(s),
			Result:           resultInfo(&s.record),
			Runner:           optional(s.runner),
			Model:            optional(s.model),
			WSRunner:         s.wsRunner,
			ClaudeHeadless:   s.headless,
			Blocked:          listBlocked(s.blocked),
			PermissionPolicy: s.permissionPolicy,
		}
		if len(s.asks) > 0 {
			item.Blocked, item.Messages = askBlocked(s.asks), asksFrom(s.asks, nil)
		}
		if targets[i].remote != nil {
			item.Progress, item.Rollup = s.progress, s.rollup
		} else {
			item.Progress, item.Rollup = a.childProgress(src.store, src.root, src.list, id, src.remote)
		}
		item.Error = items.add(id, waitItemError(id, s, opts, returned))
		results = append(results, item)
	}
	return a.finishItems("children", results, &items)
}

// printSource is src with the remote children asked again, right before a wait
// prints its items: the list from the start is stale after a long wait. Nothing
// is asked when that first list had no children. A refresh that fails keeps the
// first list; its warnings are still reported.
func (a *App) printSource(ctx context.Context, src progressSource, first []remoteChild) progressSource {
	src.remote = first
	if len(first) == 0 {
		return src
	}
	caller, err := a.caller()
	if err != nil {
		a.warned = append(a.warned, fmt.Sprintf("couldn't ask for children on other environments: %v", err))
		return src
	}
	refreshCtx, cancel := context.WithTimeout(ctx, printRefreshTimeout)
	defer cancel()
	live, removed, warnings := a.remoteChildren(refreshCtx, caller, descendantIDs(src.list, caller))
	a.warned = append(a.warned, warnings...)
	children := slices.Concat(live, removed)
	if len(children) > 0 || len(warnings) == 0 {
		src.remote = children
	}
	return src
}

// waitOutcome is input or approval while a child has asked the caller
// something; else pending until it finishes; then its result's outcome, else
// the reason it is blocked, else missing.
func waitOutcome(s *childState) string {
	switch {
	case len(s.asks) > 0:
		return askBlocked(s.asks).Reason
	case !s.finished:
		return "pending"
	case s.record.Result == nil && s.blocked != nil:
		return s.blocked.Reason
	case s.record.Result == nil:
		return "missing"
	}
	outcome, _ := s.record.Outcome()
	return string(outcome)
}

// waitItemError is the error of one child in ws machine wait, or nil.
// returned is whether the wait returned early, for a finished child with
// --any or a child's question: the others are reported as they are.
func waitItemError(id string, s *childState, opts *machineWaitOptions, returned bool) error {
	if len(s.asks) > 0 {
		return newError(codeChildInput, fmt.Errorf("%s asked you: %s; answer it with ws machine reply, then run ws machine wait again", id, askDetail(&s.asks[0])))
	}
	if s.finished {
		return childFinishedError(id, &s.record, s.blocked)
	}
	if returned {
		return nil
	}
	return newError(codeWaitTimeout, fmt.Errorf("%s is still %s after %s; run ws machine wait again to keep waiting", id, s.status, opts.timeout))
}

// childFinishedError is child_failed when a finished child's verdict failed
// or it recorded none, and nil otherwise. A child blocked with no verdict is
// named by its block.
func childFinishedError(id string, rec *machine.Record, blocked *lifetime.Blocked) error {
	outcome, ok := rec.Outcome()
	switch {
	case !ok && blocked != nil:
		return newError(codeChildFailed, fmt.Errorf("%s is blocked (%s: %s) and recorded no verdict", id, blocked.Reason, blocked.Detail))
	case !ok:
		return newError(codeChildFailed, fmt.Errorf("%s finished without recording a verdict", id))
	case outcome == machine.OutcomeFail:
		return newError(codeChildFailed, fmt.Errorf("%s finished with verdict %s", id, rec.Result.Verdict))
	}
	return nil
}

// askBlocked is why a child with open asks can't go on: its first one.
func askBlocked(asks []mailapi.Entry) *listBlockedJSON {
	reason := lifetime.BlockedInput
	if asks[0].Kind == mail.KindApprovalRequest {
		reason = lifetime.BlockedApproval
	}
	return &listBlockedJSON{Reason: reason, Detail: askDetail(&asks[0])}
}

// attachAsks gives each target that has no verdict and isn't finished its
// open questions and approval requests to the caller, from the target or any
// of its descendants (design §6.3). It does nothing with --ignore-questions
// or without a mailbox; a mailbox that can't be read is one warning.
func (a *App) attachAsks(ctx context.Context, targets []waitTarget, states []childState, list []workspace.Workspace, root string, opts *machineWaitOptions, warned map[string]bool) {
	if opts.ignoreQuestions || a.dialMail == nil {
		return
	}
	asks, err := a.openAsks(ctx)
	if err != nil {
		if isDaemonDown(err) {
			return
		}
		if key := "mail " + root; !warned[key] {
			warned[key] = true
			a.warned = append(a.warned, fmt.Sprintf("couldn't read the mailbox for questions: %v", err))
		}
		return
	}
	for i := range targets {
		if states[i].finished || states[i].record.Result != nil {
			continue
		}
		from := descendants(list, targets[i].id)
		from[targets[i].id] = true
		for j := range asks {
			if asks[j].From.Kind == mailapi.KindAgent && from[asks[j].From.Workspace] {
				states[i].asks = append(states[i].asks, asks[j])
			}
		}
	}
}
