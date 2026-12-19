# ws cache prune

```
ws cache prune [-n | --dry-run] [--json]
```

Deletes `refs/ws/commits/*` refs that no workspace has checked out. They
are made when a workspace asks for a commit only upstream has, such as a
pull request's. A ref is kept while any workspace's record names its repo
and commit, and every ref is kept while a workspace is being created. If
a workspace record can't be read, nothing is pruned.

Then it deletes `refs/ws/branches/*` branches published with `ws machine
publish` that no workspace uses. A branch is kept while the workspace that
published it exists, while any workspace was started from it (`cache:<name>`
in its record), and while a workspace is being created. A workspace record
that can't be read stops pruning of a branch, unless the branch's owner
workspace still exists: that is found before later records are read, and it
keeps the branch.

Then it deletes the stored reviews (`$CONFIG_DIR/reviews/`) of every repo
that is no longer cached.

## When to use it

Only when told to, to free cache space.

## Flags

| Flag              | Meaning                                  |
| ----------------- | ---------------------------------------- |
| `-n`, `--dry-run` | List what would be deleted; delete nothing |
| `--json`          | Print the result as JSON                 |

## JSON output

```json
{"refs": [{"id": "github.com/bobcob7/buff-bear", "commit": "9b1d22a0c7e1f3a8b2d4c6e8f0a1b3c5d7e9f1a2"}],
 "branches": [{"id": "github.com/bobcob7/buff-bear", "name": "feat/x", "commit": "3f2a9c1e4b7d0a8c5e6f1b2d3a4c5e6f7a8b9c0d"}],
 "reviews": [{"id": "github.com/bobcob7/old-repo", "path": "/…/reviews/github.com/bobcob7/old-repo"}], "warnings": []}
```

Without `--json`, `pruned  <id>  <commit>` per ref, `pruned branch  <id>
cache:<name>  <commit>` per branch, and `pruned reviews  <id>  <path>` per
repo, or `would prune` with `-n`.

## Exit codes

`usage` for any argument; `git_failed` or `internal` when a repo or a
workspace record can't be read. See `ws llm cache`.

## Examples

```console
$ ws cache prune -n --json
```
