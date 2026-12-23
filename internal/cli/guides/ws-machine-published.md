# ws machine published

```
ws machine published [--repo <REPO>]
```

Lists the branches published to the cache for a repo of your workspace
(see `ws machine publish`): `name`, the `spec` that starts a workspace from
it (`<repo>@cache:<name>`), `commit`, the `owner` workspace id (empty if
pushed without ws), `owner_exists`, `started_from` (ids of workspaces
created from it), and `kept`, whether `ws cache prune` would keep it.

The repo is `--repo` (its id, its path in the workspace, or `owner/name`),
else the workspace's only repo, else the repo whose directory contains your
working directory. Output is always JSON; `--json` changes nothing.

## When to use it

Before spawning a workspace from `<repo>@cache:<name>`, to check the branch
exists and is the commit you expect, or before publishing a name, to see
whether another workspace owns it.

## JSON output

```json
{"id": "github.com/bobcob7/api",
 "branches": [{"name": "feat/x", "spec": "github.com/bobcob7/api@cache:feat/x",
               "commit": "3f2a9c1e…", "owner": "buff-7c1d2e3f", "owner_exists": true,
               "started_from": [], "kept": true}],
 "warnings": []}
```

## Exit codes

| Situation                                                 | Error code          | Exit |
| --------------------------------------------------------- | ------------------- | ---- |
| Run outside a workspace                                   | `outside_workspace` | 2    |
| No `--repo`, no single repo, and the directory is in none | `usage`             | 2    |
| `--repo` names no repo of the workspace, or the repo isn't cached | `repo_not_found` | 3 |
| `--repo` names more than one repo                         | `repo_ambiguous`    | 3    |

See `ws llm machine` for the rules every `ws machine` command follows.

## Examples

```console
$ ws machine published
$ ws machine published --repo bobcob7/api
```
