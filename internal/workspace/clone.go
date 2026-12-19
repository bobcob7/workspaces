package workspace

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/bobcob7/workspaces/internal/cache"
	"github.com/bobcob7/workspaces/internal/git"
	"github.com/bobcob7/workspaces/internal/repo"
)

// cacheRemote is the name of the remote a workspace's repo has for the cache.
const cacheRemote = "cache"

// publishedRemotePrefix is where a workspace's repo keeps the copies of
// branches published to the cache (ADR 0097).
const publishedRemotePrefix = "refs/remotes/cache-published/"

// cloneRepo sets up one workspace repo at dir from the cache (ADR 0009):
// a hard-linked clone with the cache as remote "cache", upstream as
// "origin" and the push default, origin/* filled from the cache without
// network, and the ref checked out: a branch tracking origin/<branch>, or
// a detached tag or commit.
func (s *Store) cloneRepo(ctx context.Context, dir string, id repo.ID, r *Repo) error {
	if err := s.copyFromCache(ctx, dir, id, r); err != nil {
		return err
	}
	if _, err := s.git.Run(ctx, dir, "config", "remote.pushDefault", "origin"); err != nil {
		return err
	}
	switch r.RefKind {
	case string(cache.RefBranch):
		_, err := s.git.Run(ctx, dir, "switch", "-q", "-C", r.Ref, "--track", "origin/"+r.Ref)
		return err
	case string(cache.RefCacheBranch):
		return s.trackPublished(ctx, dir, r.Ref)
	}
	_, err := s.git.Run(ctx, dir, "switch", "-q", "--detach", r.Commit)
	return err
}

// trackPublished checks out a branch published to the cache, tracking the
// cache's copy, so a later git pull follows further publishes (ADR 0097).
// The copy lives under refs/remotes/cache-published/, not refs/remotes/cache/,
// where a cached branch named as a prefix of name (feat, for feat/x) would
// collide with it.
func (s *Store) trackPublished(ctx context.Context, dir, name string) error {
	published := publishedRemotePrefix + name
	// A fresh clone still has a local branch for the cache's default branch,
	// and git can't hold main and main/sub as local branches at once. HEAD
	// leaves that branch first, so it can be deleted.
	if _, err := s.git.Run(ctx, dir, "switch", "-q", "--detach", published); err != nil {
		return err
	}
	if err := s.deleteConflictingBranches(ctx, dir, name); err != nil {
		return err
	}
	if _, err := s.git.Run(ctx, dir, "switch", "-q", "-C", name, "--no-track", published); err != nil {
		return err
	}
	if _, err := s.git.Run(ctx, dir, "config", "branch."+name+".remote", cacheRemote); err != nil {
		return err
	}
	_, err := s.git.Run(ctx, dir, "config", "branch."+name+".merge", cache.BranchRefPrefix+name)
	return err
}

// deleteConflictingBranches deletes the local branches that can't exist
// beside name, those whose name is a path prefix of name or has name as one.
// In a fresh clone that is the default branch, which nothing uses yet. A
// branch called name itself stays, as no path prefix of it: switch -C resets it.
func (s *Store) deleteConflictingBranches(ctx context.Context, dir, name string) error {
	out, err := s.git.Run(ctx, dir, "for-each-ref", "--format=%(refname:lstrip=2)", "refs/heads/")
	if err != nil {
		return err
	}
	for branch := range strings.Lines(string(out)) {
		branch = strings.TrimSuffix(branch, "\n")
		if !strings.HasPrefix(name, branch+"/") && !strings.HasPrefix(branch, name+"/") {
			continue
		}
		if _, err := s.git.Run(ctx, dir, "branch", "-q", "-D", branch); err != nil {
			return err
		}
	}
	return nil
}

// copyFromCache does the steps that read the cached repo, under its shared
// lock so no fetch changes it meanwhile (ADR 0008).
func (s *Store) copyFromCache(ctx context.Context, dir string, id repo.ID, r *Repo) error {
	unlock, err := s.cache.SharedLock(ctx, id)
	if err != nil {
		return err
	}
	defer unlock()
	if _, err := s.git.Run(ctx, filepath.Dir(dir), "clone", "-q", "-o", "cache", "--no-checkout", "--", s.cache.Path(id), dir); err != nil {
		return err
	}
	if _, err := s.git.Run(ctx, dir, "remote", "add", "origin", r.Upstream); err != nil {
		return err
	}
	if _, err := s.git.Run(ctx, dir, "fetch", "-q", "--no-tags", "cache", "+refs/heads/*:refs/remotes/origin/*", "+refs/tags/*:refs/tags/*"); err != nil {
		return err
	}
	switch r.RefKind {
	case string(cache.RefCommit):
		return s.fetchCommit(ctx, dir, r.Commit)
	case string(cache.RefCacheBranch):
		return s.fetchPublished(ctx, dir, r.Ref)
	}
	return nil
}

// fetchPublished brings in a branch published to the cache, and adds its
// refspec to the cache remote so that later fetches and pulls follow it.
func (s *Store) fetchPublished(ctx context.Context, dir, name string) error {
	spec := "+" + cache.BranchRefPrefix + name + ":" + publishedRemotePrefix + name
	if _, err := s.git.Run(ctx, dir, "config", "--add", "remote."+cacheRemote+".fetch", spec); err != nil {
		return err
	}
	_, err := s.git.Run(ctx, dir, "fetch", "-q", "--no-tags", cacheRemote, spec)
	return err
}

// fetchCommit brings in a commit that only the cache's
// refs/ws/commits/<hash> holds, such as a pull request's (ADR 0009). A
// commit already reachable needs nothing.
func (s *Store) fetchCommit(ctx context.Context, dir, commit string) error {
	_, err := s.git.Run(ctx, dir, "cat-file", "-e", commit+"^{commit}")
	if err == nil {
		return nil
	}
	if _, ok := errors.AsType[*git.CommandError](err); !ok {
		return err
	}
	if _, err := s.git.Run(ctx, dir, "fetch", "-q", "--no-tags", "cache", "refs/ws/commits/"+commit); err != nil {
		return fmt.Errorf("fetching commit %s from the cache: %w", commit, err)
	}
	return nil
}
