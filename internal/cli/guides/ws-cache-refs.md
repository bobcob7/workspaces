# ws cache refs

```
ws cache refs [--published] [--json] <spec>
```

Lists a cached repo's branches and tags, each with the commit it points at
and that commit's subject, author, and date. Branches come first, the
default branch leading and the rest newest first, then tags newest first.
It reads the cache as it is: run `ws cache update <spec>` first for
upstream's latest. A ref in the spec is ignored.

## When to use it

To pick a branch or tag for `ws claude <repo>@<ref>`, or to see what was
last committed on each branch, without a workspace.

## JSON output

```json
{"id": "github.com/bobcob7/buff-bear",
 "default_branch": "main",
 "refs": [{"name": "main", "kind": "branch",
           "commit": "9c04e2a7…", "subject": "Merge pull request #39",
           "author": "bobcob7", "date": "2026-10-24T09:12:00Z"},
          {"name": "v1.2.0", "kind": "tag", "commit": "…", "subject": "…",
           "author": "…", "date": "…"}],
 "warnings": []}
```

`kind` is `branch` or `tag`. For an annotated tag, `commit`, `subject`,
`author`, and `date` are the tagged commit's. `date` is the committer date,
or `null` if git gives none. Without `--json`, one line per ref: kind,
short commit, name, and subject.

## Published branches

`--published` lists instead the branches published to the repo with
`ws machine publish` (`refs/ws/branches/*`), which the normal listing hides.
Each has its `name`, the `spec` that starts a workspace from it, its
`commit`, the `owner` workspace id (empty for a branch pushed without ws),
`owner_exists`, `started_from` (ids of workspaces created from it), and
`kept`: whether `ws cache prune` keeps it, which is `owner_exists` or a
non-empty `started_from`. By name. Without `--json`, one line per branch:
short commit, name, owner (`(gone)` if it no longer exists), who started
from it, and `unused` if prune would delete it.

```json
{"id": "github.com/bobcob7/buff-bear",
 "branches": [{"name": "feat/x", "spec": "github.com/bobcob7/buff-bear@cache:feat/x",
               "commit": "3f2a9c1e…", "owner": "buff-7c1d2e3f", "owner_exists": true,
               "started_from": [], "kept": true}],
 "warnings": []}
```

## Exit codes

`usage` without exactly one spec; `repo_not_found` or `repo_ambiguous` if
the spec names no cached repo or several; `git_failed` if the repo can't be
read. See `ws llm cache`.

## Examples

```console
$ ws cache refs --json buff-bear
```
