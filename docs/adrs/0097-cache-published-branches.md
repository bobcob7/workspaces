# 0097. Cache-published branches: an explicit `cache:` spec, a separate tracking namespace, and lifetime tied to the publishing workspace

- Status: Proposed
- Date: 2026-12-18

## Context

### Problem

How does an agent in one workspace hand a branch of its work to another
workspace, through the local cache, without pushing to `origin` and without
the new branch being confused with an upstream branch of the same name?

### What a solution needs

1. A published branch never shadows an upstream branch. A spec that names an
   upstream branch keeps meaning the upstream branch.
2. A workspace started from a published branch gets a normal local branch
   that `git pull` can update when the branch is published again.
3. Pruning the cache deletes a published branch only when nothing still
   depends on it, and it stops rather than guess when a record can't be read.
4. An agent can publish only its own checkout, and only as itself, so one
   agent can't overwrite another's branch by accident.

### Relevant facts

- The cache's refspecs are `+refs/heads/*` and `+refs/tags/*`, so
  `fetch --prune` never touches `refs/ws/*`. Commit refs already live under
  `refs/ws/commits/*` ([0007](0007-repo-spec-syntax-and-resolution.md)).
- Git refuses a ref whose name is a directory of another ref. Measured
  2026-12-18 with git 2.47.3: after `update-ref refs/remotes/cache/feat`,
  `update-ref refs/remotes/cache/feat/x` fails with exit 128 and "cannot
  create 'refs/remotes/cache/feat/x': 'refs/remotes/cache/feat' exists". So
  an upstream branch `feat` and a published `feat/x` can't both be tracked
  under `refs/remotes/cache/`.
- A workspace's `origin` is the upstream repo, and `ws` never pushes a
  workspace's branch there for this purpose.
- `Store.UsesCommit` already decides whether a commit ref is kept, under
  the repo's exclusive cache lock, and stops on an unreadable record.

## Decision

We will publish a branch to `refs/ws/branches/<name>` in the cached bare
repo, and name it only with the spec `<repo>@cache:<name>`.

1. **Spec.** The `cache:` prefix is the only spelling that resolves a
   published branch. `repo@name` never looks in `refs/ws/branches/`, so an
   upstream branch is never shadowed. The part after `cache:` follows the
   ordinary ref rules: non-empty, no leading `-`, no `@{`, and no further `:`.
   The name is also checked with `git check-ref-format` when it is resolved,
   so a name such as `x~3`, `x^` or `x..y` is rejected and never evaluated
   as a revision.

   Names that could never make a usable spec are rejected when publishing,
   with the same rules the spec parser applies (one helper,
   `repo.ValidateCacheBranchName`, serves both): `HEAD`, `@`, any name
   starting with `refs/`, and names the parser refuses (empty, leading `-`,
   `@{`, `:`). `git check-ref-format --branch <name>` must also pass. So
   `ws machine publish` never prints a spec that can't be used. A name is
   matched exactly: after `rev-parse`, `git for-each-ref` must list
   `refs/ws/branches/<name>` itself, because loose refs are
   case-insensitive on macOS. `cache:Feat-X` is then "no such branch" when
   only `feat-x` exists, and publishing `Feat-X` over it is a conflict, never
   an overwrite.

   Publishing also refuses, with `ErrNameConflict`, any name that conflicts
   with a branch already published to the repo. The check lists every ref
   under `refs/ws/branches/` before anything is written, so it needs no
   case-insensitive filesystem to fail, and it runs on all platforms so a
   cache stays portable. A name conflicts when it (a) equals an existing
   name ignoring case but not exactly (`Feat-X` and `feat-x`), (b) shares a
   leading directory with an existing name that differs only in case
   (`feat/z` and `FEAT/y`), or (c) is a path prefix of an existing name or
   has one as a prefix (`main` and `main/sub`, both ways), which git can't
   hold as refs. The same name again is a normal re-publish. The error names
   the existing branch, says why, and tells the agent to publish under
   another name. The docs say that no command removes a published branch,
   and that `ws cache prune` deletes one once nothing needs it.
   After a successful push, a ref that isn't exactly
   `refs/ws/branches/<name>` (a filesystem that reused a directory of
   another case) is deleted, the owner is restored, and the publish fails
   with the same error.
2. **Publish.** `ws machine publish [--repo <REPO>] [--force] <NAME>` pushes
   HEAD of the caller's checkout to `refs/ws/branches/<NAME>`. The publish
   is fast-forward only unless `--force` is given. It runs under the repo's
   exclusive cache lock. A push git rejects, whether as a non-fast-forward
   or because the cache holds commits the checkout lacks ("fetch first"),
   fails the publish.
3. **Owner.** The publishing workspace's id is stored in the cached repo's
   git config as `ws-branch.<name>.owner`. The owner is written before the
   push, and a failed push restores the previous owner (or removes the
   record if there was none). A failed publish leaves nothing behind
   because the name checks and the owner check come before the owner is
   written, and a push that fails after that, including a non-fast-forward
   that git rejects, is rolled back: the owner is restored, and a ref the
   push created under a misnamed spelling is deleted. So a published branch never lacks an owner. A branch that has a different
   owner can't be published to without `--force`, which transfers ownership
   to the publisher; a branch with no recorded owner, or the same owner,
   publishes as usual. Ownership is checked only when the ref exists: an
   owner record with no ref never blocks a publish. So a branch whose owner
   workspace has gone can be taken over only while its ref still exists, and
   then only with `--force`; once `ws cache prune` has deleted the ref, any
   workspace can publish the name.
4. **Tracking.** A workspace started from `cache:<name>` checks out a local
   branch `<name>`, fetched from the cache's copy into
   `refs/remotes/cache-published/<name>`, not `refs/remotes/cache/<name>`
   (see the facts above). It sets `branch.<name>.remote=cache` and
   `branch.<name>.merge=refs/ws/branches/<name>`, and adds the refspec
   `+refs/ws/branches/<name>:refs/remotes/cache-published/<name>` to
   `remote.cache.fetch`, so `git pull` follows later publishes.
   `remote.pushDefault` stays `origin`.

   The namespace only solves the collision between remote-tracking refs. The
   local branch has the same limit: git can't hold `main` and `main/sub` as
   local branches, and a fresh `--no-checkout` clone still has a local branch
   for the cache's default branch. So the workspace first detaches HEAD at
   the published commit, deletes any local branch whose name is a path
   prefix of `<name>` or has `<name>` as one (in a fresh clone only the
   default branch, which nothing uses), and then runs `git switch -C <name>`.
   A published branch with the default branch's own name resets that branch.
   Otherwise the default branch stays as a local branch next to the published
   one, unless the names conflict as above. That is harmless, and the same as
   for a workspace started from an ordinary branch (checked 2026-12-19 with
   a fresh `--no-checkout` clone: `main` and `feat/x` both listed).
5. **Lifetime.** `ws cache prune` deletes a published branch unless (a) its
   owner workspace still exists, (b) a workspace record was created from it
   (`RefKind == cache-branch`, same repo and ref), or (c) a workspace creation
   is in progress. The check runs under the repo's exclusive lock, and an
   unreadable workspace record stops pruning, as for commit refs.
6. **Scope.** Publishing is a `ws machine` command, so it acts for the
   caller's own workspace only.

### Why this option

- **Explicit spec (1).** An implicit lookup of a bare `repo@name` in
  published branches would change what existing specs mean, and a
  workspace could start from another agent's branch by accident. The
  `cache:` prefix costs one more word and cannot change an existing meaning.
- **Separate tracking namespace (4).** It is the only one of the candidate
  namespaces that holds both an upstream `feat` and a published `feat/x`.
- **Owner-scoped lifetime (5).** It mirrors commit refs, so the cache has
  one rule for each kind of ref, and a branch lives as long as the work
  that depends on it.
- **Machine scope (6).** Agents already publish through `ws machine`, and
  a person runs `ws` commands only for their own checkouts.

## Alternatives

### Resolve `repo@name` to a published branch when no upstream branch matches

What it is: fall back to `refs/ws/branches/<name>` when the upstream has no
such branch.

**Pros**

- Shorter specs.

**Cons**

- An upstream branch created later silently changes what the spec means.
- A typo can start a workspace from someone's published work.

### Track the published branch under `refs/remotes/cache/<name>`

What it is: use the same tracking ref as the cache's other fetched branches.

**Pros**

- No new namespace, and `git branch -r` shows it beside the upstream refs.

**Cons**

- Git refuses it for `feat` and `feat/x` at once (see the facts above).

### Push the branch to `origin`

What it is: publish with `git push origin`.

**Pros**

- Visible to every machine.

**Cons**

- Writes upstream, which an agent's local work shouldn't do. Remote
  environments are the case that needs it, and that is left to #185.

## Consequences

- An agent can hand work to another workspace on the same machine without
  an upstream push. The spec `repo@cache:<name>` is new and only that
  spelling reads a published branch.
- `ws cache prune` now also deletes published branches. Its output and JSON
  gain a `branches` list.
- A publish by a workspace that doesn't own the branch fails with
  `git_failed` unless `--force` is given, which overwrites the branch and
  takes it over. An invalid branch name is a usage error when publishing and
  `spec_invalid` when a workspace starts from `cache:<name>`.
- Remote environments are not covered. Publishing from one environment to
  another is tracked in #185.
- The code follows this decision in `internal/cache/branches.go`,
  `internal/cache/ref.go`, `internal/repo/spec.go`,
  `internal/workspace/clone.go`, `internal/workspace/commits.go`, and
  `internal/cli/machine_publish.go`, with tests beside each.

## References

Issue bobcob7/workspaces#184. Related: [0007](0007-repo-spec-syntax-and-resolution.md),
[0008](0008-repository-cache.md) (writes to the cached repo take its exclusive lock).
