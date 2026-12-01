# ws machine wiki links

```
ws machine wiki links <REF>
```

Lists the links out of a page, each with the page it resolved to or the reason it didn't,
and the links into the page from other pages (`backlinks`). Nothing is changed.

## Options

No options.

## JSON output

Output is always JSON; `--json` changes nothing.

```json
{"page": {"id": "wp-3f9a0c1d2e4b", "id_provisional": false, "scope": "local", "path": "runbooks/deploy",
  "ref": "@wiki:local/runbooks/deploy", "title": "Deploy runbook", "tags": ["ops"],
  "updated_at": "2026-12-01T10:05:00Z", "etag": "sha256:9e2a…", "size": 1902, "stale": false},
 "outgoing": [
  {"kind": "wikilink", "text": "[[runbooks/rollback]]", "line": 3, "fragment": null,
   "status": "ok", "reason": null,
   "target": {"id": "wp-0a1b2c3d4e5f", "id_provisional": false, "scope": "local", "path": "runbooks/rollback",
     "ref": "@wiki:local/runbooks/rollback", "title": "Rollback", "tags": [], "updated_at": "2026-11-30T09:00:00Z",
     "etag": "sha256:7d3c…", "size": 310, "stale": false}},
  {"kind": "markdown", "text": "[x](../nope.md)", "line": 9, "fragment": null,
   "status": "broken", "reason": "not_found", "target": null}],
 "backlinks": [
  {"page": {"id": "wp-1c2d3e4f5a6b", "id_provisional": false, "scope": "local", "path": "index",
     "ref": "@wiki:local/index", "title": "Index", "tags": [], "updated_at": "2026-11-30T09:00:00Z",
     "etag": "sha256:5a1b…", "size": 512, "stale": false},
   "kind": "wikilink", "text": "[[runbooks/deploy]]", "line": 2}],
 "warnings": []}
```

## Exit codes

| Situation                                                    | Error code          | Exit |
| ------------------------------------------------------------ | ------------------- | ---- |
| Run outside a workspace                                      | `outside_workspace` | 2    |
| Bad flags or arguments                                       | `usage`             | 2    |
| A bad ref                                                    | `wiki_invalid`      | 2    |
| No such page                                                 | `wiki_unknown`      | 3    |
| Another project, or a repo outside your workspace            | `wiki_forbidden`    | 4    |
| Global wiki unreachable, or project and local pages on an enrolled environment | `wiki_unreachable` | 1 |

## Examples

```
ws machine wiki links runbooks/deploy
ws machine wiki links @wiki:project:infra/runbooks/deploy
```
