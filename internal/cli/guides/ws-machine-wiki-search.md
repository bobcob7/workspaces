# ws machine wiki search

```
ws machine wiki search <QUERY> [--scope <s>]... [--limit <n>] [--sort relevance|updated|title]
```

Searches the pages you can read. The query is words, `"quoted phrases"`, and
filters such as `tag:ops`, `scope:project:infra` or `updated:<7d`. `--scope`
repeats to search only those scopes; by default every scope you can read is
searched. `scopes` in the output gives each scope's status: a scope that could
not be reached is `offline`, and the search goes on without it.

`score` is 0 to 1, from the best hit of the search; filter-only queries score 0.

## Options

| Option    | Description |
| --------- | ----------- |
| `--scope` | only search this scope; repeat for several |
| `--limit` | how many results to return, from 1 to 200 (default 20) |
| `--sort`  | order results by `relevance` (default), `updated` (newest first) or `title` |

## JSON output

Output is always JSON; `--json` changes nothing.

```json
{"query": "deploy tag:ops",
 "results": [{"page": {"id": "wp-3f9a0c1d2e4b", "id_provisional": false, "scope": "project:infra",
   "path": "runbooks/deploy", "ref": "@wiki:project:infra/runbooks/deploy", "title": "Deploy runbook",
   "tags": ["ops"], "updated_at": "2026-11-30T12:00:00Z", "etag": "sha256:4c1d…", "size": 1834, "stale": false},
   "score": 1, "snippet": "…run the deploy job, then…", "highlights": [[8, 14]]}],
 "total": 1,
 "truncated": false,
 "scopes": [{"scope": "project:infra", "status": "ok", "reason": null},
            {"scope": "global", "status": "offline", "reason": "dial"}],
 "warnings": []}
```

## Exit codes

| Situation                                          | Error code          | Exit |
| -------------------------------------------------- | ------------------- | ---- |
| Run outside a workspace                            | `outside_workspace` | 2    |
| Bad flags or arguments, a `--limit` or `--sort` out of range | `usage`   | 2    |
| A bad scope, or a query that doesn't parse (`details.column` is where)  | `wiki_invalid` | 2 |
| Another project, or a repo outside your workspace  | `wiki_forbidden`    | 4    |
| Global wiki unreachable, or project and local pages on an enrolled environment | `wiki_unreachable` | 1 |

## Examples

```
ws machine wiki search "rollback"
ws machine wiki search "deploy" --scope project:infra --sort updated --limit 10
ws machine wiki search "tag:ops updated:<7d"
```
