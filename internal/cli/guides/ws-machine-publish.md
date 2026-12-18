# ws machine publish

```
ws machine publish [--repo <REPO>] [--force] <NAME>
```

Publishes HEAD of your checkout of a repo to the cache as the branch
`refs/ws/branches/<NAME>`. Other workspaces start from it with the spec
`<repo>@cache:<NAME>`, which checks out a local branch `<NAME>` that tracks
the published copy, so `git pull` there follows later publishes. Your
upstream repo is not touched: nothing is pushed to `origin`.

The publish must fast-forward the branch. If it would rewrite it, the
command fails with `git_failed`; pull the branch into your checkout, or
publish again with `--force`. The branch's owner is your workspace. A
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
| `--force`         | publish even if the branch wouldn't fast-forward (rewrites the published branch) |

## JSON output

Output is always JSON; `--json` changes nothing. `warnings` is always
present:

```json
{"repo": "github.com/bobcob7/api", "name": "feat/x", "commit": "3f2a9c1e4b7d0a8c5e6f1b2d3a4c5e6f7a8b9c0d",
 "owner": "buff-7c1d2e3f", "created": true, "spec": "github.com/bobcob7/api@cache:feat/x", "warnings": []}
```

`created` is false when the publish moved a branch that already existed.
Without `--json`, the text is `published  <spec>  <commit>`, or `updated`
in place of `published`.

## Exit codes

| Situation                                                    | Error code          | Exit |
| ------------------------------------------------------------ | ------------------- | ---- |
| Run outside a workspace                                      | `outside_workspace` | 2    |
| No `--repo`, no single repo, and the directory is in none    | `usage`             | 2    |
| A branch name git refuses, or a missing argument             | `usage`             | 2    |
| `--repo` names no repo of the workspace                      | `repo_not_found`    | 3    |
| `--repo` names more than one repo                            | `repo_ambiguous`    | 3    |
| The repo isn't in the cache                                  | `repo_not_found`    | 3    |
| Not a fast-forward, or git fails                             | `git_failed`        | 1    |

See `ws llm machine` for the rules every `ws machine` command follows.

## Examples

```console
$ ws machine publish feat/x
$ ws machine publish --repo bobcob7/api --force feat/x
```
