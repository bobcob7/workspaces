package environment

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/bobcob7/workspaces/internal/envproto"
	"github.com/bobcob7/workspaces/internal/envscope"
	"github.com/bobcob7/workspaces/internal/mail"
)

// ErrWorkspaceNotFound is returned by LocalScopes for a workspace that doesn't exist here.
var ErrWorkspaceNotFound = errors.New("workspace not found")

const (
	// sweepInterval is how often the controller sweeps the scope ledger (design §2.6).
	sweepInterval = time.Minute
	// snapshotFresh is how old a snapshot may be and still say what an environment runs.
	snapshotFresh = 90 * time.Second
	// cleanupTimeout bounds cleanup that must run after the request's context is done.
	cleanupTimeout = 10 * time.Second
	// stateRemoved is the scope state of an environment with no record.
	stateRemoved = "removed"
	// codeUsage is the error code of a request the controller refuses as malformed.
	codeUsage = "usage"
)

// localRef is the controller's own environment in a scope.
func localRef() envscope.Ref {
	return envscope.Ref{ID: envscope.Local, Name: envscope.Local}
}

// SetLocalMail sets the controller's own mailboxes, where messages up from
// environments are appended. Call it before Start.
func (c *Controller) SetLocalMail(m LocalMail) {
	c.mail = m
}

// SetLocalScopes sets where local workspaces' scopes and the scope ledger come
// from. Call it before Start.
func (c *Controller) SetLocalScopes(l LocalScopes, ledger *envscope.Ledger) {
	c.local = l
	c.ledger = ledger
}

// Scope runs one scope operation for caller ("local" or an environment id)
// and returns the reply to send. op is "envs", "spawn", "children" or
// "child"; args the JSON body. It never returns a Go error: failures are
// error replies with ws error codes.
func (c *Controller) Scope(ctx context.Context, caller, op string, args json.RawMessage) envproto.Reply {
	return c.scope(ctx, caller, op, args, "")
}

// scope is Scope. requestID is the up request's id, which a spawn reuses on
// the target, or "" for a fresh one.
func (c *Controller) scope(ctx context.Context, caller, op string, args json.RawMessage, requestID string) envproto.Reply {
	wire := scopeWireOp(op)
	if wire == "" {
		return scopeFailure(&scopeError{code: codeUsage, message: fmt.Sprintf("unknown scope operation %q", op)})
	}
	if c.ledger == nil || c.local == nil {
		return scopeFailure(errors.New("scopes aren't set up"))
	}
	parsed, err := envproto.DecodeArgs(wire, args)
	if err != nil {
		return scopeFailure(err)
	}
	switch a := parsed.(type) {
	case *envproto.ScopeEnvsArgs:
		return c.scopeEnvs(caller, &a.ScopeCallerArgs) //nolint:contextcheck // the scope ledger reads take no context (ADR 0082)
	case *envproto.ScopeSpawnArgs:
		return c.scopeSpawn(ctx, caller, a, requestID)
	case *envproto.ScopeChildrenArgs:
		return c.scopeChildren(ctx, caller, a)
	case *envproto.ScopeChildArgs:
		return c.scopeChild(ctx, caller, a)
	case *envproto.ScopeMailArgs:
		return c.scopeMail(ctx, caller, a)
	}
	return scopeFailure(&scopeError{code: codeUsage, message: "not a scope operation"})
}

// scopeWireOp is the envproto operation of a scope operation name, or "".
func scopeWireOp(op string) string {
	switch op {
	case "envs":
		return envproto.OpScopeEnvs
	case "spawn":
		return envproto.OpScopeSpawn
	case "children":
		return envproto.OpScopeChildren
	case "child":
		return envproto.OpScopeChild
	case "mail":
		return envproto.OpScopeMail
	}
	return ""
}

// scopeEnvs lists the environments in the caller's scope and their states.
func (c *Controller) scopeEnvs(caller string, a *envproto.ScopeCallerArgs) envproto.Reply {
	scope, err := c.effectiveScope(caller, a)
	if err != nil {
		return scopeFailure(err)
	}
	refs := scope.Refs()
	envs := make([]envproto.ScopeEnv, 0, len(refs))
	for _, ref := range refs {
		envs = append(envs, envproto.ScopeEnv{Name: ref.Name, ID: ref.ID, State: c.envState(ref.ID), Current: ref.ID == caller})
	}
	return okReply(envproto.ScopeEnvsResult{Environments: envs})
}

// envState is the scope state of environment id: "online", "offline" or "removed".
func (c *Controller) envState(id string) string {
	if id == envscope.Local {
		return envproto.StatusOnline
	}
	rec, err := c.store.ByID(id)
	if err != nil || rec.State != StateEnrolled {
		return stateRemoved
	}
	if c.isOnline(id) {
		return envproto.StatusOnline
	}
	return envproto.StatusOffline
}

// isOnline reports whether environment id's last hello said it is online.
func (c *Controller) isOnline(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.presence[id].online
}

// effectiveScope is the scope a caller's operation sees: a person's grant
// (on the daemon socket) or an environment's ledger ceiling, narrowed to
// what its request claims.
func (c *Controller) effectiveScope(caller string, a *envproto.ScopeCallerArgs) (envscope.Scope, error) {
	if caller == envscope.Local {
		return c.localScope(a)
	}
	return c.environmentScope(caller, a)
}

// localScope is the caller's own workspace's scope file, ignoring any claim;
// a grant with no workspace is every enrolled environment.
func (c *Controller) localScope(a *envproto.ScopeCallerArgs) (envscope.Scope, error) {
	if a.Workspace != nil {
		return c.local.Scope(*a.Workspace)
	}
	recs, err := c.store.List()
	if err != nil {
		return envscope.Scope{}, err
	}
	refs := make([]envscope.Ref, 0, len(recs))
	for i := range recs {
		if recs[i].State == StateEnrolled {
			refs = append(refs, envscope.Ref{ID: recs[i].ID, Name: recs[i].Name})
		}
	}
	return envscope.New(localRef(), refs)
}

// environmentScope is the ledger ceiling for environment caller's workspace
// and its ancestors (the first entry on that chain), narrowed to the claim.
// Without an entry the scope is the caller alone.
func (c *Controller) environmentScope(caller string, a *envproto.ScopeCallerArgs) (envscope.Scope, error) {
	if a.Workspace == nil {
		return envscope.Scope{}, &scopeError{code: codeUsage, message: "a scope operation needs a workspace"}
	}
	rec, err := c.store.ByID(caller)
	if err != nil {
		return envscope.Scope{}, err
	}
	self := envscope.Ref{ID: rec.ID, Name: rec.Name}
	ceiling, err := c.ledger.Ceiling(caller, append([]string{*a.Workspace}, a.Ancestors...))
	if err != nil {
		return envscope.Scope{}, err
	}
	if ceiling == nil {
		return envscope.Only(self), nil
	}
	refs, err := c.refsOf(ceiling)
	if err != nil {
		return envscope.Scope{}, err
	}
	ceilingScope, err := envscope.New(self, refs)
	if err != nil {
		return envscope.Scope{}, err
	}
	return ceilingScope.Intersect(a.Scope), nil
}

// refsOf names the environments with ids; removed environments drop out.
func (c *Controller) refsOf(ids []string) ([]envscope.Ref, error) {
	refs := make([]envscope.Ref, 0, len(ids))
	for _, id := range ids {
		if id == envscope.Local {
			refs = append(refs, localRef())
			continue
		}
		rec, err := c.store.ByID(id)
		if errors.Is(err, ErrUnknown) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if rec.State == StateEnrolled {
			refs = append(refs, envscope.Ref{ID: rec.ID, Name: rec.Name})
		}
	}
	return refs, nil
}

// namedInScope is the environment called name in scope. A name outside the
// scope is environment_out_of_scope, enrolled or not, so an agent learns
// nothing about environments it can't use. A name in scope whose environment
// was removed is environment_unknown.
func (c *Controller) namedInScope(eff envscope.Scope, name string) (envscope.Ref, error) {
	ref, ok := eff.ByName(name)
	if !ok {
		return envscope.Ref{}, &envscope.OutOfScopeError{Environment: name, Allowed: eff.Names()}
	}
	if ref.ID == envscope.Local {
		return ref, nil
	}
	rec, err := c.store.ByID(ref.ID)
	if errors.Is(err, ErrUnknown) || (err == nil && rec.State != StateEnrolled) {
		return envscope.Ref{}, &scopeError{
			code:    "environment_unknown",
			message: "no environment called " + name,
			details: map[string]any{"environment": name},
		}
	}
	if err != nil {
		return envscope.Ref{}, err
	}
	return ref, nil
}

// scopeSpawn creates a child on the target environment with the scope the
// caller may grant, and records it in the ledger.
func (c *Controller) scopeSpawn(ctx context.Context, caller string, a *envproto.ScopeSpawnArgs, requestID string) envproto.Reply {
	eff, err := c.effectiveScope(caller, &a.ScopeCallerArgs) //nolint:contextcheck // the scope ledger reads take no context (ADR 0082)
	if err != nil {
		return scopeFailure(err)
	}
	target, err := c.spawnTarget(caller, eff, a.Target)
	if err != nil {
		return scopeFailure(err)
	}
	child, err := c.childScope(eff, target, a.Narrow)
	if err != nil {
		return scopeFailure(err)
	}
	if err = c.requireScopes(target); err != nil {
		return scopeFailure(err)
	}
	create := a.Create
	create.Scope = scopeGrant(caller, a.Workspace, child)
	create.Spawn = a.Spawn
	reply, err := c.forward(ctx, target.Name, envproto.OpWorkspaceCreate, create, requestID)
	if err != nil {
		return scopeFailure(err)
	}
	if !reply.OK {
		return reply
	}
	return c.recordChild(ctx, caller, a, target, child, reply)
}

// spawnTarget is the environment a spawn names, when the caller may start a child there.
func (c *Controller) spawnTarget(caller string, eff envscope.Scope, name string) (envscope.Ref, error) {
	target, err := c.namedInScope(eff, name)
	if err != nil {
		return envscope.Ref{}, err
	}
	if target.ID == envscope.Local && caller != envscope.Local {
		return envscope.Ref{}, &scopeError{code: codeUsage, message: "starting a child on local from an environment isn't supported yet"}
	}
	if target.ID == caller {
		return envscope.Ref{}, &scopeError{code: codeUsage, message: "spawn on your own environment without --env"}
	}
	return target, nil
}

// childScope is the scope of a child on target: the caller's when narrow is
// null, else the named environments of the caller's scope, with target itself.
func (c *Controller) childScope(eff envscope.Scope, target envscope.Ref, narrow []string) (envscope.Scope, error) {
	if narrow == nil {
		return envscope.New(target, eff.Refs())
	}
	ids := make([]string, 0, len(narrow))
	for _, name := range narrow {
		ref, err := c.namedInScope(eff, name)
		if err != nil {
			return envscope.Scope{}, err
		}
		ids = append(ids, ref.ID)
	}
	return eff.Narrow(target, ids)
}

// requireScopes refuses a target whose agent is online but too old to create a child with a scope.
func (c *Controller) requireScopes(target envscope.Ref) error {
	c.mu.Lock()
	h := c.presence[target.ID]
	c.mu.Unlock()
	if !h.online || h.hello == nil || h.hello.Protocol >= envproto.ProtocolScopes {
		return nil
	}
	return &OutdatedError{
		Environment: target.Name,
		Op:          envproto.OpWorkspaceCreate,
		WSVersion:   h.hello.WSVersion,
		Protocol:    h.hello.Protocol,
		Need:        envproto.ProtocolScopes,
	}
}

// scopeGrant is the scope a child is created with: child's refs, and the
// caller's workspace as its parent (null for a person's grant).
func scopeGrant(caller string, workspace *string, child envscope.Scope) *envproto.ScopeGrant {
	refs := child.Refs()
	envs := make([]envproto.EnvRef, 0, len(refs))
	for _, ref := range refs {
		envs = append(envs, envproto.EnvRef{ID: ref.ID, Name: ref.Name})
	}
	grant := &envproto.ScopeGrant{Environments: envs}
	if workspace != nil {
		grant.Parent = &envproto.WorkspaceAt{Environment: caller, Workspace: *workspace}
	}
	return grant
}

// recordChild writes the ledger entry for the child a target created, and
// returns the target's result with the environment and scope names added. A
// failed write removes the child again.
func (c *Controller) recordChild(ctx context.Context, caller string, a *envproto.ScopeSpawnArgs, target envscope.Ref, child envscope.Scope, reply envproto.Reply) envproto.Reply {
	var created struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(reply.Result, &created); err != nil || created.ID == "" {
		return scopeFailure(errors.New("the child's id is missing from its create reply"))
	}
	entry := envscope.Entry{
		Environment: target.ID,
		Workspace:   created.ID,
		Scope:       child.IDs(),
		Parent:      ledgerParent(caller, a.Workspace),
		Role:        spawnRole(a.Spawn),
		CreatedAt:   c.now().UTC(),
	}
	if err := c.ledger.Put(ctx, &entry); err != nil {
		cleanup, cancel := cleanupContext(ctx)
		defer cancel()
		if _, rmErr := c.forward(cleanup, target.Name, envproto.OpWorkspaceRm, envproto.RmArgs{Workspace: created.ID}, ""); rmErr != nil {
			c.log.WarnContext(ctx, "orphaned child not removed", "environment", target.Name, "error", rmErr)
		}
		return scopeFailure(fmt.Errorf("recording the child: %w", err))
	}
	return spawnReply(reply, target.Name, child)
}

// ledgerParent is the ledger parent of a child spawned from workspace ws on caller; nil for a person's grant.
func ledgerParent(caller string, workspace *string) *envscope.Parent {
	if workspace == nil {
		return nil
	}
	return &envscope.Parent{Environment: caller, Workspace: *workspace}
}

// spawnRole is the child's role, or nil when it has none.
func spawnRole(spawn *envproto.SpawnInfo) *string {
	if spawn == nil {
		return nil
	}
	role := spawn.Role
	return &role
}

// spawnReply is the target's create result with the environment and the child's scope names added.
func spawnReply(reply envproto.Reply, name string, child envscope.Scope) envproto.Reply {
	result := map[string]any{}
	if err := json.Unmarshal(reply.Result, &result); err != nil {
		return scopeFailure(fmt.Errorf("decoding the create reply: %w", err))
	}
	result["environment"] = name
	result["scope"] = child.Names()
	return okReply(result)
}

// scopeChildren lists the ledger children of the caller's workspace and its descendants.
func (c *Controller) scopeChildren(ctx context.Context, caller string, a *envproto.ScopeChildrenArgs) envproto.Reply {
	if a.Workspace == nil {
		return scopeFailure(&scopeError{code: codeUsage, message: "children needs a workspace"})
	}
	parents := append([]string{*a.Workspace}, a.Descendants...)
	entries, err := c.ledger.List() //nolint:contextcheck // the scope ledger reads take no context (ADR 0082)
	if err != nil {
		return scopeFailure(err)
	}
	children := []envproto.ScopeChild{}
	var found []*envscope.Entry
	for i := range entries {
		e := &entries[i]
		if e.Parent == nil || e.Parent.Environment != caller || !slices.Contains(parents, e.Parent.Workspace) {
			continue
		}
		rec, err := c.store.ByID(e.Environment)
		if err != nil {
			continue
		}
		children = append(children, envproto.ScopeChild{
			Environment: rec.Name,
			Workspace:   e.Workspace,
			Parent:      e.Parent.Workspace,
			Role:        e.Role,
			Entry:       c.childEntry(&rec, e.Workspace),
		})
		found = append(found, e)
	}
	retained := c.retainedEntries(ctx)
	var shown []envproto.ScopeRetained
	if len(children) > 0 || len(retained) > 0 {
		merger := c.rollupMerger(entries, retained)
		for i, e := range found {
			children[i].Rollup = rollupOf(merger, e)
		}
		shown = c.retainedShown(caller, parents, retained, merger)
	}
	return okReply(envproto.ScopeChildrenResult{Children: children, Retained: shown})
}

// retainedEntries are the removed remote children; none when the file can't be read, which is logged.
func (c *Controller) retainedEntries(ctx context.Context) []envscope.RetainedEntry {
	_, retained, err := envscope.RetainedOf(c.ledger).Load(ctx)
	if err != nil {
		c.log.WarnContext(ctx, "retained steps not read", "error", err)
		return nil
	}
	return retained
}

// retainedShown are the removed children of parents on caller that aren't live again.
func (c *Controller) retainedShown(caller string, parents []string, retained []envscope.RetainedEntry, merger *envscope.Merger) []envproto.ScopeRetained {
	var shown []envproto.ScopeRetained
	for i := range retained {
		r := &retained[i]
		if r.Parent.Environment != caller || !slices.Contains(parents, r.Parent.Workspace) || merger.Live(r.Environment, r.Workspace) {
			continue
		}
		rec, err := c.store.ByID(r.Environment)
		if err != nil {
			continue
		}
		shown = append(shown, envproto.ScopeRetained{Environment: rec.Name, Workspace: r.Workspace, Parent: r.Parent.Workspace, Done: r.Done})
	}
	return shown
}

// rollupMerger merges the snapshots of every enrolled environment with the ledger entries and the removed children (ADR 0092 D2).
func (c *Controller) rollupMerger(entries []envscope.Entry, retained []envscope.RetainedEntry) *envscope.Merger {
	recs, err := c.store.List()
	if err != nil {
		return envscope.NewMerger(nil, entries).WithRetained(retained)
	}
	var listed []envscope.Listed
	for i := range recs {
		if recs[i].State == StateEnrolled {
			listed = append(listed, c.listedWorkspaces(&recs[i])...)
		}
	}
	return envscope.NewMerger(listed, entries).WithRetained(retained)
}

// listedWorkspaces are the workspaces of rec's snapshot; none when it can't be read or decoded.
func (c *Controller) listedWorkspaces(rec *Record) []envscope.Listed {
	_, snap, err := c.store.Snapshot(rec.Name)
	if err != nil {
		return nil
	}
	listed, _, err := envscope.ListedOf(rec.ID, snap.Workspaces)
	if err != nil {
		return nil
	}
	return listed
}

// rollupOf is the merged rollup of a ledger child, or nil when its environment's snapshot doesn't list it.
func rollupOf(m *envscope.Merger, e *envscope.Entry) *envproto.ScopeRollup {
	steps, ok := m.Of(e.Environment, e.Workspace)
	if !ok {
		return nil
	}
	return &envproto.ScopeRollup{Total: steps.Total, Done: steps.Done, Retained: steps.Retained}
}

// childEntry is the ws list object for workspace ws in rec's snapshot, or null.
func (c *Controller) childEntry(rec *Record, ws string) json.RawMessage {
	_, snap, err := c.store.Snapshot(rec.Name)
	if err != nil {
		return json.RawMessage("null")
	}
	if entry, ok := snapshotWorkspace(&snap, ws); ok {
		return entry
	}
	return json.RawMessage("null")
}

// snapshotWorkspace is the ws list object for ws in snap, when snap lists it.
func snapshotWorkspace(snap *envproto.Snapshot, ws string) (json.RawMessage, bool) {
	var list []json.RawMessage
	if err := json.Unmarshal(snap.Workspaces, &list); err != nil {
		return nil, false
	}
	for _, raw := range list {
		var item struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(raw, &item); err == nil && item.ID == ws {
			return raw, true
		}
	}
	return nil, false
}

// scopeChild forwards one operation to a child the caller spawned, when the
// ledger says the caller or one of its descendants is the child's parent.
func (c *Controller) scopeChild(ctx context.Context, caller string, a *envproto.ScopeChildArgs) envproto.Reply {
	rec, err := c.store.Get(a.Environment)
	if err != nil && !errors.Is(err, ErrUnknown) {
		return scopeFailure(err)
	}
	if err != nil || rec.State != StateEnrolled {
		return scopeFailure(workspaceNotFound(a.Child))
	}
	entry, found, err := c.ledger.Get(rec.ID, a.Child) //nolint:contextcheck // the scope ledger reads take no context (ADR 0082)
	if err != nil {
		return scopeFailure(err)
	}
	if !found {
		return scopeFailure(workspaceNotFound(a.Child))
	}
	if entry.Parent == nil || entry.Parent.Environment != caller || entry.Parent.Workspace != a.Parent {
		return scopeFailure(&scopeError{
			code:    "not_descendant",
			message: "workspace " + a.Child + " isn't a descendant of your workspace",
			details: map[string]any{"workspace": a.Child},
		})
	}
	reply, err := c.forwardChild(ctx, rec.Name, a)
	if err != nil {
		return scopeFailure(err)
	}
	if a.Op == "rm" && (reply.OK || errorCode(reply) == "workspace_not_found") {
		c.dropEntry(ctx, &entry, true)
	}
	return reply
}

// forwardChild sends a child's status, logs, rm or record operation to environment name.
func (c *Controller) forwardChild(ctx context.Context, name string, a *envproto.ScopeChildArgs) (envproto.Reply, error) {
	switch a.Op {
	case "status":
		return c.forward(ctx, name, envproto.OpAgentStatus, envproto.WorkspaceArgs{Workspace: a.Child}, "")
	case "logs":
		return c.forward(ctx, name, envproto.OpAgentLogs, envproto.LogsArgs{Workspace: a.Child, Tail: a.Tail}, "")
	case "rm":
		return c.forward(ctx, name, envproto.OpWorkspaceRm, envproto.RmArgs{Workspace: a.Child, KeepChildren: a.KeepChildren}, "")
	case "record":
		return c.forward(ctx, name, envproto.OpMachineRecord, envproto.WorkspaceArgs{Workspace: a.Child}, "")
	case "mail":
		to, err := mailEnds(a.Message, a.Workspace)
		if err != nil {
			return envproto.Reply{}, err
		}
		// The agent takes mail only from the parent that started the tree,
		// so only the child's own parent may send down.
		if to != a.Child || a.Root != a.Child || a.Parent != *a.Workspace {
			return envproto.Reply{}, notInTree(to)
		}
		return c.forward(ctx, name, envproto.OpMailAppend, envproto.MailAppendArgs{Root: a.Root, Message: a.Message}, "")
	}
	return envproto.Reply{}, &scopeError{code: codeUsage, message: "op must be status, logs, rm, record or mail"}
}

// forward sends op with args to environment name and waits for its reply,
// under the op's timeout. requestID "" makes a fresh request id.
func (c *Controller) forward(ctx context.Context, name, op string, args any, requestID string) (envproto.Reply, error) {
	spec, ok := envproto.LookupOp(op)
	if !ok {
		return envproto.Reply{}, fmt.Errorf("%s: %w", op, ErrNotForwarded)
	}
	raw, err := json.Marshal(args)
	if err != nil {
		return envproto.Reply{}, fmt.Errorf("encoding %s: %w", op, err)
	}
	if requestID == "" {
		if requestID, err = newRequestID(); err != nil {
			return envproto.Reply{}, err
		}
	}
	req := CallRequest{Op: op, Args: raw, RequestID: requestID, Deadline: time.Now().Add(spec.Timeout)}
	return c.call(ctx, name, &req, envproto.CallerController, nil)
}

// workspaceNotFound is the error for a child the ledger doesn't hold.
func workspaceNotFound(ws string) error {
	return &scopeError{code: "workspace_not_found", message: "no workspace " + ws + " in the scope ledger"}
}

// sweepLedger drops the ledger entries whose child or parent is gone, and
// removes a child whose parent is gone (design §2.6).
func (c *Controller) sweepLedger(ctx context.Context) {
	if c.ledger == nil {
		return
	}
	entries, err := c.ledger.List() //nolint:contextcheck // the scope ledger reads take no context (ADR 0082)
	if err != nil {
		c.log.WarnContext(ctx, "scope ledger not swept", "error", err)
		return
	}
	for i := range entries {
		c.sweepEntry(ctx, &entries[i])
	}
}

// sweepEntry keeps, drops or removes the child of one ledger entry.
func (c *Controller) sweepEntry(ctx context.Context, e *envscope.Entry) {
	rec, err := c.store.ByID(e.Environment)
	if err != nil && !errors.Is(err, ErrUnknown) {
		c.log.WarnContext(ctx, "scope ledger entry kept", "workspace", e.Workspace, "error", err)
		return
	}
	if errors.Is(err, ErrUnknown) || rec.State != StateEnrolled {
		c.dropEntry(ctx, e, true)
		return
	}
	if c.absentFromSnapshot(&rec, e.Workspace, e.CreatedAt) {
		c.dropEntry(ctx, e, true)
		return
	}
	gone, err := c.parentGone(e)
	if err != nil {
		c.log.WarnContext(ctx, "scope ledger entry kept", "workspace", e.Workspace, "error", err)
		return
	}
	if !gone {
		c.seeEntry(ctx, &rec, e.Workspace)
		return
	}
	reply, err := c.forward(ctx, rec.Name, envproto.OpWorkspaceRm, envproto.RmArgs{Workspace: e.Workspace}, "")
	if err != nil {
		return
	}
	if reply.OK || errorCode(reply) == "workspace_not_found" {
		c.dropEntry(ctx, e, false)
	}
}

// absentFromSnapshot reports whether rec is online with a fresh snapshot, taken since the entry was written, that doesn't list ws.
func (c *Controller) absentFromSnapshot(rec *Record, ws string, since time.Time) bool {
	if !c.isOnline(rec.ID) {
		return false
	}
	snap, fresh := c.freshSnapshot(rec.Name, since)
	if !fresh {
		return false
	}
	_, listed := snapshotWorkspace(&snap, ws)
	return !listed
}

// parentGone reports whether the parent of a ledger entry is gone: a local
// workspace that doesn't exist, or a remote one its environment no longer
// lists, or whose environment record is gone. A read error is no verdict.
func (c *Controller) parentGone(e *envscope.Entry) (bool, error) {
	if e.Parent == nil {
		return false, nil
	}
	if e.Parent.Environment == envscope.Local {
		exists, err := c.local.Exists(e.Parent.Workspace)
		if err != nil {
			return false, err
		}
		return !exists, nil
	}
	rec, err := c.store.ByID(e.Parent.Environment)
	if errors.Is(err, ErrUnknown) || (err == nil && rec.State != StateEnrolled) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return c.absentFromSnapshot(&rec, e.Parent.Workspace, e.CreatedAt), nil
}

// freshSnapshot is the snapshot of environment name when it arrived within snapshotFresh and not before since (a snapshot from before an entry was written can't show the child is gone).
func (c *Controller) freshSnapshot(name string, since time.Time) (envproto.Snapshot, bool) {
	file, snap, err := c.store.Snapshot(name)
	if err != nil {
		return envproto.Snapshot{}, false
	}
	received, err := time.Parse(time.RFC3339, file.ReceivedAt)
	if err != nil || c.now().Sub(received) > snapshotFresh || received.Before(since.Truncate(time.Second)) {
		return envproto.Snapshot{}, false
	}
	return snap, true
}

// cleanupContext is a context for cleanup that must finish although ctx is done: it keeps ctx's values, drops its cancellation and ends after cleanupTimeout.
func cleanupContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
}

// dropEntry removes a ledger entry, logging a failure. When retain is set,
// the child's done steps are kept under its parent first (ADR 0092 D2).
func (c *Controller) dropEntry(ctx context.Context, e *envscope.Entry, retain bool) {
	ctx, cancel := cleanupContext(ctx)
	defer cancel()
	if retain {
		if rec, err := c.store.ByID(e.Environment); err == nil {
			c.seeEntry(ctx, &rec, e.Workspace)
		}
	}
	if err := envscope.RetainedOf(c.ledger).Drop(ctx, e.Environment, e.Workspace, e.Parent, retain, c.now()); err != nil {
		c.log.WarnContext(ctx, "retained steps not dropped", "workspace", e.Workspace, "error", err)
	}
	if err := c.ledger.Remove(ctx, e.Environment, e.Workspace); err != nil {
		c.log.WarnContext(ctx, "scope ledger entry not dropped", "workspace", e.Workspace, "error", err)
	}
}

// seeEntry records the done steps of workspace ws on rec as rec's snapshot
// lists them, so that its removal can keep them (ADR 0092 D2). A failure is logged.
func (c *Controller) seeEntry(ctx context.Context, rec *Record, ws string) {
	for _, l := range c.listedWorkspaces(rec) {
		if l.Workspace != ws {
			continue
		}
		if err := envscope.RetainedOf(c.ledger).See(ctx, rec.ID, ws, l.Base.Done, c.now()); err != nil {
			c.log.WarnContext(ctx, "retained steps not recorded", "workspace", ws, "error", err)
		}
		return
	}
}

// sweepEvery sweeps the scope ledger every interval until ctx ends.
func (c *Controller) sweepEvery(ctx context.Context, interval time.Duration) {
	ticks, stop := c.newSweepTicker(interval)
	defer stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticks:
			c.retryMail(ctx)
			c.sweepLedger(ctx)
		}
	}
}

// scopeError is a scope operation's refusal: its error code, message and details.
type scopeError struct {
	code    string
	message string
	details map[string]any
}

// Error is the refusal's message.
func (e *scopeError) Error() string {
	return e.message
}

// scopeFailure is the error reply for err.
func scopeFailure(err error) envproto.Reply {
	return envproto.Reply{Error: scopeReplyError(err)}
}

// scopeReplyError is err as the error part of a reply, with its ws code.
func scopeReplyError(err error) *envproto.ReplyError {
	if fault, ok := errors.AsType[*scopeError](err); ok {
		return &envproto.ReplyError{Code: fault.code, Message: fault.message, Details: fault.details}
	}
	if args, ok := errors.AsType[*envproto.ArgsError](err); ok {
		return &envproto.ReplyError{Code: args.Code, Message: args.Message}
	}
	// A refusal of the local mail service carries its own code.
	if refusal, ok := errors.AsType[*envproto.ReplyError](err); ok {
		return refusal
	}
	if out, ok := errors.AsType[*envscope.OutOfScopeError](err); ok {
		return &envproto.ReplyError{Code: "environment_out_of_scope", Message: out.Error(), Details: map[string]any{
			"environment": out.Environment,
			"allowed":     out.Allowed,
		}}
	}
	if errors.Is(err, ErrWorkspaceNotFound) {
		return &envproto.ReplyError{Code: "workspace_not_found", Message: err.Error()}
	}
	if outdated, ok := errors.AsType[*OutdatedError](err); ok {
		return &envproto.ReplyError{Code: "environment_outdated", Message: err.Error(), Details: map[string]any{
			"environment":   outdated.Environment,
			"op":            outdated.Op,
			"ws_version":    outdated.WSVersion,
			"protocol":      outdated.Protocol,
			"need_protocol": outdated.Need,
		}}
	}
	if offline, ok := errors.AsType[*OfflineError](err); ok {
		return &envproto.ReplyError{Code: "environment_offline", Message: err.Error(), Details: offlineReplyDetails(offline)}
	}
	return &envproto.ReplyError{Code: "internal", Message: "the scope operation failed"}
}

// offlineReplyDetails is the details of an environment_offline reply.
func offlineReplyDetails(offline *OfflineError) map[string]any {
	var lastSeen any
	if offline.LastSeen != nil {
		lastSeen = offline.LastSeen.UTC().Format(time.RFC3339)
	}
	return map[string]any{
		"environment": offline.Environment,
		"reason":      offline.Reason,
		"last_seen":   lastSeen,
		"request_id":  offline.RequestID,
		"op":          offline.Op,
	}
}

// okReply is a successful reply carrying result.
func okReply(result any) envproto.Reply {
	raw, err := json.Marshal(result)
	if err != nil {
		return scopeFailure(err)
	}
	return envproto.Reply{OK: true, Result: raw}
}

// errorCode is the code of reply's error, or "".
func errorCode(reply envproto.Reply) string {
	if reply.Error == nil {
		return ""
	}
	return reply.Error.Code
}

// encodeReply is reply as the JSON an agent reads.
func encodeReply(reply envproto.Reply) []byte {
	body, err := json.Marshal(reply)
	if err != nil {
		return envproto.ErrorReply("internal", "reply not encoded")
	}
	return body
}

// scopeOpName is the scope operation name of an agent's scope.* request op.
func scopeOpName(op string) string {
	return strings.TrimPrefix(op, "scope.")
}

// mailEnds is the sender and target a message names. The sender must be an
// agent workspace and must be caller, the workspace that made the request:
// an environment can't send as another workspace.
func mailEnds(raw json.RawMessage, caller *string) (to string, err error) {
	var m struct {
		From struct{ Kind, Workspace string }
		To   struct{ Kind, Workspace string }
	}
	if err = json.Unmarshal(raw, &m); err != nil {
		return "", &scopeError{code: codeUsage, message: "the message isn't a mail message"}
	}
	if caller == nil || m.From.Kind != "agent" || m.From.Workspace != *caller {
		return "", &scopeError{code: codeUsage, message: "a message is sent by the workspace that makes the request"}
	}
	if m.To.Kind != "agent" || m.To.Workspace == "" {
		return "", &scopeError{code: codeUsage, message: "a message to another environment names a workspace"}
	}
	if !mail.ValidID(m.From.Workspace) || !mail.ValidID(m.To.Workspace) {
		return "", &scopeError{code: codeUsage, message: "a workspace id in a message must be 1 to 80 letters, digits, or . _ : -"}
	}
	return m.To.Workspace, nil
}

// notInTree is the refusal of a message to a workspace outside the sender's tree.
func notInTree(to string) error {
	return &scopeError{code: "not_in_tree", message: "workspace " + to + " isn't an ancestor of the sender", details: map[string]any{"workspace": to}}
}

// scopeMail appends a message up from a workspace of environment caller to one
// of its ancestors on the controller. The ledger says who the tree's root on
// the environment was spawned by, and the target must be that parent or an
// ancestor of it: security check 1, across machines. The environment's own
// claim of the sender's ancestors only picks which of its trees the sender is in.
func (c *Controller) scopeMail(ctx context.Context, caller string, a *envproto.ScopeMailArgs) envproto.Reply {
	if caller == envscope.Local {
		return scopeFailure(&scopeError{code: codeUsage, message: "scope.mail is sent by an environment"})
	}
	if c.mail == nil {
		return scopeFailure(errors.New("mail isn't set up"))
	}
	to, err := mailEnds(a.Message, a.Workspace)
	if err != nil {
		return scopeFailure(err)
	}
	rec, err := c.store.ByID(caller)
	if err != nil {
		return scopeFailure(workspaceNotFound(*a.Workspace))
	}
	parent, err := c.treeParent(caller, *a.Workspace, a.Ancestors) //nolint:contextcheck // the scope ledger reads take no context (ADR 0082)
	if err != nil {
		return scopeFailure(err)
	}
	allowed, err := c.mail.Ancestors(parent)
	if err != nil {
		return scopeFailure(err)
	}
	if to != parent && !slices.Contains(allowed, to) {
		return scopeFailure(notInTree(to))
	}
	res, err := c.mail.Append(ctx, to, rec.Name, a.Message)
	if err != nil {
		return scopeFailure(err)
	}
	return okReply(res)
}

// treeParent is the controller workspace that spawned the tree workspace is
// in on environment env: the parent of the topmost of workspace and its
// claimed ancestors that the ledger has an entry for. A tree whose root has no
// ledger entry, or whose entry has no parent on the controller, has none.
func (c *Controller) treeParent(env, workspace string, ancestors []string) (string, error) {
	chain := append([]string{workspace}, ancestors...)
	for _, id := range slices.Backward(chain) {
		entry, found, err := c.ledger.Get(env, id)
		if err != nil {
			return "", err
		}
		if !found {
			continue
		}
		if entry.Parent == nil || entry.Parent.Environment != envscope.Local {
			break
		}
		return entry.Parent.Workspace, nil
	}
	return "", notInTree(workspace)
}

// maxMailRetries is how many queued messages one sweep pushes to environments.
const maxMailRetries = 5

// defaultMailPushTimeout is how long one queued message waits for its
// environment's reply before the sweep moves on; it stays queued.
const defaultMailPushTimeout = 5 * time.Second

// retryMail pushes the messages queued for children on environments. Each
// goes only if the ledger says the target is a child of its sender.
func (c *Controller) retryMail(ctx context.Context) {
	if c.mail == nil || c.ledger == nil {
		return
	}
	out, err := c.mail.Outbox(ctx, maxMailRetries)
	if err != nil {
		c.log.WarnContext(ctx, "queued mail not read", "error", err)
		return
	}
	for i := range out {
		if ctx.Err() != nil {
			return
		}
		if err := c.pushMail(ctx, &out[i]); err != nil {
			c.log.DebugContext(ctx, "queued mail stays queued", "id", out[i].ID, "environment", out[i].Environment, "error", err)
		}
	}
}

// pushMail appends m on its environment and marks it sent, waiting at most
// mailPushTimeout for the reply. If marking it sent fails, the next sweep
// pushes it again: the environment's mail.append keeps the message's id and
// answers a repeat as a duplicate, so the push is idempotent.
func (c *Controller) pushMail(ctx context.Context, m *MailOut) error {
	rec, err := c.store.Get(m.Environment)
	if err != nil || rec.State != StateEnrolled {
		return fmt.Errorf("no environment %s", m.Environment)
	}
	entry, found, err := c.ledger.Get(rec.ID, m.To) //nolint:contextcheck // the scope ledger reads take no context (ADR 0082)
	if err != nil || !found || entry.Parent == nil || entry.Parent.Environment != envscope.Local {
		return fmt.Errorf("%s isn't a child of a local workspace", m.To)
	}
	if entry.Parent.Workspace != m.Sender {
		return notInTree(m.To)
	}
	pushCtx, cancel := context.WithTimeout(ctx, c.mailPushTimeout)
	defer cancel()
	reply, err := c.forward(pushCtx, rec.Name, envproto.OpMailAppend, envproto.MailAppendArgs{Root: m.To, Message: m.Message}, "")
	if err != nil {
		return err
	}
	if !reply.OK {
		return fmt.Errorf("%s answered %s", rec.Name, errorCode(reply))
	}
	return c.mail.Sent(ctx, m.Root, m.ID, rec.Name)
}
