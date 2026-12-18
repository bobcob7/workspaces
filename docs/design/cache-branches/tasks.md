# Cache-published branches: tasks

Implements bobcob7/workspaces#184 (ADR 0097, written in T3). Follow-up for
remote environments is #185 and is out of scope.

## Design (settled; do not reopen)

- Published branches live at `refs/ws/branches/<name>` in the cached bare repo.
  The cache's refspecs are `+refs/heads/*` and `+refs/tags/*`, so
  `fetch --prune` leaves this namespace alone (like `refs/ws/commits/*`).
- Spec: `<repo>@cache:<name>`. Only that spelling resolves a published branch. A bare
  `repo@name` never looks there, so an upstream branch is never shadowed.
  `repo.ParseSpec` currently rejects ":" in a ref (`validateRef`); it must accept exactly a
  leading `cache:` prefix, and validate the rest by the same rules (non-empty, no leading `-`,
  no `@{`, no further `:`).
- Owner: the id of the publishing workspace, stored in the cached repo's git config as
  `ws-branch.<name>.owner`.
- Publish is fast-forward-only unless forced. Publishing runs under the repo's exclusive cache lock.
- A workspace started from `cache:<name>` checks out local branch `<name>` that tracks the
  cache's copy. It must NOT use `refs/remotes/cache/<name>`: an upstream branch `feat` and a
  published `feat/x` cannot both exist under that prefix (git ref directory/file conflict).
  Use `refs/remotes/cache-published/<name>` and set `branch.<name>.remote=cache`,
  `branch.<name>.merge=refs/ws/branches/<name>`, and add the refspec
  `+refs/ws/branches/<name>:refs/remotes/cache-published/<name>` to `remote.cache.fetch`, so
  `git pull` follows later publishes. `remote.pushDefault` stays `origin`.
- Lifetime: `ws cache prune` deletes a published branch unless (a) its owner workspace still
  exists, (b) a workspace record was created from it (`RefKind == cache-branch`, same repo and
  ref), or (c) a workspace creation is in progress. The check runs under the repo's exclusive
  lock. An unreadable workspace record stops pruning. Mirror `Store.UsesCommit` exactly.
- Ref kind constant: `RefCacheBranch RefKind = "cache-branch"`.

## Rules for every task

- Go. Read the handbook Go pages first (Code Style, Naming, Error Handling, Testing,
  Interfaces & DI). Follow the existing patterns in the files named below.
- Commit messages: imperative, conventional prefix (`feat`, `fix`, `test`, `docs`). Never add a
  `Co-Authored-By` trailer or any AI attribution; this project rule overrides the built-in role.
- Tests first. Table-free subtests with testify, `t.Parallel()` where neighbours use it.
  After writing each new test, mutate the code it covers on a scratch copy (flip a condition,
  drop an error return) and confirm the test fails; report any survivor.
- Run checks one at a time (`go test -p 2 ./...`). Lint: `go tool golangci-lint run ./...` on
  the packages you changed. Commit and push after each file.
- Do not edit generated mocks by hand: `cd internal/cli && go generate ./...` (moq).
- Never wait with a loop on `pgrep -f <pattern>` (it matches itself). Before
  `ws machine result`, make sure no background job is still running.
- List anything you could not run under `## Not run here`; record `PASS` if everything that
  could run passed.

---

## T1: cache layer and spec

Depends on: none. Files: `internal/repo/spec.go`, `internal/repo/spec_test.go`,
`internal/cache/ref.go`, `internal/cache/branches.go` (new), `internal/cache/branches_test.go` (new).

1. `internal/repo/spec.go`: add exported const `CacheRefPrefix = "cache:"`. In `validateRef`,
   if ref starts with it, require a non-empty remainder and validate the remainder with the
   existing rules. Tests: `buff-bear@cache:feat/x-t1` parses with `Ref == "cache:feat/x-t1"`;
   `@cache:` fails; `@cache:-x` fails; `@cache:a:b` fails; all errors `ErrorIs ErrInvalidSpec`.
2. `internal/cache/ref.go`: add `RefCacheBranch`. In `ResolveRef`, before the default-branch
   logic, if the ref has the `cache:` prefix, resolve only `refs/ws/branches/<name>` and return
   `Ref{Name: name, Kind: RefCacheBranch, Commit: <commit>}`; if missing return an error
   wrapping `ErrRefNotFound` that names the repo and branch.
3. `internal/cache/branches.go` (new):
   - `const BranchRefPrefix = "refs/ws/branches/"`.
   - `var ErrNotFastForward = errors.New("not a fast-forward")`.
   - `type Branch struct { ID repo.ID; Name, Commit, Owner string }`.
   - `type PublishedBranch struct { Branch Branch; Created bool }` (a named field, not
     embedded; the linter's `embedlit` rule rejects embedding here).
   - `func (c *Cache) Publish(ctx, id repo.ID, name, srcDir, owner string, force bool) (PublishedBranch, error)`:
     error with `ErrRepoNotFound` if not cached; reject a name that is empty, starts with
     `-`, or fails `git check-ref-format refs/ws/branches/<name>` with an error containing
     `invalid cache branch name`; take `c.lock` (exclusive); record whether the ref existed;
     run in `srcDir`: `git push -q [--force] cache HEAD:refs/ws/branches/<name>`; map a git
     failure whose `Stderr` contains `non-fast-forward` to an error wrapping `ErrNotFastForward`
     (message tells the user to pull first or publish with --force); then set the owner with
     `git config ws-branch.<name>.owner <owner>` in the cached repo. Avoid `err` shadowing
     (the linter's govet shadow rule is on).
   - `func (c *Cache) Branches(ctx, id) ([]Branch, error)`: lists `refs/ws/branches/` with
     owners, no lock.
   - `type PrunedBranch struct { ID repo.ID; Name, Commit string }` and
     `func (c *Cache) PruneBranches(ctx, keep func(Branch) (bool, error), dryRun bool) ([]PrunedBranch, error)`
     over every cached repo, mirroring `Prune`/`pruneRepo` in `prune.go`: exclusive lock held while
     `keep` runs; a `keep` error stops pruning; `dryRun` deletes nothing; deletion is
     `update-ref -d` plus `git config --remove-section ws-branch.<name>` (ignore its error: the
     section is absent for a ref pushed without ws).
4. Tests in `branches_test.go` using `newGitCache`, `addRepo` and a workspace-like clone
   (`git clone -o cache <cache path> <dir>` then an empty commit): survives `c.Fetch`;
   resolves as `cache:name`; a bare name does not resolve it (`ErrRefNotFound`); an upstream
   branch of the same name is not shadowed; fast-forward moves it on (`Created == false`);
   a rewrite (amend) fails with `ErrNotFastForward` and succeeds with force; bad names
   (`""`, `-x`, `a..b`, `a b`, `x.lock`); not cached; `Branches` lists owner; `PruneBranches`
   dry run deletes nothing, real run deletes ref and owner config, keep error stops it.

Verify: `go test ./internal/repo ./internal/cache`, then golangci-lint on both.

## T2: workspace clone and lifetime check

Depends on: T1. Files: `internal/workspace/clone.go`, `internal/workspace/commits.go`,
and their tests (`clone_test.go`, `commits_test.go`).

1. `clone.go`: when `r.RefKind == string(cache.RefCacheBranch)`: during `copyFromCache` (under
   the shared lock) add the refspec to `remote.cache.fetch` and fetch
   `+refs/ws/branches/<name>:refs/remotes/cache-published/<name>` from `cache`
   (`--no-tags`); in `cloneRepo` run `switch -q -C <name> --no-track refs/remotes/cache-published/<name>`
   then set `branch.<name>.remote=cache` and `branch.<name>.merge=refs/ws/branches/<name>`. Keep
   `remote.pushDefault origin`. Restructure the existing ref-kind `if`s into a `switch`.
2. `commits.go`: add `func (s *Store) UsesBranch(id, name, owner string) (bool, error)`, a
   sibling of `UsesCommit` using the same state scan, with these keep rules: the owner id
   equals an existing state id; or a record has a repo with that id, `RefKind == cache-branch`
   and `Ref == name`; or a creation is in progress (no record and not abandoned); an unreadable
   record returns an error containing `couldn't be read`.
3. Tests. Clone: publish from a clone of the cache (see T1's helper idea), then
   `cloneFromEnv(t, e, "cache:feat/x-t1")` (the fixture already has an upstream branch `feat`,
   which is exactly the collision case): record has `Ref "feat/x-t1"`, kind `cache-branch`; the
   checked-out branch is `feat/x-t1`; `@{upstream}` resolves; HEAD equals the published commit;
   after publishing a further commit, `git pull --ff-only` in the clone moves it; `pushDefault`
   is `origin`. UsesBranch: owner exists; created-from record; an upstream (`RefBranch`) branch
   of the same name does not keep it; nothing uses it when the owner is gone; young creation in
   progress; unreadable record. Use `putWorkspace`, `age`, `writeRecord` as `commits_test.go` does.

Verify: `go test ./internal/workspace`, then golangci-lint on it.

## T3: CLI, docs, ADR

Depends on: T1, T2. Files: `internal/cli/machine_publish.go` (new), `machine_publish_test.go`
(new), `machine.go`, `machine_test.go`, `cache.go`, `cache_test.go`, `app_test.go`,
`interfaces.go`, `llm.go`, `guides/ws.md`, `guides/ws-machine-publish.md` (new),
`guides/ws-cache-prune.md`, `internal/cli/moq_test.go` (regenerate), `docs/tools/ws-machine.md`,
`docs/tools/ws-cache.md`, `docs/adrs/0097-cache-published-branches.md` (new), `docs/adrs/README.md`.

1. `interfaces.go`: add to `repoCache`: `Publish(ctx, id repo.ID, name, srcDir, owner string, force bool) (cache.PublishedBranch, error)`
   and `PruneBranches(ctx, keep func(b cache.Branch) (bool, error), dryRun bool) ([]cache.PrunedBranch, error)`;
   to `workspaceStore`: `UsesBranch(id, name, owner string) (bool, error)`. Regenerate mocks with
   `go generate`. `stubCache()` in `app_test.go` needs a default `PruneBranchesFunc`.
2. `machine_publish.go`: `ws machine publish [--repo <REPO>] [--force] <NAME>`, registered in
   `newMachineCmd`. Find the caller's workspace with `a.getwd` + `a.workspaces.Containing`
   (`workspace.ErrNotFound` -> `newError(codeOutsideWorkspace, errOutsideWorkspace)`). Choose the
   repo with a `publishRepo(ws, dir, want)` helper: `--repo` matches a repo's id, its path, or
   an id suffix `/<want>`; else the only repo; else the repo whose directory contains `dir`
   (reject `..` escapes and sibling-prefix matches); else a usage error telling the user to cd
   into a repo or pass `--repo`. Call `a.cache.Publish(ctx, id, name, filepath.Join(ws.Path, r.Path), ws.ID, force)`.
   `cache.ErrNotFastForward` -> `newError(codeGitFailed, err)`; other errors via `domainError`.
   Output: JSON `{"repo","name","commit","owner","created","spec"}` with
   `spec = <id>@cache:<name>`; text `published  <spec>  <commit>` or `updated  ...`.
   Do not add a new error code. Update `machine_test.go`'s command-name list.
3. `cache.go` `cachePrune`: after `Prune`, call `a.cache.PruneBranches` with a `keep` that
   calls `a.workspaces.UsesBranch(b.ID.String(), b.Name, b.Owner)` and wraps an error with
   `not pruning: `. JSON gains `"branches": [{"id","name","commit"}]` (always an array); text
   prints `pruned branch  <id>  cache:<name>  <commit>` (`would prune branch` with `-n`).
   Update the existing JSON expectations in `cache_test.go` and add tests for keep delegation,
   keep errors, and the new output.
4. Tests for `machine_publish.go`: `publishRepo` cases (only repo, containing dir, outside every
   repo, sibling prefix, `--repo` by id/path/suffix, unknown `--repo`) and the command through the
   mocks (call arguments incl. owner and force, text, JSON, outside workspace, rewrite error
   code, args validation).
5. Docs: the repo enforces a guide per command (`TestGuideTopics`): add `machine publish` to
   `guideTopics` in `llm.go`, write `guides/ws-machine-publish.md` (mention every flag, a
   `## JSON output` section with a ```json block, exit codes), add the line to `guides/ws.md`'s
   command list and describe the `@cache:<name>` spec in its "Repo specs" section; update
   `guides/ws-cache-prune.md` and the prune `Short` text; update `docs/tools/ws-machine.md` and
   `docs/tools/ws-cache.md`.
6. ADR `docs/adrs/0097-cache-published-branches.md` following `docs/adrs/template.md` (status
   Proposed, 2026-12-18) recording the Design section above, including why a separate tracking
   namespace, why explicit `cache:` and not implicit resolution, why machine scope, and that
   remote environments are left to #185. Add its row to `docs/adrs/README.md` after 0096. Do
   not edit ADR 0009 (accepted ADRs are immutable).

Verify: `go build ./... && go test -p 2 ./internal/cli ./internal/cache ./internal/workspace ./internal/repo`,
`go tool golangci-lint run ./internal/...` on the changed packages.

---

## T4: fixes from the whole-branch `ws review` of PR #186

Depends on: T1-T3 (merged). Base and branch as given. Make these changes, tests first,
one commit per group, all on your task branch. Group order is the commit order.

### A. `internal/cache/branches.go` and `ref.go` (+ tests)

1. **"fetch first" rejection.** `Publish` maps only a stderr containing `non-fast-forward` to
   `ErrNotFastForward`. When the cache has commits the pushing checkout lacks, git says
   `[rejected] ... (fetch first)`. Treat any `[rejected]` push as `ErrNotFastForward`
   (match `[rejected]` in `CommandError.Stderr`). Test both rejections for real: one amend
   (non-fast-forward), one where a second clone published first and this one never fetched
   (fetch first).
2. **Owner before push.** Write `ws-branch.<name>.owner` BEFORE the push. If the push fails,
   restore the previous owner (or remove the section if there was none), so a failed publish
   leaves nothing behind. A failure after a successful push can then no longer leave an
   ownerless published branch. Test: push failure leaves no owner and no ref; owner write
   failure (mock git) never pushes.
3. **No silent takeover.** If the branch already has an owner different from `owner`, `Publish`
   fails with a new exported `ErrNotOwner` unless `force`, which transfers ownership.
   Message names the current owner. Same owner or no recorded owner: proceed as now. Test all
   four cases.
4. **Validate on resolve.** `resolvePublished` must reject a name that fails
   `git check-ref-format refs/ws/branches/<name>` (so `x~3`, `x^`, `x..y` are never evaluated
   as revisions), returning an error wrapping the new exported `ErrInvalidBranchName`.
   `checkBranchName` (used by `Publish`) also wraps `ErrInvalidBranchName`; keep the message
   text `invalid cache branch name`. Test `ResolveRef(..., "cache:x~3")` against a cache that
   has `x` published.
5. **Don't swallow the owner-record delete error.** In the prune delete, `git config
   --remove-section` exits with status 128 and a `no such section` message when the section is
   absent; ignore only that case and return every other error. Test the absent-section case
   (ignored) and another failure (mock git returning an error is returned).
6. **Lock tests.** Hold `c.lock(ctx, id)` from the test, then call `Publish` and
   `PruneBranches` with a context that times out after ~200 ms: each must return the context
   error without having pushed or deleted anything. This pins that both take the exclusive
   lock. For `PruneBranches`, also assert `keep` is never called while the lock is held by
   someone else.

### B. `internal/cli` (+ tests)

7. `machinePublish`: `errors.Is(err, cache.ErrInvalidBranchName)` -> `newError(codeUsage, err)`;
   `ErrNotOwner` -> `newError(codeGitFailed, err)` like `ErrNotFastForward`. No new error codes.
   Make `ws-machine-publish.md`'s exit-code table and `docs/tools/ws-machine.md` match exactly
   (usage for an invalid name; `git_failed` for not-fast-forward and not-owner, with `--force`
   as the remedy; `repo_not_found`, `repo_ambiguous` for `--repo`, `outside_workspace`).
8. `cachePrune`: `PruneBranches` returns the branches deleted before a failure. When
   `PruneBranches` errors, still return/print what was pruned (JSON and text) before
   returning the error, the same way `Prune`'s partial results are handled. Test the partial
   case. (Check what `Prune` does with partial results first and mirror it.)

### C. `internal/workspace` (+ tests)

9. Name the string `"refs/remotes/cache-published/"` as a constant used by both the fetch refspec
   and the switch, and the remote name `"cache"` where it is repeated in `trackPublished` /
   `fetchPublished`. Add tests that fail each of the three error returns in `trackPublished`
   (the switch, `branch.<n>.remote`, `branch.<n>.merge`) using the mock git the existing
   `copyFromCache` tests use.

### D. Docs

10. `internal/cli/guides/ws.md`: the `ws llm cache prune` index line must read "delete commit refs
    and published branches no workspace uses".
11. `docs/tools/ws-machine.md`: the section says "Exit codes are in Errors" but the Errors table has
    no publish rows. Add the rows (as in item 7).
12. `docs/adrs/0097-cache-published-branches.md`: record the ownership rule (a different owner needs
    `--force`, which transfers it), that the owner is written before the push and restored on
    failure, and that the name is validated on resolve. Replace the earlier "owner write fails
    after push" note, which no longer applies.
13. **Delete `docs/design/cache-branches/` in the last commit** (it is a prompt for coding agents,
    not design documentation, and the ADR holds the design). `git rm -r` it.

Verify: `go build ./... && go test -p 2 ./internal/cli ./internal/cache ./internal/workspace ./internal/repo`,
then `go tool golangci-lint run ./internal/...`, and `make build fakes` followed by
`go test -tags e2e -p 2 ./e2e/...` once at the end.
