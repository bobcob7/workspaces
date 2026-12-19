package cache

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/bobcob7/workspaces/internal/git"
	"github.com/bobcob7/workspaces/internal/repo"
)

// BranchRefPrefix holds branches that workspaces publish to the cache
// (ADR 0097). Fetch leaves them alone: its refspecs cover only heads and
// tags.
const BranchRefPrefix = "refs/ws/branches/"

// ErrNotFastForward means a publish would rewrite a published branch's
// history. Publishing with force replaces it.
var ErrNotFastForward = errors.New("not a fast-forward")

// ErrNotOwner means a published branch belongs to another workspace.
// Publishing with force overwrites the branch and takes it over.
var ErrNotOwner = errors.New("not the branch's owner")

// ErrNameConflict means a published branch exists that git or the
// filesystem can't hold next to the requested name: one that differs only in
// case, in a directory or in the whole name, or one that is a path prefix of
// the requested name or has it as a prefix. Publish checks this on every
// platform, so a cache stays portable.
var ErrNameConflict = errors.New("a published branch name conflicts")

// ErrInvalidBranchName means a name can't be a published branch's.
var ErrInvalidBranchName = errors.New("invalid cache branch name")

// Branch is a branch published to a cached repo.
type Branch struct {
	ID     repo.ID
	Name   string
	Commit string
	// Owner is the id of the workspace that published the branch, or empty
	// for a branch pushed without ws.
	Owner string
}

// PublishedBranch is the result of Publish.
type PublishedBranch struct {
	Branch Branch
	// Created is false when the publish moved an existing branch.
	Created bool
}

// Publish pushes HEAD of srcDir, a workspace's checkout, to the cache as the
// published branch name and records owner as its owner. Unless force is set,
// the publish must fast-forward the branch. It holds the repo's exclusive
// lock, as writes to the cached repo must (ADR 0008).
func (c *Cache) Publish(ctx context.Context, id repo.ID, name, srcDir, owner string, force bool) (PublishedBranch, error) {
	c.startOp()
	if !c.exists(id) {
		return PublishedBranch{}, fmt.Errorf("%w: %s isn't cached", ErrRepoNotFound, id)
	}
	if err := c.checkBranchName(ctx, id, name); err != nil {
		return PublishedBranch{}, err
	}
	unlock, err := c.lock(ctx, id)
	if err != nil {
		return PublishedBranch{}, err
	}
	defer unlock()
	existed, err := c.checkNameConflict(ctx, id, name)
	if err != nil {
		return PublishedBranch{}, err
	}
	previous, err := c.branchOwner(ctx, id, name)
	if err != nil {
		return PublishedBranch{}, err
	}
	if existed && previous != "" && previous != owner && !force {
		return PublishedBranch{}, fmt.Errorf("%w: %s on %s belongs to %s; --force overwrites the published branch, discarding commits that aren't ancestors of yours, and takes ownership of it", ErrNotOwner, name, id, previous)
	}
	// The owner goes down before the push, so a published branch never
	// lacks one; a failed push puts the old record back.
	if _, err = c.git.Run(ctx, c.Path(id), "config", "ws-branch."+name+".owner", owner); err != nil {
		return PublishedBranch{}, fmt.Errorf("recording the owner of %s on %s: %w", name, id, err)
	}
	if err = c.pushBranch(ctx, id, srcDir, name, force); err != nil {
		return PublishedBranch{}, errors.Join(err, c.restoreOwner(context.WithoutCancel(ctx), id, name, previous))
	}
	commit, ok, err := c.exactPublishedCommit(ctx, id, name)
	if errors.Is(err, errCaseMismatch) {
		return PublishedBranch{}, c.undoMisnamedPublish(context.WithoutCancel(ctx), id, name, previous, existed)
	}
	if err != nil {
		return PublishedBranch{}, err
	}
	if !ok {
		return PublishedBranch{}, fmt.Errorf("%w: %s: branch %s wasn't published", ErrRefNotFound, id, name)
	}
	return PublishedBranch{Branch: Branch{ID: id, Name: name, Commit: commit, Owner: owner}, Created: !existed}, nil
}

// checkBranchName rejects a name that would make an unusable spec
// (repo.ValidateCacheBranchName), and one git refuses in a branch name.
func (c *Cache) checkBranchName(ctx context.Context, id repo.ID, name string) error {
	if err := repo.ValidateCacheBranchName(name); err != nil {
		return fmt.Errorf("%w %q: %w", ErrInvalidBranchName, name, err)
	}
	_, err := c.git.Run(ctx, c.Path(id), "check-ref-format", "--branch", name)
	if err == nil {
		return nil
	}
	if cmdErr, ok := errors.AsType[*git.CommandError](err); ok && cmdErr.ExitCode == 128 && strings.Contains(cmdErr.Stderr, "not a valid branch name") {
		// git doesn't say why, so the reason comes from the rules it applies.
		return fmt.Errorf("%w %q: %s", ErrInvalidBranchName, name, refNameFault(name))
	}
	return fmt.Errorf("checking cache branch name %q: %w", name, err)
}

// pushBranch pushes srcDir's HEAD to the cache's published branch name. A
// push git rejects, as a non-fast-forward or because the cache has commits
// srcDir lacks ("fetch first"), wraps ErrNotFastForward.
func (c *Cache) pushBranch(ctx context.Context, id repo.ID, srcDir, name string, force bool) error {
	args := []string{"push", "-q"}
	if force {
		args = append(args, "--force")
	}
	args = append(args, "cache", "HEAD:"+BranchRefPrefix+name)
	_, err := c.git.Run(ctx, srcDir, args...)
	if err == nil {
		return nil
	}
	if cmdErr, ok := errors.AsType[*git.CommandError](err); ok && (strings.Contains(cmdErr.Stderr, "(non-fast-forward)") || strings.Contains(cmdErr.Stderr, "(fetch first)")) {
		return fmt.Errorf("%w: %s on %s has commits this branch lacks; run `git fetch cache %s%s` in your checkout, then rebase or merge, or publish with --force", ErrNotFastForward, name, id, BranchRefPrefix, name)
	}
	return fmt.Errorf("publishing %s to %s: %w", name, id, err)
}

// resolvePublished resolves a published branch. It is the only way to reach
// refs/ws/branches, so a bare name never resolves to one (ADR 0097).
func (c *Cache) resolvePublished(ctx context.Context, id repo.ID, name string) (Ref, error) {
	if err := c.checkBranchName(ctx, id, name); err != nil {
		return Ref{}, err
	}
	commit, ok, err := c.resolvedCommit(ctx, id, name)
	if err != nil {
		return Ref{}, err
	}
	if !ok {
		return Ref{}, fmt.Errorf("%w: %s has no published branch %q", ErrRefNotFound, id, name)
	}
	return Ref{Name: name, Kind: RefCacheBranch, Commit: commit}, nil
}

// resolvedCommit is publishedCommit for resolving: a differently cased name
// is no branch.
func (c *Cache) resolvedCommit(ctx context.Context, id repo.ID, name string) (string, bool, error) {
	commit, ok, err := c.exactPublishedCommit(ctx, id, name)
	if errors.Is(err, errCaseMismatch) {
		return "", false, nil
	}
	return commit, ok, err
}

// errCaseMismatch means rev-parse found refs/ws/branches/<name> but no ref
// has exactly that name.
var errCaseMismatch = errors.New("published branch name differs in case")

// exactPublishedCommit resolves refs/ws/branches/<name> and confirms a ref
// has exactly that name, since rev-parse reads a loose ref case-insensitively
// on macOS and Windows.
func (c *Cache) exactPublishedCommit(ctx context.Context, id repo.ID, name string) (string, bool, error) {
	commit, ok, err := c.revParse(ctx, id, BranchRefPrefix+name)
	if err != nil || !ok {
		return "", false, err
	}
	out, err := c.git.Run(ctx, c.Path(id), "for-each-ref", "--format=%(refname)", BranchRefPrefix+name)
	if err != nil {
		return "", false, fmt.Errorf("listing %s's published branch %s: %w", id, name, err)
	}
	for line := range strings.Lines(string(out)) {
		if strings.TrimSuffix(line, "\n") == BranchRefPrefix+name {
			return commit, true, nil
		}
	}
	return "", false, errCaseMismatch
}

// Branches lists a cached repo's published branches with their owners. It
// reads the cache as it is, without taking the repo's lock.
func (c *Cache) Branches(ctx context.Context, id repo.ID) ([]Branch, error) {
	c.startOp()
	if !c.exists(id) {
		return nil, fmt.Errorf("%w: %s isn't cached", ErrRepoNotFound, id)
	}
	return c.listBranches(ctx, id)
}

// listBranches lists a cached repo's published branches with their owners.
func (c *Cache) listBranches(ctx context.Context, id repo.ID) ([]Branch, error) {
	out, err := c.git.Run(ctx, c.Path(id), "for-each-ref", "--format=%(refname)%00%(objectname)", BranchRefPrefix)
	if err != nil {
		return nil, fmt.Errorf("listing %s's published branches: %w", id, err)
	}
	var branches []Branch
	for line := range strings.Lines(string(out)) {
		refname, commit, ok := strings.Cut(strings.TrimSuffix(line, "\n"), "\x00")
		name, isBranch := strings.CutPrefix(refname, BranchRefPrefix)
		if !ok || !isBranch {
			continue
		}
		owner, ownerErr := c.branchOwner(ctx, id, name)
		if ownerErr != nil {
			return nil, ownerErr
		}
		branches = append(branches, Branch{ID: id, Name: name, Commit: commit, Owner: owner})
	}
	return branches, nil
}

// branchOwner reads the owner recorded for a published branch. A branch
// pushed without ws has none, which is not an error.
func (c *Cache) branchOwner(ctx context.Context, id repo.ID, name string) (string, error) {
	out, err := c.git.Run(ctx, c.Path(id), "config", "--get", "ws-branch."+name+".owner")
	if err == nil {
		return strings.TrimSpace(string(out)), nil
	}
	if cmdErr, ok := errors.AsType[*git.CommandError](err); ok && cmdErr.ExitCode == 1 {
		return "", nil
	}
	return "", fmt.Errorf("reading the owner of %s on %s: %w", name, id, err)
}

// PrunedBranch is a published branch that PruneBranches deleted, or would
// delete.
type PrunedBranch struct {
	ID     repo.ID
	Name   string
	Commit string
}

// PruneBranches deletes published branches in every cached repo unless keep
// reports that a workspace still needs one. keep runs while the repo's
// exclusive lock is held, as Prune's does, so no workspace can start from a
// branch between keep's answer and its deletion. An error from keep stops
// pruning. With dryRun, PruneBranches only reports what it would delete.
func (c *Cache) PruneBranches(ctx context.Context, keep func(Branch) (bool, error), dryRun bool) ([]PrunedBranch, error) {
	c.startOp()
	ids, err := c.IDs()
	if err != nil {
		return nil, err
	}
	var pruned []PrunedBranch
	for _, id := range ids {
		branches, err := c.pruneBranchesRepo(ctx, id, keep, dryRun)
		if err != nil {
			return pruned, err
		}
		pruned = append(pruned, branches...)
	}
	return pruned, nil
}

// pruneBranchesRepo prunes one cached repo's published branches under its
// exclusive lock.
func (c *Cache) pruneBranchesRepo(ctx context.Context, id repo.ID, keep func(Branch) (bool, error), dryRun bool) ([]PrunedBranch, error) {
	unlock, err := c.lock(ctx, id)
	if err != nil {
		return nil, err
	}
	defer unlock()
	branches, err := c.listBranches(ctx, id)
	if err != nil {
		return nil, err
	}
	var pruned []PrunedBranch
	for _, b := range branches {
		kept, err := keep(b)
		if err != nil {
			return pruned, err
		}
		if kept {
			continue
		}
		if dryRun {
			pruned = append(pruned, PrunedBranch{ID: id, Name: b.Name, Commit: b.Commit})
			continue
		}
		deleted, err := c.deleteBranch(ctx, id, b.Name)
		if deleted {
			pruned = append(pruned, PrunedBranch{ID: id, Name: b.Name, Commit: b.Commit})
		}
		if err != nil {
			return pruned, err
		}
	}
	return pruned, nil
}

// deleteBranch removes a published branch and its owner record. It reports
// whether the ref is gone, even when removing the owner record then failed.
func (c *Cache) deleteBranch(ctx context.Context, id repo.ID, name string) (bool, error) {
	if _, err := c.git.Run(ctx, c.Path(id), "update-ref", "-d", BranchRefPrefix+name); err != nil {
		return false, fmt.Errorf("pruning %s branch %s: %w", id, name, err)
	}
	return true, c.removeOwner(ctx, id, name)
}

// removeOwner deletes a published branch's owner record. A branch pushed
// without ws has none, which is not an error.
func (c *Cache) removeOwner(ctx context.Context, id repo.ID, name string) error {
	_, err := c.git.Run(ctx, c.Path(id), "config", "--remove-section", "ws-branch."+name)
	if err == nil {
		return nil
	}
	if cmdErr, ok := errors.AsType[*git.CommandError](err); ok && cmdErr.ExitCode == 128 && strings.Contains(cmdErr.Stderr, "no such section") {
		return nil
	}
	return fmt.Errorf("removing the owner of %s on %s: %w", name, id, err)
}

// restoreOwner puts a published branch's owner record back as it was before
// a failed publish: previous, or none when previous is empty.
func (c *Cache) restoreOwner(ctx context.Context, id repo.ID, name, previous string) error {
	if previous == "" {
		return c.removeOwner(ctx, id, name)
	}
	if _, err := c.git.Run(ctx, c.Path(id), "config", "ws-branch."+name+".owner", previous); err != nil {
		return fmt.Errorf("restoring the owner of %s on %s: %w", name, id, err)
	}
	return nil
}

// refNameFault says briefly why git refuses name in a branch name, when it
// breaks one of the rules of git check-ref-format.
func refNameFault(name string) string {
	for _, bad := range []string{" ", "~", "^", ":", "?", "*", "[", "\\", "..", "@{", "//"} {
		if strings.Contains(name, bad) {
			return fmt.Sprintf("contains %q", bad)
		}
	}
	switch {
	case strings.ContainsFunc(name, func(r rune) bool { return r < ' ' || r == 0x7f }):
		return "contains a control character"
	case strings.HasSuffix(name, "/"):
		return `ends with "/"`
	case strings.HasSuffix(name, "."):
		return `ends with "."`
	}
	for part := range strings.SplitSeq(name, "/") {
		switch {
		case strings.HasPrefix(part, "."):
			return `has a path component starting with "."`
		case strings.HasSuffix(part, ".lock"):
			return `has a path component ending in ".lock"`
		}
	}
	return "git rejects it as a branch name"
}

// branchNames lists the names of the cache's published branches.
func (c *Cache) branchNames(ctx context.Context, id repo.ID) ([]string, error) {
	out, err := c.git.Run(ctx, c.Path(id), "for-each-ref", "--format=%(refname)", BranchRefPrefix)
	if err != nil {
		return nil, fmt.Errorf("listing %s's published branches: %w", id, err)
	}
	var names []string
	for line := range strings.Lines(string(out)) {
		if name, ok := strings.CutPrefix(strings.TrimSuffix(line, "\n"), BranchRefPrefix); ok {
			names = append(names, name)
		}
	}
	return names, nil
}

// checkNameConflict refuses, before anything is written, a name that git or
// a case-insensitive filesystem can't hold next to a published branch (see
// ErrNameConflict). It reports whether name itself is already published.
func (c *Cache) checkNameConflict(ctx context.Context, id repo.ID, name string) (bool, error) {
	existing, err := c.branchNames(ctx, id)
	if err != nil {
		return false, err
	}
	var exists bool
	for _, other := range existing {
		if other == name {
			exists = true
			continue
		}
		if why := nameConflict(name, other); why != "" {
			return false, fmt.Errorf("%w: branch %s on %s %s %s; publish under another name", ErrNameConflict, other, id, why, name)
		}
	}
	return exists, nil
}

// nameConflict says how the existing published name other conflicts with
// name, as a phrase with other as its subject, or "" when they don't.
func nameConflict(name, other string) string {
	if name == other {
		return ""
	}
	if strings.EqualFold(name, other) {
		return "differs only in case from"
	}
	want, have := strings.Split(name, "/"), strings.Split(other, "/")
	for i := range min(len(want), len(have)) {
		switch {
		case want[i] == have[i]:
		case strings.EqualFold(want[i], have[i]):
			return "has a directory that differs only in case from"
		default:
			return ""
		}
	}
	switch {
	case len(have) < len(want):
		return "is a path prefix of"
	case len(have) > len(want):
		return "has as a path prefix"
	}
	return ""
}

// undoMisnamedPublish handles a push that left a ref other than
// refs/ws/branches/<name>, as on a case-insensitive filesystem that reused a
// directory of another case. It deletes the ref this publish created, puts
// the owner back, and reports ErrNameConflict.
func (c *Cache) undoMisnamedPublish(ctx context.Context, id repo.ID, name, previous string, existed bool) error {
	names, err := c.branchNames(ctx, id)
	if err != nil {
		return err
	}
	for _, actual := range names {
		if actual == name || !strings.EqualFold(actual, name) {
			continue
		}
		if !existed {
			if _, err := c.git.Run(ctx, c.Path(id), "update-ref", "-d", BranchRefPrefix+actual); err != nil {
				return errors.Join(fmt.Errorf("%w: branch %s on %s was created in place of %s: %w", ErrNameConflict, actual, id, name, err), c.restoreOwner(ctx, id, name, previous))
			}
		}
		return errors.Join(fmt.Errorf("%w: branch %s on %s differs only in case from %s; publish under another name", ErrNameConflict, actual, id, name), c.restoreOwner(ctx, id, name, previous))
	}
	return errors.Join(fmt.Errorf("%w: %s on %s", ErrNameConflict, name, id), c.restoreOwner(ctx, id, name, previous))
}
