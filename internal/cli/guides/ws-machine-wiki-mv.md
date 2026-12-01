# ws machine wiki mv

```
ws machine wiki mv <REF> <NEW_PATH> [--base-etag <e>] [--no-rewrite]
```

Moves a page to `NEW_PATH`. The page keeps its id, and its old path becomes an alias,
so links from other scopes still resolve. By default, links to the old path in the
same scope are rewritten to the new one, and `rewritten` lists those pages; `--no-rewrite`
leaves them alone. The alias list keeps at most 32 paths, dropping the oldest.

## Options

| Option            | Description |
| ----------------- | ----------- |
| `--base-etag <e>` | the etag the page had when you read it; a change since is `wiki_conflict` |
| `--no-rewrite`    | leave links to the old path as they are |

## JSON output

Output is always JSON; `--json` changes nothing.

```json
{"page": {"id": "wp-3f9a0c1d2e4b", "id_provisional": false, "scope": "local", "path": "runbooks/deploy-v2",
  "ref": "@wiki:local/runbooks/deploy-v2", "title": "Deploy runbook", "tags": ["ops"],
  "aliases": ["runbooks/deploy"], "frontmatter": {}, "created_at": "2026-11-01T09:00:00Z",
  "updated_at": "2026-12-01T10:05:00Z", "etag": "sha256:9e2a…", "size": 1902, "stale": false, "body": null},
 "old_path": "runbooks/deploy",
 "rewritten": [{"id": "wp-0a1b2c3d4e5f", "id_provisional": false, "scope": "local", "path": "index",
   "ref": "@wiki:local/index", "title": "Index", "tags": [], "updated_at": "2026-12-01T10:05:00Z",
   "etag": "sha256:7d3c…", "size": 512, "stale": false}],
 "warnings": []}
```

## Exit codes

| Situation                                                    | Error code          | Exit |
| ------------------------------------------------------------ | ------------------- | ---- |
| Run outside a workspace                                      | `outside_workspace` | 2    |
| Bad flags or arguments                                       | `usage`             | 2    |
| A bad ref or path                                            | `wiki_invalid`      | 2    |
| No such page                                                 | `wiki_unknown`      | 3    |
| The new path, or an alias of it, is taken                    | `wiki_exists`       | 4    |
| `--base-etag` doesn't match, or the scope is locked for over 5 s | `wiki_conflict` | 4  |
| Another project, or a repo outside your workspace            | `wiki_forbidden`    | 4    |
| Global wiki unreachable, or project and local pages on an enrolled environment | `wiki_unreachable` | 1 |

## Examples

```
ws machine wiki mv runbooks/deploy runbooks/deploy-v2
ws machine wiki mv @wiki:local/runbooks/deploy runbooks/deploy-v2 --no-rewrite --base-etag sha256:9e2a
```
