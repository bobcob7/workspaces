# ws machine wiki list

```
ws machine wiki list [--scope <s>]... [--prefix <path>] [--tag <t>] [--limit <n>]
```

Lists the pages you can read, by scope in search order and then by path.
`--scope` repeats; by default every scope you can read is listed. `--prefix`
keeps pages whose path starts with it, and `--tag` keeps pages with that tag.
`truncated` is `true` when there are more pages than `--limit`.

## Options

| Option     | Description |
| ---------- | ----------- |
| `--scope`  | only pages of this scope; repeat for several |
| `--prefix` | only pages whose path starts with this |
| `--tag`    | only pages with this tag |
| `--limit`  | how many pages to list, from 1 to 1000 (default 1000) |

## JSON output

Output is always JSON; `--json` changes nothing.

```json
{"pages": [{"id": "wp-3f9a0c1d2e4b", "id_provisional": false, "scope": "project:infra", "path": "runbooks/deploy",
   "ref": "@wiki:project:infra/runbooks/deploy", "title": "Deploy runbook", "tags": ["ops"],
   "updated_at": "2026-11-30T12:00:00Z", "etag": "sha256:4c1d…", "size": 1834, "stale": false}],
 "truncated": false,
 "scopes": [{"scope": "project:infra", "status": "ok", "reason": null}],
 "warnings": []}
```

## Exit codes

| Situation                                          | Error code          | Exit |
| -------------------------------------------------- | ------------------- | ---- |
| Run outside a workspace                            | `outside_workspace` | 2    |
| Bad flags or arguments, or a `--limit` out of range | `usage`            | 2    |
| A bad scope or tag                                 | `wiki_invalid`      | 2    |
| No such scope                                      | `wiki_unknown`      | 3    |
| Another project, or a repo outside your workspace  | `wiki_forbidden`    | 4    |
| Global wiki unreachable, or project and local pages on an enrolled environment | `wiki_unreachable` | 1 |

## Examples

```
ws machine wiki list
ws machine wiki list --scope repo:github.com/bobcob7/workspaces --prefix architecture
ws machine wiki list --tag ops --limit 20
```
