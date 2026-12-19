# ws machine publish

```
ws machine publish [--repo <REPO>] [--force] <NAME>
```

Publishes HEAD of your checkout of a repo to the cache as the branch
`refs/ws/branches/<NAME>`. Other workspaces start from it with the spec
`<repo>@cache:<NAME>`, which checks out a local branch `<NAME>` that tracks
the published copy, so `git pull` there follows later publishes. Your
upstream repo is not touched: nothing is pushed to `origin`.

`<NAME>` must be a valid git branch name that the spec can carry. These are
rejected as an invalid name (`usage`, exit 2): `HEAD`, `@`, any name starting
with `refs/`, a name containing `@{` or `:`, and any name that
`git check-ref-format --branch` refuses (such as `a..b` or `x.lock`). A name
starting with `-` must be given after `--`, as in
`ws machine publish -- -x`, and is then rejected as a name too, because a
leading `-` can't be used in a spec. The error says why a name is invalid,
as in `contains "~"`.

Names match exactly, including case: `@cache:Feat-X` doesn't find `feat-x`.
A publish is refused with `git_failed`, before anything is written, when the
name conflicts with a branch already published to that repo, on every
platform: a name that differs only in case (`Feat-X` and `feat-x`, or `feat/z`
and `FEAT/y`), or one that is a path prefix of another, as `main` and
`main/sub`, which git can't hold together (so `x` and `x/y` can't both be
published). The error names the existing branch. Publish under another name:
no command removes a published branch; `ws cache prune` deletes it once
nothing needs it. Publishing the same name again is no conflict.

The publish must fast-forward the branch. If it would rewrite it, the
command fails with `git_failed`; run `git fetch cache refs/ws/branches/<NAME>`
in your checkout, then rebase or merge, or publish again with `--force`. The
branch's owner is your workspace. If another workspace owns the branch, the
command also fails with `git_failed`, saying that `--force` overwrites the
published branch, discarding commits that aren't ancestors of yours, and takes
ownership of it; the owner check comes before the fast-forward check. A
published branch is kept by `ws cache prune` while your workspace exists,
or while a workspace started from it exists.

Which repo is published: `--repo` names it, by its id, its path in the
workspace, or the end of its id (`owner/name`). Without `--repo`, the only
repo of the workspace, or else the repo whose directory contains your
working directory.

## Options

| Option            | Description |
| ----------------- | ----------- |
| `--repo <REPO>`   | the repo: its id (`github.com/owner/name`), its path in the workspace, or `owner/name` |
| `--force`         | publish even if the branch wouldn't fast-forward, or another workspace owns it (overwrites the published branch, discarding commits that aren't ancestors of yours, and takes ownership) |

## JSON output

Output is always JSON; `--json` changes nothing. `warnings` is always
present:

```json
{"repo": "github.com/bobcob7/api", "name": "feat/x", "commit": "3f2a9c1e4b7d0a8c5e6f1b2d3a4c5e6f7a8b9c0d",
 "owner": "buff-7c1d2e3f", "created": true, "spec": "github.com/bobcob7/api@cache:feat/x", "warnings": []}
```

`created` is false when the publish moved a branch that already existed.

## Exit codes

| Situation                                                    | Error code          | Exit |
| ------------------------------------------------------------ | ------------------- | ---- |
| Run outside a workspace                                      | `outside_workspace` | 2    |
| No `--repo`, no single repo, and the directory is in none    | `usage`             | 2    |
| An invalid branch name (see above), or a missing argument    | `usage`             | 2    |
| `--repo` names no repo of the workspace                      | `repo_not_found`    | 3    |
| The repo isn't in the cache                                  | `repo_not_found`    | 3    |
| `--repo` names more than one repo                            | `repo_ambiguous`    | 3    |
| Not a fast-forward, or another workspace owns the branch (publish with `--force`) | `git_failed` | 1 |

See `ws llm machine` for the rules every `ws machine` command follows.

## Examples

```console
$ ws machine publish feat/x
$ ws machine publish --repo bobcob7/api --force feat/x
```
